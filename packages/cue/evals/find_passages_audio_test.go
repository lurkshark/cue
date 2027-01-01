package evals_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type passageRange struct {
	StartMS int `json:"start_ms"`
	EndMS   int `json:"end_ms"`
}

type passageAttack struct {
	TimeMS int `json:"time_ms"`
}

type measuredPassageTone struct {
	passageRange
	Frequency float64 `json:"frequency_hz"`
}

type passageAnalysis struct {
	StartFrame       int       `json:"start_frame"`
	EndFrame         int       `json:"end_frame"`
	DurationMS       int       `json:"duration_ms"`
	ChannelPeaks     []float64 `json:"channel_peaks"`
	RMS              float64
	QuietSpans       []passageRange  `json:"quiet_spans"`
	AttackCandidates []passageAttack `json:"attack_candidates"`
	Tones            []measuredPassageTone
}

func passageReports(t *testing.T, root, code string, files ...string) runPreview {
	t.Helper()
	return decodePreview(t, runRecordingScript(t, root, "", code, files...))
}

func passageReport[T any](t *testing.T, preview runPreview, index int) T {
	t.Helper()
	if index >= len(preview.Reports) {
		t.Fatalf("missing report %d in %s", index, preview.Reports)
	}
	var result T
	requireOK(t, json.Unmarshal(preview.Reports[index], &result))
	return result
}

func passageTone(frame, hz, amplitude int) int16 {
	return int16(math.Round(float64(amplitude) * math.Sin(2*math.Pi*float64(frame*hz)/48_000)))
}

func Test_CUE_468_AnalyzeUsesLooseAndStagedAudioClocks(t *testing.T) {
	t.Chdir(t.TempDir())
	path := writeListeningSignal(t, t.TempDir(), "voice.wav", 48000, 2, 48*1600, func(frame, channel int) int16 {
		ms := frame / 48
		if ms >= 990 && ms < 1390 {
			return passageTone(frame, 650, 12000-6000*channel)
		}
		return 0
	})
	loose := evalValue[passageAnalysis](t, callScript(t, "", "", previewTime, "", "eval", "--file", "loose="+path, `review.analyze(files["loose"].audio)`))
	if loose.DurationMS != 1600 || loose.StartFrame != 0 || loose.EndFrame != 48*1600 ||
		len(loose.ChannelPeaks) != 2 || math.Abs(loose.ChannelPeaks[0]-12000.0/32768) > .005 ||
		math.Abs(loose.ChannelPeaks[1]-6000.0/32768) > .005 || loose.RMS <= 0 {
		t.Errorf("whole loose analysis used incorrect duration or levels: %+v", loose)
	}
	root := recordingProject(t, "integrated-scene@2", "")
	staged := passageReports(t, root, `take = project.scene("07").add_take("performance", files["loose"].audio, id="mid")
edit = take.audio.clip(400, 1540).gain(-6)
report(review.analyze(edit))
report(review.analyze(edit, start_ms=300, end_ms=1050))
report(review.analyze(edit, end_ms=300))
report(review.analyze(edit, start_ms=1000))`, "loose="+path)
	if len(staged.Changes) != 1 {
		t.Fatalf("expected an unapplied recording, got %+v", staged.Changes)
	}
	whole := passageReport[passageAnalysis](t, staged, 0)
	a := passageReport[passageAnalysis](t, staged, 1)
	if whole.DurationMS != 1140 || whole.StartFrame != 0 || whole.EndFrame != 1140*48 ||
		a.DurationMS != 750 || a.StartFrame != 300*48 || a.EndFrame != 1050*48 {
		t.Errorf("analysis boundaries on the edited value = %+v and %+v", whole, a)
	}
	if len(a.ChannelPeaks) != 2 || len(loose.ChannelPeaks) != 2 || math.Abs(a.ChannelPeaks[0]-loose.ChannelPeaks[0]*math.Pow(10, -.3)) > .005 {
		t.Errorf("analysis peak must reflect the staged gain, got %v from %v", a.ChannelPeaks, loose.ChannelPeaks)
	}
	if !slices.ContainsFunc(a.QuietSpans, func(span passageRange) bool { return span.StartMS == 300 && absPassageMS(span.EndMS-590) <= 10 }) ||
		!slices.ContainsFunc(a.AttackCandidates, func(attack passageAttack) bool {
			return absPassageMS(attack.TimeMS-590) <= 10
		}) ||
		!slices.ContainsFunc(a.Tones, func(tone measuredPassageTone) bool {
			return tone.StartMS >= 570 && tone.StartMS < tone.EndMS && tone.EndMS <= 1010 && math.Abs(tone.Frequency-650) <= 35
		}) {
		t.Errorf("quiet, attacks and tones must refer to the edit's time origin, got %+v", a)
	}
	for _, want := range []struct{ report, start, end int }{{2, 0, 300}, {3, 1000, 1140}} {
		got := passageReport[passageAnalysis](t, staged, want.report)
		if got.StartFrame != want.start*48 || got.EndFrame != want.end*48 {
			t.Errorf("omitted endpoint should mean the corresponding audio boundary, got %+v", got)
		}
	}
	scriptFailure(t, callScript(t, "", "", previewTime, "", "eval", "--file", "loose="+path,
		`review.analyze(files["loose"].audio, start_ms=500, end_ms=400)`), "")
}

