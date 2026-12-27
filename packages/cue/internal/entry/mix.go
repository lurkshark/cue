package entry

import (
	"bytes"

	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func validMixArgs(args []string) bool {
	for _, arg := range args[1:] {
		if arg == "" {
			return false
		}
	}
	switch args[0] {
	case "master":
		return len(args) == 2
	case "suggest":
		return (len(args) == 2 || len(args) == 3) && !strings.HasPrefix(args[1], "--") &&
			(len(args) == 2 || !strings.HasPrefix(args[2], "--"))
	case "render":
		if len(args) > 1 && args[1] == "--stems" {
			return false
		}
		if len(args) == 4 {
			return args[2] != "--stems" && args[3] == "--stems"
		}
		return len(args) == 2 || len(args) == 3 && args[2] != "--stems"
	default:
		return len(args) == 2 || len(args) == 3
	}
}

func runMixCommand(p *project.Project, override string, args []string) (any, error) {
	command, scene := args[0], args[1]
	var draft string
	if len(args) > 2 {
		draft = args[2]
	}
	if command == "suggest" {
		suggestion, err := p.SuggestGaps(scene, draft)
		return struct {
			projectResult
			project.GapSuggestions
			Guidance string `json:"guidance"`
		}{projectResult{suggestion.Identity, scopedArgs(override, "mix-check", scene, "<draft>")}, suggestion,
			"Save the draft object to <draft> and check or audition it. For uncertain effects, listen to the candidate silences and add a manual insert to the draft. Estimated cuts are provisional."}, err
	}
	if command == "mix-check" {
		identity, report, err := p.CheckSceneMix(scene, draft)
		if err != nil {
			return nil, err
		}
		next := scopedArgs(override, "master", scene)
		if draft != "" {
			next = scopedArgs(override, "render", scene, draft)
		} else if report.MixRef != "" {
			next = scopedArgs(override, "review", report.MixRef)
		}
		return struct {
			projectResult
			project.MixReport
		}{projectResult{identity, next}, report}, nil
	}
	mix, err := p.PrepareSceneMix(scene, draft, len(args) == 4, project.AuditionRefinement{})
	if err != nil {
		return nil, err
	}
	stage := project.MixRender
	if command == "master" {
		stage = project.MixMaster
	} else if draft != "" {
		stage = project.MixPreview
	}
	artifact, err := p.SaveSceneMix(mix, stage)
	next := scopedArgs(override, "export", artifact.Ref, "<path>")
	return struct {
		projectResult
		project.MixArtifacts
		Guidance string `json:"guidance"`
	}{projectResult{mix.Identity, next}, artifact, "Replace <path> with a fresh WAV path to export this render."}, err
}

func (handles audioHandles) auditionMix(mix project.SceneMix, join string, next []string) (any, *commandError) {
	var wav bytes.Buffer
	window, err := mix.Audition(&wav, join)
	if err != nil {
		return nil, projectCommandError(err)
	}
	saved, problem := handles.savePlayback(wav.Bytes())
	if problem != nil {
		return nil, problem
	}
	return struct {
		projectResult
		project.MixSource
		project.MixAudition
		Stage      project.MixStage `json:"stage"`
		SampleRate int              `json:"sample_rate"`
		Channels   int              `json:"channels"`
		DurationMS int64            `json:"duration_ms"`
		AudioURL   string           `json:"audio_url"`
		Guidance   string           `json:"guidance"`
	}{
		projectResult{mix.Identity, next}, mix.MixSource, window, project.MixPreview, media.StereoRate, 2,
		media.DurationMS(window.OutputEnd-window.OutputStart, media.StereoRate),
		saved, listenGuidance,
	}, nil
}
