package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_095_CandidatesAuditionTheCapturedEditAfterFurtherStaging(t *testing.T) {
	f := newStagePerformance(t)
	issue := f.fileIssue(t, f.take, "signal", 220, 250)
	before := f.call(t, "status", "01")
	result := f.run(t, f.now, pauseCandidates+"compare()\n")
	receipt := f.readRun(t, result, "Pause 25 ms", "Pause 60 ms", "Pause 140 ms")
	wantDurations := []int{1001, 1001, 1001, 901}
	if len(receipt.Reports) != len(wantDurations) {
		t.Fatalf("missing working edit duration reports: %s", result.body)
	}
	for i, want := range wantDurations {
		var got int
		requireOK(t, json.Unmarshal(receipt.Reports[i], &got))
		if got != want {
			t.Errorf("working duration at report %d = %d ms, want %d ms", i, got, want)
		}
	}
	for i, pause := range []int{25, 60, 140} {
		window := pauseWindow(i)
		audition := receipt.Audio[i]
		assertFrozenWindow(t, audition, fmt.Sprintf("Pause %d ms", pause), window)
		assertListenStereo(t, f.export(t, audition.Handle), frozenPCMWindow(pausePCM(f.pcm, pause), window))
	}
	var preview struct{ Candidates []frozenSummary }
	requireOK(t, json.Unmarshal(result.body, &preview))
	for _, candidate := range preview.Candidates {
		if candidate.ID != "" {
			t.Errorf("preview nomination returned a proposal ID: %+v", candidate)
		}
	}
	assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
	assertEquivalentWorkflowResults(t, before, f.call(t, "status", "01"))
	if got := f.issue(t, issue.ID); !reflect.DeepEqual(got, issue) {
		t.Errorf("preview changed the undecided issue: %+v", got)
	}
}

func Test_CUE_096_NominationFailuresLeaveNoPartialComparison(t *testing.T) {
	f := newStagePerformance(t)
	issue := f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "agent", "delegated")
	const first = stagedScene + `
a = scene.edit.audio
first = scene.candidate(label="Short pause", edit=a.replace(200, 300, audio.silence(25)), issue="signal")
first.listen(180, 400)
first.propose()
`
	beforeStatus, beforeIssue := f.call(t, "status", "01"), f.call(t, "issues", issue.ID)
	for _, tc := range []struct {
		name, script, code, guidance string
		args                         []string
	}{
		{"nothing nominated", stagedScene + `unused = scene.candidate(label="Unused", edit=` + stagedAudio + `, issue="signal")`, "", `(?i)nominat|candidate\.propose`, nil},
		{"mixed modes", first, "USAGE", `(?i)apply|propose`, []string{"--propose", "--apply", "--key", "mixed", "--reason", stagedReason, "-"}},
		{"direct apply nomination", first, "", `(?i)propos|nominat`, workingApplyArgs("direct", stagedReason, "-")[1:]},
		{"unbound same-label listen", first + `
long = a.replace(200, 300, audio.silence(60))
second = scene.candidate(label="Long pause", edit=long, issue="signal")
listen(long.clip(180, 400), label="Long pause")
second.propose()
`, "", `(?i)evidence|audition|listen`, nil},
		{"late script failure", first + "report(\"" + discardedReport + "\")\nproject.scene(\"missing-after-nomination\")\n", "SCENE_NOT_FOUND", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := tc.args
			if args == nil {
				args = []string{"--propose", "-"}
			}
			result := frozenRun(t, f, tc.script, args...)
			assertInterviewRejection(t, result)
			if tc.code != "" && result.Error.Code != tc.code {
				t.Errorf("expected %s, got %s", tc.code, result.body)
			}
			if tc.guidance != "" {
				assertWorkflowGuidance(t, result.body, tc.guidance)
			}
			if tc.code == "SCENE_NOT_FOUND" {
				assertHostedRejection(t, result)
				assertSceneErrorSubject(t, result, "missing-after-nomination")
			}
			assertNoHostedReports(t, result)
			assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
			assertEquivalentWorkflowResults(t, beforeStatus, f.call(t, "status", "01"))
			assertEquivalentWorkflowResults(t, beforeIssue, f.call(t, "issues", issue.ID))
		})
	}
}

