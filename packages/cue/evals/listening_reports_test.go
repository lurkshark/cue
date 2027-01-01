package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type listeningSegment struct {
	Label  string
	Reel   listeningRange `json:"reel_range"`
	Source listeningRange `json:"source_range"`
	GainDB *float64       `json:"gain_db"`
}

func listenScript(t *testing.T, root, code string, files ...string) (commandResult, []listeningAudio, []savedChange) {
	t.Helper()
	result := runRecordingScript(t, root, "", code, files...)
	preview := decodePreview(t, result)
	var entries []listeningAudio
	for _, raw := range preview.Audio {
		var entry listeningAudio
		requireOK(t, json.Unmarshal(raw, &entry))
		entries = append(entries, entry)
	}
	if len(preview.Reports) != 0 {
		t.Fatalf("a listening-only report must use the audio array, got %s", result.body)
	}
	return result, entries, preview.Changes
}

func oneListeningEntry(t *testing.T, root, code string, files ...string) listeningAudio {
	t.Helper()
	result, audio, changes := listenScript(t, root, code, files...)
	if len(audio) != 1 || len(changes) != 0 {
		t.Fatalf("the script must only return its one requested audio clip, got %s", result.body)
	}
	return audio[0]
}

func listenInStereo(t *testing.T, root string, entry listeningAudio) listeningWAV {
	t.Helper()
	return playbackWAV(t, listenAt(t, root, previewTime, entry.ID, "--stereo").Audio)
}

func Test_CUE_457_ReelPreservesOrderedSamplesGapsAndSourceWindows(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	first := writeListeningSignal(t, dir, "first.wav", 48000, 2, 48*180, func(frame, channel int) int16 { return int16(1000 + frame%83 + 101*channel) })
	second := writeListeningSignal(t, dir, "second.wav", 48000, 2, 48*180, func(frame, channel int) int16 { return int16(-4000 + frame%57 + 199*channel) })
	entry := oneListeningEntry(t, "", `first = files["first"].audio.clip(35, 75)
second = files["second"].audio.clip(100, 150)
listen(review.reel([second, first, second.clip(5, 17)], labels=["Second", "First", "Again"]), label="Review order")`, "first="+first, "second="+second)
	assertListeningEntry(t, entry, clipRange(0, 462), "")
	if entry.Label != "Review order" || len(entry.Segments) != 3 {
		t.Fatalf("reel must return the requested label and three mapped segments, got %+v", entry)
	}
	wantLabels := []string{"Second", "First", "Again"}
	wantReel := []listeningRange{clipRange(0, 50), clipRange(230, 270), clipRange(450, 462)}
	wantSource := []listeningRange{clipRange(100, 150), clipRange(35, 75), clipRange(105, 117)}
	for i, segment := range entry.Segments {
		if segment.Label != wantLabels[i] || segment.Reel != wantReel[i] || segment.Source != wantSource[i] {
			t.Errorf("segment %d = %+v, want label %q, reel %+v and source %+v", i, segment, wantLabels[i], wantReel[i], wantSource[i])
		}
	}
	wav := listenInStereo(t, "", entry)
	assertWAVShape(t, wav, 48000, 2, 48*462)
	wantPCM := make([]int16, 2*48*462)
	for i, clip := range []struct {
		path, start, end string
	}{{second, "100", "150"}, {first, "35", "75"}, {second, "105", "117"}} {
		page := listenAt(t, "", previewTime, clip.path, "--stereo", "--start", clip.start, "--end", clip.end)
		copy(wantPCM[2*wantReel[i].StartFrame:], playbackWAV(t, page.Audio).PCM)
	}
	assertSamples(t, wav.PCM, wantPCM)
}

