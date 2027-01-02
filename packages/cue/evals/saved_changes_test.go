package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const processFlag = "--cue-script-process="

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		if os.Args[1] == mcpProcessFlag {
			os.Exit(runMCPProcess())
		}
		if clock, child := strings.CutPrefix(os.Args[1], processFlag); child {
			os.Exit(runScriptProcess(clock, os.Args[2:]))
		}
	}
	os.Exit(m.Run())
}

func runScriptProcess(clock string, args []string) int {
	ms, err := strconv.ParseInt(clock, 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	// Read script input and let simultaneous callers wait for a shared pipe to close.
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		if response := recoverySyncRead(req); response != nil {
			return response, nil
		}
		fmt.Fprintf(os.Stderr, "unexpected provider request: %s\n", req.URL.Redacted())
		return nil, errors.New("offline script process")
	})
	getenv := scriptEnvironment("")
	if traffic := os.Getenv(submitProcessDir); traffic != "" {
		transport = processSubmitTransport(traffic, os.Getenv(submitProcessGate))
		getenv = submitEnvironment
	}
	if traffic := os.Getenv(drainProcessTraffic); traffic != "" {
		transport = drainProcessTransport(traffic, os.Getenv(drainProcessFalStatus))
		getenv = drainProcessEnvironment
	}
	var progress io.Writer = os.Stderr
	if os.Getenv("CUE_EVAL_AUDIO_STATS") == "1" {
		base := getenv
		getenv = func(key string) string {
			if key == "CUE_AUDIO_STATS" {
				return "1"
			}
			return base(key)
		}
	}
	if checkpoint := os.Getenv("CUE_EVAL_PROGRESS_CHECKPOINT"); checkpoint != "" && len(args) >= 3 && args[0] == "--project" {
		gate, err := newDeliveryCheckpoint(args[1], checkpoint)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		progress = gate
	}
	return cue.RunWith(args, bytes.NewReader(input), os.Stdout, progress, getenv,
		func() time.Time { return time.UnixMilli(ms) }, transport)
}

type scriptProcess struct {
	command *exec.Cmd
	stdout  bytes.Buffer
	stderr  bytes.Buffer
}

func newScriptProcess(t *testing.T, root string, now time.Time, args ...string) *scriptProcess {
	t.Helper()
	exe, err := os.Executable()
	requireOK(t, err)
	argv := []string{processFlag + strconv.FormatInt(now.UnixMilli(), 10)}
	if root != "" {
		argv = append(argv, "--project", root)
	}
	argv = append(argv, args...)
	process := &scriptProcess{command: exec.CommandContext(t.Context(), exe, argv...)}
	process.command.Stdout = &process.stdout
	process.command.Stderr = &process.stderr
	return process
}

func (p *scriptProcess) result(t *testing.T) commandResult {
	t.Helper()
	var status int
	if err := p.command.Wait(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("Cue process did not exit normally: %v (%s)", err, p.stderr.Bytes())
		}
		status = exit.ExitCode()
	}
	if p.stderr.Len() != 0 {
		t.Errorf("unexpected stderr from Cue process: %s", p.stderr.Bytes())
	}
	return decodeCommand(t, status, p.stdout.Bytes(), p.stderr.Bytes())
}

func callInNewProcess(t *testing.T, root string, now time.Time, args ...string) commandResult {
	t.Helper()
	process := newScriptProcess(t, root, now, args...)
	requireOK(t, process.command.Start())
	return process.result(t)
}

