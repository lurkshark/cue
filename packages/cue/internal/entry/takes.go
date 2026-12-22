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
)

func takes(p *project.Project, scene string, args []string) (any, *commandError) {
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
		return comparePerformances(p, scene, args[1:])
	}
	return nil, takesArgumentError()
}

func comparePerformances(p *project.Project, scene string, args []string) (any, *commandError) {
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
		ref, bounds, _ := strings.Cut(selector, ":")
		refs[i] = ref
		entry := &plan[i]
		entry.subject, entry.label = ref, ref
		if replay {
			continue
		}
		start, end, _ := strings.Cut(bounds, ":")
		var startErr, endErr error
		entry.start, startErr = strconv.ParseInt(start, 10, 64)
		entry.end, endErr = strconv.ParseInt(end, 10, 64)
		if ref == "" || startErr != nil || endErr != nil || entry.start < 0 || entry.end <= entry.start {
			return nil, invalidBatchRange(ref, "Use REF:START_MS:END_MS with 0 <= START_MS < END_MS in whole milliseconds.")
		}
		entry.label = fmt.Sprintf("%s · %d–%d ms", ref, entry.start, entry.end)
	}

	identity, selected, err := p.ComparisonTakes(scene, refs, replay)
	if err != nil {
		return nil, performanceError(err)
	}
	retained := make(map[string]project.Take, len(selected))
	for i, take := range selected {
		plan[i].ref = take.Ref
		retained[take.Ref] = take
	}
	if replay {
		plan[0].end = selected[0].DurationMS
	}
	query := scopedArgs(p.RootPath(), append([]string{"takes", scene, "--compare"}, selectors...)...)
	return playBatchReel(p, &identity, retained, plan, req, query)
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
		diagnostic.Hint = "Run cue takes SCENE for performance refs and names. Use a saved name to replay the whole take."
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
		diagnostic.Hint = "Choose a fresh name or retry with the same take and reason."
	case errors.Is(err, project.ErrReviewSource):
		return staleTakeSource(problem.Subject)
	default:
		diagnostic = projectError(err)
		diagnostic.Subject = problem.Subject
	}
	return diagnostic
}
