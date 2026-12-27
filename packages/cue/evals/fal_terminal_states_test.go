package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func Test_CUE_219_FalCompletedResultRejectionSurvivesSettlement(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			job := f.enqueue(t)
			poll := []string{"poll", job.Ref}

			// A status endpoint error leaves the request queued.
			statusError := falStatus("COMPLETED", falQueueID)
			statusError.response = billingResponse(status, `{}`)
			assertInterviewRejection(t, f.exchange(t, poll, statusError))
			f.assertQueued(t, f.call(t, "", zeroFalTraffic(t), "show", job.Ref), job.Ref)

			failed := f.exchange(t, poll, falStatus("COMPLETED", falQueueID), falFailedResult(status))
			assertFalPollFailure(t, failed, job.Ref)
			assertFalResultState(t, f, job.Ref, "failed", failed.Error.Code, status)
			before := settlementJobs(t, f.host, f.current, 1)[job.Ref]
			assertUnsettledCharge(t, before, f.order.grant.ReserveMicros)
			assertInterruptedBudget(t, f.call(t, "", zeroFalTraffic(t), "budget"), f.current, f.order)

			repeat := f.call(t, falQueueKey, zeroFalTraffic(t), poll...)
			assertPlaybackFailure(t, repeat, failed.Error.Code)
			assertSceneErrorSubject(t, repeat, job.Ref)
			assertLedgerSuccess(t, f.call(t, "", zeroFalTraffic(t), manualChargeArgs(job.Ref, 0)...), f.current)
			assertSettledCharge(t, settlementJobs(t, f.host, f.current, 1)[job.Ref], before, 0, 0)
			assertSettlementBudget(t, f.host, f.current, 0, 0, 0, 0)
			coldPoll := f.host.playback.reopenProcess(t, f.root, f.host.at, "--cue-provider-guard-process", poll...)
			assertPlaybackFailure(t, coldPoll, failed.Error.Code)
			assertSceneErrorSubject(t, coldPoll, job.Ref)
			assertFalResultState(t, f, job.Ref, "failed", failed.Error.Code, status)
		})
	}
}

func Test_CUE_220_OtherFalResultErrorsStayQueued(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusUnauthorized, http.StatusNotFound,
		http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := newFalQueueFixture(t, "layered-fal@1")
			job := f.enqueue(t)
			poll := []string{"poll", job.Ref}
			failed := f.exchange(t, poll, falStatus("COMPLETED", falQueueID), falFailedResult(status))
			assertFalPollFailure(t, failed, job.Ref)
			assertFalResultState(t, f, job.Ref, "queued", failed.Error.Code, status)
			assertInterruptedBudget(t, f.call(t, "", zeroFalTraffic(t), "budget"), f.current, f.order)

			// A subsequent poll must reach the result endpoint and retain its latest failure.
			failed = f.exchange(t, poll, falStatus("COMPLETED", falQueueID), falFailedResult(http.StatusBadGateway))
			assertFalPollFailure(t, failed, job.Ref)
			assertFalResultState(t, f, job.Ref, "queued", failed.Error.Code, http.StatusBadGateway)
		})
	}
}

