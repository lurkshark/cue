package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func Test_CUE_315_WithdrawalReopensTheUnheardPartOfTheTake(t *testing.T) {
	f := newReviewFixture(t, 60*reviewRate)
	alternate := importAlternateReviewTake(t, &f)
	call := ledgerReopen(t, f)
	assertLedgerSuccess(t, call(heardReviewArgs(alternate.Ref, alternate.Digest,
		"Heard the other take with the same source bytes.", 0, 60000)...), f.current)
	status := func(state string, coveredMS int) {
		t.Helper()
		covered := coveredMS * reviewRate / 1000
		scene := call("status", "01")
		assertLedgerSuccess(t, scene, f.current)
		assertReviewCoverageFields(t, scene.body, f.take, state, covered)
		project := call("status")
		assertLedgerSuccess(t, project, f.current)
		scenes := editorialField[[]json.RawMessage](t, project.body, "scenes")
		if len(scenes) != 1 {
			t.Fatalf("expected one scene in the project status, got %s", project.body)
		}
		assertReviewCoverageFields(t, scenes[0], f.take, state, covered)
	}
	check := func() []string {
		t.Helper()
		result := call("check", "01")
		assertRecordingReport(t, f.current, "01", result, currentRecording("performance", f.take))
		return editorialField[[]string](t, result.body, "next_args")
	}
	const scriptedStatus = `report(project.status(scene="01"))`
	script := saveScript(t, scriptedStatus)
	scriptStatus := func(state string, coveredMS int) {
		t.Helper()
		result := call("run", script)
		assertLedgerSuccess(t, result, f.current)
		report := workingPreviewReports(t, result, 1)[0]
		assertReviewCoverageFields(t, report, f.take, state, coveredMS*reviewRate/1000)
	}

	wholeResult := call(heardReviewArgs(f.take.Ref, f.take.Digest, "The helper reported the full minute as heard.", 0, 60000)...)
	assertLedgerSuccess(t, wholeResult, f.current)
	status("complete", 60000)
	scriptStatus("complete", 60000)
	if args := check(); !slices.Contains(args, "next") || slices.Contains(args, "review") {
		t.Fatalf("check offered more listening after complete coverage: %q", args)
	}

	whole := readHeardObservation(t, wholeResult.body)
	withdrawHeardObservation(t, f.current, call, f.take.Ref, whole.ID, "The helper submitted a full minute by mistake.")
	status("unknown", 0)
	f.assertResume(t, 0, f.take.Frames)
	reportHeardObservation(t, f.current, call, f.take, 0, 10000, "I played and heard the opening ten seconds.")
	reportHeardObservation(t, f.current, call, f.take, 50000, 60000, "I played and heard the closing ten seconds.")
	status("partial", 20000)
	scriptStatus("partial", 20000)
	f.assertResume(t, 10*reviewRate, 50*reviewRate)
	args := check()
	if !slices.Contains(args, "review") || !slices.Contains(args, f.take.Ref) {
		t.Fatalf("check must direct the listener back to the selected take, got %q", args)
	}
	page := readReviewPage(t, f.current, f.take, f.reopen(t, args...))
	if page.StartFrame > 10*reviewRate || page.EndFrame <= 10*reviewRate {
		t.Errorf("check led to [%d, %d) but the first unheard frame is %d", page.StartFrame, page.EndFrame, 10*reviewRate)
	}

	// This report overlaps the opening by five seconds and adds five seconds.
	bridge := reportHeardObservation(t, f.current, call, f.take, 5000, 15000, "I initially entered a longer interval.")
	status("partial", 25000)
	f.assertResume(t, 15*reviewRate, 50*reviewRate)
	withdrawHeardObservation(t, f.current, call, f.take.Ref, bridge.ID, "The recorded interval extended past playback.")
	status("partial", 20000)
	scriptStatus("partial", 20000)
	f.assertResume(t, 10*reviewRate, 50*reviewRate)
}

