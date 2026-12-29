package exchange

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	OpenRouterSeedModel  = "bytedance-seed/seed-audio-1-5"
	OpenRouterDramaModel = "fish-audio/drama-3"
	FalSeedModel         = "bytedance/seed-audio-1.5/text-to-audio"
)

type SpeechRequest struct {
	Provider   string
	Model      string
	Supplier   string
	Prompt     string
	Turns      []Turn
	References []Reference
}

type Turn struct {
	Voice string
	Text  string
}

type Reference struct {
	Name     string
	WAV      []byte
	Duration time.Duration
}

type Failure struct {
	Reason            string
	Code              string
	Message           string
	Hint              string
	HTTPStatus        int
	GenerationID      string
	Rejected          bool
	Retryable         bool
	NoUsableCost      bool
	JobCompleted      bool
	ReferencePosition int
}

func (f *Failure) Error() string { return f.Message }

type Rate struct {
	Model     string
	Currency  string
	Unit      string
	UnitPrice json.Number
}

const (
	openRouter = "openrouter"
	fal        = "fal"

	speechDeadline = 2 * time.Minute
	lookupDeadline = 5 * time.Second
	jsonBodyLimit  = 1 << 20
	maxSpeechAudio = 64 << 20
)

type Client struct {
	provider  string
	key       string
	transport http.RoundTripper
}

func NewClient(provider, key string, transport http.RoundTripper) *Client {
	return &Client{provider: provider, key: key, transport: transport}
}

func (c *Client) hasKeyFor(provider string) bool {
	return c.provider == provider && c.key != "" &&
		!strings.ContainsFunc(c.key, func(r rune) bool { return r <= ' ' || r >= 127 })
}

func (c *Client) roundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	// A direct exchange uses only the supplied transport and never follows a redirect.
	return c.transport.RoundTrip(req)
}

func jsonRequest(ctx context.Context, method, endpoint string, body []byte) (*http.Request, error) {
	var input io.Reader
	if method == http.MethodPost {
		input = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, input)
	if err == nil && input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, err
}

func responseFailure(resp *http.Response, code, message string) *Failure {
	failure := &Failure{Code: code, Message: message}
	if resp != nil {
		failure.HTTPStatus = resp.StatusCode
		failure.Rejected = resp.StatusCode >= 400 && resp.StatusCode < 600
	}
	return failure
}

func redirect(status int) bool {
	return status >= 300 && status < 400
}

func authRejected(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

func timedOut(ctx context.Context, err error) bool {
	var timeout interface{ Timeout() bool }
	return ctx.Err() != nil || errors.Is(err, context.Canceled) ||
		errors.As(err, &timeout) && timeout.Timeout()
}

var errBodyTooLarge = errors.New("response exceeds byte limit")

func readBoundedBody(ctx context.Context, resp *http.Response, limit int64) ([]byte, error) {
	if resp.ContentLength > limit {
		return nil, errBodyTooLarge
	}
	reader := contextReader{ctx: ctx, source: resp.Body}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case timedOut(ctx, err):
		return nil, err
	case int64(len(data)) > limit:
		return nil, errBodyTooLarge
	case err != nil:
		return nil, err
	case resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength:
		return nil, io.ErrUnexpectedEOF
	default:
		return data, nil
	}
}

func readProviderMP3(ctx context.Context, resp *http.Response, provider, codePrefix string) ([]byte, *Failure) {
	failure := func(code, message string) ([]byte, *Failure) {
		return nil, responseFailure(resp, codePrefix+code, message)
	}
	if resp.StatusCode == http.StatusPartialContent || resp.Body == nil || resp.Header.Get("Content-Range") != "" {
		if provider == fal {
			return failure("INVALID_AUDIO", "fal did not return the complete MP3 in one response.")
		}
		return failure("INVALID_AUDIO", "OpenRouter did not return an MP3 response.")
	}
	data, err := readBoundedBody(ctx, resp, maxSpeechAudio)
	switch {
	case timedOut(ctx, err):
		return failure("TIMEOUT", "Reading the "+provider+" response timed out.")
	case err == errBodyTooLarge:
		return failure("AUDIO_TOO_LARGE", "The "+provider+" response exceeds 64 MiB.")
	case err != nil:
		return failure("INTERRUPTED", "Cue could not read the complete "+provider+" response.")
	}
	return data, nil
}

type contextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}
