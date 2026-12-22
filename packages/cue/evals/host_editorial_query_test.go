package evals_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func Test_CUE_105_StatusHistoryAndImpactMatchCommandViews(t *testing.T) {
	f := newStagePerformance(t)
	other := f.addOtherScene(t)
	reportRepairHeard(t, f, reviewObservation{f.take.Ref, f.take.Digest, "raw", 0, 160, "agent", "The opening is clear."})
	reportRepairHeard(t, f, reviewObservation{f.take.Ref, f.take.Digest, "raw", 100, 300, "agent", "Heard the overlapping entrance."})
	call := func(args ...string) commandResult { return f.call(t, args...) }
	approveTarget(t, f.current, call, "script:01")
	approveTarget(t, f.current, call, "script:02")
	before := snapshotTree(t, f.root)

	t.Run("status and history filters", func(t *testing.T) {
		status := f.call(t, "status")
		opening, closing := f.call(t, "status", "01"), f.call(t, "status", "02")
		assertReviewCoverageFields(t, opening.body, f.take, "partial", 300*mixFramesPerMS)
		assertReviewCoverageFields(t, closing.body, other, "unknown", 0)
		readApproval(t, f.current, closing, other.Ref, "pending")
		result := f.run(t, f.now, fmt.Sprintf(`
report(project.status())
report(project.status(scene="01"))
report(project.status(scene="02", target="script:02"))
report(project.history())
report(project.history(scene="02"))
report(project.history(target=%q))
`, f.take.Ref))
		reports := editorialReports(t, f, result, 6)
		assertEditorialFields(t, reports[0], status.body, "scenes", "approvals")
		assertEditorialFields(t, reports[1], opening.body, "review", "approvals")
		want := readApproval(t, f.current, closing, "script:02", "approved")
		got := editorialField[[]approvalStatus](t, reports[2], "approvals")
		if !reflect.DeepEqual(got, []approvalStatus{want}) {
			t.Errorf("target-scoped approvals = %+v, want only %+v", got, want)
		}
		assertEditorialFields(t, reports[3], f.call(t, "history").body, "decisions")
		assertEditorialFields(t, reports[4], f.call(t, "history", "script:02").body, "decisions")
		assertEditorialFields(t, reports[5], f.call(t, "history", f.take.Ref).body, "observations")
	})

	t.Run("staged status and impact", func(t *testing.T) {
		preview := f.call(t, "impact", "line", "01", "answer", impactRewrite)
		assertLedgerSuccess(t, preview, f.current)
		result := f.run(t, f.now, fmt.Sprintf(`
report(project.status(scene="01", target="script:01"))
project.scene("01").line("answer").set_text(%q)
report(project.status(scene="01", target="script:01"))
report(project.status(scene="02"))
report(project.impact().summary())
`, impactRewrite))
		reports := editorialReports(t, f, result, 4)
		base := readApproval(t, f.current, f.call(t, "status", "01"), "script:01", "approved")
		first := editorialField[[]approvalStatus](t, reports[0], "approvals")
		staged := editorialField[[]approvalStatus](t, reports[1], "approvals")
		if !reflect.DeepEqual(first, []approvalStatus{base}) || len(staged) != 1 ||
			staged[0].Target != base.Target || staged[0].State != "stale" ||
			staged[0].Token == "" || staged[0].Token == base.Token {
			t.Errorf("changing the staged line must stale its script and token: before %+v, after %+v", first, staged)
		}
		assertEditorialFields(t, reports[2], f.call(t, "status", "02").body, "review", "approvals")
		assertEditorialValue(t, "impact", reports[3], editorialField[json.RawMessage](t, preview.body, "impact"))
	})

	assertTree(t, f.root, before)

	t.Run("queries in an apply run preserve production and decision state", func(t *testing.T) {
		status, history := f.call(t, "status"), f.call(t, "history")
		heard := f.call(t, "history", f.take.Ref)
		result := f.apply(t, "read-editorial-status", fmt.Sprintf(`
report(project.status(scene="01"))
report(project.history(target=%q))
report(project.issues())
report(project.proposals())
`, f.take.Ref))
		readWorkingCommit(t, result, f.current, stagedReason, false)
		assertEquivalentWorkflowResults(t, status, f.call(t, "status"))
		assertEquivalentWorkflowResults(t, history, f.call(t, "history"))
		assertEquivalentWorkflowResults(t, heard, f.call(t, "history", f.take.Ref))
		assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
		if issues := readIssueList(t, f.current, f.call(t, "issues")); len(issues) != 0 {
			t.Errorf("query-only run recorded issues: %+v", issues)
		}
	})
}