func Test_CUE_096_AuthorizeEachNomineeAndKeepItsOwnDecision(t *testing.T) {
	f := newStagePerformance(t)
	f.changePolicy(t, "consultative")
	first := f.choose(t, f.fileIssue(t, f.take, "bell", 220, 250), "edit", "producer", "consultative")
	second := f.fileIssue(t, f.take, "reply", 700, 750)
	const fromFirst = stagedScene + `
a = scene.edit.audio
one = scene.candidate(label="Lower the bell", edit=a.replace(200, 300, a.clip(200, 300).gain(-6)), issue="bell")
one.listen(190, 310)
one.propose()
`
	const both = fromFirst + `
two = scene.candidate(label="Lower the reply", edit=a.replace(690, 760, a.clip(690, 760).gain(-6)), issue="reply")
two.listen(680, 780)
two.propose()
`
	before := f.call(t, "status", "01")
	// The first option is authorized. It cannot lend its decision to its sibling.
	rejected := frozenRun(t, f, both, "--propose", "-")
	assertLedgerRejection(t, rejected)
	assertSceneErrorSubject(t, rejected, "issue:"+second.ID)
	assertWorkflowGuidance(t, rejected.body, `(?i)producer|decid|choice`)
	assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
	assertEquivalentWorkflowResults(t, before, f.call(t, "status", "01"))

	second = f.choose(t, second, "edit", "producer", "consultative")
	// An edit that shortens the first interval also affects the later issue.
	shifted := strings.Replace(fromFirst, "a.clip(200, 300).gain(-6)", "audio.silence(25)", 1)
	rejected = frozenRun(t, f, shifted, "--propose", "-")
	assertLedgerRejection(t, rejected)
	assertSceneErrorSubject(t, rejected, "issue:"+second.ID)
	assertProposalCount(t, f.call(t, "proposals"), f.current, 0)

	saved := readFrozenRun(t, frozenRun(t, f, both, "--propose", "-"), f.current, f.now, 2)
	for i, issue := range []editorialIssue{first, second} {
		detail := readFrozenChoice(t, f.call(t, "show", saved[i].ID), f.current)
		if detail.Policy != "consultative" {
			t.Errorf("candidate %q lost its captured policy: %+v", detail.Label, detail)
		}
		assertFrozenRepairs(t, detail, issue)
		window := []analysisSpan{{190, 310}, {680, 780}}[i]
		assertSavedWindows(t, detail, window)
		if got := f.issue(t, issue.ID); !reflect.DeepEqual(got, issue) {
			t.Errorf("saving changed the recorded issue: %+v", got)
		}
	}
	assertProposalCount(t, f.call(t, "proposals"), f.current, 2)

	// The shifted option becomes eligible when it cites both decisions.
	added := readFrozenRun(t, frozenRun(t, f, repairLink(second)+shifted, "--propose", "-"), f.current, f.now, 1)
	assertFrozenRepairs(t, readFrozenChoice(t, f.call(t, "show", added[0].ID), f.current), first, second)
	assertProposalCount(t, f.call(t, "proposals"), f.current, 3)
	earlier := readFrozenChoice(t, f.call(t, "show", saved[0].ID), f.current)
	assertImpactSet(t, "siblings from the first comparison", earlier.Siblings, saved[1].ID)
	assertEquivalentWorkflowResults(t, before, f.call(t, "status", "01"))
}

