package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	bellRequests        = `[r for r in ` + keeperRequests + ` if r.job == "bell"]`
	performanceRequests = `[r for r in ` + keeperRequests + ` if r.job == "performance"]`
	submitSpeechURL     = "https://openrouter.ai/api/v1/audio/speech"
	submitFixtureKey    = "offline-submit-fixture-key-cf8e607a"
)

type submittedPart struct {
	partEstimate
	Take string
}

func submitResultPart(t *testing.T, result commandResult, expected partEstimate) (submittedPart, json.RawMessage) {
	t.Helper()
	var report struct{ Parts []json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &report))
	for _, raw := range report.Parts {
		var part submittedPart
		requireOK(t, json.Unmarshal(raw, &part))
		if part.reference() == expected.reference() {
			return part, raw
		}
	}
	t.Fatalf("submit omitted part %s: %s", expected.reference(), result.body)
	return submittedPart{}, nil
}

func assertSubmitState(t *testing.T, result commandResult, expected partEstimate, state string) submittedPart {
	t.Helper()
	part, raw := submitResultPart(t, result, expected)
	if part.State != state {
		t.Errorf("part %s state = %q, want %q: %s", part.reference(), part.State, state, raw)
	}
	return part
}

func assertSubmitRefusal(t *testing.T, result commandResult, expected partEstimate, reason string) {
	t.Helper()
	part, raw := submitResultPart(t, result, expected)
	if result.status == 0 || part.Take != "" || !regexp.MustCompile("(?i)"+reason).Match(raw) {
		t.Errorf("submit must refuse %s and explain %s: %s", expected.reference(), reason, result.body)
	}
}

func authorizeSubmit(t *testing.T, root string, order orderEstimate, reserve int64, flags ...string) {
	t.Helper()
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, reserve, "Permit synthetic offline recordings", flags...))
}

func submitEnvironment(name string) string {
	if name == "OPENROUTER_API_KEY" {
		return submitFixtureKey
	}
	return ""
}

func submitWith(t *testing.T, root string, order orderEstimate, now func() time.Time, getenv func(string) string, stderr io.Writer, roundTrip offlineTransport) commandResult {
	t.Helper()
	var out, progress bytes.Buffer
	status := cue.RunWith([]string{"--project", root, "submit", order.ID}, strings.NewReader(""), &out,
		io.MultiWriter(&progress, stderr), getenv, now, roundTrip)
	if bytes.Contains(out.Bytes(), []byte(submitFixtureKey)) || bytes.Contains(progress.Bytes(), []byte(submitFixtureKey)) {
		t.Error("provider key appeared in submit output")
	}
	return decodeCommand(t, status, out.Bytes(), progress.Bytes())
}

func submitAt(t *testing.T, root string, order orderEstimate, at time.Time, roundTrip offlineTransport) commandResult {
	t.Helper()
	return submitWith(t, root, order, func() time.Time { return at }, submitEnvironment, io.Discard, roundTrip)
}

func rejectSubmitTraffic(t *testing.T) offlineTransport {
	t.Helper()
	return func(req *http.Request) (*http.Response, error) {
		t.Errorf("submit unexpectedly contacted %s", req.URL.Redacted())
		return nil, errors.New("unexpected offline provider call")
	}
}

func speechRequest(req *http.Request) ([]byte, error) {
	if req.Method != http.MethodPost || req.URL.String() != submitSpeechURL ||
		req.Header.Get("Authorization") != "Bearer "+submitFixtureKey {
		return nil, fmt.Errorf("unexpected offline speech request: %s %s", req.Method, req.URL.Redacted())
	}
	return io.ReadAll(req.Body)
}

func speechResponse(status int, contentType string, data []byte) *http.Response {
	return &http.Response{
		StatusCode: status, Header: http.Header{"Content-Type": {contentType}},
		ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)),
	}
}

func fixtureSpeech(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	return data
}

func checkedSpeech(t *testing.T, status int, contentType string, data []byte) offlineTransport {
	t.Helper()
	return func(req *http.Request) (*http.Response, error) {
		_, err := speechRequest(req)
		if err != nil {
			t.Error(err)
			return nil, err
		}
		return speechResponse(status, contentType, data), nil
	}
}

