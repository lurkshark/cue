package command

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const listenUsage = "cue listen REF|ID [--page N] [--start MS --end MS] [--stereo] [--scene ID | --stem NAME]"
const decisionUsage = "cue attest decision TARGET VERDICT --reason TEXT [--revision REV]"
const attestUsage = "cue attest heard ID --note TEXT | cue attest heard REPORT --withdraw --reason TEXT | " + decisionUsage + " | " + chargeUsage

func listeningCommand(ctx context.Context, root string, args []string, getenv func(string) string, now time.Time, captureAudio func(string, []byte)) (any, *diagnostic) {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return nil, usage("Use " + listenUsage + ".")
	}
	ref := args[0]
	options := project.PlaybackOptions{}
	seen := make(map[string]bool)
	for i := 1; i < len(args); i++ {
		flag := args[i]
		if seen[flag] {
			return nil, usage("Supply " + flag + " only once.")
		}
		seen[flag] = true
		if flag == "--stereo" {
			options.Stereo = true
			continue
		}
		if i+1 >= len(args) {
			return nil, usage("Use " + listenUsage + ".")
		}
		i++
		if flag == "--scene" || flag == "--stem" {
			if args[i] == "" || strings.HasPrefix(args[i], "--") {
				return nil, usage("Choose a scene ID or stem name.")
			}
			if flag == "--scene" {
				options.Scene = args[i]
			} else {
				options.Stem = args[i]
			}
			continue
		}
		number, err := strconv.ParseInt(args[i], 10, 64)
		if err != nil {
			return nil, usage("Supply a whole number for " + flag + ".")
		}
		switch flag {
		case "--start":
			options.StartMS = &number
		case "--end":
			options.EndMS = &number
		case "--page":
			if number < 1 {
				return nil, usage("Use a positive page number.")
			}
			options.Page = number
		default:
			return nil, usage("Use " + listenUsage + ".")
		}
	}
	if (options.Scene != "" || options.Stem != "") && !strings.HasPrefix(ref, project.RenderPrefix) || options.Scene != "" && options.Stem != "" {
		return nil, usage("Select one chapter or stem from a render reference.")
	}
	p, issue := resolveProject(root)
	if issue != nil {
		isProjectRef := strings.HasPrefix(ref, project.ScenePrefix) || strings.HasPrefix(ref, project.TakePrefix) || strings.HasPrefix(ref, project.SoundPrefix) ||
			strings.HasPrefix(ref, project.DeliveryPrefix) || strings.HasPrefix(ref, project.EditPrefix) || strings.HasPrefix(ref, project.RenderPrefix) || ref == "program"
		if issue.Code != "NO_PROJECT" || root != "" || isProjectRef {
			return nil, issue
		}
	}
	if p != nil {
		defer p.Close()
	}
	page, err := p.Listen(ctx, project.NewPlaybackStore(getenv, now), ref, options, captureAudio)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	next := []string{"attest", "heard", page.Audio.ID, "--note", "TEXT"}
	if len(page.MoreArgs) > 0 {
		next = page.MoreArgs
	} else if page.Page < page.Pages && !project.IsAudioID(ref) {
		next = []string{"listen", ref, "--page", strconv.FormatInt(page.Page+1, 10)}
		if options.StartMS != nil {
			next = append(next, "--start", strconv.FormatInt(*options.StartMS, 10))
		}
		if options.EndMS != nil {
			next = append(next, "--end", strconv.FormatInt(*options.EndMS, 10))
		}
		if options.Stereo {
			next = append(next, "--stereo")
		}
		if options.Scene != "" {
			next = append(next, "--scene", options.Scene)
		}
		if options.Stem != "" {
			next = append(next, "--stem", options.Stem)
		}
	} else if p == nil {
		next = []string{"help", "listen"}
	}
	if root != "" {
		next = append([]string{"--project", root}, next...)
	}
	return struct {
		project.PlaybackPage
		NextArgs []string `json:"next_args"`
	}{page, next}, nil
}

func attestCommand(root string, args []string, getenv func(string) string, now time.Time) (any, *diagnostic) {
	if len(args) > 0 && args[0] == "charge" {
		return attestCharge(root, args[1:], now)
	}
	if len(args) > 0 && args[0] == "decision" {
		return attestDecision(root, args[1:], now)
	}
	if len(args) > 0 && args[0] == "heard" && len(args) == 2 && helpFlag(args[1]) {
		page, _ := findHelp("attest")
		return page, nil
	}
	if len(args) < 2 || args[0] != "heard" || args[1] == "" {
		return nil, usage("Use " + attestUsage + ".")
	}
	ref, flags := args[1], args[2:]
	withdraw := len(flags) > 0 && flags[0] == "--withdraw"
	var note string
	switch {
	case withdraw && len(flags) == 1:
	case withdraw && len(flags) == 3 && flags[1] == "--reason":
		note = flags[2]
	case !withdraw && len(flags) == 2 && flags[0] == "--note":
		note = flags[1]
	case len(flags) == 0:
	default:
		return nil, usage("Use " + attestUsage + ".")
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	var id project.Identity
	var report project.HeardReport
	var err error
	ctx := context.Background()
	if withdraw {
		id, report, err = p.WithdrawListening(ctx, ref, note)
	} else {
		id, report, err = p.AttestListening(ctx, project.NewPlaybackStore(getenv, now), ref, note)
	}
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	next := []string{"eval", "project.status()"}
	if root != "" {
		next = append([]string{"--project", root}, next...)
	}
	return struct {
		project.Identity
		Report   project.HeardReport `json:"report"`
		NextArgs []string            `json:"next_args"`
	}{id, report, next}, nil
}

func listeningDiagnostic(err error) *diagnostic {
	switch {
	case errors.Is(err, project.ErrPlaybackStore):
		return problem("PLAYBACK_STORE_FAILED", err.Error(), "Set XDG_CACHE_HOME to a writable, private cache location and retry.")
	case errors.Is(err, project.ErrPlaybackUnavailable):
		return problem("AUDIO_UNAVAILABLE", err.Error(), "Run cue listen on the original reference or rerun the preview to get a new audio ID.")
	case errors.Is(err, project.ErrPlaybackRange):
		return problem("PLAYBACK_RANGE", err.Error(), "Choose a page and half-open range within the recording.")
	case errors.Is(err, project.ErrPlaybackFile):
		return problem("INVALID_AUDIO", err.Error(), "Supply a readable PCM16 WAV or MP3 path.")
	case errors.Is(err, project.ErrObservationNotFound):
		return problem("OBSERVATION_NOT_FOUND", err.Error(), "Use cue eval 'project.reports' to find a report ID.")
	case errors.Is(err, project.ErrWithdrawalReason):
		return problem("REASON_REQUIRED", err.Error(), "Provide a nonblank --reason for the withdrawal.")
	case errors.Is(err, project.ErrHeardNote):
		return problem("NOTE_REQUIRED", err.Error(), "Provide a nonblank --note describing what you heard.")
	default:
		return nil
	}
}
