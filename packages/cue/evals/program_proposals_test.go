package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	proposalOpeningMS = 4200
	proposalClosingMS = 900
	proposalInsertMS  = 120
	proposalMotifMS   = 20
)

func Test_CUE_135_OmittedLinkBlocksWholeProgramAndDisjointEditCanCommit(t *testing.T) {
	f := newProgramProposalFixture(t)
	option := f.option("Short pause", 45, 70, 400, 150, 3800)
	before := f.check(t)
	rejectPlacementApply(t, f.stagePerformanceFixture, "missing-closing-link",
		option.stage()+repairLink(f.issues[0]), "INVALID_REPAIR_LINK", "issue:"+f.issues[1].ID)
	f.assertUnchanged(t, before)

	// This same-length edit changes the first chapter outside both issue ranges.
	f.commit(t, "independent-ending", proposalDisjointEdit)
	after := f.check(t)
	if after.Digest == before.Digest || after.Frames != before.Frames ||
		after.Chapters[0].RenderedDigest == before.Chapters[0].RenderedDigest ||
		after.Chapters[1] != before.Chapters[1] {
		t.Fatalf("disjoint edit should change only the opening audio without moving either chapter: %+v", after.Chapters)
	}
	f.assertIssues(t)

	f.commit(t, "complete-linked-program", option.stage()+f.links())
	if got := f.check(t); got.Digest != option.digest() || got.Chapters[1].StartFrame != option.closingStart*programFramesPerMS {
		t.Fatalf("direct apply with both links did not produce the fixture's expected program: %+v", got)
	}
}

func Test_CUE_135_ComparisonFreezesCompleteProgramsAndIndependentEvidence(t *testing.T) {
	f := newProgramProposalFixture(t)
	first, second := f.alternatives()
	before := f.check(t)
	result := frozenRun(t, f.stagePerformanceFixture, f.comparison(first, second), "--propose", "-")
	saved := readFrozenRun(t, result, f.current, f.now, 2)
	auditions := f.readRun(t, result, first.label, first.label, second.label, second.label)

	for i, option := range []programProposalOption{first, second} {
		detail := f.detail(t, saved[i])
		if detail.Label != option.label || detail.Policy != "delegated" ||
			detail.Applicability != "applicable" || detail.PreviewDigest != option.digest() {
			t.Fatalf("candidate %q lost its label, policy, applicability or exact program identity: %+v", option.label, detail.frozenSummary)
		}
		assertImpactSet(t, "comparison siblings", detail.Siblings, saved[1-i].ID)
		assertImpactSet(t, "affected scenes", detail.Impact.AffectedScenes, "scene:01", "scene:return")
		assertImpactSet(t, "impacted approval", detail.Impact.StaleDecisions, "scene:01")
		if detail.Renderer.SampleRate != 48000 || detail.Renderer.Channels != 2 {
			t.Fatalf("option %q lost its stereo renderer: %+v", option.label, detail.Renderer)
		}
		assertFrozenRepairs(t, detail.frozenChoice, f.issues[:]...)
		assertSavedWindows(t, detail.frozenChoice, option.windows[:]...)
		for w, window := range detail.Windows {
			if window.Clock != "program" {
				t.Errorf("saved window %d for %q has clock %q, want program", w+1, option.label, window.Clock)
			}
			assertListenStereo(t, f.export(t, auditions.Audio[2*i+w].Handle), frozenPCMWindow(option.pcm, option.windows[w]))
		}
		f.assertOperations(t, detail, option)
	}
	f.assertUnchanged(t, before)
	listed := assertProposalCount(t, f.call(t, "proposals"), f.current, 2)
	if !reflect.DeepEqual(listed, saved) {
		t.Errorf("reopened proposal listing = %+v, want %+v", listed, saved)
	}
}