func Test_CUE_315_DeliveryAuditReportsTheRemainingUnion(t *testing.T) {
	f, raw, delivery := newWithdrawalDelivery(t)
	call := func(args ...string) commandResult { return f.reopen(t, args...) }
	rendered := recordingView{Ref: delivery.Ref, Digest: delivery.Digest}
	assertAudit := func(ref, digest, stage, state string, total, covered int, heard, uncovered []reviewFrames) {
		t.Helper()
		report := readDeliveryAudit(t, f.current, f.audit(t, false))
		for _, actual := range report.Review {
			if actual.Ref != ref {
				continue
			}
			if actual.Digest != digest || actual.Stage != stage || actual.Status != state ||
				actual.CoveredFrames == nil || *actual.CoveredFrames != covered || actual.TotalFrames != total ||
				!slices.Equal(actual.Heard, heard) || !slices.Equal(actual.Uncovered, uncovered) {
				t.Errorf("audit coverage for %s = %+v, want %d of %d frames with heard %v and uncovered %v",
					ref, actual, covered, total, heard, uncovered)
			}
			return
		}
		t.Fatalf("audit omitted the review for %s", ref)
	}
	assertLedgerSuccess(t, call(heardReviewArgs(raw.Ref, raw.Digest, "I heard the source take.", 0, raw.DurationMS)...), f.current)
	firstResult := call(heardReviewArgs(rendered.Ref, rendered.Digest, "Reported the whole introduction.", 0, 450)...)
	assertLedgerSuccess(t, firstResult, f.current)
	assertLedgerSuccess(t, call(heardReviewArgs(rendered.Ref, rendered.Digest, "I heard the handoff.", 300, 600)...), f.current)
	assertLedgerSuccess(t, call(heardReviewArgs(rendered.Ref, rendered.Digest, "I heard this closing exchange.", 800, 1000)...), f.current)
	frame := func(ms int) int { return ms * reelRate / 1000 }
	end := raw.Frames
	assertAudit(delivery.Ref, delivery.Digest, "delivery", "partial", end, frame(800),
		[]reviewFrames{{0, frame(600)}, {frame(800), frame(1000)}},
		[]reviewFrames{{frame(600), frame(800)}, {frame(1000), end}})
	first := readHeardObservation(t, firstResult.body)
	withdrawHeardObservation(t, f.current, call, delivery.Ref, first.ID, "Playback began at 300 ms.")
	assertAudit(delivery.Ref, delivery.Digest, "delivery", "partial", end, frame(500),
		[]reviewFrames{{frame(300), frame(600)}, {frame(800), frame(1000)}},
		[]reviewFrames{{0, frame(300)}, {frame(600), frame(800)}, {frame(1000), end}})
	assertAudit(raw.Ref, raw.Digest, "raw", "complete", raw.Frames, raw.Frames, []reviewFrames{{0, raw.Frames}}, nil)
}

func Test_CUE_316_WithdrawnHistorySurvivesProcessRestartAndSavedCopy(t *testing.T) {
	f, _, delivery := newWithdrawalDelivery(t)
	call := func(args ...string) commandResult { return f.reopen(t, args...) }
	audio := recordingView{Ref: delivery.Ref, Digest: delivery.Digest}
	first := reportHeardObservation(t, f.current, call, audio, 0, 100, "  Heard the attack.  ")
	middle := reportHeardObservation(t, f.current, call, audio, 220, 570, "The call’s notes were distinct.\nThe room is quiet.")
	last := reportHeardObservation(t, f.current, call, audio, 800, 900, "Heard the tail.")
	want := []heardObservation{first, middle, last}
	assertHeardHistory(t, f.current, call, delivery.Ref, want)

	const reason = "The interval originally cited was wrong."
	withdrawHeardObservation(t, f.current, call, delivery.Ref, middle.ID, reason)
	want[1].Reason, want[1].HasReason = reason, true
	cold := func(args ...string) commandResult {
		return playbackFixture{cache: t.TempDir()}.reopen(t, f.caller, f.now.Add(time.Hour),
			append([]string{"--project", f.root}, args...)...)
	}
	assertHeardHistory(t, f.current, cold, delivery.Ref, want)

	child := saveWorkingCopy(t, &f.stagePerformanceFixture, "hearing-history", saveScript(t, saveNoChanges))
	childCall := func(args ...string) commandResult { return child.call(t, args...) }
	// Delivery references are project-local. Find the saved copy's delivery
	// through its public status and compare the original reports under that ref.
	childDelivery := editorialField[struct {
		Ref    string `json:"ref"`
		Digest string `json:"digest"`
	}](t, childCall("status").body, "delivery")
	if childDelivery.Ref == "" || childDelivery.Ref == delivery.Ref || childDelivery.Digest != delivery.Digest {
		t.Fatalf("saved project did not expose its own delivery for the same audio: %+v", childDelivery)
	}
	copied := slices.Clone(want)
	for i := range copied {
		copied[i].Ref = childDelivery.Ref
	}
	assertHeardHistory(t, child.current, childCall, childDelivery.Ref, copied)

	const childReason = "The copy's director chose to hear the tail again."
	withdrawHeardObservation(t, child.current, childCall, childDelivery.Ref, copied[2].ID, childReason)
	copied[2].Reason, copied[2].HasReason = childReason, true
	assertHeardHistory(t, child.current, childCall, childDelivery.Ref, copied)
	assertHeardHistory(t, f.current, cold, delivery.Ref, want)
}

