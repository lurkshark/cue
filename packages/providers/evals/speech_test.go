package providers_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/lurkshark/cue/packages/providers"
)

const maxAudioBytes = 64 << 20

func Test_PRV_007_SpeechDelivery(t *testing.T) {
	const body = "{\n  \"input\": \"Confirm arrival.\"\n}"
	const media = "\x00\xffopaque response bytes\r\n"
	for _, tc := range []struct {
		name   string
		header []string
		wantID string
		code   string
	}{
		{name: "without an ID"},
		{name: "with an ID", header: []string{"gen-01.anchor"}, wantID: "gen-01.anchor"},
		{name: "identical IDs", header: []string{"gen-02", "gen-02"}, wantID: "gen-02"},
		{name: "empty ID", header: []string{""}, code: "OPENROUTER_INVALID_RESPONSE"},
		{name: "whitespace ID", header: []string{"  \t"}, code: "OPENROUTER_INVALID_RESPONSE"},
		{name: "conflicting IDs", header: []string{"gen-03", "gen-04"}, code: "OPENROUTER_INVALID_RESPONSE"},
		{name: "ID contains the key", header: []string{"gen-" + orKey + "-suffix"}, code: "OPENROUTER_INVALID_RESPONSE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := response(http.StatusOK, media)
			for _, id := range tc.header {
				resp.Header.Add("X-Generation-Id", id)
			}
			client := speechClient(t, body, resp, nil)
			audio, id, failure := client.OrderSpeech(context.Background(), []byte(body))
			if tc.code != "" {
				requireCode(t, failure, tc.code)
				if len(audio) != 0 || id != "" || failure.GenerationID != "" {
					t.Errorf("invalid generation ID yielded %d audio bytes, result ID %q, diagnostic ID %q", len(audio), id, failure.GenerationID)
				}
				checkSecretFailure(t, failure, orKey)
				return
			}
			if failure != nil || id != tc.wantID || string(audio) != media {
				t.Errorf("got audio %q, ID %q, failure %+v; want original bytes and ID %q", audio, id, failure, tc.wantID)
			}
		})
	}
}

func Test_PRV_008_SpeechFailuresPreserveChargeFacts(t *testing.T) {
	partial := response(http.StatusOK, "part")
	partial.Header.Set("Content-Range", "bytes 0-3/10")
	short := response(http.StatusOK, "short")
	short.ContentLength = 20
	interrupted := response(http.StatusOK, "")
	interrupted.ContentLength = -1
	interrupted.Body = io.NopCloser(readFunc(func(p []byte) (int, error) {
		return copy(p, "first bytes"), io.ErrUnexpectedEOF
	}))
	declaredOversize := response(http.StatusOK, "")
	declaredOversize.ContentLength = maxAudioBytes + 1
	readTimeout := response(http.StatusOK, "")
	readTimeout.ContentLength = -1
	readTimeout.Body = io.NopCloser(readFunc(func(p []byte) (int, error) {
		return copy(p, "first bytes"), context.DeadlineExceeded
	}))

	for _, tc := range []struct {
		name   string
		code   string
		resp   *http.Response
		err    error
		badID  bool
		status int
		reject bool
	}{
		{name: "unauthorized", code: "OPENROUTER_AUTH_REJECTED", resp: response(401, "rejected"), status: 401, reject: true},
		{name: "forbidden", code: "OPENROUTER_AUTH_REJECTED", resp: response(403, "rejected"), status: 403, reject: true},
		{name: "other client error", code: "OPENROUTER_RESPONSE_FAILED", resp: response(422, "rejected"), status: 422, reject: true},
		{name: "server error", code: "OPENROUTER_RESPONSE_FAILED", resp: response(503, "rejected"), status: 503, reject: true},
		{name: "transport timeout", code: "OPENROUTER_TIMEOUT", err: context.DeadlineExceeded},
		{name: "body timeout", code: "OPENROUTER_TIMEOUT", resp: readTimeout, status: 200},
		{name: "no connection", code: "OPENROUTER_UNAVAILABLE", err: errors.New("offline connection refused")},
		{name: "redirect", code: "OPENROUTER_REDIRECT", resp: redirectResponse(), status: 307},
		{name: "invalid ID", code: "OPENROUTER_INVALID_RESPONSE", resp: response(200, "audio"), badID: true, status: 200},
		{name: "partial range", code: "OPENROUTER_INVALID_AUDIO", resp: partial, status: 200},
		{name: "partial status", code: "OPENROUTER_INVALID_AUDIO", resp: response(206, "part"), status: 206},
		{name: "short declared length", code: "OPENROUTER_INTERRUPTED", resp: short, status: 200},
		{name: "midstream interruption", code: "OPENROUTER_INTERRUPTED", resp: interrupted, status: 200},
		{name: "oversize declared", code: "OPENROUTER_AUDIO_TOO_LARGE", resp: declaredOversize, status: 200},
		{name: "oversize undeclared", code: "OPENROUTER_AUDIO_TOO_LARGE", resp: streamingResponse(maxAudioBytes + 1), status: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wantID string
			if tc.resp != nil {
				if tc.badID {
					tc.resp.Header.Set("X-Generation-Id", "  ")
				} else {
					wantID = generation
					tc.resp.Header.Set("X-Generation-Id", wantID)
				}
			}
			client := speechClient(t, `{}`, tc.resp, tc.err)
			audio, _, failure := client.OrderSpeech(context.Background(), []byte(`{}`))
			requireCode(t, failure, tc.code)
			if failure.Hint != "" {
				t.Errorf("speech failure carries a caller hint: %q", failure.Hint)
			}
			if len(audio) != 0 || failure.HTTPStatus != tc.status || failure.GenerationID != wantID || failure.Rejected != tc.reject {
				t.Errorf("got %d audio bytes, status %d, ID %q, rejected %t; want no audio, status %d, ID %q, rejected %t",
					len(audio), failure.HTTPStatus, failure.GenerationID, failure.Rejected, tc.status, wantID, tc.reject)
			}
		})
	}
}