func Test_CUE_135_InvalidProgramNomineeCannotSaveAnEarlierValidSibling(t *testing.T) {
	f := newProgramProposalFixture(t)
	first, second := f.alternatives()
	before := f.check(t)
	good := f.links() + first.stage() + first.capture("first") + first.nominate("first")
	bothWindows := second.capture("invalid") + second.nominate("invalid")
	// The closing remedy superseded this version without changing its audio or range.
	staleClosing := f.issues[1]
	staleClosing.IssueVersion = staleClosing.Resolution.BasedOn
	for _, test := range []struct {
		name, prefix, invalid, code, subject, guidance string
	}{
		{
			name: "missing link", prefix: repairLink(f.issues[0]),
			invalid: second.stage() + bothWindows, code: "INVALID_REPAIR_LINK", subject: f.issues[1].ID,
		},
		{
			name: "stale closing link with both windows", prefix: repairLink(f.issues[0]) + repairLink(staleClosing),
			invalid: second.stage() + bothWindows, code: "STALE_ISSUE_VERSION", subject: staleClosing.ID,
		},
		{
			name: "missing own window", prefix: good,
			invalid: second.stage() + second.capture("invalid") + second.listen("invalid", 0) + fmt.Sprintf(
				"listen(p.render().clip(%d, %d), label=%q)\ninvalid.propose()\n",
				second.windows[1].StartMS, second.windows[1].EndMS, second.label),
			guidance: `(?i)window|listen|evidence|cover`,
		},
		{
			name: "unrelated window", prefix: good,
			invalid: second.stage() + second.capture("invalid") + second.listen("invalid", 0) + fmt.Sprintf(
				"invalid.listen(%d, %d)\ninvalid.propose()\n", second.closingStart+40, second.closingStart+80),
			guidance: `(?i)window|evidence|cover`,
		},
		{
			name: "unrelated link", prefix: repairLink(f.issues[1]),
			invalid: proposalDisjointEdit + second.capture("invalid") + second.listen("invalid", 0) + "invalid.propose()\n",
			code:    "INVALID_REPAIR_LINK", subject: f.issues[1].ID,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := frozenRun(t, f.stagePerformanceFixture, test.prefix+test.invalid, "--propose", "-")
			assertRepairRejection(t, result)
			if test.code != "" {
				assertPlaybackFailure(t, result, test.code)
				assertSceneErrorSubject(t, result, "issue:"+test.subject)
			}
			if test.guidance != "" {
				assertWorkflowGuidance(t, result.body, test.guidance)
			}
			assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
			f.assertUnchanged(t, before)
		})
	}

	// The sibling captures both links, but a late error must still roll back
	// its valid nomination along with the rest of the comparison.
	late := frozenRun(t, f.stagePerformanceFixture, good+second.stage()+bothWindows+
		"project.scene(\"missing-after-program-nomination\")\n", "--propose", "-")
	assertPlaybackFailure(t, late, "SCENE_NOT_FOUND")
	assertSceneErrorSubject(t, late, "missing-after-program-nomination")
	assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
	f.assertUnchanged(t, before)
}