func Test_CUE_220_SettledFalResultErrorAllowsReorderAndLateTake(t *testing.T) {
	relay := openRouterRelay(t)
	f := newFalQueueFixture(t, "integrated-fal@1")
	original := f.order
	job := f.enqueue(t)
	failed := f.exchange(t, []string{"poll", job.Ref}, falStatus("COMPLETED", falQueueID), falFailedResult(http.StatusServiceUnavailable))
	assertFalPollFailure(t, failed, job.Ref)
	before := settlementJobs(t, f.host, f.current, 1)[job.Ref]
	assertUnsettledCharge(t, before, original.grant.ReserveMicros)
	assertPendingEstimate(t, f.call(t, "", zeroFalTraffic(t), "estimate", "01"), f.current, job, 0, 0)

	const charge = 37
	assertLedgerSuccess(t, f.call(t, "", zeroFalTraffic(t), manualChargeArgs(job.Ref, charge)...), f.current)
	assertSettledCharge(t, settlementJobs(t, f.host, f.current, 1)[job.Ref], before, charge, 0)
	assertSettlementBudget(t, f.host, f.current, charge, 0, 0, 0)
	f.host.at = f.host.at.Add(time.Minute)
	fresh := f.host.issuePerformance(t, f.current)
	if fresh.Quote == original.quote.Quote || fresh.RequestDigest != original.quote.RequestDigest {
		t.Fatalf("expected a fresh quote for the exact same request, got %+v", fresh)
	}
	f.order = reservationOrder{fresh, grantOpenRouterQuote(t, f.host, f.current, fresh, f.host.at.Add(20*time.Minute))}
	if f.order.grant.ID == original.grant.ID {
		t.Fatal("a new order requires an unused grant")
	}

	const newRequest = "fixture-reordered_fal-2"
	post := falExchange{method: http.MethodPost, url: falQueueBase + "/text-to-audio", auth: "Key " + falQueueKey,
		response: billingResponse(http.StatusOK, fmt.Sprintf(`{"request_id":%q}`, newRequest)), check: func(req *http.Request) {
			f.assertPostBody(t, req)
			assertSettlementBudget(t, f.host, f.current, charge, f.order.grant.ReserveMicros, 1, 0)
		}}
	queued := f.exchange(t, f.order.args(), post)
	reordered := f.assertQueued(t, queued, "")
	if reordered.Ref == job.Ref || editorialField[string](t, queued.body, "request_id") != newRequest {
		t.Fatalf("expected a second queue entry for the new provider request, got %s", queued.body)
	}
	assertSameReservation(t, readSubmitJob(t, f.call(t, falQueueKey, zeroFalTraffic(t), original.args()...), f.current), job)
	assertSameReservation(t, f.assertQueued(t, f.call(t, falQueueKey, zeroFalTraffic(t), f.order.args()...), reordered.Ref), reordered)
	assertSettlementBudget(t, f.host, f.current, charge, f.order.grant.ReserveMicros, 1, 0)

	newStatus := falStatus("COMPLETED", newRequest)
	newResult := falResult(falQueueMedia)
	newResult.url = falQueueBase + "/requests/" + newRequest
	newStatus.url = newResult.url + "/status"
	ready := f.assertReady(t, f.exchange(t, []string{"poll", reordered.Ref}, newStatus, newResult,
		falMedia(falQueueMedia, openRouterAudioResponse(relay, ""))), reordered.Ref)
	assertOpenRouterTake(t, f.host, f.current, ready, "01", relay)

	// A valid MP3 with an ID3v1 tag gives the late response its own byte digest.
	tag := make([]byte, 128)
	copy(tag, "TAG")
	lateMedia := append(bytes.Clone(relay), tag...)
	newHold := f.order.grant.ReserveMicros
	f.order = original
	late := f.assertReady(t, f.exchange(t, []string{"poll", job.Ref}, falStatus("COMPLETED", falQueueID), falResult(falQueueMedia),
		falMedia(falQueueMedia, openRouterAudioResponse(lateMedia, ""))), job.Ref)
	if ready.Take == late.Take {
		t.Fatalf("the late recording reused the other order's take %s", late.Take)
	}
	assertOpenRouterTake(t, f.host, f.current, late, "01", lateMedia)
	assertOpenRouterTake(t, f.host, f.current, ready, "01", relay)
	jobs := settlementJobs(t, f.host, f.current, 2)
	assertSameReservation(t, jobs[job.Ref].submitJobView, late)
	assertSameReservation(t, jobs[ready.Ref].submitJobView, ready)
	assertUnsettledCharge(t, jobs[ready.Ref], newHold)
	assertSettlementBudget(t, f.host, f.current, charge, newHold, 1, 0)
}