func Test_CUE_317_ObservationIDsAreUniqueAndStableAcrossUpgrade(t *testing.T) {
	f := newReviewFixture(t, reviewRate)
	alternate := importAlternateReviewTake(t, &f)
	call := ledgerReopen(t, f)
	legacy := []reviewObservation{
		{f.take.Ref, f.take.Digest, "raw", 20, 130, "agent", "Heard the first words."},
		{alternate.Ref, alternate.Digest, "raw", 20, 130, "agent", "Heard the first words."},
		{f.take.Ref, f.take.Digest, "raw", 510, 800, "agent", "Heard the second phrase."},
	}
	makeVersionFourHearingCatalog(t, f.root, legacy)
	onTake := heardHistory(t, f.current, call, f.take.Ref)
	onAlternate := heardHistory(t, f.current, call, alternate.Ref)
	if len(onTake) != 2 || len(onAlternate) != 1 ||
		onTake[0].reviewObservation != legacy[0] || onTake[1].reviewObservation != legacy[2] ||
		onAlternate[0].reviewObservation != legacy[1] {
		t.Fatalf("upgrade did not preserve the legacy reports: %+v and %+v", onTake, onAlternate)
	}
	if version := readCatalogVersion(t, f.root); version <= 4 {
		t.Errorf("a version 4 catalog did not upgrade, got version %d", version)
	}
	if slices.ContainsFunc(append(slices.Clone(onTake), onAlternate...), func(o heardObservation) bool { return o.HasReason }) {
		t.Fatal("upgrade added a withdrawal reason to an active legacy report")
	}
	// A byte-for-byte duplicate on the same take is still a separate report.
	fresh := reportHeardObservation(t, f.current, call, f.take, legacy[0].StartMS, legacy[0].EndMS, legacy[0].Note)
	ids := make(map[string]bool)
	for _, report := range []heardObservation{onTake[0], onTake[1], onAlternate[0], fresh} {
		if ids[report.ID] {
			t.Errorf("report ID %q was reused for %+v", report.ID, report.reviewObservation)
		}
		ids[report.ID] = true
	}
	assertHeardHistory(t, f.current, call, f.take.Ref, append(slices.Clone(onTake), fresh))
	assertHeardHistory(t, f.current, call, alternate.Ref, onAlternate)

	const reason = "The first legacy report was entered in error."
	withdrawHeardObservation(t, f.current, call, f.take.Ref, onTake[0].ID, reason)
	onTake[0].Reason, onTake[0].HasReason = reason, true
	assertHeardHistory(t, f.current, call, f.take.Ref, append(onTake, fresh))
	assertHeardHistory(t, f.current, call, alternate.Ref, onAlternate)
}