func Test_CUE_097_ReopenComparisonAndReplayWithoutRecipeOrAuditionCache(t *testing.T) {
	pcm := listenStereoSamples(4300*mixFramesPerMS + 1)
	f := &stagePerformanceFixture{newImmutableClipFixture(t, 48000, 2, pcm), pcm}
	f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "agent", "delegated")
	beforeStatus := f.call(t, "status", "01")
	beforeHistory := f.call(t, "history")
	beforeMaster := f.master(t)
	recipe := filepath.Join(t.TempDir(), "options.star")
	script := pauseCandidates + `
compare(long_window=True)
other = scene.candidate(label="Audition only", edit=base.replace(200, 300, audio.silence(90)), issue="signal")
other.listen(180, 400)
`
	requireOK(t, os.WriteFile(recipe, []byte(script), 0o600))
	saved := readFrozenRun(t, f.call(t, "run", "--propose", recipe), f.current, f.now, 3)
	requireOK(t, os.Remove(recipe))
	f.cache = t.TempDir()

	listed := assertProposalCount(t, f.call(t, "proposals"), f.current, 3)
	for i, pause := range []int{25, 60, 140} {
		detail := readFrozenChoice(t, f.call(t, "show", saved[i].ID), f.current)
		if !reflect.DeepEqual(detail.frozenSummary, listed[i]) ||
			!reflect.DeepEqual(detail.frozenSummary, saved[i]) ||
			detail.Label != fmt.Sprintf("Pause %d ms", pause) || detail.Applicability != "applicable" {
			t.Fatalf("reopened comparison lost option %d: saved %+v, listed %+v, shown %+v", i, saved[i], listed[i], detail.frozenSummary)
		}
		if detail.Base != f.current.Revision || detail.Source.Ref != f.take.Ref || detail.Source.Digest != f.take.Digest ||
			detail.Source.SampleRate != f.take.SampleRate || detail.Source.Frames != f.take.Frames ||
			detail.Renderer.SampleRate != 48000 || detail.Renderer.Channels != 2 ||
			detail.Policy != "delegated" || detail.PreviewDigest == "" {
			t.Errorf("frozen base, source clock, renderer or policy was lost: %+v", detail)
		}
		operations := string(detail.Operations)
		for _, otherPause := range []int{25, 60, 140} {
			line := fmt.Sprintf("Hold for %d ms before replying.", otherPause)
			if hasLine, wantLine := strings.Contains(operations, line), pause == otherPause && pause != 60; hasLine != wantLine {
				t.Errorf("option %q captured the wrong staged line operations: %s", detail.Label, operations)
			}
		}
		if strings.Contains(operations, "The line after capture.") {
			t.Errorf("option %q captured a later line operation: %s", detail.Label, operations)
		}
		fields := []string{"edit"}
		if pause != 60 {
			fields = append(fields, "text")
		}
		assertImpactSet(t, "frozen changed fields", detail.Impact.ChangedFields, fields...)
		assertImpactSet(t, "frozen affected scenes", detail.Impact.AffectedScenes, f.take.Scene)
		var siblings []string
		for j, sibling := range saved {
			if i != j {
				siblings = append(siblings, sibling.ID)
			}
		}
		assertImpactSet(t, "comparison siblings", detail.Siblings, siblings...)
		windows := []analysisSpan{pauseWindow(i)}
		if i == 0 {
			windows = []analysisSpan{{150, 4050}, {4100, 4170}}
		}
		assertSavedWindows(t, detail, windows...)
		assertFrozenPlayback(t, f, detail, pausePCM(pcm, pause), windows)
	}
	assertEquivalentWorkflowResults(t, beforeStatus, f.call(t, "status", "01"))
	assertEquivalentWorkflowResults(t, beforeHistory, f.call(t, "history"))
	if got := f.master(t); got.Ref != beforeMaster.Ref || got.Digest != beforeMaster.Digest {
		t.Errorf("the comparison activated an edit: before %s, after %s", beforeMaster.Ref, got.Ref)
	}

	expiry := time.UnixMilli(saved[1].ExpiresAt)
	expired := readFrozenChoice(t, f.reopen(t, t.TempDir(), expiry, "--project", f.root, "show", saved[1].ID), f.current)
	if expired.ID != saved[1].ID || expired.Applicability != "expired" ||
		expired.PreviewDigest != saved[1].PreviewDigest || len(expired.Siblings) != 2 {
		t.Errorf("expiry must leave the comparison inspectable: %+v", expired)
	}
	expiredList := assertProposalCount(t, f.reopen(t, t.TempDir(), expiry, "--project", f.root, "proposals"), f.current, 3)
	if !reflect.DeepEqual(expiredList[1], expired.frozenSummary) {
		t.Errorf("listing and show disagree about the expired option: %+v and %+v", expiredList[1], expired.frozenSummary)
	}

	f.changePolicy(t, "consultative")
	stale := assertProposalCount(t, f.call(t, "proposals"), f.current, 3)
	for i, row := range stale {
		if row.ID != saved[i].ID || row.Applicability != "stale" {
			t.Errorf("policy change must retain the option and identify stale applicability: %+v", row)
		}
	}
	detail := readFrozenChoice(t, f.call(t, "show", saved[1].ID), f.current)
	if detail.Base != saved[1].Base || detail.Policy != "delegated" || detail.PreviewDigest != saved[1].PreviewDigest {
		t.Errorf("staleness rewrote the frozen comparison: %+v", detail)
	}
	assertFrozenPlayback(t, f, detail, pausePCM(pcm, 60), []analysisSpan{pauseWindow(1)})
}

