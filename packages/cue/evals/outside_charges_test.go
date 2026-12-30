package evals_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

type outsideCharge struct {
	Provider string `json:"provider"`
	ID       string `json:"generation_id"`
	Amount   int64  `json:"charge_micros"`
	Reason   string `json:"reason"`
}

func (c outsideCharge) args() []string {
	return []string{"charge", "--external", c.Provider, c.ID, strconv.FormatInt(c.Amount, 10), "--reason", c.Reason}
}
func externalBudget(t *testing.T, body []byte, amount int64) {
	t.Helper()
	if got := editorialField[*int64](t, body, "external_micros"); got == nil || *got != amount {
		t.Errorf("missing external total %d in %s", amount, body)
	}
}
func Test_CUE_287_OutsideWithoutBudget(t *testing.T) {
	root := t.TempDir()
	current := initProject(t, root)
	h := newQuoteHost(t, root)
	for _, c := range []outsideCharge{{"openrouter", "gen-alone", 12, "Invoice checked"}, {"fal", "free", 0, "Provider waived charge"}} {
		result := h.call(t, "", c.args()...)
		assertLedgerSuccess(t, result, current)
		if got := editorialField[outsideCharge](t, result.body, "charge"); got != c {
			t.Error(got)
		}
		budget := editorialField[json.RawMessage](t, result.body, "budget")
		externalBudget(t, budget, 12)
		if editorialField[int64](t, budget, "confirmed_micros") != 12 {
			t.Error(string(budget))
		}
	}
	assertSpendBudget(t, h.call(t, "", "budget"), current, spendBudget{confirmed: 12})
	for _, args := range [][]string{{"charge", "--external", "other", "id", "1", "--reason", "invoice"}, {"charge", "--external", "fal", "", "1", "--reason", "invoice"}, {"charge", "--external", "fal", "id", "-1", "--reason", "invoice"}, {"charge", "--external", "fal", "id", "0", "--reason", " "}} {
		assertInterviewRejection(t, h.call(t, "", args...))
	}
}
func Test_CUE_288_OutsideOnce(t *testing.T) {
	root := t.TempDir()
	current := initProject(t, root)
	h := newQuoteHost(t, root)
	c := outsideCharge{"openrouter", "common", 123, "original invoice"}
	results := make(chan commandResult, 4)
	for range cap(results) {
		go func() { results <- h.call(t, "", c.args()...) }()
	}
	for range cap(results) {
		r := <-results
		assertLedgerSuccess(t, r, current)
	}
	retry := c
	retry.Reason = "checked again"
	result := h.playback.reopen(t, root, h.at, retry.args()...)
	assertLedgerSuccess(t, result, current)
	if got := editorialField[outsideCharge](t, result.body, "charge"); got != c {
		t.Error(got)
	}
	retry.Amount++
	assertPlaybackFailure(t, h.call(t, "", retry.args()...), "CHARGE_CONFLICT")
	retry.Provider = "fal"
	assertLedgerSuccess(t, h.call(t, "", retry.args()...), current)
	assertSpendBudget(t, h.call(t, "", "budget"), current, spendBudget{confirmed: 247})
	if rows := editorialField[[]outsideCharge](t, h.call(t, "", "jobs").body, "external_charges"); !reflect.DeepEqual(rows, []outsideCharge{c, retry}) {
		t.Error(rows)
	}
}
func Test_CUE_289_RefuseLocalJobs(t *testing.T) {
	check := func(h *quoteHost, ref, provider, id string) {
		before := h.call(t, "", "budget")
		result := h.call(t, "", outsideCharge{provider, id, 22, "Invoice"}.args()...)
		assertPlaybackFailure(t, result, "CHARGE_BELONGS_TO_JOB")
		diag := editorialField[map[string]string](t, result.body, "error")
		if !strings.Contains(diag["hint"], ref) || !strings.Contains(diag["hint"], "charge") && !strings.Contains(diag["hint"], "sync-cost") {
			t.Error(diag)
		}
		assertEquivalentWorkflowResults(t, before, h.call(t, "", "budget"))
	}
	h, current, job, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	check(h, job.Ref, "openrouter", reservationGeneration)
	assertLedgerSuccess(t, syncFixtureCharge(t, h, job.Ref, lookupCostJSON("0")), current)
	check(h, job.Ref, "openrouter", reservationGeneration)
	f := newFalQueueFixture(t, "integrated-fal@1")
	pending := f.enqueue(t)
	check(f.host, pending.Ref, "fal", falQueueID)
}
func Test_CUE_290_OutsideFunds(t *testing.T) {
	h, current, _, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	assertLedgerSuccess(t, h.call(t, "", "budget", "--set", "4000000"), current)
	assertLedgerSuccess(t, h.call(t, "", outsideCharge{"openrouter", "outside", 2668600, "Invoice"}.args()...), current)
	budget := h.call(t, "", "budget")
	assertSpendBudget(t, budget, current, spendBudget{limit: 4000000, confirmed: 2668600, held: 39375, pending: 1, available: 1292025})
	externalBudget(t, budget.body, 2668600)
	for _, cmd := range []string{"next", "status"} {
		billing := editorialField[json.RawMessage](t, h.call(t, "", cmd).body, "billing")
		b := editorialField[json.RawMessage](t, billing, "budget")
		assertBillingBudgetFields(t, b, budget.body)
		externalBudget(t, b, 2668600)
	}
	hosted := authoringReports(t, h.call(t, "report(project.budget())", "run", "-"), 1)[0]
	assertBillingBudgetFields(t, hosted, budget.body)
	externalBudget(t, hosted, 2668600)
	f, h := newSpendScene(t)
	q := h.issuePerformance(t, f.current)
	expiry := h.at.Add(20 * time.Minute)
	grant := grantOpenRouterQuote(t, h, f.current, q, expiry)
	assertLedgerSuccess(t, h.call(t, "", outsideCharge{"fal", "paid", spendFunds + 1, "Invoice"}.args()...), f.current)
	assertSpendBudget(t, h.call(t, "", "budget"), f.current, spendBudget{limit: spendFunds, confirmed: spendFunds + 1})
	assertPlaybackFailure(t, h.call(t, "", spendGrantArgs(q.Quote, *q.ReserveMicros, expiry)...), "INSUFFICIENT_BUDGET")
	assertPlaybackFailure(t, assertSubmitPreflight(t, h, f.current, quoteEvalOpenRouterKey, q, grant), "INSUFFICIENT_BUDGET")
}
func Test_CUE_291_OutsideAudit(t *testing.T) {
	f := newAuditProduction(t, "integrated-scene@2")
	f.addScene(t, "01", "Tide", "Harbor", "Look there.", false)
	f.approve(t, f.takeIn(t, "01", "reading", wireReferenceWAV(2*reelRate, 2800)))
	f.publish(t, "0")
	want := []outsideCharge{{"openrouter", "z", 100, "Bill one"}, {"fal", "a", 25, "Bill two"}}
	for _, c := range want {
		f.read(t, c.args()...)
	}
	jobs := f.read(t, "jobs")
	assertNoSpendJobs(t, jobs, f.current)
	report := f.audit(t, false)
	billing := editorialField[json.RawMessage](t, report.body, "billing")
	for _, body := range []json.RawMessage{jobs.body, billing} {
		if got := editorialField[[]outsideCharge](t, body, "external_charges"); !reflect.DeepEqual(got, want) {
			t.Error(got)
		}
		if len(editorialField[[]json.RawMessage](t, body, "jobs")) != 0 {
			t.Error("outside order became a job")
		}
	}
	audited := readDeliveryAudit(t, f.current, report).Billing.Budget
	assertBillingBudgetFields(t, audited, f.read(t, "budget").body)
	if editorialField[int64](t, audited, "confirmed_micros") != 125 || editorialField[int64](t, audited, "available_micros") != 0 {
		t.Errorf("unexpected audit budget %s", audited)
	}
	externalBudget(t, editorialField[json.RawMessage](t, billing, "budget"), 125)
	assertBillingBatch(t, f.read(t, "sync-cost", "--pending"), f.current, nil, nil, nil)
}
func Test_CUE_292_OutsideConfersNoAuthority(t *testing.T) {
	f, h := newSpendScene(t)
	q := h.issuePerformance(t, f.current)
	assertLedgerSuccess(t, h.call(t, "", outsideCharge{"openrouter", "manual", 53, "invoice"}.args()...), f.current)
	assertSubmitPreflight(t, h, f.current, quoteEvalOpenRouterKey, q, spendGrant{ID: "manual"})
	take, _ := importReuseTake(t, &f.current, "01", "performance", "offline", 2700)
	if row := readSceneQuote(t, f.current, h.call(t, "", "estimate", "01")).Jobs[0]; row.Action != "record" {
		t.Fatal("outside cost produced a matching receipt")
	}
	request := exportReuseRequests(t, f.current, "01")["performance"]
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	assertSpendBudget(t, h.call(t, "", "budget"), f.current, spendBudget{limit: spendFunds, confirmed: 53, available: spendFunds - 53})
	assertNoSpendJobs(t, h.call(t, "", "jobs"), f.current)
}