func Test_CUE_136_ColdPlaybackAndApplyKeepBothVerificationRangesIndependent(t *testing.T) {
	f := newProgramProposalFixture(t)
	first, selected := f.alternatives()
	baseline := f.render(t)
	options := readFrozenRun(t, frozenRun(t, f.stagePerformanceFixture, f.comparison(first, selected),
		"--propose", "-"), f.current, f.now, 2)

	// A new process with an empty audition cache can replay both choices even
	// while the retained source for the second issue differs from its pin.
	f.cache = t.TempDir()
	func() {
		original := pcm16WAV(48000, 2, f.closing)
		changed := slices.Clone(original)
		changed[len(changed)-1] ^= 1
		defer replaceFrozenMedia(t, f.root, original, changed)()
		assertFrozenPlayback(t, f.stagePerformanceFixture, f.detail(t, options[0]).frozenChoice, first.pcm, first.windows[:])
		assertFrozenPlayback(t, f.stagePerformanceFixture, f.detail(t, options[1]).frozenChoice, selected.pcm, selected.windows[:])
		result := f.call(t, frozenApplyArgs(options[1].ID)...)
		assertFrozenApplyRejection(t, result, `(?i)stale|evidence|source|digest`)
		assertLedgerSuccess(t, f.call(t, "status"), f.current)
	}()
	if got := f.check(t); got.Digest != baseline.Digest {
		t.Fatalf("apply with changed evidence replaced the program: %s", got.Digest)
	}
	f.assertIssues(t)

	receipt := f.applyChoice(t, options[1])
	committed := f.render(t)
	if committed.Digest != options[1].PreviewDigest || committed.Digest == options[0].PreviewDigest ||
		committed.Manifest.Chapters[1].StartFrame != selected.closingStart*programFramesPerMS {
		t.Fatalf("committed program differs from the selected comparison member: %+v", committed.Manifest)
	}
	output := filepath.Join(t.TempDir(), "selected-program.wav")
	assertLedgerSuccess(t, f.call(t, "export", committed.Ref, output), f.current)
	wav := assertMixWAVDigest(t, mixArtifact{Digest: committed.Digest}, output)
	assertListenStereo(t, wav, selected.pcm)
	_, _, finalPCM := readListenWAV(t, wav)
	assertFrozenPlayback(t, f.stagePerformanceFixture, f.detail(t, options[1]).frozenChoice, finalPCM, selected.windows[:])
	rejected := f.call(t, frozenApplyArgs(options[0].ID)...)
	assertPlaybackFailure(t, rejected, "PROPOSAL_SIBLING_SELECTED")
	assertFrozenApplyRejection(t, rejected, `(?i)sibling|comparison|selected`)
	assertFrozenChoiceHistory(t, f.stagePerformanceFixture, options[1], receipt)
	status := f.call(t, "status")
	readApproval(t, f.current, status, "scene:01", "stale")
	readApproval(t, f.current, status, "scene:return", "approved")

	opening, ref := f.pending(t, selected, 0, nil)
	closing := f.issue(t, f.issues[1].ID)
	const evidence = "The revised timing leaves the line clear and the cue distinct."
	wrongChapter := committed.ChapterArtifacts["return"].Ref
	if wrongChapter == "" {
		t.Fatal("render did not expose the other chapter's artifact")
	}
	for _, test := range []struct {
		name, ref, code string
		span            analysisSpan
	}{
		{"wrong chapter", wrongChapter, "VERIFICATION_RESULT_UNAVAILABLE", closing.analysisSpan},
		{"unrelated interval", ref, "INVALID_ISSUE_RANGE", selected.repairRanges[1]},
		{"stale program render", baseline.Ref, "VERIFICATION_RESULT_UNAVAILABLE", selected.repairRanges[0]},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := f.call(t, verifyIssueArgs(opening, "pass", test.ref, test.span, evidence)...)
			assertPlaybackFailure(t, result, test.code)
			assertSceneErrorSubject(t, result, test.ref)
		})
	}
	if got := f.issue(t, opening.ID); !reflect.DeepEqual(got, opening) {
		t.Fatalf("rejected verification changed the opening issue: %+v", got)
	}
	result := f.call(t, verifyIssueArgs(opening, "pass", ref, selected.repairRanges[0], evidence)...)
	assertLedgerSuccess(t, result, f.current)
	var passed issueOutcome
	requireOK(t, json.Unmarshal(result.body, &passed))
	if passed.ID != opening.ID || passed.Verification.Ref != ref || passed.Verification.AudioSHA256 != committed.Digest ||
		passed.Verification.analysisSpan != selected.repairRanges[0] || passed.Verification.Outcome != "pass" ||
		passed.Verification.Actor != "agent" || passed.Verification.Evidence != evidence {
		t.Fatalf("verification lost the selected result, listener or range: %s", result.body)
	}
	if got := f.issue(t, opening.ID); got.IssueVersion == opening.IssueVersion {
		t.Error("the verified issue did not advance its version")
	}
	remaining, _ := f.pending(t, selected, 1, []issueOutcome{passed})
	if !reflect.DeepEqual(remaining, closing) {
		t.Fatalf("verifying %s changed the other issue's pending version or resolution: %+v", opening.ID, remaining)
	}

	// A retry after a later content revision returns its historical receipt.
	f.commit(t, "title-after-selection", `project.brief.update(title="After the signal")`)
	retry := f.call(t, "apply", options[1].ID, "--reason", "Recover the prior selection receipt.")
	assertLedgerSuccess(t, retry, f.current)
	if got := decodeFrozenApplyReceipt(t, retry); got != receipt || f.check(t).Digest != committed.Digest {
		t.Fatalf("retry changed the receipt or final program: %+v", got)
	}
	f.pending(t, selected, 1, []issueOutcome{passed})
}

