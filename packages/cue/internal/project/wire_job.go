package project

import (
	"encoding/base64"
	"errors"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrWireReferences = errors.New("references exceed fal Seed limits")

const (
	wireAudioFormat     = "mp3"
	falMaxReferences    = 6
	falMaxReferenceSize = 15_000_000
)

type wireJob struct {
	RequestSummary
	Via      string `json:"via"`
	Endpoint string `json:"endpoint,omitempty"`
	Body     any    `json:"body"`
}

type openRouterSpeechBody struct {
	Model           string                `json:"model"`
	Input           any                   `json:"input"`
	ResponseFormat  string                `json:"response_format"`
	Provider        openRouterProvider    `json:"provider"`
	InputReferences []openRouterReference `json:"input_references,omitempty"`
}

type openRouterProvider struct {
	Only []string `json:"only"`
}

type openRouterReference struct {
	Type       string `json:"type"`
	InputAudio struct {
		Data string `json:"data"`
	} `json:"input_audio"`
}

type falSeedBody struct {
	Prompt       string   `json:"prompt"`
	OutputFormat string   `json:"output_format"`
	AudioURLs    []string `json:"audio_urls,omitempty"`
}

func encodeWireJob(request CompiledRequest) (wireJob, error) {
	job := wireJob{RequestSummary: request.RequestSummary, Via: request.Via}
	route := request.route
	if route.Adapter == drama && request.Via == openRouter && request.Model == dramaModel && route.Supplier == dramaCompany {
		job.Body = openRouterSpeechBody{
			Model: request.Model, Input: request.Turns, ResponseFormat: wireAudioFormat,
			Provider: openRouterProvider{Only: []string{route.Supplier}},
		}
		return job, nil
	}
	if route.Supplier == seedCompany {
		switch route.Adapter {
		case seedScene, seedSound, seedAudition, seedLineTest:
			switch {
			case request.Via == openRouter && request.Model == seedModel:
				job.Body = openRouterSeedBody(request)
				return job, nil
			case request.Via == fal && request.Model == falModel:
				body, err := encodeFalSeedBody(request)
				if err != nil {
					return wireJob{}, err
				}
				job.Endpoint, job.Body = falModel, body
				return job, nil
			}
		}
	}
	return wireJob{}, sceneProblem(ErrInvalidStrategy, request.Job, "the provider, model, supplier, and adapter do not form a supported wire route")
}

func openRouterSeedBody(request CompiledRequest) openRouterSpeechBody {
	body := openRouterSpeechBody{
		Model: request.Model, Input: request.Prompt, ResponseFormat: wireAudioFormat,
		Provider: openRouterProvider{Only: []string{request.route.Supplier}},
	}
	for _, ref := range request.References {
		attachment := openRouterReference{Type: "input_audio"}
		attachment.InputAudio.Data = wavDataURI(ref.Data)
		body.InputReferences = append(body.InputReferences, attachment)
	}
	return body
}

func encodeFalSeedBody(request CompiledRequest) (falSeedBody, error) {
	if len(request.References) > falMaxReferences {
		return falSeedBody{}, sceneProblem(ErrWireReferences, request.Job, "fal Seed accepts up to six generation references")
	}
	body := falSeedBody{Prompt: request.Prompt, OutputFormat: wireAudioFormat}
	for _, ref := range request.References {
		// Compiled reference frames are measured from the verified 48 kHz WAV.
		if ref.frames < 2*media.StereoRate || ref.frames > 30*media.StereoRate {
			return falSeedBody{}, sceneProblem(ErrWireReferences, ref.Voice, "the reference WAV must be 2–30 seconds for fal Seed")
		}
		if len(ref.Data) > falMaxReferenceSize {
			return falSeedBody{}, sceneProblem(ErrWireReferences, ref.Voice, "the reference WAV exceeds 15,000,000 bytes for fal Seed")
		}
		body.AudioURLs = append(body.AudioURLs, wavDataURI(ref.Data))
	}
	return body, nil
}

func wavDataURI(data []byte) string {
	return "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(data)
}
