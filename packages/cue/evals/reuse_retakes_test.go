package evals_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const retakeIssue = "reading"

func regenerationFixture(t *testing.T, imported bool) (string, string) {
	t.Helper()
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 100000)
	prior := "take:keeper"
	if imported {
		path, _ := recordingWAV(t, t.TempDir(), "first-reading.wav", 2, 48*250, 1900)
		commitRecording(t, root, "07", "performance", "keeper", path)
	} else {
		prior = submitReusableRecording(t, root, performanceRequests, "Record the earlier performance").Take
	}
	fileIssue(t, root, retakeIssue, takeExpression(prior)+".audio", 20, 65, "")
	return root, prior
}

func chooseProducerRegeneration(t *testing.T, root string, at time.Time, reason string) {
	t.Helper()
	successJSON[json.RawMessage](t, attestDecision(t, root, at, "issue:"+retakeIssue, "regenerate", reason))
	requireIssueText(t, evalAt[json.RawMessage](t, root, at, issueExpr(retakeIssue)), "producer", "regenerate", reason)
}

func alterRetakeRequest(t *testing.T, root, direction string) {
	t.Helper()
	before := evalAt[string](t, root, previewTime, performanceRequests+"[0].digest")
	code := keeperVoice + fmt.Sprintf(".set_direction(%q)", direction)
	change := saveRecordingScript(t, root, "", code)
	if len(change.Needs) != 0 {
		successJSON[json.RawMessage](t, attestDecision(t, root, previewTime, change.ID, "choose", "Choose this exact revised direction"))
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Stage a different model-facing performance direction"))
	if after := evalAt[string](t, root, previewTime, performanceRequests+"[0].digest"); before == "" || before == after || after == "" {
		t.Fatalf("retake fixture did not change its request digest: %q to %q", before, after)
	}
}

func requireRetakeReason(t *testing.T, result commandResult, part partEstimate, reason string) {
	t.Helper()
	if result.status == 0 || part.reference() == "" {
		t.Errorf("expected part %s to be refused for %s: %s", part.reference(), reason, result.body)
	}
	assertSubmitRefusal(t, result, part, reason)
}

func requireRetakeBlocked(t *testing.T, root string, order orderEstimate, reason string) {
	t.Helper()
	before := readOrderBudget(t, root, previewTime)
	grant := authorOrderGrant(t, root, previewTime, order.ID, 5000, "Attempt to authorize another reading")
	if grant.status != 0 {
		requireOrderRefusal(t, grant, reason)
	} else {
		part := orderPartForJob(t, order, "performance")
		result := submitAt(t, root, order, previewTime.Add(10*time.Minute), rejectSubmitTraffic(t))
		requireRetakeReason(t, result, part, reason)
	}
	if after := readOrderBudget(t, root, previewTime); before.Held == nil || after.Held == nil || *before.Held != *after.Held ||
		before.Confirmed == nil || after.Confirmed == nil || *before.Confirmed != *after.Confirmed {
		t.Errorf("blocked retake changed paid or reserved spending: %+v -> %+v", before, after)
	}
}

func Test_CUE_610_RegenerateRefusesAnUnchangedRequestEvenWithoutAReceipt(t *testing.T) {
	root, _ := regenerationFixture(t, true)
	chooseProducerRegeneration(t, root, previewTime, "Compare a different performance with the original")
	order := createOrder(t, root, previewTime, performanceRequests, "Request an unchanged reading")
	requireRetakeBlocked(t, root, order, "differ|same|unchanged|revis|regenerat")
}

func Test_CUE_610_GrantBeforeChoiceAndChangedChoiceStopOnlyTheirPerformancePart(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("choice_changed=%t", changed), func(t *testing.T) {
			root, _ := regenerationFixture(t, false)
			if changed {
				setEditorialPolicy(t, root, "consultative")
				chooseProducerRegeneration(t, root, previewTime, "Choose the initial retake")
			}
			alterRetakeRequest(t, root, "Energetic, with a careful pause")
			const both = performanceRequests + " + " + bellRequests
			order := createOrder(t, root, previewTime, both, "Order the revised reading and a separate bell")
			authorizeSubmit(t, root, order, 5000)
			bell := orderPartForJob(t, viewOrder(t, root, previewTime, order.ID), "bell")
			if bell.Hold == nil {
				t.Fatal("mixed order omitted the independent bell allocation")
			}
			budget := readOrderBudget(t, root, previewTime)
			at := previewTime.Add(time.Minute)
			if changed {
				setEditorialPolicy(t, root, "delegated")
			}
			chooseProducerRegeneration(t, root, at, "Choose this retake under the current review")
			result := offlineOrderSubmit(t, root, order.ID, at.Add(time.Second), "A copper bell with a clear ring")
			performance := orderPartForJob(t, order, "performance")
			requireRetakeReason(t, result, performance, "choice|grant|regenerat")
			assertSubmitState(t, result, bell, "recorded")
			requirePlanAmount(t, "only the bell adds a hold", readOrderBudget(t, root, at).Held, *budget.Held+*bell.Hold)

			fresh := createOrder(t, root, at.Add(time.Minute), performanceRequests, "Prepare a reading under the current choice")
			successJSON[json.RawMessage](t, authorOrderGrant(t, root, at.Add(time.Minute), fresh.ID, 5000, "Authorize the current producer choice"))
			delivered := submitAt(t, root, fresh, at.Add(2*time.Minute), checkedSpeech(t, http.StatusOK, "audio/mpeg", fixtureSpeech(t)))
			orderSubmittedParts(t, delivered, true)
			assertSubmitState(t, delivered, fresh.Parts[0], "recorded")
		})
	}
}

