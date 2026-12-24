package evals_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func Test_CUE_200_ZeroWaitAttemptsEveryEligibleJobOnce(t *testing.T) {
	const delayedID, readyID = "delayed+first/1", "billable/second?2"
	f, jobs := newPendingBillingProject(t, delayedID, readyID, reservationGeneration, "")
	delayed, ready, settled, manual := jobs[0], jobs[1], jobs[2], jobs[3]
	assertLedgerSuccess(t, syncFixtureCharge(t, f.quoteHost, settled.Ref, lookupCostJSON("0")), f.current)

	transport := newPendingBillingTransport(t, func(req *http.Request, id string, count int) (*http.Response, error) {
		switch id {
		case delayedID:
			return billingResponse(http.StatusNotFound, `{"error":{"message":"Generation not available yet"}}`), nil
		case readyID:
			return billingCost(id, "0.0000251"), nil
		default:
			return nil, fmt.Errorf("unexpected billing lookup for %q", id)
		}
	})
	batch := callOpenRouter(t, f.quoteHost, quoteEvalOpenRouterKey, transport, "", "sync-cost", "--pending", "--wait", "0")
	transport.assertCalls(t, map[string]int{delayedID: 1, readyID: 1})
	assertBillingBatch(t, batch, f.current, []string{ready.Ref}, []string{settled.Ref, manual.Ref}, []string{delayed.Ref, manual.Ref})
	rows := settlementJobs(t, f.quoteHost, f.current, 4)
	assertSettledCharge(t, rows[ready.Ref], ready, 26, 0)
	assertUnsettledCharge(t, rows[delayed.Ref], *delayed.HoldMicros)
	assertUnsettledCharge(t, rows[manual.Ref], *manual.HoldMicros)
	assertSettledCharge(t, rows[settled.Ref], settled, 0, 0)

	// A fresh invocation should only look up the job whose billing became available.
	retry := newPendingBillingTransport(t, func(_ *http.Request, id string, _ int) (*http.Response, error) {
		return billingCost(id, "0.000003"), nil
	})
	batch = callOpenRouter(t, f.quoteHost, quoteEvalOpenRouterKey, retry, "", "sync-cost", "--pending", "--wait", "0")
	retry.assertCalls(t, map[string]int{delayedID: 1})
	assertBillingBatch(t, batch, f.current, []string{delayed.Ref}, []string{ready.Ref, settled.Ref, manual.Ref}, []string{manual.Ref})
	assertSettlementBudget(t, f.quoteHost, f.current, 29, *manual.HoldMicros, 1, 0)

	noLookup := &saveSpendTransport{}
	batch = callOpenRouter(t, f.quoteHost, "", noLookup, "", "sync-cost", "--pending")
	assertBillingBatch(t, batch, f.current, nil, []string{delayed.Ref, ready.Ref, settled.Ref, manual.Ref}, []string{manual.Ref})
	if calls := noLookup.calls.Load(); calls != 0 {
		t.Errorf("reopening with no eligible IDs made %d provider requests", calls)
	}
}

func Test_CUE_200_PositiveWaitRetriesOnlyDelayedBilling(t *testing.T) {
	first := map[string]struct {
		status int
		body   string
	}{
		"metadata-pending": {http.StatusOK, `{"data":{"id":"metadata-pending","total_cost":null}}`},
		"not-found":        {http.StatusNotFound, `{}`},
		"rate-limited":     {http.StatusTooManyRequests, `{}`},
		"server-error":     {http.StatusServiceUnavailable, `{}`},
		"wrong-id":         {http.StatusOK, `{"data":{"id":"another-generation","total_cost":0}}`},
		"malformed-cost":   {http.StatusOK, `{"data":{"id":"malformed-cost","total_cost":"unknown"}}`},
	}
	f, jobs := newPendingBillingProject(t, "metadata-pending", "not-found", "rate-limited", "server-error", "wrong-id", "malformed-cost")

	const waitSeconds = 4
	start := time.Now()
	transport := newPendingBillingTransport(t, func(req *http.Request, id string, count int) (*http.Response, error) {
		assertSharedBillingDeadline(t, req, start, waitSeconds*time.Second)
		response, ok := first[id]
		if !ok {
			return nil, fmt.Errorf("unexpected billing lookup for %q", id)
		}
		if count == 1 {
			return billingResponse(response.status, response.body), nil
		}
		return billingCost(id, "0.000019"), nil
	})
	batch := callOpenRouter(t, f.quoteHost, quoteEvalOpenRouterKey, transport, "", "sync-cost", "--pending", "--wait", "4")
	transport.assertCalls(t, map[string]int{
		"metadata-pending": 2, "not-found": 2, "rate-limited": 2, "server-error": 2, "wrong-id": 1, "malformed-cost": 1,
	})
	assertBillingBatch(t, batch, f.current, []string{jobs[0].Ref, jobs[1].Ref, jobs[2].Ref, jobs[3].Ref}, nil, []string{jobs[4].Ref, jobs[5].Ref})
	rows := settlementJobs(t, f.quoteHost, f.current, len(jobs))
	for _, job := range jobs[:4] {
		assertSettledCharge(t, rows[job.Ref], job, 19, 0)
	}
	for _, job := range jobs[4:] {
		assertUnsettledCharge(t, rows[job.Ref], *job.HoldMicros)
	}
	assertSettlementBudget(t, f.quoteHost, f.current, 76, *jobs[4].HoldMicros+*jobs[5].HoldMicros, 2, 0)
}

