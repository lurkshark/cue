package entry

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type referenceRequest struct {
	file, voice, purpose, base, reason string
	permit, withdraw, casting          bool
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
	var impact project.ImpactSummary
	var err error
	switch {
	case req.withdraw:
		identity, impact, err = p.WithdrawGenerationReference(req.voice, req.base, req.reason)
	case req.casting || strings.HasPrefix(req.file, project.TakePrefix):
		source := req.file
		if req.casting && !strings.HasPrefix(source, project.JobPrefix) {
			return nil, &commandError{Code: "INVALID_AUDITION_JOB", Subject: source, Message: "Expected an audition job reference.", Hint: "Use the job reference returned by cue import audition."}
		}
		identity, impact, err = p.AttachAuditionReference(req.voice, source, req.purpose, req.permit)
	case req.purpose == "generation":
		identity, impact, err = p.PermitGenerationReference(req.voice, req.file)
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
			return nil, projectCommandError(err)
		}
	}
	ref := project.VoicePrefix + req.voice
	var generationImpact *project.ImpactSummary
	if req.withdraw || req.purpose == "generation" {
		generationImpact = &impact
	}
	return struct {
		projectResult
		Ref    string                 `json:"ref"`
		Impact *project.ImpactSummary `json:"impact,omitempty"`
	}{projectResult{identity, scopedArgs(override, "show", ref)}, ref, generationImpact}, nil
}