func Test_CUE_610_OnlyOneOpenOrDeliveredRetakePerChoice(t *testing.T) {
	for _, delivered := range []bool{false, true} {
		t.Run(fmt.Sprintf("delivered=%t", delivered), func(t *testing.T) {
			root, _ := regenerationFixture(t, false)
			chooseProducerRegeneration(t, root, previewTime, "Choose one fresh reading")
			alterRetakeRequest(t, root, "Energetic, with a careful pause")
			first := createOrder(t, root, previewTime, performanceRequests, "Order the first retake")
			authorizeSubmit(t, root, first, 5000)
			var sent atomic.Int32
			audio := fixtureSpeech(t)
			result := submitAt(t, root, first, previewTime, func(req *http.Request) (*http.Response, error) {
				sent.Add(1)
				if _, err := speechRequest(req); err != nil {
					return nil, err
				}
				if !delivered {
					return nil, io.ErrUnexpectedEOF
				}
				return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
			})
			orderSubmittedParts(t, result, delivered)
			if sent.Load() != 1 {
				t.Fatalf("first authorized retake sent %d calls, want exactly one", sent.Load())
			}
			if delivered {
				assertSubmitState(t, result, first.Parts[0], "recorded")
			}
			alterRetakeRequest(t, root, "Softly, with no pause")
			next := createOrder(t, root, previewTime, performanceRequests, "Attempt a different request under the same choice")
			requireRetakeBlocked(t, root, next, "retake|regenerat|replacement|existing|deliver")
		})
	}
}

func Test_CUE_610_DelegatedAndConsultativeRetakesRequireProducerChoice(t *testing.T) {
	for _, mode := range []string{"delegated", "consultative"} {
		t.Run(mode, func(t *testing.T) {
			root, _ := regenerationFixture(t, false)
			setEditorialPolicy(t, root, mode)
			result := runRecordingScript(t, root, "", issueChoiceCode(retakeIssue, "regenerate", "Try to choose a paid retake as agent"))
			diagnostic := requireIssueDiagnostic(t, result, retakeIssue)
			if diagnostic.Code != "ISSUE_AUTHORITY" {
				t.Errorf("agent's paid choice returned %q, want ISSUE_AUTHORITY", diagnostic.Code)
			}
			chooseProducerRegeneration(t, root, previewTime, "The producer chooses to compare a retake")
			alterRetakeRequest(t, root, "Read clearly with more urgency")
			part := submitReusableRecording(t, root, performanceRequests, "Record the producer's chosen retake")
			if !strings.HasPrefix(part.Take, "take:") {
				t.Errorf("authorized retake did not produce a take: %+v", part)
			}
		})
	}
}
