package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	falQueueBase  = "https://queue.fal.run/bytedance/seed-audio-1.5"
	falQueueKey   = "cue-eval-fake-fal-queue-key"
	falQueueID    = "fixture-render_7f-3"
	falQueueMedia = "https://audio.fal.media/cue-fixtures/bell.mp3?variant=original"
)

func Test_CUE_202_FalEnqueueReservesAndReusesOneJob(t *testing.T) {
	relay := openRouterRelay(t)
	f := newFalQueueFixture(t, "layered-fal@1")
	job := f.enqueue(t)
	f.assertQueued(t, f.call(t, "", zeroFalTraffic(t), "show", job.Ref), job.Ref)

	// The same project can still submit its dialogue with the synchronous adapter.
	dialogue := f.quotes["performance"]
	grant := grantOpenRouterQuote(t, f.host, f.current, dialogue, f.host.at.Add(20*time.Minute))
	f.current, _ = deliverReservationOrder(t, f.host, f.current, reservationOrder{dialogue, grant}, relay)
	assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros+grant.ReserveMicros, 2, 0)

	f.host.at = time.UnixMilli(f.order.quote.ExpiresAt).Add(time.Second)
	beforeBudget, beforeJobs := f.call(t, "", zeroFalTraffic(t), "budget"), f.call(t, "", zeroFalTraffic(t), "jobs")
	f.assertQueued(t, f.call(t, "", zeroFalTraffic(t), f.order.args()...), job.Ref)
	assertSubmitSnapshot(t, beforeBudget, f.call(t, "", zeroFalTraffic(t), "budget"))
	assertSubmitSnapshot(t, beforeJobs, f.call(t, "", zeroFalTraffic(t), "jobs"))
}

func Test_CUE_202_FalPreflightRefusesMissingKeyGrantAndFunds(t *testing.T) {
	f := newFalQueueFixture(t, "layered-fal@1")
	f.assertPreflight(t, "", f.order.args(), "", "", "FAL_KEY")
	f.assertPreflight(t, falQueueKey, []string{"submit", f.order.quote.Quote, "--grant", "g_missing"},
		"GRANT_NOT_FOUND", "g_missing", "")

	limit := f.order.grant.ReserveMicros - 1
	assertSpendBudget(t, f.call(t, "", zeroFalTraffic(t), "budget", "--set", strconv.FormatInt(limit, 10)),
		f.current, spendBudget{limit: limit, available: limit})
	f.assertPreflight(t, falQueueKey, f.order.args(), "INSUFFICIENT_BUDGET", "", "")
}

func Test_CUE_202_FalChecksAttachmentPermissionOnEnqueue(t *testing.T) {
	f := newFalQueueFixture(t, "integrated-fal@1")
	f.current = assertSceneWrite(t, f.current, f.call(t, "", zeroFalTraffic(t), "reference", "--voice", "pilot",
		"--withdraw-generation", "--base", f.current.Revision, "--reason", "The pilot withdrew generation permission."))
	withdrawn := f.assertPreflight(t, falQueueKey, f.order.args(), "", "", "(?i)recast|permit-generation|cue reference")
	if !bytes.Contains(withdrawn.body, []byte("pilot")) {
		t.Errorf("the withdrawal diagnostic must identify the affected voice, got %s", withdrawn.body)
	}

	// Identical audio authorized again has a new permission revision.
	f.permit(t, "pilot", 2*reelRate, 3400)
	fresh := f.host.issuePerformance(t, f.current)
	if fresh.RequestDigest != f.order.quote.RequestDigest || fresh.Quote == f.order.quote.Quote {
		t.Fatalf("expected the same model inputs with a new quote after reauthorization, got %+v", fresh)
	}
	f.assertPreflight(t, falQueueKey, f.order.args(), "", "", "")
	f.assertPreflight(t, falQueueKey, []string{"submit", fresh.Quote, "--grant", f.order.grant.ID}, "", "", "")
	f.order = reservationOrder{fresh, grantOpenRouterQuote(t, f.host, f.current, fresh, f.host.at.Add(20*time.Minute))}
	f.enqueue(t)
}

func Test_CUE_202_FalEnqueueValidatesWireReferenceDuration(t *testing.T) {
	f := newFalQueueFixture(t, "integrated-fal@1")
	f.permit(t, "pilot", 2*reelRate-1, 3400)
	quote := f.host.issuePerformance(t, f.current)
	grant := grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(20*time.Minute))
	order := reservationOrder{quote, grant}
	f.assertPreflight(t, falQueueKey, order.args(), "INVALID_WIRE_REFERENCES", "pilot", "")
}

