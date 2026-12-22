package entry

import (
	"errors"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const reviewTimingUsage = "cue [--project DIR] review SCENE --timing [SOUND_ID LINE_ID [--sound-ms N] [--line-ms N]]"

type timingLine struct {
	project.TimingPosition
	Text string `json:"text"`
}

func parseReviewTiming(args []string) (*project.TimingSelection, *commandError) {
	if len(args) == 0 {
		return nil, nil
	}
	usage := &commandError{Code: "USAGE", Message: "Supply a sound cue ID and a dialogue cue ID, with each timing override at most once.",
		Hint: "Use " + reviewTimingUsage + "."}
	if len(args) < 2 || args[0] == "" || args[1] == "" || strings.HasPrefix(args[0], "--") || strings.HasPrefix(args[1], "--") {
		return nil, usage
	}
	selection := &project.TimingSelection{Sound: args[0], Line: args[1]}
	for args = args[2:]; len(args) > 0; args = args[2:] {
		flag, cue, dest := args[0], selection.Sound, &selection.SoundMS
		switch flag {
		case "--sound-ms":
		case "--line-ms":
			cue, dest = selection.Line, &selection.LineMS
		default:
			return nil, usage
		}
		if *dest != nil {
			return nil, usage
		}
		if len(args) > 1 {
			if ms, err := strconv.ParseInt(args[1], 10, 64); err == nil && ms >= 0 {
				*dest = &ms
				continue
			}
		}
		return nil, invalidTimingRange(cue, "Use a nonnegative whole millisecond for "+flag+".")
	}
	return selection, nil
}

func invalidTimingRange(cue, message string) *commandError {
	return &commandError{Code: "INVALID_TIMING_RANGE", Subject: cue, Message: message,
		Hint: "Use cue status SCENE to find the selected performance and cue show take:ID to check its duration. Choose a whole millisecond that identifies a frame before EOF."}
}

func reviewTiming(p *project.Project, scene string, args []string) (any, *commandError) {
	selection, diagnostic := parseReviewTiming(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	timing, err := p.ReviewTiming(scene, selection)
	if err != nil {
		return nil, timingError(err)
	}
	root := p.RootPath()
	if selection == nil {
		next := scopedArgs(root, "show", timing.Scene)
		guidance := "Open the scene document to review its script."
		if len(timing.Sounds) != 0 {
			next = scopedArgs(root, "review", timing.Scene, "--timing", "<sound_id>", "<line_id>")
			guidance = "Replace <sound_id> with a listed cue ID and <line_id> with the dialogue cue ID to compare."
		}
		return struct {
			projectResult
			Scene       string                `json:"scene"`
			Sounds      []project.TimingSound `json:"sounds"`
			Guidance    string                `json:"guidance"`
			IssueReport *issueReport          `json:"issue_report"`
		}{projectResult{timing.Identity, next}, timing.Scene, timing.Sounds, guidance,
			newIssueReport(root, timing.Scene, timing.Take.Ref, timing.Take.Digest)}, nil
	}
	return timingPairResult(root, timing), nil
}

func timingError(err error) *commandError {
	var problem *project.SceneProblem
	if !errors.As(err, &problem) {
		return projectError(err)
	}
	switch {
	case errors.Is(err, project.ErrTimingCue):
		return &commandError{Code: "INVALID_TIMING_CUE", Subject: problem.Subject, Message: err.Error(),
			Hint: "Run cue review SCENE --timing to find sound cues and neighboring dialogue IDs."}
	case errors.Is(err, project.ErrTimingRange):
		return invalidTimingRange(problem.Subject, err.Error())
	default:
		diagnostic := projectError(err)
		diagnostic.Subject = problem.Subject
		return diagnostic
	}
}

func timingPairResult(root string, timing project.TimingReview) any {
	plan := timingPlan(timing.Take, timing.Sound, timing.Line)
	next := scopedArgs(root, "next")
	guidance := "Import the scene's performance take to compare positions on its raw clock."
	var stage string
	if timing.Take.Ref != "" {
		stage = project.RawReviewStage
		next = scopedArgs(root, "review", timing.Take.Ref)
		guidance = "Use raw review to locate the events by ear."
	}
	if len(plan) > 0 {
		next = scopedArgs(root, "listen", "--batch", "-")
		guidance = "Supply the plan array on stdin and audition the excerpts to verify the timing and sound identity by ear."
	}
	var offset *int64
	if timing.Sound.StartMS != nil && timing.Line.StartMS != nil {
		difference := *timing.Line.StartMS - *timing.Sound.StartMS
		offset = &difference
	} else if timing.Take.Ref != "" {
		guidance += " Use --sound-ms or --line-ms to supply a missing position in the raw take."
	}
	return struct {
		projectResult
		Scene            string                 `json:"scene"`
		Ref              string                 `json:"ref,omitempty"`
		Stage            string                 `json:"stage,omitempty"`
		Digest           string                 `json:"digest,omitempty"`
		Sound            project.TimingPosition `json:"sound"`
		Line             timingLine             `json:"line"`
		LineMinusSoundMS *int64                 `json:"line_minus_sound_ms"`
		Plan             []windowsPlanEntry     `json:"plan"`
		Guidance         string                 `json:"guidance"`
		IssueReport      *issueReport           `json:"issue_report"`
	}{
		projectResult: projectResult{timing.Identity, next}, Scene: timing.Scene,
		Ref: timing.Take.Ref, Stage: stage, Digest: timing.Take.Digest, Sound: timing.Sound,
		Line:             timingLine{timing.Line, timing.LineText},
		LineMinusSoundMS: offset, Plan: plan, Guidance: guidance,
		IssueReport: newIssueReport(root, timing.Scene, timing.Take.Ref, timing.Take.Digest),
	}
}

func timingPlan(take project.Take, sound, line project.TimingPosition) []windowsPlanEntry {
	const beforeMS, afterMS = 500, 2500
	plan := make([]windowsPlanEntry, 0, 2)
	for _, position := range []project.TimingPosition{sound, line} {
		if position.StartMS != nil {
			point := *position.StartMS
			plan = append(plan, windowsPlanEntry{Ref: take.Ref, Label: position.Cue, AnalysisSpan: media.AnalysisSpan{
				StartMS: max(0, point-beforeMS), EndMS: point + min(afterMS, take.DurationMS-point),
			}})
		}
	}
	if len(plan) == 2 {
		if plan[1].StartMS < plan[0].StartMS {
			plan[0], plan[1] = plan[1], plan[0]
		}
		if plan[0].EndMS >= plan[1].StartMS {
			plan[0].EndMS = max(plan[0].EndMS, plan[1].EndMS)
			plan[0].Label += " · " + plan[1].Label
			return plan[:1]
		}
	}
	return plan
}
