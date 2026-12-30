package evals_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func billingAdvice(t *testing.T, body []byte, action, ref string) {
	t.Helper()
	var row struct {
		Args []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(body, &row))
	args := row.Args
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	want := []string{action, ref}
	if action == "charge" {
		want = append(want, "<micros>", "--reason", "<verification reason>")
	}
	if !slices.Equal(args, want) {
		t.Errorf("got %v, want %v", args, want)
	}
}
func checkLookupAdvice(t *testing.T, h *quoteHost, ref, action string) {
	t.Helper()
	call := func(args ...string) commandResult { return h.playback.reopen(t, h.root, h.at, args...) }
	billingAdvice(t, call("show", ref).body, action, ref)
	for _, cmd := range []string{"next", "status"} {
		result := call(cmd)
		if cmd == "next" {
			billingAdvice(t, result.body, action, ref)
		}
		billing := editorialField[json.RawMessage](t, result.body, "billing")
		billingAdvice(t, editorialField[[]json.RawMessage](t, billing, "jobs")[0], action, ref)
	}
	var jobs []json.RawMessage
	requireOK(t, json.Unmarshal(authoringReports(t, h.call(t, "report(project.jobs())", "run", "-"), 1)[0], &jobs))
	billingAdvice(t, jobs[0], action, ref)
}
func Test_CUE_283_OfferVerifiedCharge(t *testing.T) {
	h, current, j, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	before := h.call(t, "", "jobs")
	result := syncFixtureCharge(t, h, j.Ref, lookupCostJSON("null"))
	assertInterviewRejection(t, result)
	billingAdvice(t, result.body, "charge", j.Ref)
	checkLookupAdvice(t, h, j.Ref, "charge")
	assertEquivalentWorkflowResults(t, before, h.call(t, "", "jobs"))
	assertSettlementBudget(t, h, current, 0, *j.HoldMicros, 1, 0)
}
func Test_CUE_284_CheckAgain(t *testing.T) {
	h, current, j, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	assertInterviewRejection(t, syncFixtureCharge(t, h, j.Ref, lookupCostJSON("null")))
	next := h.call(t, "", "next")
	if !strings.Contains(string(next.body), "sync-cost "+j.Ref) {
		t.Error("missing retry guidance")
	}
	assertSettlementBudget(t, h, current, 0, *j.HoldMicros, 1, 0)
	transport := newPendingBillingTransport(t, func(_ *http.Request, id string, _ int) (*http.Response, error) {
		return billingCost(id, "0.000007"), nil
	})
	batch := callOpenRouter(t, h, quoteEvalOpenRouterKey, transport, "", "sync-cost", "--pending")
	transport.assertCalls(t, map[string]int{reservationGeneration: 1})
	assertBillingBatch(t, batch, current, []string{j.Ref}, nil, nil)
	assertSettlementBudget(t, h, current, 7, 0, 0, 0)
}
func Test_CUE_285_LookupBeforeCharge(t *testing.T) {
	h, _, j, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	checkLookupAdvice(t, h, j.Ref, "sync-cost")
	for _, auth := range []bool{true, false} {
		assertInterviewRejection(t, syncFixtureCharge(t, h, j.Ref, lookupCostJSON("null")))
		checkLookupAdvice(t, h, j.Ref, "charge")
		result := callOpenRouter(t, h, quoteEvalOpenRouterKey, priceTransport(func(*http.Request) (*http.Response, error) {
			if auth {
				return billingResponse(401, "{}"), nil
			}
			return nil, io.ErrUnexpectedEOF
		}), "", "sync-cost", j.Ref)
		assertInterviewRejection(t, result)
		billingAdvice(t, result.body, "sync-cost", j.Ref)
		checkLookupAdvice(t, h, j.Ref, "sync-cost")
	}
}
func Test_CUE_286_RejectionIsNotRecoverable(t *testing.T) {
	for id, action := range map[string]string{reservationGeneration: "sync-cost", "": "charge"} {
		_, _, j, result := rejectedOrder(t, refusalBody, id)
		billingAdvice(t, result.body, action, j.Ref)
		hint := strings.ToLower(editorialField[map[string]string](t, result.body, "error")["hint"])
		for _, part := range []string{"no recording", "recover", "hold", "settl"} {
			if !strings.Contains(hint, part) {
				t.Errorf("incomplete hint: %q", hint)
			}
		}
	}
	h, _, orders := matchingReservationOrders(t)
	failure := callOpenRouter(t, h, quoteEvalOpenRouterKey, priceTransport(func(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF }), "", orders[0].args()...)
	assertInterviewRejection(t, failure)
	billingAdvice(t, failure.body, "recover", editorialField[map[string]string](t, failure.body, "error")["subject"])
}