func Test_CUE_136_PolicyChangeBlocksAnOtherwiseApplicableProgramChoice(t *testing.T) {
	f := newProgramProposalFixture(t)
	first, second := f.alternatives()
	before := f.check(t)
	saved := readFrozenRun(t, frozenRun(t, f.stagePerformanceFixture, f.comparison(first, second),
		"--propose", "-"), f.current, f.now, 2)
	f.changePolicy(t, "consultative")
	result := f.call(t, frozenApplyArgs(saved[0].ID)...)
	assertPlaybackFailure(t, result, "PROPOSAL_POLICY_CHANGED")
	assertFrozenApplyRejection(t, result, `(?i)policy|producer`)
	assertLedgerSuccess(t, f.call(t, "status"), f.current)
	if got := f.check(t); got.Digest != before.Digest || !slices.Equal(got.Chapters, before.Chapters) {
		t.Fatalf("policy rejection replaced part of the live program: %+v", got.Chapters)
	}
	for _, issue := range f.issues {
		if got := f.issue(t, issue.ID); got.IssueVersion == issue.IssueVersion || got.Resolution != nil {
			t.Errorf("the old choice must require fresh authority for %s: %+v", issue.ID, got)
		}
	}
}

type programProposalFixture struct {
	*stagePerformanceFixture
	opening, closing, motif []int16
	issues                  [2]editorialIssue
}

const proposalDisjointEdit = `
scene = project.scene("01")
a = scene.edit.audio
scene.set_edit(a.replace(4100, 4120, audio.silence(20)))
`

func newProgramProposalFixture(t *testing.T) programProposalFixture {
	t.Helper()
	opening := recurringSignal(42, proposalOpeningMS)
	closing := recurringSignal(71, proposalClosingMS)
	motif := slices.Repeat([]int16{700, -1100}, proposalMotifMS*programFramesPerMS)
	host := &stagePerformanceFixture{immutableClipFixture: newImmutableClipFixture(t, 48000, 2, opening)}
	doc := showBookScene(t, host.current, "scene:01", "--project", host.root).sceneDocument
	doc.Title = "Return through the gate"
	host.current = assertSceneWrite(t, host.current,
		host.call(t, "import", "scene", sceneInput(t, doc), "--id", "return"))
	var take recordingView
	input := programWAV(t, closing)
	host.current, take = importRecording(t, host.current, input, "return", "performance", "return-reading", "--project", host.root)
	requireOK(t, os.Remove(input))
	host.current = assertSceneWrite(t, host.current, host.call(t, "sound", "motif", programWAV(t, motif)))
	call := func(args ...string) commandResult { return host.call(t, args...) }
	for _, target := range []string{"voice:dispatcher", "script:01", host.take.Ref, "scene:01", "script:return", take.Ref, "scene:return"} {
		approveTarget(t, host.current, call, target)
	}
	f := programProposalFixture{stagePerformanceFixture: host, opening: opening, closing: closing, motif: motif}
	f.issues[0] = f.choose(t, f.fileIssue(t, host.take, "opening-cue", 200, 245), "edit", "agent", "delegated")
	f.issues[1] = f.choose(t, f.fileIssue(t, take, "return-cue", 395, 445), "edit", "agent", "delegated")
	return f
}

type programProposalOption struct {
	label, closingPin     string
	pause, gap, placement int
	closingStart          int
	windows, repairRanges [2]analysisSpan
	pcm                   []int16
}

