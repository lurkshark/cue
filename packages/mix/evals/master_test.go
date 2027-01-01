package evals

import (
	"bytes"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
	"github.com/lurkshark/cue/packages/mix"
)

func msFrames(ms int64) int64 { return ms * mix.WorkingRate / 1000 }

func sineFrame(i int, frequency, amplitude float64) int16 {
	phase := 2 * math.Pi * frequency * float64(i) / mix.WorkingRate
	return int16(math.Round(math.Sin(phase) * amplitude))
}

func testMasterProgram(t *testing.T) (mix.Value, []mix.Frame, float64) {
	t.Helper()
	frames := make([]mix.Frame, msFrames(2600)+11)
	for i := range frames {
		amplitude := 2000.0
		if i >= int(msFrames(1300)) {
			amplitude = 3100
		}
		if i >= int(msFrames(1900)) && i < int(msFrames(1901)) {
			amplitude = 27000
		}
		left := sineFrame(i, 1000, amplitude)
		frames[i] = mix.Frame{left, left / 2}
	}
	levels, _ := referenceMeasurements(frames)
	if levels.IntegratedLUFS == nil {
		t.Fatal("master fixture must support integrated loudness")
	}
	return mixSource(t, "program", frames), frames, *levels.IntegratedLUFS + 3
}

func referenceMeasurements(pcm []mix.Frame) (audio.LoudnessResult, float64) {
	var meter audio.LoudnessMeter
	var peak float64
	var block [4096][2]float64
	for start := 0; start < len(pcm); start += len(block) {
		part := pcm[start:min(start+len(block), len(pcm))]
		for i, frame := range part {
			block[i] = [2]float64{float64(frame[0]) / 32768, float64(frame[1]) / 32768}
			peak = max(peak, math.Abs(block[i][0]), math.Abs(block[i][1]))
		}
		meter.Add(block[:len(part)])
	}
	return meter.Result(), peak
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func checkLoudnessReading(t *testing.T, name string, got, want *float64) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Errorf("%s = %g, want no value", name, *got)
		}
		return
	}
	if got == nil {
		t.Errorf("%s is absent, want %g", name, *want)
		return
	}
	// A report may round decibels to one decimal place.
	if !finite(*got) || math.Abs(*got-*want) > 0.050001 {
		t.Errorf("%s = %g, want %g within 0.05 dB", name, *got, *want)
	}
}

func checkReport(t *testing.T, report mix.Measurements, pcm []mix.Frame, interval mix.FrameInterval) {
	t.Helper()
	if report.FrameInterval != interval {
		t.Errorf("measurement interval = %+v, want %+v", report.FrameInterval, interval)
	}
	levels, peak := referenceMeasurements(pcm)
	checkLoudnessReading(t, "integrated loudness", report.IntegratedLUFS, levels.IntegratedLUFS)
	checkLoudnessReading(t, "true peak", report.TruePeakDBTP, levels.TruePeakDBTP)
	if !finite(report.SamplePeak) || math.Abs(report.SamplePeak-peak) > 1e-12 {
		t.Errorf("sample peak = %g, want %g", report.SamplePeak, peak)
	}
}

func Test_MIX_028_MasterMatchesTargetAndPreservesBalance(t *testing.T) {
	value, before, target := testMasterProgram(t)
	const ceiling = -1.34
	mastered, report, err := mix.Master(value, target, ceiling, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Master: %v", err)
	}
	if mastered.Frames() != value.Frames() {
		t.Fatalf("master length = %d, want %d", mastered.Frames(), value.Frames())
	}
	after := read(t, mastered, 0, mastered.Frames(), mix.ReadOptions{})
	levels, _ := referenceMeasurements(after)
	if levels.IntegratedLUFS == nil || math.Abs(*levels.IntegratedLUFS-target) > 0.5 {
		t.Errorf("finished PCM integrated loudness = %v, want within 0.5 LU of %g", levels.IntegratedLUFS, target)
	}
	if levels.TruePeakDBTP == nil || *levels.TruePeakDBTP > ceiling {
		t.Errorf("finished PCM true peak = %v, want at or below %g dBTP", levels.TruePeakDBTP, ceiling)
	}
	checkReport(t, report, after, mix.FrameInterval{Start: 0, End: value.Frames()})

	gain := float64(after[12][0]) / float64(before[12][0])
	if gain*27000 <= math.Pow(10, ceiling/20)*32768 {
		t.Errorf("inferred program gain %g would pass the peak unchanged", gain)
	}
	strike := msFrames(1900) + 12
	if float64(after[strike][0]) >= float64(before[strike][0])*gain-2 {
		t.Errorf("peak frame %d was not reduced from the program gain", strike)
	}
	for _, at := range []int64{12, 351, msFrames(600) + 12, msFrames(1423) + 15, msFrames(2500) + 10} {
		for channel := range after[at] {
			want := gain * float64(before[at][channel])
			if math.Abs(float64(after[at][channel])-want) > 2 {
				t.Errorf("frame %d channel %d = %d, want %.3f within two PCM16 counts under the shared gain", at, channel, after[at][channel], want)
			}
		}
	}
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), before, 0)
}