func Test_CUE_201_InterruptedBatchKeepsEarlierChargeAndUnresolvedHoldAtZeroLimit(t *testing.T) {
	const firstID, secondID = "billing-first", "billing-second"
	f, jobs := newPendingBillingProject(t, firstID, secondID)
	byID := map[string]settlementJob{firstID: jobs[0], secondID: jobs[1]}
	bothHolds := *jobs[0].HoldMicros + *jobs[1].HoldMicros
	assertSpendBudget(t, f.call(t, "", "budget", "--set", "0"), f.current, spendBudget{held: bothHolds, pending: 2})

	const excess int64 = 17
	const wait = time.Second
	// Whichever job is requested first supplies the successful charge. The
	// second exchange stays open until its request context expires.
	var chooseFirst sync.Once
	var successfulID string
	start := time.Now()
	transport := newPendingBillingTransport(t, func(req *http.Request, id string, count int) (*http.Response, error) {
		assertSharedBillingDeadline(t, req, start, wait)
		job, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unexpected billing lookup for %q", id)
		}
		chooseFirst.Do(func() { successfulID = id })
		if id == successfulID {
			// Consume part of the wait so a new full timeout for the
			// next exchange would extend past the batch deadline.
			timer := time.NewTimer(wait / 2)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return billingCost(id, fmt.Sprintf("%de-6", *job.HoldMicros+excess)), nil
		}
		if count != 1 {
			return billingResponse(http.StatusBadRequest, `{}`), nil
		}

		// A separate public invocation must see the first charge while this
		// exchange is still waiting, including the full hold for this job.
		watchdog := time.NewTimer(2 * wait)
		defer watchdog.Stop()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		wantCharge := *byID[successfulID].HoldMicros + excess
		observed := false
		for {
			select {
			case <-tick.C:
				if observed {
					continue
				}
				budget := f.call(t, "", "budget")
				confirmed := editorialField[int64](t, budget.body, "confirmed_micros")
				if confirmed == wantCharge {
					assertSpendBudget(t, budget, f.current, spendBudget{
						confirmed: wantCharge, held: *job.HoldMicros, pending: 1, overrun: excess,
					})
					observed = true
				}
			case <-req.Context().Done():
				if !observed {
					t.Error("the successful charge wasn't visible before the other lookup was interrupted")
				}
				return nil, req.Context().Err()
			case <-watchdog.C:
				t.Error("the stalled billing request outlived the batch deadline")
				return billingResponse(http.StatusBadRequest, `{}`), nil
			}
		}
	})
	batch := callOpenRouter(t, f.quoteHost, quoteEvalOpenRouterKey, transport, "", "sync-cost", "--pending", "--wait", "1")
	transport.assertCalls(t, map[string]int{firstID: 1, secondID: 1})
	assertLedgerSuccess(t, batch, f.current)
	if successfulID == "" {
		t.Fatal("no billing request reached the fixture")
	}
	successful := byID[successfulID]
	interrupted := jobs[0]
	if interrupted.Ref == successful.Ref {
		interrupted = jobs[1]
	}
	assertBillingBatch(t, batch, f.current, []string{successful.Ref}, nil, []string{interrupted.Ref})
	rows := settlementJobs(t, f.quoteHost, f.current, 2)
	actual := *successful.HoldMicros + excess
	assertSettledCharge(t, rows[successful.Ref], successful, actual, excess)
	assertUnsettledCharge(t, rows[interrupted.Ref], *interrupted.HoldMicros)
	assertSpendBudget(t, f.call(t, "", "budget"), f.current, spendBudget{
		confirmed: actual, held: *interrupted.HoldMicros, pending: 1, overrun: excess,
	})
}