func Test_CUE_105_IssueVerificationAndFrozenComparisonsAreQueryable(t *testing.T) {
	f := newStagePerformance(t)
	other := f.addOtherScene(t)
	accepted := f.choose(t, f.fileIssue(t, f.take, "z-wording", 600, 650), "accept", "agent", "delegated")
	check := verificationEvidence(f.take, accepted.analysisSpan, "pass", "The words are intelligible in context.")
	assertLedgerSuccess(t, f.call(t, verifyIssueArgs(accepted, check.Outcome, check.Ref, check.analysisSpan, check.Evidence)...), f.current)
	repair := f.choose(t, f.fileIssue(t, other, "a-interruption", 220, 250), "edit", "agent", "delegated")

	const script = `
def compare():
    scene = project.scene("02")
    base = scene.edit.audio
    for pause in [40, 80]:
        option = scene.candidate(label="Pause %d ms" % pause, edit=base.replace(200, 300, audio.silence(pause)), issue="a-interruption")
        option.listen(180, 420)
        option.propose()
compare()
`
	saved := readFrozenRun(t, frozenRun(t, f, script, "--propose", "-"), f.current, f.now, 2)
	before := snapshotTree(t, f.root)

	t.Run("issues and verification", func(t *testing.T) {
		result := f.run(t, f.now, `
report(project.issues())
report(project.issues(scene="01", target="issue:z-wording"))
report(project.issues(scene="02"))
report(project.history(target="issue:z-wording"))
`)
		reports := editorialReports(t, f, result, 4)
		assertEditorialFields(t, reports[0], f.call(t, "issues").body, "issues")
		for _, item := range []struct {
			index int
			id    string
		}{{1, accepted.ID}, {2, repair.ID}} {
			issues := editorialField[[]json.RawMessage](t, reports[item.index], "issues")
			if len(issues) != 1 {
				t.Fatalf("expected only issue %s, got %s", item.id, reports[item.index])
			}
			assertEditorialFields(t, issues[0], f.call(t, "issues", item.id).body, "id", "scene", "issue_version", "resolution")
			if item.id == accepted.ID {
				got := editorialField[issueVerification](t, issues[0], "verification")
				if got != check {
					t.Errorf("verification = %+v, want %+v", got, check)
				}
			}
		}
		assertEditorialFields(t, reports[3], f.call(t, "history", "issue:"+accepted.ID).body, "history")
	})

	t.Run("proposal filters and saved comparison evidence", func(t *testing.T) {
		result := f.run(t, f.now, fmt.Sprintf(`
report(project.proposals())
report(project.proposals(scene="01"))
report(project.proposals(scene="02"))
report(project.proposals(target=%q))
`, saved[1].ID))
		reports := editorialReports(t, f, result, 4)
		list := f.call(t, "proposals")
		assertEditorialFields(t, reports[0], list.body, "proposals")
		assertEditorialFields(t, reports[2], list.body, "proposals")
		if got := editorialField[[]frozenSummary](t, reports[1], "proposals"); len(got) != 0 {
			t.Errorf("scene 01 has no alternatives, got %+v", got)
		}
		assertEditorialFields(t, reports[3], f.call(t, "show", saved[1].ID).body,
			"id", "label", "preview_digest", "siblings", "source", "windows", "repairs", "impact", "renderer", "policy", "applicability")
	})

	assertTree(t, f.root, before)
}

