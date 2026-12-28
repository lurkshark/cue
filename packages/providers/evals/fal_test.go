package providers_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/providers"
)

func Test_PRV_009_FalEnqueue(t *testing.T) {
	const body = " {\n \"prompt\": \"Hello.\"\n} "
	for _, tc := range []struct {
		name  string
		id    string
		valid bool
	}{
		{"lower bound", "z", true},
		{"allowed alphabet", falID, true},
		{"upper bound", strings.Repeat("A", 256), true},
		{"empty", "", false},
		{"too long", strings.Repeat("A", 257), false},
		{"space", "bad id", false},
		{"path separator", "bad/id", false},
		{"percent escape", "bad%2Fid", false},
		{"non-ASCII letter", "bäd", false},
		{"trailing newline", "id\n", false},
		{"contains the key", "prefix-" + falKey + "-suffix", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := providers.ValidFalRequestID(tc.id); got != tc.valid {
				t.Errorf("request ID syntax check = %t; want %t", got, tc.valid)
			}
			client := enqueueClient(t, body, response(http.StatusAccepted, fmt.Sprintf(`{"request_id":%q}`, tc.id)), nil)
			id, failure := client.EnqueueFal(context.Background(), falSeed, []byte(body))
			if tc.valid && !strings.Contains(tc.id, falKey) {
				if id != tc.id || failure != nil {
					t.Errorf("enqueue ID = %q, failure %+v; want %q with no failure", id, failure, tc.id)
				}
				return
			}
			requireCode(t, failure, "FAL_INVALID_RESPONSE")
			if id != "" || failure.HTTPStatus != http.StatusAccepted || failure.Rejected {
				t.Errorf("bad ID returned %q, status %d, rejected %t", id, failure.HTTPStatus, failure.Rejected)
			}
			checkSecretFailure(t, failure, falKey)
		})
	}

	for _, tc := range []struct {
		name     string
		resp     *http.Response
		err      error
		status   int
		code     string
		rejected bool
	}{
		{"client error", response(400, "rejected"), nil, 400, "FAL_RESPONSE_FAILED", true},
		{"server error", response(503, "rejected"), nil, 503, "FAL_RESPONSE_FAILED", true},
		{"redirect", redirectResponse(), nil, 307, "FAL_REDIRECT", false},
		{"no response", nil, errors.New("offline connection refused"), 0, "FAL_UNAVAILABLE", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := enqueueClient(t, body, tc.resp, tc.err)
			id, failure := client.EnqueueFal(context.Background(), falSeed, []byte(body))
			requireCode(t, failure, tc.code)
			if id != "" || failure.HTTPStatus != tc.status || failure.Rejected != tc.rejected {
				t.Errorf("failure returned ID %q, status %d, rejected %t; want no ID, status %d, rejected %t",
					id, failure.HTTPStatus, failure.Rejected, tc.status, tc.rejected)
			}
		})
	}
}

func Test_PRV_010_FalPollFollowsQueueState(t *testing.T) {
	for _, state := range []string{"IN_QUEUE", "IN_PROGRESS"} {
		t.Run(state, func(t *testing.T) {
			client := falPollClient(t, falStatus(falID, state), nil)
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			if len(audio) != 0 || !waiting || failure != nil {
				t.Errorf("%s returned %d audio bytes, waiting %t and failure %+v", state, len(audio), waiting, failure)
			}
		})
	}
	t.Run("completed", func(t *testing.T) {
		const media = "\x00\xfffal audio bytes"
		client := falPollClient(t, completedStatus(), resultWithURL(falMediaURL), exchange{
			method: http.MethodGet, url: falMediaURL, resp: response(http.StatusOK, media),
		})
		audio, waiting, failure := client.PollFal(context.Background(), falID)
		if string(audio) != media || waiting || failure != nil {
			t.Errorf("completed poll returned audio %q, waiting %t and failure %+v", audio, waiting, failure)
		}
	})
	for _, tc := range []struct {
		name   string
		status *http.Response
		result *http.Response
		code   string
	}{
		{"unknown state", falStatus(falID, "SUSPENDED"), nil, "FAL_INVALID_STATUS"},
		{"wrong status ID", falStatus("another-job", "COMPLETED"), nil, "FAL_INVALID_STATUS"},
		{"wrong result ID", completedStatus(), response(200, `{"request_id":"another-job","audio":{"url":"`+falMediaURL+`"}}`), "FAL_INVALID_RESPONSE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := falPollClient(t, tc.status, tc.result)
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			requireCode(t, failure, tc.code)
			if len(audio) != 0 || waiting {
				t.Errorf("failed poll returned %d audio bytes, waiting %t", len(audio), waiting)
			}
		})
	}
}

