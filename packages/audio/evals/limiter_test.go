package evals

import (
	"math"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

func Test_AUD_014_TruePeakCeilingAfterGain(t *testing.T) {
	const gainDB, ceilingDBTP = 4, -3
	const duration = 60 * framesPerMS
	const fade = 5 * framesPerMS
	betweenSamples := make([][2]float64, duration)
	for i := range betweenSamples {
		envelope := float64(min(i, duration-1-i, fade)) / fade
		betweenSamples[i][1] = 0.5 * envelope * math.Sin(math.Pi/2*float64(i%4)+math.Pi/4)
	}
	for _, tc := range []struct {
		name    string
		program [][2]float64
		between bool
	}{
		{"intersample_peak_in_right_channel", betweenSamples, true},
		{"first_frame", [][2]float64{{-0.65, 0}, {}, {}, {}}, false},
		{"last_frame", [][2]float64{{}, {}, {}, {0, 0.65}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw, gained audio.LoudnessMeter
			raw.Add(tc.program)
			if peak := raw.Result().TruePeakDBTP; peak == nil || !(*peak < ceilingDBTP) {
				t.Fatal("fixture must stay below the ceiling before gain")
			}
			gainedProgram := slices.Clone(tc.program)
			var samplePeak float64
			for i := range gainedProgram {
				for channel := range gainedProgram[i] {
					gainedProgram[i][channel] *= math.Pow(10, gainDB/20.0)
					samplePeak = max(samplePeak, math.Abs(gainedProgram[i][channel]))
				}
			}
			gained.Add(gainedProgram)
			if peak := gained.Result().TruePeakDBTP; peak == nil || !(*peak > ceilingDBTP) {
				t.Fatal("fixture must exceed the ceiling after gain")
			}
			if tc.between && decibels(samplePeak) >= ceilingDBTP {
				t.Fatalf("intersample fixture has a sample peak of %.3f dBFS above the ceiling", decibels(samplePeak))
			}
			output, _ := limitProgram(t, tc.program, gainDB, ceilingDBTP, 31, 1, 127)
			assertPeakCeiling(t, output, ceilingDBTP)
		})
	}
}

func Test_AUD_015_PreservesSoundPositions(t *testing.T) {
	program := make([][2]float64, 4019)
	program[0] = [2]float64{0.62, -0.11}
	program[478][1] = -0.31
	program[479][0] = -0.84
	program[480][1] = 0.23
	program[2137][0] = 0.09
	program[len(program)-1][1] = 0.76
	output, _ := limitProgram(t, program, 6, -1, 479, 1, 37)
	for i, input := range program {
		for channel, sample := range input {
			got := output[i][channel]
			if sample == 0 && got != 0 || sample != 0 && !(got*sample > 0) {
				t.Fatalf("frame %d channel %d changed sound position or polarity, input %g and output %g", i, channel, sample, got)
			}
		}
	}
}

func Test_AUD_016_StereoReductionIsLinkedPerFrame(t *testing.T) {
	const gainDB, ceilingDBTP = 6, -1
	const tolerance = 1e-12 // Absolute difference between channel scale factors.
	program := stereoPeakProgram()
	output, _ := limitProgram(t, program, gainDB, ceilingDBTP, 743, 1, 89)
	assertPeakCeiling(t, output, ceilingDBTP)
	for i, input := range program {
		left := output[i][0] / input[0]
		right := output[i][1] / input[1]
		if !(math.Abs(left-right) <= tolerance) {
			t.Fatalf("frame %d scaled left by %.15g and right by %.15g", i, left, right)
		}
	}
}

func Test_AUD_017_GainRecoversAwayFromPeaks(t *testing.T) {
	const gainDB, ceilingDBTP = 6, -1
	const peakFrame = 600 * framesPerMS
	// Leave 1 ms around the 500 ms boundary for the peak between frames.
	const distance = 501 * framesPerMS
	program := make([][2]float64, 1200*framesPerMS+1)
	for i := range program {
		program[i] = [2]float64{0.03 + 0.01*math.Sin(float64(i)/7), -0.06}
	}
	program[peakFrame][1] = 0.88
	output, _ := limitProgram(t, program, gainDB, ceilingDBTP, 13, 4096, 87)
	assertPeakCeiling(t, output, ceilingDBTP)
	for i, input := range program {
		if i > peakFrame-distance && i < peakFrame+distance {
			continue
		}
		for channel, sample := range input {
			applied := decibels(output[i][channel] / sample)
			if !(math.Abs(applied-gainDB) <= 0.1) {
				t.Fatalf("frame %d channel %d applied %.6f dB, want %.1f ±0.1 dB", i, channel, applied, float64(gainDB))
			}
		}
	}
}

func Test_AUD_017_ExactGainWhenNoPeakExceedsCeiling(t *testing.T) {
	const gainDB, gain, ceilingDBTP = 20, 10, 0
	for _, tc := range []struct {
		name    string
		program [][2]float64
	}{
		{"below_ceiling", [][2]float64{{0.02, -0.037}, {0, 0.013}, {-0.052, -0.004}, {0.05, 0}}},
		{"at_ceiling", [][2]float64{{0.1, -0.024}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, _ := limitProgram(t, tc.program, gainDB, ceilingDBTP, 1, 2)
			for i, input := range tc.program {
				want := [2]float64{input[0] * gain, input[1] * gain}
				if output[i] != want {
					t.Fatalf("frame %d = %v, want exact gain result %v", i, output[i], want)
				}
			}
		})
	}
}

func Test_AUD_018_OverCeilingToneHasLowHarmonicDistortion(t *testing.T) {
	const gainDB, ceilingDBTP = 6, -1
	const period = loudnessRate / 100
	const settlingCycles, measuredCycles = 55, 40
	program := make([][2]float64, (2*settlingCycles+measuredCycles)*period)
	amplitude := math.Pow(10, ceilingDBTP/20.0)
	for i := range program {
		phase := 2 * math.Pi * float64(i%period) / period
		program[i][0] = amplitude * math.Sin(phase)
	}
	output, _ := limitProgram(t, program, gainDB, ceilingDBTP, 1999, 3, 4800)
	assertPeakCeiling(t, output, ceilingDBTP)

	// Average whole steady-state cycles. The residual after removing DC and
	// the 100 Hz fundamental contains the harmonics through Nyquist.
	var cycle [period]float64
	start := settlingCycles * period
	for i, frame := range output[start : start+measuredCycles*period] {
		cycle[i%period] += frame[0] / measuredCycles
	}
	var dc, sinAmplitude, cosAmplitude float64
	for i, sample := range cycle {
		phase := 2 * math.Pi * float64(i) / period
		dc += sample / period
		sinAmplitude += 2 * sample * math.Sin(phase) / period
		cosAmplitude += 2 * sample * math.Cos(phase) / period
	}
	fundamentalPower := (sinAmplitude*sinAmplitude + cosAmplitude*cosAmplitude) / 2
	if !(fundamentalPower > 0) {
		t.Fatal("limited signal has no 100 Hz fundamental")
	}
	var harmonicPower float64
	for i, sample := range cycle {
		phase := 2 * math.Pi * float64(i) / period
		residual := sample - dc - sinAmplitude*math.Sin(phase) - cosAmplitude*math.Cos(phase)
		harmonicPower += residual * residual / period
	}
	if thd := math.Sqrt(harmonicPower / fundamentalPower); !(thd < 0.01) {
		t.Errorf("total harmonic distortion %.3f%%, want less than 1%%", 100*thd)
	}
}

func Test_AUD_019_ReportsLargestAppliedReduction(t *testing.T) {
	const gainDB, ceilingDBTP = 6, -1
	program := stereoPeakProgram()
	output, reported := limitProgram(t, program, gainDB, ceilingDBTP, 641, 4)
	assertPeakCeiling(t, output, ceilingDBTP)
	gain := math.Pow(10, gainDB/20.0)
	var largest float64
	for i, input := range program {
		for channel, sample := range input {
			reduction := -decibels(output[i][channel] / (sample * gain))
			largest = max(largest, reduction)
		}
	}
	if !(largest > 0 && math.Abs(reported-largest) <= 0.1) {
		t.Fatalf("maximum reduction reported %.6f dB, samples show %.6f dB, want agreement within 0.1 dB", reported, largest)
	}
}

func Test_AUD_019_ReportsZeroWithoutReduction(t *testing.T) {
	for _, program := range [][][2]float64{
		{{0.03, -0.08}, {0.1, 0.12}, {-0.09, 0.1}},
		make([][2]float64, 5),
	} {
		_, reported := limitProgram(t, program, 6, -1, 2)
		if reported != 0 {
			t.Errorf("reported reduction on a below-ceiling program = %g dB, want zero", reported)
		}
	}
}

func Test_AUD_020_BlockPartitionDoesNotChangeLimiterOutput(t *testing.T) {
	const gainDB, ceilingDBTP = 5, -2
	program := stereoPeakProgram()
	// The right-channel tone peaks between samples, including across
	// frame-sized block boundaries. Its last cycle ends in a partial block.
	for i := 1700; i < len(program); i++ {
		program[i][1] = 0.62 * math.Sin(math.Pi/2*float64(i%4)+math.Pi/4)
	}
	want, wantReduction := limitProgram(t, program, gainDB, ceilingDBTP, len(program))
	assertPeakCeiling(t, want, ceilingDBTP)
	for _, tc := range []struct {
		name  string
		sizes []int
	}{
		{"single_frames", []int{1}},
		{"irregular_with_empty_blocks", []int{127, 0, 1, 743, 49, 0, 499}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reduction := limitProgram(t, program, gainDB, ceilingDBTP, tc.sizes...)
			if reduction != wantReduction {
				t.Errorf("maximum reduction = %.17g dB, single-block result %.17g dB", reduction, wantReduction)
			}
			for i, frame := range got {
				if frame != want[i] {
					t.Fatalf("frame %d = %v, single-block result %v", i, frame, want[i])
				}
			}
		})
	}
}