func Test_CUE_221_FalAcknowledgmentRecoversAcrossProcesses(t *testing.T) {
	relay := openRouterRelay(t)
	f := newFalQueueFixture(t, "layered-fal@1")
	db := openDeliveryCatalog(t, f.root)
	post := f.post(t, fmt.Sprintf(`{"request_id":%q}`, falQueueID))
	checkPost := post.check
	var job submitJobView
	var release func()
	post.check = func(req *http.Request) {
		checkPost(req)
		job = interruptedJob(t, f.call(t, "", zeroFalTraffic(t), "jobs"), f.current, f.order)
		// The reservation is visible, and the provider is about to acknowledge it.
		release = holdCatalogWriteLock(t, db)
	}
	result := f.exchange(t, f.order.args(), post)
	if release == nil {
		t.Fatal("the catalog must refuse writes after the intercepted POST")
	}
	release()
	assertInterviewRejection(t, result)
	assertSceneErrorSubject(t, result, job.Ref)
	var acknowledgment struct {
		RequestID string `json:"request_id"`
	}
	requireOK(t, json.Unmarshal(result.body, &acknowledgment))
	if acknowledgment.RequestID != falQueueID {
		t.Errorf("failed submission must report provider request ID %q, got %s", falQueueID, result.body)
	}
	assertInterruptedBudget(t, f.call(t, "", zeroFalTraffic(t), "budget"), f.current, f.order)

	recovered := f.host.playback.reopenProcess(t, f.root, f.host.at, "--cue-provider-guard-process", "recover", job.Ref)
	queued := f.assertQueued(t, recovered, job.Ref)
	if id := editorialField[string](t, recovered.body, "request_id"); id != falQueueID {
		t.Errorf("recovery must restore provider request ID %q, got %s", falQueueID, recovered.body)
	}
	assertSameReservation(t, f.assertQueued(t, f.call(t, falQueueKey, zeroFalTraffic(t), f.order.args()...), job.Ref), queued)
	assertInterruptedBudget(t, f.call(t, "", zeroFalTraffic(t), "budget"), f.current, f.order)

	poll := []string{"poll", job.Ref}
	f.assertQueued(t, f.exchange(t, poll, falStatus("IN_PROGRESS", falQueueID)), job.Ref)
	ready := f.assertReady(t, f.exchange(t, poll, falStatus("COMPLETED", falQueueID), falResult(falQueueMedia),
		falMedia(falQueueMedia, openRouterAudioResponse(relay, ""))), job.Ref)
	assertOpenRouterTake(t, f.host, f.current, ready, "01", relay)
	assertUnsettledCharge(t, settlementJobs(t, f.host, f.current, 1)[job.Ref], f.order.grant.ReserveMicros)
}

func falFailedResult(status int) falExchange {
	return falExchange{method: http.MethodGet, url: falQueueBase + "/requests/" + falQueueID, auth: "Key " + falQueueKey,
		response: billingResponse(status, `{"detail":"fixture result unavailable"}`)}
}

func assertFalPollFailure(t *testing.T, result commandResult, ref string) {
	t.Helper()
	assertInterviewRejection(t, result)
	assertSceneErrorSubject(t, result, ref)
}

func assertFalResultState(t *testing.T, f *falQueueFixture, ref, status, code string, httpStatus int) {
	t.Helper()
	shown := f.host.playback.reopen(t, f.root, f.host.at, "show", ref)
	job := readSubmitJob(t, shown, f.current)
	f.assertOrder(t, job, ref)
	var detail struct {
		FailureCode string `json:"failure_code"`
		HTTPStatus  int    `json:"http_status"`
	}
	requireOK(t, json.Unmarshal(shown.body, &detail))
	if job.Status != status || job.Take != "" || detail.FailureCode == "" || detail.FailureCode != code || detail.HTTPStatus != httpStatus {
		t.Errorf("expected %s with failure %s (HTTP %d) and no take, got %s", status, code, httpStatus, shown.body)
	}
}
