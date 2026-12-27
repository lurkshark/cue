package evals

import (
	"fmt"
	"math"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

const (
	toneAmplitude = 0.625
	tonePhase     = 0.37
)

func Test_AUD_001_OutputClock(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		sourceRate, outputRate       int64
		sourceFrames, expectedFrames int64
	}{
		{"integer_upsampling", 24000, 48000, 7, 14},
		{"fractional_upsampling", 44100, 48000, 5, 6},
		{"fractional_downsampling", 48000, 24000, 25, 13},
		{"shorter_than_one_output_frame", 48000, 8000, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := audio.OutputFrames(tc.sourceRate, tc.outputRate, tc.sourceFrames)
			if err != nil || got != tc.expectedFrames {
				t.Errorf("OutputFrames = (%d, %v), want (%d, nil)", got, err, tc.expectedFrames)
			}
			convert(t, tc.sourceRate, tc.outputRate, make([]float64, tc.sourceFrames), 0, tc.expectedFrames)
		})
	}
	t.Run("exact_large_count", func(t *testing.T) {
		// The result fits in int64 even though the unscaled product does not.
		const sourceFrames = 3*(1<<53) + 1
		const expectedFrames = 2*(1<<53) + 1
		got, err := audio.OutputFrames(48000, 32000, sourceFrames)
		if err != nil || got != expectedFrames {
			t.Fatalf("OutputFrames = (%d, %v), want (%d, nil)", got, err, expectedFrames)
		}
	})
	for _, tc := range []struct {
		name                   string
		sourceRate, outputRate int64
	}{
		{"fractional_phase", 44100, 48000},
		{"near_equal_rates", 47999, 48000},
		{"downsampled_phase", 48000, 16000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const frequency = 3200
			const phaseTolerance = 0.003 // Radians, less than 0.01 output frame at these rates.
			start := tc.outputRate/25 + 7
			source := tone(tc.sourceRate, frequency)
			got := convert(t, tc.sourceRate, tc.outputRate, source, start, start+tc.outputRate/100)
			inPhase, quadrature := projectTone(got, tc.outputRate, start, frequency, tonePhase)
			phaseError := math.Atan2(quadrature, inPhase)
			if !(inPhase > 0 && math.Abs(phaseError) <= phaseTolerance) {
				t.Errorf("phase error at output frame %d is %.6f rad with in-phase amplitude %.6f, want phase within %.3f rad of the source clock", start, phaseError, inPhase, phaseTolerance)
			}
		})
	}
}

func Test_AUD_002_PassbandLevel(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		sourceRate, outputRate int64
		frequency              float64
	}{
		{"upsample_low", 24000, 48000, 200},
		{"upsample_8kHz", 24000, 48000, 8000},
		{"upsample_90_percent", 24000, 48000, 10800},
		{"downsample_low", 48000, 16000, 400},
		{"downsample_90_percent", 48000, 16000, 7200},
		{"fractional_upsample_high", 44100, 48000, 19800},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, got := steadyTone(t, tc.sourceRate, tc.outputRate, tc.frequency)
			inPhase, quadrature := projectTone(got, tc.outputRate, start, tc.frequency, tonePhase)
			level := decibels(math.Hypot(inPhase, quadrature) / toneAmplitude)
			if !(math.Abs(level) <= 0.5) {
				t.Errorf("%.0f Hz changed by %.3f dB, want within 0.5 dB", tc.frequency, level)
			}
		})
	}
}

func Test_AUD_003_UpsamplingImages(t *testing.T) {
	for _, tc := range []struct {
		name       string
		sourceRate int64
		frequency  float64
	}{
		{"low_tone", 24000, 500},
		{"8kHz_tone", 24000, 8000},
		{"90_percent_tone", 24000, 10800},
		{"multiple_images", 16000, 7200},
		{"fractional_ratio", 32000, 14400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const outputRate = 48000
			start, got := steadyTone(t, tc.sourceRate, outputRate, tc.frequency)
			inPhase, quadrature := projectTone(got, outputRate, start, tc.frequency, tonePhase)
			fundamental := math.Hypot(inPhase, quadrature)
			if !(fundamental > 0) {
				t.Fatalf("converted tone amplitude = %g, want a nonzero reference", fundamental)
			}
			// The 10 ms window gives 100 Hz bins. Both the input tones and the
			// output periods of these rational conversions align with the window.
			var peakSpur, peakFrequency float64
			for bin := 0; bin <= len(got)/2; bin++ {
				frequency := float64(bin * 100)
				if frequency == tc.frequency {
					continue
				}
				sine, cosine := projectTone(got, outputRate, start, frequency, 0)
				amplitude := math.Hypot(sine, cosine)
				if bin == 0 || bin == len(got)/2 {
					amplitude /= 2 // DC and Nyquist each occupy one bin.
				}
				if amplitude > peakSpur {
					peakSpur, peakFrequency = amplitude, frequency
				}
			}
			level := decibels(peakSpur / fundamental)
			if !(level <= -80) {
				t.Errorf("strongest false tone at %.0f Hz is %.2f dB relative to the %.0f Hz tone, want at most -80 dB", peakFrequency, level, tc.frequency)
			}
		})
	}
}