func absPassageMS(value int) int {
	return max(value, -value)
}

func Test_CUE_469_WindowsAreLabeledPlayableAndPaddedOnTheAudioClock(t *testing.T) {
	listeningCache(t)
	t.Chdir(t.TempDir())
	const endMS = 1550
	path := writeListeningSignal(t, t.TempDir(), "two-passages.wav", 48000, 2, 48*endMS, func(frame, channel int) int16 {
		ms := frame / 48
		if ms >= 190 && ms < 520 || ms >= 1070 && ms < 1370 {
			return passageTone(frame, 500, 9000-2000*channel)
		}
		return 0
	})
	for _, focus := range []string{"endings", "attacks", "tones", "quiet"} {
		t.Run(focus, func(t *testing.T) {
			result := passageReports(t, "", fmt.Sprintf(`for window in review.windows(files["source"].audio, focus=%q):
	    report([window["label"], window["start_ms"], window["end_ms"], window["audio"].frames])
	    listen(window["audio"], label=window["label"])`, focus), "source="+path)
			if len(result.Audio) == 0 || len(result.Audio) != len(result.Reports) || len(result.Changes) != 0 {
				t.Fatalf("%s windows must supply corresponding audio and positions: %+v", focus, result)
			}
			lastPassage := false
			for i, raw := range result.Audio {
				entry := listeningAudio{}
				requireOK(t, json.Unmarshal(raw, &entry))
				fields := passageReport[[]json.RawMessage](t, result, i)
				if len(fields) != 4 {
					t.Fatalf("expected a label, a range and the clip size, got %s", fields)
				}
				var label string
				var start, end, frames int
				requireOK(t, json.Unmarshal(fields[0], &label))
				requireOK(t, json.Unmarshal(fields[1], &start))
				requireOK(t, json.Unmarshal(fields[2], &end))
				requireOK(t, json.Unmarshal(fields[3], &frames))
				if strings.TrimSpace(label) == "" || entry.Label != label || start < 0 || end > endMS || start >= end || frames != (end-start)*48 {
					t.Fatalf("%s window lacks a playable labeled range: %s, %+v", focus, fields, entry)
				}
				wav := listenInStereo(t, "", entry)
				original := listenAt(t, "", previewTime, path, "--stereo", "--start", fmt.Sprint(start), "--end", fmt.Sprint(end))
				assertSamples(t, wav.PCM, playbackWAV(t, original.Audio).PCM)
				if focus == "attacks" && !(start == 0 && absPassageMS(end-540) <= 20 || absPassageMS(start-720) <= 10 && absPassageMS(end-1420) <= 20) {
					t.Errorf("attack window %d..%d lacks the required 350 ms padding or boundary clipping", start, end)
				}
				if focus == "endings" && start <= 1070 && end == endMS && absPassageMS(start-720) <= 20 {
					lastPassage = true
				}
			}
			if focus == "endings" && !lastPassage {
				t.Errorf("no ending window included the final voiced passage and its requested context: %s", result.Reports)
			}
		})
	}
	for _, focus := range []string{"endings", "attacks", "tones"} {
		got := evalAt[[]json.RawMessage](t, "", previewTime, fmt.Sprintf(`review.windows(audio.silence(1000), focus=%q)`, focus))
		if len(got) != 0 {
			t.Errorf("silence supplied %s events: %s", focus, got)
		}
	}
	scriptFailure(t, callScript(t, "", "", previewTime, "", "eval", `review.windows(audio.silence(1000), focus="unrecognized")`), "")
}