func Test_AUD_021_RejectsInvalidGainCeilingAndSamples(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value float64
	}{
		{"nan", math.NaN()},
		{"positive_infinity", math.Inf(1)},
		{"negative_infinity", math.Inf(-1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			valid := [][2]float64{{0.18, -0.27}}
			for _, invalid := range []struct {
				name      string
				gain      float64
				ceiling   float64
				lastBlock [][2]float64
			}{
				{"gain", tc.value, -1, valid},
				{"ceiling", 0, tc.value, valid},
				{"left_sample", 0, -1, [][2]float64{{0.1, 0.3}, {tc.value, 0.2}}},
				{"right_sample", 0, -1, [][2]float64{{0.1, 0.3}, {0.2, tc.value}}},
			} {
				if _, _, err := audio.LimitTruePeak(invalid.gain, invalid.ceiling, valid, invalid.lastBlock); err == nil {
					t.Errorf("accepted %s %s", tc.name, invalid.name)
				}
			}
		})
	}
	t.Run("ceiling_above_zero", func(t *testing.T) {
		if _, _, err := audio.LimitTruePeak(0, math.SmallestNonzeroFloat64, [][2]float64{{0.15, 0.27}}); err == nil {
			t.Error("accepted a ceiling above 0 dBTP")
		}
	})
}

