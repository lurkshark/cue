package evals_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"
)

func Test_CUE_216_SettledFailedOrUncertainRequestCanBeOrderedAgain(t *testing.T) {
	relay := openRouterRelay(t)
	for _, tc := range []struct {
		status, failure string
		charge          int64
		response        func() (*http.Response, error)
	}{
		{"failed", "OPENROUTER_RESPONSE_FAILED", 0, func() (*http.Response, error) {
			return billingResponse(http.StatusTooManyRequests, `{}`), nil
		}},
		{"uncertain", "OPENROUTER_TIMEOUT", 37, func() (*http.Response, error) {
			return nil, context.DeadlineExceeded
		}},
	} {
		t.Run(tc.status, func(t *testing.T) {
			f, host := newSpendScene(t)
			current := f.current
			quote := host.issuePerformance(t, current)
			original := reservationOrder{quote, grantOpenRouterQuote(t, host, current, quote, host.at.Add(20*time.Minute))}
			originalQuote := reservationOrder{quote, grantOpenRouterQuote(t, host, current, quote, host.at.Add(30*time.Minute))}
			if originalQuote.grant.ID == original.grant.ID {
				t.Fatal("the replay fixture needs a second grant for the original quote")
			}
			read := func(args ...string) commandResult {
				return host.playback.reopen(t, host.root, host.at, args...)
			}
			failed := submitSettlementFixture(t, host, original, tc.response)
			assertPlaybackFailure(t, failed, tc.failure)
			job := interruptedJob(t, read("jobs"), current, original)
			assertSceneErrorSubject(t, failed, job.Ref)
			if job.Status != tc.status {
				t.Fatalf("original attempt status = %q, want %q", job.Status, tc.status)
			}
			before := settlementJobs(t, host, current, 1)[job.Ref]
			assertLedgerSuccess(t, read(manualChargeArgs(job.Ref, tc.charge)...), current)
			assertSettledCharge(t, settlementJobs(t, host, current, 1)[job.Ref], before, tc.charge, 0)
			assertSettlementBudget(t, host, current, tc.charge, 0, 0, 0)

			freshQuote := host.issuePerformance(t, current)
			if freshQuote.Quote == quote.Quote || freshQuote.RequestDigest != quote.RequestDigest {
				t.Fatalf("reordering needs a new quote for the exact original request, got %+v", freshQuote)
			}
			fresh := reservationOrder{freshQuote, grantOpenRouterQuote(t, host, current, freshQuote, host.at.Add(30*time.Minute))}

			missingKey := assertSubmitPreflight(t, host, current, "", fresh.quote, fresh.grant)
			assertSubmitRecovery(t, missingKey, `OPENROUTER_API_KEY`)
			zero := read("budget", "--set", "0")
			assertSpendBudget(t, zero, current, spendBudget{confirmed: tc.charge})
			assertFailedReservation(t, host, current, fresh, func(result commandResult) {
				assertPlaybackFailure(t, result, "INSUFFICIENT_BUDGET")
				assertSceneErrorSubject(t, result, fresh.grant.ID)
			})
			assertSpendBudget(t, read("budget", "--set", fmt.Sprint(spendFunds)), current,
				spendBudget{limit: spendFunds, confirmed: tc.charge, available: spendFunds - tc.charge})

			const newGeneration = "fixture-reordered-generation"
			result := submitSettlementFixture(t, host, fresh, func() (*http.Response, error) {
				assertSpendBudget(t, read("budget"), current, spendBudget{
					limit: spendFunds, confirmed: tc.charge, held: fresh.grant.ReserveMicros, pending: 1,
					available: spendFunds - tc.charge - fresh.grant.ReserveMicros,
				})
				return openRouterAudioResponse(relay, newGeneration), nil
			})
			assertInterviewSuccess(t, result, current.Project)
			current = result.projectIdentity
			reordered := readSubmitJob(t, result, current)
			if reordered.Ref == job.Ref || reordered.Ref == "" {
				t.Fatalf("reorder returned the original attempt: %s", result.body)
			}
			ready := assertReadyOpenRouterJob(t, read("show", reordered.Ref), current, reordered.Ref, fresh.quote, fresh.grant, newGeneration)
			jobs := settlementJobs(t, host, current, 2)
			assertSettledCharge(t, jobs[job.Ref], before, tc.charge, 0)
			assertUnsettledCharge(t, jobs[ready.Ref], fresh.grant.ReserveMicros)
			assertOpenRouterTake(t, host, current, ready, "01", relay)

			ledger := read("jobs")
			for _, replay := range []struct {
				order reservationOrder
				want  submitJobView
			}{{original, job}, {originalQuote, job}, {fresh, ready}} {
				result := host.playback.reopenProcess(t, host.root, host.at, "--cue-provider-guard-process", replay.order.args()...)
				assertSameReservation(t, readSubmitJob(t, result, current), replay.want)
				if replay.want.Ref == job.Ref {
					charge := editorialField[*int64](t, result.body, "charge_micros")
					if charge == nil || *charge != tc.charge {
						t.Errorf("the original attempt must replay its confirmed charge of %d micros, got %s", tc.charge, result.body)
					}
				}
			}
			assertEquivalentWorkflowResults(t, ledger, read("jobs"))
			assertSettlementBudget(t, host, current, tc.charge, fresh.grant.ReserveMicros, 1, 0)
		})
	}
}

