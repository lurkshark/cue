package evals_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	drainProcessTraffic   = "CUE_EVAL_DRAIN_TRAFFIC"
	drainProcessFalStatus = "CUE_EVAL_DRAIN_FAL_STATUS"
	drainRejectedPrompt   = "Synthetic rejected chime"
	drainRejection        = "Synthetic provider declined the chime"
	// Fill the current submit window before releasing any provider answers.
	drainInFlight = 4
)

func drainProcessEnvironment(name string) string {
	if name == "FAL_KEY" {
		return falOrderKey
	}
	return submitEnvironment(name)
}

func drainGeneration(prompt string) string {
	return "synthetic-drain-" + bytesDigest([]byte(prompt))[:12]
}

func drainProcessTransport(dir, falStatus string) offlineTransport {
	return func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.String() == submitSpeechURL:
			body, err := speechRequest(req)
			if err != nil {
				return nil, err
			}
			var request struct{ Input string }
			if err := json.Unmarshal(body, &request); err != nil || request.Input == "" {
				return nil, errors.New("offline submit did not send a sound prompt")
			}
			if err := gateDrainRequest(req, dir, request.Input); err != nil {
				return nil, err
			}
			if strings.Contains(request.Input, drainRejectedPrompt) {
				return speechResponse(http.StatusUnprocessableEntity, "application/json", []byte(`{"error":{"message":"`+drainRejection+`"}}`)), nil
			}
			response, err := drainFixtureAudio()
			if err == nil {
				response.Header.Set("X-Generation-Id", drainGeneration(request.Input))
			}
			return response, err
		case req.Method == http.MethodGet && req.Body == nil:
			auth := req.Header.Get("Authorization")
			switch {
			case req.URL.String() == falOrderRequests+falOrderID+"/status" && auth == "Key "+falOrderKey:
				if err := gateDrainRequest(req, dir, "fal status"); err != nil {
					return nil, err
				}
				return falOrderStatus(falOrderID, falStatus).respond(req)
			case req.URL.String() == falOrderRequests+falOrderID && auth == "Key "+falOrderKey:
				return falOrderResultURL(falOrderMedia).respond(req)
			case req.URL.String() == falOrderMedia && auth == "":
				return drainFixtureAudio()
			case req.URL.String() == openRouterPriceURL && auth == "":
				return syncPriceCatalog().response()
			case req.URL.Scheme+"://"+req.URL.Host+req.URL.Path == falPricingURL &&
				len(req.URL.Query()) == 1 && req.URL.Query().Get("endpoint_id") == providers.FalSeedModel && auth == "Key "+falOrderKey:
				return syncFalCatalog().response()
			}
		}
		return nil, fmt.Errorf("unexpected offline drain fixture request: %s %s", req.Method, req.URL.Redacted())
	}
}

func drainFixtureAudio() (*http.Response, error) {
	audio, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	if err != nil {
		return nil, err
	}
	return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
}

func gateDrainRequest(req *http.Request, dir, subject string) error {
	file, err := os.CreateTemp(dir, ".request-")
	if err != nil {
		return err
	}
	_, err = file.WriteString(subject)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	// Publish a complete request record before waiting for the parent.
	if err := os.Rename(file.Name(), filepath.Join(dir, strings.TrimPrefix(filepath.Base(file.Name()), "."))); err != nil {
		return err
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(drainReleasePath(dir)); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-req.Context().Done():
			return req.Context().Err()
		case <-tick.C:
		}
	}
}

func drainReleasePath(dir string) string { return filepath.Join(filepath.Dir(dir), "release") }

func drainTrafficDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "traffic")
	requireOK(t, os.Mkdir(dir, 0o700))
	return dir
}

func drainRequests(t *testing.T, dir string) map[string]int {
	t.Helper()
	files, err := os.ReadDir(dir)
	requireOK(t, err)
	requests := make(map[string]int)
	for _, file := range files {
		if strings.HasPrefix(file.Name(), "request-") {
			data, err := os.ReadFile(filepath.Join(dir, file.Name()))
			requireOK(t, err)
			requests[string(data)]++
		}
	}
	return requests
}