func Test_CUE_201_HostedAndResumeSummariesFollowTheLedger(t *testing.T) {
	f, jobs := newPendingBillingProject(t, reservationGeneration, "still-pending", "")
	settled, remote, manual := jobs[0], jobs[1], jobs[2]
	const excess int64 = 31
	actual := *settled.HoldMicros + excess
	assertLedgerSuccess(t, syncFixtureCharge(t, f.quoteHost, settled.Ref, lookupCostJSON(fmt.Sprintf("%de-6", actual))), f.current)
	before := f.call(t, "", "jobs")
	budget := f.call(t, "", "budget", "--set", "0")
	held := *remote.HoldMicros + *manual.HoldMicros
	assertSpendBudget(t, budget, f.current, spendBudget{confirmed: actual, held: held, pending: 2, overrun: excess})
	wantJobs := editorialField[[]settlementJob](t, before.body, "jobs")

	assertSummaries := func(stage string, wantBudget commandResult, wantJobs []settlementJob) {
		t.Run(stage+"-hosted", func(t *testing.T) {
			const script = "report(project.budget())\nreport(project.jobs())"
			result := f.call(t, script, "run", "-")
			assertLedgerSuccess(t, result, f.current)
			reports := workingPreviewReports(t, result, 2)
			assertBillingBudgetFields(t, reports[0], wantBudget.body)
			assertBillingJobSummary(t, reports[1], wantJobs)
		})
		t.Run(stage+"-resume", func(t *testing.T) {
			resume := f.call(t, "", "next")
			assertLedgerSuccess(t, resume, f.current)
			billing := editorialField[json.RawMessage](t, resume.body, "billing")
			assertBillingBudgetFields(t, editorialField[json.RawMessage](t, billing, "budget"), wantBudget.body)
			assertBillingJobSummary(t, editorialField[json.RawMessage](t, billing, "jobs"), wantJobs)
		})
	}
	assertSummaries("before-manual-settlement", budget, wantJobs)
	assertEquivalentWorkflowResults(t, before, f.call(t, "", "jobs"))

	// A manual settlement changes both read paths without affecting the
	// other pending job or the recorded overrun.
	assertLedgerSuccess(t, f.call(t, "", manualChargeArgs(manual.Ref, 0)...), f.current)
	after := f.call(t, "", "jobs")
	budget = f.call(t, "", "budget")
	assertSpendBudget(t, budget, f.current, spendBudget{confirmed: actual, held: *remote.HoldMicros, pending: 1, overrun: excess})
	assertSummaries("after-manual-settlement", budget, editorialField[[]settlementJob](t, after.body, "jobs"))
	assertEquivalentWorkflowResults(t, after, f.call(t, "", "jobs"))
}

func newPendingBillingProject(t *testing.T, ids ...string) (*castingFixture, []settlementJob) {
	t.Helper()
	relay := openRouterRelay(t)
	f := newCastingProject(t, castingLine)
	fundSpendProject(t, f.quoteHost, f.current)
	refs := make([]string, 0, len(ids))
	for i, id := range ids {
		direction := fmt.Sprintf("Read with the distinct delivery for offline sample %d.", i+1)
		order := settlementCastingOrder(t, f, direction)
		result := submitSettlementFixture(t, f.quoteHost, order, func() (*http.Response, error) {
			return openRouterAudioResponse(relay, id), nil
		})
		assertInterviewSuccess(t, result, f.current.Project)
		f.current = result.projectIdentity
		ref := editorialField[string](t, result.body, "ref")
		job := assertReadyOpenRouterJob(t, result, f.current, ref, order.quote, order.grant, id)
		refs = append(refs, job.Ref)
	}
	rows := settlementJobs(t, f.quoteHost, f.current, len(ids))
	jobs := make([]settlementJob, 0, len(refs))
	for _, ref := range refs {
		job := rows[ref]
		if job.HoldMicros == nil || *job.HoldMicros <= 0 || job.ChargeMicros != nil {
			t.Fatalf("fixture needs a positive unsettled hold, got %+v", job)
		}
		jobs = append(jobs, job)
	}
	return f, jobs
}

type pendingBillingTransport struct {
	mu       sync.Mutex
	calls    map[string]int
	exchange func(*http.Request, string, int) (*http.Response, error)
	t        *testing.T
}

func newPendingBillingTransport(t *testing.T, exchange func(*http.Request, string, int) (*http.Response, error)) *pendingBillingTransport {
	return &pendingBillingTransport{calls: make(map[string]int), exchange: exchange, t: t}
}

