package evals_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func copyProject(t *testing.T, root, target string) projectIdentity {
	t.Helper()
	result := runCommand(t, "init", target, "--from", root)
	return successJSON[projectIdentity](t, result)
}

func Test_CUE_651_CopyCanMoveAndEvolveIndependently(t *testing.T) {
	root, input := performanceEditProject(t)
	audio, err := os.ReadFile(input)
	requireOK(t, err)
	requireOK(t, os.Remove(input))
	original := callScript(t, root, "", previewTime, "", "eval", "project.title")
	want := takeStereo(t, root, "keeper")
	target := filepath.Join(t.TempDir(), "working copy")
	id := copyProject(t, root, target)
	if id.Project == "" || id.Project == original.Project || id.Revision == "" {
		t.Errorf("copy must have its own project identity and revision, got %+v from %+v", id, original.projectIdentity)
	}

	commitIntake(t, target, `project.brief.update(title="A copy with a different title")`, "Change only the copy")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.title"), evalValue[json.RawMessage](t, original))
	commitIntake(t, root, `project.brief.update(title="A new title for the original")`, "Change only the original")
	if title := evalAt[string](t, target, previewTime, "project.title"); title != "A copy with a different title" {
		t.Errorf("editing the original changed the copy title to %q", title)
	}

	// Corrupt the original's retained bytes in place to detect shared files.
	damageDeliveryOriginals(t, findRetainedAudio(t, root, audio), false)
	requireOK(t, os.Rename(root, filepath.Join(t.TempDir(), "moved original")))
	moved := filepath.Join(t.TempDir(), "moved working copy")
	requireOK(t, os.Rename(target, moved))
	listeningCache(t)
	opened := callInNewProcess(t, moved, previewTime, "eval", "project.title")
	if title := evalValue[string](t, opened); title != "A copy with a different title" || opened.Project != id.Project {
		t.Errorf("moved copy did not reopen as %q with its committed title: %s", id.Project, opened.body)
	}
	assertSamples(t, takeStereo(t, moved, "keeper").PCM, want.PCM)
}

type copyProduction struct {
	root     string
	paid     submittedPart
	render   string
	evidence listeningWAV
	heard    heardReport
	edit     listeningWAV
	rendered listeningWAV
}

