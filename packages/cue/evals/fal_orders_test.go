package evals_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
	"github.com/lurkshark/cue/packages/providers"
)

const (
	falOrderKey      = "offline-fal-order-key-4d2cb974"
	falOrderQueue    = "https://queue.fal.run/" + providers.FalSeedModel
	falOrderRequests = "https://queue.fal.run/bytedance/seed-audio-1.5/requests/"
	falOrderID       = "synthetic-fal-order-id"
	falOrderMedia    = "https://audio.fal.media/offline-recording.mp3"
	falOrderHold     = 7500
	falOrderLimit    = 100000
)

func falOrderRun(t *testing.T, root string, at time.Time, key string, trip offlineTransport, args ...string) commandResult {
	t.Helper()
	var out, progress bytes.Buffer
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet && req.Body == nil && req.URL.User == nil {
			auth := req.Header.Get("Authorization")
			switch {
			case req.URL.String() == openRouterPriceURL && auth == "":
				return syncPriceCatalog().response()
			case req.URL.Scheme+"://"+req.URL.Host+req.URL.Path == falPricingURL &&
				len(req.URL.Query()) == 1 && req.URL.Query().Get("endpoint_id") == providers.FalSeedModel &&
				key != "" && auth == "Key "+key:
				return syncFalCatalog().response()
			}
		}
		return trip(req)
	})
	getenv := func(name string) string {
		if name == "FAL_KEY" {
			return key
		}
		return submitEnvironment(name)
	}
	status := cue.RunWith(append([]string{"--project", root}, args...), strings.NewReader(""), &out, &progress,
		getenv, func() time.Time { return at }, transport)
	for _, secret := range []string{falOrderKey, submitFixtureKey} {
		if strings.Contains(out.String(), secret) || strings.Contains(progress.String(), secret) {
			t.Error("cue output contains a provider key")
		}
	}
	return decodeCommand(t, status, out.Bytes(), progress.Bytes())
}

type falOrderExchange struct {
	method, destination, authorization string
	respond                            func(*http.Request) (*http.Response, error)
}

func falOrderTraffic(t *testing.T, steps ...falOrderExchange) (offlineTransport, func()) {
	t.Helper()
	var mu sync.Mutex
	seen := 0
	return func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			if seen == len(steps) {
				t.Errorf("unexpected offline fal traffic: %s %s", req.Method, req.URL.Redacted())
				return nil, errors.New("unexpected offline provider request")
			}
			step := steps[seen]
			if req.Method != step.method || req.URL.String() != step.destination || req.Header.Get("Authorization") != step.authorization ||
				req.Method == http.MethodGet && req.Body != nil {
				t.Errorf("offline provider request %d = %s %s or wrong authorization, want %s %s",
					seen+1, req.Method, req.URL.Redacted(), step.method, step.destination)
				return nil, errors.New("unexpected offline provider request")
			}
			seen++
			return step.respond(req)
		}, func() {
			t.Helper()
			mu.Lock()
			defer mu.Unlock()
			if seen != len(steps) {
				t.Fatalf("saw %d of %d expected offline provider requests, next is %s %s",
					seen, len(steps), steps[seen].method, steps[seen].destination)
			}
		}
}

func falOrderReply(status int, body string) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) {
		return speechResponse(status, "application/json", []byte(body)), nil
	}
}

func falOrderPost(id string, check func(*http.Request)) falOrderExchange {
	return falOrderExchange{http.MethodPost, falOrderQueue, "Key " + falOrderKey, func(req *http.Request) (*http.Response, error) {
		if check != nil {
			check(req)
		}
		return falOrderReply(http.StatusAccepted, fmt.Sprintf(`{"request_id":%q}`, id))(req)
	}}
}

func falOrderStatus(id, state string) falOrderExchange {
	return falOrderExchange{http.MethodGet, falOrderRequests + falOrderID + "/status", "Key " + falOrderKey,
		falOrderReply(http.StatusOK, fmt.Sprintf(`{"request_id":%q,"status":%q}`, id, state))}
}

func falOrderResult(status int, body string) falOrderExchange {
	return falOrderExchange{http.MethodGet, falOrderRequests + falOrderID, "Key " + falOrderKey,
		falOrderReply(status, body)}
}

func falOrderResultURL(url string) falOrderExchange {
	return falOrderResult(http.StatusOK, fmt.Sprintf(`{"request_id":%q,"audio":{"url":%q}}`, falOrderID, url))
}

