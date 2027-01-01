package evals_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
	"github.com/lurkshark/cue/packages/providers"
)

func requireSubmitSettlement(t *testing.T) {
	t.Helper()
	requireScriptHelp(t, "", "sync", "sync-charges")
	if !submitChargeHelp(t) {
		t.Skip("sync-charges supplies cue attest charge")
	}
}

func submitChargeHelp(t *testing.T) bool {
	t.Helper()
	help := callScript(t, "", "", previewTime, "", "help", "attest")
	successJSON[json.RawMessage](t, help)
	return bytes.Contains(help.body, []byte("attest charge"))
}

func assertDuplicateNamesPart(t *testing.T, result commandResult, duplicate, original partEstimate) {
	t.Helper()
	part, raw := submitResultPart(t, result, duplicate)
	if result.status == 0 || part.Take != "" || !bytes.Contains(raw, []byte(original.reference())) {
		t.Errorf("duplicate %s must name existing part %s: %s", duplicate.reference(), original.reference(), result.body)
	}
}

func Test_CUE_599_DamagedPaidAudioStillBlocksAfterChargeSettlement(t *testing.T) {
	requireSubmitSettlement(t)
	root := pricedOrderProject(t)
	first := createOrder(t, root, previewTime, bellRequests, "Original purchase")
	later := createOrder(t, root, previewTime, bellRequests, "Separately prepared duplicate")
	setOrderBudget(t, root, previewTime, 10000)
	for _, order := range []orderEstimate{first, later} {
		authorizeSubmit(t, root, order, 1000)
	}
	audio := fixtureSpeech(t)
	recorded := submitAt(t, root, first, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", audio))
	orderSubmittedParts(t, recorded, true)
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", first.Parts[0].reference(), "800",
		"--reason", "Report the settled synthetic effect"))
	damageDeliveryOriginals(t, findRetainedAudio(t, root, audio), true)
	refused := submitAt(t, root, later, previewTime, rejectSubmitTraffic(t))
	assertDuplicateNamesPart(t, refused, later.Parts[0], first.Parts[0])
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 800, 0, 9200, 0)
}

func Test_CUE_596_FailedOrderNeverResendsEvenWhenItsHoldIsSettled(t *testing.T) {
	requireSubmitSettlement(t)
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "Rejected effect")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 1000)
	const reason = "Synthetic vendor rejected this input"
	body := []byte(`{"error":{"message":"` + reason + `"}}`)
	failed := submitAt(t, root, order, previewTime, checkedSpeech(t, http.StatusBadRequest, "application/json", body))
	orderSubmittedParts(t, failed, false)
	assertSubmitState(t, failed, order.Parts[0], "failed")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", order.Parts[0].reference(), "700",
		"--reason", "Report the provider's cost for the rejected part"))
	again := submitAt(t, root, order, previewTime.Add(time.Hour), rejectSubmitTraffic(t))
	orderSubmittedParts(t, again, false)
	part := assertSubmitState(t, again, order.Parts[0], "failed")
	requirePlanAmount(t, "settled part charge", part.Charge, 700)
	_, raw := submitResultPart(t, again, order.Parts[0])
	if !bytes.Contains(raw, []byte(reason)) {
		t.Errorf("settlement lost the rejection reason %q: %s", reason, raw)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 700, 0, 9300, 0)
}

func Test_CUE_599_RecordingWaitingForRecoveryBlocksASeparateOrder(t *testing.T) {
	requireScriptHelp(t, "", "sync", "recover-recordings")
	root := pricedOrderProject(t)
	first := createOrder(t, root, previewTime, bellRequests, "Recording that needs recovery")
	later := createOrder(t, root, previewTime, bellRequests, "Duplicate prepared before the recording arrived")
	setOrderBudget(t, root, previewTime, 10000)
	for _, order := range []orderEstimate{first, later} {
		authorizeSubmit(t, root, order, 1000)
	}

	// Take the existing catalog fault fixture after the request's durable hold.
	// This lets the real provider response arrive while the catalog rejects writes.
	db := openCatalogFixture(t, root)
	audio := fixtureSpeech(t)
	var locked atomic.Pointer[sql.Conn]
	result := submitAt(t, root, first, previewTime, func(req *http.Request) (*http.Response, error) {
		if _, err := speechRequest(req); err != nil {
			t.Error(err)
			return nil, err
		}
		locked.Store(lockCatalog(t, db))
		return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
	})
	conn := locked.Load()
	if conn == nil {
		t.Fatalf("submit never requested a recording: %s", result.body)
	}
	_, err := conn.ExecContext(t.Context(), "ROLLBACK")
	requireOK(t, err)
	if result.status == 0 || !containsExactValue(result.body, first.Parts[0].reference()) {
		t.Fatalf("failed catalog write must identify the part with a recording waiting for recovery: %s", result.body)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)
	at := previewTime.Add(3 * time.Minute)
	refused := submitAt(t, root, later, at, rejectSubmitTraffic(t))
	assertDuplicateNamesPart(t, refused, later.Parts[0], first.Parts[0])
	assertOrderBudget(t, readOrderBudget(t, root, at), 10000, 0, 1000, 9000, 0)
	recovered := submitAt(t, root, first, at, rejectSubmitTraffic(t))
	orderSubmittedParts(t, recovered, true)
	part := assertSubmitState(t, recovered, first.Parts[0], "recorded")
	checkProviderTake(t, root, part, audio)
}

