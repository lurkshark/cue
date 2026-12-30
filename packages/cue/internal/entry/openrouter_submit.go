package entry

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

func submitOpenRouter(p *project.Project, override string, sub project.ProviderSubmission, key string, transport http.RoundTripper) (any, *commandError) {
	client := providers.NewClient(sub.Provider, key, transport)
	data, id, failure := client.OrderSpeech(context.Background(), sub.Body)
	if failure != nil {
		code, message := failure.Code, failure.Message
		if failure.HTTPStatus == http.StatusPartialContent &&
			(code == "OPENROUTER_INVALID_AUDIO" || code == "OPENROUTER_INVALID_RESPONSE") {
			code = "OPENROUTER_RESPONSE_FAILED"
			message = fmt.Sprintf("OpenRouter speech returned HTTP %d.", failure.HTTPStatus)
		}
		diagnostic := openRouterDeliveryError(sub.Ref, code, message)
		diagnostic.FailureReason = failure.Reason
		return submissionFailure(p, override, diagnostic, optionalValue(failure.HTTPStatus), optionalValue(failure.GenerationID), failure.Rejected)
	}

	generationID := optionalValue(id)
	identity, attempt, err := p.AcceptProviderDelivery(sub, data, generationID)
	if err == nil {
		return providerSubmissionResult(override, identity, attempt), nil
	}
	code, message := "OPENROUTER_RECORDING_STORE_FAILED", "Cue could not finish recording the verified delivery in the project."
	if errors.Is(err, project.ErrSubmissionAudio) {
		code, message = "OPENROUTER_INVALID_AUDIO", "OpenRouter did not deliver a complete, nonsilent MP3."
	}
	diagnostic := openRouterDeliveryError(sub.Ref, code, message)
	status := http.StatusOK
	return submissionFailure(p, override, diagnostic, &status, generationID, false)
}

func openRouterKey(getenv func(string) string) string {
	return providerKey(getenv, "OPENROUTER_API_KEY")
}

func openRouterDeliveryError(ref, code, message string) *commandError {
	return &commandError{Code: code, Message: message, Subject: ref,
		Hint: "Run cue recover " + ref + " to check for a complete local delivery. Reconcile the retained hold with the provider if recovery cannot finish."}
}