func Test_CUE_318_WithdrawalRefusalsLeaveHistoryAndCoverageAlone(t *testing.T) {
	f := newReviewFixture(t, reviewRate)
	alternate := importAlternateReviewTake(t, &f)
	call := ledgerReopen(t, f)
	// Run the unknown-ID case even when a pre-change heard response has no ID.
	assertLedgerSuccess(t, call(heardReviewArgs(f.take.Ref, f.take.Digest, "Heard the first phrase.", 0, 400)...), f.current)
	assertLedgerSuccess(t, call(heardReviewArgs(alternate.Ref, alternate.Digest, "Heard the other take.", 200, 700)...), f.current)
	snapshot := func() []commandResult {
		t.Helper()
		return []commandResult{call("status", "01"), call("history"), call("history", f.take.Ref), call("history", alternate.Ref)}
	}
	before := snapshot()
	assertUnchanged := func(t *testing.T) {
		t.Helper()
		for i, after := range snapshot() {
			assertEquivalentWorkflowResults(t, before[i], after)
		}
	}
	testRejection := func(t *testing.T, ref, id, reason, code string) {
		t.Helper()
		result := call(withdrawHeardArgs(ref, id, reason)...)
		assertPlaybackFailure(t, result, code)
		assertUnchanged(t)
	}
	t.Run("unknown report", func(t *testing.T) {
		testRejection(t, f.take.Ref, "unknown-observation", "Correct a report.", "OBSERVATION_NOT_FOUND")
	})

	original := heardHistory(t, f.current, call, f.take.Ref)
	other := heardHistory(t, f.current, call, alternate.Ref)
	if len(original) != 1 || len(other) != 1 {
		t.Fatalf("expected one report for each take, got %+v and %+v", original, other)
	}
	t.Run("real report for a different ref with the same digest", func(t *testing.T) {
		testRejection(t, alternate.Ref, original[0].ID, "Correct a report for a different take.", "OBSERVATION_NOT_FOUND")
	})
	t.Run("real report for a nonexistent ref", func(t *testing.T) {
		testRejection(t, "take:unknown", original[0].ID, "Correct a report for a missing take.", "OBSERVATION_NOT_FOUND")
	})
	t.Run("empty and whitespace-only reasons", func(t *testing.T) {
		for _, reason := range []string{"", " \t\n\u00a0"} {
			testRejection(t, f.take.Ref, original[0].ID, reason, "WITHDRAWAL_REASON_REQUIRED")
		}
	})
}

func Test_CUE_318_RepeatedWithdrawalReturnsTheFirstReason(t *testing.T) {
	f := newReviewFixture(t, reviewRate)
	call := ledgerReopen(t, f)
	report := reportHeardObservation(t, f.current, call, f.take, 140, 800, "I entered the wrong timestamps.")
	const first = "Only the opening was played."
	withdrawHeardObservation(t, f.current, call, f.take.Ref, report.ID, first)
	history := call("history", f.take.Ref)
	decisions := call("history")
	status := call("status", "01")
	later := func(args ...string) commandResult {
		return f.offline.reopen(t, f.caller, f.offline.now.Add(time.Hour), append([]string{"--project", f.root}, args...)...)
	}
	const second = "A different explanation submitted after reopening."
	result := withdrawHeardObservation(t, f.current, later, f.take.Ref, report.ID, second)
	if !hasGuidance(result.body, regexp.MustCompile("^"+regexp.QuoteMeta(first)+"$")) {
		t.Errorf("the repeat response must return the original reason %q, got %s", first, result.body)
	}
	assertEquivalentWorkflowResults(t, history, later("history", f.take.Ref))
	assertEquivalentWorkflowResults(t, decisions, later("history"))
	assertEquivalentWorkflowResults(t, status, later("status", "01"))
	report.Reason, report.HasReason = first, true
	assertHeardHistory(t, f.current, later, f.take.Ref, []heardObservation{report})
}