func Test_CUE_105_ReviewQueriesUseStagedAudioAndRemapTermTiming(t *testing.T) {
	f := newStagePerformance(t)
	f.current = importTranscript(t, f.current, f.take, transcriptSegment{600, 700, impactLine})
	before := snapshotTree(t, f.root)
	const stage = stagedScene + stagedRepair + "edited = scene.edit.audio\n"
	// The command reads synthetic PCM built independently of the staged edit.
	expected := filepath.Join(t.TempDir(), "expected-edit.wav")
	wav := pcm16WAV(reelRate, 2, f.repairedPCM())
	requireOK(t, os.WriteFile(expected, wav, 0o644))

	t.Run("probe", func(t *testing.T) {
		command := f.call(t, "probe", expected)
		if command.status != 0 {
			t.Fatalf("probe command failed: %s", command.body)
		}
		reports := editorialReports(t, f, f.run(t, f.now, stage+"report(review.probe(edited))\n"), 1)
		assertEditorialFields(t, reports[0], command.body, "digest", "sample_rate", "channels", "frames", "duration_ms", "peak", "downmixed_peak")
	})

	t.Run("analysis with absolute offsets", func(t *testing.T) {
		command := f.call(t, "analyze", expected, "195", "235")
		readSignalAnalysis(t, command)
		reports := editorialReports(t, f, f.run(t, f.now, stage+"report(review.analyze(edited, 195, 235))\n"), 1)
		assertEditorialFields(t, reports[0], command.body, "source_sample_rate", "start_frame", "end_frame", "channel_peaks", "downmixed_peak", "rms", "quiet_spans")
	})

	t.Run("coverage windows reach staged EOF", func(t *testing.T) {
		const tailMS = 20300
		path := filepath.Join(t.TempDir(), "extended-edit.wav")
		// This script extends the uncut take in a fresh working copy.
		pcm := make([]int16, len(f.pcm)+2*tailMS*mixFramesPerMS)
		copy(pcm, f.pcm)
		requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, pcm), 0o644))
		command := f.call(t, "windows", path)
		if command.status != 0 {
			t.Fatalf("windows command failed: %s", command.body)
		}
		script := stagedScene + fmt.Sprintf(`
extended = audio.join([scene.edit.audio, audio.silence(%d)])
scene.set_edit(extended)
report(review.windows(scene.edit.audio))
`, tailMS)
		reports := editorialReports(t, f, f.run(t, f.now, script), 1)
		// The long plan must cover the fractional final millisecond without losing overlap.
		assertEditorialFields(t, reports[0], command.body, "digest")
		got := editorialField[[]analysisSpan](t, reports[0], "plan")
		want := editorialField[[]analysisSpan](t, command.body, "plan")
		if !reflect.DeepEqual(got, want) || len(got) < 2 || got[len(got)-1].EndMS != f.take.DurationMS+tailMS {
			t.Errorf("staged windows = %+v, want %+v through the edited EOF", got, want)
		}
	})

	t.Run("canonical term moves with the splice", func(t *testing.T) {
		raw := readTermReel(t, f.current, f.call(t, "compare", "--term", impactTerm)).Matches
		if len(raw) != 1 || raw[0].StartMS == nil || raw[0].EndMS == nil {
			t.Fatalf("fixture needs one timed occurrence, got %+v", raw)
		}
		reports := editorialReports(t, f, f.run(t, f.now, stage+fmt.Sprintf(`
report(review.term_matches(%q, scene="01"))
report(review.term_matches(%q, scene="01", audio=edited))
`, impactTerm, impactTerm)), 2)
		got := editorialField[[]termReelMatch](t, reports[0], "matches")
		moved := editorialField[[]termReelMatch](t, reports[1], "matches")
		if !reflect.DeepEqual(got, raw) {
			t.Errorf("raw term matches = %+v, want %+v", got, raw)
		}
		delta := stagedEndMS - stagedStartMS - stagedGapMS
		if len(moved) != 1 || moved[0].glossaryMatch != raw[0].glossaryMatch || moved[0].Occurrence != raw[0].Occurrence ||
			moved[0].StartMS == nil || moved[0].EndMS == nil || moved[0].Timing != "estimated" ||
			moved[0].Stage != "preview" || moved[0].SourceDigest != fmt.Sprintf("%x", sha256.Sum256(wav)) ||
			*moved[0].StartMS != *raw[0].StartMS-delta || *moved[0].EndMS != *raw[0].EndMS-delta {
			t.Errorf("staged term match = %s, want the same canonical occurrence moved %d ms earlier", reports[1], delta)
		}
	})

	assertTree(t, f.root, before)
}

func editorialReports(t *testing.T, f *stagePerformanceFixture, result commandResult, count int) []json.RawMessage {
	t.Helper()
	f.readRun(t, result)
	return workingPreviewReports(t, result, count)
}

func editorialField[T any](t *testing.T, body []byte, field string) T {
	t.Helper()
	var object map[string]json.RawMessage
	requireOK(t, json.Unmarshal(body, &object))
	raw, ok := object[field]
	if !ok {
		t.Fatalf("missing %q in %s", field, body)
	}
	var value T
	requireOK(t, json.Unmarshal(raw, &value))
	return value
}

func assertEditorialFields(t *testing.T, got, want []byte, fields ...string) {
	t.Helper()
	for _, field := range fields {
		assertEditorialValue(t, field, editorialField[json.RawMessage](t, got, field), editorialField[json.RawMessage](t, want, field))
	}
}

func assertEditorialValue(t *testing.T, field string, got, want json.RawMessage) {
	t.Helper()
	var actual, expected any
	requireOK(t, json.Unmarshal(got, &actual))
	requireOK(t, json.Unmarshal(want, &expected))
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("%s = %s, want %s", field, got, want)
	}
}