func Test_CUE_216_SettlementDoesNotReorderQueuedFalJob(t *testing.T) {
	f := newFalQueueFixture(t, "integrated-fal@1")
	quote := f.host.issuePerformance(t, f.current)
	fresh := reservationOrder{quote, grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(30*time.Minute))}
	job := f.enqueue(t)
	assertLedgerSuccess(t, f.call(t, "", zeroFalTraffic(t), manualChargeArgs(job.Ref, 0)...), f.current)
	before := f.call(t, "", zeroFalTraffic(t), "jobs")
	replayed := f.call(t, falQueueKey, zeroFalTraffic(t), fresh.args()...)
	assertSameReservation(t, readSubmitJob(t, replayed, f.current), job)
	assertEquivalentWorkflowResults(t, before, f.call(t, "", zeroFalTraffic(t), "jobs"))
	assertSettlementBudget(t, f.host, f.current, 0, 0, 0, 0)
}

func Test_CUE_216_SettlementDoesNotReorderARecoverableDelivery(t *testing.T) {
	f := newKeptDelivery(t, "")
	quote := f.host.issuePerformance(t, f.current)
	fresh := reservationOrder{quote, grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(30*time.Minute))}
	f.submitWithRefusedReceipt(t)
	assertLedgerSuccess(t, f.reopen(t, manualChargeArgs(f.job.Ref, 0)...), f.current)

	jobs := f.reopen(t, "jobs")
	replay := f.host.playback.reopenProcess(t, f.host.root, f.host.at, "--cue-provider-guard-process", fresh.args()...)
	if replay.status == 0 {
		job := readSubmitJob(t, replay, f.current)
		if job.Ref != f.job.Ref || job.Take != "" {
			t.Errorf("the retained delivery still needs recovery, got %s", replay.body)
		}
	} else {
		assertPlaybackFailure(t, replay, "RECORDING_RECOVERY_REQUIRED")
		assertSceneErrorSubject(t, replay, f.job.Ref)
	}
	assertEquivalentWorkflowResults(t, jobs, f.reopen(t, "jobs"))
	assertSettlementBudget(t, f.host, f.current, 0, 0, 0, 0)
	recovered := f.host.playback.reopenProcess(t, f.host.root, f.host.at, "--cue-provider-guard-process", "recover", f.job.Ref)
	assertInterviewSuccess(t, recovered, f.current.Project)
	ready := assertReadyOpenRouterJob(t, recovered, recovered.projectIdentity, f.job.Ref, f.order.quote, f.order.grant, "")
	assertOpenRouterTake(t, f.host, recovered.projectIdentity, ready, "01", f.relay)
}

func Test_CUE_217_EstimateNamesTheDurableAttemptBeforeAndAfterAnAmbiguousPost(t *testing.T) {
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	order := reservationOrder{quote, grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))}
	read := func(args ...string) commandResult {
		return host.playback.reopen(t, host.root, host.at, args...)
	}
	var job submitJobView
	result := submitSettlementFixture(t, host, order, func() (*http.Response, error) {
		job = interruptedJob(t, read("jobs"), f.current, order)
		assertPendingEstimate(t, read("estimate", "01"), f.current, job, 0, 0)
		return nil, io.ErrUnexpectedEOF
	})
	assertPlaybackFailure(t, result, "OPENROUTER_UNAVAILABLE")
	assertSceneErrorSubject(t, result, job.Ref)
	assertPendingEstimate(t, read("estimate", "01", "--unknown-rate"), f.current, job, 0, 0)
	assertJobNextAction(t, read("show", job.Ref), f.current, "recover", job.Ref)
	assertInterruptedBudget(t, read("budget"), f.current, order)

	f.doc.Cues[6].Text = "The pier is clear after the last signal."
	f.writeScene(t)
	different := host.issuePerformance(t, f.current)
	if different.RequestDigest == job.RequestDigest {
		t.Fatal("the edited line must compile to a different request")
	}
}

