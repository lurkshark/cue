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
		if getenv != nil {
			key = strings.TrimSpace(getenv("OPENROUTER_API_KEY"))
		}
		if key == "" || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r >= 127 }) {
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
	data, generationID, diagnostic := sendOpenRouterSpeech(transport, key, sub.Ref, sub.Body)
	if diagnostic == nil {
		identity, attempt, err := p.AcceptOpenRouter(sub, data, generationID)
		if err == nil {
			return openRouterSubmissionResult(override, identity, attempt), nil
		}
		if errors.Is(err, project.ErrSubmissionAudio) {
			diagnostic = projectCommandError(err)
		} else {
			diagnostic = openRouterDeliveryError(sub.Ref, "OPENROUTER_RECORDING_STORE_FAILED", "Cue could not retain the verified recording.")
		}
	}
	if err := p.FailOpenRouter(sub.Ref, generationID); err != nil {
		diagnostic.Message += " Cue could not update the reserved attempt."
	}
	return struct {
		Error    *commandError `json:"error"`
		NextArgs []string      `json:"next_args"`
	}{diagnostic, scopedArgs(override, "show", sub.Ref)}, diagnostic
}

func openRouterSubmissionResult(override string, identity project.Identity, attempt project.SpendAttempt) any {
	return struct {
		projectResult
		project.SpendAttempt
	}{projectResult{identity, scopedArgs(override, "show", attempt.Ref)}, attempt}
}

func sendOpenRouterSpeech(transport http.RoundTripper, key, ref string, body []byte) ([]byte, *string, *commandError) {
	ctx, cancel := context.WithTimeout(context.Background(), openRouterDeadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openRouterSpeech, bytes.NewReader(body))
	if err != nil {
		return nil, nil, openRouterDeliveryError(ref, "OPENROUTER_UNAVAILABLE", "Cue could not prepare the speech request.")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	// RoundTrip sends directly through the supplied transport without following redirects.
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	var generationID *string
	if resp != nil {
		if ids := resp.Header.Values("X-Generation-Id"); len(ids) > 0 && !strings.Contains(ids[0], key) {
			generationID = &ids[0]
		}
	}
	failure := func(code, message string) ([]byte, *string, *commandError) {
		return nil, generationID, openRouterDeliveryError(ref, code, message)
	}
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_TIMEOUT", "The OpenRouter speech request timed out.")
	case err != nil || resp == nil:
		return failure("OPENROUTER_UNAVAILABLE", "Cue could not complete the OpenRouter speech request.")
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return failure("OPENROUTER_REDIRECT", "OpenRouter returned a redirect.")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return failure("OPENROUTER_AUTH_REJECTED", "OpenRouter rejected OPENROUTER_API_KEY.")
	case resp.StatusCode != http.StatusOK:
		return failure("OPENROUTER_RESPONSE_FAILED", fmt.Sprintf("OpenRouter speech returned HTTP %d.", resp.StatusCode))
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
	return data, generationID, nil
}

func openRouterDeliveryError(ref, code, message string) *commandError {
	return &commandError{Code: code, Message: message, Subject: ref,
		Hint: "Inspect the job with cue show and reconcile its budget hold before ordering again."}
}
