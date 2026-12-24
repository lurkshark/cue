package evals_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

const mixFramesPerMS = 48

type mixCut struct {
	Name        string  `json:"name"`
	StartMS     int     `json:"start_ms"`
	EndMS       int     `json:"end_ms"`
	GapBeforeMS int     `json:"gap_before_ms"`
	GainDB      float64 `json:"gain_db"`
	CrossfadeMS int     `json:"crossfade_ms"`
}

type mixDraft struct {
	AudioSHA256 string   `json:"audio_sha256"`
	Cuts        []mixCut `json:"cuts"`
	TailMS      int      `json:"tail_ms,omitempty"`
}

type mixSpan struct {
	Name string `json:"name"`
	editMapSpan
}

type mixTimeMap struct {
	Spans []mixSpan `json:"spans"`
}

type mixReport struct {
	Scene            string           `json:"scene"`
	Take             string           `json:"take"`
	SourceDigest     string           `json:"source_digest"`
	SourceSampleRate int              `json:"source_sample_rate"`
	SourceFrames     int              `json:"source_frames"`
	SourceDurationMS int              `json:"source_duration_ms"`
	SampleRate       int              `json:"sample_rate"`
	Channels         int              `json:"channels"`
	Frames           int              `json:"frames"`
	Peak             *float64         `json:"peak"`
	Overloads        *int             `json:"overloads"`
	TimeMap          mixTimeMap       `json:"time_map"`
	Warnings         []editCutWarning `json:"warnings"`
}

type mixArtifact struct {
	Ref      string    `json:"ref"`
	Digest   string    `json:"digest"`
	Manifest mixReport `json:"manifest"`
}

type mixAudition struct {
	Join        string     `json:"join"`
	Handle      string     `json:"handle"`
	AudioURL    string     `json:"audio_url"`
	OutputStart int        `json:"output_start_frame"`
	OutputEnd   int        `json:"output_end_frame"`
	TimeMap     mixTimeMap `json:"time_map"`
}

func Test_CUE_086_MixCheckMeasuresTheOrderedDraftWithoutRendering(t *testing.T) {
	f, _, draft := newIntegratedMix(t)
	before := snapshotTree(t, f.root)
	result := callMix(t, f, "mix-check", "01", writeMixDraft(t, draft))
	assertLedgerSuccess(t, result, f.current)
	var report mixReport
	requireOK(t, json.Unmarshal(result.body, &report))
	assertMixSource(t, report, f.take)
	assertCheckedDraft(t, report, draft.AudioSHA256)
	if !slices.ContainsFunc(report.Warnings, func(w editCutWarning) bool {
		return w.CutFrame == 1000*mixFramesPerMS || w.CutFrame == 4000*mixFramesPerMS
	}) {
		t.Errorf("unfaded cuts in the sustained material need a boundary warning, got %+v", report.Warnings)
	}

	result = callMix(t, f, "mix-check", f.take.Scene)
	assertLedgerSuccess(t, result, f.current)
	report = mixReport{}
	requireOK(t, json.Unmarshal(result.body, &report))
	assertMixSource(t, report, f.take)
	assertMixLevels(t, report, f.take.Frames, 25000.0/32768, false)
	assertTree(t, f.root, before)
}

func Test_CUE_086_MixCheckReportsOverloadsBeforePCMEncoding(t *testing.T) {
	f, _, _ := newIntegratedMix(t)
	draft := mixDraft{AudioSHA256: f.take.Digest, Cuts: []mixCut{
		{Name: "held note", StartMS: 650, EndMS: 750},
		{Name: "held note again", StartMS: 650, EndMS: 750},
	}}
	for _, fade := range []int{0, 40} {
		draft.Cuts[1].CrossfadeMS = fade
		result := callMix(t, f, "mix-check", "01", writeMixDraft(t, draft))
		assertLedgerSuccess(t, result, f.current)
		var report mixReport
		requireOK(t, json.Unmarshal(result.body, &report))
		peak := 25000.0 / 32768
		if fade != 0 {
			peak *= math.Sqrt2
		}
		assertMixLevels(t, report, (200-fade)*mixFramesPerMS, peak, fade != 0)
	}
}