func checkProviderTake(t *testing.T, root string, part submittedPart, want []byte) {
	t.Helper()
	if !strings.HasPrefix(part.Take, "take:") {
		t.Fatalf("recorded part must identify an addressable take: %+v", part)
	}
	take := fmt.Sprintf("project.take(%q)", strings.TrimPrefix(part.Take, "take:"))
	facts := evalValue[struct {
		Digest string
		Frames int64
	}](t, callInNewProcess(t, root, previewTime, "eval", `{"digest": `+take+`.digest, "frames": `+take+`.audio.frames}`))
	if facts.Digest != bytesDigest(want) || facts.Frames <= 0 {
		t.Errorf("take %s has digest %q and %d playable frames", part.Take, facts.Digest, facts.Frames)
	}
	findRetainedAudio(t, root, want)
}

func Test_CUE_591_SubmitUsesFrozenInputAndStoresTheHoldBeforeSending(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	permittedPlanningReference(t, root)
	localOnly, _ := recordingWAV(t, t.TempDir(), "local-only.wav", 2, 48*2300, 2700)
	addKeeperSample(t, root, localOnly, "Local pronunciation example")
	request := compiledKeeperRequest(t, root)
	expected := exportedSeedInput(t, root, request.Digest)
	order := createOrder(t, root, previewTime, keeperRequests, "Preserve the directed performance")
	const budget, reserve, hold, available = 20000, 12000, 11250, 8750
	setOrderBudget(t, root, previewTime, budget)
	authorizeSubmit(t, root, order, reserve)
	requirePlanAmount(t, "allocated performance hold", viewOrder(t, root, previewTime, order.ID).Parts[0].Hold, hold)
	requirePlanAmount(t, "initial durable holds", readOrderBudget(t, root, previewTime).Held, 0)
	audio := fixtureSpeech(t)
	var requests atomic.Int32
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		body, err := speechRequest(req)
		if err != nil {
			t.Error(err)
			return nil, err
		}
		assertEqualJSON(t, body, expected)
		durable := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
		assertOrderBudget(t, durable, budget, 0, hold, available, 0)
		expr := orderLookup(order.ID) + ".parts[0].request.digest"
		if got := evalValue[string](t, callInNewProcess(t, root, previewTime, "eval", expr)); got != request.Digest {
			t.Errorf("request persisted before transport has digest %q, want %q", got, request.Digest)
		}
		return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
	})
	orderSubmittedParts(t, result, true)
	assertSubmitState(t, result, order.Parts[0], "recorded")
	assertSubmitState(t, submitAt(t, root, order, previewTime.Add(time.Minute), rejectSubmitTraffic(t)), order.Parts[0], "recorded")
	if requests.Load() != 1 {
		t.Errorf("sent %d copies of the frozen request, want one", requests.Load())
	}
	assertSubmitKeyAbsentFromProject(t, root)
}

func assertSubmitKeyAbsentFromProject(t *testing.T, root string) {
	t.Helper()
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte(submitFixtureKey)) {
			t.Errorf("provider key persisted in %s", path)
		}
		return err
	}))
}

func Test_CUE_591_ProviderCannotEchoTheKeyIntoProjectOrOutput(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "A rejected effect")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 1000)
	body := []byte(`{"error":{"message":"The submitted key was ` + submitFixtureKey + `"}}`)
	result := submitAt(t, root, order, previewTime, checkedSpeech(t, http.StatusUnauthorized, "application/json", body))
	orderSubmittedParts(t, result, false)
	assertSubmitState(t, result, order.Parts[0], "failed")
	assertSubmitKeyAbsentFromProject(t, root)
}

func Test_CUE_592_AudioBytesDetermineRecordingAndSelection(t *testing.T) {
	for _, test := range []struct {
		name, selected string
		change         bool
	}{
		{name: "current first take"},
		{name: "project changes after transmission", change: true},
		{name: "selection arrives after transmission", selected: "take:local-first"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := pricedOrderProject(t)
			order := createOrder(t, root, previewTime, performanceRequests, "Record the directed performance")
			setOrderBudget(t, root, previewTime, 10000)
			authorizeSubmit(t, root, order, 2000)
			path, audio := recordingWAV(t, t.TempDir(), "response.bin", 2, 4800, 2000)
			result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
				if _, err := speechRequest(req); err != nil {
					t.Error(err)
					return nil, err
				}
				if test.change {
					commitIntake(t, root, decisionLineEdit, "Revise the performance while its order is in flight")
				}
				if test.selected != "" {
					// Use different bytes to ensure the provider response creates its own take.
					local, _ := recordingWAV(t, filepath.Dir(path), "local.wav", 2, 4900, 1300)
					commitRecording(t, root, "07", "performance", "local-first", local)
				}
				return speechResponse(http.StatusOK, "application/json", audio), nil
			})
			orderSubmittedParts(t, result, true)
			part := assertSubmitState(t, result, order.Parts[0], "recorded")
			checkProviderTake(t, root, part, audio)
			got := evalAt[json.RawMessage](t, root, previewTime, selectedPerformance)
			want := test.selected
			if !test.change && want == "" {
				want = part.Take
			}
			if (want == "" && string(got) != "null") || (want != "" && !containsExactValue(got, want)) {
				t.Errorf("selection = %s, want %q (empty means no selection)", got, want)
			}
		})
	}
}