func Test_PRV_011_FalResultCompletionAndJSONIntegrity(t *testing.T) {
	const limit = 1 << 20
	oversize := func(validBody string) *http.Response {
		resp := response(http.StatusOK, validBody+strings.Repeat(" ", limit+1-len(validBody)))
		resp.ContentLength = -1
		return resp
	}

	t.Run("enqueue JSON limit and duplicates", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			resp *http.Response
			code string
		}{
			{"over limit", oversize(`{"request_id":"job"}`), "FAL_RESPONSE_TOO_LARGE"},
			{"duplicate", response(200, `{"request_id":"job","request_id":"job"}`), "FAL_INVALID_RESPONSE"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				client := enqueueClient(t, `{}`, tc.resp, nil)
				id, failure := client.EnqueueFal(context.Background(), falSeed, []byte(`{}`))
				requireCode(t, failure, tc.code)
				if id != "" || failure.HTTPStatus != 200 || failure.JobCompleted {
					t.Errorf("invalid enqueue JSON returned ID %q, status %d, completed %t", id, failure.HTTPStatus, failure.JobCompleted)
				}
			})
		}
	})

	for _, tc := range []struct {
		name      string
		status    *http.Response
		result    *http.Response
		media     *http.Response
		code      string
		wantHTTP  int
		completed bool
	}{
		{"missing audio", completedStatus(), response(201, `{}`), nil, "FAL_INVALID_RESPONSE", 201, true},
		{"missing URL", completedStatus(), response(200, `{"audio":{}}`), nil, "FAL_INVALID_MEDIA_URL", 200, true},
		{"unusable URL", completedStatus(), resultWithURL("http://fal.media/audio"), nil, "FAL_INVALID_MEDIA_URL", 200, true},
		{"result status error", completedStatus(), response(502, `{"error":"offline"}`), nil, "FAL_RESPONSE_FAILED", 502, true},
		{"status over limit", oversize(`{"request_id":"` + falID + `","status":"IN_QUEUE"}`), nil, nil, "FAL_RESPONSE_TOO_LARGE", 0, false},
		{"result over limit", completedStatus(), oversize(`{"audio":{"url":"` + falMediaURL + `"}}`), nil, "FAL_RESPONSE_TOO_LARGE", 200, true},
		{"duplicate status field", response(200, `{"request_id":"`+falID+`","status":"IN_QUEUE","status":"IN_QUEUE"}`), nil, nil, "FAL_INVALID_RESPONSE", 0, false},
		{"duplicate result field", completedStatus(), response(200, `{"audio":{},"audio":{"url":"`+falMediaURL+`"}}`), nil, "FAL_INVALID_RESPONSE", 200, true},
		{"duplicate audio URL", completedStatus(), response(200, `{"audio":{"url":"`+falMediaURL+`","url":"`+falMediaURL+`"}}`), nil, "FAL_INVALID_RESPONSE", 200, true},
		{"status request failed", response(503, ""), nil, nil, "FAL_RESPONSE_FAILED", 0, false},
		{"media request failed", completedStatus(), resultWithURL(falMediaURL), response(502, ""), "FAL_RESPONSE_FAILED", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var media []exchange
			if tc.media != nil {
				media = append(media, exchange{method: http.MethodGet, url: falMediaURL, resp: tc.media})
			}
			client := falPollClient(t, tc.status, tc.result, media...)
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			requireCode(t, failure, tc.code)
			if len(audio) != 0 || waiting || failure.JobCompleted != tc.completed || tc.wantHTTP != 0 && failure.HTTPStatus != tc.wantHTTP {
				t.Errorf("got %d audio bytes, waiting %t, completed %t and status %d; want no audio, waiting false, completed %t and status %d when specified",
					len(audio), waiting, failure.JobCompleted, failure.HTTPStatus, tc.completed, tc.wantHTTP)
			}
		})
	}
}