func Test_CUE_458_ScriptAudioReplaysWithoutApplyingItsChange(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	dir := t.TempDir()
	stagedSample := func(frame, channel int) int16 { return int16(700 + frame/2 + channel*87) }
	otherSample := func(frame, channel int) int16 { return int16(-1900 + frame + channel*59) }
	path := writeListeningSignal(t, dir, "uncommitted.wav", 48000, 2, 48*200, stagedSample)
	other := writeListeningSignal(t, dir, "other.wav", 48000, 2, 48*30, otherSample)
	initial := callScript(t, root, "", previewTime, "", "next").projectIdentity
	result, entries, changes := listenScript(t, root, `input = files["source"].audio
staged = project.scene("07").add_take("performance", input, id="uncommitted")
unused = input.clip(0, 10)
listen(staged.audio.clip(83, 111), label="Staged middle")
listen(files["other"].audio.clip(5, 14), label="Named opening")`, "source="+path, "other="+other)
	if len(entries) != 2 || len(changes) != 1 || result.projectIdentity != initial {
		t.Fatalf("expected only the two requested clips and an unapplied change, got %s", result.body)
	}
	for i, want := range []struct {
		label    string
		from, to int
		sample   func(frame, channel int) int16
	}{{"Staged middle", 83, 111, stagedSample}, {"Named opening", 5, 14, otherSample}} {
		entry := entries[i]
		assertListeningEntry(t, entry, clipRange(want.from, want.to), "")
		if entry.Label != want.label {
			t.Errorf("returned label %q, want %q", entry.Label, want.label)
		}
		original := playbackWAV(t, entry)
		assertWAVShape(t, original, 16000, 1, 16*(want.to-want.from))
		// Convert an independently cropped fixture in the same default playback format.
		excerpt := writeListeningSignal(t, dir, fmt.Sprintf("excerpt-%d.wav", i), 48000, 2, 48*(want.to-want.from),
			func(frame, channel int) int16 { return want.sample(48*want.from+frame, channel) })
		expected := playbackWAV(t, listenAt(t, root, previewTime, excerpt).Audio)
		assertSamples(t, original.PCM, expected.PCM)
		if i == 0 {
			requireOK(t, os.Remove(path))
		}
		replayed := decodeListeningPage(t, callInNewProcess(t, root, previewTime.Add(time.Second), "listen", entry.ID))
		assertSamples(t, playbackWAV(t, replayed.Audio).PCM, original.PCM)
		if replayed.Audio.Stage != entry.Stage || replayed.Audio.span() != entry.span() || replayed.Audio.Label != entry.Label {
			t.Errorf("reopen changed clip metadata: %+v then %+v", entry, replayed.Audio)
		}
	}
	if got := evalAt[[]json.RawMessage](t, root, previewTime, "project.takes"); len(got) != 0 {
		t.Errorf("replay committed the auditioned take: %s", got)
	}
	if got := evalAt[savedChange](t, root, previewTime, changeExpr(changes[0].ID)); got.State != "pending" {
		t.Errorf("replay altered the unapplied change: %+v", got)
	}
}

func Test_CUE_459_CompareUsesTheSamePassageAndReportsLevelMatch(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	before := writeListeningSignal(t, dir, "before.wav", 48000, 2, 48*220, func(frame, channel int) int16 {
		if frame < 48*75 || frame >= 48*125 {
			return 25000
		}
		return [2]int16{4000, 1000}[channel]
	})
	after := writeListeningSignal(t, dir, "after.wav", 48000, 2, 48*220, func(frame, channel int) int16 {
		if frame < 48*75 || frame >= 48*125 {
			return -20000
		}
		return [2]int16{-2000, -8000}[channel]
	})
	const compare = `listen(review.compare(files["before"].audio, files["after"].audio, start_ms=75, end_ms=125%s), label="Same passage")`
	for _, test := range []struct {
		name, option string
		after        string
		peaks        [2]int
		samples      [2][2]int
	}{
		{"unmatched", "", after, [2]int{4000, 8000}, [2][2]int{{4000, 1000}, {-2000, -8000}}},
		{"matched", ", match_levels=True", after, [2]int{4000, 8000}, [2][2]int{{16423, 4106}, {-4106, -16423}}},
		{"silence", ", match_levels=True", writeListeningSignal(t, dir, "silent.wav", 48000, 2, 48*220, func(_, _ int) int16 { return 0 }), [2]int{4000, 0}, [2][2]int{{16423, 4106}, {0, 0}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := oneListeningEntry(t, "", fmt.Sprintf(compare, test.option), "before="+before, "after="+test.after)
			if len(entry.Segments) != 2 || !strings.EqualFold(entry.Segments[0].Label, "before") || !strings.EqualFold(entry.Segments[1].Label, "after") {
				t.Fatalf("compare must label the before and after passages in order, got %+v", entry.Segments)
			}
			wav := listenInStereo(t, "", entry)
			assertWAVShape(t, wav, 48000, 2, 48*280)
			for i, segment := range entry.Segments {
				if segment.Source != clipRange(75, 125) {
					t.Errorf("segment %q has source %+v, want the original 75–125 ms passage", segment.Label, segment.Source)
				}
				for frame := 48 * (i * 230); frame < 48*(i*230+50); frame++ {
					for channel := range 2 {
						if math.Abs(float64(int(wav.PCM[frame*2+channel])-test.samples[i][channel])) > 2 {
							t.Fatalf("%s frame %d channel %d = %d, want %d", segment.Label, frame, channel, wav.PCM[frame*2+channel], test.samples[i][channel])
						}
					}
				}
				if test.option != "" {
					var want float64
					if peak := test.peaks[i]; peak != 0 {
						want = -6 - 20*math.Log10(float64(peak)/32768)
					}
					if segment.GainDB == nil || math.IsNaN(*segment.GainDB) || math.Abs(*segment.GainDB-want) > 0.02 {
						t.Errorf("segment %q must report applied gain of %.3f dB, got %+v", segment.Label, want, segment)
					}
				}
			}
		})
	}
}