func (f programProposalFixture) option(label string, pause, gap, placement, windowStart, windowEnd int) programProposalOption {
	closingStart := proposalOpeningMS + pause + gap
	pcm := make([]int16, 2*(closingStart+proposalClosingMS)*programFramesPerMS)
	cut := 2 * proposalInsertMS * programFramesPerMS
	copy(pcm, f.opening[:cut])
	copy(pcm[cut+2*pause*programFramesPerMS:], f.opening[cut:])
	copy(pcm[2*closingStart*programFramesPerMS:], f.closing)
	for i, sample := range f.motif {
		pcm[2*(closingStart+placement)*programFramesPerMS+i] += sample
	}
	return programProposalOption{
		label: label, closingPin: f.issues[1].AudioSHA256, pause: pause, gap: gap, placement: placement, closingStart: closingStart,
		windows: [2]analysisSpan{{windowStart, windowEnd}, {closingStart + 370, closingStart + 490}},
		repairRanges: [2]analysisSpan{
			{f.issues[0].StartMS + pause, f.issues[0].EndMS + pause},
			{closingStart + f.issues[1].StartMS, closingStart + f.issues[1].EndMS},
		},
		pcm: pcm,
	}
}

func (f programProposalFixture) alternatives() (programProposalOption, programProposalOption) {
	return f.option("Short pause", 45, 70, 400, 150, 3800),
		f.option("Long pause", 80, 110, 415, 155, 3840)
}

func (o programProposalOption) digest() string { return voiceSampleDigest(pcm16WAV(48000, 2, o.pcm)) }

func (o programProposalOption) stage() string {
	return assemblyDraft + fmt.Sprintf(`
scene = project.scene("01")
a = scene.take("performance").audio
scene.set_edit(a.insert(%d, audio.silence(%d)))
edit["gap_before_ms"] = {"return": %d}
edit["dry_pins"] = {"return": %q}
edit["placements"] = [{"id": "arrival", "sound_id": "motif", "chapter": "return", "offset_ms": %d}]
p.set_edit(edit)
`, proposalInsertMS, o.pause, o.gap, o.closingPin, o.placement)
}

func (o programProposalOption) capture(name string) string {
	return fmt.Sprintf("%s = project.candidate(label=%q)\n", name, o.label)
}

func (o programProposalOption) listen(name string, window int) string {
	span := o.windows[window]
	return fmt.Sprintf("%s.listen(%d, %d)\n", name, span.StartMS, span.EndMS)
}

func (o programProposalOption) nominate(name string) string {
	return o.listen(name, 0) + o.listen(name, 1) + name + ".propose()\n"
}

func (f programProposalFixture) links() string {
	return repairLink(f.issues[0]) + repairLink(f.issues[1])
}

func (f programProposalFixture) comparison(first, second programProposalOption) string {
	// Both candidates must use their captured state when heard even after the
	// working copy has changed again.
	later := f.option("Unselected working state", 95, 130, 425, 150, 3800)
	return f.links() + first.stage() + first.capture("first") + second.stage() + second.capture("second") +
		later.stage() + first.nominate("first") + second.nominate("second")
}

type programProposalDetail struct {
	frozenChoice
	Windows []struct {
		Clock string `json:"clock"`
	} `json:"windows"`
}

func (f programProposalFixture) detail(t *testing.T, option frozenSummary) programProposalDetail {
	t.Helper()
	result := f.call(t, "show", option.ID)
	detail := programProposalDetail{frozenChoice: readFrozenChoice(t, result, f.current)}
	requireOK(t, json.Unmarshal(result.body, &detail))
	return detail
}

func (f programProposalFixture) assertOperations(t *testing.T, detail programProposalDetail, option programProposalOption) {
	t.Helper()
	var ops struct {
		Program struct {
			Order       []string          `json:"order"`
			GapBeforeMS map[string]int    `json:"gap_before_ms"`
			DryPins     map[string]string `json:"dry_pins"`
			Placements  []struct {
				ID       string `json:"id"`
				SoundID  string `json:"sound_id"`
				Chapter  string `json:"chapter"`
				OffsetMS int    `json:"offset_ms"`
			} `json:"placements"`
		} `json:"program"`
		Performance map[string]struct {
			Frames int           `json:"frames"`
			Source recordingView `json:"source"`
		} `json:"performance"`
	}
	requireOK(t, json.Unmarshal(detail.Operations, &ops))
	p, edit := ops.Program, ops.Performance["01"]
	if !slices.Equal(p.Order, []string{"01", "return"}) || p.GapBeforeMS["return"] != option.gap ||
		p.DryPins["return"] != option.closingPin || len(p.Placements) != 1 ||
		p.Placements[0].ID != "arrival" || p.Placements[0].SoundID != "motif" ||
		p.Placements[0].Chapter != "return" || p.Placements[0].OffsetMS != option.placement ||
		len(ops.Performance) != 1 || edit.Frames != (proposalOpeningMS+option.pause)*programFramesPerMS ||
		edit.Source.Ref != f.take.Ref || edit.Source.Digest != f.take.Digest {
		t.Fatalf("option %q lost its order, gap, placement, pins or scene edit: %s", option.label, detail.Operations)
	}
}