func Test_CUE_595_TransportAndUnusableAudioLeaveAnUnsettledHold(t *testing.T) {
	audio := fixtureSpeech(t)
	_, silence := recordingWAV(t, t.TempDir(), "silence.wav", 2, 4800, 0)
	for _, test := range []struct {
		name string
		fail func() (*http.Response, error)
	}{
		{"timeout", func() (*http.Response, error) { return nil, context.DeadlineExceeded }},
		{"lost connection", func() (*http.Response, error) { return nil, io.ErrUnexpectedEOF }},
		{"wrong bytes", func() (*http.Response, error) {
			return speechResponse(http.StatusOK, "audio/mpeg", []byte("no audio")), nil
		}},
		{"incomplete body", func() (*http.Response, error) {
			res := speechResponse(http.StatusOK, "audio/mpeg", audio)
			res.ContentLength++
			return res, nil
		}},
		{"partial content", func() (*http.Response, error) {
			return speechResponse(http.StatusPartialContent, "audio/mpeg", audio), nil
		}},
		{"decodable silence", func() (*http.Response, error) {
			return speechResponse(http.StatusOK, "audio/wav", silence), nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := pricedOrderProject(t)
			order := createOrder(t, root, previewTime, bellRequests, "A single effect")
			setOrderBudget(t, root, previewTime, 10000)
			authorizeSubmit(t, root, order, 1000)
			var requests atomic.Int32
			result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
				if _, err := speechRequest(req); err != nil {
					t.Error(err)
					return nil, err
				}
				requests.Add(1)
				return test.fail()
			})
			orderSubmittedParts(t, result, false)
			retry := submitAt(t, root, order, previewTime.Add(time.Hour), rejectSubmitTraffic(t))
			orderSubmittedParts(t, retry, false)
			for _, run := range []commandResult{result, retry} {
				part := assertSubmitState(t, run, order.Parts[0], "uncertain")
				if part.Take != "" || part.Charge != nil {
					t.Errorf("unusable response acquired a take or charge: %+v", part)
				}
			}
			if requests.Load() != 1 {
				t.Errorf("sent %d copies of the request, want one", requests.Load())
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)
			if takes := evalAt[[]json.RawMessage](t, root, previewTime, "project.takes"); len(takes) != 0 {
				t.Errorf("unusable audio became a take: %s", takes)
			}
		})
	}
}

func Test_CUE_596_ProviderRejectionPreservesItsStatusAndReasonAcrossRestarts(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			root := pricedOrderProject(t)
			order := createOrder(t, root, previewTime, orderPartRequests, "Leave the other effect running")
			setOrderBudget(t, root, previewTime, 10000)
			authorizeSubmit(t, root, order, 3000)
			audio := fixtureSpeech(t)
			const reason = "Synthetic upstream rejected the bell"
			var requests atomic.Int32
			result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
				body, err := speechRequest(req)
				if err != nil {
					t.Error(err)
					return nil, err
				}
				requests.Add(1)
				if bytes.Contains(body, []byte("copper bell")) {
					return speechResponse(status, "application/json", []byte(`{"error":{"message":"`+reason+`"}}`)), nil
				}
				return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
			})
			orderSubmittedParts(t, result, false)
			traffic := t.TempDir()
			restarted := startSubmitProcess(t, root, order, previewTime.Add(orderExpiry), traffic, "", nil).await(t)
			orderSubmittedParts(t, restarted, false)
			if n := len(submittedProcessBodies(t, traffic)); n != 0 {
				t.Errorf("restarting an expired order sent %d requests", n)
			}
			bell := orderPartForJob(t, order, "bell")
			for _, run := range []commandResult{result, restarted} {
				failed := assertSubmitState(t, run, bell, "failed")
				if failed.Charge != nil || failed.Take != "" {
					t.Errorf("rejected part has a charge or take: %+v", failed)
				}
				_, raw := submitResultPart(t, run, bell)
				if !regexp.MustCompile(fmt.Sprintf(`\b%d\b`, status)).Match(raw) || !bytes.Contains(raw, []byte(reason)) {
					t.Errorf("failed part must preserve HTTP %d and the provider's own reason: %s", status, raw)
				}
				var guidance struct {
					Guidance string
					Hint     string
					NextArgs []string `json:"next_args"`
				}
				requireOK(t, json.Unmarshal(raw, &guidance))
				if strings.Contains(guidance.Guidance+" "+guidance.Hint+" "+strings.Join(guidance.NextArgs, " "), reason) {
					t.Errorf("provider rejection text appeared as Cue advice: %s", raw)
				}
			}
			if requests.Load() != 2 {
				t.Errorf("expected the rejected and successful parts to send once each, got %d requests", requests.Load())
			}
			recorded := assertSubmitState(t, restarted, orderPartForJob(t, order, "steps"), "recorded")
			checkProviderTake(t, root, recorded, audio)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 3000, 7000, 0)
		})
	}
}