func Test_CUE_086_MixCheckRejectsWrongSourceAndInvalidCuts(t *testing.T) {
	f, source, draft := newIntegratedMix(t)
	_, alternate := addMixAlternate(t, &f)
	check := func(d mixDraft) commandResult {
		return callMix(t, f, "mix-check", "01", writeMixDraft(t, d))
	}
	before := snapshotTree(t, f.root)
	wrongSource := draft
	wrongSource.AudioSHA256 = alternate.Digest
	assertMixRejection(t, check(wrongSource), "STALE_AUDIO_SOURCE", f.take.Ref)
	for _, tc := range []struct {
		name string
		cut  mixCut
	}{
		{"negative start", mixCut{StartMS: -1, EndMS: 80}},
		{"reversed range", mixCut{StartMS: 80, EndMS: 70}},
		{"empty range", mixCut{StartMS: 80, EndMS: 80}},
		{"past EOF", mixCut{StartMS: 80, EndMS: 10002}},
		{"EOF before start", mixCut{StartMS: 10001}},
		{"negative pause", mixCut{StartMS: 0, EndMS: 80, GapBeforeMS: -1}},
		{"excessive overlap", mixCut{StartMS: 0, EndMS: 80, CrossfadeMS: 81}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := draft
			bad.Cuts = slices.Clone(draft.Cuts)
			bad.Cuts[1] = tc.cut
			bad.Cuts[1].Name = draft.Cuts[1].Name
			assertMixRejection(t, check(bad), "INVALID_MIX_DRAFT", bad.Cuts[1].Name)
		})
	}
	assertTree(t, f.root, before)

	restore := damageRetainedRecording(t, f.root, pcm16WAV(48000, 2, source))
	t.Cleanup(restore)
	assertMixRejection(t, check(draft), "STALE_AUDIO_SOURCE", f.take.Ref)
	assertMixRejection(t, callMix(t, f, "mix-check", "01"), "STALE_AUDIO_SOURCE", f.take.Ref)
}

func Test_CUE_087_AuditionsMatchTheFrozenPreviewAtTheSelectedJoin(t *testing.T) {
	f, source, draft := newIntegratedMix(t)
	path := writeMixDraft(t, draft)
	audition := callMix(t, f, "audition", f.take.Scene, path, "coda")
	firstJoin := callMix(t, f, "audition", "01", path)
	preview := callMix(t, f, "render", "01", path)
	artifact := readMixArtifact(t, f, preview, "preview")
	assertMixSource(t, artifact.Manifest, f.take)
	assertCheckedDraft(t, artifact.Manifest, draft.AudioSHA256)
	requireOK(t, os.Remove(path))
	_, pcm := exportMix(t, f, artifact)
	assertDraftPCM(t, pcm, source)
	assertJoinWindow(t, f, audition, "coda", 6280*mixFramesPerMS, 6400*mixFramesPerMS, artifact.Manifest.TimeMap, pcm)
	assertJoinWindow(t, f, firstJoin, "reprise", 3400*mixFramesPerMS, 3400*mixFramesPerMS, artifact.Manifest.TimeMap, pcm)
	assertRecordingReport(t, f.current, "01", callMix(t, f, "check", "01"), currentRecording("performance", f.take))

	master := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
	if master.Ref == artifact.Ref || master.Digest == artifact.Digest {
		t.Errorf("draft preview needs a separate audio identity from the uncut master")
	}
	_, uncut := exportMix(t, f, master)
	assertEditPCM(t, uncut, source)
}

func Test_CUE_087_AuditionRejectsUnknownJoin(t *testing.T) {
	f, _, draft := newIntegratedMix(t)
	assertMixRejection(t, callMix(t, f, "audition", "01", writeMixDraft(t, draft), "missing join"),
		"INVALID_MIX_JOIN", "missing join")
}

