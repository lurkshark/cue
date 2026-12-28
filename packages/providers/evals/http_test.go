package providers_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	orKey       = "offline-openrouter-key"
	falKey      = "offline-fal-key"
	orSpeechURL = "https://openrouter.ai/api/v1/audio/speech"
	orChargeURL = "https://openrouter.ai/api/v1/generation"
	orPricesURL = "https://openrouter.ai/api/v1/models?output_modalities=speech"
	falQueueURL = "https://queue.fal.run/"
	falPriceURL = "https://api.fal.ai/v1/models/pricing?endpoint_id=bytedance%2Fseed-audio-1.5%2Ftext-to-audio"
	falID       = "Job_19-a"
	falJobURL   = falQueueURL + "bytedance/seed-audio-1.5/requests/" + falID
	falMediaURL = "https://audio.fal.media/delivery.mp3"
	generation  = "gen-test_123"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

type exchange struct {
	method string
	url    string
	auth   string
	body   string
	resp   *http.Response
	err    error
}

func scriptedTransport(t *testing.T, steps ...exchange) http.RoundTripper {
	t.Helper()
	calls := 0
	t.Cleanup(func() {
		if calls != len(steps) {
			t.Errorf("transport called %d times; want %d", calls, len(steps))
		}
	})
	return transportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls > len(steps) {
			t.Errorf("unexpected transport call %d to %s", calls, req.URL)
			return nil, errors.New("unexpected transport call")
		}
		step := steps[calls-1]
		if req.Method != step.method || req.URL.String() != step.url {
			t.Errorf("call %d = %s %s; want %s %s", calls, req.Method, req.URL, step.method, step.url)
		}
		if got := req.Header.Get("Authorization"); got != step.auth {
			t.Errorf("call %d to %s has wrong authorization", calls, req.URL)
		}
		if req.Body != nil {
			defer req.Body.Close()
			body, err := io.ReadAll(req.Body)
			if err != nil || string(body) != step.body {
				t.Errorf("call %d sends %q, read error %v; want %q", calls, body, err, step.body)
			}
		} else if step.body != "" {
			t.Errorf("call %d has no body; want %q", calls, step.body)
		}
		return step.resp, step.err
	})
}

func response(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

func redirectResponse() *http.Response {
	resp := response(http.StatusTemporaryRedirect, "")
	resp.Header.Set("Location", "https://example.invalid/redirect-destination")
	return resp
}

func requireCode(t *testing.T, failure *providers.Failure, code string) {
	t.Helper()
	if failure == nil {
		t.Fatalf("no failure; want %s", code)
	}
	if failure.Code != code || strings.TrimSpace(failure.Message) == "" {
		t.Fatalf("failure = %s (%q); want %s with a message", failure.Code, failure.Message, code)
	}
}

type providerCall struct {
	name     string
	provider string
	key      string
	limit    time.Duration
	method   string
	url      string
	body     string
	call     func(context.Context, *providers.Client) *providers.Failure
}

func providerCalls() []providerCall {
	return []providerCall{
		{"speech", "openrouter", orKey, 2 * time.Minute, http.MethodPost, orSpeechURL, `{}`, func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, _, failure := client.OrderSpeech(ctx, []byte(`{}`))
			return failure
		}},
		{"fal enqueue", "fal", falKey, 2 * time.Minute, http.MethodPost, falQueueURL + falSeed, `{}`, func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, failure := client.EnqueueFal(ctx, falSeed, []byte(`{}`))
			return failure
		}},
		{"fal poll", "fal", falKey, 2 * time.Minute, http.MethodGet, falJobURL + "/status", "", func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, _, failure := client.PollFal(ctx, falID)
			return failure
		}},
		{"charge", "openrouter", orKey, 5 * time.Second, http.MethodGet, orChargeURL + "?id=" + generation, "", func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, failure := client.LookupCharge(ctx, generation)
			return failure
		}},
		{"OpenRouter prices", "openrouter", orKey, 5 * time.Second, http.MethodGet, orPricesURL, "", func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, failure := client.LookupPrices(ctx)
			return failure
		}},
		{"fal prices", "fal", falKey, 5 * time.Second, http.MethodGet, falPriceURL, "", func(ctx context.Context, client *providers.Client) *providers.Failure {
			_, failure := client.LookupPrices(ctx)
			return failure
		}},
	}
}

