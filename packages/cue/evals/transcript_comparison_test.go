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
)

type representativeComparison struct {
	Clips []struct {
		comparisonClip
		Timing string `json:"timing"`
	} `json:"clips"`
	Skipped []struct {
		Scene  string `json:"scene"`
		Reason string `json:"reason"`
	} `json:"skipped"`
}

func Test_CUE_043_CompareSelectsCleanExcerptsInSceneOrder(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	cardPath := filepath.Join(t.TempDir(), "pilot.json")
	pilot := voiceCard{Name: "Ferry Pilot", Direction: "Keep the replies clipped."}
	writeVoiceCard(t, cardPath, pilot)
	current, _ = importVoice(t, current, cardPath, "pilot", pilot)

	shared := spokenCue("exchange", "dispatcher", "The east pier is busy with arriving ferries, so stay offshore until the watch sends us the all clear.")
	interruption := spokenCue("interrupt", "pilot", "Keep the channel clear.")
	overlapStart := 750
	shared.StartMS, shared.DurationMS = &overlapStart, 2450
	interruption.StartMS, interruption.DurationMS = &overlapStart, 2450
	short := spokenCue("short", "dispatcher", "Stand by.")
	clean := spokenCue("clean", "dispatcher", "Follow the steady light along the shoreline until you reach the end of the breakwater.")
	current = writeBookScene(t, current, "z-opening", dialogueScene(source, short, shared, interruption, clean))
	reply := spokenCue("reply", "dispatcher", "I'll open the south gate when I see the white mast.")
	pilotLine := spokenCue("pilot-line", "pilot", "We have cleared the marker.")
	current = writeBookScene(t, current, "a-second", dialogueScene(source, pilotLine, reply))
	authoredOnly := short
	authoredOnly.StartMS, authoredOnly.DurationMS = &overlapStart, 150
	current = writeBookScene(t, current, "z-untimed", dialogueScene(source, authoredOnly))
	current = writeBookScene(t, current, "pilot-only", dialogueScene(source, pilotLine))
	current = writeBookScene(t, current, "out-of-order", dialogueScene(source, clean))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:out-of-order",
		"--base", current.Revision, "--reason", "Omit this scene from the comparison."))

	current, first, firstPCM := transcriptTake(t, current, "z-opening", "z-opening-read", 6600, 3050)
	current, second, secondPCM := transcriptTake(t, current, "a-second", "a-followup", 2400, -5400)
	current, untimed, _ := transcriptTake(t, current, "z-untimed", "untimed", 1100, 9100)

	// The shared segment is longer than the clean line and contains two speakers.
	// The brief uncontested line is first, so neither duration nor order alone
	// identifies the representative excerpt.
	segments := []transcriptSegment{
		{100, 420, short.Text},
		{600, 4100, shared.Text + " " + interruption.Text},
		{4550, 6050, clean.Text},
	}
	current = importTranscript(t, current, first, segments...)
	current = importTranscript(t, current, second,
		transcriptSegment{200, 680, pilotLine.Text}, transcriptSegment{820, 1890, reply.Text})

	referencePCM := slices.Repeat([]int16{6600}, 20*(reviewRate/1000))
	referenceFile := filepath.Join(t.TempDir(), "dispatch audition.wav")
	referenceWAV := pcm16WAV(reviewRate, 1, referencePCM)
	requireOK(t, os.WriteFile(referenceFile, referenceWAV, 0o644))
	permit := runRecordingCommand(t, "reference", referenceFile, "--voice", "dispatcher", "--purpose", "generation", "--permit-generation")
	assertInterviewSuccess(t, permit, current.Project)
	current = permit.projectIdentity
	voiceRef := "voice:dispatcher"
	beforeVoice := readVoiceSampleState(t, current, runRecordingCommand(t, "show", voiceRef))
	active := assertGenerationReference(t, current, runRecordingCommand(t, "show", voiceRef), referenceFile, voiceSampleDigest(referenceWAV), 20)
	requireOK(t, os.Remove(referenceFile))
	before := snapshotTree(t, root)

	call := func(args ...string) commandResult { return runRecordingCommand(t, args...) }
	defaultResult := call("compare", "dispatcher")
	view := readRepresentativeComparison(t, current, defaultResult)
	if len(view.Clips) != 3 {
		t.Fatalf("want a generation reference followed by one excerpt from each aligned scene, got %d clips", len(view.Clips))
	}
	assertComparisonReference(t, view.Clips[0].comparisonClip, active, referencePCM)
	firstClip, secondClip := view.Clips[1], view.Clips[2]
	assertEstimatedExcerpt(t, firstClip.comparisonClip, firstClip.Timing, first, "clean", segments[2], firstPCM)
	assertEstimatedExcerpt(t, secondClip.comparisonClip, secondClip.Timing, second, "reply",
		transcriptSegment{StartMS: 820, EndMS: 1890}, secondPCM)
	labels := []string{view.Clips[0].Label, firstClip.Label, secondClip.Label}
	slices.Sort(labels)
	if len(slices.Compact(labels)) != len(view.Clips) {
		t.Errorf("comparison labels must distinguish the reference and each performance, got %q", labels)
	}
	assertSkippedUntimedScene(t, view, untimed.Scene)

	override := readRepresentativeComparison(t, current, call("compare", "dispatcher", "z-opening:exchange:915:1230"))
	if len(override.Clips) != 2 {
		t.Fatalf("want a generation reference and one manually selected excerpt, got %d clips", len(override.Clips))
	}
	assertComparisonReference(t, override.Clips[0].comparisonClip, active, referencePCM)
	manual := override.Clips[1]
	assertPerformanceClip(t, manual.comparisonClip, first, "exchange", 915*16, 1230*16, firstPCM)
	if manual.Timing != "explicit" {
		t.Errorf("manual range timing = %q, want explicit", manual.Timing)
	}
	assertEquivalentWorkflowResults(t, defaultResult, call("compare", "dispatcher"))
	afterVoice := readVoiceSampleState(t, current, call("show", voiceRef))
	if !reflect.DeepEqual(afterVoice, beforeVoice) {
		t.Error("comparison changed voice settings or generation permission")
	}
	for _, take := range []recordingView{first, second, untimed} {
		assertTranscriptReviewState(t, current, take, call)
	}
	assertTree(t, root, before)

	// Exercise confirmed-span priority once the verified-anchors command lands.
	// Authored timing and review observations cannot supply this dependency.
	t.Run("confirmed span outranks transcript estimate", func(t *testing.T) {
		help := call("help", "mark")
		if help.status != 0 && help.Error.Code == "USAGE" {
			t.Skip("cue mark is not available yet")
		}
		mark := call("mark", first.Ref, "short", "125", "330", "--sha", first.Digest)
		assertInterviewSuccess(t, mark, current.Project)
		confirmed := readRepresentativeComparison(t, mark.projectIdentity, call("compare", "dispatcher"))
		if len(confirmed.Clips) != 3 {
			t.Fatalf("want the confirmed opening excerpt and an excerpt from the second scene, got %d clips", len(confirmed.Clips))
		}
		if confirmed.Clips[1].Timing != "confirmed" {
			t.Errorf("marked excerpt timing = %q, want confirmed", confirmed.Clips[1].Timing)
		}
		assertPerformanceClip(t, confirmed.Clips[1].comparisonClip, first, "short", 125*16, 330*16, firstPCM)
		assertEstimatedExcerpt(t, confirmed.Clips[2].comparisonClip, confirmed.Clips[2].Timing, second, "reply",
			transcriptSegment{StartMS: 820, EndMS: 1890}, secondPCM)
	})
}