func Test_CUE_319_WithdrawalLeavesEditorialStateAndAllowsAReheardInterval(t *testing.T) {
	f := newReviewFixture(t, reviewRate)
	alternate := importAlternateReviewTake(t, &f)
	call := ledgerReopen(t, f)
	approveTarget(t, f.current, call, f.take.Ref)
	approval := readApproval(t, f.current, call("status"), f.take.Ref, "approved")
	assertLedgerSuccess(t, call(decideArgs(approval, "note", "agent", "Keep the unhurried closing read.")...), f.current)

	input := bellIssue(f.take)
	path := filepath.Join(t.TempDir(), "issue.json")
	writeIssueInput(t, path, input)
	issue := readIssue(t, f.current, call("issue", "01", path))
	if issue.ID == "" {
		t.Fatal("issue fixture produced no issue")
	}
	issueBefore := call("issues", issue.ID)
	issueHistoryBefore := call("history", "issue:"+issue.ID)
	decisionsBefore := call("history")
	approvalBefore := readApproval(t, f.current, call("status"), f.take.Ref, "approved")
	wrong := reportHeardObservation(t, f.current, call, f.take, 100, 600, "The helper used the wrong playback log.")
	kept := reportHeardObservation(t, f.current, call, f.take, 800, 1000, "Heard the end of the response.")
	other := reportHeardObservation(t, f.current, call, alternate, 100, 600, "Heard this interval in the alternate.")
	const reason = "The actual playback did not include this interval."
	withdrawHeardObservation(t, f.current, call, f.take.Ref, wrong.ID, reason)
	assertEquivalentWorkflowResults(t, issueBefore, call("issues", issue.ID))
	assertEquivalentWorkflowResults(t, issueHistoryBefore, call("history", "issue:"+issue.ID))
	assertEquivalentWorkflowResults(t, decisionsBefore, call("history"))
	if got := readApproval(t, f.current, call("status"), f.take.Ref, "approved"); !reflect.DeepEqual(got, approvalBefore) {
		t.Errorf("withdrawal changed approval from %+v to %+v", approvalBefore, got)
	}
	wrong.Reason, wrong.HasReason = reason, true
	assertHeardHistory(t, f.current, call, f.take.Ref, []heardObservation{wrong, kept})
	assertHeardHistory(t, f.current, call, alternate.Ref, []heardObservation{other})
	assertReviewCoverageFields(t, call("status", "01").body, f.take, "partial", reviewRate/5)

	play := call("listen", f.take.Ref, "100", "600", "--compact")
	assertListenInterval(t, play, f.take.Digest, reviewRate, reviewRate/10, 6*reviewRate/10)
	newReport := reportHeardObservation(t, f.current, call, f.take, 100, 600, "Played and heard the opening line.")
	if newReport.ID == wrong.ID {
		t.Fatal("the new report reused the withdrawn observation's ID")
	}
	assertHeardHistory(t, f.current, call, f.take.Ref, []heardObservation{wrong, kept, newReport})
	assertReviewCoverageFields(t, call("status", "01").body, f.take, "partial", 7*reviewRate/10)
}

func Test_CUE_319_WithdrawalWorksWithMissingOrAlteredAudio(t *testing.T) {
	for _, mode := range []string{"missing", "altered"} {
		t.Run(mode, func(t *testing.T) {
			f := newReviewFixture(t, reviewRate)
			call := ledgerReopen(t, f)
			result := call(heardReviewArgs(f.take.Ref, f.take.Digest, "Reported hearing the full take.", 0, 1000)...)
			assertLedgerSuccess(t, result, f.current)
			var restore func()
			if mode == "missing" {
				path := storedRecording(t, f.root, f.original)
				aside := filepath.Join(t.TempDir(), "retained.wav")
				requireOK(t, os.Rename(path, aside))
				restore = func() { requireOK(t, os.Rename(aside, path)) }
			} else {
				restore = damageRetainedRecording(t, f.root, f.original)
			}
			defer func() {
				if restore != nil {
					restore()
				}
			}()
			assertPlaybackFailure(t, call("review", f.take.Ref), "STALE_AUDIO_SOURCE")

			const reason = "This report was entered for the wrong playback."
			report := readHeardObservation(t, result.body)
			withdrawHeardObservation(t, f.current, call, f.take.Ref, report.ID, reason)
			report.Reason, report.HasReason = reason, true
			assertHeardHistory(t, f.current, call, f.take.Ref, []heardObservation{report})
			restore()
			restore = nil
			assertReviewCoverageFields(t, call("status", "01").body, f.take, "unknown", 0)
		})
	}
}

func Test_CUE_320_HelpAndReviewPagesExplainWhatCountsAndHowToWithdraw(t *testing.T) {
	f := newReviewFixture(t, 60*reviewRate)
	call := ledgerReopen(t, f)
	t.Run("review help", func(t *testing.T) {
		help := call("help", "review")
		assertEquivalentWorkflowResults(t, help, call("review", "--help"))
		assertWithdrawalGuidance(t, help.body)
	})
	for _, number := range []string{"1", "2"} {
		t.Run("review page "+number, func(t *testing.T) {
			result := call("review", f.take.Ref, "--page", number)
			readReviewPage(t, f.current, f.take, result)
			assertWithdrawalGuidance(t, result.body)
		})
	}
}

