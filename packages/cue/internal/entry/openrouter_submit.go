package entry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const openRouterSpeech = "https://openrouter.ai/api/v1/audio/speech"

func submitOpenRouter(p *project.Project, override string, sub project.ProviderSubmission, key string, transport http.RoundTripper) (any, *commandError) {
	delivery, diagnostic := sendOpenRouterSpeech(transport, key, sub.Ref, sub.Body)
	if diagnostic == nil {
		identity, attempt, err := p.AcceptProviderDelivery(sub, delivery.data, delivery.generationID)
		if err == nil {
			return providerSubmissionResult(override, identity, attempt), nil
		}
		if errors.Is(err, project.ErrSubmissionAudio) {
			diagnostic = openRouterDeliveryError(sub.Ref, "OPENROUTER_INVALID_AUDIO", "OpenRouter did not deliver a complete, nonsilent MP3.")
		} else {
			diagnostic = openRouterDeliveryError(sub.Ref, "OPENROUTER_RECORDING_STORE_FAILED", "Cue could not finish recording the verified delivery in the project.")
		}
	}
	return submissionFailure(p, override, diagnostic, delivery.httpStatus, delivery.generationID, delivery.rejected)
}

func openRouterKey(getenv func(string) string) string {
	return providerKey(getenv, "OPENROUTER_API_KEY")
}

type openRouterSpeechResponse struct {
	data         []byte
	generationID *string
	httpStatus   *int
	rejected     bool
}

func sendOpenRouterSpeech(transport http.RoundTripper, key, ref string, body []byte) (openRouterSpeechResponse, *commandError) {
	ctx, cancel := context.WithTimeout(context.Background(), speechDeadline)
	defer cancel()
	var delivery openRouterSpeechResponse
	failure := func(code, message string) (openRouterSpeechResponse, *commandError) {
		return delivery, openRouterDeliveryError(ref, code, message)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openRouterSpeech, bytes.NewReader(body))
	if err != nil {
		return failure("OPENROUTER_UNAVAILABLE", "Cue could not prepare the speech request.")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	// RoundTrip sends directly through the supplied transport without following redirects.
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	var invalidGenerationID bool
	if resp != nil {
		delivery.httpStatus = &resp.StatusCode
		delivery.rejected = resp.StatusCode >= 400 && resp.StatusCode < 600
		for _, id := range resp.Header.Values("X-Generation-Id") {
			if strings.TrimSpace(id) == "" || strings.Contains(id, key) ||
				delivery.generationID != nil && id != *delivery.generationID {
				invalidGenerationID = true
				delivery.generationID = nil
				break
			}
			delivery.generationID = &id
		}
	}
	switch {
	case delivery.rejected && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden):
		return failure("OPENROUTER_AUTH_REJECTED", "OpenRouter rejected OPENROUTER_API_KEY.")
	case delivery.rejected:
		return failure("OPENROUTER_RESPONSE_FAILED", fmt.Sprintf("OpenRouter speech returned HTTP %d.", resp.StatusCode))
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_TIMEOUT", "The OpenRouter speech request timed out.")
	case err != nil || resp == nil:
		return failure("OPENROUTER_UNAVAILABLE", "Cue could not complete the OpenRouter speech request.")
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return failure("OPENROUTER_REDIRECT", "OpenRouter returned a redirect.")
	case resp.StatusCode != http.StatusOK:
		return failure("OPENROUTER_RESPONSE_FAILED", fmt.Sprintf("OpenRouter speech returned HTTP %d.", resp.StatusCode))
	case invalidGenerationID:
		return failure("OPENROUTER_INVALID_RESPONSE", "OpenRouter supplied an invalid or conflicting generation ID.")
	}
	var diagnostic *commandError
	delivery.data, diagnostic = readProviderMP3(ctx, resp, "OpenRouter", func(code, message string) *commandError {
		return openRouterDeliveryError(ref, "OPENROUTER_"+code, message)
	})
	return delivery, diagnostic
}

func openRouterDeliveryError(ref, code, message string) *commandError {
	return &commandError{Code: code, Message: message, Subject: ref,
		Hint: "Run cue recover " + ref + " to check for a complete local delivery. Reconcile the retained hold with the provider if recovery cannot finish."}
}
