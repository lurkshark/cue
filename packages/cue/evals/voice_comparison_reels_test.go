package evals_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type performanceComparison struct {
	Ref        string           `json:"ref"`
	Page       int              `json:"page"`
	Clips      []comparisonClip `json:"clips"`
	Unresolved []unresolvedLine `json:"unresolved"`
	NextArgs   []string         `json:"next_args"`
}

type unresolvedLine struct {
	Scene string `json:"scene"`
	Cue   string `json:"cue"`
}

type comparisonClip struct {
	batchIndexEntry
	Ref        string   `json:"ref"`
	Scene      string   `json:"scene"`
	Cue        string   `json:"cue"`
	AudioURL   string   `json:"audio_url"`
	GainDB     *float64 `json:"gain_db"`
	HeadroomDB *float64 `json:"headroom_db"`
}

func Test_CUE_040_CompareListeningReferencesAndSelectedPerformance(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	scene := readyScene(source)
	timingEstimate := 200
	scene.Cues = append(scene.Cues, sceneCue{
		ID: "unmapped", Kind: "dialogue", Voice: "dispatcher", Text: "I will check the pier.",
		StartMS: &timingEstimate, DurationMS: 80,
	})
	scene.Turns = append(scene.Turns, sceneTurn{Cue: "unmapped", Delivery: "With conviction."})
	current = writeBookScene(t, current, "01", scene)
	current = writeBookScene(t, current, "no-recording", readyScene(source))
	caller := t.TempDir()
	var listeningDigests []string
	for _, sample := range []struct {
		name string
		pcm  int16
	}{
		{"z first reference.wav", 2200},
		{"a second reference.wav", -5700},
	} {
		wav := pcm16WAV(reviewRate, 1, slices.Repeat([]int16{sample.pcm}, 320))
		path := filepath.Join(caller, sample.name)
		requireOK(t, os.WriteFile(path, wav, 0o644))
		result := runReelCommand(t, "", "reference", path, "--voice", "dispatcher", "--purpose", "listening")
		assertInterviewSuccess(t, result, current.Project)
		current = result.projectIdentity
		listeningDigests = append(listeningDigests, voiceSampleDigest(wav))
		requireOK(t, os.Remove(path))
	}
	original := make([]int16, 360*16)
	for i := range original {
		original[i] = int16(4100 + i%733)
	}
	path := filepath.Join(caller, "selected performance.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reviewRate, 1, original), 0o644))
	current, take := importRecording(t, current, path, "01", "performance", "selected-read")
	requireOK(t, os.Remove(path))
	other := writeRecordingWAV(t, caller, "alternate performance.wav", -1700)
	current, _ = importRecording(t, current, other, "01", "performance", "spare-read")
	requireOK(t, os.Remove(other))

	const note = "Heard this section while checking the recording."
	// A heard interval and script timing cannot by themselves establish where the line occurs.
	assertProjectResult(t, runReelCommand(t, "", heardReviewArgs(take.Ref, take.Digest, note, 200, 280)...), current)
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	scope := []string{"--project", root}
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	result := runReelCommand(t, "", append(scope, "compare", "voice:dispatcher",
		"01:unmapped", "01:answer:13:119", "no-recording:answer")...)
	view := readPerformanceComparison(t, current, result)
	if view.Ref != "voice:dispatcher" || len(view.Clips) != 3 {
		t.Fatalf("want two listening references followed by one selected performance, got %d clips for %q", len(view.Clips), view.Ref)
	}
	for i, digest := range listeningDigests {
		clip := view.Clips[i]
		if clip.SourceDigest != digest || strings.TrimSpace(clip.Label) == "" {
			t.Errorf("listening reference %d has label %q and digest %q, want digest %q", i, clip.Label, clip.SourceDigest, digest)
		}
		amplitude := []int16{2200, -5700}[i]
		assertCompactComparisonPCM(t, clip, slices.Repeat([]int16{amplitude}, 320))
	}
	assertPerformanceClip(t, view.Clips[2], take, "answer", 13*16, 119*16, original)
	if len(view.Unresolved) != 2 ||
		!slices.Contains(view.Unresolved, unresolvedLine{Scene: "scene:01", Cue: "unmapped"}) ||
		!slices.Contains(view.Unresolved, unresolvedLine{Scene: "scene:no-recording", Cue: "answer"}) {
		t.Errorf("comparison must identify both unresolved lines separately, got %+v", view.Unresolved)
	}
	shown := runReelCommand(t, "", append(scope, "show", "voice:dispatcher")...)
	if state := readVoiceSampleState(t, current, shown); state.GenerationReference != nil {
		t.Error("local comparison gave listening references generation permission")
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_040_CompareFallsBackToCurrentAuthorizedSampleOnly(t *testing.T) {
	root, current, voice := voiceSampleProject(t)
	inputs := t.TempDir()
	first := writeRecordingWAV(t, inputs, "superseded.wav", 9100)
	activePath := filepath.Join(inputs, "current.wav")
	activePCM := slices.Repeat([]int16{-12700}, 640)
	activeWAV := pcm16WAV(reviewRate, 1, activePCM)
	requireOK(t, os.WriteFile(activePath, activeWAV, 0o644))
	current = permitVoiceReference(t, current, first)
	current = permitVoiceReference(t, current, activePath)
	digest := voiceSampleDigest(activeWAV)
	active := assertGenerationReference(t, current, runReelCommand(t, "", "show", voice.Ref), activePath, digest, 40)
	requireOK(t, os.Remove(first))
	requireOK(t, os.Remove(activePath))

	before := snapshotTree(t, root)
	view := readPerformanceComparison(t, current, runReelCommand(t, "", "compare", "reader"))
	if view.Ref != voice.Ref || len(view.Clips) != 1 || view.Clips[0].SourceDigest != digest {
		t.Fatalf("want only the current authorized sample for %s, got %d clips for %q", voice.Ref, len(view.Clips), view.Ref)
	}
	assertCompactComparisonPCM(t, view.Clips[0], activePCM)
	if after := readVoiceSampleState(t, current, runReelCommand(t, "", "show", voice.Ref)); after.GenerationReference == nil || *after.GenerationReference != active {
		t.Errorf("fallback playback changed generation eligibility: %+v", after.GenerationReference)
	}
	assertTree(t, root, before)

	withdraw := runReelCommand(t, "", "reference", "--voice", "reader", "--withdraw-generation",
		"--base", current.Revision, "--reason", "End permission for this rehearsal.")
	assertInterviewSuccess(t, withdraw, current.Project)
	current = withdraw.projectIdentity
	before = snapshotTree(t, root)
	view = readPerformanceComparison(t, current, runReelCommand(t, "", "compare", "reader"))
	if len(view.Clips) != 0 {
		t.Errorf("comparison recovered %d previously authorized samples after withdrawal", len(view.Clips))
	}
	if state := readVoiceSampleState(t, current, runReelCommand(t, "", "show", voice.Ref)); state.GenerationReference != nil {
		t.Error("comparison restored generation eligibility after withdrawal")
	}
	assertTree(t, root, before)
}

func Test_CUE_040_LevelMatchingReportsGainAndHeadroomWithoutEditing(t *testing.T) {
	root, current, voice := voiceSampleProject(t)
	inputs := t.TempDir()
	// Equal waveforms at different scales make the expected level relationship
	// independent of the particular target level or matching algorithm.
	const frames = 1600
	inputPeaks := []int{2900, 26100}
	var originals [][]int16
	for i, peak := range inputPeaks {
		pcm := make([]int16, frames)
		for frame := range pcm {
			pcm[frame] = int16(peak * (1 - 2*(frame/40%2)))
		}
		originals = append(originals, pcm)
		path := filepath.Join(inputs, strconv.Itoa(i)+".wav")
		requireOK(t, os.WriteFile(path, pcm16WAV(reviewRate, 1, pcm), 0o644))
		result := runReelCommand(t, "", voiceReferenceArgs(path, "listening")...)
		assertInterviewSuccess(t, result, current.Project)
		current = result.projectIdentity
	}
	beforeProject, beforeInputs := snapshotTree(t, root), snapshotTree(t, inputs)
	plainResult := runReelCommand(t, "", "compare", voice.Ref)
	plain := readPerformanceComparison(t, current, plainResult)
	matched := readPerformanceComparison(t, current, runReelCommand(t, "", "compare", voice.Ref, "--level-match"))
	if len(plain.Clips) != len(inputPeaks) || len(matched.Clips) != len(inputPeaks) {
		t.Fatalf("want both clips with and without matching, got %d and %d", len(plain.Clips), len(matched.Clips))
	}
	var measured []int
	var changed bool
	for i, clip := range matched.Clips {
		assertCompactComparisonPCM(t, plain.Clips[i], originals[i])
		rate, channels, pcm := readListenWAV(t, listenAudioURL(t, clip.AudioURL))
		if rate != reviewRate || channels != 1 || len(pcm) != frames || clip.Label != plain.Clips[i].Label ||
			clip.SourceDigest == "" || clip.SourceDigest != plain.Clips[i].SourceDigest {
			t.Errorf("level matching changed the source identity or format of clip %d", i)
		}
		peak := listenPeak(pcm)
		measured = append(measured, peak)
		if clip.GainDB == nil || clip.HeadroomDB == nil || peak <= 0 || peak >= 32767 {
			t.Fatalf("clip %d needs reported gain, positive headroom, and a nonclipping signal, got peak %d", i, peak)
		}
		// Allow 0.1 dB for reporting precision and PCM rounding.
		const toleranceDB = 0.1
		gainDB := 20 * math.Log10(float64(peak)/float64(inputPeaks[i]))
		headroomDB := -20 * math.Log10(float64(peak)/32768)
		if math.Abs(*clip.GainDB-gainDB) > toleranceDB || *clip.HeadroomDB <= 0 || math.Abs(*clip.HeadroomDB-headroomDB) > toleranceDB {
			t.Errorf("clip %d gain/headroom = %.3f/%.3f dB, want %.3f/%.3f dB",
				i, *clip.GainDB, *clip.HeadroomDB, gainDB, headroomDB)
		}
		changed = changed || peak != inputPeaks[i]
	}
	if !changed || math.Abs(20*math.Log10(float64(measured[0])/float64(measured[1]))) > 0.1 {
		t.Errorf("level matching should bring the scaled signals within 0.1 dB, got peaks %v", measured)
	}
	assertEquivalentWorkflowResults(t, plainResult, runReelCommand(t, "", "compare", voice.Ref))
	assertTree(t, root, beforeProject)
	assertTree(t, inputs, beforeInputs)
}

func Test_CUE_040_ConfirmedSpanYieldsToAnExplicitRange(t *testing.T) {
	help := runReelCommand(t, "", "help", "mark")
	if help.status != 0 && help.Error.Code == "USAGE" {
		t.Skip("verified-anchors has not introduced cue mark yet")
	}
	if help.status != 0 {
		t.Fatalf("cue help mark failed: %s", help.body)
	}
	f := newReviewFixture(t, 2*reviewRate+1)
	reported := f.run(t, "mark", f.take.Ref, "answer", "211", "557", "--sha", f.take.Digest)
	assertInterviewSuccess(t, reported, f.current.Project)
	for _, span := range []struct {
		selector   string
		start, end int
	}{
		{"01:answer", 211, 557},
		{"01:answer:703:909", 703, 909},
	} {
		result := f.reopen(t, "--project", f.root, "compare", "dispatcher", span.selector)
		view := readPerformanceComparison(t, reported.projectIdentity, result)
		if len(view.Clips) != 1 || len(view.Unresolved) != 0 {
			t.Fatalf("want a single resolved performance excerpt, got %d clips and %+v unresolved", len(view.Clips), view.Unresolved)
		}
		assertPerformanceClip(t, view.Clips[0], f.take, "answer", span.start*16, span.end*16, f.pcm)
	}
}

func Test_CUE_039_LongVoiceComparisonContinuesWithoutLosingTheTail(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	pcm := make([]int16, 27*reviewRate+1)
	for i := range pcm {
		pcm[i] = int16(i%191 - 95)
	}
	pcm[len(pcm)-1] = -147
	path := filepath.Join(t.TempDir(), "long performance.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(reviewRate, 1, pcm), 0o644))
	current, take := importRecording(t, current, path, "01", "performance", "long-read")
	requireOK(t, os.Remove(path))
	t.Chdir(t.TempDir())
	request := []string{"--project", root, "compare", "dispatcher", "01:answer:31:27001"}
	args := request
	before := snapshotTree(t, root)
	const origin = 31 * 16
	number := 1
	for first := origin; first < len(pcm); number++ {
		result := runReelCommand(t, "", args...)
		view := readPerformanceComparison(t, current, result)
		if result.stdoutBytes > reelInlineLimit {
			t.Errorf("voice comparison response used %d bytes, above the %d-byte transport limit", result.stdoutBytes, reelInlineLimit)
		}
		if view.Page != number || len(view.Clips) != 1 || len(view.Unresolved) != 0 {
			t.Fatalf("want one part of the resolved excerpt on page %d, got page %d with %d clips and %+v unresolved",
				number, view.Page, len(view.Clips), view.Unresolved)
		}
		clip := view.Clips[0]
		end := clip.SourceEndFrame
		if end <= first || end > len(pcm) {
			t.Fatalf("page %d end frame = %d, want an advance from %d through at most %d", number, end, first, len(pcm))
		}
		assertPerformanceClip(t, clip, take, "answer", first, end, pcm)
		if clip.ReelStartFrame != first-origin || clip.ReelEndFrame != end-origin {
			t.Errorf("page %d covers reel frames [%d, %d), want [%d, %d)",
				number, clip.ReelStartFrame, clip.ReelEndFrame, first-origin, end-origin)
		}
		if number > 1 {
			direct := runReelCommand(t, "", append(slices.Clone(request), "--page", strconv.Itoa(number))...)
			numbered := readPerformanceComparison(t, current, direct)
			if numbered.Page != number || len(numbered.Clips) != 1 {
				t.Fatalf("direct page %d returned page %d with %d clips", number, numbered.Page, len(numbered.Clips))
			}
			assertPerformanceClip(t, numbered.Clips[0], take, "answer", first, end, pcm)
			if numbered.Clips[0].ReelStartFrame != clip.ReelStartFrame || numbered.Clips[0].ReelEndFrame != clip.ReelEndFrame {
				t.Errorf("direct page %d returned different reel offsets", number)
			}
		}
		if end < len(pcm) {
			if len(view.NextArgs) == 0 {
				t.Fatalf("voice comparison omitted next_args with %d frames remaining", len(pcm)-end)
			}
		} else if len(view.NextArgs) != 0 {
			t.Errorf("final excerpt still offered next_args %q", view.NextArgs)
		}
		first, args = end, view.NextArgs
	}
	if number <= 2 {
		t.Error("the long voice excerpt must span multiple responses")
	}
	assertTree(t, root, before)
}

func readPerformanceComparison(t *testing.T, current projectIdentity, result commandResult) performanceComparison {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	assertProjectResult(t, result, current)
	var view performanceComparison
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertPerformanceClip(t *testing.T, clip comparisonClip, take recordingView, cue string, start, end int, pcm []int16) {
	t.Helper()
	if clip.Ref != take.Ref || clip.Scene != take.Scene || clip.Cue != cue || clip.SourceDigest != take.Digest ||
		clip.SourceSampleRate != take.SampleRate || clip.SourceStartFrame != start || clip.SourceEndFrame != end ||
		strings.TrimSpace(clip.Label) == "" {
		t.Errorf("performance clip %q must identify %s %s using %s at %d Hz in [%d, %d), got ref %q scene %q cue %q digest %q rate %d and [%d, %d)",
			clip.Label, take.Scene, cue, take.Ref, take.SampleRate, start, end,
			clip.Ref, clip.Scene, clip.Cue, clip.SourceDigest, clip.SourceSampleRate, clip.SourceStartFrame, clip.SourceEndFrame)
	}
	assertCompactComparisonPCM(t, clip, pcm[start:end])
}

func assertCompactComparisonPCM(t *testing.T, clip comparisonClip, want []int16) {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, listenAudioURL(t, clip.AudioURL))
	if rate != reviewRate || channels != 1 || len(pcm) != len(want) {
		t.Fatalf("%q must play %d frames in 16 kHz mono, got %d frames at %d Hz with %d channels",
			clip.Label, len(want), len(pcm)/channels, rate, channels)
	}
	for i := range pcm {
		if pcm[i] != want[i] {
			t.Fatalf("%q PCM frame %d = %d, want %d", clip.Label, i, pcm[i], want[i])
		}
	}
}