func assertWithdrawalGuidance(t *testing.T, body []byte) {
	t.Helper()
	// Match meaning and argument order without fixing a particular sentence,
	// choice of placeholder, or placement within the help response.
	assertWorkflowGuidance(t, body, `(?i)\breview\s+\S+\s+--withdraw\s+\S+\s+--reason\s+\S+`)
	assertWorkflowGuidance(t, body, `(?i)(?:\bonly\b[^.!?\n]{0,65}\breport\b|\breport\b[^.!?\n]{0,65}\bonly\b)[^.!?\n]{0,145}(?:\bplay(?:ed|back)?\b[^.!?\n]{0,85}\bhear[d]?\b|\bhear[d]?\b[^.!?\n]{0,85}\bplay(?:ed|back)?\b)`)
	noEvidence := `(?:not\b|never\b|neither\b|no\s+(?:evidence|proof)\b|doesn.t\b|don.t\b|isn.t\b|aren.t\b|cannot\b|can.t\b|without\b)`
	listening := `(?:listen(?:ed|ing)?|hear(?:d|ing)?|playback)`
	for _, evidence := range []struct{ label, pattern string }{
		{"a passed check", `(?:passed|passing|successful)\b[^.!?\n]{0,40}\bchecks?\b|checks?\b[^.!?\n]{0,35}\b(?:pass(?:ed|es)?|success(?:ful)?)`},
		{"an exported file", `export(?:ed|ing|s)?\b`},
	} {
		// The two sources of technical evidence can share one sentence or each
		// be rejected separately. The denial can also start with "neither".
		pattern := `(?i)(?:` + evidence.pattern + `)[^.!?\n]{0,125}` + noEvidence + `[^.!?\n]{0,95}\b` + listening
		leading := `(?i)` + noEvidence + `[^.!?\n]{0,95}\b(?:` + evidence.pattern + `)[^.!?\n]{0,125}\b` + listening
		if !hasGuidance(body, regexp.MustCompile(pattern)) && !hasGuidance(body, regexp.MustCompile(leading)) {
			t.Errorf("guidance must explain that %s is not evidence of listening: %s", evidence.label, body)
		}
	}
}

type heardObservation struct {
	reviewObservation
	ID        string
	Reason    string
	HasReason bool
}

func readHeardObservation(t *testing.T, body json.RawMessage) heardObservation {
	t.Helper()
	var observation heardObservation
	requireOK(t, json.Unmarshal(body, &observation.reviewObservation))
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(body, &fields))
	id := fields["id"]
	if len(id) == 0 || string(id) == "null" {
		t.Fatalf("heard observation has no usable id: %s", body)
	}
	if id[0] == '"' {
		requireOK(t, json.Unmarshal(id, &observation.ID))
	} else {
		var number json.Number
		requireOK(t, json.Unmarshal(id, &number))
		observation.ID = number.String()
	}
	if strings.TrimSpace(observation.ID) == "" {
		t.Fatalf("heard observation has a blank id: %s", body)
	}
	if reason, present := fields["withdrawn_reason"]; present {
		observation.HasReason = true
		requireOK(t, json.Unmarshal(reason, &observation.Reason))
	}
	return observation
}

func reportHeardObservation(t *testing.T, current projectIdentity, call func(...string) commandResult,
	audio recordingView, start, end int, note string) heardObservation {
	t.Helper()
	result := call(heardReviewArgs(audio.Ref, audio.Digest, note, start, end)...)
	assertLedgerSuccess(t, result, current)
	observation := readHeardObservation(t, result.body)
	if observation.Ref != audio.Ref || observation.Digest != audio.Digest || observation.StartMS != start ||
		observation.EndMS != end || observation.Note != note || strings.TrimSpace(observation.Actor) == "" || observation.HasReason {
		t.Fatalf("heard response must identify the active report it recorded: %s", result.body)
	}
	return observation
}

