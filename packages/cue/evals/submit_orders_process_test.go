package evals_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	submitProcessDir  = "CUE_EVAL_SUBMIT_TRAFFIC"
	submitProcessGate = "CUE_EVAL_SUBMIT_RELEASE"
)

func processSubmitTransport(traffic, release string) offlineTransport {
	return func(req *http.Request) (*http.Response, error) {
		body, err := speechRequest(req)
		if err != nil {
			return nil, err
		}
		record, err := os.CreateTemp(traffic, "sent-*")
		if err != nil {
			return nil, err
		}
		_, err = record.Write(body)
		if closeErr := record.Close(); err != nil || closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		if release != "" {
			ticker := time.NewTicker(5 * time.Millisecond)
			defer ticker.Stop()
			for {
				if _, err := os.Stat(release); err == nil {
					break
				} else if !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
				select {
				case <-ticker.C:
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			}
		}
		audio, err := os.ReadFile("../../../testdata/radio/relay.mp3")
		if err != nil {
			return nil, err
		}
		return speechResponse(http.StatusOK, "audio/mpeg", audio), nil
	}
}

type submitProcess struct {
	*scriptProcess
	done chan error
}

func startSubmitProcess(t *testing.T, root string, order orderEstimate, at time.Time, dir, gate string, start io.Reader) *submitProcess {
	t.Helper()
	child := newScriptProcess(t, root, at, "submit", order.ID)
	child.command.Env = append(os.Environ(), submitProcessDir+"="+dir, submitProcessGate+"="+gate)
	child.command.Stdin = start
	return startSubmitChild(t, child)
}

func startSubmitChild(t *testing.T, child *scriptProcess) *submitProcess {
	t.Helper()
	requireOK(t, child.command.Start())
	t.Cleanup(func() { _ = child.command.Process.Kill() })
	p := &submitProcess{child, make(chan error, 1)}
	go func() { p.done <- p.command.Wait() }()
	return p
}

func (p *submitProcess) output(t *testing.T, err error) commandResult {
	t.Helper()
	if err != nil && p.command.ProcessState.ExitCode() < 0 {
		t.Fatalf("submit child did not exit normally: %v (%s)", err, p.stderr.Bytes())
	}
	if bytes.Contains(p.stdout.Bytes(), []byte(submitFixtureKey)) || bytes.Contains(p.stderr.Bytes(), []byte(submitFixtureKey)) {
		t.Error("provider key appeared in submit process output")
	}
	return decodeCommand(t, p.command.ProcessState.ExitCode(), p.stdout.Bytes(), p.stderr.Bytes())
}

func (p *submitProcess) await(t *testing.T) commandResult {
	t.Helper()
	return p.output(t, p.awaitExit(t, 10*time.Second))
}

func (p *submitProcess) awaitExit(t *testing.T, timeout time.Duration) error {
	t.Helper()
	select {
	case err := <-p.done:
		return err
	case <-time.After(timeout):
		t.Fatalf("submit child did not exit within %s", timeout)
		return nil
	}
}

func (p *submitProcess) awaitRequest(t *testing.T, dir string) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	stop := time.NewTimer(10 * time.Second)
	defer stop.Stop()
	for {
		files, err := os.ReadDir(dir)
		requireOK(t, err)
		if len(files) > 0 {
			return
		}
		select {
		case err := <-p.done:
			t.Fatalf("submit child exited before sending: %s", p.output(t, err).body)
		case <-ticker.C:
		case <-stop.C:
			t.Fatal("submit child did not send a request")
		}
	}
}

func submittedProcessBodies(t *testing.T, dir string) [][]byte {
	t.Helper()
	files, err := os.ReadDir(dir)
	requireOK(t, err)
	var bodies [][]byte
	for _, file := range files {
		body, err := os.ReadFile(filepath.Join(dir, file.Name()))
		requireOK(t, err)
		bodies = append(bodies, body)
	}
	return bodies
}