func Test_CUE_292_OutsideDoesNotBindVoice(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "dispatcher")
	f.writeScene(t)
	h := newQuoteHost(t, f.root)
	assertLedgerSuccess(t, h.call(t, "", outsideCharge{"fal", "pilot", 100, "invoice"}.args()...), f.current)
	row := readSceneQuote(t, f.current, h.call(t, "", "estimate", "01")).Jobs[0]
	if row.Action != "blocked" || row.Quote != "" || !strings.Contains(row.Reason, "pilot") {
		t.Errorf("missing permission bypassed: %+v", row)
	}
}

func Test_CUE_309_ProviderResponseReconcilesEveryBudget(t *testing.T) {
	f := newAuditProduction(t, "integrated-scene@2")
	f.addScene(t, "01", "Tide", "Harbor", "The tide is turning at the harbor.", false)
	f.approve(t, f.takeIn(t, "01", "reading", wireReferenceWAV(2*reelRate, 2800)))
	f.publish(t, "0")
	h := &quoteHost{root: f.root, playback: f.playbackFixture, at: f.now}
	fundSpendProject(t, h, f.current)
	match := outsideCharge{"openrouter", reservationGeneration, 500, "Reported before delivery"}
	keep := []outsideCharge{{"fal", match.ID, 31, "Different provider"}, {"openrouter", "another", 12, "Different order"}}
	for _, c := range []outsideCharge{keep[0], match, keep[1]} {
		f.read(t, c.args()...)
	}
	externalBudget(t, f.read(t, "budget").body, 543)
	cast := (&castingFixture{quoteHost: h, current: f.current}).quote(t, "opening", castingDirection)
	wire := &wireSceneFixture{root: f.root, current: f.current, host: h}
	body := wire.export(t, cast.Quote, "audition")[0]
	f.current, _ = submitCompiledOpenRouterJob(t, wire, cast.recordingQuoteJob, body, openRouterRelay(t), match.ID)

	budget := f.read(t, "budget")
	hold := *cast.ReserveMicros
	assertSpendBudget(t, budget, f.current, spendBudget{limit: spendFunds, confirmed: 43, held: hold, available: spendFunds - 43 - hold, pending: 1})
	externalBudget(t, budget.body, 43)
	checkBudget := func(raw []byte) {
		t.Helper()
		assertBillingBudgetFields(t, raw, budget.body)
		externalBudget(t, raw, 43)
	}
	for _, cmd := range []string{"next", "status"} {
		billing := editorialField[json.RawMessage](t, f.read(t, cmd).body, "billing")
		checkBudget(editorialField[json.RawMessage](t, billing, "budget"))
	}
	checkBudget(authoringReports(t, h.call(t, "report(project.budget())", "run", "-"), 1)[0])
	audit := editorialField[json.RawMessage](t, f.audit(t, false).body, "billing")
	checkBudget(editorialField[json.RawMessage](t, audit, "budget"))
	for _, raw := range [][]byte{f.read(t, "jobs").body, audit} {
		if got := editorialField[[]outsideCharge](t, raw, "external_charges"); !reflect.DeepEqual(got, keep) {
			t.Errorf("outside charges = %+v, want %+v", got, keep)
		}
	}
}