func Test_CUE_597_PartialOrderReportsEachMissingPartAndKeepsArrivalsUsable(t *testing.T) {
	root := pricedOrderProject(t)
	listeningCache(t)
	order := createOrder(t, root, previewTime, keeperRequests, "Dialogue and two effects")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, *order.Estimate)
	audio := fixtureSpeech(t)
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		body, err := speechRequest(req)
		if err != nil {
			t.Error(err)
			return nil, err
		}
		switch {
		case bytes.Contains(body, []byte("copper bell")):
			return speechResponse(http.StatusBadRequest, "application/json", []byte(`{"error":{"message":"Bell rejected"}}`)), nil
		case bytes.Contains(body, []byte("wooden floor")):
			return nil, io.ErrUnexpectedEOF
		default:
			return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
		}
	})
	orderSubmittedParts(t, result, false)
	assertSubmitState(t, result, orderPartForJob(t, order, "bell"), "failed")
	assertSubmitState(t, result, orderPartForJob(t, order, "steps"), "uncertain")
	take := assertSubmitState(t, result, orderPartForJob(t, order, "performance"), "recorded")
	checkProviderTake(t, root, take, audio)
	page := listenAt(t, root, previewTime, take.Take, "--stereo")
	if len(playbackWAV(t, page.Audio).PCM) == 0 {
		t.Error("the performance returned by the partial order cannot be played")
	}
}

func Test_CUE_598_SendChecksMissingKeyGrantAndDeadlinesWithoutAHold(t *testing.T) {
	for _, test := range []struct {
		name, reason string
		at           time.Time
		grant        bool
		key          bool
	}{
		{"missing key", "key|authentication|credential", previewTime, true, false},
		{"no grant", "grant", previewTime, false, true},
		{"grant expired", "grant.*expir|expir.*grant", previewTime.Add(time.Hour).Truncate(time.Second), true, true},
		{"order expired", "order.*expir|expir.*order", previewTime.Add(orderExpiry), true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := pricedOrderProject(t)
			order := createOrder(t, root, previewTime, bellRequests, "A single effect")
			setOrderBudget(t, root, previewTime, 10000)
			if test.grant {
				if test.name == "grant expired" {
					authorizeSubmit(t, root, order, 1000, "--expires", test.at.Format(time.RFC3339))
				} else if test.name == "order expired" {
					authorizeSubmit(t, root, order, 1000, "--expires", test.at.Add(time.Hour).Format(time.RFC3339))
				} else {
					authorizeSubmit(t, root, order, 1000)
				}
			}
			getenv := func(string) string { return "" }
			if test.key {
				getenv = submitEnvironment
			}
			result := submitWith(t, root, order, func() time.Time { return test.at }, getenv, io.Discard, rejectSubmitTraffic(t))
			assertSubmitRefusal(t, result, order.Parts[0], test.reason)
			assertOrderBudget(t, readOrderBudget(t, root, test.at), 10000, 0, 0, 10000, 0)
		})
	}
}