func Test_CUE_593_TwoProcessesCanSpendOnlyOneRemainingHold(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, `project.scene("07").effect("crack", description="A branch cracking underfoot", id="crack", duration_ms=400)`, "Write a second effect at the same price")
	first := createOrder(t, root, previewTime, bellRequests, "Competing bell")
	second := createOrder(t, root, previewTime, `[r for r in `+keeperRequests+` if r.job == "crack"]`, "Competing branch")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, first, 1000)
	authorizeSubmit(t, root, second, 1000)
	setOrderBudget(t, root, previewTime, 1000)
	traffic := t.TempDir()
	reader, writer, err := os.Pipe()
	requireOK(t, err)
	defer reader.Close()
	defer writer.Close()
	p := startSubmitProcess(t, root, first, previewTime, traffic, "", reader)
	q := startSubmitProcess(t, root, second, previewTime, traffic, "", reader)
	requireOK(t, writer.Close())
	results := []commandResult{p.await(t), q.await(t)}
	winners := 0
	for i, order := range []orderEstimate{first, second} {
		if results[i].status == 0 {
			winners++
			assertSubmitState(t, results[i], order.Parts[0], "recorded")
		} else {
			assertSubmitRefusal(t, results[i], order.Parts[0], "budget|available|fund")
		}
	}
	if bodies := submittedProcessBodies(t, traffic); winners != 1 || len(bodies) != 1 {
		t.Errorf("one hold must admit one winner and one request, got %d winners and %d requests", winners, len(bodies))
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 1000, 0, 1000, 0, 0)
}

func Test_CUE_594_InterruptedProcessLeavesPendingThenUncertainWithoutResending(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "Interrupted effect")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 1000)
	traffic := t.TempDir()
	child := startSubmitProcess(t, root, order, previewTime, traffic, filepath.Join(t.TempDir(), "never-release"), nil)
	child.awaitRequest(t, traffic)
	requireOK(t, child.command.Process.Kill())
	select {
	case err := <-child.done:
		if err == nil {
			t.Fatal("interrupted child returned normally")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("interrupted child did not exit")
	}
	for _, test := range []struct {
		after time.Duration
		state string
	}{{time.Minute, "pending"}, {2 * time.Minute, "uncertain"}, {orderExpiry, "uncertain"}} {
		at := previewTime.Add(test.after)
		result := startSubmitProcess(t, root, order, at, traffic, "", nil).await(t)
		orderSubmittedParts(t, result, false)
		part := assertSubmitState(t, result, order.Parts[0], test.state)
		if part.Charge != nil || part.Take != "" {
			t.Errorf("part whose sender stopped acquired a charge or a take: %+v", part)
		}
		assertOrderBudget(t, readOrderBudget(t, root, at), 10000, 0, 1000, 9000, 0)
	}
	if n := len(submittedProcessBodies(t, traffic)); n != 1 {
		t.Errorf("the interrupted request was sent %d times, want once", n)
	}
}

const submitHoldCheckpointExit = 42

type submitHoldCheckpoint struct {
	t    *testing.T
	root string
}

func (p submitHoldCheckpoint) Write(data []byte) (int, error) {
	n, err := os.Stderr.Write(data)
	if err == nil && len(bytes.TrimSpace(data)) > 0 {
		budget := successJSON[orderBudget](p.t, callInNewProcess(p.t, p.root, previewTime, "budget"))
		if budget.Held != nil && *budget.Held > 0 {
			// Exit inside the progress write so submit cannot proceed or run deferred cleanup.
			os.Exit(submitHoldCheckpointExit)
		}
	}
	return n, err
}

func Test_CUE_594_StoredHoldPreventsRetryEvenBeforeTransport(t *testing.T) {
	const rootEnv = "CUE_EVAL_SUBMIT_HOLD_ROOT"
	const orderEnv = "CUE_EVAL_SUBMIT_HOLD_ORDER"
	const transportEntry = "submit entered the transport before its durable hold progress"
	if root := os.Getenv(rootEnv); root != "" {
		checkpoint := submitHoldCheckpoint{t: t, root: root}
		result := submitWith(t, root, orderEstimate{ID: os.Getenv(orderEnv)}, func() time.Time { return previewTime },
			submitEnvironment, checkpoint, func(*http.Request) (*http.Response, error) {
				fmt.Fprintln(os.Stderr, transportEntry)
				os.Exit(1)
				return nil, errors.New("unexpected offline provider call")
			})
		t.Fatalf("submit returned before reporting a durable hold: %s", result.body)
	}

	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "Interrupted before transport")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 1000)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)

	exe, err := os.Executable()
	requireOK(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, exe, "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), rootEnv+"="+root, orderEnv+"="+order.ID)
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != submitHoldCheckpointExit || bytes.Contains(output, []byte(transportEntry)) {
		t.Fatalf("submit process did not stop at a durable hold before transport: %v\n%s", err, output)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)

	for _, test := range []struct {
		after time.Duration
		state string
	}{{time.Minute, "pending"}, {2 * time.Minute, "uncertain"}, {orderExpiry, "uncertain"}} {
		at := previewTime.Add(test.after)
		result := submitAt(t, root, order, at, rejectSubmitTraffic(t))
		orderSubmittedParts(t, result, false)
		part := assertSubmitState(t, result, order.Parts[0], test.state)
		if part.Charge != nil || part.Take != "" {
			t.Errorf("part stopped before transport acquired a charge or a take: %+v", part)
		}
		assertOrderBudget(t, readOrderBudget(t, root, at), 10000, 0, 1000, 9000, 0)
	}
}