func awaitDrainRequests(t *testing.T, p *submitProcess, dir string, count int) map[string]int {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		requests := drainRequests(t, dir)
		if len(requests) >= count {
			return requests
		}
		select {
		case err := <-p.done:
			t.Fatalf("child exited before %d provider requests were in flight: %v (%s)", count, err, p.stderr.Bytes())
		case <-deadline.C:
			t.Fatalf("observed %d of %d in-flight provider requests", len(requests), count)
		case <-tick.C:
		}
	}
}

func drainChild(t *testing.T, root, traffic, falStatus string, closeOut, closeErr bool, args ...string) (*submitProcess, func()) {
	t.Helper()
	child := newScriptProcess(t, root, previewTime, args...)
	child.command.Env = append(os.Environ(), drainProcessTraffic+"="+traffic, drainProcessFalStatus+"="+falStatus)
	var readers, writers []*os.File
	for _, stream := range []struct {
		close  bool
		writer *io.Writer
	}{{closeOut, &child.command.Stdout}, {closeErr, &child.command.Stderr}} {
		if stream.close {
			reader, writer, err := os.Pipe()
			requireOK(t, err)
			t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
			readers, writers = append(readers, reader), append(writers, writer)
			*stream.writer = writer
		}
	}
	process := startSubmitChild(t, child)
	for _, writer := range writers {
		requireOK(t, writer.Close())
	}
	return process, func() {
		for _, reader := range readers {
			requireOK(t, reader.Close())
		}
	}
}

const drainBudgetLimit = 20000

func drainOrderFixture(t *testing.T, rejected bool) (string, orderEstimate, map[string]string) {
	t.Helper()
	root := pricedOrderProject(t)
	chime := "A high metallic chime"
	if rejected {
		chime = drainRejectedPrompt
	}
	commitIntake(t, root, fmt.Sprintf(`
scene = project.scene("07")
scene.effect("chime", description=%q, id="chime", duration_ms=400)
scene.effect("creak", description="A long hinge creak", id="creak", duration_ms=400)
scene.effect("rattle", description="A short gravel rattle", id="rattle", duration_ms=400)
`, chime), "Add three synthetic effects to the offline order")
	order := createOrder(t, root, previewTime, `[r for r in `+keeperRequests+` if r.job != "performance"]`, "Order five independent effects")
	if len(order.Parts) != 5 || order.Estimate == nil {
		t.Fatalf("expected five priced effects, got %+v", order)
	}
	prompts := evalAt[map[string]string](t, root, previewTime, `{part.id: part.request.prompt for part in `+orderLookup(order.ID)+`.parts}`)
	setOrderBudget(t, root, previewTime, drainBudgetLimit)
	authorizeSubmit(t, root, order, *order.Estimate)
	return root, order, prompts
}

type drainPart struct {
	submittedPart
	GenerationID  string `json:"generation_id"`
	FailureReason string `json:"failure_reason"`
	HTTPStatus    int    `json:"http_status"`
}

func drainPartsInNewProcess(t *testing.T, root, order string, at time.Time) []drainPart {
	t.Helper()
	return evalValue[struct{ Parts []drainPart }](t, callInNewProcess(t, root, at, "eval", orderLookup(order)+".summary()")).Parts
}

func assertDrainBudget(t *testing.T, root string, held int64) {
	t.Helper()
	budget := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
	assertOrderBudget(t, budget, drainBudgetLimit, 0, held, drainBudgetLimit-held, 0)
}

func assertDrainRecordings(t *testing.T, root string, parts []drainPart, prompts map[string]string, traffic map[string]int) {
	t.Helper()
	if len(parts) != len(prompts) {
		t.Fatalf("fresh order read has %d parts, want %d", len(parts), len(prompts))
	}
	if len(traffic) != len(prompts) {
		t.Errorf("provider received %d distinct requests, want %d", len(traffic), len(prompts))
	}
	audio := fixtureSpeech(t)
	for _, part := range parts {
		prompt := prompts[part.ID]
		if traffic[prompt] != 1 {
			t.Errorf("provider received prompt %q %d times, want once", prompt, traffic[prompt])
		}
		if strings.Contains(prompt, drainRejectedPrompt) {
			if part.State != "failed" || part.Take != "" || part.HTTPStatus != http.StatusUnprocessableEntity || part.FailureReason != drainRejection {
				t.Errorf("rejected part %s has state %q, take %q, HTTP status %d and reason %q", part.ID, part.State, part.Take, part.HTTPStatus, part.FailureReason)
			}
			continue
		}
		if part.State != "recorded" || part.GenerationID != drainGeneration(prompt) {
			t.Errorf("part %s has state %q and generation ID %q after restart, want recorded with the provider's generation ID", part.ID, part.State, part.GenerationID)
			continue
		}
		checkProviderTake(t, root, part.submittedPart, audio)
	}
}