func Test_CUE_088_MasterIsStableAndEarlierRendersStayExportable(t *testing.T) {
	f, firstPCM, _ := newIntegratedMix(t)
	secondPCM, second := addMixAlternate(t, &f)
	before := callMix(t, f, "history")
	master := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
	assertMixSource(t, master.Manifest, f.take)
	assertMixLevels(t, master.Manifest, f.take.Frames, 25000.0/32768, false)
	firstPath, pcm := exportMix(t, f, master)
	assertEditPCM(t, pcm, firstPCM)
	assertEquivalentWorkflowResults(t, before, callMix(t, f, "history"))

	repeated := readMixArtifact(t, f, reopenMix(t, f, "master", f.take.Scene), "master")
	_, pcm = exportMix(t, f, repeated)
	assertEditPCM(t, pcm, firstPCM)
	if master.Digest != repeated.Digest {
		t.Errorf("the same inputs produced different WAV digests: %s and %s", master.Digest, repeated.Digest)
	}
	result := callMix(t, f, "export", master.Ref, firstPath)
	assertMixRejection(t, result, "EXPORT_EXISTS", "")
	assertMixWAVDigest(t, master, firstPath)

	f.current = assertSceneWrite(t, f.current, callMix(t, f,
		selectionArgs("01", second.Ref, f.current.Revision, "Use the alternate reading.")...))
	newMaster := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
	assertMixSource(t, newMaster.Manifest, second)
	assertMixLevels(t, newMaster.Manifest, 2*second.Frames, 16000.0/32768, false)
	if newMaster.Ref == master.Ref || newMaster.Digest == master.Digest {
		t.Errorf("a different selection must produce a different render")
	}
	_, pcm = exportMix(t, f, newMaster)
	assertEditPCM(t, pcm, secondPCM)
	_, pcm = exportMix(t, f, master)
	assertEditPCM(t, pcm, firstPCM)
}

func Test_CUE_088_RenderWithoutDraftUsesTheActiveAudio(t *testing.T) {
	f, source, _ := newIntegratedMix(t)
	render := readMixArtifact(t, f, callMix(t, f, "render", "01"), "")
	assertMixSource(t, render.Manifest, f.take)
	_, pcm := exportMix(t, f, render)
	assertEditPCM(t, pcm, source)
}

func Test_CUE_088_RenderAuditionAndExportLeavePublicationUnregistered(t *testing.T) {
	f, _, draft := newIntegratedMix(t)
	path := writeMixDraft(t, draft)
	before := callMix(t, f, "history")
	assertLedgerSuccess(t, before, f.current)

	assertUnpublished := func(operation string) {
		t.Helper()
		assertEquivalentWorkflowResults(t, before, callMix(t, f, "history"))
		result := callMix(t, f, "next")
		assertLedgerSuccess(t, result, f.current)
		var state struct {
			Delivery struct {
				Published bool `json:"published"`
			} `json:"delivery"`
		}
		requireOK(t, json.Unmarshal(result.body, &state))
		if state.Delivery.Published {
			t.Errorf("%s must leave publication unregistered, got %s", operation, result.body)
		}
	}

	assertUnpublished("project setup")
	assertLedgerSuccess(t, callMix(t, f, "audition", "01", path, "coda"), f.current)
	assertUnpublished("audition")
	readMixArtifact(t, f, callMix(t, f, "render", "01", path), "preview")
	assertUnpublished("draft render")
	readMixArtifact(t, f, callMix(t, f, "render", "01"), "")
	assertUnpublished("render")
	master := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
	assertUnpublished("master")
	exportMix(t, f, master)
	assertUnpublished("master export")
}

