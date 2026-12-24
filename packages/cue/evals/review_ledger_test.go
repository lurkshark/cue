package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

type approvalStatus struct {
	Target   string   `json:"target"`
	Token    string   `json:"token"`
	State    string   `json:"state"`
	Blockers []string `json:"blockers"`
}

type decisionEvent struct {
	Target            string `json:"target"`
	Token             string `json:"token"`
	Action            string `json:"action"`
	Actor             string `json:"actor"`
	AttributionSource string `json:"attribution_source"`
	Reason            string `json:"reason"`
	SceneRevision     string `json:"scene_revision"`
}

func Test_CUE_054_DecisionTokensAreScopedToTargetAndLatestEvent(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	const script, voice = "script:01", "voice:dispatcher"
	approve := func(target approvalStatus) {
		t.Helper()
		assertLedgerSuccess(t, call(decideArgs(target, "approve", "producer", "Accepted at the rehearsal.")...), f.current)
	}

	initial := call("status")
	scriptRead := readApproval(t, f.current, initial, script, "pending")
	voiceRead := readApproval(t, f.current, initial, voice, "pending")
	otherReviewer := readApproval(t, f.current, call("status", "01"), script, "pending")
	if scriptRead.Token != otherReviewer.Token || scriptRead.Token == voiceRead.Token {
		t.Fatalf("two reads of %s must agree and %s needs its own token", script, voice)
	}
	wrongTarget := voiceRead
	wrongTarget.Token = scriptRead.Token
	assertStaleDecision(t, call(decideArgs(wrongTarget, "note", "agent", "A token from another target.")...), voice)
	assertDecisions(t, f.current, call("history"))

	approve(scriptRead)
	assertStaleDecision(t, call(decideArgs(otherReviewer, "revise", "producer", "Try another opening.")...), script)
	readApproval(t, f.current, call("status"), script, "approved")
	status := call("status")
	voiceAfterScript := readApproval(t, f.current, status, voice, "pending")
	readApproval(t, f.current, status, f.take.Ref, "pending")
	readApproval(t, f.current, status, f.take.Scene, "pending")
	if !reflect.DeepEqual(voiceAfterScript, voiceRead) {
		t.Fatalf("approving %s changed the still-pending voice: %+v", script, voiceAfterScript)
	}

	approve(voiceRead)
	assertStaleDecision(t, call(decideArgs(voiceAfterScript, "revise", "producer", "Try another delivery.")...), voice)
	first := readApproval(t, f.current, call("status"), voice, "approved")
	assertLedgerSuccess(t, call(decideArgs(first, "note", "agent", "Keep the softer delivery.")...), f.current)
	second := readApproval(t, f.current, call("status"), voice, "approved")
	if first.Token == second.Token {
		t.Fatal("a note must advance the decision token")
	}
	assertStaleDecision(t, call(decideArgs(first, "approve", "producer", "Confirm the old read.")...), voice)
	events := readDecisions(t, f.current, call("history"))
	if len(events) != 3 || events[0].Target != script || events[0].Action != "approve" ||
		events[1].Target != voice || events[1].Action != "approve" || events[2].Target != voice || events[2].Action != "note" {
		t.Fatalf("expected only the two approvals and the fresh note, got %+v", events)
	}
	assertDecisions(t, f.current, call("history", script), events[0])
	assertDecisions(t, f.current, call("history", voice), events[1:]...)
}

func Test_CUE_054_ConcurrentWritersConsumeTheSameTokenOnce(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	const target = "voice:dispatcher"
	token := readApproval(t, f.current, f.run(t, "status"), target, "pending")
	type outcome struct {
		status         int
		stdout, stderr bytes.Buffer
	}
	var outcomes [2]outcome
	reasons := []string{"Keep the pause", "Keep the emphasis"}
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for i, reason := range reasons {
		ready.Add(1)
		done.Go(func() {
			args := append([]string{"--project", f.root}, decideArgs(token, "note", "agent", reason)...)
			ready.Done()
			<-start
			outcome := &outcomes[i]
			outcome.status = cue.RunWith(args, strings.NewReader(""), &outcome.stdout, &outcome.stderr,
				playbackEnv(f.offline.cache), func() time.Time { return f.offline.now }, playbackOfflineTransport{})
		})
	}
	ready.Wait()
	close(start)
	done.Wait()

	winner := -1
	for i, outcome := range outcomes {
		result := decodePlaybackResult(t, outcome.status, outcome.stdout.Bytes(), outcome.stderr.Bytes())
		if result.status == 0 {
			if winner != -1 {
				t.Fatal("both concurrent decisions committed against the same token")
			}
			assertLedgerSuccess(t, result, f.current)
			winner = i
		} else {
			assertStaleDecision(t, result, token.Target)
		}
	}
	events := readDecisions(t, f.current, f.run(t, "history", target))
	if winner == -1 || len(events) != 1 || events[0].Reason != reasons[winner] || events[0].Token != token.Token {
		t.Fatalf("expected exactly one committed note from the successful caller, got %+v", events)
	}
}