func falOrderDownload(url string, audio []byte) falOrderExchange {
	return falOrderExchange{http.MethodGet, url, "", func(*http.Request) (*http.Response, error) {
		return speechResponse(http.StatusOK, "application/octet-stream", audio), nil
	}}
}

func falOrderFixture(t *testing.T) (string, orderEstimate) {
	t.Helper()
	root := recordingProject(t, "integrated-fal@1", "")
	permittedPlanningReference(t, root)
	return root, prepareFalOrder(t, root)
}

func prepareFalOrder(t *testing.T, root string) orderEstimate {
	t.Helper()
	order := createOrder(t, root, previewTime, keeperRequests, "Queue the synthetic keeper scene")
	requirePlanAmount(t, "fal estimated cost", order.Estimate, falOrderHold)
	setOrderBudget(t, root, previewTime, falOrderLimit)
	authorizeSubmit(t, root, order, falOrderHold)
	return order
}

func queueFalOrder(t *testing.T, root string, order orderEstimate, check func(*http.Request)) commandResult {
	t.Helper()
	trip, done := falOrderTraffic(t, falOrderPost(falOrderID, check))
	result := falOrderRun(t, root, previewTime, falOrderKey, trip, "submit", order.ID)
	assertSubmitState(t, result, order.Parts[0], "pending")
	done()
	return result
}

func syncFalOrder(t *testing.T, root string, steps ...falOrderExchange) commandResult {
	t.Helper()
	trip, done := falOrderTraffic(t, steps...)
	result := falOrderRun(t, root, previewTime, falOrderKey, trip, "sync")
	done()
	return result
}

func assertFalOrderPending(t *testing.T, root string, order orderEstimate) {
	t.Helper()
	part := viewOrder(t, root, previewTime, order.ID).Parts[0]
	if part.State != "pending" {
		t.Errorf("stored state of %s = %q, want pending", part.reference(), part.State)
	}
	if takes := evalAt[[]json.RawMessage](t, root, previewTime, "project.takes"); len(takes) != 0 {
		t.Errorf("pending fal request produced take(s): %s", takes)
	}
}

func assertFalRecorded(t *testing.T, root string, order orderEstimate, audio []byte) submittedPart {
	t.Helper()
	result := falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", order.ID)
	part := assertSubmitState(t, result, order.Parts[0], "recorded")
	checkProviderTake(t, root, part, audio)
	return part
}