func Test_CUE_310_RecoveryKeepsHoldUntilLookup(t *testing.T) {
	f := newKeptDelivery(t, reservationGeneration)
	// Refuse the response update without waiting for the catalog lock timeout.
	// Only the kept response will have the generation ID until recovery.
	result := f.submit(t, func() {
		_, err := f.db.Exec(`CREATE TRIGGER eval_refuse_generation BEFORE UPDATE ON spend_submissions
			BEGIN SELECT RAISE(ABORT, 'catalog unavailable'); END`)
		requireOK(t, err)
	})
	_, err := f.db.Exec(`DROP TRIGGER eval_refuse_generation`)
	requireOK(t, err)
	f.assertDeliveryFailure(t, result)
	c := outsideCharge{"openrouter", f.generationID, 500, "Dashboard before recovery"}
	assertLedgerSuccess(t, f.reopen(t, c.args()...), f.current)
	externalBudget(t, f.reopen(t, "budget").body, c.Amount)
	current, ready := f.assertRecovers(t)
	before := settlementJobs(t, f.host, current, 1)[ready.Ref]
	assertUnsettledCharge(t, before, f.order.grant.ReserveMicros)
	externalBudget(t, f.reopen(t, "budget").body, 0)
	assertLedgerSuccess(t, syncFixtureCharge(t, f.host, ready.Ref, lookupCostJSON("0.000425")), current)
	assertSettledCharge(t, settlementJobs(t, f.host, current, 1)[ready.Ref], before, 425, 0)
	assertSettlementBudget(t, f.host, current, 425, 0, 0, 0)
	if rows := editorialField[[]outsideCharge](t, f.reopen(t, "jobs").body, "external_charges"); len(rows) != 0 {
		t.Errorf("recovered order still listed outside: %+v", rows)
	}
}