type heardReport struct {
	listeningRange
	ID, Ref, Stage, Note, Actor, Digest string
	Source                              json.RawMessage
	Range                               *listeningRange
	AudioID                             string `json:"audio_id"`
	Reported                            bool
	WithdrawnReason                     string `json:"withdrawn_reason"`
	Reason                              string
}

func (r heardReport) span() listeningRange {
	if r.Range != nil {
		return *r.Range
	}
	return r.listeningRange
}

func decodeHeardReport(t *testing.T, result commandResult) heardReport {
	t.Helper()
	output := successJSON[struct{ Report heardReport }](t, result)
	if output.Report.ID != "" {
		return output.Report
	}
	return successJSON[heardReport](t, result)
}

func attestHeard(t *testing.T, root string, now time.Time, id, note string) (commandResult, heardReport) {
	t.Helper()
	result := callScript(t, root, "", now, "", "attest", "heard", id, "--note", note)
	got := decodeHeardReport(t, result)
	if got.ID == "" || got.Note != note {
		t.Fatalf("heard report must return its ID and exact note, got %s", result.body)
	}
	return result, got
}

func withdrawHeard(t *testing.T, root string, now time.Time, id, reason string) (commandResult, heardReport) {
	t.Helper()
	result := callScript(t, root, "", now, "", "attest", "heard", id, "--withdraw", "--reason", reason)
	return result, decodeHeardReport(t, result)
}

func reportsAt(t *testing.T, root string, now time.Time) []heardReport {
	t.Helper()
	return evalAt[[]heardReport](t, root, now, "project.reports")
}

type listeningCoverage struct {
	Ref, Stage, Status string
	CoveredFrames      int             `json:"covered_frames"`
	TotalFrames        int             `json:"total_frames"`
	FirstUnheard       *listeningRange `json:"first_unheard"`
}

func coverageEntries(raw json.RawMessage) []listeningCoverage {
	var entry listeningCoverage
	if json.Unmarshal(raw, &entry) == nil && entry.Status != "" && entry.TotalFrames > 0 {
		return []listeningCoverage{entry}
	}
	var array []json.RawMessage
	if json.Unmarshal(raw, &array) == nil {
		var out []listeningCoverage
		for _, child := range array {
			out = append(out, coverageEntries(child)...)
		}
		return out
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) == nil {
		var out []listeningCoverage
		for _, child := range object {
			out = append(out, coverageEntries(child)...)
		}
		return out
	}
	return nil
}