func Test_CUE_628_QueuesTheFrozenPermittedRequestOnce(t *testing.T) {
	root := recordingProject(t, "integrated-fal@1", "")
	prepared, _ := permittedPlanningReference(t, root)
	onlyForListening, _ := recordingWAV(t, t.TempDir(), "listening-only.wav", 2, 48*2400, 3400)
	addKeeperSample(t, root, onlyForListening, "Listening only")
	digest := compiledKeeperRequest(t, root).Digest
	var want map[string]any
	requireOK(t, json.Unmarshal(exportedSeedInput(t, root, digest), &want))
	order := prepareFalOrder(t, root)
	result := queueFalOrder(t, root, order, func(req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Errorf("read the offline queue input: %v", err)
			return
		}
		var request struct {
			AudioURLs []string `json:"audio_urls"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Errorf("decode the offline queue input: %v", err)
			return
		}
		var sent map[string]any
		if err := json.Unmarshal(body, &sent); err != nil || !reflect.DeepEqual(sent, want) {
			t.Error("the queued request differs from the frozen export")
		}
		if len(request.AudioURLs) != 1 || request.AudioURLs[0] != "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(prepared) {
			t.Error("the queued request did not include exactly the permitted reference")
		}
		var state, progress bytes.Buffer
		budgetStatus := cue.RunWith([]string{"--project", root, "budget"}, strings.NewReader(""), &state, &progress,
			submitEnvironment, func() time.Time { return previewTime }, rejectSubmitTraffic(t))
		var budget orderBudget
		if err := json.Unmarshal(state.Bytes(), &budget); budgetStatus != 0 || err != nil {
			t.Errorf("could not read the durable budget while the POST was in flight: %s", &state)
			return
		}
		assertOrderBudget(t, budget, falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
	})
	if !containsExactValue(result.body, falOrderID) {
		t.Errorf("submit did not report the accepted request ID: %s", result.body)
	}
	again := falOrderRun(t, root, previewTime.Add(3*time.Minute), falOrderKey, rejectSubmitTraffic(t), "submit", order.ID)
	assertSubmitState(t, again, order.Parts[0], "pending")
	if !containsExactValue(again.body, falOrderID) {
		t.Errorf("later submit did not retain the accepted request ID: %s", again.body)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
}

func Test_CUE_628_FalPreflightRefusesBeforeReservation(t *testing.T) {
	for _, name := range []string{"grant", "budget", "key", "reference"} {
		t.Run(name, func(t *testing.T) {
			root := recordingProject(t, "integrated-fal@1", "")
			permittedPlanningReference(t, root)
			order := createOrder(t, root, previewTime, keeperRequests, "Check fal preflight")
			setOrderBudget(t, root, previewTime, falOrderLimit)
			if name != "grant" {
				authorizeSubmit(t, root, order, falOrderHold)
			}
			limit, key, reason := int64(falOrderLimit), falOrderKey, name
			switch name {
			case "budget":
				limit = 0
				setOrderBudget(t, root, previewTime, limit)
			case "key":
				key, reason = "", "FAL_AUTH_REQUIRED|FAL_KEY"
			case "reference":
				commitIntake(t, root, keeperVoice+`.clear_reference("Withdraw offline generation permission")`, "Withdraw the exact reference from the existing grant")
				reason = "reference|permission|withdraw"
			}
			result := falOrderRun(t, root, previewTime, key, rejectSubmitTraffic(t), "submit", order.ID)
			assertSubmitRefusal(t, result, order.Parts[0], reason)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), limit, 0, 0, limit, 0)
		})
	}
}

func Test_CUE_628_FalReferenceClipsRespectDurationBeforeReservation(t *testing.T) {
	root := recordingProject(t, "integrated-fal@1", "")
	setOrderBudget(t, root, previewTime, falOrderLimit)
	for _, frames := range []int{48000*2 - 1, 48000*30 + 1} {
		path, _ := recordingWAV(t, t.TempDir(), "out-of-range.wav", 1, frames, 1900)
		scriptFailure(t, runRecordingScript(t, root, "", setKeeperReference, "reference="+path), "")
		requireNoKeeperReference(t, root)
		assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, 0, falOrderLimit, 0)
	}
	path, _ := recordingWAV(t, t.TempDir(), "at-limit.wav", 1, 48000*2, 1900)
	change := stageKeeperReference(t, root, path)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the clip at two seconds", "keeper"))
	order := prepareFalOrder(t, root)
	queueFalOrder(t, root, order, nil)
}

func Test_CUE_629_SyncWaitsForAMatchingCompletion(t *testing.T) {
	root, order := falOrderFixture(t)
	queueFalOrder(t, root, order, nil)
	for _, state := range []string{"IN_QUEUE", "IN_PROGRESS"} {
		syncFalOrder(t, root, falOrderStatus(falOrderID, state))
		assertFalOrderPending(t, root, order)
		assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
	}
	partSummary := orderLookup(order.ID) + ".parts[0].summary()"
	before := evalAt[json.RawMessage](t, root, previewTime, partSummary)
	for _, test := range []struct {
		response []falOrderExchange
		code     string
	}{
		{[]falOrderExchange{falOrderStatus(falOrderID, "UNRECOGNIZED")}, "FAL_INVALID_STATUS"},
		{[]falOrderExchange{falOrderStatus("another-request", "COMPLETED")}, "FAL_INVALID_STATUS"},
		{[]falOrderExchange{
			falOrderStatus(falOrderID, "COMPLETED"),
			falOrderResult(http.StatusOK, `{"request_id":"another-request","audio":{"url":"`+falOrderMedia+`"}}`),
		}, "FAL_INVALID_RESPONSE"},
	} {
		result := syncFalOrder(t, root, test.response...)
		if !containsExactValue(result.body, test.code) || !containsExactValue(result.body, order.Parts[0].reference()) {
			t.Errorf("sync should identify %s and the affected part: %s", test.code, result.body)
		}
		assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, partSummary), before)
		assertFalOrderPending(t, root, order)
		assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
	}
	audio := fixtureSpeech(t)
	syncFalOrder(t, root, falOrderStatus(falOrderID, "COMPLETED"), falOrderResultURL(falOrderMedia), falOrderDownload(falOrderMedia, audio))
	assertFalRecorded(t, root, order, audio)
}

func Test_CUE_628_MixedSubmitWaitCollectsBothProviders(t *testing.T) {
	root := recordingProject(t, "layered-fal@1", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)
`)
	order := createOrder(t, root, previewTime, keeperRequests, "Order dialogue and an isolated effects layer")
	const hold = 1460
	requirePlanAmount(t, "mixed provider estimate", order.Estimate, hold)
	setOrderBudget(t, root, previewTime, falOrderLimit)
	authorizeSubmit(t, root, order, hold)
	_, routerAudio := recordingWAV(t, t.TempDir(), "dialogue.wav", 2, 4800, 2500)
	falAudio := fixtureSpeech(t)
	falTrip, done := falOrderTraffic(t, falOrderPost(falOrderID, nil),
		falOrderStatus(falOrderID, "IN_PROGRESS"), falOrderStatus(falOrderID, "COMPLETED"),
		falOrderResultURL(falOrderMedia), falOrderDownload(falOrderMedia, falAudio))
	var mu sync.Mutex
	var speechPosts int
	trip := offlineTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != submitSpeechURL {
			return falTrip(req)
		}
		body, err := speechRequest(req)
		if err != nil {
			t.Error(err)
			return nil, err
		}
		if !bytes.Contains(body, []byte("The lantern is moving.")) {
			t.Error("OpenRouter did not receive the dialogue from the mixed order")
		}
		mu.Lock()
		speechPosts++
		mu.Unlock()
		return speechResponse(http.StatusOK, "audio/mpeg", routerAudio), nil
	})
	help := callScript(t, "", "", previewTime, "", "help", "submit")
	successJSON[json.RawMessage](t, help)
	for _, term := range []string{"--wait", "FAL_KEY"} {
		if !bytes.Contains(help.body, []byte(term)) {
			t.Errorf("submit help omits %q: %s", term, help.body)
		}
	}
	assertEqualJSON(t, callScript(t, "", "", previewTime, "", "submit", "--help").body, help.body)
	result := falOrderRun(t, root, previewTime, falOrderKey, trip, "submit", order.ID, "--wait", "3")
	orderSubmittedParts(t, result, true)
	done()
	mu.Lock()
	posts := speechPosts
	mu.Unlock()
	if posts != 1 {
		t.Errorf("mixed submission sent %d OpenRouter requests, want one", posts)
	}
	performance := assertSubmitState(t, result, orderPartForJob(t, order, "performance"), "recorded")
	bell := assertSubmitState(t, result, orderPartForJob(t, order, "bell"), "recorded")
	checkProviderTake(t, root, performance, routerAudio)
	checkProviderTake(t, root, bell, falAudio)
	again := falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", order.ID)
	if got := assertSubmitState(t, again, orderPartForJob(t, order, "bell"), "recorded"); got.Take != bell.Take {
		t.Errorf("repeat submit changed the collected fal take from %s to %s", bell.Take, got.Take)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, hold, falOrderLimit-hold, 0)
}