func Test_CUE_598_StaleAndWithdrawnPartsNameTheirOwnReason(t *testing.T) {
	t.Run("changed request", func(t *testing.T) {
		root := pricedOrderProject(t)
		order := createOrder(t, root, previewTime, keeperRequests, "Dialogue and two unchanged sounds")
		setOrderBudget(t, root, previewTime, 10000)
		authorizeSubmit(t, root, order, *order.Estimate)
		commitIntake(t, root, decisionLineEdit, "Change only the ordered dialogue")
		result := offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring", "Two steps on a wooden floor")
		assertSubmitRefusal(t, result, orderPartForJob(t, order, "performance"), "stale|changed|current|match")
		assertSubmitState(t, result, orderPartForJob(t, order, "bell"), "recorded")
		assertSubmitState(t, result, orderPartForJob(t, order, "steps"), "recorded")
		assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 3000, 7000, 0)
	})
	t.Run("withdrawn permission", func(t *testing.T) {
		root, _, order, _ := referenceOrderFixture(t)
		setOrderBudget(t, root, previewTime, 30000)
		authorizeSubmit(t, root, order, 12000)
		commitIntake(t, root, keeperVoice+`.clear_reference("Withdraw offline generation permission")`, "Withdraw the reference after the grant")
		result := submitAt(t, root, order, previewTime, rejectSubmitTraffic(t))
		for _, part := range order.Parts {
			assertSubmitRefusal(t, result, part, "withdraw|permission|reference")
		}
		assertOrderBudget(t, readOrderBudget(t, root, previewTime), 30000, 0, 0, 30000, 0)
	})
}

type submitProgress struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (p *submitProgress) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text.Write(data)
}

func (p *submitProgress) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text.String()
}

func Test_CUE_598_RechecksGrantWhileEarlierPartsAreInFlight(t *testing.T) {
	var more strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&more, "scene.effect(%q, description=%q, id=%q, duration_ms=400)\n",
			fmt.Sprintf("cue%d", i), fmt.Sprintf("Synthetic effect number %d", i), fmt.Sprintf("cue%d", i))
	}
	root := recordingProject(t, "layered-scene@2", more.String())
	order := createOrder(t, root, previewTime, `[r for r in `+keeperRequests+` if r.job.startswith("cue")]`, "Six independent effects")
	setOrderBudget(t, root, previewTime, 20000)
	deadline := previewTime.Add(time.Hour).Truncate(time.Second)
	authorizeSubmit(t, root, order, 6000, "--expires", deadline.Format(time.RFC3339))
	audio := fixtureSpeech(t)
	var clock atomic.Int64
	clock.Store(previewTime.UnixMilli())
	var sent atomic.Int32
	entered, release := make(chan struct{}, len(order.Parts)), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	var progress submitProgress
	finished := make(chan commandResult, 1)
	go func() {
		finished <- submitWith(t, root, order, func() time.Time { return time.UnixMilli(clock.Load()) }, submitEnvironment, &progress,
			func(req *http.Request) (*http.Response, error) {
				if _, err := speechRequest(req); err != nil {
					t.Error(err)
					return nil, err
				}
				sent.Add(1)
				entered <- struct{}{}
				<-release
				return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
			})
	}()
	select {
	case result := <-finished:
		t.Fatalf("submit ended before sending a part: %s", result.body)
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("submit did not start sending")
	}
	clock.Store(deadline.UnixMilli())
	once.Do(func() { close(release) })
	select {
	case result := <-finished:
		orderSubmittedParts(t, result, false)
		count := 0
		for _, expected := range order.Parts {
			part, _ := submitResultPart(t, result, expected)
			if part.State == "recorded" {
				count++
			} else {
				assertSubmitRefusal(t, result, expected, "grant.*expir|expir.*grant")
			}
		}
		if count != int(sent.Load()) || count < 1 || count > 4 {
			t.Errorf("submit sent %d parts, recorded %d, want at least one and at most four before expiry", sent.Load(), count)
		}
		assertOrderBudget(t, readOrderBudget(t, root, deadline), 20000, 0, int64(count)*1000, 20000-int64(count)*1000, 0)
		if strings.TrimSpace(progress.String()) == "" {
			t.Error("submit wrote no progress to stderr")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("submit did not collect responses for parts already sent")
	}
}

