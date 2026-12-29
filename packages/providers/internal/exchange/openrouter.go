package exchange

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

const openRouterSpeech = "https://openrouter.ai/api/v1/audio/speech"

func (c *Client) OrderSpeech(ctx context.Context, body []byte) ([]byte, string, *Failure) {
	if !c.hasKeyFor(openRouter) {
		return nil, "", &Failure{Code: "OPENROUTER_AUTH_REQUIRED", Message: "OpenRouter requires a valid API key."}
	}
	if c.transport == nil {
		return nil, "", &Failure{Code: "OPENROUTER_UNAVAILABLE", Message: "OpenRouter needs an HTTP transport."}
	}
	ctx, cancel := context.WithTimeout(ctx, speechDeadline)
	defer cancel()
	req, err := jsonRequest(ctx, http.MethodPost, openRouterSpeech, body)
	if err != nil {
		return nil, "", &Failure{Code: "OPENROUTER_UNAVAILABLE", Message: "Cue could not prepare the speech request."}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.roundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}

	var id string
	var invalidID bool
	if resp != nil {
		id, invalidID = generationID(resp.Header, c.key)
	}
	failure := func(code, message string) ([]byte, string, *Failure) {
		diagnostic := responseFailure(resp, "OPENROUTER_"+code, message)
		if diagnostic.Rejected && err == nil && resp.Body != nil {
			diagnostic.Reason = c.rejectionReason(ctx, resp)
		}
		diagnostic.GenerationID = id
		return nil, "", diagnostic
	}
	switch {
	case resp != nil && authRejected(resp.StatusCode):
		return failure("AUTH_REJECTED", "OpenRouter rejected OPENROUTER_API_KEY.")
	case resp != nil && resp.StatusCode >= 400 && resp.StatusCode < 600:
		return failure("RESPONSE_FAILED", fmt.Sprintf("OpenRouter speech returned HTTP %d.", resp.StatusCode))
	case timedOut(ctx, err):
		return failure("TIMEOUT", "The OpenRouter speech request timed out.")
	case err != nil || resp == nil:
		return failure("UNAVAILABLE", "Cue could not complete the OpenRouter speech request.")
	case redirect(resp.StatusCode):
		return failure("REDIRECT", "OpenRouter returned a redirect.")
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent:
		return failure("RESPONSE_FAILED", fmt.Sprintf("OpenRouter speech returned HTTP %d.", resp.StatusCode))
	case invalidID:
		return failure("INVALID_RESPONSE", "OpenRouter supplied an invalid or conflicting generation ID.")
	}
	data, diagnostic := readProviderMP3(ctx, resp, "OpenRouter", "OPENROUTER_")
	if diagnostic != nil {
		diagnostic.GenerationID = id
		return nil, "", diagnostic
	}
	return data, id, nil
}

func generationID(header http.Header, key string) (id string, invalid bool) {
	for _, value := range header.Values("X-Generation-Id") {
		if strings.TrimSpace(value) == "" || strings.Contains(value, key) || id != "" && value != id {
			return "", true
		}
		id = value
	}
	return id, false
}

// Failure to read an optional explanation never changes the rejection facts.
func (c *Client) rejectionReason(ctx context.Context, resp *http.Response) string {
	data, err := readBoundedBody(ctx, resp, jsonBodyLimit)
	if err != nil {
		return ""
	}
	fields, ok := decodeJSONObject(data, "")
	if !ok {
		return ""
	}
	details, ok := decodeJSONObject(fields["error"], "")
	if !ok {
		return ""
	}
	message := jsonString(details["message"])
	if strings.Contains(message, c.key) {
		return ""
	}
	clean := strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, message))
	if strings.Contains(clean, c.key) {
		return ""
	}
	text := []rune(clean)
	return string(text[:min(300, len(text))])
}
