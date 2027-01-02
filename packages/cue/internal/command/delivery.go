package command

import (
	"context"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const checkUsage = "cue check [program | scene:ID ...] | cue check render:ID --cold"
const renderUsage = "cue render [program | scene:ID ...] [--stems]"

type coldDeliveryCommandResult struct {
	project.ColdDelivery
	Error *diagnostic `json:"error"`
}

type sceneDeliveryCommandResult struct {
	project.RenderedScene
	NextArgs []string `json:"next_args"`
}

type deliveryCommandResult struct {
	project.Identity
	Ref              string                            `json:"ref,omitempty"`
	Program          *project.ProgramManifest          `json:"program,omitempty"`
	Problems         *[]project.ProgramProblem         `json:"problems,omitempty"`
	Unfinished       []project.UnfinishedSceneWork     `json:"unfinished,omitempty"`
	Cache            *project.ProgramCacheStats        `json:"cache,omitempty"`
	Stale            *bool                             `json:"stale,omitempty"`
	ChapterArtifacts map[string]project.MixArtifactRef `json:"chapter_artifacts,omitempty"`
	Checks           []any                             `json:"checks,omitempty"`
	Renders          []any                             `json:"renders,omitempty"`
	NextArgs         []string                          `json:"next_args,omitempty"`
	Restored         []string                          `json:"restored,omitempty"`
	Error            *diagnostic                       `json:"error,omitempty"`
}

func deliveryCommand(root, verb string, args []string, errOut io.Writer, immediateProgress bool) (any, *diagnostic) {
	keep := verb == "render"
	syntax := checkUsage
	if keep {
		syntax = renderUsage
	}
	if len(args) == 0 {
		args = []string{"program"}
	}
	cold := !keep && len(args) == 2 && args[1] == "--cold" &&
		strings.HasPrefix(args[0], project.RenderPrefix) && args[0] != project.RenderPrefix
	stems := keep && args[len(args)-1] == "--stems"
	if stems {
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		return nil, usage("Use " + syntax + ".")
	}
	for _, ref := range args {
		if cold {
			break
		}
		if ref != "program" && !strings.HasPrefix(ref, project.ScenePrefix) ||
			ref == project.ScenePrefix || ref == "program" && stems {
			return nil, usage("Use " + syntax + ". Stems require a scene reference.")
		}
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	progress := startDeliveryProgress(errOut, verb, immediateProgress)
	defer progress.finish()
	view, err := p.BeginDelivery(ctx)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	defer view.Close()
	if cold {
		result, err := view.CheckColdDelivery(ctx, args[0], progress.update)
		if err != nil {
			issue := scriptDiagnostic(err)
			return coldDeliveryCommandResult{result, issue}, issue
		}
		progress.update("checked render", 1, true)
		return result, nil
	}
	if len(args) == 1 {
		result, issue := deliveryResult(ctx, view, root, args[0], keep, stems, progress.update)
		if issue == nil {
			progress.update(verb+" complete", 1, true)
		}
		return result, issue
	}
	result := deliveryCommandResult{Identity: view.Identity}
	var failure *diagnostic
	var sceneRenders, programRenders []string
	for i, ref := range args {
		itemProgress := func(part string, share float64, completed bool) {
			progress.update(part, (float64(i)+share)/float64(len(args)), completed)
		}
		entry, issue := deliveryResult(ctx, view, root, ref, keep, stems, itemProgress)
		if issue != nil {
			if failure == nil {
				failure = issue
			}
			if report, ok := entry.(deliveryCommandResult); ok {
				report.Error = issue
				entry = report
			} else {
				entry = struct {
					Target string      `json:"target"`
					Report any         `json:"report,omitempty"`
					Error  *diagnostic `json:"error"`
				}{ref, entry, issue}
			}
		}
		if keep {
			if issue == nil {
				switch report := entry.(type) {
				case deliveryCommandResult:
					programRenders = append(programRenders, report.Ref)
					result.Restored = append(result.Restored, report.Restored...)
				case sceneDeliveryCommandResult:
					sceneRenders = append(sceneRenders, report.Ref)
					result.Restored = append(result.Restored, report.Restored...)
				}
			}
			result.Renders = append(result.Renders, entry)
		} else {
			result.Checks = append(result.Checks, entry)
		}
	}
	slices.Sort(result.Restored)
	result.Restored = slices.Compact(result.Restored)
	if len(sceneRenders)+len(programRenders) != 0 {
		stale, err := view.FinishRenders(ctx, sceneRenders, programRenders)
		if err != nil && failure == nil {
			failure = scriptDiagnostic(err)
		}
		if stale {
			for i, entry := range result.Renders {
				switch report := entry.(type) {
				case deliveryCommandResult:
					if report.Error == nil {
						report.Stale = new(true)
						result.Renders[i] = report
					}
				case sceneDeliveryCommandResult:
					report.Stale = new(true)
					result.Renders[i] = report
				}
			}
		}
	}
	if failure == nil {
		progress.update(verb+" complete", 1, true)
	}
	return result, failure
}

func deliveryResult(ctx context.Context, view *project.DeliverySnapshot, root, ref string, keep, stems bool, progress project.DeliveryProgress) (any, *diagnostic) {
	var unfinished []project.UnfinishedSceneWork
	var unfinishedErr error
	if !keep {
		unfinished, unfinishedErr = view.Unfinished(ref)
	}
	next := func(args ...string) []string {
		if root != "" {
			return append([]string{"--project", root}, args...)
		}
		return args
	}
	if ref == "program" {
		report, artifact, err := view.InspectDelivery(ctx, keep, progress)
		result := deliveryCommandResult{
			Identity: report.Identity, Program: &report.ProgramManifest, Problems: &report.Problems,
			Unfinished: unfinished,
			Ref:        artifact.Ref, ChapterArtifacts: artifact.ChapterArtifacts, Cache: &report.Cache, Stale: artifact.Stale, Restored: artifact.Restored,
		}
		if err != nil {
			return result, scriptDiagnostic(err)
		}
		if unfinishedErr != nil {
			return result, scriptDiagnostic(unfinishedErr)
		}
		if len(unfinished) != 0 {
			return result, unfinishedCheckIssue()
		}
		result.NextArgs = next("render", "program")
		if keep {
			result.NextArgs = next("listen", artifact.Ref)
		}
		return result, nil
	}
	id := strings.TrimPrefix(ref, project.ScenePrefix)
	if !keep {
		report, err := view.VerifySelectedRecordings(ctx, id, progress)
		report.Unfinished = unfinished
		if err != nil {
			if len(unfinished) != 0 {
				report.Identity, report.Scene = view.Identity, ref
				return report, scriptDiagnostic(err)
			}
			return nil, scriptDiagnostic(err)
		}
		if unfinishedErr != nil {
			return report, scriptDiagnostic(unfinishedErr)
		}
		if issue := recordingCheckIssue(&report); issue != nil {
			return report, issue
		}
		if len(unfinished) != 0 {
			return report, unfinishedCheckIssue()
		}
		return report, nil
	}
	rendered, err := view.RenderScene(ctx, id, stems, progress)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return sceneDeliveryCommandResult{rendered, next("listen", rendered.Ref)}, nil
}

func unfinishedCheckIssue() *diagnostic {
	return problem("UNFINISHED_SCENE", "The target contains unfinished scene work.", "Use cue next to place the sounds or record the current script.")
}