func Test_MIX_029_MasterReportsLoudestReachableTarget(t *testing.T) {
	value, source, _ := testMasterProgram(t)
	const target, ceiling = -5.0, -7.0
	_, _, err := mix.Master(value, target, ceiling, mix.WorkOptions{})
	var unreachable *mix.UnreachableLoudnessError
	if !errors.As(err, &unreachable) {
		t.Fatalf("Master(%g, %g) = %v, want unreachable loudness with the limit", target, ceiling, err)
	}
	loudest := unreachable.LoudestLUFS
	if !finite(loudest) || loudest < -40 || loudest >= target {
		t.Fatalf("loudest achievable target = %g, want a valid target below %g", loudest, target)
	}
	// Independently produce a trial just under the 6 dB reduction boundary.
	// This catches a report based on a much stricter or looser reduction cap.
	sourceLevels, _ := referenceMeasurements(source)
	input := make([][2]float64, len(source))
	for i, frame := range source {
		input[i] = [2]float64{float64(frame[0]) / 32768, float64(frame[1]) / 32768}
	}
	gain := ceiling - *sourceLevels.TruePeakDBTP + 5.8
	finished, reduction, trialErr := audio.LimitTruePeak(gain, ceiling-0.01, input)
	if trialErr != nil || reduction < 5.7 || reduction > 6 {
		t.Fatalf("fixture trial reduction = %g, error = %v, want close to 6 dB", reduction, trialErr)
	}
	encoded := make([]mix.Frame, len(finished))
	for i, frame := range finished {
		encoded[i] = mix.Frame{int16(math.Round(frame[0] * 32768)), int16(math.Round(frame[1] * 32768))}
	}
	nearLimit, _ := referenceMeasurements(encoded)
	if nearLimit.IntegratedLUFS == nil || nearLimit.TruePeakDBTP == nil || *nearLimit.TruePeakDBTP > ceiling {
		t.Fatal("near-limit reference trial did not meet the ceiling with measurable loudness")
	}
	// Allow the remaining 0.2 dB of gain, the loudness tolerance
	// and a tenth-decibel presentation of the limit.
	if loudest < *nearLimit.IntegratedLUFS-0.15 || loudest > *nearLimit.IntegratedLUFS+0.8 {
		t.Errorf("reported loudest target %.2f LUFS disagrees with the %.2f LUFS trial close to 6 dB reduction", loudest, *nearLimit.IntegratedLUFS)
	}
	mastered, _, err := mix.Master(value, loudest, ceiling, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Master rejected its own reachable target %g LUFS: %v", loudest, err)
	}
	levels, _ := referenceMeasurements(read(t, mastered, 0, mastered.Frames(), mix.ReadOptions{}))
	if levels.IntegratedLUFS == nil || math.Abs(*levels.IntegratedLUFS-loudest) > 0.5 ||
		levels.TruePeakDBTP == nil || *levels.TruePeakDBTP > ceiling {
		t.Errorf("PCM for advertised target %g LUFS did not meet target or ceiling: %+v", loudest, levels)
	}
	if _, _, err := mix.Master(value, loudest+1, ceiling, mix.WorkOptions{}); !errors.As(err, &unreachable) {
		t.Errorf("Master accepted a target 1 LU above its reported limit or returned a different error: %v", err)
	}
}

func Test_MIX_029_MasterReportsUnmeasurableAudio(t *testing.T) {
	for _, fixture := range []struct {
		name      string
		ms        int64
		amplitude float64
	}{
		{"short audible clip", 120, 16000},
		{"long signal below the gate", 650, 2},
		{"digital silence", 700, 0},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			frames := make([]mix.Frame, msFrames(fixture.ms))
			for i := range frames {
				s := sineFrame(i, 1000, fixture.amplitude)
				frames[i] = mix.Frame{s, s}
			}
			value := mixSource(t, fixture.name, frames)
			if _, _, err := mix.Master(value, -20, -3, mix.WorkOptions{}); !errors.Is(err, mix.ErrUnmeasurable) {
				t.Errorf("Master = %v, want an unmeasurable-audio error", err)
			}
		})
	}
}