func heardHistory(t *testing.T, current projectIdentity, call func(...string) commandResult, ref string) []heardObservation {
	t.Helper()
	result := call("history", ref)
	assertLedgerSuccess(t, result, current)
	raw := editorialField[[]json.RawMessage](t, result.body, "observations")
	history := make([]heardObservation, 0, len(raw))
	for _, entry := range raw {
		history = append(history, readHeardObservation(t, entry))
	}
	return history
}

func assertHeardHistory(t *testing.T, current projectIdentity, call func(...string) commandResult, ref string, want []heardObservation) {
	t.Helper()
	if got := heardHistory(t, current, call, ref); !slices.Equal(got, want) {
		t.Errorf("history of %s = %+v, want %+v", ref, got, want)
	}
}

func withdrawHeardArgs(ref, id, reason string) []string {
	return []string{"review", ref, "--withdraw", id, "--reason", reason}
}

func withdrawHeardObservation(t *testing.T, current projectIdentity, call func(...string) commandResult, ref, id, reason string) commandResult {
	t.Helper()
	result := call(withdrawHeardArgs(ref, id, reason)...)
	assertLedgerSuccess(t, result, current)
	return result
}

func importAlternateReviewTake(t *testing.T, f *reviewFixture) recordingView {
	t.Helper()
	input := filepath.Join(t.TempDir(), "same-bytes.wav")
	requireOK(t, os.WriteFile(input, f.original, 0o644))
	var alternate recordingView
	f.current, alternate = importRecording(t, f.current, input, "01", "performance", "same-bytes", "--project", f.root)
	if alternate.Ref == f.take.Ref || alternate.Digest != f.take.Digest {
		t.Fatalf("fixture needs an independent take of identical bytes, got %+v and %+v", f.take, alternate)
	}
	return alternate
}

func newWithdrawalDelivery(t *testing.T) (*auditProduction, recordingView, publishedDelivery) {
	t.Helper()
	f := newAuditProduction(t, "integrated-scene@1")
	f.addScene(t, "01", "Handing over the watch", "Relay room", "I am taking over the midnight watch.", false)
	raw := f.takeIn(t, "01", "watch", wireReferenceWAV(2*reelRate, -2000))
	f.approve(t, raw)
	render, delivery := f.publish(t, "-4")
	if render.Manifest.Frames != raw.Frames {
		t.Fatalf("one untrimmed chapter should preserve the frame count, got %d and %d", render.Manifest.Frames, raw.Frames)
	}
	return f, raw, delivery
}

// Only the legacy schema under test is synthetic. The project, recordings
// and all other catalog dependencies were created through the public commands.
func makeVersionFourHearingCatalog(t *testing.T, root string, legacy []reviewObservation) {
	t.Helper()
	db := catalogVersionDB(t, root)
	defer db.Close()
	tx, err := db.Begin()
	requireOK(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`DROP TABLE review_observations`)
	requireOK(t, err)
	_, err = tx.Exec(`CREATE TABLE review_observations (
		position INTEGER PRIMARY KEY,
		ref TEXT NOT NULL,
		digest TEXT NOT NULL,
		stage TEXT NOT NULL,
		start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
		end_ms INTEGER NOT NULL CHECK (end_ms > start_ms),
		start_frame INTEGER NOT NULL CHECK (start_frame >= 0),
		end_frame INTEGER NOT NULL CHECK (end_frame > start_frame),
		actor TEXT NOT NULL,
		note TEXT NOT NULL
	) STRICT;
	CREATE INDEX review_observations_coverage ON review_observations (ref, stage, digest, start_frame, end_frame)`)
	requireOK(t, err)
	for i, report := range legacy {
		_, err = tx.Exec(`INSERT INTO review_observations
			(position, ref, digest, stage, start_ms, end_ms, start_frame, end_frame, actor, note)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, 101+3*i, report.Ref, report.Digest, report.Stage, report.StartMS, report.EndMS,
			report.StartMS*reviewRate/1000, report.EndMS*reviewRate/1000, report.Actor, report.Note)
		requireOK(t, err)
	}
	_, err = tx.Exec(`PRAGMA user_version = 4`)
	requireOK(t, err)
	requireOK(t, tx.Commit())
}