func Test_PRV_005_ExchangeDeadlinesAndSingleAttempt(t *testing.T) {
	for _, operation := range providerCalls() {
		t.Run(operation.name, func(t *testing.T) {
			for _, mode := range []string{"default deadline through body", "earlier deadline through body", "redirect", "connection failure"} {
				t.Run(mode, func(t *testing.T) {
					parent := context.Background()
					var earlier time.Time
					if mode == "earlier deadline through body" {
						var cancel context.CancelFunc
						parent, cancel = context.WithTimeout(parent, 3*time.Second)
						defer cancel()
						earlier, _ = parent.Deadline()
					}
					var start time.Time
					calls, reads := 0, 0
					client := providers.NewClient(operation.provider, operation.key, transportFunc(func(req *http.Request) (*http.Response, error) {
						calls++
						if calls != 1 {
							t.Errorf("unexpected second request to %s", req.URL)
							return nil, errors.New("repeated request")
						}
						if mode == "redirect" {
							return redirectResponse(), nil
						}
						if mode == "connection failure" {
							return nil, errors.New("offline transport failure")
						}
						deadline, ok := req.Context().Deadline()
						if !ok {
							t.Error("request has no deadline")
						} else if !earlier.IsZero() {
							if !deadline.Equal(earlier) {
								t.Errorf("request deadline %s differs from caller deadline %s", deadline, earlier)
							}
						} else if deadline.Before(start.Add(operation.limit)) || deadline.After(time.Now().Add(operation.limit)) {
							t.Errorf("deadline remaining %v does not reflect the %v limit", time.Until(deadline), operation.limit)
						}
						resp := response(http.StatusOK, "")
						resp.ContentLength = -1
						resp.Body = io.NopCloser(readFunc(func([]byte) (int, error) {
							reads++
							duringRead, ok := req.Context().Deadline()
							if !ok || !duringRead.Equal(deadline) || req.Context().Err() != nil {
								t.Error("request context did not keep its active deadline through the body")
							}
							return 0, context.DeadlineExceeded
						}))
						return resp, nil
					}))
					start = time.Now()
					if failure := operation.call(parent, client); failure == nil || calls != 1 {
						t.Errorf("got %d transport calls and failure %+v; want one call and a failure", calls, failure)
					}
					if strings.HasSuffix(mode, "body") && reads == 0 {
						t.Error("transport response body was never read")
					}
				})
			}
		})
	}

	t.Run("caller cancellation during the body", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var observed error
		client := providers.NewClient("openrouter", orKey, transportFunc(func(req *http.Request) (*http.Response, error) {
			resp := response(http.StatusOK, "")
			resp.ContentLength = -1
			resp.Body = io.NopCloser(readFunc(func(p []byte) (int, error) {
				cancel()
				observed = req.Context().Err()
				return copy(p, "audio before cancellation"), io.EOF
			}))
			return resp, nil
		}))
		audio, _, failure := client.OrderSpeech(ctx, []byte(`{}`))
		if !errors.Is(observed, context.Canceled) || len(audio) != 0 || failure == nil {
			t.Errorf("caller canceled during the read: observed %v, got %d audio bytes and failure %+v", observed, len(audio), failure)
		}
	})

	t.Run("completed fal poll uses one deadline through the download", func(t *testing.T) {
		const audioBody = "complete delivery"
		steps := []exchange{
			{method: http.MethodGet, url: falJobURL + "/status", auth: "Key " + falKey, resp: completedStatus()},
			{method: http.MethodGet, url: falJobURL, auth: "Key " + falKey, resp: resultWithURL(falMediaURL)},
			{method: http.MethodGet, url: falMediaURL, resp: response(http.StatusOK, audioBody)},
		}
		transport := scriptedTransport(t, steps...)
		var firstDeadline time.Time
		client := providers.NewClient("fal", falKey, transportFunc(func(req *http.Request) (*http.Response, error) {
			deadline, ok := req.Context().Deadline()
			if !ok {
				t.Error("fal poll request has no deadline")
			}
			if firstDeadline.IsZero() {
				firstDeadline = deadline
			} else if !deadline.Equal(firstDeadline) {
				t.Error("fal poll request reset the deadline")
			}
			resp, err := transport.RoundTrip(req)
			if err == nil && req.URL.String() == falMediaURL {
				original := resp.Body
				resp.Body = io.NopCloser(readFunc(func(p []byte) (int, error) {
					if req.Context().Err() != nil {
						t.Error("fal media context ended before the response body")
					}
					return original.Read(p)
				}))
			}
			return resp, err
		}))
		audio, waiting, failure := client.PollFal(context.Background(), falID)
		if string(audio) != audioBody || waiting || failure != nil {
			t.Errorf("poll returned %q, waiting %t, failure %+v; want the complete audio", audio, waiting, failure)
		}
	})
}

