package entry

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	takesUsage               = "cue [--project DIR] takes SCENE"
	keepPerformanceUsage     = takesUsage + " --keep NAME REF --reason TEXT"
	comparePerformancesUsage = takesUsage + " --compare REF:START_MS:END_MS ... [--page N|--out FILE]"
	replayPerformanceUsage   = takesUsage + " --compare NAME [--page N|--out FILE]"
	selectRecordingUsage     = takesUsage + " --select TAKE --base REV --reason TEXT"
	restorePerformanceUsage  = takesUsage + " --restore NAME --from CURRENT_NAME"
)

func (handles audioHandles) takes(p *project.Project, scene string, args []string) (any, *commandError) {
	if len(args) == 0 {
		catalog, err := p.Performances(scene)
		if err != nil {
			return nil, performanceError(err)
		}
		return catalog, nil
	}
	switch args[0] {
	case "--keep":
		if len(args) == 5 && args[3] == "--reason" {
			identity, performance, err := p.KeepPerformance(scene, args[1], args[2], args[4])
			if err != nil {
				return nil, performanceError(err)
			}
			return struct {
				projectResult
				project.Performance
			}{projectResult{identity, scopedArgs(p.RootPath(), "takes", scene)}, performance}, nil
		}
	case "--compare":
		return handles.comparePerformances(p, scene, args[1:])
	case "--select":
		if len(args) == 6 && args[2] == "--base" && args[4] == "--reason" {
			identity, event, err := p.SelectRecording(scene, args[1], args[3], args[5])
			return recordingSwitchResult(p, identity, event, err)
		}
	case "--restore":
		if len(args) == 4 && args[2] == "--from" {
			identity, event, err := p.RestorePerformance(scene, args[1], args[3])
			return recordingSwitchResult(p, identity, event, err)
		}
	}
	return nil, takesArgumentError()
}

func recordingSwitchResult(p *project.Project, identity project.Identity, event project.RecordingSwitch, err error) (any, *commandError) {
	if err != nil {
		return nil, performanceError(err)
	}
	return struct {
		projectResult
		Switch project.RecordingSwitch `json:"recording_switch"`
	}{projectResult{identity, scopedArgs(p.RootPath(), "next")}, event}, nil
}

func (handles audioHandles) comparePerformances(p *project.Project, scene string, args []string) (any, *commandError) {
	req := batchRequest{page: 1}
	selectors := args
	if i := slices.IndexFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--") }); i >= 0 {
		selectors = args[:i]
		options := args[i:]
		if len(options) != 2 || options[1] == "" || strings.HasPrefix(options[1], "--") {
			return nil, takesArgumentError()
		}
		switch options[0] {
		case "--page":
			var err error
			req.page, err = strconv.ParseInt(options[1], 10, 64)
			if err != nil || req.page < 1 {
				return nil, invalidReelPage()
			}
		case "--out":
			req.output = options[1]
		default:
			return nil, takesArgumentError()
		}
	}
	if len(selectors) == 0 {
		return nil, takesArgumentError()
	}

	replay := len(selectors) == 1 && !strings.ContainsRune(selectors[0], ':')
	refs := make([]string, len(selectors))
	plan := make([]batchEntry, len(selectors))
	for i, selector := range selectors {
		entry := &plan[i]
		if replay {
			refs[i], entry.subject, entry.label = selector, selector, selector
			continue
		}
		endColon := strings.LastIndexByte(selector, ':')
		if endColon < 0 {
			return nil, invalidPerformanceWindow(selector)
		}
		startColon := strings.LastIndexByte(selector[:endColon], ':')
		if startColon <= 0 {
			return nil, invalidPerformanceWindow(selector)
		}
		ref, start, end := selector[:startColon], selector[startColon+1:endColon], selector[endColon+1:]
		var startErr, endErr error
		entry.start, startErr = strconv.ParseInt(start, 10, 64)
		entry.end, endErr = strconv.ParseInt(end, 10, 64)
		if startErr != nil || endErr != nil || entry.start < 0 || entry.end <= entry.start {
			return nil, invalidPerformanceWindow(ref)
		}
		refs[i], entry.subject = ref, ref
		entry.label = fmt.Sprintf("%s · %d–%d ms", ref, entry.start, entry.end)
	}

	identity, selected, err := p.ComparisonSources(scene, refs, replay)
	if err != nil {
		return nil, performanceError(err)
	}
	retained := make(map[string]project.ReviewSource, len(selected))
	for i, source := range selected {
		plan[i].ref = source.Ref
		retained[source.Ref] = source
	}
	if replay {
		plan[0].end = selected[0].DurationMS
	}
	query := scopedArgs(p.RootPath(), append([]string{"takes", scene, "--compare"}, selectors...)...)
	return handles.playBatchReel(p, &identity, retained, plan, req, query)
}

func invalidPerformanceWindow(ref string) *commandError {
	return invalidBatchRange(ref, "Use REF:START_MS:END_MS with 0 <= START_MS < END_MS in whole milliseconds.")
}

func takesArgumentError() *commandError {
	return &commandError{Code: "USAGE", Message: "Choose one takes operation with its required arguments.", Hint: "Run cue help takes for usage."}
}

func performanceError(err error) *commandError {
	var problem *project.SceneProblem
	if !errors.As(err, &problem) {
		return projectError(err)
	}
	diagnostic := &commandError{Message: err.Error(), Subject: problem.Subject}
	switch {
	case errors.Is(err, project.ErrPerformanceMissing):
		diagnostic.Code = "PERFORMANCE_NOT_FOUND"
		diagnostic.Hint = "Run cue takes SCENE for performance refs, edit history, and names. Use a saved name for full playback."
	case errors.Is(err, project.ErrPerformanceAmbiguous):
		diagnostic.Code = "AMBIGUOUS_PERFORMANCE_REF"
		diagnostic.Hint = "Run cue takes SCENE and choose an unambiguous name or short ref."
	case errors.Is(err, project.ErrPerformanceName):
		diagnostic.Code = "INVALID_PERFORMANCE_NAME"
		diagnostic.Hint = "Choose a nonblank UTF-8 name without colons or an opening double hyphen. Use current to refer to the raw selection."
	case errors.Is(err, project.ErrPerformanceReason):
		diagnostic.Code = "PERFORMANCE_REASON_REQUIRED"
		diagnostic.Hint = "Use --reason TEXT to explain why this performance should be kept."
	case errors.Is(err, project.ErrPerformanceConflict):
		diagnostic.Code = "PERFORMANCE_NAME_CONFLICT"
		diagnostic.Hint = "Choose a fresh name or retry with the same performance and reason."
	case errors.Is(err, project.ErrRecordingSwitch):
		diagnostic.Code = "RECORDING_SWITCH_CONFLICT"
		diagnostic.Hint = "Review the current script, take, and sound jobs with cue takes SCENE and cue status SCENE. For restore, use the name of the current script and take with --from."
	case errors.Is(err, project.ErrSelectionReason):
		diagnostic.Code = "SELECTION_REASON_REQUIRED"
		diagnostic.Hint = "Supply a nonblank --reason TEXT for the selection."
	case errors.Is(err, project.ErrSceneRevision):
		diagnostic.Code = "SCENE_REVISION_NOT_FOUND"
		diagnostic.Hint = "Use cue takes SCENE to check the saved script revision and recover the historical document before retrying."
	case errors.Is(err, project.ErrReviewSource):
		return staleTakeSource(problem.Subject)
	default:
		diagnostic = projectError(err)
		diagnostic.Subject = problem.Subject
	}
	return diagnostic
}