func Test_CUE_054_ApprovalBlocksDraftsMissingComponentsAndDamagedAudio(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	call := func(args ...string) commandResult { return runRecordingCommand(t, args...) }
	const script, voice, scene = "script:01", "voice:dispatcher", "scene:01"
	tryBlocked := func(target, blocker string) {
		t.Helper()
		status := readApproval(t, current, call("status", "01"), target, "")
		if !regexp.MustCompile("(?i)" + blocker).MatchString(strings.Join(status.Blockers, " ")) {
			t.Errorf("%s must explain the blocker matching %q, got %v", target, blocker, status.Blockers)
		}
		history := readDecisions(t, current, call("history"))
		before := snapshotTree(t, root)
		result := call(decideArgs(status, "approve", "producer", "Approval while inputs are blocked.")...)
		assertLedgerRejection(t, result)
		assertDecisions(t, current, call("history"), history...)
		assertTree(t, root, before)
	}
	tryBlocked(script, `draft|dialogue|title|beat`)
	tryBlocked(scene, `draft|script|dialogue|title|beat`)

	current = writeBookScene(t, current, "01", readyScene(source))
	var performance, sound recordingView
	current, performance, _ = transcriptTake(t, current, "01", "reading", 1000, 5100)
	for _, target := range []string{script, voice, performance.Ref} {
		approveTarget(t, current, call, target)
	}
	tryBlocked(scene, `chime`) // The sound job still has no take.

	path := writeRecordingWAV(t, t.TempDir(), "bell.wav", 3100)
	current, sound = importRecording(t, current, path, "01", "chime", "bell")
	assertRecordingCheck(t, current, "01", currentRecording("performance", performance), currentRecording("chime", sound))
	tryBlocked(scene, `chime|take:bell`) // Both recordings are usable. The sound still needs its own approval.
	approveTarget(t, current, call, sound.Ref)

	original, err := os.ReadFile(path)
	requireOK(t, err)
	asset := storedRecording(t, root, original)
	info, err := os.Stat(asset)
	requireOK(t, err)
	mode := info.Mode().Perm()
	replace := func(data []byte) {
		t.Helper()
		requireOK(t, os.Chmod(asset, mode|0o200))
		requireOK(t, os.WriteFile(asset, data, mode))
		requireOK(t, os.Chmod(asset, mode))
	}
	replace(original[:len(original)-4])
	tryBlocked(sound.Ref, `damag|decod|corrupt|verif|intact|digest`)
	tryBlocked(scene, `chime|take:bell`)
	replace(original)

	approveTarget(t, current, call, scene)
	readApproval(t, current, call("status", "01"), scene, "approved")
}