func Test_CUE_217_QueuedRequestIsPendingAcrossScenesWhileOtherJobsAreQuoted(t *testing.T) {
	f := newFalQueueFixture(t, "layered-fal@1")
	job := f.enqueue(t)
	f.current = writeBookScene(t, f.current, "02", f.doc)
	read := func(args ...string) commandResult {
		return f.host.playback.reopen(t, f.host.root, f.host.at, args...)
	}
	var estimate, reserve int64
	for _, id := range []string{"performance", "room"} {
		quote := f.quotes[id]
		estimate += *quote.EstimateMicros
		reserve += *quote.ReserveMicros
	}
	for _, scene := range []string{"01", "02"} {
		result := read("estimate", scene)
		assertPendingEstimate(t, result, f.current, job, estimate, reserve)
		rows := indexQuoteJobs(t, readSceneQuote(t, f.current, result), "performance", "room", "bell")
		for _, id := range []string{"performance", "room"} {
			f.host.assertIssued(t, rows[id])
		}
	}
	assertJobNextAction(t, read("show", job.Ref), f.current, "poll", job.Ref)
	assertInterruptedBudget(t, read("budget"), f.current, f.order)
}

func Test_CUE_217_RejectedRequestIsPendingUntilTheDirectorCanSettleIt(t *testing.T) {
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	order := reservationOrder{quote, grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))}
	result := submitSettlementFixture(t, host, order, func() (*http.Response, error) {
		return billingResponse(http.StatusTooManyRequests, `{}`), nil
	})
	assertPlaybackFailure(t, result, "OPENROUTER_RESPONSE_FAILED")
	read := func(args ...string) commandResult {
		return host.playback.reopen(t, host.root, host.at, args...)
	}
	job := interruptedJob(t, read("jobs"), f.current, order)
	assertPendingEstimate(t, read("estimate", "01"), f.current, job, 0, 0)
	next := read("next")
	assertLedgerSuccess(t, next, f.current)
	args := editorialField[[]string](t, next.body, "next_args")
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	if len(args) < 2 || args[0] != "charge" || args[1] != job.Ref {
		t.Errorf("the rejected job's next action must lead to settlement, got %s", next.body)
	}
	assertInterruptedBudget(t, read("budget"), f.current, order)
}

func Test_CUE_218_CompletedLookupWithoutUsableCostAllowsManualCharge(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		uncertain  bool
		batch      bool
		amount     int64
	}{
		{"ready with null cost", lookupCostJSON("null"), false, false, 23},
		{"uncertain with absent cost", fmt.Sprintf(`{"data":{"id":%q}}`, reservationGeneration), true, false, 0},
		{"ready with invalid cost in batch", lookupCostJSON(`"0.2 USD"`), false, true, 41},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, current, job := newManualBillingAttempt(t, tc.uncertain)
			read := func(args ...string) commandResult {
				return host.playback.reopen(t, host.root, host.at, args...)
			}
			before := settlementJobs(t, host, current, 1)[job.Ref]
			ledger := read("jobs")
			chargeArgs := manualChargeArgs(job.Ref, tc.amount)
			if tc.batch {
				transport := newPendingBillingTransport(t, func(*http.Request, string, int) (*http.Response, error) {
					return billingResponse(http.StatusOK, tc.body), nil
				})
				result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "sync-cost", "--pending", "--wait", "0")
				assertBillingBatch(t, result, current, nil, nil, []string{job.Ref})
				transport.assertCalls(t, map[string]int{reservationGeneration: 1})
			} else {
				result := syncFixtureCharge(t, host, job.Ref, tc.body)
				assertInterviewRejection(t, result)
				assertSceneErrorSubject(t, result, job.Ref)
			}
			assertEquivalentWorkflowResults(t, ledger, read("jobs"))
			assertSettlementBudget(t, host, current, 0, *job.HoldMicros, 1, 0)
			settled := read(chargeArgs...)
			if settled.status != 0 {
				t.Fatalf("verified manual charge after a completed lookup with no usable cost: %s", settled.body)
			}
			assertLedgerSuccess(t, settled, current)
			assertLedgerSuccess(t, read(chargeArgs...), current)
			assertSettledCharge(t, settlementJobs(t, host, current, 1)[job.Ref], before, tc.amount, 0)
			assertSettlementBudget(t, host, current, tc.amount, 0, 0, 0)
		})
	}
}