func Test_AUD_003_DownsamplingRejection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		outputRate int64
		frequency  float64
	}{
		{"10_percent_over_8kHz", 16000, 8800},
		{"higher_stopband", 16000, 22100},
		{"10_percent_over_12kHz", 24000, 13200},
		{"10_percent_over_16kHz", 32000, 17600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := steadyTone(t, 48000, tc.outputRate, tc.frequency)
			var squares float64
			for _, sample := range got {
				squares += sample * sample
			}
			rms := math.Sqrt(squares / float64(len(got)))
			level := decibels(rms / (toneAmplitude / math.Sqrt2))
			if !(level <= -80) {
				t.Errorf("%.0f Hz came out at %.2f dB relative to the source, want at most -80 dB", tc.frequency, level)
			}
		})
	}
}

func Test_AUD_004_RangesAgreeExactly(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		sourceRate, outputRate, outputFrames int64
	}{
		{"rare_phases", 47999, 48000, 4104},
		{"downsampled_ranges", 48000, 32000, 2736},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := make([]float64, 4103)
			for i := range source {
				source[i] = float64(i*37%101-50) / 64
			}
			tailStart := tc.outputFrames - 213
			tail := convert(t, tc.sourceRate, tc.outputRate, source, tailStart, tc.outputFrames)
			full := convert(t, tc.sourceRate, tc.outputRate, source, 0, tc.outputFrames)
			assertExact(t, tailStart, tail, full[tailStart:])
			for _, span := range [][2]int64{
				{1041, 1042}, {0, 129}, {43, 1060}, {tailStart - 3, tailStart + 5},
				{tailStart, tc.outputFrames}, {1041, 1042}, {tc.outputFrames, tc.outputFrames},
			} {
				start, end := span[0], span[1]
				got := convert(t, tc.sourceRate, tc.outputRate, source, start, end)
				assertExact(t, start, got, full[start:end])
			}
		})
	}
}

func Test_AUD_005_HeldEdges(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		sourceRate, outputRate int64
	}{
		{"upsample", 24000, 48000},
		{"downsample", 48000, 32000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const padding = 1536 // An integer number of frames on both clocks.
			const tolerance = 1e-12
			source := make([]float64, 101)
			source[0], source[len(source)-1] = -0.4, 0.7
			for i := 1; i < len(source)-1; i++ {
				source[i] = 0.25 * math.Cos(float64(i)*0.31)
			}
			extended := make([]float64, padding+len(source)+padding)
			for i := range extended {
				index := min(max(i-padding, 0), len(source)-1)
				extended[i] = source[index]
			}
			frames := (int64(len(source))*tc.outputRate + tc.sourceRate - 1) / tc.sourceRate
			got := convert(t, tc.sourceRate, tc.outputRate, source, 0, frames)
			offset := padding * tc.outputRate / tc.sourceRate
			want := convert(t, tc.sourceRate, tc.outputRate, extended, offset, offset+frames)
			for i, sample := range got {
				if !(math.Abs(sample-want[i]) <= tolerance) {
					t.Fatalf("frame %d = %.15g, want %.15g with explicitly held edge samples (tolerance %g)", i, sample, want[i], tolerance)
				}
			}

			for _, length := range []int64{1, 101} {
				const value = -0.375
				constant := make([]float64, length)
				for i := range constant {
					constant[i] = value
				}
				frames := (length*tc.outputRate + tc.sourceRate - 1) / tc.sourceRate
				got := convert(t, tc.sourceRate, tc.outputRate, constant, 0, frames)
				for i, sample := range got {
					if !(math.Abs(sample-value) <= tolerance) {
						t.Fatalf("frame %d of %d-frame constant source = %.15g, want %g (tolerance %g)", i, length, sample, value, tolerance)
					}
				}
			}
		})
	}
}