func Test_CUE_088_MasterUsesACommittedEditWhenStagingIsAvailable(t *testing.T) {
	f, source, _ := newIntegratedMix(t)
	api := callMix(t, f, "api", "Scene.set_edit")
	if api.Error.Code == "API_SYMBOL_NOT_FOUND" {
		t.Skip("public edit staging is introduced by stage-performance")
	}
	if api.status != 0 {
		t.Fatalf("could not inspect edit staging: %s", api.body)
	}
	apply := func(key, script string) commandResult {
		path := filepath.Join(t.TempDir(), "edit.star")
		writeStory(t, path, script)
		return callMix(t, f, "run", "--apply", "--key", key, "--reason", "Tighten the reading.", path)
	}
	const scene = `scene = project.scene("01")` + "\n"
	f.current = assertSceneWrite(t, f.current, apply("trim", scene+`scene.set_edit(scene.edit.audio.clip(600, 900))`))
	master := readMixArtifact(t, f, reopenMix(t, f, "master", "01"), "master")
	assertMixSource(t, master.Manifest, f.take)
	assertMixLevels(t, master.Manifest, 300*mixFramesPerMS, 25000.0/32768, false)
	_, pcm := exportMix(t, f, master)
	assertEditPCM(t, pcm, source[2*600*mixFramesPerMS:2*900*mixFramesPerMS])

	overload := apply("hot-join", scene+`note = scene.edit.audio.clip(50, 150)
scene.set_edit(audio.join([note, note], crossfade_ms=40))`)
	if overload.status == 0 {
		f.current = assertSceneWrite(t, f.current, overload)
		before := snapshotTree(t, f.root)
		overload = reopenMix(t, f, "master", "01")
		assertTree(t, f.root, before)
	}
	assertMixRejection(t, overload, "MIX_OVERLOAD", "")
	var receipt struct {
		Ref   string `json:"ref"`
		Error struct{ Hint string }
	}
	requireOK(t, json.Unmarshal(overload.body, &receipt))
	if receipt.Ref != "" || !regexp.MustCompile(`(?i)gain|level|limit|overlap|crossfade`).MatchString(receipt.Error.Hint) {
		t.Errorf("overload must offer a recovery action, got %s", overload.body)
	}
	_, pcm = exportMix(t, f, master)
	assertEditPCM(t, pcm, source[2*600*mixFramesPerMS:2*900*mixFramesPerMS])
}

func newIntegratedMix(t *testing.T) (immutableClipFixture, []int16, mixDraft) {
	t.Helper()
	const frames = 10000*mixFramesPerMS + 17
	pcm := make([]int16, 2*frames)
	for i := range frames {
		pcm[2*i], pcm[2*i+1] = int16(12000+i%193), int16(-8000-i%53)
		if 650*mixFramesPerMS <= i && i < 750*mixFramesPerMS {
			pcm[2*i] = 25000
		}
	}
	pcm[2*(2500*mixFramesPerMS+11)] = 24000
	f := newImmutableClipFixture(t, 48000, 2, pcm)
	return f, pcm, mixDraft{AudioSHA256: f.take.Digest, TailMS: 90, Cuts: []mixCut{
		{Name: "lead", StartMS: 1000, EndMS: 4000},
		{Name: "reprise", StartMS: 1000, EndMS: 4000, GapBeforeMS: 400, GainDB: 20 * math.Log10(0.5)},
		{Name: "coda", StartMS: 6500, EndMS: 0, CrossfadeMS: 120},
	}}
}

func addMixAlternate(t *testing.T, f *immutableClipFixture) ([]int16, recordingView) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "alternate.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(24000, 1, []int16{16000, 16000, 16000}), 0o644))
	var take recordingView
	f.current, take = importRecording(t, f.current, path, "01", "performance", "alternate", "--project", f.root)
	requireOK(t, os.Remove(path))
	return slices.Repeat([]int16{16000}, 12), take
}

func callMix(t *testing.T, f immutableClipFixture, args ...string) commandResult {
	t.Helper()
	return f.playbackFixture.run(t, f.now, append([]string{"--project", f.root}, args...)...)
}

