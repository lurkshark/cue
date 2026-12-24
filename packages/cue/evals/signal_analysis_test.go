package evals_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

type analysisSpan struct {
	StartMS int `json:"start_ms"`
	EndMS   int `json:"end_ms"`
}

type analysisTone struct {
	analysisSpan
	FrequencyHz   float64 `json:"frequency_hz"`
	Concentration float64 `json:"concentration"`
}

type analysisAttack struct {
	TimeMS int     `json:"time_ms"`
	RiseDB float64 `json:"rise_db"`
}

type signalAnalysis struct {
	Ref              string           `json:"ref"`
	SourceSampleRate int              `json:"source_sample_rate"`
	StartFrame       int              `json:"start_frame"`
	EndFrame         int              `json:"end_frame"`
	ChannelPeaks     []*float64       `json:"channel_peaks"`
	DownmixedPeak    *float64         `json:"downmixed_peak"`
	RMS              *float64         `json:"rms"`
	QuietSpans       []analysisSpan   `json:"quiet_spans"`
	Tones            []analysisTone   `json:"tones"`
	AttackCandidates []analysisAttack `json:"attack_candidates"`
	Compare          *signalAnalysis  `json:"compare"`
}

func Test_CUE_048_AnalyzeUnequalFileAndRetainedTakeRanges(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	const rate, takeRate = 44100, 16000
	input := filepath.Join(t.TempDir(), "second reading.wav")
	takePCM := make([]int16, 160*takeRate/1000)
	for frame := range takePCM {
		takePCM[frame] = int16(10240 * (1 - 2*(frame%2)))
	}
	requireOK(t, os.WriteFile(input, pcm16WAV(takeRate, 1, takePCM), 0o644))
	current, take := importRecording(t, current, input, "01", "performance", "retained:reading")
	requireOK(t, os.Remove(input))

	const file = "first reading.wav"
	writeStory(t, filepath.Join(root, file), "Invalid competing file at the project root.")
	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	pcm := make([]int16, 2*rate)
	activeStart, activeEnd := analysisFrame(211, rate), analysisFrame(443, rate)
	start, end := analysisFrame(101, rate), analysisFrame(703, rate)
	for frame := range rate {
		sign := int16(1 - 2*(frame%2))
		switch {
		case frame < start || frame >= end:
			pcm[2*frame], pcm[2*frame+1] = 30000*sign, 26000*sign
		case frame >= activeStart && frame < activeEnd:
			pcm[2*frame], pcm[2*frame+1] = -16384*sign, 8192*sign
		}
	}
	format, data := pcm16Chunks(rate, 2, pcm)
	requireOK(t, os.WriteFile(file, riffWAV(wavChunk{"JUNK", []byte("odd")}, format, data), 0o644))
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)

	fileArgs, takeArgs := []string{file, "101", "703"}, []string{take.Ref, "37", "137"}
	for _, takeFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("take first %t", takeFirst), func(t *testing.T) {
			first, second := fileArgs, takeArgs
			if takeFirst {
				first, second = takeArgs, fileArgs
			}
			args := append([]string{"--project", root, "analyze"}, first...)
			result := runRecordingCommand(t, append(append(args, "--compare"), second...)...)
			view := readSignalAnalysis(t, result)
			assertProjectResult(t, result, current)
			if view.Compare == nil {
				t.Fatalf("expected both measured windows, got %s", result.body)
			}
			fileView, takeView := view, *view.Compare
			if takeFirst {
				fileView, takeView = takeView, fileView
			}
			assertAnalysisInterval(t, fileView, rate, start, end)
			assertAnalysisInterval(t, takeView, takeRate, 37*16, 137*16)
			if takeView.Ref != take.Ref {
				t.Errorf("compared take ref = %q, want %q", takeView.Ref, take.Ref)
			}
			const monoPeak = 0.125
			assertAnalysisLevels(t, fileView, []float64{0.5, 0.25}, monoPeak,
				monoPeak*math.Sqrt(float64(activeEnd-activeStart)/float64(end-start)))
			assertAnalysisLevels(t, takeView, []float64{0.3125}, 0.3125, 0.3125)
			wantQuiet := []analysisSpan{{101, 211}, {443, 703}}
			if len(fileView.QuietSpans) != len(wantQuiet) || len(takeView.QuietSpans) != 0 {
				t.Fatalf("expected two quiet spans in the file and none in the take, got %+v and %+v", fileView.QuietSpans, takeView.QuietSpans)
			}
			for i, span := range fileView.QuietSpans {
				if span.StartMS < 101 || span.EndMS > 703 || span.StartMS >= span.EndMS {
					t.Errorf("quiet span escaped the measured source interval: %+v", span)
				}
				assertAnalysisSpanNear(t, span, wantQuiet[i], 40)
			}
		})
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_048_AnalyzeSilenceWithFractionalEOF(t *testing.T) {
	t.Chdir(t.TempDir())
	const rate, frames, file = 44100, 4411, "silence.wav"
	requireOK(t, os.WriteFile(file, pcm16WAV(rate, 2, make([]int16, 2*frames)), 0o644))
	result := runRecordingCommand(t, "analyze", file, "23", "101", "--compare", file)
	view := readSignalAnalysis(t, result)
	if view.Compare == nil {
		t.Fatal("expected a second measurement for the whole source")
	}
	assertAnalysisInterval(t, view, rate, analysisFrame(23, rate), frames)
	assertAnalysisInterval(t, *view.Compare, rate, 0, frames)
	var primary, comparison map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &primary))
	requireOK(t, json.Unmarshal(primary["compare"], &comparison))
	for _, fields := range []map[string]json.RawMessage{primary, comparison} {
		for _, key := range []string{"channel_peaks", "downmixed_peak", "rms"} {
			if _, found := fields[key]; !found {
				t.Errorf("silence must report %s or its explicit absence", key)
			}
		}
	}
	for _, window := range []signalAnalysis{view, *view.Compare} {
		levels := append(slices.Clone(window.ChannelPeaks), window.DownmixedPeak, window.RMS)
		for _, level := range levels {
			if level != nil && *level != 0 {
				t.Errorf("silence level = %v, want zero or absence", *level)
			}
		}
	}
}