func Test_MIX_029_MasterRejectsInvalidSettings(t *testing.T) {
	value, _, _ := testMasterProgram(t)
	for _, settings := range [][2]float64{{-40.1, -2}, {-4.9, -2}, {-20, -9.1}, {-20, 0.1}, {math.NaN(), -2}, {-20, math.Inf(1)}} {
		_, _, err := mix.Master(value, settings[0], settings[1], mix.WorkOptions{
			ReadOptions: mix.ReadOptions{BeforeDecode: func(int64) error {
				t.Error("Master requested decoding before refusing invalid settings")
				return errors.New("unexpected decode")
			}},
		})
		if !errors.Is(err, mix.ErrInvalidRange) {
			t.Errorf("Master%v = %v, want invalid range", settings, err)
		}
	}
}

func Test_MIX_030_MasterSamplesAgreeAcrossProcessesAndRanges(t *testing.T) {
	const replayPath = "CUE_MIX_MASTER_REPLAY_WAV"
	value, _, target := testMasterProgram(t)
	mastered, _, err := mix.Master(value, target, -1.34, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Master: %v", err)
	}
	if path := os.Getenv(replayPath); path != "" {
		pcm := make([]mix.Frame, mastered.Frames())
		for end := mastered.Frames(); end > 0; {
			start := max(0, end-8191)
			if err := mastered.Read(start, pcm[start:end], mix.ReadOptions{}); err != nil {
				t.Fatalf("child Read [%d,%d): %v", start, end, err)
			}
			end = start
		}
		if err := os.WriteFile(path, wave(mix.WorkingRate, 2, pcm), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}

	var whole bytes.Buffer
	if err := mix.WriteWAV(&whole, mastered, mix.ReadOptions{}); err != nil {
		t.Fatalf("WriteWAV: %v", err)
	}
	pcm := read(t, mastered, 0, mastered.Frames(), mix.ReadOptions{})
	for _, frame := range []int64{0, 8191, msFrames(1300), msFrames(1900) + 12, mastered.Frames() - 1} {
		got := read(t, mastered, frame, frame+1, mix.ReadOptions{})
		assertFrames(t, got, pcm[frame:frame+1], frame)
	}
	path := filepath.Join(t.TempDir(), "replay.wav")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "-test.run=^Test_MIX_030_MasterSamplesAgreeAcrossProcessesAndRanges$")
	command.Env = append(os.Environ(), replayPath+"="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("master replay process: %v\n%s", err, output)
	}
	child, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(child, whole.Bytes()) {
		t.Error("ranged reads from another process gave different WAV bytes")
	}
	if !bytes.Equal(wave(mix.WorkingRate, 2, pcm), whole.Bytes()) {
		t.Error("one whole read gave different WAV bytes")
	}
}

func Test_MIX_031_MeasureRangesOfFinishedAudio(t *testing.T) {
	value, _, target := testMasterProgram(t)
	const ceiling = -1.34
	mastered, masterReport, err := mix.Master(value, target, ceiling, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Master: %v", err)
	}
	pcm := read(t, mastered, 0, mastered.Frames(), mix.ReadOptions{})
	intervals := []mix.FrameInterval{
		{Start: msFrames(1650) + 11, End: mastered.Frames()},
		{Start: 0, End: mastered.Frames()},
		{Start: msFrames(50) + 1, End: msFrames(750) - 1},
	}
	got, err := mix.Measure(mastered, intervals, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Measure ranges: %v", err)
	}
	whole, err := mix.Measure(mastered, nil, mix.WorkOptions{})
	if err != nil {
		t.Fatalf("Measure whole: %v", err)
	}
	if len(whole) != 1 || len(got) != len(intervals) {
		t.Fatalf("got %d whole reports and %d range reports, want 1 and %d", len(whole), len(got), len(intervals))
	}
	for i, interval := range intervals {
		checkReport(t, got[i], pcm[interval.Start:interval.End], interval)
	}
	if !reflect.DeepEqual(whole[0], got[1]) {
		t.Errorf("whole report %+v differs from a full range report %+v", whole[0], got[1])
	}
	if got[0].SamplePeak <= got[2].SamplePeak {
		t.Errorf("peak in the louder range with the strike = %g, quiet range = %g", got[0].SamplePeak, got[2].SamplePeak)
	}
	for i, report := range append(got, masterReport, whole[0]) {
		if report.TruePeakDBTP == nil || *report.TruePeakDBTP > ceiling {
			t.Errorf("report %d shows true peak %v above the compliant fractional ceiling %g", i, report.TruePeakDBTP, ceiling)
		}
	}
}