func Test_CUE_218_UncertainAttemptWithGenerationIDRequiresACompletedLookup(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		response   *http.Response
		err        error
	}{
		{name: "before lookup"},
		{"rejected credentials", "OPENROUTER_AUTH_REJECTED", billingResponse(http.StatusUnauthorized, lookupCostJSON("null")), nil},
		{"dropped connection", "OPENROUTER_BILLING_UNAVAILABLE", nil, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, current, job := newManualBillingAttempt(t, true)
			read := func(args ...string) commandResult {
				return host.playback.reopen(t, host.root, host.at, args...)
			}
			ledger := read("jobs")
			if tc.code != "" {
				transport := newPendingBillingTransport(t, func(*http.Request, string, int) (*http.Response, error) {
					return tc.response, tc.err
				})
				result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "sync-cost", job.Ref)
				assertPlaybackFailure(t, result, tc.code)
				assertSceneErrorSubject(t, result, job.Ref)
				transport.assertCalls(t, map[string]int{reservationGeneration: 1})
			}
			result := read(manualChargeArgs(job.Ref, 0)...)
			if result.status == 0 {
				t.Fatalf("manual charge must require a completed billing lookup for the retained generation ID: %s", result.body)
			}
			assertPlaybackFailure(t, result, "BILLING_LOOKUP_REQUIRED")
			assertSceneErrorSubject(t, result, job.Ref)
			assertSubmitRecovery(t, result, `\bsync-cost\b`)
			assertEquivalentWorkflowResults(t, ledger, read("jobs"))
			assertSettlementBudget(t, host, current, 0, *job.HoldMicros, 1, 0)
		})
	}
}

func newManualBillingAttempt(t *testing.T, uncertain bool) (*quoteHost, projectIdentity, submitJobView) {
	t.Helper()
	var relay []byte
	if !uncertain {
		relay = openRouterRelay(t)
	}
	f, host := newSpendScene(t)
	current := f.current
	quote := host.issuePerformance(t, current)
	order := reservationOrder{quote, grantOpenRouterQuote(t, host, current, quote, host.at.Add(30*time.Minute))}
	var job submitJobView
	if uncertain {
		result := submitSettlementFixture(t, host, order, func() (*http.Response, error) {
			return openRouterAudioResponse([]byte("invalid MP3"), reservationGeneration), nil
		})
		assertPlaybackFailure(t, result, "OPENROUTER_INVALID_AUDIO")
		job = interruptedJob(t, host.call(t, "", "jobs"), current, order)
	} else {
		current, job = deliverReservationOrder(t, host, current, order, relay)
	}
	if string(job.GenerationID) != fmt.Sprintf("%q", reservationGeneration) || job.HoldMicros == nil {
		t.Fatalf("fixture must retain the generation ID and hold, got %+v", job)
	}
	return host, current, job
}

func assertPendingEstimate(t *testing.T, result commandResult, current projectIdentity, job submitJobView, estimate, reserve int64) {
	t.Helper()
	view := readSceneQuote(t, current, result)
	for _, row := range view.Jobs {
		if row.Job == job.Job {
			if row.Action != "pending" || row.Attempt != job.Ref || row.RequestDigest != job.RequestDigest || row.Quote != "" {
				t.Errorf("expected pending attempt %s with no quote, got action %q, attempt %q, quote %q and request %q",
					job.Ref, row.Action, row.Attempt, row.Quote, row.RequestDigest)
			}
			assertNewQuoteSpend(t, view, estimate, reserve)
			return
		}
	}
	t.Fatalf("estimate did not report job %q: %s", job.Job, result.body)
}

func assertJobNextAction(t *testing.T, result commandResult, current projectIdentity, action, ref string) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	args := editorialField[[]string](t, result.body, "next_args")
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	if !slices.Equal(args, []string{action, ref}) {
		t.Errorf("job next action = %q, want %s %s", args, action, ref)
	}
}