func Test_CUE_389_ApplyPublishesOneSnapshot(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	originalTitle := evalAt[string](t, root, previewTime, "project.title")
	const title = "Selected title"
	const reason = "Publish the selected candidate"
	code := titleEdit(title) + "\nproject.candidate(\"Selected\")\n" + titleEdit("Alternate title")
	_, output := preview(t, root, previewTime, code)
	if len(output.Changes) != 2 {
		t.Fatalf("expected two alternatives, got %+v", output.Changes)
	}
	chosen, sibling := output.Changes[0].ID, output.Changes[1].ID
	expr := fmt.Sprintf(`{"title": project.title, "chosen": %s, "sibling": %s}`, changeExpr(chosen), changeExpr(sibling))
	sample := func() (commandResult, json.RawMessage) {
		t.Helper()
		result := callScript(t, root, "", previewTime, "", "eval", expr)
		value := evalValue[struct {
			Title   string
			Chosen  savedChange
			Sibling savedChange
		}](t, result)
		if len(value.Sibling.Receipt) != 0 && !bytes.Equal(value.Sibling.Receipt, []byte("null")) {
			t.Errorf("an unselected sibling has a receipt in snapshot %s", result.body)
		}
		if result.projectIdentity == initial {
			if value.Title != originalTitle || value.Chosen.State != "pending" || value.Sibling.State != "pending" ||
				(len(value.Chosen.Receipt) != 0 && !bytes.Equal(value.Chosen.Receipt, []byte("null"))) {
				t.Errorf("initial revision exposes part of an apply: %s", result.body)
			}
			return result, value.Chosen.Receipt
		}
		var receipt applyReceipt
		if len(value.Chosen.Receipt) != 0 {
			requireOK(t, json.Unmarshal(value.Chosen.Receipt, &receipt))
		}
		if result.Project != initial.Project || result.Revision == "" || value.Title != title ||
			value.Chosen.State != "applied" || value.Sibling.State != "retired" || strings.TrimSpace(receipt.Actor) == "" ||
			receipt.Reason != reason || receipt.PriorRevision != initial.Revision || receipt.Revision != result.Revision {
			t.Errorf("new revision exposes part of an apply: %s", result.body)
		}
		return result, value.Chosen.Receipt
	}

	if before, _ := sample(); before.projectIdentity != initial {
		t.Fatalf("preview changed the initial revision: %s", before.body)
	}
	readEnd, writeEnd, err := os.Pipe()
	requireOK(t, err)
	defer readEnd.Close()
	defer writeEnd.Close()
	process := newScriptProcess(t, root, previewTime, "apply", chosen, "--reason", reason)
	process.command.Stdin = readEnd
	requireOK(t, process.command.Start())
	observing, observerDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(observerDone)
		close(observing)
		for t.Context().Err() == nil {
			sample()
		}
	}()
	t.Cleanup(func() { <-observerDone })
	<-observing
	requireOK(t, writeEnd.Close())
	applied := process.result(t)
	_, appliedReceipt := receiptOf(t, applied)
	after, observedReceipt := sample()
	if after.projectIdentity == initial || after.projectIdentity != applied.projectIdentity {
		t.Fatalf("completed apply did not publish its new revision: %s", after.body)
	}
	assertEqualJSON(t, observedReceipt, appliedReceipt)
}

func Test_CUE_390_ConcurrentAndLaterAppliesReturnFirstReceipt(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	first := previewTitle(t, root, previewTime, "First committed title")
	const reasonA, reasonB = "Process A selected it", "Process B selected it"
	readEnd, writeEnd, err := os.Pipe()
	requireOK(t, err)
	defer readEnd.Close()
	defer writeEnd.Close()
	left := newScriptProcess(t, root, previewTime, "apply", first.ID, "--reason", reasonA)
	right := newScriptProcess(t, root, previewTime, "apply", first.ID, "--reason", reasonB)
	left.command.Stdin, right.command.Stdin = readEnd, readEnd
	requireOK(t, left.command.Start())
	requireOK(t, right.command.Start())
	requireOK(t, writeEnd.Close())

	firstResult := left.result(t)
	receipt, firstJSON := receiptOf(t, firstResult)
	_, secondJSON := receiptOf(t, right.result(t))
	assertEqualJSON(t, secondJSON, firstJSON)
	if (receipt.Reason != reasonA && receipt.Reason != reasonB) || receipt.PriorRevision != initial.Revision ||
		receipt.Revision == initial.Revision || receipt.Revision == "" {
		t.Errorf("both processes must see one winning receipt from the initial revision, got %s", firstJSON)
	}
	evalTitle(t, root, previewTime, "First committed title", firstResult.projectIdentity)

	later := previewTitle(t, root, previewTime.Add(time.Second), "Later work")
	laterResult := applyAt(t, root, previewTime.Add(time.Second), later.ID, "Commit later work")
	laterReceipt, _ := receiptOf(t, laterResult)
	if laterReceipt.PriorRevision != receipt.Revision || laterReceipt.Revision == receipt.Revision {
		t.Errorf("later work must build on the single earlier commit, got %s", laterResult.body)
	}
	repeated := applyAt(t, root, previewTime.Add(8*24*time.Hour), first.ID, "Different retry reason")
	_, retryJSON := receiptOf(t, repeated)
	assertEqualJSON(t, retryJSON, firstJSON)
	evalTitle(t, root, previewTime, "Later work", laterResult.projectIdentity)
}