func assertCoverage(t *testing.T, root, scene, ref, stage, status string, covered, total int, gap *listeningRange) {
	t.Helper()
	for _, expr := range []string{fmt.Sprintf(`project.scene(%q).listening`, scene), "project.status()"} {
		value := evalAt[json.RawMessage](t, root, previewTime.Add(time.Minute), expr)
		var found bool
		for _, entry := range coverageEntries(value) {
			if entry.Ref == ref && (stage == "" || entry.Stage == stage) {
				found = true
				if entry.Status != status || entry.CoveredFrames != covered || entry.TotalFrames != total {
					t.Errorf("%s coverage = %+v, want %s, %d of %d frames", expr, entry, status, covered, total)
				}
				if gap == nil && entry.FirstUnheard != nil || gap != nil && (entry.FirstUnheard == nil || entry.FirstUnheard.StartFrame != gap.StartFrame || entry.FirstUnheard.EndFrame != gap.EndFrame) {
					t.Errorf("%s first unheard = %+v, want %+v", expr, entry.FirstUnheard, gap)
				}
			}
		}
		if !found {
			t.Errorf("%s lacks coverage of %q at stage %q: %s", expr, ref, stage, value)
		}
	}
}

func heardFixture(t *testing.T) (root, path string) {
	t.Helper()
	listeningCache(t)
	root = recordingProject(t, "integrated-scene@2", "")
	path, _ = recordingWAV(t, t.TempDir(), "heard.wav", 2, 4800, 1400)
	commitRecording(t, root, "07", "performance", "keeper", path)
	return root, path
}

func Test_CUE_463_AttestCommandIsListed(t *testing.T) {
	assertScriptCommandListed(t, "attest")
}

func Test_CUE_463_OnlyExplicitAttestationAddsAnExactAgentReport(t *testing.T) {
	root, _ := heardFixture(t)
	ref := "take:keeper"
	page := listenAt(t, root, previewTime, ref, "--start", "10", "--end", "55")
	listenAt(t, root, previewTime, page.Audio.ID)
	oneListeningEntry(t, root, `listen(project.take("keeper").audio.clip(10, 55).gain(2), label="Computed preview")`)
	if got := reportsAt(t, root, previewTime); len(got) != 0 {
		t.Fatalf("playing, computing or fetching audio created a report: %+v", got)
	}
	blank := callScript(t, root, "", previewTime, "", "attest", "heard", page.Audio.ID, "--note", " \t\n")
	scriptFailure(t, blank, "")
	if got := reportsAt(t, root, previewTime); len(got) != 0 {
		t.Fatalf("a blank note was recorded: %+v", got)
	}
	const note = "Heard the whole excerpt.\nThe keeper is clear."
	result, report := attestHeard(t, root, previewTime, page.Audio.ID, note)
	if report.Stage != page.Audio.Stage || report.span() != clipRange(10, 55) || (report.Ref != ref && !containsExactValue(report.Source, ref)) {
		t.Errorf("report must record the exact range, source and stage: %s", result.body)
	}
	if !(report.Reported || strings.Contains(strings.ToLower(report.Actor), "reported")) || !strings.Contains(strings.ToLower(report.Actor), "agent") {
		t.Errorf("report must be identified as the agent's reported observation: %s", result.body)
	}
	digest := evalAt[string](t, root, previewTime, `project.take("keeper").digest`)
	if report.AudioID != page.Audio.ID && report.Digest != digest && !containsExactValue(report.Source, page.Audio.ID) && !containsExactValue(report.Source, digest) {
		t.Errorf("report must identify the exact audio independently of the mutable source ref: %s", result.body)
	}
	listed := evalValue[[]heardReport](t, callInNewProcess(t, root, previewTime.Add(time.Second), "eval", "project.reports"))
	if len(listed) != 1 || listed[0].ID != report.ID || listed[0].Note != note || listed[0].span() != report.span() || listed[0].Stage != report.Stage {
		t.Errorf("the new process must list the same report exactly once, got %+v", listed)
	}
}

