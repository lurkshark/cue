package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func Test_CUE_198_SyncCostSettlesExactDecimalMicrosWithoutAnotherLookup(t *testing.T) {
	relay := openRouterRelay(t)
	for _, tc := range []struct {
		name, decimal string
		micros        int64
	}{
		{"exact whole micros", "0.000123", 123},
		{"fraction below float precision", "0.00012300000000000000001", 124},
		{"above the hold", "0.190000001", 190_001},
		{"provider confirmed zero", "0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, current, orders := matchingReservationOrders(t)
			current, job := deliverReservationOrder(t, host, current, orders[0], relay)
			hold := orders[0].grant.ReserveMicros
			before := settlementJobs(t, host, current, 1)[job.Ref]
			assertUnsettledCharge(t, before, hold)
			assertSettlementBudget(t, host, current, 0, hold, 1, 0)

			body := fmt.Sprintf(`{"data":{"total_cost":%s,"id":%q}}`, tc.decimal, reservationGeneration)
			result := syncFixtureCharge(t, host, job.Ref, body)
			assertLedgerSuccess(t, result, current)
			overrun := max(0, tc.micros-hold)
			assertSettledCharge(t, settlementJobs(t, host, current, 1)[job.Ref], before, tc.micros, overrun)
			assertSettlementBudget(t, host, current, tc.micros, 0, 0, overrun)

			settled := host.call(t, "", "jobs")
			// Reopen the settled job without credentials and with a transport that rejects every request.
			assertLedgerSuccess(t, host.call(t, "", "sync-cost", job.Ref), current)
			assertEquivalentWorkflowResults(t, settled, host.call(t, "", "jobs"))
			assertSettlementBudget(t, host, current, tc.micros, 0, 0, overrun)
		})
	}
}

func Test_CUE_198_InvalidLookupCannotReleaseOrReplaceTheHold(t *testing.T) {
	relay := openRouterRelay(t)
	host, current, orders := matchingReservationOrders(t)
	current, job := deliverReservationOrder(t, host, current, orders[0], relay)
	hold := orders[0].grant.ReserveMicros
	before := host.call(t, "", "jobs")
	assertUnsettledCharge(t, settlementJobs(t, host, current, 1)[job.Ref], hold)

	unauthenticated := host.call(t, "", "sync-cost", job.Ref)
	assertPlaybackFailure(t, unauthenticated, "OPENROUTER_AUTH_REQUIRED", "OPENROUTER_API_KEY")
	assertEquivalentWorkflowResults(t, before, host.call(t, "", "jobs"))
	assertSettlementBudget(t, host, current, 0, hold, 1, 0)
	for _, tc := range []struct{ name, body string }{
		{"mismatched ID", `{"data":{"id":"another-generation","total_cost":0}}`},
		{"missing ID", `{"data":{"total_cost":0}}`},
		{"missing data", `{}`},
		{"null data", `{"data":null}`},
		{"missing total", fmt.Sprintf(`{"data":{"id":%q}}`, reservationGeneration)},
		{"null total", lookupCostJSON("null")},
		{"negative total", lookupCostJSON("-0.000000001")},
		{"malformed total", lookupCostJSON(`"0.2 USD"`)},
		{"overflowing total", lookupCostJSON("9223372036854.7758071")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := syncFixtureCharge(t, host, job.Ref, tc.body)
			assertInterviewRejection(t, result)
			assertSubmitRecovery(t, result, `(?i)sync-cost|retry|charge|billing`)
			assertEquivalentWorkflowResults(t, before, host.call(t, "", "jobs"))
			assertSettlementBudget(t, host, current, 0, hold, 1, 0)
		})
	}

	// An unusable billing response leaves the same job eligible for a later lookup.
	assertLedgerSuccess(t, syncFixtureCharge(t, host, job.Ref, lookupCostJSON("0.0000201")), current)
	assertSettlementBudget(t, host, current, 21, 0, 0, 0)
}