func Test_CUE_310_FalRequestKeepsHoldUntilManualCharge(t *testing.T) {
	f := newFalQueueFixture(t, "integrated-fal@1")
	c := outsideCharge{"fal", falQueueID, 500, "Dashboard before queue response"}
	post := f.post(t, fmt.Sprintf(`{"request_id":%q}`, falQueueID))
	checkReservation := post.check
	post.check = func(req *http.Request) {
		checkReservation(req)
		// The invoice arrives while Cue is still waiting for the request ID.
		assertLedgerSuccess(t, f.host.call(t, "", c.args()...), f.current)
		externalBudget(t, f.host.call(t, "", "budget").body, c.Amount)
		assertSettlementBudget(t, f.host, f.current, c.Amount, f.order.grant.ReserveMicros, 1, 0)
	}
	job := f.assertQueued(t, f.exchange(t, f.order.args(), post), "")
	before := settlementJobs(t, f.host, f.current, 1)[job.Ref]
	assertSameReservation(t, before.submitJobView, job)
	assertUnsettledCharge(t, before, f.order.grant.ReserveMicros)
	assertSettlementBudget(t, f.host, f.current, 0, f.order.grant.ReserveMicros, 1, 0)
	externalBudget(t, f.host.call(t, "", "budget").body, 0)
	if rows := editorialField[[]outsideCharge](t, f.host.call(t, "", "jobs").body, "external_charges"); len(rows) != 0 {
		t.Errorf("queued request still listed outside: %+v", rows)
	}
	assertLedgerSuccess(t, f.host.call(t, "", "charge", job.Ref, "500", "--reason", "Final invoice"), f.current)
	assertSettledCharge(t, settlementJobs(t, f.host, f.current, 1)[job.Ref], before, 500, 0)
	assertSettlementBudget(t, f.host, f.current, 500, 0, 0, 0)
}