func reopenMix(t *testing.T, f immutableClipFixture, args ...string) commandResult {
	t.Helper()
	return f.playbackFixture.reopen(t, t.TempDir(), f.now, append([]string{"--project", f.root}, args...)...)
}

func writeMixDraft(t *testing.T, draft mixDraft) string {
	t.Helper()
	body, err := json.Marshal(draft)
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "rhythm draft.json")
	requireOK(t, os.WriteFile(path, body, 0o644))
	return path
}

func assertMixRejection(t *testing.T, result commandResult, code, subject string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code != code {
		t.Errorf("want %s, got %s", code, result.body)
	}
	if subject != "" {
		assertSceneErrorSubject(t, result, subject)
	}
}

func assertMixSource(t *testing.T, report mixReport, take recordingView) {
	t.Helper()
	if report.Scene != take.Scene || report.Take != take.Ref || report.SourceDigest != take.Digest ||
		report.SourceSampleRate != take.SampleRate || report.SourceFrames != take.Frames || report.SourceDurationMS != take.DurationMS {
		t.Errorf("mix provenance must identify the decoded take %+v, got %+v", take, report)
	}
}

func assertMixLevels(t *testing.T, report mixReport, frames int, peak float64, overload bool) {
	t.Helper()
	if report.Frames != frames || report.SampleRate != 48000 || report.Channels != 2 {
		t.Errorf("want %d frames at 48 kHz stereo, got %d frames at %d Hz with %d channels", frames, report.Frames, report.SampleRate, report.Channels)
	}
	if report.Peak == nil {
		t.Error("mix report is missing the pre-encoding peak")
	} else if math.Abs(*report.Peak-peak) > 2.0/32768 {
		t.Errorf("pre-encoding peak = %.6f, want %.6f", *report.Peak, peak)
	}
	if report.Overloads == nil {
		t.Error("mix report is missing the overload count")
	} else if overload && *report.Overloads <= 0 || !overload && *report.Overloads != 0 {
		t.Errorf("overload count = %d, want positive count = %t", *report.Overloads, overload)
	}
}

func assertCheckedDraft(t *testing.T, report mixReport, digest string) {
	t.Helper()
	assertMixLevels(t, report, 9870*mixFramesPerMS+17, 24000.0/32768, false)
	span := func(name, kind string, start, end, sourceStart, sourceEnd int) mixSpan {
		entry := mixSpan{Name: name, editMapSpan: editMapSpan{Kind: kind, ResultStart: start * mixFramesPerMS, ResultEnd: end * mixFramesPerMS}}
		if kind == "source" {
			entry.SourceDigest, entry.SourceStart, entry.SourceEnd = digest, sourceStart*mixFramesPerMS, sourceEnd*mixFramesPerMS
		}
		return entry
	}
	want := []mixSpan{
		span("lead", "source", 0, 3000, 1000, 4000),
		span("", "gap", 3000, 3400, 0, 0),
		span("reprise", "source", 3400, 6400, 1000, 4000),
		span("coda", "source", 6280, 9780, 6500, 10000),
		span("", "gap", 9780, 9870, 0, 0),
	}
	want[3].ResultEnd += 17
	want[3].SourceEnd += 17
	want[4].ResultStart += 17
	want[4].ResultEnd += 17
	if !slices.Equal(report.TimeMap.Spans, want) {
		t.Errorf("draft time map = %+v, want %+v", report.TimeMap.Spans, want)
	}
}