func Test_AUD_006_EqualRatesPreserveSamples(t *testing.T) {
	for _, rate := range []int64{44100, 48000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			source := []float64{
				-1.25, math.Copysign(0, -1), 0.17, math.SmallestNonzeroFloat64, 0.61, 0,
			}
			for _, span := range [][2]int64{{0, 6}, {1, 4}, {5, 6}} {
				start, end := span[0], span[1]
				got := convert(t, rate, rate, source, start, end)
				assertExact(t, start, got, source[start:end])
			}
		})
	}
}

func Test_AUD_007_InvalidConversion(t *testing.T) {
	// A permissive source keeps these checks independent of reader errors.
	readSilence := func(_ int64, dst []float64) error {
		clear(dst)
		return nil
	}
	for _, tc := range []struct {
		name                                 string
		sourceRate, outputRate, sourceFrames int64
	}{
		{"zero_source_rate", 0, 48000, 5},
		{"negative_source_rate", -44100, 48000, 5},
		{"zero_output_rate", 44100, 0, 5},
		{"negative_output_rate", 44100, -48000, 5},
		{"zero_frames", 44100, 48000, 0},
		{"negative_frames", 48000, 48000, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := audio.OutputFrames(tc.sourceRate, tc.outputRate, tc.sourceFrames); err == nil {
				t.Error("OutputFrames accepted invalid conversion parameters")
			}
			got, err := audio.Resample(tc.sourceRate, tc.outputRate, tc.sourceFrames, 0, 1, readSilence)
			assertRejected(t, got, err)
		})
	}
	for _, tc := range []struct {
		name                   string
		sourceRate, start, end int64
	}{
		{"negative_start", 44100, -1, 1},
		{"negative_end", 44100, 0, -1},
		{"reversed", 44100, 4, 3},
		{"past_rounded_end", 44100, 5, 7}, // Five source frames produce six output frames.
		{"empty_past_end", 44100, 7, 7},
		{"equal_rates_past_end", 48000, 4, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := audio.Resample(tc.sourceRate, 48000, 5, tc.start, tc.end, readSilence)
			assertRejected(t, got, err)
		})
	}
}

func convert(t *testing.T, sourceRate, outputRate int64, source []float64, start, end int64) []float64 {
	t.Helper()
	got, err := audio.Resample(sourceRate, outputRate, int64(len(source)), start, end, readSource(source))
	if err != nil || int64(len(got)) != end-start {
		t.Fatalf("Resample [%d,%d) at %d -> %d Hz returned %d samples and error %v, want %d samples and no error", start, end, sourceRate, outputRate, len(got), err, end-start)
	}
	return got
}

func readSource(source []float64) func(int64, []float64) error {
	return func(start int64, dst []float64) error {
		frames := int64(len(source))
		if start < 0 || start > frames || int64(len(dst)) > frames-start {
			return fmt.Errorf("source %d-frame block at %d is out of bounds for %d frames", len(dst), start, frames)
		}
		copy(dst, source[start:])
		return nil
	}
}

func assertExact(t *testing.T, start int64, got, want []float64) {
	t.Helper()
	for i, sample := range got {
		if math.Float64bits(sample) != math.Float64bits(want[i]) {
			t.Fatalf("frame %d = %x, want %x", start+int64(i), math.Float64bits(sample), math.Float64bits(want[i]))
		}
	}
}

func assertRejected(t *testing.T, got []float64, err error) {
	t.Helper()
	if err == nil || len(got) != 0 {
		t.Errorf("Resample returned %d samples and error %v, want no samples and a non-nil error", len(got), err)
	}
}

func tone(rate int64, frequency float64) []float64 {
	samples := make([]float64, rate/10)
	for i := range samples {
		samples[i] = toneAmplitude * math.Sin(2*math.Pi*frequency*float64(i)/float64(rate)+tonePhase)
	}
	return samples
}

func steadyTone(t *testing.T, sourceRate, outputRate int64, frequency float64) (int64, []float64) {
	t.Helper()
	// Measure an interior 10 ms of a 100 ms source to exclude both edges.
	start := outputRate / 25
	return start, convert(t, sourceRate, outputRate, tone(sourceRate, frequency), start, start+outputRate/100)
}

func projectTone(samples []float64, rate, start int64, frequency, phase float64) (sine, cosine float64) {
	for i, sample := range samples {
		angle := 2*math.Pi*frequency*float64(start+int64(i))/float64(rate) + phase
		s, c := math.Sincos(angle)
		sine += sample * s
		cosine += sample * c
	}
	scale := 2 / float64(len(samples))
	return scale * sine, scale * cosine
}

func decibels(ratio float64) float64 {
	return 20 * math.Log10(ratio)
}