func Test_CUE_599_SettledFalQueueBlocksUntilReportedCompleteWithoutAResult(t *testing.T) {
	requireSubmitSettlement(t)
	help := callScript(t, "", "", previewTime, "", "help", "submit")
	successJSON[json.RawMessage](t, help)
	if !bytes.Contains(help.body, []byte("--wait")) {
		t.Skip("fal-orders supplies queue submission and cue submit --wait")
	}
	root := recordingProject(t, "integrated-fal@1", "")
	permittedPlanningReference(t, root)
	first := createOrder(t, root, previewTime, keeperRequests, "Queue one synthetic performance")
	later := createOrder(t, root, previewTime, keeperRequests, "Duplicate fal request")
	const budget = 1000000
	setOrderBudget(t, root, previewTime, budget)
	for _, order := range []orderEstimate{first, later} {
		authorizeSubmit(t, root, order, *order.Estimate)
	}
	const falKey = "offline-fal-queue-key"
	const queue = "https://queue.fal.run/bytedance/seed-audio-1.5"
	const jobID = "fixture-job-one"
	var mutex sync.Mutex
	var posts int
	var completed bool
	var resultFetched bool
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		mutex.Lock()
		defer mutex.Unlock()
		if req.Header.Get("Authorization") == "Key "+falKey {
			switch req.Method + " " + req.URL.String() {
			case "POST " + queue:
				posts++
				id := jobID
				if posts > 1 {
					id = "fixture-job-two"
				}
				return speechResponse(http.StatusOK, "application/json", []byte(`{"request_id":"`+id+`"}`)), nil
			case "GET " + queue + "/requests/" + jobID + "/status":
				state := "IN_QUEUE"
				if completed {
					state = "COMPLETED"
				}
				return speechResponse(http.StatusOK, "application/json", []byte(`{"request_id":"`+jobID+`","status":"`+state+`"}`)), nil
			case "GET " + queue + "/requests/" + jobID:
				resultFetched = true
				return speechResponse(http.StatusOK, "application/json", []byte(`{"request_id":"`+jobID+`"}`)), nil
			}
		}
		if req.Method == http.MethodGet && req.Body == nil {
			if req.URL.String() == openRouterPriceURL && req.Header.Get("Authorization") == "" {
				return syncPriceCatalog().response()
			}
			if req.URL.Scheme+"://"+req.URL.Host+req.URL.Path == falPricingURL &&
				req.URL.Query().Get("endpoint_id") == providers.FalSeedModel && req.Header.Get("Authorization") == "Key "+falKey {
				return syncFalCatalog().response()
			}
		}
		t.Errorf("unexpected offline queue request: %s %s", req.Method, req.URL.Redacted())
		return nil, errors.New("unexpected offline queue request")
	})
	getenv := func(key string) string {
		if key == "FAL_KEY" {
			return falKey
		}
		return ""
	}
	at := func() time.Time { return previewTime }
	run := func(args ...string) commandResult {
		t.Helper()
		var out, progress bytes.Buffer
		status := cue.RunWith(append([]string{"--project", root}, args...), strings.NewReader(""), &out, &progress, getenv, at, transport)
		return decodeCommand(t, status, out.Bytes(), progress.Bytes())
	}
	assertSubmitState(t, run("submit", first.ID), first.Parts[0], "pending")
	successJSON[json.RawMessage](t, run("attest", "charge", first.Parts[0].reference(), "800", "--reason", "Report the settled cost of the queued job"))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), budget, 800, 0, budget-800, 0)
	assertDuplicateNamesPart(t, run("submit", later.ID), later.Parts[0], first.Parts[0])
	mutex.Lock()
	completed = true
	mutex.Unlock()
	run("sync")
	mutex.Lock()
	fetched, earlierPosts := resultFetched, posts
	mutex.Unlock()
	if !fetched || earlierPosts != 1 {
		t.Fatalf("sync should fetch the completed result and no duplicate should have queued, got fetched=%t and %d queue posts", fetched, earlierPosts)
	}
	fresh := createOrder(t, root, previewTime, keeperRequests, "New order after fal reported no usable result")
	authorizeSubmit(t, root, fresh, *fresh.Estimate)
	assertSubmitState(t, run("submit", fresh.ID), fresh.Parts[0], "pending")
	mutex.Lock()
	finalPosts := posts
	mutex.Unlock()
	if finalPosts != 2 {
		t.Errorf("a settled fal job without usable result should permit a new attempt, got %d total queue posts", finalPosts)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), budget, 800, *fresh.Estimate, budget-800-*fresh.Estimate, 0)
}
