package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func offlineOrderSubmit(t *testing.T, root, order string, at time.Time, want ...string) commandResult {
	t.Helper()
	var audio []byte
	if len(want) != 0 {
		fixture, err := os.ReadFile("../../../testdata/radio/relay.mp3")
		requireOK(t, err)
		audio = fixture
	}
	var lock sync.Mutex
	var sent []string
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			return nil, fmt.Errorf("unexpected offline URL %s %s", req.Method, req.URL.Redacted())
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		lock.Lock()
		defer lock.Unlock()
		for _, phrase := range want {
			if bytes.Contains(body, []byte(phrase)) {
				sent = append(sent, phrase)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
					ContentLength: int64(len(audio)), Body: io.NopCloser(bytes.NewReader(audio))}, nil
			}
		}
		sent = append(sent, "unexpected request")
		return nil, fmt.Errorf("unexpected offline request in order %s", order)
	})
	var out, stderr bytes.Buffer
	status := cue.RunWith([]string{"--project", root, "submit", order}, strings.NewReader(""), &out, &stderr,
		scriptEnvironment(""), func() time.Time { return at }, transport)
	expected := slices.Clone(want)
	slices.Sort(expected)
	lock.Lock()
	defer lock.Unlock()
	slices.Sort(sent)
	if !slices.Equal(sent, expected) {
		t.Errorf("provider requests for %s = %q, want %q, got %s", order, sent, expected, out.Bytes())
	}
	return decodeCommand(t, status, out.Bytes(), stderr.Bytes())
}

func orderSubmittedParts(t *testing.T, result commandResult, wantStatus bool) orderEstimate {
	t.Helper()
	if (result.status == 0) != wantStatus {
		t.Fatalf("expected submit success=%t, got status %d and %s", wantStatus, result.status, result.body)
	}
	var output orderEstimate
	requireOK(t, json.Unmarshal(result.body, &output))
	if len(output.Parts) == 0 {
		t.Fatalf("submission should report parts, got %s", result.body)
	}
	return output
}

func Test_CUE_583_SubmitSendsOnlyCurrentPartsAndRefusesAtOrderExpiry(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, keeperRequests, "Dialogue and two effects")
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 9000, "Grant every request before changing the dialogue"))
	commitIntake(t, root, decisionLineEdit, "Edit the ordered dialogue")
	result := offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring", "Two steps on a wooden floor")
	parts := orderSubmittedParts(t, result, false)
	if current := orderPartForJob(t, parts, "performance"); current.State == "recorded" ||
		!containsExactValue(result.body, current.reference()) {
		t.Errorf("submit must identify the stale dialogue and decline it, got %s", result.body)
	}
	for _, job := range []string{"bell", "steps"} {
		if got := orderPartForJob(t, parts, job).State; got != "recorded" {
			t.Errorf("unchanged %s part = %s, want recorded", job, got)
		}
	}
	const dialogue = `[r for r in ` + keeperRequests + ` if r.job == "performance"]`
	expiring := createOrder(t, root, previewTime, dialogue, "Order left until its deadline")
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, expiring.ID, 2000, "Grant the now-current words"))
	expired := offlineOrderSubmit(t, root, expiring.ID, previewTime.Add(orderExpiry))
	if expired.status == 0 || !containsExactValue(expired.body, expiring.Parts[0].reference()) {
		t.Errorf("expired order should refuse the unsent part at its deadline: %s", expired.body)
	}
}

func Test_CUE_584_ZeroBudgetKeepsAnOpenHoldAChargeAndItsOverrun(t *testing.T) {
	requireScriptHelp(t, "", "sync", "sync-charges")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Effects with recorded costs")
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Grant the effects at their estimates"))
	result := offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring", "Two steps on a wooden floor")
	parts := orderSubmittedParts(t, result, true)
	bell := orderPartForJob(t, parts, "bell")
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 3000, 7000, 0)
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", bell.reference(), "1300", "--reason", "Report the final synthetic bell cost"))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 1300, 2000, 6700, 300)
	const dialogue = `[r for r in ` + keeperRequests + ` if r.job == "performance"]`
	later := createOrder(t, root, previewTime, dialogue, "A still-unsent purchase")
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, later.ID, 2000, "Grant the dialogue before setting zero"))
	assertOrderBudget(t, setOrderBudget(t, root, previewTime, 0), 0, 1300, 2000, 0, 300)
	if refused := offlineOrderSubmit(t, root, later.ID, previewTime); refused.status == 0 {
		t.Errorf("a prior grant cannot purchase at a zero budget: %s", refused.body)
	}
	assertOrderBudget(t, successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget")), 0, 1300, 2000, 0, 300)
}

func Test_CUE_585_SubmitRefusesAfterGrantDeadlineAndDoesNotUseAnotherOrdersGrant(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Explicit time and scope")
	other := createOrder(t, root, previewTime, orderPartRequests, "Same requests without a grant")
	setOrderBudget(t, root, previewTime, 10000)
	deadline := previewTime.Add(time.Hour).Truncate(time.Second)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Allow only the named order", "--expires", deadline.Format(time.RFC3339)))
	for _, test := range []struct {
		id string
		at time.Time
	}{
		{other.ID, deadline.Add(-time.Millisecond)},
		{order.ID, deadline},
	} {
		if result := offlineOrderSubmit(t, root, test.id, test.at); result.status == 0 {
			t.Errorf("order %s must be refused at %v: %s", test.id, test.at, result.body)
		}
	}
	assertOrderBudget(t, readOrderBudget(t, root, deadline), 10000, 0, 0, 10000, 0)
}