func stereoPeakProgram() [][2]float64 {
	program := make([][2]float64, 4807)
	for i := range program {
		program[i] = [2]float64{0.08 + 0.02*math.Sin(float64(i)/5), -0.05 + 0.01*math.Cos(float64(i)/7)}
	}
	program[743][0] = 0.69
	program[962][1] = -0.91
	program[3612][0] = -0.71
	return program
}

func limitProgram(t *testing.T, program [][2]float64, gain, ceiling float64, sizes ...int) ([][2]float64, float64) {
	t.Helper()
	input := slices.Clone(program)
	var blocks [][][2]float64
	for start, i := 0, 0; start < len(input); i++ {
		end := min(start+sizes[i%len(sizes)], len(input))
		blocks = append(blocks, input[start:end:end])
		start = end
	}
	output, reduction, err := audio.LimitTruePeak(gain, ceiling, blocks...)
	if err != nil {
		t.Fatalf("limiting valid audio returned %v", err)
	}
	if len(output) != len(program) {
		t.Fatalf("output has %d frames, want %d", len(output), len(program))
	}
	return output, reduction
}

func assertPeakCeiling(t *testing.T, output [][2]float64, ceilingDBTP float64) {
	t.Helper()
	var meter audio.LoudnessMeter
	meter.Add(output)
	peak := meter.Result().TruePeakDBTP
	if peak == nil || math.IsInf(*peak, 0) {
		t.Fatal("output has no finite true peak for a non-silent input")
	}
	if !(*peak <= ceilingDBTP) {
		t.Fatalf("output true peak %.9f dBTP exceeds the %.9f dBTP ceiling", *peak, ceilingDBTP)
	}
}