const pauseCandidates = stagedScene + `
base = scene.edit.audio
line = scene.line("answer")
def compare(long_window=False):
    options = []
    original = line.text
    for pause in [25, 60, 140]:
        label = "Pause %d ms" % pause
        line.set_text(original if pause == 60 else "Hold for %d ms before replying." % pause)
        edit = base.replace(200, 300, audio.silence(pause))
        options.append(scene.candidate(label=label, edit=edit, issue="signal"))
        report(scene.edit.duration_ms)
    line.set_text("The line after capture.")
    scene.set_edit(base.remove(0, 100))
    report(scene.edit.duration_ms)
    for i, candidate in enumerate(options):
        if long_window and i == 0:
            candidate.listen(150, 4050)
            candidate.listen(4100, 4170)
        else:
            candidate.listen(170 + i * 10, 410 + i * 10)
        candidate.propose()
`

func pauseWindow(i int) analysisSpan {
	return analysisSpan{170 + 10*i, 410 + 10*i}
}

func pausePCM(pcm []int16, pause int) []int16 {
	out := slices.Clone(pcm[:2*200*mixFramesPerMS])
	out = append(out, make([]int16, 2*pause*mixFramesPerMS)...)
	return append(out, pcm[2*300*mixFramesPerMS:]...)
}

func frozenPCMWindow(pcm []int16, window analysisSpan) []int16 {
	return pcm[2*window.StartMS*mixFramesPerMS : 2*window.EndMS*mixFramesPerMS]
}

type frozenSummary struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	Base          string   `json:"base"`
	PreviewDigest string   `json:"preview_digest"`
	Previews      []string `json:"previews"`
	ExpiresAt     int64    `json:"expires_at"`
	Applicability string   `json:"applicability"`
}

type frozenRepair struct {
	ID           string `json:"id"`
	IssueVersion string `json:"issue_version"`
	Ref          string `json:"ref"`
	AudioSHA256  string `json:"audio_sha256"`
	analysisSpan
	Resolution issueResolution `json:"resolution"`
}

type frozenChoice struct {
	frozenSummary
	Policy     string          `json:"policy"`
	Operations json.RawMessage `json:"operations"`
	Impact     impactView      `json:"impact"`
	Repairs    []frozenRepair  `json:"repairs"`
	Siblings   []string        `json:"siblings"`
	Source     recordingView   `json:"source"`
	Renderer   struct {
		SampleRate int `json:"sample_rate"`
		Channels   int `json:"channels"`
	} `json:"renderer"`
	Windows []struct {
		ID string `json:"id"`
		hostedAudition
	} `json:"windows"`
}