func Test_CUE_202_FalRejectsInvalidRequestIDsWithoutReposting(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"missing", "{}"},
		{"empty", `{"request_id":""}`},
		{"whitespace", `{"request_id":" "}`},
		{"number", `{"request_id":42}`},
		{"path", `{"request_id":"fixture/lookalike"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			result := f.exchange(t, f.order.args(), f.post(t, tc.body))
			assertInterviewRejection(t, result)
			jobs := readSubmitJobs(t, f.call(t, "", zeroFalTraffic(t), "jobs"), f.current)
			if len(jobs) != 1 || jobs[0].Status == "queued" || jobs[0].Status == "ready" || jobs[0].Take != "" {
				t.Fatalf("invalid queue acknowledgment must leave one nonplayable attempt, got %+v", jobs)
			}
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
			before := f.call(t, "", zeroFalTraffic(t), "jobs")
			f.call(t, "", zeroFalTraffic(t), f.order.args()...)
			assertSubmitSnapshot(t, before, f.call(t, "", zeroFalTraffic(t), "jobs"))
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
		})
	}
}

func Test_CUE_203_FalPollRejectsUnknownLocalJob(t *testing.T) {
	f := newFalQueueFixture(t, "layered-fal@1")
	result := f.call(t, falQueueKey, zeroFalTraffic(t), "poll", "job:missing-fixture")
	assertPlaybackFailure(t, result, "JOB_NOT_FOUND")
	assertSceneErrorSubject(t, result, "job:missing-fixture")
	assertSpendBudget(t, f.call(t, "", zeroFalTraffic(t), "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_203_FalPollChecksStatusAndIdentityBeforeFetchingResult(t *testing.T) {
	relay := openRouterRelay(t)
	f := newFalQueueFixture(t, "layered-fal@1")
	job := f.enqueue(t)
	args := []string{"poll", job.Ref}
	for _, state := range []string{"IN_QUEUE", "IN_PROGRESS"} {
		t.Run(state, func(t *testing.T) {
			f.assertQueued(t, f.exchange(t, args, falStatus(state, falQueueID)), job.Ref)
		})
	}
	for _, tc := range []struct{ name, state, requestID string }{
		{"unknown status", "FINISHED", falQueueID},
		{"conflicting request", "COMPLETED", "fixture-other-job"},
		{"missing identity", "COMPLETED", ""},
		{"conflicting pending request", "IN_PROGRESS", "fixture-other-job"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.exchange(t, args, falStatus(tc.state, tc.requestID))
			assertInterviewRejection(t, result)
			f.assertQueued(t, f.call(t, "", zeroFalTraffic(t), "show", job.Ref), job.Ref)
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
		})
	}

	// Completion has to recover after a rejected response for the same attempt.
	result := f.exchange(t, args, falStatus("COMPLETED", falQueueID), falResult(falQueueMedia),
		falMedia(falQueueMedia, openRouterAudioResponse(relay, "")))
	f.assertReady(t, result, job.Ref)
}

func Test_CUE_204_FalMediaIsVerifiedPlayableAndSettledManually(t *testing.T) {
	relay := openRouterRelay(t)
	for _, tc := range []struct{ name, url string }{
		{"apex", "https://fal.media/cue-fixtures/bell.mp3"},
		{"subdomain", falQueueMedia},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			job := f.enqueue(t)
			args := []string{"poll", job.Ref}
			ready := f.assertReady(t, f.exchange(t, args, falStatus("COMPLETED", falQueueID),
				falResult(tc.url), falMedia(tc.url, openRouterAudioResponse(relay, ""))), job.Ref)
			assertOpenRouterTake(t, f.host, f.current, ready, "01", relay)

			before := settlementJobs(t, f.host, f.current, 1)[job.Ref]
			assertUnsettledCharge(t, before, f.order.grant.ReserveMicros)
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
			assertSameReservation(t, f.assertReady(t, f.call(t, "", zeroFalTraffic(t), args...), job.Ref), ready)
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)

			lookup := f.call(t, "", zeroFalTraffic(t), "sync-cost", job.Ref)
			assertPlaybackFailure(t, lookup, "MANUAL_CHARGE_REQUIRED")
			assertSceneErrorSubject(t, lookup, job.Ref)
			assertSubmitRecovery(t, lookup, "(?i)cue charge")
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)

			actual := f.order.grant.ReserveMicros - 1
			assertLedgerSuccess(t, f.call(t, "", zeroFalTraffic(t), manualChargeArgs(job.Ref, actual)...), f.current)
			assertSettledCharge(t, settlementJobs(t, f.host, f.current, 1)[job.Ref], before, actual, 0)
			assertSameReservation(t, f.assertReady(t, f.call(t, "", zeroFalTraffic(t), args...), job.Ref), ready)
			assertSettlementBudget(t, f.host, f.current, actual, 0, 0, 0)
			assertOpenRouterTake(t, f.host, f.current, ready, "01", relay)
		})
	}
}

func Test_CUE_204_FalRejectsUnsafeMediaDestinationsBeforeDownload(t *testing.T) {
	for _, tc := range []struct{ name, url string }{
		{"http", "http://fal.media/bell.mp3"},
		{"suffix lookalike", "https://notfal.media/bell.mp3"},
		{"prefix lookalike", "https://fal.media.example.invalid/bell.mp3"},
		{"userinfo", "https://reader:fixture@fal.media/bell.mp3"},
		{"explicit default port", "https://fal.media:443/bell.mp3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			job := f.enqueue(t)
			result := f.exchange(t, []string{"poll", job.Ref}, falStatus("COMPLETED", falQueueID), falResult(tc.url))
			f.assertRejectedMedia(t, result, job.Ref)
		})
	}
}

func Test_CUE_204_FalRejectsRedirectsAndUnverifiedAudio(t *testing.T) {
	relay := openRouterRelay(t)
	for _, tc := range []struct {
		name  string
		audio func(t *testing.T) *http.Response
	}{
		{"redirect within fal.media", func(t *testing.T) *http.Response {
			response := billingResponse(http.StatusTemporaryRedirect, "")
			response.Header.Set("Location", "https://fal.media/other/bell.mp3")
			return response
		}},
		{"undecodable MP3", func(t *testing.T) *http.Response {
			return openRouterAudioResponse([]byte("Provider response without decodable audio."), "")
		}},
		{"silent MP3", func(t *testing.T) *http.Response {
			return openRouterAudioResponse(bytes.Repeat(silentMP3Frame(false), 4), "")
		}},
		{"interrupted media", func(t *testing.T) *http.Response {
			response := openRouterAudioResponse(nil, "")
			response.Body = io.NopCloser(io.MultiReader(bytes.NewReader(relay), openRouterInterruptedReader{}))
			return response
		}},
		{"oversize streaming media", func(t *testing.T) *http.Response {
			response := openRouterAudioResponse(nil, "")
			response.Body = io.NopCloser(io.MultiReader(bytes.NewReader(relay),
				&falOversizeBody{remaining: (64 << 20) + 1 - len(relay), t: t}))
			return response
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			job := f.enqueue(t)
			result := f.exchange(t, []string{"poll", job.Ref}, falStatus("COMPLETED", falQueueID),
				falResult(falQueueMedia), falMedia(falQueueMedia, tc.audio(t)))
			f.assertRejectedMedia(t, result, job.Ref)
		})
	}
}

// The response has no announced length. A bounded read must stop before EOF.
type falOversizeBody struct {
	t         *testing.T
	remaining int
}

func (b *falOversizeBody) Read(p []byte) (int, error) {
	if b.remaining == 0 {
		b.t.Error("the media reader read beyond the audio limit plus one byte")
		return 0, io.EOF
	}
	n := min(len(p), b.remaining)
	clear(p[:n])
	b.remaining -= n
	return n, nil
}

type falQueueFixture struct {
	*wireSceneFixture
	order  reservationOrder
	quotes map[string]recordingQuoteJob
	wire   wireExportJob
}

func newFalQueueFixture(t *testing.T, strategy string) *falQueueFixture {
	t.Helper()
	f := newWireScene(t, strategy)
	jobs, job := []string{"performance", "room", "bell"}, "bell"
	if strategy == "integrated-fal@1" {
		jobs, job = []string{"performance"}, "performance"
		f.permit(t, "pilot", 2*reelRate, 3400)
		f.permit(t, "dispatcher", 3*reelRate, 2600)
	}
	f.save(t)
	fundSpendProject(t, f.host, f.current)
	quotes := indexQuoteJobs(t, readSceneQuote(t, f.current, f.call(t, "estimate", "01")), jobs...)
	quote := quotes[job]
	wire := f.export(t, "01", jobs...)[len(jobs)-1]
	if quote.Provider != "fal" || wire.Via != "fal" || wire.Job != quote.Job || wire.RequestDigest != quote.RequestDigest {
		t.Fatalf("fixture requires matching fal quote and wire export for %s", job)
	}
	grant := grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(20*time.Minute))
	return &falQueueFixture{wireSceneFixture: f, order: reservationOrder{quote, grant}, quotes: quotes, wire: wire}
}

func (f *falQueueFixture) call(t *testing.T, key string, transport http.RoundTripper, args ...string) commandResult {
	t.Helper()
	var out, stderr bytes.Buffer
	status := cue.RunWith(append([]string{"--project", f.root}, args...), strings.NewReader(""), &out, &stderr,
		func(name string) string {
			switch name {
			case "FAL_KEY":
				return key
			case "OPENROUTER_API_KEY":
				if key == "" {
					return quoteEvalOpenRouterKey
				}
				return ""
			default:
				return playbackEnv(f.host.playback.cache)(name)
			}
		}, func() time.Time { return f.host.at }, transport)
	for _, secret := range []string{falQueueKey, quoteEvalOpenRouterKey} {
		if strings.Contains(out.String(), secret) || strings.Contains(stderr.String(), secret) {
			t.Fatal("Cue exposed a simulated provider credential")
		}
	}
	return decodePlaybackResult(t, status, out.Bytes(), stderr.Bytes())
}

func (f *falQueueFixture) enqueue(t *testing.T) submitJobView {
	t.Helper()
	result := f.exchange(t, f.order.args(), f.post(t, fmt.Sprintf(`{"request_id":%q}`, falQueueID)))
	job := f.assertQueued(t, result, "")
	pending := settlementJobs(t, f.host, f.current, 1)[job.Ref]
	assertSameReservation(t, pending.submitJobView, job)
	assertUnsettledCharge(t, pending, f.order.grant.ReserveMicros)
	return job
}

func (f *falQueueFixture) assertPreflight(t *testing.T, key string, args []string, code, subject, guidance string) commandResult {
	t.Helper()
	budget, jobs := f.call(t, "", zeroFalTraffic(t), "budget"), f.call(t, "", zeroFalTraffic(t), "jobs")
	result := f.call(t, key, zeroFalTraffic(t), args...)
	assertInterviewRejection(t, result)
	if code != "" {
		assertPlaybackFailure(t, result, code)
	}
	if subject != "" {
		assertSceneErrorSubject(t, result, subject)
	}
	if guidance != "" {
		assertSubmitRecovery(t, result, guidance)
	}
	assertSubmitSnapshot(t, budget, f.call(t, "", zeroFalTraffic(t), "budget"))
	assertSubmitSnapshot(t, jobs, f.call(t, "", zeroFalTraffic(t), "jobs"))
	return result
}

func (f *falQueueFixture) assertQueued(t *testing.T, result commandResult, ref string) submitJobView {
	t.Helper()
	job := readSubmitJob(t, result, f.current)
	f.assertOrder(t, job, ref)
	if job.Status != "queued" || job.Take != "" {
		t.Fatalf("expected queued work with no take, got %s", result.body)
	}
	return job
}

func (f *falQueueFixture) assertReady(t *testing.T, result commandResult, ref string) submitJobView {
	t.Helper()
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
	job := readSubmitJob(t, result, f.current)
	f.assertOrder(t, job, ref)
	if job.Status != "ready" || !strings.HasPrefix(job.Take, "take:") {
		t.Fatalf("expected ready work with a retained take, got %s", result.body)
	}
	return job
}

func (f *falQueueFixture) assertOrder(t *testing.T, job submitJobView, ref string) {
	t.Helper()
	if !strings.HasPrefix(job.Ref, "job:") || (ref != "" && job.Ref != ref) ||
		job.Job != f.order.quote.Job || job.Provider != "fal" || job.RequestDigest != f.order.quote.RequestDigest ||
		job.Quote != f.order.quote.Quote || job.Grant != f.order.grant.ID {
		t.Fatalf("expected the original fal order, got %+v", job)
	}
}

func (f *falQueueFixture) assertRejectedMedia(t *testing.T, result commandResult, ref string) {
	t.Helper()
	assertInterviewRejection(t, result)
	job := settlementJobs(t, f.host, f.current, 1)[ref]
	f.assertOrder(t, job.submitJobView, ref)
	if job.Status == "ready" || job.Take != "" {
		t.Errorf("rejected media yielded a playable provider job: %+v", job)
	}
	takes := f.call(t, "", zeroFalTraffic(t), "takes", "01")
	assertLedgerSuccess(t, takes, f.current)
	if sounds := editorialField[[]listedPerformance](t, takes.body, "sound_jobs"); len(sounds) != 0 {
		t.Errorf("rejected media registered a sound take: %+v", sounds)
	}
	assertUnsettledCharge(t, job, f.order.grant.ReserveMicros)
	assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
}

func (f *falQueueFixture) post(t *testing.T, body string) falExchange {
	t.Helper()
	return falExchange{method: http.MethodPost, url: falQueueBase + "/text-to-audio", auth: "Key " + falQueueKey,
		response: billingResponse(http.StatusOK, body), check: func(req *http.Request) {
			t.Helper()
			f.assertPostBody(t, req)
			// Check visibility through independent invocations before the provider acknowledges the request.
			assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
			jobs := readSubmitJobs(t, f.call(t, "", zeroFalTraffic(t), "jobs"), f.current)
			if len(jobs) != 1 || jobs[0].Status != "reserved" || jobs[0].Take != "" ||
				jobs[0].HoldMicros == nil || *jobs[0].HoldMicros != f.order.grant.ReserveMicros {
				t.Fatalf("expected one durably reserved attempt before the POST response, got %+v", jobs)
			}
			f.assertOrder(t, jobs[0], "")
		}}
}

func (f *falQueueFixture) assertPostBody(t *testing.T, req *http.Request) {
	t.Helper()
	if req.Body == nil {
		t.Fatal("fal submission omitted the compiled wire body")
	}
	defer req.Body.Close()
	data, err := io.ReadAll(req.Body)
	requireOK(t, err)
	var got, want map[string]any
	requireOK(t, json.Unmarshal(data, &got))
	requireOK(t, json.Unmarshal(f.wire.Body, &want))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fal submission body must equal the wire export for %s", f.wire.Job)
	}
}

type falExchange struct {
	method, url, auth string
	response          *http.Response
	check             func(*http.Request)
}

func falStatus(state, id string) falExchange {
	body := fmt.Sprintf(`{"status":%q}`, state)
	if id != "" {
		body = fmt.Sprintf(`{"status":%q,"request_id":%q}`, state, id)
	}
	return falExchange{method: http.MethodGet, url: falQueueBase + "/requests/" + falQueueID + "/status",
		auth: "Key " + falQueueKey, response: billingResponse(http.StatusOK, body)}
}

func falResult(mediaURL string) falExchange {
	return falExchange{method: http.MethodGet, url: falQueueBase + "/requests/" + falQueueID,
		auth: "Key " + falQueueKey, response: billingResponse(http.StatusOK, fmt.Sprintf(`{"audio":{"url":%q}}`, mediaURL))}
}

func falMedia(mediaURL string, response *http.Response) falExchange {
	return falExchange{method: http.MethodGet, url: mediaURL, response: response}
}

func zeroFalTraffic(t *testing.T) http.RoundTripper {
	t.Helper()
	return priceTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected provider exchange: %s %s", req.Method, req.URL.Redacted())
		return nil, fmt.Errorf("unexpected provider exchange")
	})
}

func (f *falQueueFixture) exchange(t *testing.T, args []string, steps ...falExchange) commandResult {
	t.Helper()
	var calls int
	result := f.call(t, falQueueKey, priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls > len(steps) {
			return zeroFalTraffic(t).RoundTrip(req)
		}
		step := steps[calls-1]
		if req.Method != step.method || req.URL.String() != step.url {
			t.Errorf("exchange %d = %s %s, want %s %s", calls, req.Method, req.URL.Redacted(), step.method, step.url)
			return nil, fmt.Errorf("unexpected provider destination")
		}
		auth := req.Header.Values("Authorization")
		if (step.auth == "" && len(auth) != 0) ||
			(step.auth != "" && (len(auth) != 1 || auth[0] != step.auth)) {
			t.Errorf("exchange %d has incorrect Authorization for %s", calls, req.URL.Host)
		}
		if step.check != nil {
			step.check(req)
		}
		return step.response, nil
	}), args...)
	if calls != len(steps) {
		t.Errorf("got %d provider exchanges, want %d, command returned %s", calls, len(steps), result.body)
	}
	return result
}
