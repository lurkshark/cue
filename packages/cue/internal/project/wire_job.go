package project

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/providers"
)

var ErrWireReferences = errors.New("references exceed fal Seed limits")

type wireJob struct {
	RequestSummary
	Via      string          `json:"via"`
	Endpoint string          `json:"endpoint,omitempty"`
	Body     json.RawMessage `json:"body"`
}

func encodeWireJob(request CompiledRequest) (wireJob, error) {
	invalidRoute := func() error {
		return sceneProblem(ErrInvalidStrategy, request.Job, "the provider, model, supplier, and adapter do not form a supported wire route")
	}
	switch request.route.Adapter {
	case drama:
		if request.Model != dramaModel {
			return wireJob{}, invalidRoute()
		}
	case seedScene, seedSound, seedAudition, seedLineTest:
		if request.Model != seedModel && request.Model != falModel {
			return wireJob{}, invalidRoute()
		}
	default:
		return wireJob{}, invalidRoute()
	}

	speech := providers.SpeechRequest{
		Provider: request.Via,
		Model:    request.Model,
		Supplier: request.route.Supplier,
		Prompt:   request.Prompt,
	}
	for _, turn := range request.Turns {
		speech.Turns = append(speech.Turns, providers.Turn(turn))
	}
	for _, ref := range request.References {
		speech.References = append(speech.References, providers.Reference{
			WAV:      ref.Data,
			Duration: time.Duration(ref.frames) * time.Second / media.StereoRate,
		})
	}
	body, endpoint, failure := providers.BuildSpeechRequest(speech)
	if failure != nil {
		switch failure.Code {
		case "INVALID_STRATEGY":
			return wireJob{}, invalidRoute()
		case "INVALID_WIRE_REFERENCES":
			subject := request.Job
			if pos := failure.ReferencePosition; pos > 0 && pos <= len(request.References) {
				subject = request.References[pos-1].Voice
			}
			return wireJob{}, sceneProblem(ErrWireReferences, subject, failure.Message)
		default:
			return wireJob{}, failure
		}
	}
	return wireJob{RequestSummary: request.RequestSummary, Via: request.Via, Endpoint: endpoint, Body: body}, nil
}