func assertDraftPCM(t *testing.T, pcm, source []int16) {
	t.Helper()
	const samplesPerMS = 2 * mixFramesPerMS
	if len(pcm) != 9870*samplesPerMS+34 {
		t.Fatalf("preview has %d frames, want %d", len(pcm)/2, 9870*mixFramesPerMS+17)
	}
	lead := source[1000*samplesPerMS : 4000*samplesPerMS]
	assertEditPCM(t, pcm[:3000*samplesPerMS], lead)
	assertEditPCM(t, pcm[3000*samplesPerMS:3400*samplesPerMS], make([]int16, 400*samplesPerMS))
	assertHalfLevel(t, pcm[3400*samplesPerMS:6280*samplesPerMS], lead[:2880*samplesPerMS])
	const overlap = 120 * mixFramesPerMS
	midpoint := overlap / 2
	for channel := range 2 {
		outgoing := float64(lead[2*(2880*mixFramesPerMS+midpoint)+channel]) / 2
		incoming := float64(source[2*(6500*mixFramesPerMS+midpoint)+channel])
		want := (outgoing + incoming) / math.Sqrt2
		if got := float64(pcm[6280*samplesPerMS+2*midpoint+channel]); math.Abs(got-want) > 4 {
			t.Errorf("crossfade midpoint channel %d = %.0f, want %.0f", channel, got, want)
		}
	}
	assertEditPCM(t, pcm[6400*samplesPerMS:9780*samplesPerMS+34], source[6620*samplesPerMS:])
	assertEditPCM(t, pcm[9780*samplesPerMS+34:], make([]int16, 90*samplesPerMS))
}

func assertJoinWindow(t *testing.T, f immutableClipFixture, result commandResult, name string, joinStart, joinEnd int, full mixTimeMap, pcm []int16) {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var window mixAudition
	requireOK(t, json.Unmarshal(result.body, &window))
	start, end := window.OutputStart, window.OutputEnd
	if window.Join != name || start < 0 || start >= joinStart || end <= joinEnd || end > len(pcm)/2 || end-start > 3500*mixFramesPerMS {
		t.Fatalf("want a bounded window surrounding join %q at [%d,%d), got %s", name, joinStart, joinEnd, result.body)
	}
	var want []mixSpan
	for _, span := range full.Spans {
		start, end := max(start, span.ResultStart), min(end, span.ResultEnd)
		if start >= end {
			continue
		}
		if span.Kind == "source" {
			span.SourceStart += start - span.ResultStart
			span.SourceEnd -= span.ResultEnd - end
		}
		span.ResultStart, span.ResultEnd = start, end
		want = append(want, span)
	}
	if !slices.Equal(window.TimeMap.Spans, want) {
		t.Errorf("audition source/output map = %+v, want %+v", window.TimeMap.Spans, want)
	}
	var wav []byte
	if window.Handle != "" {
		path := filepath.Join(t.TempDir(), "join.wav")
		assertLedgerSuccess(t, reopenMix(t, f, "listen", window.Handle, "--out", path), f.current)
		var err error
		wav, err = os.ReadFile(path)
		requireOK(t, err)
	} else {
		wav = listenAudioURL(t, window.AudioURL)
	}
	assertListenStereo(t, wav, pcm[2*start:2*end])
}

func readMixArtifact(t *testing.T, f immutableClipFixture, result commandResult, stage string) mixArtifact {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var artifact mixArtifact
	requireOK(t, json.Unmarshal(result.body, &artifact))
	if stage != "" && result.Stage != stage || artifact.Ref == "" || artifact.Digest == "" {
		t.Fatalf("want a %s artifact with a stable reference and WAV digest, got %s", stage, result.body)
	}
	return artifact
}

func exportMix(t *testing.T, f immutableClipFixture, artifact mixArtifact) (string, []int16) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "render.wav")
	assertLedgerSuccess(t, reopenMix(t, f, "export", artifact.Ref, path), f.current)
	wav := assertMixWAVDigest(t, artifact, path)
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != 48000 || channels != 2 || len(pcm) != 2*artifact.Manifest.Frames {
		t.Fatalf("export disagrees with its manifest: %d Hz, %d channels, %d frames", rate, channels, len(pcm)/2)
	}
	return path, pcm
}

func assertMixWAVDigest(t *testing.T, artifact mixArtifact, path string) []byte {
	t.Helper()
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	if digest := fmt.Sprintf("%x", sha256.Sum256(wav)); digest != artifact.Digest {
		t.Errorf("export digest = %s, want artifact digest %s", digest, artifact.Digest)
	}
	return wav
}