type falOrderZeros struct{}

func (falOrderZeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func Test_CUE_630_MediaMustBeTrustedCompleteAndUsable(t *testing.T) {
	const mediaLimit = 64 << 20
	const allowedRoot = "https://fal.media/synthetic-audio"
	// MPEG-1 Layer III stereo at 128 kbps and 44.1 kHz. Each unpadded
	// 417-byte frame contains no coded samples and decodes to silence.
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x00})
	silent := bytes.Repeat(frame, 80)
	audio := fixtureSpeech(t)
	redirect := falOrderExchange{http.MethodGet, falOrderMedia, "", func(*http.Request) (*http.Response, error) {
		res := speechResponse(http.StatusTemporaryRedirect, "text/plain", nil)
		res.Header.Set("Location", allowedRoot)
		return res, nil
	}}
	oversized := falOrderExchange{http.MethodGet, falOrderMedia, "", func(*http.Request) (*http.Response, error) {
		body := io.MultiReader(bytes.NewReader(audio), io.LimitReader(falOrderZeros{}, int64(mediaLimit+1-len(audio))))
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, ContentLength: -1, Body: io.NopCloser(body)}, nil
	}}
	root, order := falOrderFixture(t)
	path := writeScriptInput(t, t.TempDir(), "silence.mp3", silent)
	scriptFailure(t, runRecordingScript(t, root, "", setKeeperReference, "reference="+path), "SILENT_AUDIO")
	queueFalOrder(t, root, order, nil)
	for _, test := range []struct {
		name, url, code string
		media           []falOrderExchange
	}{
		{"plaintext", "http://fal.media/synthetic-audio", "FAL_INVALID_MEDIA_URL", nil},
		{"suffix impersonation", "https://notfal.media/synthetic-audio", "FAL_INVALID_MEDIA_URL", nil},
		{"subdomain impersonation", "https://fal.media.example.invalid/synthetic-audio", "FAL_INVALID_MEDIA_URL", nil},
		{"redirect to allowed origin", falOrderMedia, "FAL_REDIRECT", []falOrderExchange{redirect}},
		{"over the streaming size limit", falOrderMedia, "FAL_AUDIO_TOO_LARGE", []falOrderExchange{oversized}},
		{"cannot decode", falOrderMedia, "", []falOrderExchange{falOrderDownload(falOrderMedia, []byte("not a recording"))}},
		{"decoded silence", falOrderMedia, "", []falOrderExchange{falOrderDownload(falOrderMedia, silent)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			steps := append([]falOrderExchange{falOrderStatus(falOrderID, "COMPLETED"), falOrderResultURL(test.url)}, test.media...)
			result := syncFalOrder(t, root, steps...)
			if !containsExactValue(result.body, order.Parts[0].reference()) {
				t.Errorf("sync did not identify the part whose recording was unusable: %s", result.body)
			}
			if test.code != "" && !containsExactValue(result.body, test.code) {
				t.Errorf("sync did not report %s: %s", test.code, result.body)
			}
			assertFalOrderPending(t, root, order)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
		})
	}
	result := syncFalOrder(t, root, falOrderStatus(falOrderID, "COMPLETED"), falOrderResultURL(allowedRoot), falOrderDownload(allowedRoot, audio))
	assertOrderBudget(t, syncBudget(t, result), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
	part := assertFalRecorded(t, root, order, audio)
	if part.Charge != nil {
		t.Errorf("collecting fal audio confirmed an unreported charge: %+v", part)
	}
	if got := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); got != part.Take {
		t.Errorf("the first current recording should be selected, got %q want %q", got, part.Take)
	}
	successJSON[json.RawMessage](t, attestCharge(t, root, order.Parts[0].reference(), 800, "Report the cost of the downloaded recording"))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 800, 0, falOrderLimit-800, 0)
}