func newCopyProduction(t *testing.T) copyProduction {
	t.Helper()
	listeningCache(t)
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 15000)
	_, paid := submitChargeFixture(t, root, performanceRequests, "copy-performance-receipt", "recorded", 460)
	requireRecordingMatch(t, plannedReuseJob(t, root, "07", "performance"), paid.Take, "recorded", "matched")
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(5, 65).gain(-3))`, "Keep a shorter and softer edit")
	commitIntake(t, root, stageDecision(paid.Take, "note", "Keep the delivered reading"), "Record the reading decision")
	page := listenAt(t, root, previewTime, paid.Take, "--start", "4", "--end", "11")
	_, heard := attestHeard(t, root, previewTime, page.Audio.ID, "Heard the retained recording")
	fileIssue(t, root, "entrance", editExpression+".audio", 10, 20, "")
	evidence := scriptEditWAV(t, root, issueExpr("entrance")+".audio")
	commitScriptAssets(t, root, stageScriptAsset("recipe", "copy-cue", recipeScript("Read the opening line.", "{}",
		"report("+authoringScene+".script.text)")))
	render := programRenderRef(t, renderProgram(t, root))
	return copyProduction{root: root, paid: paid, render: render, evidence: evidence, heard: heard,
		edit: currentEditWAV(t, root), rendered: playbackWAV(t, listenAt(t, root, previewTime, render, "--stereo").Audio)}
}

func Test_CUE_652_CopyPreservesCommittedProductionAndReceipts(t *testing.T) {
	source := newCopyProduction(t)
	const productionState = `{"script": project.scene("07").script.text, "edit": project.scene("07").edit.audio.time_map,
"decisions": project.decisions, "issues": project.issues, "renders": project.renders}`
	want := evalAt[json.RawMessage](t, source.root, previewTime, productionState)
	recipe := decodePreview(t, runProjectRecipe(t, source.root, "copy-cue"))
	if len(recipe.Reports) != 1 || !strings.Contains(string(recipe.Reports[0]), "The lantern is moving.") {
		t.Fatalf("committed recipe should read the opening line: %+v", recipe)
	}
	target := filepath.Join(t.TempDir(), "copy")
	copyProject(t, source.root, target)
	requireOK(t, os.RemoveAll(source.root))
	listeningCache(t)

	assertEqualJSON(t, evalAt[json.RawMessage](t, target, previewTime, productionState), want)
	assertEqualJSON(t, decodePreview(t, runProjectRecipe(t, target, "copy-cue")).Reports[0], recipe.Reports[0])
	checkProviderTake(t, target, source.paid, fixtureSpeech(t))
	requireRecordingMatch(t, plannedReuseJob(t, target, "07", "performance"), source.paid.Take, "recorded", "matched")
	found := false
	for _, report := range reportsAt(t, target, previewTime) {
		if report.Note == source.heard.Note && report.Digest == source.heard.Digest &&
			report.Actor == source.heard.Actor && report.span() == source.heard.span() {
			found = true
		}
	}
	if !found {
		t.Errorf("copy lost the exact heard report: %+v", reportsAt(t, target, previewTime))
	}
	assertSamples(t, scriptEditWAV(t, target, issueExpr("entrance")+".audio").PCM, source.evidence.PCM)
	assertSamples(t, currentEditWAV(t, target).PCM, source.edit.PCM)
	assertSamples(t, playbackWAV(t, listenAt(t, target, previewTime, source.render, "--stereo").Audio).PCM, source.rendered.PCM)
}

func Test_CUE_652_CopyRejectsMissingOrDamagedRequiredMedia(t *testing.T) {
	for _, missing := range []bool{true, false} {
		t.Run(fmt.Sprintf("missing=%t", missing), func(t *testing.T) {
			root, input := performanceEditProject(t)
			audio, err := os.ReadFile(input)
			requireOK(t, err)
			damageDeliveryOriginals(t, findRetainedAudio(t, root, audio), missing)
			parent := t.TempDir()
			target := filepath.Join(parent, "copy")
			before := snapshotTree(t, parent)
			result := runCommand(t, "init", target, "--from", root)
			scriptFailure(t, result, "")
			if !hasGuidance(result.body, regexp.MustCompile(`\btake:keeper\b`)) {
				t.Errorf("copy refusal must name the take using the file: %s", result.body)
			}
			assertTree(t, parent, before)
		})
	}
}

type copySpending struct {
	root             string
	paid, held, open orderEstimate
	recording        submittedPart
	pending          savedChange
	pendingGrant     orderGrant
}

func unsettledCopySpending(t *testing.T) copySpending {
	t.Helper()
	root := pricedOrderProject(t)
	const limit = 15000
	setOrderBudget(t, root, previewTime, limit)
	paid, part := submitChargeFixture(t, root, performanceRequests, "", "recorded", 460)
	successJSON[json.RawMessage](t, attestCharge(t, root, part.reference(), 320, "Record the provider invoice"))
	held, _ := submitChargeFixture(t, root, bellRequests, "copy-open-bill", "uncertain", 1000)
	open := createOrder(t, root, previewTime, `[r for r in `+keeperRequests+` if r.job == "steps"]`, "An authorized order that has never sent")
	authorizeSubmit(t, root, open, 2000)
	grant := viewOrder(t, root, previewTime, open.ID).Grant
	if grant == nil || grant.ID == "" {
		t.Fatal("source order must have a usable grant")
	}
	pending := saveRecordingScript(t, root, "", `project.brief.update(title="Unapplied spending fixture proposal")`)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), limit, 320, 1000, limit-1320, 0)
	return copySpending{root: root, paid: paid, held: held, open: open, recording: part, pending: pending, pendingGrant: *grant}
}

func Test_CUE_653_CopyLeavesPriorSpendingAndPendingChangesWithOriginal(t *testing.T) {
	f := unsettledCopySpending(t)
	target := filepath.Join(t.TempDir(), "copy")
	result := runCommand(t, "init", target, "--from", f.root)
	successJSON[projectIdentity](t, result)
	for _, subject := range []string{f.held.ID, f.open.ID, f.pending.ID} {
		if !hasGuidance(result.body, regexp.MustCompile(regexp.QuoteMeta(subject))) {
			t.Errorf("copy result must say unsettled %s stays with the original: %s", subject, result.body)
		}
	}
	left := successJSON[struct {
		LeftWithOriginal struct {
			Orders  []string `json:"orders"`
			Parts   []string `json:"parts"`
			Changes []string `json:"changes"`
		} `json:"left_with_original"`
	}](t, result).LeftWithOriginal
	for _, order := range []string{f.held.ID, f.open.ID} {
		if !slices.Contains(left.Orders, order) {
			t.Errorf("the result must list order %q as left with the original: %s", order, result.body)
		}
	}
	if part := f.held.Parts[0].reference(); part == "" || !slices.Contains(left.Parts, part) {
		t.Errorf("the result must list unsettled part %q as left with the original: %s", part, result.body)
	}
	if !slices.Contains(left.Changes, f.pending.ID) {
		t.Errorf("the result must list unapplied change %q as left with the original: %s", f.pending.ID, result.body)
	}
	assertOrderBudget(t, readOrderBudget(t, target, previewTime), 0, 0, 0, 0, 0)
	for _, order := range []orderEstimate{f.open, f.held} {
		scriptFailure(t, submitAt(t, target, order, previewTime, rejectSubmitTraffic(t)), "ORDER_NOT_FOUND")
		scriptFailure(t, authorOrderGrant(t, target, previewTime, order.ID, 2000, "Try to reuse an original order"), "ORDER_NOT_FOUND")
	}
	scriptFailure(t, applyAt(t, target, previewTime, f.pending.ID, "Try to apply the original proposal"), "CHANGE_NOT_FOUND")
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 15000, 320, 1000, 13680, 0)
	receiptOf(t, applyAt(t, f.root, previewTime, f.pending.ID, "Apply the pending proposal to the original"))
}

func Test_CUE_653_CopyRefusesAnyExistingDestination(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	for _, populated := range []bool{false, true} {
		target := t.TempDir()
		if populated {
			writeScriptInput(t, target, "keep.txt", []byte("caller-owned"))
		}
		before := snapshotTree(t, target)
		scriptFailure(t, runCommand(t, "init", target, "--from", root), "PROJECT_EXISTS")
		assertTree(t, target, before)
	}
}

func Test_CUE_660_BackupKeepsMoneyAndRecordingsButNeedsNewOrderAndGrant(t *testing.T) {
	f := unsettledCopySpending(t)
	identity := runCommand(t, "--project", f.root, "next").projectIdentity
	target := filepath.Join(t.TempDir(), "backup")
	result := runCommand(t, "--project", f.root, "storage", "--backup", target)
	successJSON[json.RawMessage](t, result)
	movedOriginal := filepath.Join(t.TempDir(), "moved original")
	requireOK(t, os.Rename(f.root, movedOriginal))
	f.root = movedOriginal
	checkProviderTake(t, target, f.recording, fixtureSpeech(t))
	assertIntake(t, runCommand(t, "--project", target, "next"), identity)
	assertOrderBudget(t, readOrderBudget(t, target, previewTime), 15000, 320, 1000, 13680, 0)
	for _, order := range []orderEstimate{f.paid, f.held, f.open} {
		got := viewOrder(t, target, previewTime, order.ID)
		want := viewOrder(t, f.root, previewTime, order.ID)
		got.Grant, want.Grant = nil, nil // Historical grants may be displayed after being disabled.
		assertEqualJSON(t, marshalCopyEval(t, got), marshalCopyEval(t, want))
	}
	scriptFailure(t, submitAt(t, target, f.open, previewTime, rejectSubmitTraffic(t)), "")
	authorOrderGrant(t, target, previewTime, f.open.ID, 2000, "Try to authorize an inherited order")
	scriptFailure(t, submitAt(t, target, f.open, previewTime, rejectSubmitTraffic(t)), "")
	fresh := createOrder(t, target, previewTime, `[r for r in `+keeperRequests+` if r.job == "steps"]`, "Authorize the request in this copy")
	if fresh.ID == f.open.ID {
		t.Error("backup reused the inherited order identity")
	}
	scriptFailure(t, submitAt(t, target, fresh, previewTime, rejectSubmitTraffic(t)), "")
	authorizeSubmit(t, target, fresh, 2000)
	audio := fixtureSpeech(t)
	sends := 0
	bought := submitAt(t, target, fresh, previewTime, func(req *http.Request) (*http.Response, error) {
		sends++
		return checkedSpeech(t, http.StatusOK, "audio/mpeg", audio)(req)
	})
	orderSubmittedParts(t, bought, true)
	assertSubmitState(t, bought, fresh.Parts[0], "recorded")
	if sends != 1 {
		t.Errorf("new order with a new grant must send exactly once, sent %d", sends)
	}
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 15000, 320, 1000, 13680, 0)
	if original := viewOrder(t, f.root, previewTime, f.open.ID); original.Grant == nil || original.Grant.ID != f.pendingGrant.ID {
		t.Errorf("making a backup changed the original grant: %+v", original)
	}
}

func marshalCopyEval(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	requireOK(t, err)
	return raw
}

func Test_CUE_660_BackupRefusesExistingDestinationAndDamagedOriginal(t *testing.T) {
	root, loose := performanceEditProject(t)
	for _, populated := range []bool{false, true} {
		existing := t.TempDir()
		if populated {
			writeScriptInput(t, existing, "keep.txt", []byte("existing backup destination"))
		}
		before := snapshotTree(t, existing)
		scriptFailure(t, runCommand(t, "--project", root, "storage", "--backup", existing), "")
		assertTree(t, existing, before)
	}

	parent := t.TempDir()
	target := filepath.Join(parent, "interrupted")
	data, err := os.ReadFile(loose)
	requireOK(t, err)
	damageDeliveryOriginals(t, findRetainedAudio(t, root, data), false)
	failure := runCommand(t, "--project", root, "storage", "--backup", target)
	scriptFailure(t, failure, "")
	if !hasGuidance(failure.body, regexp.MustCompile(`\btake:keeper\b`)) {
		t.Errorf("backup failure must identify the damaged recording: %s", failure.body)
	}
	assertNoBackupPublished(t, parent, target)
}

func Test_CUE_660_KilledBackupNeverPublishesAnOpenableProject(t *testing.T) {
	root, _ := performanceEditProject(t)
	// A sparse caller file makes copying observable without staging large audio
	// through the script interface or checking in an output fixture.
	source, err := os.Create(filepath.Join(root, ".cue", "copy-interruption.dat"))
	requireOK(t, err)
	_, err = source.WriteAt([]byte{1}, (128<<20)-1)
	requireOK(t, err)
	requireOK(t, source.Close())
	parent := t.TempDir()
	target := filepath.Join(parent, "backup")
	child := newScriptProcess(t, root, previewTime, "storage", "--backup", target)
	child.command.Env = append(child.command.Environ(), "TMPDIR="+parent)
	requireOK(t, child.command.Start())
	finished := make(chan struct{})
	var waitError error
	go func() {
		waitError = child.command.Wait()
		close(finished)
	}()
	t.Cleanup(func() {
		_ = child.command.Process.Kill()
		<-finished
	})
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		entries, err := os.ReadDir(parent)
		requireOK(t, err)
		if len(entries) > 0 {
			requireOK(t, child.command.Process.Kill())
			<-finished
			if waitError == nil || child.command.ProcessState.ExitCode() >= 0 {
				t.Fatalf("backup exited before interruption: %v, %s", waitError, child.stdout.Bytes())
			}
			break
		}
		select {
		case <-finished:
			t.Fatalf("backup exited before making any copy: %v, %s", waitError, child.stdout.Bytes())
		case <-deadline.C:
			t.Fatal("backup never began writing")
		case <-ticker.C:
		}
	}
	assertNoBackupPublished(t, parent, target)
}

func assertNoBackupPublished(t *testing.T, parent, target string) {
	t.Helper()
	assertNoProject(t, "--project", target, "next")
	entries, err := os.ReadDir(parent)
	requireOK(t, err)
	for _, entry := range entries {
		path := filepath.Join(parent, entry.Name())
		if entry.IsDir() && runCommand(t, "--project", path, "next").status == 0 {
			t.Errorf("incomplete backup left an openable project at %s", path)
		}
	}
}

func Test_CUE_660_BackupHelpExplainsSharedSpendingIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	help := runCommand(t, "help", "storage")
	successJSON[json.RawMessage](t, help)
	for _, pattern := range []string{`(?i)\b(?:same|share[sd]?)\b[^.]*\bidentity\b`, `(?i)\bonly one\b[^.]*\b(?:buy|buying|order|ordering|spend|spending)\b`} {
		if !hasGuidance(help.body, regexp.MustCompile(pattern)) {
			t.Errorf("storage help must explain the shared identity and spending risk: %s", help.body)
		}
	}
}