func Test_CUE_048_AnalyzeRejectsInvalidRanges(t *testing.T) {
	t.Chdir(t.TempDir())
	const file = "short.wav"
	requireOK(t, os.WriteFile(file, pcm16WAV(16000, 1, make([]int16, 1600)), 0o644))
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"negative start", []string{file, "-1", "50"}},
		{"empty", []string{file, "30", "30"}},
		{"reversed", []string{file, "31", "30"}},
		{"fractional", []string{file, "1.5", "30"}},
		{"past EOF", []string{file, "90", "101"}},
		{"overflow", []string{file, "0", "9223372036854775808"}},
		{"comparison past EOF", []string{file, "0", "20", "--compare", file, "30", "101"}},
		{"invalid comparison before source access", []string{"missing.wav", "0", "20", "--compare", file, "30", "10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runRecordingCommand(t, append([]string{"analyze"}, tc.args...)...)
			assertInterviewRejection(t, result)
			var receipt struct {
				Error struct{ Subject string }
				signalAnalysis
			}
			requireOK(t, json.Unmarshal(result.body, &receipt))
			if result.Error.Code != "INVALID_ANALYSIS_RANGE" || receipt.Error.Subject != file {
				t.Errorf("expected a range diagnostic for %q, got %s", file, result.body)
			}
			if receipt.EndFrame != 0 || receipt.Compare != nil || receipt.RMS != nil {
				t.Errorf("invalid range returned measurements: %s", result.body)
			}
		})
	}
	assertInterviewRejection(t, runRecordingCommand(t, "analyze", file, "20"))
}

func Test_CUE_048_AnalyzeLateStereoWindow(t *testing.T) {
	t.Chdir(t.TempDir())
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	const rate, origin, end = 48000, 180000, 180420
	const toneStart, toneEnd = origin + 83, origin + 339
	const name = "long stereo master.wav"

	// Write a complete WAV with a sparse silent lead-in and an audible window.
	const frameBytes = 4
	const totalDataBytes = (end + 2000) * 48 * frameBytes
	header := pcm16WAV(rate, 2, nil)
	binary.LittleEndian.PutUint32(header[4:], totalDataBytes+uint32(len(header))-8)
	binary.LittleEndian.PutUint32(header[len(header)-4:], totalDataBytes)
	clip := make([]int16, 2*analysisFrame(end-origin, rate))
	addAnalysisStereoTone(clip, rate, toneStart-origin, toneEnd-origin, 1950)
	_, data := pcm16Chunks(rate, 2, clip)
	file, err := os.Create(name)
	requireOK(t, err)
	t.Cleanup(func() { file.Close() })
	_, err = file.Write(header)
	requireOK(t, err)
	_, err = file.WriteAt(data.body, int64(len(header)+analysisFrame(origin, rate)*frameBytes))
	requireOK(t, err)
	requireOK(t, file.Truncate(int64(len(header)+totalDataBytes)))
	requireOK(t, file.Close())

	// Measure total allocations around the public call. An allowance of 16 MiB
	// leaves ample room for a 420 ms analysis and rules out buffering 33 MiB of PCM.
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	result := runRecordingCommand(t, "analyze", name, "180000", "180420")
	runtime.ReadMemStats(&after)
	view := readSignalAnalysis(t, result)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 16<<20 {
		t.Errorf("a 420 ms analysis allocated %.1f MiB for a %d MiB source", float64(allocated)/(1<<20), totalDataBytes>>20)
	}
	assertAnalysisInterval(t, view, rate, origin*48, end*48)
	assertAnalysisTones(t, view.Tones, []expectedAnalysisTone{{analysisSpan{toneStart, toneEnd}, 1950}}, analysisSpan{origin, end})
}