func frozenRun(t *testing.T, f *stagePerformanceFixture, script string, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"--project", f.root, "run"}, args...)
	status := cue.RunWith(args, strings.NewReader(script), &stdout, &stderr, playbackEnv(f.cache),
		func() time.Time { return f.now }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func readFrozenRun(t *testing.T, result commandResult, current projectIdentity, at time.Time, count int) []frozenSummary {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var receipt struct{ Candidates []frozenSummary }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if len(receipt.Candidates) != count {
		t.Fatalf("expected %d saved candidates, got %s", count, result.body)
	}
	ids := make(map[string]bool)
	for _, candidate := range receipt.Candidates {
		if candidate.ID == "" || ids[candidate.ID] || candidate.Base != current.Revision ||
			candidate.ExpiresAt <= at.UnixMilli() || len(candidate.Previews) == 0 {
			t.Fatalf("invalid saved proposal: %+v", candidate)
		}
		ids[candidate.ID] = true
	}
	return receipt.Candidates
}

func assertProposalCount(t *testing.T, result commandResult, current projectIdentity, count int) []frozenSummary {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var listing struct{ Proposals []frozenSummary }
	requireOK(t, json.Unmarshal(result.body, &listing))
	if len(listing.Proposals) != count {
		t.Fatalf("expected %d listed proposals, got %s", count, result.body)
	}
	return listing.Proposals
}

func readFrozenChoice(t *testing.T, result commandResult, current projectIdentity) frozenChoice {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var choice frozenChoice
	requireOK(t, json.Unmarshal(result.body, &choice))
	return choice
}

func assertFrozenRepairs(t *testing.T, detail frozenChoice, issues ...editorialIssue) {
	t.Helper()
	var want []frozenRepair
	for _, issue := range issues {
		want = append(want, frozenRepair{
			ID: issue.ID, IssueVersion: issue.IssueVersion, Ref: issue.Ref, AudioSHA256: issue.AudioSHA256,
			analysisSpan: issue.analysisSpan, Resolution: *issue.Resolution,
		})
	}
	assertImpactSet(t, "frozen issue decisions and their source windows", detail.Repairs, want...)
}

func assertSavedWindows(t *testing.T, detail frozenChoice, windows ...analysisSpan) {
	t.Helper()
	if len(detail.Windows) != len(windows) || len(detail.Previews) != len(windows) {
		t.Fatalf("option %q must identify all %d windows: %+v", detail.Label, len(windows), detail.Windows)
	}
	for i, window := range windows {
		actual := detail.Windows[i]
		if actual.ID == "" || actual.ID != detail.Previews[i] || actual.Digest != detail.PreviewDigest {
			t.Errorf("window %d is not bound to the preview for %q: %+v", i, detail.Label, actual)
		}
		assertFrozenWindow(t, actual.hostedAudition, detail.Label, window)
	}
}

func assertFrozenWindow(t *testing.T, audition hostedAudition, label string, window analysisSpan) {
	t.Helper()
	if audition.Label != label || audition.StartFrame != window.StartMS*mixFramesPerMS ||
		audition.EndFrame != window.EndMS*mixFramesPerMS || audition.DurationMS != window.EndMS-window.StartMS {
		t.Errorf("expected %q for [%d, %d) ms in the preview clock, got %+v", label, window.StartMS, window.EndMS, audition)
	}
}

func assertFrozenPlayback(t *testing.T, f *stagePerformanceFixture, detail frozenChoice, pcm []int16, windows []analysisSpan) {
	t.Helper()
	args := []string{"listen", detail.ID}
	for _, window := range windows {
		for start := window.StartMS * mixFramesPerMS; start < window.EndMS*mixFramesPerMS; {
			if len(args) == 0 || args[0] != "listen" {
				t.Fatalf("expected playback continuation at frame %d for %q, got %q", start, detail.Label, args)
			}
			result := f.call(t, args...)
			assertLedgerSuccess(t, result, f.current)
			part := readListenResult(t, result)
			if part.Digest != detail.PreviewDigest || part.Label != detail.Label || part.SourceSampleRate != 48000 ||
				part.StartFrame != start || part.EndFrame <= start || part.EndFrame > window.EndMS*mixFramesPerMS ||
				part.EndFrame-start > 3500*mixFramesPerMS {
				t.Fatalf("part of %q at frame %d returned label %q, digest %q and [%d, %d) at %d Hz",
					detail.Label, start, part.Label, part.Digest, part.StartFrame, part.EndFrame, part.SourceSampleRate)
			}
			assertListenStereo(t, listenAudioURL(t, part.AudioURL), pcm[2*start:2*part.EndFrame])
			start, args = part.EndFrame, part.NextArgs
		}
	}
	if len(args) != 0 {
		t.Errorf("playback continued beyond the nominated windows for %q: %q", detail.Label, args)
	}
}
