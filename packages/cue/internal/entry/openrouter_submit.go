package entry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	submitUsage        = "cue [--project DIR] submit QUOTE --grant ID"
	recoverUsage       = "cue [--project DIR] recover JOB"
	openRouterSpeech   = "https://openrouter.ai/api/v1/audio/speech"
	openRouterDeadline = 2 * time.Minute
	openRouterMaxAudio = 64 << 20
)

var (
	errOpenRouterAuth      = errors.New("OpenRouter submission requires a valid API key")
	errOpenRouterTransport = errors.New("OpenRouter submission needs an HTTP transport")
)

func submitCommand(override string, args []string, getenv func(string) string, now func() time.Time, transport http.RoundTripper) (any, *commandError) {
	operand := func(value string) bool {
		return strings.TrimSpace(value) != "" && !strings.HasPrefix(value, "--")
	}
	if len(args) != 3 || args[1] != "--grant" || !operand(args[0]) || !operand(args[2]) {
		return nil, &commandError{Code: "USAGE", Message: "Submit requires a quote and its spending grant.", Hint: submitUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	var key string
	sub, err := p.PrepareOpenRouter(args[0], args[2], now, func() error {
		key = openRouterKey(getenv)
		if key == "" {
			return errOpenRouterAuth
		}
		if transport == nil {
			return errOpenRouterTransport
		}
		return nil
	})
	switch {
	case errors.Is(err, errOpenRouterAuth):
		return nil, &commandError{Code: "OPENROUTER_AUTH_REQUIRED", Message: errOpenRouterAuth.Error() + ".",
			Hint: "Set OPENROUTER_API_KEY in the environment and retry the submission.", Subject: "openrouter"}
	case errors.Is(err, errOpenRouterTransport):
		return nil, &commandError{Code: "OPENROUTER_UNAVAILABLE", Message: errOpenRouterTransport.Error() + ".",
			Hint: "Supply an HTTP transport before submitting the quote.", Subject: "openrouter"}
	case err != nil:
		return nil, projectCommandError(err)
	case len(sub.Body) == 0:
		return openRouterSubmissionResult(override, sub.Identity, sub.SpendAttempt), nil
	}
	delivery, diagnostic := sendOpenRouterSpeech(transport, key, sub.Ref, sub.Body)
	if diagnostic == nil {
		identity, attempt, err := p.AcceptOpenRouter(sub, delivery.data, delivery.generationID)
		if err == nil {
			return openRouterSubmissionResult(override, identity, attempt), nil
		}
		if errors.Is(err, project.ErrSubmissionAudio) {
			diagnostic = openRouterDeliveryError(sub.Ref, "OPENROUTER_INVALID_AUDIO", err.Error()+".")
		} else {
			diagnostic = openRouterDeliveryError(sub.Ref, "OPENROUTER_RECORDING_STORE_FAILED", "Cue could not retain the verified recording.")
		}
	}
	if err := p.FailOpenRouter(sub.Ref, diagnostic.Code, delivery.httpStatus, delivery.generationID, delivery.rejected); err != nil {
		diagnostic.Message += " Cue could not update the reserved attempt."
	}
	return struct {
		Error    *commandError `json:"error"`
		NextArgs []string      `json:"next_args"`
	}{diagnostic, scopedArgs(override, "recover", sub.Ref)}, diagnostic
}

func openRouterKey(getenv func(string) string) string {
	if getenv == nil {
		return ""
	}
	key := strings.TrimSpace(getenv("OPENROUTER_API_KEY"))
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r >= 127 }) {
		return ""
	}
	return key
}

func openRouterSubmissionResult(override string, identity project.Identity, attempt project.SpendAttempt) any {
	action := "show"
	if attempt.Status == "uncertain" || attempt.Status == "reserved" {
		action = "recover"
	}
	return providerJobResult(identity, attempt, scopedArgs(override, action, attempt.Ref))
}

func providerJobResult(identity project.Identity, attempt project.SpendAttempt, next []string) any {
	return struct {
		projectResult
		project.SpendAttempt
	}{projectResult{identity, next}, attempt}
}

func providerJobDetail(root string, identity project.Identity, attempt project.SpendAttempt, next []string) any {
	switch {
	case attempt.Take != "":
		next = scopedArgs(root, "listen", attempt.Take)
	case attempt.Status == "uncertain" || attempt.Status == "reserved":
		next = scopedArgs(root, "recover", attempt.Ref)
	}
	return providerJobResult(identity, attempt, next)
}

type openRouterSpeechResponse struct {
	data         []byte
	generationID *string
	httpStatus   *int
	rejected     bool
}

func sendOpenRouterSpeech(transport http.RoundTripper, key, ref string, body []byte) (openRouterSpeechResponse, *commandError) {
	ctx, cancel := context.WithTimeout(context.Background(), openRouterDeadline)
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
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || contentType != "audio/mpeg" && contentType != "audio/mp3" || resp.Body == nil {
		return failure("OPENROUTER_INVALID_AUDIO", "OpenRouter did not return an MP3 response.")
	}
	if resp.ContentLength > openRouterMaxAudio {
		return failure("OPENROUTER_AUDIO_TOO_LARGE", "The OpenRouter response exceeds 64 MiB.")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, openRouterMaxAudio+1))
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_TIMEOUT", "Reading the OpenRouter response timed out.")
	case err != nil || resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength:
		return failure("OPENROUTER_INTERRUPTED", "Cue could not read the complete OpenRouter response.")
	case len(data) > openRouterMaxAudio:
		return failure("OPENROUTER_AUDIO_TOO_LARGE", "The OpenRouter response exceeds 64 MiB.")
	}
	delivery.data = data
	return delivery, nil
}

func openRouterDeliveryError(ref, code, message string) *commandError {
	return &commandError{Code: code, Message: message, Subject: ref,
		Hint: "Run cue recover " + ref + " to check for a complete local delivery. Reconcile the retained hold with the provider if recovery cannot finish."}
}