func Test_CUE_631_OnlyACompletedBadRequestOrUnprocessableResultIsTerminal(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			root, order := falOrderFixture(t)
			queueFalOrder(t, root, order, nil)
			const complete = "COMPLETED"
			for _, status := range []int{http.StatusNotFound, http.StatusServiceUnavailable} {
				syncFalOrder(t, root, falOrderStatus(falOrderID, complete), falOrderResult(status, `{"detail":"Try again later"}`))
				assertFalOrderPending(t, root, order)
				assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
			}
			// A refusal on the status read never establishes that fal finished the job.
			statusFailure := falOrderStatus(falOrderID, complete)
			statusFailure.respond = falOrderReply(status, `{"detail":"Status read refused"}`)
			syncFalOrder(t, root, statusFailure)
			assertFalOrderPending(t, root, order)

			syncFalOrder(t, root, falOrderStatus(falOrderID, complete), falOrderResult(status, `{"detail":"The offline request was rejected"}`))
			syncFalOrder(t, root)
			result := falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", order.ID)
			part := assertSubmitState(t, result, order.Parts[0], "failed")
			if result.status == 0 || part.Take != "" {
				t.Errorf("refused fal result became usable: %s", result.body)
			}
			_, raw := submitResultPart(t, result, order.Parts[0])
			var failure struct {
				HTTPStatus int `json:"http_status"`
			}
			requireOK(t, json.Unmarshal(raw, &failure))
			if failure.HTTPStatus != status {
				t.Errorf("stored refusal status = %d, want %d: %s", failure.HTTPStatus, status, raw)
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
		})
	}
}