func Test_CUE_043_CompareReportsUntimedSceneAndAcceptsManualRange(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	call := func(args ...string) commandResult { return f.run(t, args...) }
	result := call("compare", "dispatcher")
	view := readRepresentativeComparison(t, f.current, result)
	if len(view.Clips) != 0 {
		t.Errorf("an untimed scene produced %d speculative clips", len(view.Clips))
	}
	assertSkippedUntimedScene(t, view, f.take.Scene)

	manual := readRepresentativeComparison(t, f.current, call("compare", "dispatcher", "01:answer:15:75"))
	if len(manual.Clips) != 1 || len(manual.Skipped) != 0 {
		t.Fatalf("a manual selection must resolve the skipped scene, got %d clips and skips %+v", len(manual.Clips), manual.Skipped)
	}
	assertPerformanceClip(t, manual.Clips[0].comparisonClip, f.take, "answer", 15*16, 75*16, f.pcm)
	assertTranscriptReviewState(t, f.current, f.take, call)
}

func readRepresentativeComparison(t *testing.T, current projectIdentity, result commandResult) representativeComparison {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	assertProjectResult(t, result, current)
	assertReviewUnapproved(t, result)
	var view representativeComparison
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertComparisonReference(t *testing.T, clip comparisonClip, active generationVoiceReference, pcm []int16) {
	t.Helper()
	if clip.SourceDigest != active.SourceDigest || clip.Scene != "" ||
		!strings.Contains(strings.ToLower(clip.Label), "generation") {
		t.Errorf("first clip must label the active local generation reference, got %q from %q", clip.Label, clip.SourceDigest)
	}
	assertCompactComparisonPCM(t, clip, pcm)
}

func assertEstimatedExcerpt(t *testing.T, clip comparisonClip, timing string, take recordingView, cue string, evidence transcriptSegment, pcm []int16) {
	t.Helper()
	if timing != "estimated" || !regexp.MustCompile(`(?i)\b(approximat\w*|estimat\w*)\b`).MatchString(clip.Label) {
		t.Errorf("clip %q must label its approximate timing, got timing %q", clip.Label, timing)
	}
	start, end := clip.SourceStartFrame, clip.SourceEndFrame
	if start < evidence.StartMS*16 || end > evidence.EndMS*16 || start >= end {
		t.Fatalf("estimate [%d, %d) must come from clean speech in [%d, %d) ms", start, end, evidence.StartMS, evidence.EndMS)
	}
	assertPerformanceClip(t, clip, take, cue, start, end, pcm)
}

func assertSkippedUntimedScene(t *testing.T, view representativeComparison, scene string) {
	t.Helper()
	if len(view.Skipped) != 1 || view.Skipped[0].Scene != scene || strings.TrimSpace(view.Skipped[0].Reason) == "" {
		t.Errorf("want a skip with a reason for only %s, got %+v", scene, view.Skipped)
	}
}