func Test_CUE_587_SubmitCannotUseWithdrawnPermissionAfterReauthorization(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root, path, affected, independent := referenceOrderFixture(t)
	setOrderBudget(t, root, previewTime, 30000)
	for _, order := range []orderEstimate{affected, independent} {
		successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 12000, "Grant each order while its own permission is active"))
	}
	commitIntake(t, root, keeperVoice+`.clear_reference("Withdraw one speaker's permission")`, "Record one withdrawal")
	if result := offlineOrderSubmit(t, root, affected.ID, previewTime); result.status == 0 {
		t.Errorf("a grant must not permit a withdrawn recording: %s", result.body)
	}
	receiptOf(t, applyGenerationPermissions(t, root, stageKeeperReference(t, root, path).ID, "Permit the same recording again", "keeper"))
	if result := offlineOrderSubmit(t, root, affected.ID, previewTime); result.status == 0 {
		t.Errorf("new permission must not restore the old grant: %s", result.body)
	}
	orderSubmittedParts(t, offlineOrderSubmit(t, root, independent.ID, previewTime, "The channel is clear."), true)
}

func Test_CUE_589_SubmitTakesExactlyTheAllocatedHoldsWithinTheGrant(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Parts with proportionate holds")
	setOrderBudget(t, root, previewTime, 10000)
	const reserve = 3375
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, reserve, "Grant the two proportional part holds"))
	orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring", "Two steps on a wooden floor"), true)
	stored := viewOrder(t, root, previewTime, order.ID)
	requirePlanAmount(t, "sent bell hold", orderPartForJob(t, stored, "bell").Hold, 1125)
	requirePlanAmount(t, "sent steps hold", orderPartForJob(t, stored, "steps").Hold, 2250)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, reserve, 10000-reserve, 0)
}

func Test_CUE_590_RenewalCoversOnlyThePartNeverSentAndRetainsTheEarlierHold(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Renew only the outstanding part")
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Approve the two effects before reducing the budget"))
	setOrderBudget(t, root, previewTime, 1000)
	partial := orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring"), false)
	if got := orderPartForJob(t, partial, "bell").State; got != "recorded" {
		t.Fatalf("the only affordable effect should have recorded, got %+v", partial.Parts)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 0, 1000, 0, 0)
	setOrderBudget(t, root, previewTime, 3000)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, 1999, "Try to underfund the one remaining request"), `estimate|insufficient|minimum`)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 2000, "Cover the sole never-sent part at its estimate"))
	requirePlanAmount(t, "retained bell hold", orderPartForJob(t, viewOrder(t, root, previewTime, order.ID), "bell").Hold, 1000)
	orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "Two steps on a wooden floor"), true)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 3000, 0, 3000, 0, 0)
}

func Test_CUE_590_PolicySwitchEndsAllExistingGrantsBeforeSubmit(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 10000)
	var orders []string
	for _, label := range []string{"First grant", "Second grant"} {
		order := createOrder(t, root, previewTime, orderPartRequests, label)
		successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Grant under delegated policy"))
		orders = append(orders, order.ID)
	}
	setEditorialPolicy(t, root, "consultative")
	setEditorialPolicy(t, root, "delegated")
	for _, id := range orders {
		if result := offlineOrderSubmit(t, root, id, previewTime); result.status == 0 {
			t.Errorf("a consultative switch must terminate previous grants permanently, got %s", result.body)
		}
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)
}

func Test_CUE_582_VerifiedRecordingIsReusedWithoutNewEstimateOrReserve(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := pricedOrderProject(t)
	const bell = `[r for r in ` + keeperRequests + ` if r.job == "bell"]`
	order := createOrder(t, root, previewTime, bell, "Record the copper bell once")
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 1000, "Grant the initial bell purchase"))
	orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring"), true)
	newOrder := createOrder(t, root, previewTime, bell+" + "+orderPartRequests, "Reuse the bell and buy the steps")
	if len(newOrder.Parts) != 2 {
		t.Fatalf("expected one shared bell and one new steps recording, got %+v", newOrder.Parts)
	}
	requirePlanAmount(t, "estimate only includes the steps", newOrder.Estimate, 2000)
	requirePlanAmount(t, "reserve only includes the steps", newOrder.Reserve, 3000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, newOrder.ID, 2000, "Cover only the new effect"))
	parts := orderSubmittedParts(t, offlineOrderSubmit(t, root, newOrder.ID, previewTime, "Two steps on a wooden floor"), true)
	if got := orderPartForJob(t, parts, "bell").State; got != "reused" {
		t.Errorf("second order should reuse the verified bell, got %q", got)
	}
}

func Test_CUE_589_ConfirmedChargeReducesRoomForUnsentHoldsUnderTheGrant(t *testing.T) {
	requireScriptHelp(t, "", "sync", "sync-charges")
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Keep spending within the original grant")
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Approve both effects at estimate"))
	setOrderBudget(t, root, previewTime, 1000)
	partial := orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring"), false)
	bell := orderPartForJob(t, partial, "bell")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", bell.reference(), "1300", "--reason", "Confirm the first cost above its hold"))
	setOrderBudget(t, root, previewTime, 10000)
	if result := offlineOrderSubmit(t, root, order.ID, previewTime); result.status == 0 {
		t.Errorf("new hold would take confirmed charges and holds above the original grant: %s", result.body)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 1300, 0, 8700, 300)
	// The replacement covers the never-sent steps alone. It leaves the earlier charge and overrun recorded.
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 2000, "Approve the remaining steps separately"))
	orderSubmittedParts(t, offlineOrderSubmit(t, root, order.ID, previewTime, "Two steps on a wooden floor"), true)
	settled := orderPartForJob(t, viewOrder(t, root, previewTime, order.ID), "bell")
	requirePlanAmount(t, "previously sent part's charge", settled.Charge, 1300)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 1300, 2000, 6700, 300)
}
