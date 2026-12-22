package entry

import (
	"bytes"
	"encoding/base64"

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
	case "audition":
		return len(args) == 3 || len(args) == 4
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
	mix, err := p.PrepareSceneMix(scene, draft, command == "audition", len(args) == 4 && command == "render")
	if err != nil {
		return nil, err
	}
	switch command {
	case "audition":
		var join string
		if len(args) == 4 {
			join = args[3]
		}
		return auditionMix(mix, join, scopedArgs(override, "render", scene, draft))
	default:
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
}

func auditionMix(mix project.SceneMix, join string, next []string) (any, error) {
	var wav bytes.Buffer
	window, err := mix.Audition(&wav, join)
	if err != nil {
		return nil, err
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
		wavDataURL + base64.StdEncoding.EncodeToString(wav.Bytes()), listenGuidance,
	}, nil
}