func Test_CUE_594_ContinueSendsOnlyPartsThatNeverHadAHold(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Two effects with temporarily limited funds")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 3000)
	setOrderBudget(t, root, previewTime, 1000)
	first := offlineOrderSubmit(t, root, order.ID, previewTime, "A copper bell with a clear ring")
	bell, steps := orderPartForJob(t, order, "bell"), orderPartForJob(t, order, "steps")
	initial := assertSubmitState(t, first, bell, "recorded")
	assertSubmitRefusal(t, first, steps, "budget|available|fund")
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 0, 1000, 0, 0)
	setOrderBudget(t, root, previewTime, 3000)
	final := offlineOrderSubmit(t, root, order.ID, previewTime.Add(time.Minute), "Two steps on a wooden floor")
	orderSubmittedParts(t, final, true)
	retained := assertSubmitState(t, final, bell, "recorded")
	assertSubmitState(t, final, steps, "recorded")
	if initial.Take == "" || retained.Take != initial.Take {
		t.Errorf("continuing replaced the recorded take %q with %q", initial.Take, retained.Take)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 3000, 0, 3000, 0, 0)
}

func Test_CUE_599_UsesOtherOrdersOnlyWhenTheirRecordingsAreVerified(t *testing.T) {
	for _, state := range []string{"recorded", "uncertain", "failed", "damaged"} {
		t.Run(state, func(t *testing.T) {
			root := pricedOrderProject(t)
			first := createOrder(t, root, previewTime, bellRequests, "First attempt")
			second := createOrder(t, root, previewTime, bellRequests, "Prepared before the first attempt")
			setOrderBudget(t, root, previewTime, 10000)
			authorizeSubmit(t, root, first, 1000)
			authorizeSubmit(t, root, second, 1000)
			audio := fixtureSpeech(t)
			result := submitAt(t, root, first, previewTime, func(req *http.Request) (*http.Response, error) {
				if _, err := speechRequest(req); err != nil {
					t.Error(err)
					return nil, err
				}
				switch state {
				case "uncertain":
					return nil, io.ErrUnexpectedEOF
				case "failed":
					return speechResponse(http.StatusBadRequest, "application/json", []byte(`{"error":{"message":"Offline rejection"}}`)), nil
				default:
					return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
				}
			})
			if state == "recorded" || state == "damaged" {
				orderSubmittedParts(t, result, true)
				if state == "damaged" {
					damageDeliveryOriginals(t, findRetainedAudio(t, root, audio), false)
				}
			} else {
				orderSubmittedParts(t, result, false)
			}
			again := submitAt(t, root, second, previewTime, rejectSubmitTraffic(t))
			if state == "recorded" {
				orderSubmittedParts(t, again, true)
				original := assertSubmitState(t, result, first.Parts[0], "recorded")
				reused := assertSubmitState(t, again, second.Parts[0], "reused")
				if reused.Take == "" || reused.Take != original.Take {
					t.Errorf("reuse should identify the verified take %q, got %q", original.Take, reused.Take)
				}
			} else {
				part, raw := submitResultPart(t, again, second.Parts[0])
				if again.status == 0 || part.Take != "" || !bytes.Contains(raw, []byte(first.Parts[0].reference())) {
					t.Errorf("unusable duplicate must name existing part %s: %s", first.Parts[0].reference(), again.body)
				}
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)
		})
	}
}

func Test_CUE_545_IntactProviderAudioChecksAndRendersWithAnOpenHold(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := recordingProject(t, "layered-scene@2", `voice.set_provider_voice("offline-keeper")`)
	order := createOrder(t, root, previewTime, performanceRequests, "Keep intact audio while billing is open")
	const budget, reserve, hold, available = 10000, 2000, 460, 9540
	setOrderBudget(t, root, previewTime, budget)
	authorizeSubmit(t, root, order, reserve)
	requirePlanAmount(t, "allocated performance hold", viewOrder(t, root, previewTime, order.ID).Parts[0].Hold, hold)
	audio := fixtureSpeech(t)
	result := submitAt(t, root, order, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", audio))
	orderSubmittedParts(t, result, true)
	part := assertSubmitState(t, result, order.Parts[0], "recorded")
	checkProviderTake(t, root, part, audio)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), budget, 0, hold, available, 0)
	check := readDeliverySummary(t, checkProgram(t, root))
	rendered := renderProgram(t, root)
	render := readDeliverySummary(t, rendered)
	programRenderRef(t, rendered)
	if check.Digest != render.Digest || check.Frames != render.Frames {
		t.Errorf("check and render must agree while the audio's hold is open: %+v and %+v", check, render)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), budget, 0, hold, available, 0)
}