func Test_CUE_594_TwoSubmitProcessesSendEachPartOfOneOrderOnce(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Share one order across two processes")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 3000)
	traffic := t.TempDir()
	release := filepath.Join(t.TempDir(), "release")
	first := startSubmitProcess(t, root, order, previewTime, traffic, release, nil)
	first.awaitRequest(t, traffic)
	second := startSubmitProcess(t, root, order, previewTime, traffic, "", nil)
	racing := second.await(t)
	orderSubmittedParts(t, racing, false)
	requireOK(t, os.WriteFile(release, nil, 0o600))
	first.await(t)
	after := startSubmitProcess(t, root, order, previewTime, traffic, "", nil).await(t)
	orderSubmittedParts(t, after, true)
	for _, part := range order.Parts {
		assertSubmitState(t, after, part, "recorded")
	}
	bodies := submittedProcessBodies(t, traffic)
	for _, phrase := range []string{"copper bell", "wooden floor"} {
		count := 0
		for _, body := range bodies {
			if bytes.Contains(body, []byte(phrase)) {
				count++
			}
		}
		if count != 1 {
			t.Errorf("request containing %q sent %d times, want one", phrase, count)
		}
	}
	if len(bodies) != 2 {
		t.Errorf("shared order sent %d requests, want two", len(bodies))
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 3000, 7000, 0)
}

func Test_CUE_599_IdenticalRequestsInTwoProcessesTakeOnlyOneHold(t *testing.T) {
	root := pricedOrderProject(t)
	orders := []orderEstimate{
		createOrder(t, root, previewTime, bellRequests, "First request for one bell"),
		createOrder(t, root, previewTime, bellRequests, "Same request, separate order"),
	}
	setOrderBudget(t, root, previewTime, 10000)
	for _, order := range orders {
		authorizeSubmit(t, root, order, 1000)
	}
	traffic := t.TempDir()
	release := filepath.Join(t.TempDir(), "release")
	reader, writer, err := os.Pipe()
	requireOK(t, err)
	defer reader.Close()
	defer writer.Close()
	first := startSubmitProcess(t, root, orders[0], previewTime, traffic, release, reader)
	second := startSubmitProcess(t, root, orders[1], previewTime, traffic, release, reader)
	requireOK(t, writer.Close())
	var refused, retained *submitProcess
	var blocked, purchased int
	var duplicate commandResult
	select {
	case err := <-first.done:
		refused, retained, blocked, purchased = first, second, 0, 1
		duplicate = refused.output(t, err)
	case err := <-second.done:
		refused, retained, blocked, purchased = second, first, 1, 0
		duplicate = refused.output(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("one submit process must return while the matching request is still in flight")
	}
	part, raw := submitResultPart(t, duplicate, orders[blocked].Parts[0])
	if duplicate.status == 0 || part.Take != "" || !bytes.Contains(raw, []byte(orders[purchased].Parts[0].reference())) {
		t.Errorf("same request should name its pending part %s: %s", orders[purchased].Parts[0].reference(), duplicate.body)
	}
	retained.awaitRequest(t, traffic)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)
	requireOK(t, os.WriteFile(release, nil, 0o600))
	recorded := retained.await(t)
	orderSubmittedParts(t, recorded, true)
	assertSubmitState(t, recorded, orders[purchased].Parts[0], "recorded")
	reused := startSubmitProcess(t, root, orders[blocked], previewTime, traffic, "", nil).await(t)
	orderSubmittedParts(t, reused, true)
	assertSubmitState(t, reused, orders[blocked].Parts[0], "reused")
	if n := len(submittedProcessBodies(t, traffic)); n != 1 {
		t.Errorf("two orders for the same request sent %d copies, want one", n)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 1000, 9000, 0)
}