func Test_CUE_054_DecideHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	help := runRecordingCommand(t, "help", "decide")
	assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "decide", "--help"))
	for _, result := range []commandResult{help, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\bdecide\s+<?TARGET>?\s+<?TOKEN>?\s+[\[{]?approve\|revise\|note\b.*--reason\s+<?TEXT>?\s+--actor\s+<?(?:ACTOR|agent)\b`)
	}
	assertTree(t, root, before)
}

func Test_CUE_055_ReportsAttributionAndResumesRevisionAfterReopen(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	f.current, _ = answerInterview(t, f.current, "editorial_policy", "consultative", "--reason", "The producer will choose revisions.")
	call := ledgerReopen(t, f)
	const script, voice = "script:01", "voice:dispatcher"

	// Playback and a complete heard report establish coverage without a decision.
	f.play(t, readReviewPage(t, f.current, f.take, call("review", f.take.Ref)))
	assertLedgerSuccess(t, call(heardReviewArgs(f.take.Ref, f.take.Digest, "Heard the full reading.", 0, f.take.DurationMS)...), f.current)
	assertDecisions(t, f.current, call("history"))
	readApproval(t, f.current, call("status", "01"), f.take.Ref, "pending")

	approve := readApproval(t, f.current, call("status"), script, "pending")
	const approvedReason = "The producer accepted this wording.\r\nKeep « crépuscule » as written."
	assertLedgerSuccess(t, call(decideArgs(approve, "approve", "producer", approvedReason)...), f.current)
	note := readApproval(t, f.current, call("status"), script, "approved")
	const noteReason = "The director will flag the long pause during rehearsal."
	assertLedgerSuccess(t, call(decideArgs(note, "note", "agent", noteReason)...), f.current)
	revise := readApproval(t, f.current, call("status", "01"), script, "approved")
	voiceNote := readApproval(t, f.current, call("status"), voice, "pending")
	const voiceReason = "Try the softer reading in a later audition."
	assertLedgerSuccess(t, call(decideArgs(voiceNote, "note", "agent", voiceReason)...), f.current)

	const revisionReason = "The producer wants the opening to identify the signal sooner."
	before := snapshotTree(t, f.root)
	for _, args := range [][]string{
		decideArgs(note, "revise", "producer", revisionReason),
		decideArgs(revise, "revise", "producer", " \t\n"),
		{"decide", script, revise.Token, "revise", "--actor", "producer"},
		decideArgs(revise, "approve", "human:producer", "Claim an authenticated human approval."),
	} {
		assertInterviewRejection(t, call(args...))
		assertTree(t, f.root, before)
	}
	if state := readApproval(t, f.current, call("status"), script, "approved"); !reflect.DeepEqual(state, revise) {
		t.Errorf("rejected decisions changed the current approval: %+v", state)
	}
	assertLedgerSuccess(t, call(decideArgs(revise, "revise", "producer", revisionReason)...), f.current)
	readApproval(t, f.current, call("status", "01"), script, "revision_requested")
	resume := call("next")
	assertLedgerSuccess(t, resume, f.current)
	assertWorkflowGuidance(t, resume.body, regexp.QuoteMeta(script))
	assertWorkflowGuidance(t, resume.body, `(?i)\brevis(?:e|ion)\w*\b|\brevision_requested\b`)

	events := readDecisions(t, f.current, call("history"))
	want := []decisionEvent{
		{Target: script, Token: approve.Token, Action: "approve", Actor: "producer", AttributionSource: "agent_reported", Reason: approvedReason},
		{Target: script, Token: note.Token, Action: "note", Actor: "agent", AttributionSource: "agent", Reason: noteReason},
		{Target: voice, Token: voiceNote.Token, Action: "note", Actor: "agent", AttributionSource: "agent", Reason: voiceReason},
		{Target: script, Token: revise.Token, Action: "revise", Actor: "producer", AttributionSource: "agent_reported", Reason: revisionReason},
	}
	// Scene revisions are checked against their corresponding documents in CUE-056.
	for i := range min(len(want), len(events)) {
		want[i].SceneRevision = events[i].SceneRevision
	}
	if !slices.Equal(events, want) {
		t.Fatalf("decision history after reopen = %+v, want %+v", events, want)
	}
	assertDecisions(t, f.current, call("history", script), want[0], want[1], want[3])
	assertDecisions(t, f.current, call("history", voice), want[2])
	var history struct{ Observations []reviewObservation }
	takeHistory := call("history", f.take.Ref)
	assertDecisions(t, f.current, takeHistory)
	requireOK(t, json.Unmarshal(takeHistory.body, &history))
	if len(history.Observations) != 1 || history.Observations[0].Digest != f.take.Digest ||
		history.Observations[0].Note != "Heard the full reading." {
		t.Errorf("take history lost the separate listening evidence: %s", takeHistory.body)
	}
}

func Test_CUE_056_ChangedLineRetiresOnlyDependentApprovalsAndKeepsHistory(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	const changedID, unchangedID = "01", "closing"
	original, closing := readyScene(source), readyScene(source)
	closing.Cues[1].Text = "I will keep the harbor light burning."
	current = writeBookScene(t, current, changedID, original)
	priorSceneRevision := current.Revision
	current = writeBookScene(t, current, unchangedID, closing)

	current, changed, pcm := transcriptTake(t, current, changedID, "opening-read", 120, 2700)
	current, unchanged, _ := transcriptTake(t, current, unchangedID, "closing-read", 120, -4200)
	reopen := voiceSampleReopen(t, t.TempDir())
	call := func(args ...string) commandResult {
		return reopen(append([]string{"--project", root}, args...)...)
	}
	dependent := []string{"script:" + changedID, changed.Ref, changed.Scene}
	unaffected := []string{"voice:dispatcher", "script:" + unchangedID, unchanged.Ref, unchanged.Scene}
	approveTarget(t, current, call, "voice:dispatcher")
	for _, target := range []string{dependent[0], dependent[1], dependent[2], unaffected[1], unaffected[2], unaffected[3]} {
		approveTarget(t, current, call, target)
	}
	before := call("status")
	priorEvents := readDecisions(t, current, call("history", dependent[0]))
	if len(priorEvents) != 1 || priorEvents[0].Action != "approve" || priorEvents[0].SceneRevision != priorSceneRevision {
		t.Fatalf("the historical script approval must identify the scene document it covered, got %+v", priorEvents)
	}

	edited := original
	edited.Cues = slices.Clone(original.Cues)
	edited.Cues[1].Text = "Can you see the second light beyond the breakwater?"
	prior := current
	current = writeBookScene(t, current, changedID, edited, "--base", current.Revision)
	after := call("status", changedID)
	if hasGuidance(after.body, regexp.MustCompile("^"+regexp.QuoteMeta(unchanged.Scene)+"$")) {
		t.Errorf("scoped status included the other scene: %s", after.body)
	}
	for _, target := range dependent {
		old := readApproval(t, prior, before, target, "approved")
		fresh := readApproval(t, current, after, target, "stale")
		if fresh.Token == old.Token {
			t.Errorf("changed line did not advance %s's token", target)
		}
		assertStaleDecision(t, call(decideArgs(old, "note", "agent", "A decision based on the old line.")...), target)
	}
	afterProject := call("status")
	for _, target := range unaffected {
		old := readApproval(t, prior, before, target, "approved")
		got := readApproval(t, current, afterProject, target, "approved")
		if !reflect.DeepEqual(old, got) {
			t.Errorf("editing %s changed unaffected approval %s from %+v to %+v", changed.Scene, target, old, got)
		}
	}
	assertDecisions(t, current, call("history", dependent[0]), priorEvents...)
	historical := call("show", changed.Scene, "--at", priorEvents[0].SceneRevision)
	assertInterviewSuccess(t, historical, current.Project)
	var previous sceneView
	requireOK(t, json.Unmarshal(historical.body, &previous))
	if previous.Ref != changed.Scene || !reflect.DeepEqual(previous.sceneDocument, original) {
		t.Errorf("historical show must recover the document the producer approved, got %s", historical.body)
	}
	assertBookDocument(t, current, changed.Scene, edited)
	assertBookDocument(t, current, unchanged.Scene, closing)
	assertLedgerAudio(t, call("listen", changed.Ref), changed, pcm)
}

func Test_CUE_056_ListeningSamplePreservesMatchedAudioAndCoverage(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := ledgerReopen(t, f)
	const voice, script = "voice:dispatcher", "script:01"
	for _, target := range []string{script, voice, f.take.Ref, f.take.Scene} {
		approveTarget(t, f.current, call, target)
	}
	assertLedgerSuccess(t, call(heardReviewArgs(f.take.Ref, f.take.Digest, "Heard the full selected performance.", 0, f.take.DurationMS)...), f.current)

	path := writeRecordingWAV(t, t.TempDir(), "different voice audition.wav", 14300)
	sample, err := os.ReadFile(path)
	requireOK(t, err)
	f.current = assertSceneWrite(t, f.current,
		call("reference", path, "--voice", "dispatcher", "--purpose", "listening"))
	requireOK(t, os.Remove(path))

	view := readPerformanceComparison(t, f.current, call("compare", voice, "01:answer:0:900"))
	if len(view.Clips) != 2 || view.Clips[0].SourceDigest != voiceSampleDigest(sample) || view.Clips[0].Scene != "" {
		t.Fatalf("expected the new listening sample followed by the matched recording, got %d clips", len(view.Clips))
	}
	assertPerformanceClip(t, view.Clips[1], f.take, "answer", 0, 900*16, f.pcm)
	assertLedgerAudio(t, call("listen", f.take.Ref), f.take, f.pcm)
	status := call("status", "01")
	assertLedgerSuccess(t, status, f.current)
	assertReviewCoverageFields(t, status.body, f.take, "complete", f.take.Frames)
	assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", f.take))
	shown := call("show", f.take.Ref)
	assertLedgerSuccess(t, shown, f.current)
	assertShownRecording(t, shown, f.take)
}

func ledgerReopen(t *testing.T, f reviewFixture) func(...string) commandResult {
	t.Helper()
	return func(args ...string) commandResult {
		return f.reopen(t, append([]string{"--project", f.root}, args...)...)
	}
}

func readApproval(t *testing.T, current projectIdentity, result commandResult, target, state string) approvalStatus {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var status struct{ Approvals []approvalStatus }
	requireOK(t, json.Unmarshal(result.body, &status))
	var found []approvalStatus
	for _, item := range status.Approvals {
		if item.Target == target {
			found = append(found, item)
		}
	}
	if len(found) != 1 || strings.TrimSpace(found[0].Token) == "" {
		t.Fatalf("status must expose one decision token for %s, got %s", target, result.body)
	}
	if state != "" && found[0].State != state {
		t.Fatalf("approval state for %s = %q, want %q", target, found[0].State, state)
	}
	return found[0]
}

func decideArgs(target approvalStatus, action, actor, reason string) []string {
	return []string{"decide", target.Target, target.Token, action, "--reason", reason, "--actor", actor}
}

func approveTarget(t *testing.T, current projectIdentity, call func(...string) commandResult, target string) {
	t.Helper()
	status := readApproval(t, current, call("status"), target, "pending")
	if len(status.Blockers) != 0 {
		t.Fatalf("ready %s reported blockers: %v", target, status.Blockers)
	}
	assertLedgerSuccess(t, call(decideArgs(status, "approve", "producer", "The producer accepted "+target+".")...), current)
}

func readDecisions(t *testing.T, current projectIdentity, result commandResult) []decisionEvent {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var history struct{ Decisions *[]decisionEvent }
	requireOK(t, json.Unmarshal(result.body, &history))
	if history.Decisions == nil {
		t.Fatalf("history must expose the decisions array, got %s", result.body)
	}
	return *history.Decisions
}

func assertDecisions(t *testing.T, current projectIdentity, result commandResult, want ...decisionEvent) {
	t.Helper()
	if got := readDecisions(t, current, result); !slices.Equal(got, want) {
		t.Errorf("decision history = %+v, want %+v", got, want)
	}
}

func assertLedgerSuccess(t *testing.T, result commandResult, current projectIdentity) {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	if result.Error.Code != "" || result.Revision != current.Revision {
		t.Fatalf("expected success at content revision %q, got %s", current.Revision, result.body)
	}
}

func assertLedgerRejection(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("expected a decision diagnostic for valid arguments, got %s", result.body)
	}
}

func assertStaleDecision(t *testing.T, result commandResult, target string) {
	t.Helper()
	assertLedgerRejection(t, result)
	if result.Error.Code != "STALE_DECISION_TOKEN" {
		t.Errorf("expected STALE_DECISION_TOKEN for %q, got %s", target, result.body)
	}
	assertSceneErrorSubject(t, result, target)
}

func assertLedgerAudio(t *testing.T, result commandResult, take recordingView, want []int16) {
	t.Helper()
	view := assertListenInterval(t, result, take.Digest, reviewRate, 0, len(want))
	rate, channels, pcm := readListenWAV(t, listenAudioURL(t, view.AudioURL))
	if rate != reviewRate || channels != 1 || !slices.Equal(pcm, want) {
		t.Errorf("retained take %s did not play its original samples", take.Ref)
	}
}