func submitPastClosedOutput(t *testing.T, root string, order orderEstimate, dir string, stdout, stderr bool) error {
	t.Helper()
	child, closeOutput := drainChild(t, root, dir, "", stdout, stderr, "submit", order.ID)
	awaitDrainRequests(t, child, dir, drainInFlight)
	closeOutput()
	requireOK(t, os.WriteFile(drainReleasePath(dir), nil, 0o600))
	err := child.awaitExit(t, 10*time.Second)
	if child.command.ProcessState.ExitCode() < 0 {
		return err
	}
	return nil
}

func Test_CUE_594_ResumeAfterClosedProgressUsesStoredAnswers(t *testing.T) {
	root, order, prompts := drainOrderFixture(t, false)
	dir := drainTrafficDir(t)
	_ = submitPastClosedOutput(t, root, order, dir, false, true)
	retryDir := drainTrafficDir(t)
	requireOK(t, os.WriteFile(drainReleasePath(retryDir), nil, 0o600))
	retry, _ := drainChild(t, root, retryDir, "", false, false, "submit", order.ID)
	result := retry.await(t)
	if result.status != 0 {
		t.Errorf("retry could not use all five answers from before the restart")
	}
	if n := len(drainRequests(t, retryDir)); n != 0 {
		t.Errorf("retry contacted the provider for %d parts whose answers should already be stored", n)
	}
	assertDrainRecordings(t, root, drainPartsInNewProcess(t, root, order.ID, previewTime), prompts, drainRequests(t, dir))
	assertDrainBudget(t, root, *order.Estimate)
}

func Test_CUE_672_SubmitStoresEveryAnswerAfterOutputCloses(t *testing.T) {
	for _, test := range []struct {
		name           string
		stdout, stderr bool
	}{{"stdout", true, false}, {"stderr", false, true}, {"both", true, true}} {
		t.Run(test.name, func(t *testing.T) {
			root, order, prompts := drainOrderFixture(t, true)
			dir := drainTrafficDir(t)
			if err := submitPastClosedOutput(t, root, order, dir, test.stdout, test.stderr); err != nil {
				t.Errorf("closed output killed submit: %v", err)
			}
			assertDrainRecordings(t, root, drainPartsInNewProcess(t, root, order.ID, previewTime), prompts, drainRequests(t, dir))
			assertDrainBudget(t, root, *order.Estimate)
		})
	}
}