func (transport *pendingBillingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	query := req.URL.Query()
	id := query.Get("id")
	if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "openrouter.ai" ||
		req.URL.Path != "/api/v1/generation" || len(query) != 1 || len(query["id"]) != 1 || id == "" ||
		req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey || (req.Body != nil && req.Body != http.NoBody) {
		transport.t.Error("pending billing must use a bodyless authenticated OpenRouter generation GET")
		return nil, errors.New("offline fixture rejected unexpected provider traffic")
	}
	transport.mu.Lock()
	transport.calls[id]++
	count := transport.calls[id]
	transport.mu.Unlock()
	return transport.exchange(req, id, count)
}

func (transport *pendingBillingTransport) assertCalls(t *testing.T, want map[string]int) {
	t.Helper()
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if !reflect.DeepEqual(transport.calls, want) {
		t.Errorf("billing GET counts = %v, want %v", transport.calls, want)
	}
}

func billingResponse(status int, body string) *http.Response {
	return priceResponse(status, io.NopCloser(strings.NewReader(body)))
}

func billingCost(id, decimal string) *http.Response {
	return billingResponse(http.StatusOK, fmt.Sprintf(`{"data":{"id":%q,"total_cost":%s}}`, id, decimal))
}

func assertSharedBillingDeadline(t *testing.T, req *http.Request, start time.Time, wait time.Duration) {
	t.Helper()
	const startupAllowance = 250 * time.Millisecond
	deadline, ok := req.Context().Deadline()
	if !ok || deadline.After(start.Add(wait+startupAllowance)) {
		t.Errorf("billing GET for %q needs a deadline within the shared %s batch wait, got %v", req.URL.Query().Get("id"), wait, deadline.Sub(start))
	}
}

func assertBillingBatch(t *testing.T, result commandResult, current projectIdentity, settled, skipped, outstanding []string) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	for _, group := range []struct {
		field string
		refs  []string
	}{{"settled", settled}, {"skipped", skipped}, {"outstanding", outstanding}} {
		rows := editorialField[[]struct {
			Ref string `json:"ref"`
		}](t, result.body, group.field)
		refs := make([]string, 0, len(rows))
		for _, row := range rows {
			refs = append(refs, row.Ref)
		}
		want := slices.Clone(group.refs)
		slices.Sort(refs)
		slices.Sort(want)
		if !slices.Equal(refs, want) {
			t.Errorf("batch %s refs = %v, want %v", group.field, refs, want)
		}
	}
}

func assertBillingBudgetFields(t *testing.T, got, want []byte) {
	t.Helper()
	for _, field := range []string{"limit_micros", "confirmed_micros", "held_micros", "unreserved_unknowns", "available_micros", "pending", "overrun_micros"} {
		actual, expected := editorialField[*int64](t, got, field), editorialField[*int64](t, want, field)
		if actual == nil || expected == nil || *actual != *expected {
			t.Errorf("%s differs from the budget ledger: got %s, want fields from %s", field, got, want)
		}
	}
}

func assertBillingJobSummary(t *testing.T, raw []byte, want []settlementJob) {
	t.Helper()
	var rows []struct {
		settlementJob
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(raw, &rows))
	if len(rows) != len(want) {
		t.Fatalf("expected %d billing jobs from the ledger, got %s", len(want), raw)
	}
	for i, job := range rows {
		ledger := want[i]
		if !reflect.DeepEqual(job.settlementJob, ledger) {
			t.Errorf("billing job %d differs from the ledger: %s, want %+v", i, raw, ledger)
		}
		if len(job.NextArgs) >= 2 && job.NextArgs[0] == "--project" {
			job.NextArgs = job.NextArgs[2:]
		}
		switch {
		case ledger.ChargeMicros != nil:
			if len(job.NextArgs) > 0 && (job.NextArgs[0] == "charge" || job.NextArgs[0] == "sync-cost") {
				t.Errorf("settled job %s still recommends reconciliation: %v", ledger.Ref, job.NextArgs)
			}
		case string(ledger.GenerationID) == "null":
			if len(job.NextArgs) != 5 || job.NextArgs[0] != "charge" || job.NextArgs[1] != ledger.Ref ||
				job.NextArgs[2] == "" || job.NextArgs[3] != "--reason" || job.NextArgs[4] == "" {
				t.Errorf("missing-ID job %s must offer manual settlement, got %v", ledger.Ref, job.NextArgs)
			}
		default:
			if !slices.Equal(job.NextArgs, []string{"sync-cost", ledger.Ref}) {
				t.Errorf("pending remote job %s must offer its billing lookup, got %v", ledger.Ref, job.NextArgs)
			}
		}
	}
}