func Test_CUE_470_FindRanksExactAndImperfectCopiesWithoutCommitting(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	dir := t.TempDir()
	const sampleFrames = 48 * 80
	shape := make([]int, sampleFrames)
	noise := make([]int, sampleFrames)
	random := uint32(6)
	for n := range shape {
		random = random*1664525 + 1013904223
		shape[n] = int(int16(random>>16)) / 5
		random = random*1664525 + 1013904223
		noise[n] = int(int16(random>>16)) / 5
	}
	sample := writeListeningSignal(t, dir, "sample.wav", 48000, 2, sampleFrames, func(frame, channel int) int16 {
		return int16(shape[frame])
	})
	target := writeListeningSignal(t, dir, "target.wav", 48000, 2, 48*1150, func(frame, channel int) int16 {
		switch {
		case frame >= 48*120 && frame < 48*120+sampleFrames:
			i := frame - 48*120
			return int16(shape[i] + 3*noise[i]/2)
		case frame >= 48*720 && frame < 48*720+sampleFrames:
			return int16(shape[frame-48*720])
		}
		return 0
	})
	commitRecording(t, root, "07", "performance", "target", target)
	find := func(t *testing.T) commandResult {
		t.Helper()
		return runRecordingScript(t, root, "", `report(review.find(files["sample"].audio, project.take("target").audio))`, "sample="+sample)
	}

	t.Run("placements", func(t *testing.T) {
		requireScriptHelp(t, root, "scene.place", "place-sounds")
		setup := saveRecordingScript(t, root, "", `project.add_sound("sample", files["sample"].audio)
project.scene("07").place(project.sound("sample").audio, id="chosen", at_ms=400)`, "sample="+sample)
		receiptOf(t, applyAt(t, root, previewTime, setup.ID, "Place the sample at the chosen position"))
		const placements = `project.scene("07").placements`
		before := evalAt[json.RawMessage](t, root, previewTime, placements)
		var placed []json.RawMessage
		requireOK(t, json.Unmarshal(before, &placed))
		if len(placed) != 1 {
			t.Fatalf("expected one existing placement, got %s", before)
		}
		decodePreview(t, find(t))
		assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, placements), before)
	})

	t.Run("decisions", func(t *testing.T) {
		requireScriptHelp(t, root, "project.decide", "policy-and-decisions")
		const reason = "Approve the selected synthetic recording"
		commitIntake(t, root, fmt.Sprintf(`project.decide("take:target", "approve", %q)`, reason), "Record the approval")
		const ledger = `[project.approvals, project.decisions]`
		before := evalAt[json.RawMessage](t, root, previewTime, ledger)
		if !containsExactValue(before, reason) {
			t.Fatalf("expected the existing approval decision, got %s", before)
		}
		decodePreview(t, find(t))
		assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, ledger), before)
	})

	initial := callScript(t, root, "", previewTime, "", "next").projectIdentity
	result := find(t)
	output := decodePreview(t, result)
	matches := passageReport[[]struct {
		passageRange
		Score     float64
		Uncertain bool
	}](t, output, 0)
	if len(matches) < 2 || matches[0].Uncertain ||
		absPassageMS(matches[0].StartMS-720) > 5 || absPassageMS(matches[0].EndMS-800) > 5 {
		t.Fatalf("the first match should be the confident exact copy, got %+v", matches)
	}
	weak := false
	for i, match := range matches {
		if i > 0 && matches[i-1].Score < match.Score {
			t.Errorf("matches are not ranked by score: %+v", matches)
		}
		if absPassageMS(match.StartMS-120) <= 5 && absPassageMS(match.EndMS-200) <= 5 && match.Uncertain && match.Score < matches[0].Score {
			weak = true
		}
	}
	if !weak {
		t.Errorf("the weaker early occurrence was not flagged: %+v", matches)
	}
	marks := evalAt[[]json.RawMessage](t, root, previewTime, `project.take("target").marks`)
	if len(marks) != 0 || result.projectIdentity != initial || len(output.Changes) != 0 || len(output.Audio) != 0 {
		t.Errorf("finding matches changed production state or started playback: %s, marks %s", result.body, marks)
	}
}