func Test_CUE_672_SyncStoresQueuedRecordingAfterOutputCloses(t *testing.T) {
	root, order := falOrderFixture(t)
	queueFalOrder(t, root, order, nil)
	dir := drainTrafficDir(t)
	child, closeOutput := drainChild(t, root, dir, "COMPLETED", true, true, "sync")
	awaitDrainRequests(t, child, dir, 1)
	closeOutput()
	requireOK(t, os.WriteFile(drainReleasePath(dir), nil, 0o600))
	if err := child.awaitExit(t, 10*time.Second); err != nil && child.command.ProcessState.ExitCode() < 0 {
		t.Errorf("closed output killed sync: %v", err)
	}
	assertFalRecorded(t, root, order, fixtureSpeech(t))
	budget := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
	assertOrderBudget(t, budget, falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
}

func interruptDrainChild(t *testing.T, child *submitProcess, signal os.Signal) {
	t.Helper()
	requireOK(t, child.command.Process.Signal(signal))
	select {
	case err := <-child.done:
		t.Fatalf("first %s ended submit before its in-flight provider answers: %v", signal, err)
	case <-time.After(250 * time.Millisecond):
	}
}

func assertDrainUnsent(t *testing.T, part submittedPart) {
	t.Helper()
	if part.Attempt != "" || part.Hold != nil && *part.Hold != 0 || part.Take != "" {
		t.Errorf("unsent part %s acquired an attempt, hold or take: %+v", part.reference(), part)
	}
}

func Test_CUE_673_FirstSignalDrainsSentPartsAndRetrySendsRemaining(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process requires Unix signals")
	}
	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			root, order, prompts := drainOrderFixture(t, false)
			dir := drainTrafficDir(t)
			child, _ := drainChild(t, root, dir, "", false, false, "submit", order.ID)
			sent := awaitDrainRequests(t, child, dir, drainInFlight)
			if len(sent) >= len(order.Parts) {
				t.Fatal("fixture needs an unsent part when the interrupt arrives")
			}
			interruptDrainChild(t, child, signal)
			requireOK(t, os.WriteFile(drainReleasePath(dir), nil, 0o600))
			result := child.await(t)
			orderSubmittedParts(t, result, false)
			var held int64
			audio := fixtureSpeech(t)
			for _, part := range order.Parts {
				if sent[prompts[part.ID]] != 0 {
					recorded := assertSubmitState(t, result, part, "recorded")
					checkProviderTake(t, root, recorded, audio)
					held += *part.Estimate
				} else {
					unsent, _ := submitResultPart(t, result, part)
					assertDrainUnsent(t, unsent)
				}
			}
			if after := drainRequests(t, dir); len(after) != len(sent) {
				t.Errorf("submit sent new work after the first signal: %v", after)
			}
			assertDrainBudget(t, root, held)
			for _, part := range drainPartsInNewProcess(t, root, order.ID, previewTime) {
				if sent[prompts[part.ID]] == 0 {
					assertDrainUnsent(t, part.submittedPart)
				} else if part.State != "recorded" || part.GenerationID != drainGeneration(prompts[part.ID]) {
					t.Errorf("durable answer was missing after the first signal: %+v", part)
				}
			}
			retry, _ := drainChild(t, root, dir, "", false, false, "submit", order.ID)
			orderSubmittedParts(t, retry.await(t), true)
			assertDrainRecordings(t, root, drainPartsInNewProcess(t, root, order.ID, previewTime), prompts, drainRequests(t, dir))
			assertDrainBudget(t, root, *order.Estimate)
		})
	}
}

func Test_CUE_673_SecondSignalEndsSubmitBeforeProviderAnswers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process requires Unix signals")
	}
	root, order, prompts := drainOrderFixture(t, false)
	dir := drainTrafficDir(t)
	child, _ := drainChild(t, root, dir, "", false, false, "submit", order.ID)
	sent := awaitDrainRequests(t, child, dir, drainInFlight)
	interruptDrainChild(t, child, os.Interrupt)
	requireOK(t, child.command.Process.Signal(os.Interrupt))
	if err := child.awaitExit(t, 3*time.Second); err == nil {
		t.Error("the second signal ended submit successfully while its provider answers were blocked")
	}
	var held int64
	for _, part := range drainPartsInNewProcess(t, root, order.ID, previewTime.Add(2*time.Minute)) {
		if sent[prompts[part.ID]] == 0 {
			assertDrainUnsent(t, part.submittedPart)
			continue
		}
		held += *part.Estimate
		if part.State != "uncertain" || part.Attempt == "" || part.Take != "" {
			t.Errorf("part without a provider answer should become uncertain: %+v", part)
		}
	}
	assertDrainBudget(t, root, held)
}

func Test_CUE_673_InterruptStopsWaitingForQueuedWork(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending an interrupt to a child process requires Unix signals")
	}
	root, order := falOrderFixture(t)
	queueFalOrder(t, root, order, nil)
	dir := drainTrafficDir(t)
	child, _ := drainChild(t, root, dir, "IN_PROGRESS", false, false, "submit", order.ID, "--wait", "30")
	awaitDrainRequests(t, child, dir, 1)
	requireOK(t, child.command.Process.Signal(syscall.SIGTERM))
	requireOK(t, os.WriteFile(drainReleasePath(dir), nil, 0o600))
	result := child.output(t, child.awaitExit(t, 3*time.Second))
	orderSubmittedParts(t, result, false)
	assertSubmitState(t, result, order.Parts[0], "pending")
	if requests := drainRequests(t, dir); requests["fal status"] != 1 || len(requests) != 1 {
		t.Errorf("submit continued provider traffic after the interrupted poll: %v", requests)
	}
	assertFalOrderPending(t, root, order)
	budget := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
	assertOrderBudget(t, budget, falOrderLimit, 0, falOrderHold, falOrderLimit-falOrderHold, 0)
}