func Test_CUE_632_SettlementStillCollectsARecordingOrRefusal(t *testing.T) {
	for _, refused := range []bool{false, true} {
		t.Run(fmt.Sprintf("refused=%t", refused), func(t *testing.T) {
			root, order := falOrderFixture(t)
			queueFalOrder(t, root, order, nil)
			successJSON[json.RawMessage](t, attestCharge(t, root, order.Parts[0].reference(), 800, "Report the queued request's cost"))
			syncFalOrder(t, root, falOrderStatus(falOrderID, "IN_PROGRESS"))
			assertFalOrderPending(t, root, order)
			if refused {
				syncFalOrder(t, root, falOrderStatus(falOrderID, "COMPLETED"), falOrderResult(http.StatusUnprocessableEntity, `{"detail":"Unusable generation"}`))
				result := falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", order.ID)
				part := assertSubmitState(t, result, order.Parts[0], "failed")
				requirePlanAmount(t, "settled refused charge", part.Charge, 800)
			} else {
				local, _ := recordingWAV(t, t.TempDir(), "selected.wav", 2, 4800, 2400)
				commitRecording(t, root, "07", "performance", "local-choice", local)
				audio := fixtureSpeech(t)
				syncFalOrder(t, root, falOrderStatus(falOrderID, "COMPLETED"), falOrderResultURL(falOrderMedia), falOrderDownload(falOrderMedia, audio))
				part := assertFalRecorded(t, root, order, audio)
				requirePlanAmount(t, "settled late recording charge", part.Charge, 800)
				if got := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); got != "take:local-choice" {
					t.Errorf("late take %s displaced the local selection: %s", part.Take, got)
				}
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 800, 0, falOrderLimit-800, 0)
			syncFalOrder(t, root)
		})
	}
}

func Test_CUE_632_SettledUnusableCompletionRequiresANewOrderAndGrant(t *testing.T) {
	root, original := falOrderFixture(t)
	queueFalOrder(t, root, original, nil)
	successJSON[json.RawMessage](t, attestCharge(t, root, original.Parts[0].reference(), 800, "Confirm the original fal charge"))
	for range 2 {
		syncFalOrder(t, root, falOrderStatus(falOrderID, "COMPLETED"), falOrderResult(http.StatusOK, `{"request_id":"`+falOrderID+`"}`))
	}
	// A settled completion with no usable result can be bought again through
	// a new order, but the original part must never produce a second POST.
	falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", original.ID)
	again := createOrder(t, root, previewTime, keeperRequests, "Recover by ordering the same request again")
	if again.ID == original.ID || again.Parts[0].reference() == original.Parts[0].reference() {
		t.Fatal("buying the request again must have a distinct order and part")
	}
	noGrant := falOrderRun(t, root, previewTime, falOrderKey, rejectSubmitTraffic(t), "submit", again.ID)
	assertSubmitRefusal(t, noGrant, again.Parts[0], "grant")
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 800, 0, falOrderLimit-800, 0)
	authorizeSubmit(t, root, again, falOrderHold)
	trip, done := falOrderTraffic(t, falOrderPost("replacement-request-id", nil))
	result := falOrderRun(t, root, previewTime, falOrderKey, trip, "submit", again.ID)
	assertSubmitState(t, result, again.Parts[0], "pending")
	done()
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 800, falOrderHold, falOrderLimit-800-falOrderHold, 0)
}

func Test_CUE_633_SyncRecoversTheAcceptedIDAfterACatalogWriteFailure(t *testing.T) {
	root, order := falOrderFixture(t)
	db := openCatalogFixture(t, root)
	conn, err := db.Conn(t.Context())
	requireOK(t, err)
	defer conn.Close()
	locked := false
	trip, done := falOrderTraffic(t, falOrderPost(falOrderID, func(*http.Request) {
		// The reservation is already durable when the provider receives the
		// POST. Make the catalog unavailable before returning the accepted ID.
		_, err := conn.ExecContext(context.Background(), "BEGIN EXCLUSIVE")
		if err != nil {
			t.Errorf("fault fixture could not prevent the accepted ID write: %v", err)
		}
		locked = err == nil
	}))
	result := falOrderRun(t, root, previewTime, falOrderKey, trip, "submit", order.ID)
	done()
	if !locked {
		t.Fatal("catalog fault was not exercised during the accepted queue exchange")
	}
	_, err = conn.ExecContext(t.Context(), "ROLLBACK")
	requireOK(t, err)
	if result.status == 0 || !containsExactValue(result.body, order.Parts[0].reference()) {
		t.Errorf("queue write failure should identify the part needing recovery: %s", result.body)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
	audio := fixtureSpeech(t)
	trip, done = falOrderTraffic(t, falOrderStatus(falOrderID, "COMPLETED"), falOrderResultURL(falOrderMedia), falOrderDownload(falOrderMedia, audio))
	falOrderRun(t, root, previewTime.Add(3*time.Minute), falOrderKey, trip, "sync")
	done()
	part := assertFalRecorded(t, root, order, audio)
	requirePlanAmount(t, "recovered queue hold", part.Hold, falOrderHold)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
}
