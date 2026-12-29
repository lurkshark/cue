package exchange

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

const (
	wireAudioFormat     = "mp3"
	falMaxReferenceSize = 15_000_000
)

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

type openRouterTurn struct {
	Voice string `json:"voice"`
	Text  string `json:"text"`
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

func BuildSpeechRequest(request SpeechRequest) ([]byte, string, *Failure) {
	var path string
	var body any
	switch {
	case request.Provider == openRouter && request.Model == OpenRouterSeedModel && (request.Supplier == "bytedance" || request.Supplier == "seed"):
		if maxRefs := MaxReferences(request.Provider, request.Model); len(request.References) > maxRefs {
			return nil, "", &Failure{Code: "INVALID_WIRE_REFERENCES", Message: fmt.Sprintf("OpenRouter Seed accepts up to %d generation references", maxRefs)}
		}
		body = openRouterSeedBody(request)
	case request.Provider == openRouter && request.Model == OpenRouterDramaModel && request.Supplier == "fish-audio":
		turns := make([]openRouterTurn, len(request.Turns))
		for i, turn := range request.Turns {
			turns[i] = openRouterTurn(turn)
		}
		body = openRouterSpeechBody{
			Model: request.Model, Input: turns, ResponseFormat: wireAudioFormat,
			Provider: openRouterProvider{Only: []string{request.Supplier}},
		}
	case request.Provider == fal && request.Model == FalSeedModel && request.Supplier == "bytedance":
		seed, failure := encodeFalSeedBody(request)
		if failure != nil {
			return nil, "", failure
		}
		body, path = seed, FalSeedModel
	default:
		return nil, "", &Failure{Code: "INVALID_STRATEGY", Message: "the provider, model, and supplier do not form a supported wire route"}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", &Failure{Code: "INVALID_REQUEST", Message: "Could not encode the speech request."}
	}
	return data, path, nil
}

func openRouterSeedBody(request SpeechRequest) openRouterSpeechBody {
	body := openRouterSpeechBody{
		Model: request.Model, Input: request.Prompt, ResponseFormat: wireAudioFormat,
		Provider: openRouterProvider{Only: []string{request.Supplier}},
	}
	for _, ref := range request.References {
		attachment := openRouterReference{Type: "input_audio"}
		attachment.InputAudio.Data = wavDataURI(ref.WAV)
		body.InputReferences = append(body.InputReferences, attachment)
	}
	return body
}

func encodeFalSeedBody(request SpeechRequest) (falSeedBody, *Failure) {
	failure := func(message string, position int) (falSeedBody, *Failure) {
		return falSeedBody{}, &Failure{Code: "INVALID_WIRE_REFERENCES", Message: message, ReferencePosition: position}
	}
	if len(request.References) > MaxReferences(request.Provider, request.Model) {
		return failure("fal Seed accepts up to six generation references", 0)
	}
	for i, ref := range request.References {
		var problem string
		switch {
		case ref.Duration < 2*time.Second || ref.Duration > 30*time.Second:
			problem = "the reference WAV must be 2–30 seconds for fal Seed"
		case len(ref.WAV) > falMaxReferenceSize:
			problem = "the reference WAV exceeds 15,000,000 bytes for fal Seed"
		}
		if problem != "" {
			if ref.Name != "" {
				problem = fmt.Sprintf("Reference %q: %s", ref.Name, problem)
			}
			return failure(problem, i+1)
		}
	}
	body := falSeedBody{Prompt: request.Prompt, OutputFormat: wireAudioFormat}
	for _, ref := range request.References {
		body.AudioURLs = append(body.AudioURLs, wavDataURI(ref.WAV))
	}
	return body, nil
}

func wavDataURI(data []byte) string {
	return "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(data)
}
