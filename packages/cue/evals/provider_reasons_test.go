package evals_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const providerRefusal = "No supplier accepts this voice."
const refusalBody = `{"error":{"message":"` + providerRefusal + `"}}`

func rejectedOrder(t *testing.T, body, id string) (*quoteHost, projectIdentity, submitJobView, commandResult) {
	t.Helper()
	host, current, orders := matchingReservationOrders(t)
	transport := priceTransport(func(*http.Request) (*http.Response, error) {
		resp := openRouterAudioResponse([]byte(body), id)
		resp.StatusCode = 400
		resp.Header.Set("Content-Type", "application/json")
		return resp, nil
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", orders[0].args()...)
	assertPlaybackFailure(t, result, "OPENROUTER_RESPONSE_FAILED")
	job := interruptedJob(t, host.call(t, "", "jobs"), current, orders[0])
	if job.Status != "failed" {
		t.Fatal(job)
	}
	assertInterruptedBudget(t, host.call(t, "", "budget"), current, orders[0])
	return host, current, job, result
}

func Test_CUE_274_ProviderTextSeparate(t *testing.T) {
	var prior map[string]any
	for _, body := range []string{"{}", refusalBody} {
		_, _, _, result := rejectedOrder(t, body, reservationGeneration)
		diag := editorialField[map[string]any](t, result.body, "error")
		diag["hint"] = strings.ReplaceAll(diag["hint"].(string), diag["subject"].(string), "<job>")
		if prior != nil {
			if diag["failure_reason"] != providerRefusal || diag["message"] != prior["message"] || diag["hint"] != prior["hint"] || strings.Contains(diag["message"].(string), providerRefusal) {
				t.Errorf("unexpected diagnostic: %s", result.body)
			}
		}
		prior = diag
	}
}
func checkRejectionViews(t *testing.T, host *quoteHost, current projectIdentity, ref, reason string) {
	t.Helper()
	reopen := func(args ...string) commandResult { return host.playback.reopen(t, host.root, host.at, args...) }
	result := host.call(t, "report(project.jobs())", "run", "-")
	assertLedgerSuccess(t, result, current)
	var hosted []json.RawMessage
	requireOK(t, json.Unmarshal(workingPreviewReports(t, result, 1)[0], &hosted))
	for _, body := range []json.RawMessage{reopen("show", ref).body, editorialField[[]json.RawMessage](t, reopen("jobs").body, "jobs")[0], hosted[0]} {
		var fields map[string]any
		requireOK(t, json.Unmarshal(body, &fields))
		got, present := fields["failure_reason"]
		if fields["ref"] != ref || fields["failure_code"] != "OPENROUTER_RESPONSE_FAILED" || fields["http_status"] != float64(400) || present != (reason != "") || present && got != reason {
			t.Errorf("wrong failure facts: %s", body)
		}
	}
}

func Test_CUE_275_ReasonSurvivesSettlement(t *testing.T) {
	host, current, job, _ := rejectedOrder(t, refusalBody, reservationGeneration)
	checkRejectionViews(t, host, current, job.Ref, providerRefusal)
	assertLedgerSuccess(t, syncFixtureCharge(t, host, job.Ref, lookupCostJSON("0")), current)
	checkRejectionViews(t, host, current, job.Ref, providerRefusal)
}

func Test_CUE_276_NoReasonOrOlderFailure(t *testing.T) {
	host, current, job, result := rejectedOrder(t, "{}", reservationGeneration)
	if _, present := editorialField[map[string]any](t, result.body, "error")["failure_reason"]; present {
		t.Errorf("unexpected reason %s", result.body)
	}
	checkRejectionViews(t, host, current, job.Ref, "")
	// Recreate a version 2 failure from an order with a known explanation.
	host, current, job, _ = rejectedOrder(t, refusalBody, reservationGeneration)
	checkRejectionViews(t, host, current, job.Ref, providerRefusal)
	db := catalogVersionDB(t, host.root)
	_, err := db.Exec(`ALTER TABLE spend_submission_failures DROP COLUMN failure_reason; PRAGMA user_version=2`)
	requireOK(t, db.Close())
	requireOK(t, err)
	checkRejectionViews(t, host, current, job.Ref, "")
}
