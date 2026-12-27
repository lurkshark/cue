package evals

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

func Test_AUD_023_IntegratedLoudnessAndAbsence(t *testing.T) {
	const window = 400 * framesPerMS
	const section = 800 * framesPerMS
	belowGate := make([][2]float64, window)
	varied := make([][2]float64, 4*section+23)
	amplitudes := [...]float64{0.0001, 0.003, 0.12, 0.06, 0.7}
	for i := range varied {
		amplitude := amplitudes[i/section]
		phase := 2 * math.Pi * float64(i%framesPerMS) / framesPerMS
		varied[i] = [2]float64{amplitude * math.Sin(phase), amplitude * math.Cos(2*phase) / 2}
		if i < len(belowGate) {
			belowGate[i] = varied[i]
		}
	}
	tone := varied[2*section : 2*section+window]
	lowCeiling, nearCeiling, highCeiling := -100.0, -30.0, 3.0
	for _, tc := range []struct {
		name    string
		program [][2]float64
		ceiling *float64
		present bool
	}{
		{"empty", nil, &lowCeiling, false},
		{"silence", make([][2]float64, window), &lowCeiling, false},
		{"below_absolute_gate", belowGate, &lowCeiling, false},
		{"one_frame_short", tone[:window-1], &nearCeiling, false},
		{"exactly_one_window", tone, &nearCeiling, true},
		{"varying_levels_no_ceiling", varied, nil, true},
		{"varying_levels_exceed_ceiling", varied, &nearCeiling, true},
		{"varying_levels_stay_below_ceiling", varied, &highCeiling, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var full audio.LoudnessMeter
			full.Add(tc.program)
			want := full.Result()
			if (want.IntegratedLUFS != nil) != tc.present {
				t.Fatalf("fixture integrated loudness presence = %t, want %t", want.IntegratedLUFS != nil, tc.present)
			}
			assertTrialBlocks(t, tc.program, tc.ceiling, want, max(len(tc.program), 1))
			assertTrialBlocks(t, tc.program, tc.ceiling, want, 1, 4799, 17, 0, 4093, 4801)
		})
	}
}

func Test_AUD_023_IntersamplePeakAtBlockBoundary(t *testing.T) {
	const split = 4096
	program := make([][2]float64, 2*split+19)
	// The two right-channel samples are below the ceiling. Their
	// reconstructed peak lies in the gap that the split straddles.
	program[split-1][1], program[split][1] = 0.75, 0.75
	ceiling := -1.2
	for _, half := range [][][2]float64{program[:split], program[split:]} {
		var full audio.LoudnessMeter
		full.Add(half)
		if peak := full.Result().TruePeakDBTP; peak == nil || *peak >= ceiling {
			t.Fatal("fixture halves must each have a true peak below the ceiling")
		}
	}
	var full audio.LoudnessMeter
	full.Add(program)
	want := full.Result()
	if want.TruePeakDBTP == nil || *want.TruePeakDBTP <= ceiling {
		t.Fatal("fixture must exceed the ceiling when measured across the split")
	}
	check := func(t *testing.T, ceiling *float64) {
		t.Helper()
		assertTrialBlocks(t, program, ceiling, want, len(program))
		assertTrialBlocks(t, program, ceiling, want, split, 1, 0, 103, 1023)
		assertTrialBlocks(t, program, ceiling, want, 1)
	}
	t.Run("no_ceiling", func(t *testing.T) { check(t, nil) })
	t.Run("intersample_excess", func(t *testing.T) { check(t, &ceiling) })
	t.Run("strict_comparison", func(t *testing.T) {
		exact := *want.TruePeakDBTP
		check(t, &exact)
		below := math.Nextafter(exact, math.Inf(-1))
		check(t, &below)
		above := math.Nextafter(exact, math.Inf(1))
		check(t, &above)
	})
}

func Test_AUD_023_FinalGapsAndRepeatedResults(t *testing.T) {
	ceiling := -1.2
	trial, err := audio.NewLoudnessTrialMeter(&ceiling)
	if err != nil {
		t.Fatal(err)
	}
	var full audio.LoudnessMeter
	for _, tc := range []struct {
		name    string
		block   [][2]float64
		exceeds bool
	}{
		{"initial silence", make([][2]float64, 500*framesPerMS), false},
		{"first sample", [][2]float64{{0, 0.75}}, false},
		{"peak in last gap", [][2]float64{{0, 0.75}}, true},
		{"overshoot disappears with next sample", [][2]float64{{0, 0.75}}, false},
		{"completed window with later peak", append([][2]float64{{1.25, 0}}, make([][2]float64, 500*framesPerMS)...), true},
	} {
		full.Add(tc.block)
		want := full.Result()
		if (want.TruePeakDBTP != nil && *want.TruePeakDBTP > ceiling) != tc.exceeds {
			t.Fatalf("%s: fixture peak excess at %.2f dBTP must be %t", tc.name, ceiling, tc.exceeds)
		}
		trial.Add(tc.block)
		assertTrialResult(t, "first read after "+tc.name, trial.Result(), want, &ceiling)
		assertTrialResult(t, "second read after "+tc.name, trial.Result(), want, &ceiling)
	}
}

func Test_AUD_023_FiniteCeilings(t *testing.T) {
	for _, ceiling := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := audio.NewLoudnessTrialMeter(&ceiling); err == nil {
			t.Errorf("constructor accepted nonfinite ceiling %g", ceiling)
		}
	}
	program := [][2]float64{{2, -0.2}}
	var full audio.LoudnessMeter
	full.Add(program)
	positiveCeiling := 4.0
	assertTrialBlocks(t, program, &positiveCeiling, full.Result(), 1)
}

func assertTrialBlocks(t *testing.T, program [][2]float64, ceiling *float64, want audio.LoudnessResult, sizes ...int) {
	t.Helper()
	trial, err := audio.NewLoudnessTrialMeter(ceiling)
	if err != nil {
		t.Fatal(err)
	}
	trial.Add(nil)
	scratch := make([][2]float64, min(slices.Max(sizes), len(program)))
	for start, i := 0, 0; start < len(program); i++ {
		count := min(sizes[i%len(sizes)], len(program)-start)
		block := scratch[:count]
		copy(block, program[start:start+count])
		trial.Add(block)
		clear(block)
		start += count
	}
	assertTrialResult(t, fmt.Sprintf("block sizes %v", sizes), trial.Result(), want, ceiling)
}

func assertTrialResult(t *testing.T, label string, got audio.LoudnessTrialResult, full audio.LoudnessResult, ceiling *float64) {
	t.Helper()
	if got.IntegratedLUFS == nil || full.IntegratedLUFS == nil {
		if (got.IntegratedLUFS == nil) != (full.IntegratedLUFS == nil) {
			t.Errorf("%s: integrated loudness presence = %t, full meter = %t", label, got.IntegratedLUFS != nil, full.IntegratedLUFS != nil)
		}
	} else if *got.IntegratedLUFS != *full.IntegratedLUFS {
		t.Errorf("%s: integrated loudness = %.17g, full meter = %.17g", label, *got.IntegratedLUFS, *full.IntegratedLUFS)
	}
	wantExcess := ceiling != nil && full.TruePeakDBTP != nil && *full.TruePeakDBTP > *ceiling
	if got.PeakExceedsCeiling != wantExcess {
		limit := "no ceiling"
		if ceiling != nil {
			limit = fmt.Sprintf("ceiling %.17g dBTP", *ceiling)
		}
		t.Errorf("%s (%s): peak excess = %t, full meter comparison = %t", label, limit, got.PeakExceedsCeiling, wantExcess)
	}
}