func Test_CUE_393_CollectionReadDetectsNewMembershipWithoutContentCommit(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	previewTitle(t, root, previewTime, "An existing change")
	code := "report(project.changes)\n" + titleEdit("Based on the change list")
	_, saved := preview(t, root, previewTime.Add(time.Second), code)
	dependent := onlyChange(t, saved)
	previewTitle(t, root, previewTime.Add(2*time.Second), "A new collection member")
	result := applyAt(t, root, previewTime.Add(3*time.Second), dependent.ID, "Use the earlier collection")
	diagnostic := scriptFailure(t, result, "STALE_CHANGE")
	changed, err := json.Marshal(diagnostic.Changed)
	requireOK(t, err)
	if !hasGuidance(changed, commandMention("changes")) {
		t.Errorf("expected stale result to identify the saved changes collection, got %s", result.body)
	}
	assertIntake(t, runCommand(t, "--project", root, "next"), initial)

	// The change created by a run must not invalidate that run's own read.
	_, latest := preview(t, root, previewTime.Add(4*time.Second), code)
	own := onlyChange(t, latest)
	applied := applyAt(t, root, previewTime.Add(5*time.Second), own.ID, "Apply against the unchanged collection")
	receiptOf(t, applied)
	evalTitle(t, root, previewTime, "Based on the change list", applied.projectIdentity)
}

func Test_CUE_394_ApplyRefusesRetiredExpiredUnknownForeignAndBlankReason(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	other := t.TempDir()
	otherInitial := initProject(t, other)
	code := titleEdit("Choice one") + "\nproject.candidate(\"one\")\n" + titleEdit("Choice two")
	_, output := preview(t, root, previewTime, code)
	if len(output.Changes) != 2 {
		t.Fatalf("expected a candidate and a final change, got %+v", output.Changes)
	}
	first, sibling := output.Changes[0].ID, output.Changes[1].ID
	foreign := previewTitle(t, other, previewTime, "Other project")
	scriptFailure(t, applyAt(t, root, previewTime, first, " \t\n"), "REASON_REQUIRED")
	scriptFailure(t, callScript(t, root, "", previewTime, "", "apply", first), "REASON_REQUIRED")
	scriptFailure(t, applyAt(t, root, previewTime, "no-such-change", "Try an unknown change"), "CHANGE_NOT_FOUND")
	scriptFailure(t, applyAt(t, root, previewTime, foreign.ID, "Try a foreign change"), "CHANGE_NOT_FOUND")
	scriptFailure(t, applyAt(t, other, previewTime, first, "Try a foreign change"), "CHANGE_NOT_FOUND")
	assertIntake(t, runCommand(t, "--project", root, "next"), initial)
	assertIntake(t, runCommand(t, "--project", other, "next"), otherInitial)
	applied := applyAt(t, root, previewTime, first, "Select the first candidate")
	receiptOf(t, applied)
	scriptFailure(t, applyAt(t, root, previewTime, sibling, "Try its sibling"), "CHANGE_RETIRED")
	expired := previewTitle(t, root, previewTime, "Expired title")
	scriptFailure(t, applyAt(t, root, previewTime.Add(7*24*time.Hour+time.Millisecond), expired.ID, "Too late"), "CHANGE_EXPIRED")
	evalTitle(t, root, previewTime, "Choice one", applied.projectIdentity)
}

