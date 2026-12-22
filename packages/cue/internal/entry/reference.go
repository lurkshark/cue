package entry

import (
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type referenceRequest struct {
	file, voice, purpose, base, reason string
	permit, withdraw                   bool
}

func parseReference(args []string) (referenceRequest, *commandError) {
	invalid := func(message string) (referenceRequest, *commandError) {
		return referenceRequest{}, &commandError{Code: "USAGE", Message: message, Hint: "Run cue help reference for usage."}
	}
	var req referenceRequest
	if len(args) > 0 && !strings.HasPrefix(args[0], "--") {
		req.file, args = args[0], args[1:]
	}
	values := map[string]*string{
		"--voice": &req.voice, "--purpose": &req.purpose, "--base": &req.base, "--reason": &req.reason,
	}
	seen := make(map[string]bool)
	for len(args) > 0 {
		name := args[0]
		args = args[1:]
		if seen[name] {
			return invalid("Supply each reference flag once.")
		}
		seen[name] = true
		switch name {
		case "--permit-generation":
			req.permit = true
		case "--withdraw-generation":
			req.withdraw = true
		default:
			dest, known := values[name]
			if !known {
				return invalid(fmt.Sprintf("Unknown reference argument %q.", name))
			}
			if len(args) == 0 || args[0] == "" || (name != "--reason" && strings.HasPrefix(args[0], "--")) {
				return invalid("Supply a value for " + name + ".")
			}
			*dest, args = args[0], args[1:]
		}
	}
	if req.voice == "" {
		return invalid("Use --voice ID to select an existing voice card.")
	}
	if req.withdraw {
		if req.base == "" || req.reason == "" || req.file != "" || req.purpose != "" || req.permit {
			return invalid("Use --voice ID --withdraw-generation --base REV --reason TEXT for a withdrawal.")
		}
		return req, nil
	}
	if req.file == "" || (req.purpose != "listening" && req.purpose != "generation") ||
		req.base != "" || req.reason != "" || (req.permit && req.purpose != "generation") {
		return invalid("Supply a file and choose --purpose listening or --purpose generation. Use --permit-generation only for generation.")
	}
	if req.purpose == "generation" && !req.permit {
		return referenceRequest{}, &commandError{
			Code: "GENERATION_PERMISSION_REQUIRED", Message: "Generation attachment requires explicit permission.",
			Hint: "Use --permit-generation only with the producer's permission to use the sample for generation.",
		}
	}
	return req, nil
}

func reference(p *project.Project, override string, req referenceRequest) (any, *commandError) {
	var identity project.Identity
	var err error
	switch {
	case req.withdraw:
		identity, err = p.WithdrawGenerationReference(req.voice, req.base, req.reason)
	case req.purpose == "generation":
		identity, err = p.PermitGenerationReference(req.voice, req.file)
	default:
		identity, err = p.AttachListeningSample(req.voice, req.file)
	}
	if err != nil {
		var inputErr *project.AudioInputError
		switch {
		case errors.As(err, &inputErr):
			return nil, audioError(req.file, inputErr.Err)
		case errors.Is(err, media.ErrWAVTooLarge):
			return nil, &commandError{Code: "REFERENCE_WAV_TOO_LARGE", Message: media.ErrWAVTooLarge.Error(),
				Hint: "Choose a shorter complete take for the generation reference.", Subject: req.file}
		default:
			return nil, projectError(err)
		}
	}
	ref := project.VoicePrefix + req.voice
	return struct {
		projectResult
		Ref string `json:"ref"`
	}{projectResult{identity, scopedArgs(override, "show", ref)}, ref}, nil
}

func compareVoice(p *project.Project, override, id string) (any, *commandError) {
	identity, voice, samples, err := p.CompareVoice(id)
	if err != nil {
		return nil, projectError(err)
	}
	type clip struct {
		Label        string `json:"label"`
		SourceDigest string `json:"source_digest"`
		AudioURL     string `json:"audio_url"`
	}
	clips := make([]clip, 0, len(samples))
	for i, sample := range samples {
		clips = append(clips, clip{
			Label:        fmt.Sprintf("%d. %s", i+1, filepath.Base(sample.SourcePath)),
			SourceDigest: sample.SourceDigest,
			AudioURL:     wavDataURL + base64.StdEncoding.EncodeToString(sample.WAV),
		})
	}
	return struct {
		projectResult
		Ref       string `json:"ref"`
		Character string `json:"character,omitempty"`
		FishID    string `json:"fish_id,omitempty"`
		Clips     []clip `json:"clips"`
	}{projectResult{identity, scopedArgs(override, "show", voice.Ref)}, voice.Ref, voice.Character, voice.FishID, clips}, nil
}