func Test_PRV_006_ProviderKeyHandling(t *testing.T) {
	for _, operation := range providerCalls() {
		t.Run(operation.name+" authorization", func(t *testing.T) {
			auth := "Bearer " + orKey
			if operation.provider == "fal" {
				auth = "Key " + falKey
			} else if operation.name == "OpenRouter prices" {
				auth = ""
			}
			resp := response(http.StatusForbidden, `{"error":"`+operation.key+`"}`)
			resp.Header.Set("X-Generation-Id", "repeated-"+operation.key)
			client := providers.NewClient(operation.provider, operation.key, scriptedTransport(t, exchange{
				method: operation.method, url: operation.url, auth: auth, body: operation.body, resp: resp,
			}))
			failure := operation.call(context.Background(), client)
			checkSecretFailure(t, failure, operation.key)
		})

		if strings.HasSuffix(operation.name, "prices") {
			continue
		}
		code := "OPENROUTER_AUTH_REQUIRED"
		if operation.provider == "fal" {
			code = "FAL_AUTH_REQUIRED"
		}
		for _, key := range []string{"", "\t ", "offline broken key", "offline\nkey", "offline-𐐀-key"} {
			t.Run(fmt.Sprintf("%s rejects %q", operation.name, key), func(t *testing.T) {
				client := providers.NewClient(operation.provider, key, scriptedTransport(t))
				requireCode(t, operation.call(context.Background(), client), code)
			})
		}
	}

	t.Run("fal media has no authorization", func(t *testing.T) {
		client := falPollClient(t, completedStatus(), resultWithURL(falMediaURL), []exchange{
			{method: http.MethodGet, url: falMediaURL, resp: response(http.StatusForbidden, falKey)},
		}...)
		_, _, failure := client.PollFal(context.Background(), falID)
		checkSecretFailure(t, failure, falKey)
	})

	t.Run("transport errors are sanitized", func(t *testing.T) {
		for _, operation := range providerCalls() {
			t.Run(operation.name, func(t *testing.T) {
				client := providers.NewClient(operation.provider, operation.key, transportFunc(func(req *http.Request) (*http.Response, error) {
					return nil, fmt.Errorf("transport received %s", operation.key)
				}))
				checkSecretFailure(t, operation.call(context.Background(), client), operation.key)
			})
		}
	})

	t.Run("one provider's key never authenticates another provider", func(t *testing.T) {
		for _, operation := range providerCalls() {
			t.Run(operation.name, func(t *testing.T) {
				provider, key := "fal", falKey
				if operation.provider == "fal" {
					provider, key = "openrouter", orKey
				}
				client := providers.NewClient(provider, key, transportFunc(func(req *http.Request) (*http.Response, error) {
					host := req.URL.Hostname()
					ownAPI := provider == "fal" && (host == "queue.fal.run" || host == "api.fal.ai") ||
						provider == "openrouter" && host == "openrouter.ai"
					if !ownAPI && strings.Contains(req.Header.Get("Authorization"), key) {
						t.Error("a request to the other provider carried the client key")
					}
					return response(http.StatusForbidden, ""), nil
				}))
				operation.call(context.Background(), client)
			})
		}
	})
}

func checkSecretFailure(t *testing.T, failure *providers.Failure, secret string) {
	t.Helper()
	if failure == nil || failure.Code == "" {
		t.Fatalf("want structured provider failure, got %+v", failure)
	}
	if strings.Contains(fmt.Sprintf("%+v", *failure), secret) || strings.Contains(failure.Error(), secret) {
		t.Error("provider failure exposes the client key")
	}
}