func Test_CUE_199_ManualReconciliationTracksOverrunAndConfirmedZeroIndependentlyOfDelivery(t *testing.T) {
	relay := openRouterRelay(t)
	f := newCastingProject(t, castingLine)
	host := f.quoteHost
	fundSpendProject(t, host, f.current)
	readyOrder := settlementCastingOrder(t, f, "Read with dry restraint.")
	uncertainOrder := settlementCastingOrder(t, f, "Read with rising urgency.")
	ready := submitSettlementFixture(t, host, readyOrder, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	})
	assertInterviewSuccess(t, ready, f.current.Project)
	current := ready.projectIdentity
	lost := submitSettlementFixture(t, host, uncertainOrder, func() (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	assertPlaybackFailure(t, lost, "OPENROUTER_TIMEOUT")

	jobs := readSubmitJobs(t, host.call(t, "", "jobs"), current)
	if len(jobs) != 2 || jobs[0].Status != "ready" || jobs[0].Take == "" || string(jobs[0].GenerationID) != "null" ||
		jobs[1].Status != "uncertain" || jobs[1].Take != "" || jobs[1].Grant != uncertainOrder.grant.ID {
		t.Fatalf("fixture needs a missing-ID delivery and a separate uncertain attempt, got %+v", jobs)
	}
	readyRef, uncertainRef := jobs[0].Ref, jobs[1].Ref
	before := settlementJobs(t, host, current, 2)
	readyHold, uncertainHold := readyOrder.grant.ReserveMicros, uncertainOrder.grant.ReserveMicros
	assertUnsettledCharge(t, before[readyRef], readyHold)
	assertUnsettledCharge(t, before[uncertainRef], uncertainHold)
	assertSettlementBudget(t, host, current, 0, readyHold+uncertainHold, 2, 0)

	const excess int64 = 503
	actual := readyHold + excess
	readyCharge := manualChargeArgs(readyRef, actual)
	assertLedgerSuccess(t, host.call(t, "", readyCharge...), current)
	rows := settlementJobs(t, host, current, 2)
	assertSettledCharge(t, rows[readyRef], before[readyRef], actual, excess)
	assertUnsettledCharge(t, rows[uncertainRef], uncertainHold)
	assertSettlementBudget(t, host, current, actual, uncertainHold, 1, excess)

	ledger := host.call(t, "", "jobs")
	for _, args := range [][]string{
		{"charge", uncertainRef, "0"},
		{"charge", uncertainRef, "0", "--reason", " \t "},
	} {
		result := host.call(t, "", args...)
		assertInterviewRejection(t, result)
		assertSubmitRecovery(t, result, `--reason`)
	}
	for _, invalid := range []string{"-1", "1.5", "1e3", "9223372036854775808"} {
		result := host.call(t, "", "charge", uncertainRef, invalid, "--reason", "Verified invoice.")
		assertPlaybackFailure(t, result, "INVALID_SPEND_AMOUNT")
	}
	assertEquivalentWorkflowResults(t, ledger, host.call(t, "", "jobs"))
	assertSettlementBudget(t, host, current, actual, uncertainHold, 1, excess)

	zeroCharge := manualChargeArgs(uncertainRef, 0)
	assertLedgerSuccess(t, host.call(t, "", zeroCharge...), current)
	rows = settlementJobs(t, host, current, 2)
	assertSettledCharge(t, rows[uncertainRef], before[uncertainRef], 0, 0)
	assertSettlementBudget(t, host, current, actual, 0, 0, excess)

	ledger = host.call(t, "", "jobs")
	for _, args := range [][]string{readyCharge, zeroCharge, {"sync-cost", readyRef}, {"sync-cost", uncertainRef}} {
		assertLedgerSuccess(t, host.call(t, "", args...), current)
	}
	for _, args := range [][]string{manualChargeArgs(readyRef, actual+1), manualChargeArgs(uncertainRef, 1)} {
		conflict := host.call(t, "", args...)
		assertInterviewRejection(t, conflict)
		assertSceneErrorSubject(t, conflict, args[1])
	}
	assertEquivalentWorkflowResults(t, ledger, host.call(t, "", "jobs"))
	assertSettlementBudget(t, host, current, actual, 0, 0, excess)

	assertSameReservation(t, readSubmitJob(t, host.call(t, "", uncertainOrder.args()...), current), jobs[1])
	assertEquivalentWorkflowResults(t, ledger, host.call(t, "", "jobs"))
}

func Test_CUE_199_RecoveredMissingIDUsesManualSettlementAndRemainsPlayable(t *testing.T) {
	f := stopOrderBeforeReady(t, openRouterRelay(t), "")
	recovery := f.reopen(t, "recover", f.job.Ref)
	assertInterviewSuccess(t, recovery, f.current.Project)
	current, order := recovery.projectIdentity, f.orders[0]
	job := assertReadyOpenRouterJob(t, recovery, current, f.job.Ref, order.quote, order.grant, "")
	hold := order.grant.ReserveMicros
	before := settlementJobs(t, f.host, current, 1)[job.Ref]
	assertUnsettledCharge(t, before, hold)
	assertSettlementBudget(t, f.host, current, 0, hold, 1, 0)

	transport := &saveSpendTransport{}
	lookup := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", "sync-cost", job.Ref)
	assertSubmitRecovery(t, lookup, `(?i)\bcharge\s+`+regexp.QuoteMeta(job.Ref)+`(?:\s|$)`)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("lookup without a generation ID made %d HTTP requests", calls)
	}
	assertUnsettledCharge(t, settlementJobs(t, f.host, current, 1)[job.Ref], hold)
	assertSettlementBudget(t, f.host, current, 0, hold, 1, 0)
	digest := voiceSampleDigest(f.relay)
	assertSubmitPlayback(t, f.host, current, job.Take, digest)

	assertLedgerSuccess(t, f.reopen(t, manualChargeArgs(job.Ref, 431)...), current)
	assertSettledCharge(t, settlementJobs(t, f.host, current, 1)[job.Ref], before, 431, 0)
	assertSettlementBudget(t, f.host, current, 431, 0, 0, 0)
	assertSubmitPlayback(t, f.host, current, job.Take, digest)
}