func Test_CUE_481_LongSourceLatePlaybackAndMeasurementDebitOnlyTheirRange(t *testing.T) {
	listeningCache(t)
	t.Chdir(t.TempDir())
	const rate, sourceMS = 48000, 60 * 60 * 1000
	const from, to = sourceMS - 12000, sourceMS - 2000
	path := filepath.Join(t.TempDir(), "hour.wav")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	requireOK(t, err)
	_, err = f.Write(recordingWAVHeader(rate, 1, sourceMS*48))
	requireOK(t, err)
	requireOK(t, f.Truncate(int64(44+sourceMS*48*2)))
	loud := make([]byte, 2*48*20)
	for frame := range 48 * 20 {
		binary.LittleEndian.PutUint16(loud[frame*2:], uint16(passageTone(frame, 900, 12000)))
	}
	_, err = f.WriteAt(loud, int64(44+(from+1100)*48*2))
	requireOK(t, err)
	requireOK(t, f.Close())
	t.Run("measurement", func(t *testing.T) {
		analysis := callWithAudioStats(t, "", "", "eval", "--file", "hour="+path,
			fmt.Sprintf(`review.analyze(files["hour"].audio, start_ms=%d, end_ms=%d)`, from, to))
		got := evalValue[passageAnalysis](t, analysis)
		if got.DurationMS != 10000 || got.StartFrame != from*48 || got.EndFrame != to*48 || len(got.AttackCandidates) == 0 {
			t.Errorf("late-range measurement = %+v", got)
		}
		assertAudioWork(t, analysis, audioWork{DecodedFrames: 480000})
	})
	t.Run("playback", func(t *testing.T) {
		code := fmt.Sprintf(`listen(files["hour"].audio.clip(%d, %d), label="Late excerpt")`, from, to)
		result := callWithAudioStats(t, "", "", recordingScriptArguments(code, []string{"hour=" + path})...)
		preview := decodePreview(t, result)
		if len(preview.Audio) != 1 {
			t.Fatalf("ten-second playback must succeed, got %s", result.body)
		}
		var entry listeningAudio
		requireOK(t, json.Unmarshal(preview.Audio[0], &entry))
		assertListeningEntry(t, entry, clipRange(from, to), "")
		assertAudioWork(t, result, audioWork{DecodedFrames: 480000})
	})
}

func Test_CUE_481_AudioBudgetIsCumulativeAndNamesApplicableCommand(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	path, _ := recordingWAV(t, t.TempDir(), "source.wav", 2, 48000*2, 9000)
	commitRecording(t, root, "07", "performance", "audio-budget", path)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	const limits = `{"audio_frames":48000}`
	for _, tc := range []struct {
		name, operations string
		suggestCheck     bool
	}{
		{"measure", `report(review.analyze(a, start_ms=0, end_ms=600))
report(review.analyze(a, start_ms=900, end_ms=1500))`, true},
		{"return", `listen(a.clip(0, 600), label="First")
listen(a.clip(900, 1500), label="Second")`, false},
		{"return silence", `quiet = audio.silence(600)
listen(quiet, label="First")
listen(quiet, label="Second")`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := titleEdit("An audio budget error discards this edit") + "\na = project.take(\"audio-budget\").audio\n" + tc.operations
			result := runRecordingScript(t, root, limits, code)
			diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
			help := diagnostic.Message + " " + diagnostic.Hint
			if diagnostic.Limit != "audio_frames" || tc.suggestCheck && !strings.Contains(help, "cue check") && !strings.Contains(help, "cue render") {
				t.Errorf("audio exhaustion must name its limit and an applicable command, got %s", result.body)
			}
			assertResultOmits(t, result.body, []string{"audio", "changes", "reports"})
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
		})
	}
}
