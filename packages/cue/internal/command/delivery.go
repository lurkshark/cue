package command

import (
	"context"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const checkUsage = "cue check [program | scene:ID ...]"
const renderUsage = "cue render [program | scene:ID ...] [--stems]"

type deliveryCommandResult struct {
	project.Identity
	Ref              string                            `json:"ref,omitempty"`
	Program          *project.ProgramManifest          `json:"program,omitempty"`
	Problems         *[]project.ProgramProblem         `json:"problems,omitempty"`
	ChapterArtifacts map[string]project.MixArtifactRef `json:"chapter_artifacts,omitempty"`
	Checks           []any                             `json:"checks,omitempty"`
	Renders          []any                             `json:"renders,omitempty"`
	NextArgs         []string                          `json:"next_args,omitempty"`
	Error            *diagnostic                       `json:"error,omitempty"`
}

func deliveryCommand(root, verb string, args []string) (any, *diagnostic) {
	keep := verb == "render"
	syntax := checkUsage
	if keep {
		syntax = renderUsage
	}
	if len(args) == 0 {
		args = []string{"program"}
	}
	stems := keep && args[len(args)-1] == "--stems"
	if stems {
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		return nil, usage("Use " + syntax + ".")
	}
	for _, ref := range args {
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
	if len(args) == 1 {
		result, _, issue := deliveryResult(p, root, args[0], keep, stems)
		return result, issue
	}
	result := deliveryCommandResult{}
	var failure *diagnostic
	for _, ref := range args {
		entry, identity, issue := deliveryResult(p, root, ref, keep, stems)
		if result.Project == "" {
			result.Identity = identity
		}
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
			result.Renders = append(result.Renders, entry)
		} else {
			result.Checks = append(result.Checks, entry)
		}
	}
	return result, failure
}

func deliveryResult(p *project.Project, root, ref string, keep, stems bool) (any, project.Identity, *diagnostic) {
	ctx := context.Background()
	next := func(args ...string) []string {
		if root != "" {
			return append([]string{"--project", root}, args...)
		}
		return args
	}
	if ref == "program" {
		report, artifact, err := p.InspectDelivery(ctx, keep)
		result := deliveryCommandResult{
			Identity: report.Identity, Program: &report.ProgramManifest, Problems: &report.Problems,
			Ref: artifact.Ref, ChapterArtifacts: artifact.ChapterArtifacts,
		}
		if err != nil {
			return result, report.Identity, scriptDiagnostic(err)
		}
		result.NextArgs = next("render", "program")
		if keep {
			result.NextArgs = next("listen", artifact.Ref)
		}
		return result, report.Identity, nil
	}
	id := strings.TrimPrefix(ref, project.ScenePrefix)
	if !keep {
		report, err := p.VerifySelectedRecordings(id)
		if err != nil {
			return nil, project.Identity{}, scriptDiagnostic(err)
		}
		return report, report.Identity, recordingCheckIssue(&report)
	}
	rendered, err := p.RenderScene(ctx, id, stems)
	if err != nil {
		return nil, project.Identity{}, scriptDiagnostic(err)
	}
	return struct {
		project.RenderedScene
		NextArgs []string `json:"next_args"`
	}{rendered, next("listen", rendered.Ref)}, rendered.Identity, nil
}