func Test_CUE_048_AnalyzeHelpBypassesBrokenProject(t *testing.T) {
	t.Chdir(t.TempDir())
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	topic := runRecordingCommand(t, "help", "analyze")
	if topic.status != 0 {
		t.Fatalf("expected analysis help despite the broken project, got %s", topic.body)
	}
	assertEquivalentWorkflowResults(t, topic, runRecordingCommand(t, "analyze", "--help"))
	for _, result := range []commandResult{topic, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\banalyze\s+<?FILE\b.*START_MS.*END_MS.*--compare\s+<?FILE\b`)
	}
	assertWorkflowGuidance(t, topic.body, `\btake:`)
	assertWorkflowGuidance(t, topic.body, `\banalyze\s+[^<>\r\n]+\.wav\b`)
}

func Test_CUE_049_AnalyzeSustainedTonesInSourceOrder(t *testing.T) {
	orra, err := os.ReadFile("../../../testdata/radio/relay.wav")
	requireOK(t, err)
	t.Chdir(t.TempDir())
	requireOK(t, os.WriteFile("Point Orra.wav", orra, 0o644))

	const shiftedRate = 32000
	shifted := make([]int16, 2*analysisFrame(1500, shiftedRate))
	addAnalysisStereoTone(shifted, shiftedRate, 260, 570, 523)
	addAnalysisStereoTone(shifted, shiftedRate, 760, 1190, 1013)
	requireOK(t, os.WriteFile("rising.wav", pcm16WAV(shiftedRate, 2, shifted), 0o644))

	for _, tc := range []struct {
		name  string
		args  []string
		span  analysisSpan
		tones []expectedAnalysisTone
	}{
		{"Point Orra", []string{"Point Orra.wav"}, analysisSpan{0, 3001}, []expectedAnalysisTone{
			{analysisSpan{500, 900}, 880}, {analysisSpan{1200, 1600}, 440},
		}},
		{"shifted and rising", []string{"rising.wav", "153", "1310"}, analysisSpan{153, 1310}, []expectedAnalysisTone{
			{analysisSpan{260, 570}, 523}, {analysisSpan{760, 1190}, 1013},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := readSignalAnalysis(t, runRecordingCommand(t, append([]string{"analyze"}, tc.args...)...))
			assertAnalysisTones(t, view.Tones, tc.tones, tc.span)
			if tc.name == "Point Orra" {
				assertAnalysisInterval(t, view, 48000, 0, 144001)
			}
		})
	}
}

func Test_CUE_049_AnalyzeGroupsRingingHitsAndSuppressesSilence(t *testing.T) {
	t.Chdir(t.TempDir())
	const rate, name = 32000, "ringing.wav"
	hits := []int{347, 1037}
	pcm := make([]int16, analysisFrame(1700, rate))
	for _, hit := range hits {
		for i := range analysisFrame(450, rate) {
			seconds := float64(i) / rate
			ring := 0.75*math.Cos(2*math.Pi*650*seconds) + 0.25*math.Cos(2*math.Pi*1130*seconds)
			pcm[analysisFrame(hit, rate)+i] = int16(24000 * math.Exp(-seconds/0.09) * ring)
		}
	}
	requireOK(t, os.WriteFile(name, pcm16WAV(rate, 1, pcm), 0o644))
	result := runRecordingCommand(t, "analyze", name, "173", "1600")
	view := readSignalAnalysis(t, result)
	if len(view.AttackCandidates) != len(hits) {
		t.Fatalf("expected one attack per ringing hit, got %+v", view.AttackCandidates)
	}
	for i, candidate := range view.AttackCandidates {
		if math.Abs(float64(candidate.TimeMS-hits[i])) > 35 || candidate.RiseDB <= 0 || math.IsInf(candidate.RiseDB, 0) || math.IsNaN(candidate.RiseDB) {
			t.Errorf("expected a candidate with positive finite rise near %d ms, got %+v", hits[i], candidate)
		}
	}
	assertWorkflowGuidance(t, result.body, `(?i)\b(candidate\w*|estimat\w*|suggest\w*)\b`)
	assertWorkflowGuidance(t, result.body, `(?i)\b(listen\w*|by ear|audition\w*)\b`)
	assertReviewUnapproved(t, result)

	silent := readSignalAnalysis(t, runRecordingCommand(t, "analyze", name, "29", "279"))
	assertAnalysisInterval(t, silent, rate, 29*32, 279*32)
	if len(silent.Tones) != 0 || len(silent.AttackCandidates) != 0 {
		t.Errorf("silence yielded tones %+v or attacks %+v", silent.Tones, silent.AttackCandidates)
	}
}

func analysisFrame(ms, rate int) int { return int((int64(ms)*int64(rate) + 999) / 1000) }

func addAnalysisStereoTone(pcm []int16, rate, startMS, endMS int, hz float64) {
	start, end := analysisFrame(startMS, rate), analysisFrame(endMS, rate)
	for frame := start; frame < end; frame++ {
		sample := math.Sin(2 * math.Pi * hz * float64(frame-start) / float64(rate))
		pcm[2*frame] = int16(16000 * sample)
		pcm[2*frame+1] = int16(7000 * sample)
	}
}

func readSignalAnalysis(t *testing.T, result commandResult) signalAnalysis {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("analyze must succeed, got status %d and %s", result.status, result.body)
	}
	var view signalAnalysis
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertAnalysisInterval(t *testing.T, view signalAnalysis, rate, start, end int) {
	t.Helper()
	if view.SourceSampleRate != rate || view.StartFrame != start || view.EndFrame != end {
		t.Errorf("measured [%d, %d) at %d Hz, want [%d, %d) at %d Hz", view.StartFrame, view.EndFrame, view.SourceSampleRate, start, end, rate)
	}
}

func assertAnalysisLevels(t *testing.T, view signalAnalysis, peaks []float64, monoPeak, rms float64) {
	t.Helper()
	assertLevel := func(name string, got *float64, want float64) {
		t.Helper()
		const tolerance = 0.0005
		if got == nil {
			t.Errorf("missing %s, want %.6f", name, want)
		} else if math.IsNaN(*got) || math.Abs(*got-want) > tolerance {
			t.Errorf("%s = %.6f, want %.6f within %g", name, *got, want, tolerance)
		}
	}
	if len(view.ChannelPeaks) != len(peaks) {
		t.Errorf("reported %d channel peaks, want %d", len(view.ChannelPeaks), len(peaks))
	} else {
		for i, peak := range peaks {
			assertLevel(fmt.Sprintf("channel %d peak", i+1), view.ChannelPeaks[i], peak)
		}
	}
	assertLevel("mono peak", view.DownmixedPeak, monoPeak)
	assertLevel("mono RMS", view.RMS, rms)
}

func assertAnalysisSpanNear(t *testing.T, got, want analysisSpan, tolerance int) {
	t.Helper()
	if math.Abs(float64(got.StartMS-want.StartMS)) > float64(tolerance) ||
		math.Abs(float64(got.EndMS-want.EndMS)) > float64(tolerance) {
		t.Errorf("span %+v, want %+v within %d ms", got, want, tolerance)
	}
}

type expectedAnalysisTone struct {
	analysisSpan
	frequencyHz float64
}

func assertAnalysisTones(t *testing.T, got []analysisTone, want []expectedAnalysisTone, window analysisSpan) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("reported tones %+v, want %d sustained tones", got, len(want))
	}
	lastEnd := window.StartMS
	for i, tone := range got {
		if tone.StartMS < lastEnd || tone.EndMS > window.EndMS || tone.EndMS <= tone.StartMS {
			t.Errorf("tone %d is out of order, empty or outside the requested source interval: %+v", i+1, tone)
		}
		lastEnd = tone.EndMS
		if math.IsNaN(tone.FrequencyHz) || math.Abs(tone.FrequencyHz/want[i].frequencyHz-1) > 0.03 {
			t.Errorf("tone %d frequency = %.2f Hz, want %.2f Hz within 3%%", i+1, tone.FrequencyHz, want[i].frequencyHz)
		}
		if math.IsNaN(tone.Concentration) || tone.Concentration <= 0 || tone.Concentration > 1 {
			t.Errorf("tone %d needs positive normalized concentration, got %v", i+1, tone.Concentration)
		}
		assertAnalysisSpanNear(t, tone.analysisSpan, want[i].analysisSpan, 90)
	}
}