func Test_CUE_199_ManualChargeSettlesAnExistingFalJob(t *testing.T) {
	relay := openRouterRelay(t)
	f := newWireScene(t, "layered-fal@1")
	f.save(t)
	host := f.host
	fundSpendProject(t, host, f.current)
	estimate := readSceneQuote(t, f.current, f.call(t, "estimate", "01"))
	quotes := indexQuoteJobs(t, estimate, "performance", "room", "bell")
	expiry := host.at.Add(20 * time.Minute)
	performance := quotes["performance"]
	performanceGrant := grantOpenRouterQuote(t, host, f.current, performance, expiry)
	current, _ := deliverReservationOrder(t, host, f.current, reservationOrder{performance, performanceGrant}, relay)

	fal := quotes["bell"]
	if fal.Provider != "fal" || fal.ReserveMicros == nil {
		t.Fatalf("fixture requires a priced fal job, got %+v", fal)
	}
	hold := *fal.ReserveMicros
	grant := readSpendGrant(t, f.call(t, spendGrantArgs(fal.Quote, hold, expiry)...), current, fal, hold, expiry)
	ref := seedRetainedFalAttempt(t, host.root, current.Project, fal, grant)
	before := settlementJobs(t, host, current, 2)[ref]
	if before.Provider != "fal" || before.RequestDigest != fal.RequestDigest {
		t.Fatalf("jobs must expose the seeded fal attempt, got %+v", before)
	}
	assertUnsettledCharge(t, before, hold)
	assertSettlementBudget(t, host, current, 0, hold+performanceGrant.ReserveMicros, 2, 0)

	actual := hold - 1
	assertLedgerSuccess(t, f.call(t, manualChargeArgs(ref, actual)...), current)
	assertSettledCharge(t, settlementJobs(t, host, current, 2)[ref], before, actual, 0)
	assertSettlementBudget(t, host, current, actual, performanceGrant.ReserveMicros, 1, 0)
}

func lookupCostJSON(total string) string {
	return fmt.Sprintf(`{"data":{"id":%q,"total_cost":%s}}`, reservationGeneration, total)
}

func syncFixtureCharge(t *testing.T, host *quoteHost, ref, body string) commandResult {
	t.Helper()
	var calls int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		query := req.URL.Query()
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "openrouter.ai" ||
			req.URL.Path != "/api/v1/generation" || len(query) != 1 || len(query["id"]) != 1 || query.Get("id") != reservationGeneration ||
			req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey || (req.Body != nil && req.Body != http.NoBody) {
			t.Error("billing lookup must be a bodyless authenticated OpenRouter GET for the observed generation ID")
			return nil, errors.New("offline fixture rejected invalid billing request")
		}
		return priceResponse(http.StatusOK, io.NopCloser(strings.NewReader(body))), nil
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "sync-cost", ref)
	if calls != 1 {
		t.Errorf("sync-cost made %d GET requests, want 1 (response %s)", calls, result.body)
	}
	return result
}