func (f programProposalFixture) check(t *testing.T) programManifest {
	t.Helper()
	result := f.call(t, "program", "--check")
	assertLedgerSuccess(t, result, f.current)
	var manifest programManifest
	requireOK(t, json.Unmarshal(result.body, &manifest))
	return manifest
}

func (f programProposalFixture) render(t *testing.T) programRender {
	t.Helper()
	result := f.call(t, "render", "program")
	assertLedgerSuccess(t, result, f.current)
	var render programRender
	requireOK(t, json.Unmarshal(result.body, &render))
	if render.Ref == "" || render.Digest == "" || render.Manifest.Digest != render.Digest ||
		len(render.Manifest.Chapters) != 2 {
		t.Fatalf("expected exportable stereo program with two chapters, got %s", result.body)
	}
	return render
}

func (f programProposalFixture) assertUnchanged(t *testing.T, before programManifest) {
	t.Helper()
	if after := f.check(t); !reflect.DeepEqual(after, before) {
		t.Fatalf("program changed from %+v to %+v", before, after)
	}
	f.assertIssues(t)
}

func (f programProposalFixture) assertIssues(t *testing.T) {
	t.Helper()
	for _, want := range f.issues {
		if got := f.issue(t, want.ID); !reflect.DeepEqual(got, want) {
			t.Errorf("issue %s changed without a verification: %+v", want.ID, got)
		}
	}
}

func (f programProposalFixture) pending(t *testing.T, option programProposalOption, index int, outcomes []issueOutcome) (editorialIssue, string) {
	t.Helper()
	issue := f.issue(t, f.issues[index].ID)
	next := f.call(t, "next")
	assertLedgerSuccess(t, next, f.current)
	var handoff struct {
		issueHandoff
		Task   string `json:"task"`
		Window struct {
			Ref        string `json:"ref"`
			Clock      string `json:"clock"`
			SampleRate int    `json:"sample_rate"`
			reviewFrames
		} `json:"verification_window"`
	}
	requireOK(t, json.Unmarshal(next.body, &handoff))
	target := option.repairRanges[index]
	start, end := target.StartMS*programFramesPerMS, target.EndMS*programFramesPerMS
	if issue.Resolution == nil || handoff.Window.Ref == "" || handoff.Window.Clock != "program" ||
		handoff.Window.SampleRate != 48000 || handoff.Window.reviewFrames != (reviewFrames{start, end}) ||
		!strings.Contains(handoff.Task, issue.ID) || !strings.Contains(handoff.Task, issue.IssueVersion) ||
		!slices.Equal(handoff.IssueOutcomes, outcomes) || len(handoff.NextArgs) == 0 {
		t.Fatalf("next must identify the check for %s version %s on program frames [%d, %d), got %s",
			issue.ID, issue.IssueVersion, start, end, next.body)
	}
	result := f.call(t, handoff.NextArgs...)
	assertLedgerSuccess(t, result, f.current)
	playback := readListenResult(t, result)
	if playback.Digest != option.digest() || playback.SourceSampleRate != 48000 || playback.StartFrame > start || playback.EndFrame < end {
		t.Fatalf("handoff playback missed %s at [%d, %d): digest %s, %d Hz, frames [%d, %d)",
			issue.ID, start, end, playback.Digest, playback.SourceSampleRate, playback.StartFrame, playback.EndFrame)
	}
	_, _, samples := readListenWAV(t, listenAudioURL(t, playback.AudioURL))
	if len(samples) == 0 {
		t.Errorf("handoff returned no playable samples for %s", issue.ID)
	}
	return issue, handoff.Window.Ref
}