func Test_CUE_396_ChangeLookupSurvivesRestartAndRetainsLifecycle(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const life = 7 * 24 * time.Hour
	code := titleEdit("First version") + "\nproject.candidate(\"First label\")\n" + titleEdit("Second version")
	_, output := preview(t, root, previewTime, code)
	if len(output.Changes) != 2 {
		t.Fatalf("expected two saved alternatives, got %+v", output.Changes)
	}
	first, second := output.Changes[0], output.Changes[1]
	until := previewTime.Add(life)
	if first.ExpiresAt != until.UnixMilli() || second.ExpiresAt != first.ExpiresAt {
		t.Errorf("seven-day expiry must start at preview time, got %+v", output.Changes)
	}
	check := func(now time.Time, change savedChange, state string, receipt json.RawMessage) {
		t.Helper()
		result := callInNewProcess(t, root, now, "eval", changeExpr(change.ID))
		got := evalValue[savedChange](t, result)
		if got.Label != change.Label || got.State != state || !reflect.DeepEqual(got.Needs, change.Needs) {
			t.Errorf("lookup must retain label and needs with state %q, got %s", state, result.body)
		}
		assertEqualJSON(t, got.Impact, change.Impact)
		if receipt != nil {
			assertEqualJSON(t, got.Receipt, receipt)
		} else if len(got.Receipt) != 0 && !bytes.Equal(got.Receipt, []byte("null")) {
			t.Errorf("only applied changes have a receipt, got %s", result.body)
		}
	}
	late := until.Add(-time.Millisecond)
	check(late, first, "pending", nil)
	result := callInNewProcess(t, root, late, "apply", first.ID, "--reason", "Apply just before the deadline")
	_, receiptJSON := receiptOf(t, result)
	check(until.Add(time.Millisecond), first, "applied", receiptJSON)
	check(until.Add(time.Millisecond), second, "retired", nil)

	expiring := previewTitle(t, root, late, "Another pending edit")
	check(late, expiring, "pending", nil)
	after := late.Add(life + time.Millisecond)
	check(after, expiring, "expired", nil)
	scriptFailure(t, callInNewProcess(t, root, after, "apply", expiring.ID, "--reason", "Apply after expiry"), "CHANGE_EXPIRED")
	evalTitle(t, root, after, "First version", result.projectIdentity)
}

func Test_CUE_398_ChangeListIsDurableOldestFirstWithCurrentStates(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	code := titleEdit("First") + "\nproject.candidate(\"Chosen title\")\n" +
		titleEdit("Second") + "\nproject.candidate(\"Retired title\")"
	_, old := preview(t, root, previewTime, code)
	if len(old.Changes) != 2 {
		t.Fatalf("expected two labeled siblings, got %+v", old.Changes)
	}
	receiptOf(t, applyAt(t, root, previewTime, old.Changes[0].ID, "Keep the first title"))
	expired := previewTitle(t, root, previewTime.Add(time.Second), "Expires")
	now := previewTime.Add(8 * 24 * time.Hour)
	pending := previewTitle(t, root, now, "Still available")
	foreignRoot := t.TempDir()
	initProject(t, foreignRoot)
	previewTitle(t, foreignRoot, now, "Only in other project")

	result := callInNewProcess(t, root, now, "eval", "project.changes")
	got := evalValue[[]savedChange](t, result)
	want := []savedChange{old.Changes[0], old.Changes[1], expired, pending}
	states := []string{"applied", "retired", "expired", "pending"}
	if len(got) != len(want) {
		t.Fatalf("expected only this project's %d changes, got %s", len(want), result.body)
	}
	for i, change := range got {
		if change.ID != want[i].ID || change.Label != want[i].Label || change.State != states[i] ||
			change.ExpiresAt == 0 || change.ExpiresAt != want[i].ExpiresAt ||
			!reflect.DeepEqual(change.Needs, want[i].Needs) {
			t.Errorf("change list[%d] = %+v, want details of %+v with state %s", i, change, want[i], states[i])
		}
	}
}