func Test_PRV_012_FalMediaURLAndCompleteDelivery(t *testing.T) {
	for _, destination := range []string{
		"https://fal.media/media.mp3?token=local%2Ftoken",
		"https://x.y.fal.media/media.mp3",
	} {
		t.Run(destination, func(t *testing.T) {
			const media = "\x00\x01\xffopaque fal response bytes"
			resp := response(http.StatusOK, media)
			resp.ContentLength = -1
			client := falPollClient(t, completedStatus(), resultWithURL(destination), exchange{method: http.MethodGet, url: destination, resp: resp})
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			if string(audio) != media || waiting || failure != nil {
				t.Errorf("got audio %q, waiting %t and failure %+v; want complete response bytes", audio, waiting, failure)
			}
		})
	}

	for _, destination := range []string{
		"http://fal.media/media.mp3",
		"https://notfal.media/media.mp3",
		"https://fal.media.example.invalid/media.mp3",
		"https://user:pass@fal.media/media.mp3",
		"https://user@fal.media/media.mp3",
		"https://fal.media:443/media.mp3",
		"https://fal.media:/media.mp3",
		"//fal.media/media.mp3",
	} {
		t.Run(destination, func(t *testing.T) {
			client := falPollClient(t, completedStatus(), resultWithURL(destination))
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			requireCode(t, failure, "FAL_INVALID_MEDIA_URL")
			if len(audio) != 0 || waiting {
				t.Errorf("disallowed URL returned %d audio bytes, waiting %t", len(audio), waiting)
			}
		})
	}

	partialRange := response(http.StatusOK, "body")
	partialRange.Header.Set("Content-Range", "bytes 0-3/20")
	short := response(http.StatusOK, "short")
	short.ContentLength = 10
	interrupted := response(http.StatusOK, "")
	interrupted.ContentLength = -1
	interrupted.Body = io.NopCloser(readFunc(func(p []byte) (int, error) {
		return copy(p, "first bytes"), io.ErrUnexpectedEOF
	}))
	oversize := response(http.StatusOK, "")
	oversize.ContentLength = maxAudioBytes + 1
	for _, tc := range []struct {
		name string
		resp *http.Response
		code string
	}{
		{"partial status", response(http.StatusPartialContent, "part"), "FAL_INVALID_AUDIO"},
		{"partial range", partialRange, "FAL_INVALID_AUDIO"},
		{"short declared body", short, "FAL_INTERRUPTED"},
		{"interrupted undeclared body", interrupted, "FAL_INTERRUPTED"},
		{"declared oversize", oversize, "FAL_AUDIO_TOO_LARGE"},
		{"undeclared oversize", streamingResponse(maxAudioBytes + 1), "FAL_AUDIO_TOO_LARGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := falPollClient(t, completedStatus(), resultWithURL(falMediaURL), exchange{method: http.MethodGet, url: falMediaURL, resp: tc.resp})
			audio, waiting, failure := client.PollFal(context.Background(), falID)
			requireCode(t, failure, tc.code)
			if len(audio) != 0 || waiting || failure.JobCompleted {
				t.Errorf("media failure returned %d audio bytes, waiting %t, completed %t", len(audio), waiting, failure.JobCompleted)
			}
		})
	}
}

func enqueueClient(t *testing.T, body string, resp *http.Response, err error) *providers.Client {
	return providers.NewClient("fal", falKey, scriptedTransport(t, exchange{
		method: http.MethodPost, url: falQueueURL + falSeed, auth: "Key " + falKey, body: body, resp: resp, err: err,
	}))
}

func falPollClient(t *testing.T, status, result *http.Response, media ...exchange) *providers.Client {
	t.Helper()
	steps := []exchange{{method: http.MethodGet, url: falJobURL + "/status", auth: "Key " + falKey, resp: status}}
	if result != nil {
		steps = append(steps, exchange{method: http.MethodGet, url: falJobURL, auth: "Key " + falKey, resp: result})
	}
	return providers.NewClient("fal", falKey, scriptedTransport(t, append(steps, media...)...))
}

func completedStatus() *http.Response { return falStatus(falID, "COMPLETED") }

func falStatus(id, state string) *http.Response {
	return response(http.StatusOK, fmt.Sprintf(`{"request_id":%q,"status":%q}`, id, state))
}

func resultWithURL(destination string) *http.Response {
	return response(http.StatusOK, fmt.Sprintf(`{"audio":{"url":%q}}`, destination))
}