func speechClient(t *testing.T, body string, resp *http.Response, err error) *providers.Client {
	return providers.NewClient("openrouter", orKey, scriptedTransport(t, exchange{
		method: http.MethodPost, url: orSpeechURL, auth: "Bearer " + orKey, body: body, resp: resp, err: err,
	}))
}

func streamingResponse(size int64) *http.Response {
	resp := response(http.StatusOK, "")
	resp.ContentLength = -1
	resp.Body = io.NopCloser(io.LimitReader(readFunc(func(p []byte) (int, error) {
		clear(p)
		return len(p), nil
	}), size))
	return resp
}

type rejectedSpeech struct {
	providers.Failure
	Reason string
}

func rejection(t *testing.T, resp *http.Response) rejectedSpeech {
	t.Helper()
	resp.Header.Set("X-Generation-Id", "gen-43")
	_, _, f := speechClient(t, "{}", resp, nil).OrderSpeech(context.Background(), []byte("{}"))
	if f == nil || !f.Rejected || f.HTTPStatus != resp.StatusCode || f.GenerationID != "gen-43" || f.Code == "" || f.Message == "" {
		t.Fatalf("lost rejection facts: %#v", f)
	}
	// The facade aliases an internal type, which is frozen until implementation.
	reason := reflect.ValueOf(f).Elem().FieldByName("Reason")
	if !reason.IsValid() || reason.Kind() != reflect.String {
		t.Fatal("missing Failure.Reason string")
	}
	return rejectedSpeech{Failure: providers.Failure{Code: f.Code, Message: f.Message, HTTPStatus: f.HTTPStatus, GenerationID: f.GenerationID, Rejected: f.Rejected}, Reason: reason.String()}
}

func Test_PRV_019_Reason(t *testing.T) {
	for _, status := range []int{400, 401, 503} {
		base := rejection(t, response(status, ""))
		got := rejection(t, response(status, `{"error":{"message":"Too many voices","metadata":"else"}}`))
		base.Reason = "Too many voices"
		if got != base {
			t.Errorf("got %#v want %#v", got, base)
		}
	}
	got := rejection(t, response(404, `{"error":{"message":"Bad\nroute\t\u0000`+strings.Repeat("é", 350)+`"}}`)).Reason
	if !strings.HasPrefix(got, "Bad") || !strings.Contains(got, "route") || !strings.Contains(got, "é") || len([]rune(got)) > 300 || strings.IndexFunc(got, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		t.Errorf("invalid reason %q", got)
	}
}

func Test_PRV_020_OnlyCompleteSafeReasons(t *testing.T) {
	const valid = `{"error":{"message":"No such supplier"}}`
	base := rejection(t, response(404, valid))
	if base.Reason != "No such supplier" {
		t.Errorf("complete response lost: %#v", base)
	}
	base.Reason = ""
	interrupted := response(404, valid)
	interrupted.ContentLength = int64(len(valid) + 1)
	missing := response(404, "")
	missing.Body = nil
	for _, resp := range []*http.Response{missing, interrupted, response(404, valid+"?"), response(404, valid+strings.Repeat(" ", 1<<20)), response(404, `{"message":"wrong"}`), response(404, `{"error":{"message":42}}`), response(404, `{"error":{"message":" \n "}}`), response(404, `{"error":{"message":"`+strings.Repeat("x", 310)+orKey+`"}}`), response(404, `{"error":{"message":"`+orKey+`"}}`)} {
		if got := rejection(t, resp); got != base {
			t.Errorf("unsafe diagnostic %#v, want %#v", got, base)
		}
	}
}