func Test_CUE_463_ReelAttestationCountsEachOriginalExcerpt(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", `
other = project.add_scene("08", title="The other side", source=story)
other.set_beat("The keeper sees a boat.")
other.say(voice, "A boat is coming.", id="arrival")`)
	first, _ := recordingWAV(t, t.TempDir(), "first.wav", 2, 4800, 1000)
	second, _ := recordingWAV(t, t.TempDir(), "second.wav", 2, 4800, 2000)
	commitRecording(t, root, "07", "performance", "first", first)
	commitRecording(t, root, "08", "performance", "second", second)
	entry := oneListeningEntry(t, root, `first = project.take("first").audio.clip(10, 55)
second = project.take("second").audio.clip(0, 25)
listen(review.reel([second, first], labels=["Second", "First"]), label="Two scenes")`)
	_, report := attestHeard(t, root, previewTime, entry.ID, "I heard both labeled clips")
	if report.Stage != entry.Stage || report.span() != clipRange(0, 250) {
		t.Errorf("report must retain the reel stage and exact range, got %+v", report)
	}
	firstGap, secondGap := clipRange(0, 10), clipRange(25, 100)
	assertCoverage(t, root, "07", "take:first", "", "partial", 45*48, 4800, &firstGap)
	assertCoverage(t, root, "08", "take:second", "", "partial", 25*48, 4800, &secondGap)
}

func Test_CUE_464_CoverageUsesUnionExactFramesAndRecordingIdentity(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	const frames = 4801
	first, _ := recordingWAV(t, t.TempDir(), "original.wav", 2, frames, 1300)
	second, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, frames, 2300)
	commitRecording(t, root, "07", "performance", "original", first)
	commitRecording(t, root, "07", "performance", "alternate", second)
	ref := "take:original"
	firstPage := listenAt(t, root, previewTime, ref, "--start", "10", "--end", "50")
	entire := listeningRange{0, 101, 0, frames}
	assertCoverage(t, root, "07", ref, firstPage.Audio.Stage, "unknown", 0, frames, &entire)
	attestHeard(t, root, previewTime, firstPage.Audio.ID, "Heard the middle")
	firstGap := clipRange(0, 10)
	assertCoverage(t, root, "07", ref, firstPage.Audio.Stage, "partial", 40*48, frames, &firstGap)
	secondPage := listenAt(t, root, previewTime, ref, "--start", "0", "--end", "30")
	attestHeard(t, root, previewTime, secondPage.Audio.ID, "Heard from the start, overlapping the middle")
	remaining := listeningRange{50, 101, 2400, frames}
	assertCoverage(t, root, "07", ref, firstPage.Audio.Stage, "partial", 50*48, frames, &remaining)
	lastPage := listenAt(t, root, previewTime, ref, "--start", "45", "--end", "101")
	attestHeard(t, root, previewTime, lastPage.Audio.ID, "Heard through the fractional last millisecond")
	assertCoverage(t, root, "07", ref, firstPage.Audio.Stage, "complete", frames, frames, nil)
	commitIntake(t, root, authoringScene+`.select_take("performance", project.take("alternate"))`, "Use the different recording")
	assertCoverage(t, root, "07", "take:alternate", firstPage.Audio.Stage, "unknown", 0, frames, &entire)
	_, whole := attestHeard(t, root, previewTime, "take:alternate", "Heard the whole short alternate take")
	if whole.span() != entire {
		t.Errorf("whole-take report = %+v, want %+v", whole.span(), entire)
	}
	assertCoverage(t, root, "07", "take:alternate", firstPage.Audio.Stage, "complete", frames, frames, nil)
}

func Test_CUE_464_PreviewStageCoverageDoesNotCountAsHearingTheTake(t *testing.T) {
	root, _ := heardFixture(t)
	original := listenAt(t, root, previewTime, "take:keeper", "--stereo")
	// An edited preview uses the same original bytes as its input but a different stage.
	derived := oneListeningEntry(t, root, `listen(project.take("keeper").audio.gain(1), label="Preview at another level")`)
	if derived.Stage == original.Audio.Stage {
		t.Errorf("take and edited preview need distinguishable stages, got %q for both", derived.Stage)
	}
	attestHeard(t, root, previewTime, derived.ID, "Heard the derived preview")
	whole := clipRange(0, 100)
	assertCoverage(t, root, "07", "take:keeper", original.Audio.Stage, "unknown", 0, 4800, &whole)
}

func Test_CUE_465_WithdrawalKeepsOverlapsAndHistoryAndAllowsNewReport(t *testing.T) {
	root, _ := heardFixture(t)
	ref := "take:keeper"
	first := listenAt(t, root, previewTime, ref, "--start", "10", "--end", "65")
	second := listenAt(t, root, previewTime, ref, "--start", "40", "--end", "100")
	_, a := attestHeard(t, root, previewTime, first.Audio.ID, "First listener report")
	_, b := attestHeard(t, root, previewTime, second.Audio.ID, "Overlapping listener report")
	const reason = "I missed the opening of my first excerpt"
	_, withdrawn := withdrawHeard(t, root, previewTime, a.ID, reason)
	if withdrawn.ID != a.ID || (withdrawn.WithdrawnReason != reason && withdrawn.Reason != reason) {
		t.Errorf("withdrawal must return the same report and its reason, got %+v", withdrawn)
	}
	gap := clipRange(0, 40)
	assertCoverage(t, root, "07", ref, first.Audio.Stage, "partial", 60*48, 4800, &gap)
	history := reportsAt(t, root, previewTime)
	byID := make(map[string]heardReport)
	for _, report := range history {
		byID[report.ID] = report
	}
	if len(history) != 2 || byID[a.ID].Note != a.Note || (byID[a.ID].WithdrawnReason != reason && byID[a.ID].Reason != reason) || byID[b.ID].Note != b.Note || byID[b.ID].WithdrawnReason != "" {
		t.Errorf("history must retain both reports and only withdraw the first, got %+v", history)
	}
	_, again := attestHeard(t, root, previewTime.Add(time.Second), first.Audio.ID, "I have now heard the first excerpt")
	if again.ID == a.ID || again.ID == b.ID {
		t.Errorf("new hearing of the same range needs its own report, got %+v", again)
	}
	gap = clipRange(0, 10)
	assertCoverage(t, root, "07", ref, first.Audio.Stage, "partial", 90*48, 4800, &gap)
}

func Test_CUE_466_ReportAndWithdrawalLeaveContentRevisionAndFirstReason(t *testing.T) {
	root, path := heardFixture(t)
	initial := callScript(t, root, "", previewTime, "", "next").projectIdentity
	page := listenAt(t, root, previewTime, path, "--start", "10", "--end", "70")
	addedResult, added := attestHeard(t, root, previewTime, page.Audio.ID, "An external local preview was heard")
	missing := callScript(t, root, "", previewTime, "", "attest", "heard", "missing-report", "--withdraw", "--reason", "An absent report")
	scriptFailure(t, missing, "OBSERVATION_NOT_FOUND")
	blank := callScript(t, root, "", previewTime, "", "attest", "heard", added.ID, "--withdraw", "--reason", " \t\n")
	scriptFailure(t, blank, "REASON_REQUIRED")
	if got := reportsAt(t, root, previewTime); len(got) != 1 || got[0].WithdrawnReason != "" {
		t.Fatalf("failed withdrawals mutated the active report: %+v", got)
	}
	// Withdrawing a claim must work even after the recording is missing.
	requireOK(t, os.Remove(path))
	const reason = "I mixed up the clips"
	firstResult, first := withdrawHeard(t, root, previewTime, added.ID, reason)
	secondResult, second := withdrawHeard(t, root, previewTime.Add(time.Second), added.ID, "A later, different reason")
	for _, report := range []heardReport{first, second} {
		if report.ID != added.ID || report.Note != added.Note || (report.WithdrawnReason != reason && report.Reason != reason) {
			t.Errorf("withdrawal must preserve the report and first reason, got %+v", report)
		}
	}
	final := callScript(t, root, "", previewTime, "", "next").projectIdentity
	for _, got := range []projectIdentity{addedResult.projectIdentity, firstResult.projectIdentity, secondResult.projectIdentity, final} {
		if got != initial {
			t.Errorf("reporting and withdrawing must preserve project and content revision %+v, got %+v", initial, got)
		}
	}
	if got := evalAt[string](t, root, previewTime, selectedPerformance+".ref"); got != "take:keeper" {
		t.Errorf("reporting or withdrawal changed the take selection to %s", got)
	}
}

func assertAudioUnavailable(t *testing.T, result commandResult) {
	t.Helper()
	problem := scriptFailure(t, result, "")
	if !listeningRefresh.MatchString(problem.Hint) {
		t.Errorf("unavailable audio ID must explain how to obtain fresh audio, got %+v", problem)
	}
}

func Test_CUE_467_AudioIDsAreExactProjectScopedAndExpireAfterSevenDays(t *testing.T) {
	root, path := heardFixture(t)
	other := t.TempDir()
	initProject(t, other)
	first := listenAt(t, root, previewTime, path, "--start", "5", "--end", "25")
	second := listenAt(t, root, previewTime, path, "--start", "25", "--end", "45")
	if first.Audio.ID == second.Audio.ID {
		t.Fatal("two exact ranges cannot share one audio ID")
	}
	assertAudioUnavailable(t, callScript(t, root, "", previewTime, "", "listen", "a_987654321"))
	assertAudioUnavailable(t, callScript(t, other, "", previewTime, "", "listen", first.Audio.ID))
	want := playbackWAV(t, first.Audio)
	beforeExpiry := previewTime.Add(7*24*time.Hour - time.Second)
	replayed := decodeListeningPage(t, callInNewProcess(t, root, beforeExpiry, "listen", first.Audio.ID))
	assertSamples(t, playbackWAV(t, replayed.Audio).PCM, want.PCM)
	if replayed.Audio.span() != first.Audio.span() {
		t.Errorf("replaying an ID changed its bounds: %+v to %+v", first.Audio.span(), replayed.Audio.span())
	}
	assertAudioUnavailable(t, callInNewProcess(t, root, previewTime.Add(7*24*time.Hour+time.Second), "listen", second.Audio.ID))
}

func Test_CUE_467_LooseHandleRejectsChangedRecordingBytes(t *testing.T) {
	root, path := heardFixture(t)
	first := listenAt(t, root, previewTime, path, "--start", "5", "--end", "25")
	replacement, err := os.ReadFile(path)
	requireOK(t, err)
	replacement[len(replacement)-1] ^= 0x10
	requireOK(t, os.WriteFile(path, replacement, 0o600))
	bad := callInNewProcess(t, root, previewTime.Add(time.Minute), "listen", first.Audio.ID)
	scriptFailure(t, bad, "")
	updated := listenAt(t, root, previewTime.Add(time.Minute), path, "--start", "5", "--end", "25")
	if updated.Audio.ID == first.Audio.ID {
		t.Error("new bytes reused the handle for the exact old recording")
	}
}

func Test_CUE_467_HistoricalReportAndSavedChangeKeepTheirAudio(t *testing.T) {
	root, _ := heardFixture(t)
	page := listenAt(t, root, previewTime, "take:keeper", "--start", "10", "--end", "24")
	want := playbackWAV(t, page.Audio)
	_, report := attestHeard(t, root, previewTime, page.Audio.ID, "Keep the exact audio I heard")
	withdrawHeard(t, root, previewTime.Add(time.Second), report.ID, "Keep the historical report but remove coverage")
	result, entries, saves := listenScript(t, root, `project.brief.update(title="A title with evidence")
listen(project.take("keeper").audio.clip(26, 43), label="Saved change excerpt")`)
	if len(entries) != 1 || len(saves) != 1 {
		t.Fatalf("expected one saved change and audio entry, got %s", result.body)
	}
	assertChangePreviewRef(t, root, saves[0], entries[0])
	changeAudio := playbackWAV(t, entries[0])
	receiptOf(t, applyAt(t, root, previewTime.Add(time.Second), saves[0].ID, "Keep the previewed change"))
	later := previewTime.Add(8 * 24 * time.Hour)
	for _, test := range []struct {
		entry listeningAudio
		wav   listeningWAV
	}{{page.Audio, want}, {entries[0], changeAudio}} {
		replayed := decodeListeningPage(t, callInNewProcess(t, root, later, "listen", test.entry.ID))
		assertSamples(t, playbackWAV(t, replayed.Audio).PCM, test.wav.PCM)
	}
}

func Test_CUE_463_RenderDoesNotAddAHeardReport(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "render", "edit-performances")
	root, _ = heardFixture(t)
	call := callScript(t, root, "", previewTime, "", "render", "scene:07")
	successJSON[json.RawMessage](t, call)
	if got := reportsAt(t, root, previewTime); len(got) != 0 {
		t.Errorf("rendering added heard observations: %+v", got)
	}
}

func Test_CUE_466_HeardChangesDoNotAlterDecisions(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
	root, _ = heardFixture(t)
	commitIntake(t, root, `project.decide("take:keeper", "note", "Producer wants to compare the two readings")`, "Record an editorial note")
	before := evalAt[json.RawMessage](t, root, previewTime, "project.decisions")
	if !containsExactValue(before, "Producer wants to compare the two readings") {
		t.Fatalf("missing the decision that must stay intact: %s", before)
	}
	page := listenAt(t, root, previewTime, "take:keeper")
	_, report := attestHeard(t, root, previewTime, page.Audio.ID, "Heard the recording under review")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.decisions"), before)
	withdrawHeard(t, root, previewTime, report.ID, "Withdraw the listening claim")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.decisions"), before)
}

func Test_CUE_466_HeardChangesDoNotAlterIssues(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "scene.add_issue", "issues")
	root, _ = heardFixture(t)
	commitIntake(t, root, authoringScene+`.add_issue(id="tone", audio=project.take("keeper").audio, start_ms=10, end_ms=20, expected="A quiet entrance", observed="A sharp entrance")`, "File the issue with its own evidence")
	before := evalAt[json.RawMessage](t, root, previewTime, "project.issues")
	if !containsExactValue(before, "tone") && !containsExactValue(before, "issue:tone") {
		t.Fatalf("missing the issue that must stay intact: %s", before)
	}
	page := listenAt(t, root, previewTime, "take:keeper", "--start", "10", "--end", "20")
	_, report := attestHeard(t, root, previewTime, page.Audio.ID, "Heard the range of the existing issue")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.issues"), before)
	withdrawHeard(t, root, previewTime, report.ID, "Withdraw the listening claim")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.issues"), before)
}

func Test_CUE_467_DecisionOnAChangeKeepsItsPreviewAudio(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
	root, _ = heardFixture(t)
	result, entries, changes := listenScript(t, root, `project.brief.update(title="A decision about this preview")
listen(project.take("keeper").audio.clip(26, 43), label="The clip reviewed for the decision")`)
	if len(entries) != 1 || len(changes) != 1 {
		t.Fatalf("expected a change with one preview, got %s", result.body)
	}
	assertChangePreviewRef(t, root, changes[0], entries[0])
	original := playbackWAV(t, entries[0])
	decision := callScript(t, root, "", previewTime.Add(time.Second), "", "attest", "decision", changes[0].ID, "approve",
		"--reason", "I heard the preview and approve the proposed change")
	successJSON[json.RawMessage](t, decision)
	later := previewTime.Add(8 * 24 * time.Hour)
	replayed := decodeListeningPage(t, callInNewProcess(t, root, later, "listen", entries[0].ID))
	assertSamples(t, playbackWAV(t, replayed.Audio).PCM, original.PCM)
}

func assertChangePreviewRef(t *testing.T, root string, change savedChange, entry listeningAudio) {
	t.Helper()
	stored := evalAt[savedChange](t, root, previewTime, changeExpr(change.ID))
	if !slices.ContainsFunc(stored.Previews, func(raw json.RawMessage) bool { return containsExactValue(raw, entry.ID) }) {
		t.Fatalf("saved change %q must refer to its exact preview %q, got %s", change.ID, entry.ID, stored.Previews)
	}
}

func Test_CUE_467_IssueKeepsItsExactEvidenceAudio(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "scene.add_issue", "issues")
	root, _ = heardFixture(t)
	commitIntake(t, root, authoringScene+`.add_issue(id="tone", audio=project.take("keeper").audio, start_ms=10, end_ms=20, expected="A quiet entrance", observed="A sharp entrance")`, "Keep the issue and its exact evidence")
	entry := oneListeningEntry(t, root, `listen(project.issue("tone").audio, label="Issue evidence")`)
	original := playbackWAV(t, entry)
	later := previewTime.Add(8 * 24 * time.Hour)
	replayed := decodeListeningPage(t, callInNewProcess(t, root, later, "listen", entry.ID))
	assertSamples(t, playbackWAV(t, replayed.Audio).PCM, original.PCM)
}
