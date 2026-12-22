package entry

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const auditionUsage = "cue [--project DIR] audition SCENE DRAFT [CUE] [--at-ms N] [--gain-db N] [--offset-ms N] [--hold-ms N]"

func auditionRefinement(args []string) (project.AuditionRefinement, *commandError) {
	var refinement project.AuditionRefinement
	invalid := func(message string) (project.AuditionRefinement, *commandError) {
		return refinement, &commandError{Code: "USAGE", Message: message, Hint: auditionUsage}
	}
	if len(args) == 0 {
		return refinement, nil
	}
	if args[0] == "" || strings.HasPrefix(args[0], "--") {
		return invalid("Supply a cue ID before the refinement flags.")
	}
	refinement.Cue = args[0]
	args = args[1:]
	if len(args)%2 != 0 {
		return invalid("Supply a numeric value for each refinement flag.")
	}
	seen := make(map[string]bool)
	for i := 0; i < len(args); i += 2 {
		flag, value := args[i], args[i+1]
		if seen[flag] {
			return invalid("Supply each refinement flag once.")
		}
		seen[flag] = true
		switch flag {
		case "--gain-db":
			gain, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(gain) || math.IsInf(gain, 0) {
				return invalid("Use a finite number for --gain-db.")
			}
			refinement.GainDB = &gain
		case "--at-ms", "--hold-ms", "--offset-ms":
			ms, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return invalid("Use whole milliseconds for " + flag + ".")
			}
			switch flag {
			case "--at-ms":
				refinement.AtMS = &ms
			case "--hold-ms":
				refinement.HoldMS = &ms
			case "--offset-ms":
				refinement.OffsetMS = &ms
			}
		default:
			return invalid("Unknown audition flag " + flag + ".")
		}
	}
	return refinement, nil
}

func auditionScene(override string, args []string, handles audioHandles) (any, *commandError) {
	if len(args) < 2 || args[0] == "" || args[1] == "" || strings.HasPrefix(args[0], "--") || strings.HasPrefix(args[1], "--") {
		return nil, &commandError{Code: "USAGE", Message: "Audition requires a scene and a draft file.", Hint: auditionUsage}
	}
	refinement, diagnostic := auditionRefinement(args[2:])
	if diagnostic != nil {
		return nil, diagnostic
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	scene, path := args[0], args[1]
	mix, err := p.PrepareSceneMix(scene, path, false, refinement)
	if err != nil {
		return nil, projectCommandError(err)
	}
	layered, err := mix.LayeredAudition(refinement.Cue)
	if err != nil {
		return nil, projectCommandError(err)
	}
	if layered != nil {
		return layeredAuditionResult(p, override, scene, path, mix, layered, handles), nil
	}
	result, err := auditionMix(mix, refinement.Cue, scopedArgs(override, "render", scene, path))
	if err != nil {
		return nil, projectCommandError(err)
	}
	return result, nil
}

type layeredPlaybackWindow struct {
	project.LayeredAuditionWindow
	SampleRate int      `json:"sample_rate"`
	Channels   int      `json:"channels"`
	DurationMS int64    `json:"duration_ms"`
	AudioURL   string   `json:"audio_url,omitempty"`
	Handle     string   `json:"handle,omitempty"`
	ExpiresAt  int64    `json:"expires_at,omitempty"`
	ListenArgs []string `json:"listen_args,omitempty"`
}

func layeredAuditionResult(p *project.Project, override, scene, path string, mix project.SceneMix, audition *project.LayeredAudition, handles audioHandles) any {
	windows := make([]layeredPlaybackWindow, 0, len(audition.Windows))
	inlineBytes := 0
	for _, window := range audition.Windows {
		duration := media.DurationMS(window.OutputEnd-window.OutputStart, media.StereoRate)
		reply := layeredPlaybackWindow{LayeredAuditionWindow: window, SampleRate: media.StereoRate, Channels: 2, DurationMS: duration}
		wav := window.Audio.WAV()
		payload := len(wavDataURL) + base64.StdEncoding.EncodedLen(len(wav))
		if inlineBytes+payload > reelInlineLimit && handles.cacheDir() != "" {
			handle := audioHandlePrefix + rand.Text()
			expires := handles.now().Add(audioHandleLifetime).UnixMilli()
			result := listenResult{Identity: &mix.Identity, Label: window.Cue, Stage: string(project.MixPreview), DurationMS: duration,
				SourceSampleRate: media.StereoRate, SampleRate: media.StereoRate, Channels: 2, Guidance: listenGuidance,
				StartFrame: window.OutputStart, EndFrame: window.OutputEnd}
			receipt := playbackReceipt{listenResult: result, Source: []byte(p.RootPath()), ExpiresAt: expires}
			if handles.savePreviewWAV(handle, receipt, wav) == nil {
				reply.Handle, reply.ExpiresAt = handle, expires
				reply.ListenArgs = scopedArgs(override, "listen", handle, "--out", "<path>")
			}
		}
		if reply.Handle == "" {
			reply.AudioURL = wavDataURL + base64.StdEncoding.EncodeToString(wav)
			inlineBytes += payload
		}
		windows = append(windows, reply)
	}
	guidance := listenGuidance
	if audition.Draft != nil {
		path = "<draft>"
		guidance = "Save the refined draft object to <draft> before rendering. " + guidance
	}
	return struct {
		projectResult
		project.MixSource
		Stage      project.MixStage        `json:"stage"`
		Clock      string                  `json:"clock"`
		SampleRate int                     `json:"sample_rate"`
		Channels   int                     `json:"channels"`
		Draft      json.RawMessage         `json:"draft,omitempty"`
		Windows    []layeredPlaybackWindow `json:"windows"`
		Guidance   string                  `json:"guidance"`
	}{projectResult{mix.Identity, scopedArgs(override, "render", scene, path)}, mix.MixSource, project.MixPreview, "chapter",
		media.StereoRate, 2, audition.Draft, windows, guidance}
}