func settlementCastingOrder(t *testing.T, f *castingFixture, direction string) reservationOrder {
	t.Helper()
	quote := readQuoteInspection(t, f.current, f.call(t, "", "cast", "01", castingCue, direction))
	grant := grantOpenRouterQuote(t, f.quoteHost, f.current, quote, f.at.Add(20*time.Minute))
	return reservationOrder{quote, grant}
}

func submitSettlementFixture(t *testing.T, host *quoteHost, order reservationOrder, response func() (*http.Response, error)) commandResult {
	t.Helper()
	var calls int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			t.Error("settlement fixture expected a single OpenRouter speech POST")
			return nil, errors.New("offline fixture rejected unexpected request")
		}
		return response()
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", order.args()...)
	if calls != 1 {
		t.Fatalf("fixture submitted %d requests, want 1 (response %s)", calls, result.body)
	}
	return result
}

func manualChargeArgs(ref string, micros int64) []string {
	return []string{"charge", ref, strconv.FormatInt(micros, 10), "--reason", "Verified against the offline provider invoice."}
}

type settlementJob struct {
	submitJobView
	ChargeMicros  *int64 `json:"charge_micros"`
	OverrunMicros *int64 `json:"overrun_micros"`
	FailureCode   string `json:"failure_code"`
}

func settlementJobs(t *testing.T, host *quoteHost, current projectIdentity, count int) map[string]settlementJob {
	t.Helper()
	result := host.call(t, "", "jobs")
	assertLedgerSuccess(t, result, current)
	rows := editorialField[[]settlementJob](t, result.body, "jobs")
	jobs := make(map[string]settlementJob, len(rows))
	for _, job := range rows {
		if !strings.HasPrefix(job.Ref, "job:") {
			t.Fatalf("missing job reference in %s", result.body)
		}
		jobs[job.Ref] = job
	}
	if len(rows) != count || len(jobs) != count {
		t.Fatalf("expected %d distinct job rows, got %s", count, result.body)
	}
	return jobs
}

func assertUnsettledCharge(t *testing.T, job settlementJob, hold int64) {
	t.Helper()
	if job.Ref == "" || job.ChargeMicros != nil || job.HoldMicros == nil || *job.HoldMicros != hold {
		t.Errorf("expected unsettled job with its full %d-micro hold, got %+v", hold, job)
	}
}

func assertSettledCharge(t *testing.T, job, before settlementJob, charge, overrun int64) {
	t.Helper()
	if job.Ref != before.Ref || job.Provider != before.Provider || job.RequestDigest != before.RequestDigest ||
		job.Status != before.Status || job.Take != before.Take || job.FailureCode != before.FailureCode ||
		!bytes.Equal(job.GenerationID, before.GenerationID) {
		t.Errorf("settlement changed the original job or delivery evidence: before %+v, after %+v", before, job)
	}
	if job.ChargeMicros == nil || *job.ChargeMicros != charge || job.OverrunMicros == nil || *job.OverrunMicros != overrun {
		t.Errorf("expected charge_micros=%d and overrun_micros=%d for %s, got %+v", charge, overrun, job.Ref, job)
	}
}

func assertSettlementBudget(t *testing.T, host *quoteHost, current projectIdentity, confirmed, held, pending, overrun int64) {
	t.Helper()
	assertSpendBudget(t, host.call(t, "", "budget"), current, spendBudget{
		limit: spendFunds, confirmed: confirmed, held: held, pending: pending,
		available: max(0, spendFunds-confirmed-held), overrun: overrun,
	})
}

func seedRetainedFalAttempt(t *testing.T, root, projectID string, quote recordingQuoteJob, grant spendGrant) string {
	t.Helper()
	// fal submission lands later. Seed only the provider attempt into the
	// existing ledger, using a quote and grant created through Cue above.
	const ref = "job:fixture-fal-order"
	db, err := sql.Open("sqlite", filepath.Join(root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	defer db.Close()
	tx, err := db.Begin()
	requireOK(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO spend_attempts (ref, project_id, quote_id, grant_id, hold_micros)
		VALUES (?, ?, ?, ?, ?)`, ref, projectID, quote.Quote, grant.ID, grant.ReserveMicros)
	requireOK(t, err)
	_, err = tx.Exec(`INSERT INTO spend_submissions (ref, job, provider, request_digest, estimate_micros, status)
		VALUES (?, ?, ?, ?, ?, 'reserved')`, ref, quote.Job, quote.Provider, quote.RequestDigest, quote.EstimateMicros)
	requireOK(t, err)
	requireOK(t, tx.Commit())
	return ref
}
