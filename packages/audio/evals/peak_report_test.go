package evals

import (
	"math"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/audio"
)

// Two isolated 0.75 samples reach their maximum at the half-frame phase.
// The two center taps of the normalized interpolation kernel are each
// 0.6363398954097283 at that phase.
const isolatedPairDBTP = -0.40439177414781236

func Test_AUD_024_AUD_025_VaryingSpeechReportTimeAndPeak(t *testing.T) {
	const syllableFrames = 200 * framesPerMS
	const pause = 20
	const blockSize = 4093
	program := make([][2]float64, 40*syllableFrames)
	levels := [...]float64{0.10, 0.52, 0.24, 0.68, 0.36, 0.07, 0.57, 0.42}
	// Vary pitch and level by syllable. The harmonics give a voiced spectrum
	// with different emphasis in each channel. Leave a pause for a known peak.
	for i := range program {
		syllable, frame := i/syllableFrames, i%syllableFrames
		if syllable == pause {
			continue
		}
		pitch := 100 + (syllable*29)%90
		phase := 2 * math.Pi * float64(frame*pitch%loudnessRate) / loudnessRate
		envelope := math.Sin(math.Pi * float64(frame) / syllableFrames)
		gain := levels[syllable%len(levels)] * envelope * envelope
		fundamental := math.Sin(phase)
		program[i] = [2]float64{
			gain * (0.37*fundamental + 0.23*math.Sin(2*phase) + 0.27*math.Sin(5*phase) + 0.13*math.Sin(9*phase)),
			gain * (0.25*fundamental + 0.31*math.Sin(3*phase) + 0.17*math.Sin(6*phase) + 0.11*math.Sin(8*phase)),
		}
	}
	// The weaker samples straddle an Add boundary and interpolate above the
	// earlier 0.85 sample. Both are isolated from the voiced signal.
	pauseStart := pause * syllableFrames
	split := ((pauseStart + syllableFrames/2) / blockSize) * blockSize
	program[pauseStart+syllableFrames/4][0] = -0.85
	program[split-1][1], program[split][1] = 0.75, 0.75

	measureReport := func() audio.LoudnessResult {
		var meter audio.LoudnessMeter
		for start := 0; start < len(program); start += blockSize {
			meter.Add(program[start:min(start+blockSize, len(program))])
		}
		return meter.Result()
	}
	calibration := measureReport()
	ceiling := assertPeakDBTP(t, "fixture", calibration, isolatedPairDBTP)
	measureTrial := func() audio.LoudnessTrialResult {
		meter, err := audio.NewLoudnessTrialMeter(&ceiling)
		if err != nil {
			t.Fatal(err)
		}
		for start := 0; start < len(program); start += blockSize {
			meter.Add(program[start:min(start+blockSize, len(program))])
		}
		return meter.Result()
	}

	const runs = 3
	var reportTime, trialTime time.Duration
	for run := range runs {
		start := time.Now()
		report := measureReport()
		elapsed := time.Since(start)
		if run == 0 || elapsed < reportTime {
			reportTime = elapsed
		}
		assertPeakDBTP(t, "timed report", report, isolatedPairDBTP)

		start = time.Now()
		trial := measureTrial()
		elapsed = time.Since(start)
		if run == 0 || elapsed < trialTime {
			trialTime = elapsed
		}
		assertTrialResult(t, "timed trial", trial, calibration, &ceiling)
	}
	if reportTime > 8*trialTime {
		t.Errorf("full meter took %v and trial meter took %v (%.2f×), want at most 8×", reportTime, trialTime, float64(reportTime)/float64(trialTime))
	}
}

func Test_AUD_025_IntersamplePeakWithLowerAdjacentSamples(t *testing.T) {
	const split = 4096
	for _, tc := range []struct {
		name    string
		channel int
	}{
		{"left", 0},
		{"right", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := make([][2]float64, split+257)
			program[20][1-tc.channel] = -0.85
			program[split-1][tc.channel], program[split][tc.channel] = -0.75, -0.75

			var contiguous, splitMeter audio.LoudnessMeter
			contiguous.Add(program)
			splitMeter.Add(program[:split])
			assertPeakDBTP(t, "before the split", splitMeter.Result(), decibels(0.85))
			splitMeter.Add(program[split:])
			assertPeakDBTP(t, "across the split", splitMeter.Result(), isolatedPairDBTP)
			assertPeakDBTP(t, "one block", contiguous.Result(), isolatedPairDBTP)
		})
	}
}

func Test_AUD_025_FinalGapAndResumedMeasurement(t *testing.T) {
	const end = 513
	program := make([][2]float64, end+1)
	program[20][0] = 0.85
	program[end-2][1], program[end-1][1], program[end][1] = 0.75, 0.75, 0.75

	var resumed, contiguous audio.LoudnessMeter
	resumed.Add(program[:end])
	assertPeakDBTP(t, "last gap", resumed.Result(), isolatedPairDBTP)
	assertPeakDBTP(t, "repeated read of the last gap", resumed.Result(), isolatedPairDBTP)
	// A third sample changes interpolation across the old last gap, leaving
	// the earlier integer sample as the largest point again.
	resumed.Add(program[end:])
	contiguous.Add(program)
	want := decibels(0.85)
	assertPeakDBTP(t, "after resuming", resumed.Result(), want)
	assertPeakDBTP(t, "one block", contiguous.Result(), want)
}

func assertPeakDBTP(t *testing.T, label string, report audio.LoudnessResult, want float64) float64 {
	t.Helper()
	const tolerance = 1e-9
	if report.TruePeakDBTP == nil {
		t.Fatalf("%s: true peak absent, want %.12f dBTP", label, want)
	}
	got := *report.TruePeakDBTP
	if !(math.Abs(got-want) <= tolerance) {
		t.Fatalf("%s: true peak %.12f dBTP, want %.12f dBTP", label, got, want)
	}
	return got
}
