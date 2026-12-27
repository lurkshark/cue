package evals

import (
	"fmt"
	"math"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

const (
	loudnessRate      = 48000
	framesPerMS       = loudnessRate / 1000
	loudnessTolerance = 0.1 // LU
)

var silenceDBFS = math.Inf(-1)

type toneSection struct {
	milliseconds int
	peakDBFS     float64
}

func Test_AUD_008_IntegratedLoudness(t *testing.T) {
	// EBU Tech 3341, Table 1, cases 1–5. The last fixture isolates the
	// absolute gate because both steady levels are within the 10 LU relative gate.
	// https://tech.ebu.ch/docs/tech/tech3341.pdf
	for _, tc := range []struct {
		name     string
		sections []toneSection
		want     float64
	}{
		{"ebu_1", []toneSection{{20000, -23}}, -23},
		{"ebu_2", []toneSection{{20000, -33}}, -33},
		{"ebu_3_relative_gate", []toneSection{{10000, -36}, {60000, -23}, {10000, -36}}, -23},
		{"ebu_4_both_gates", []toneSection{{10000, -72}, {10000, -36}, {60000, -23}, {10000, -36}, {10000, -72}}, -23},
		{"ebu_5_keeps_both_levels", []toneSection{{20000, -26}, {20100, -20}, {20000, -26}}, -23},
		{"absolute_gate_near_threshold", []toneSection{{20000, -73}, {20000, -66}}, -66},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meter audio.LoudnessMeter
			addToneSections(&meter, tc.sections...)
			assertLoudness(t, "integrated LUFS", meter.Result().IntegratedLUFS, tc.want, loudnessTolerance)
		})
	}
}

func Test_AUD_008_FrequencyWeightingAndStereoEnergy(t *testing.T) {
	// Steady-state responses calculated from BS.1770 Annex 1, Tables 1–3,
	// and equation (2) for a -23 dBFS sine applied to one channel.
	for _, tc := range []struct {
		name      string
		frequency int
		channel   int
		want      float64
	}{
		{"left_50_Hz", 50, 0, -30.635},
		{"right_8_kHz", 8000, 1, -22.662},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const durationSeconds = 4
			var meter audio.LoudnessMeter
			block := make([][2]float64, loudnessRate/tc.frequency)
			for i := range block {
				block[i][tc.channel] = math.Pow(10, -23.0/20) * math.Sin(2*math.Pi*float64(i)/float64(len(block)))
			}
			for range tc.frequency * durationSeconds {
				meter.Add(block)
			}
			assertLoudness(t, "integrated LUFS", meter.Result().IntegratedLUFS, tc.want, loudnessTolerance)
		})
	}
}

func Test_AUD_008_OverlappingCompleteWindows(t *testing.T) {
	// The three complete 400 ms windows start at 0, 100, and 200 ms.
	// Their powers relative to a -20 dBFS tone are 0.55, 0.775, and 0.55.
	// The final 99 ms cannot complete another window.
	var meter audio.LoudnessMeter
	addToneSections(&meter,
		toneSection{100, -30}, toneSection{100, -20}, toneSection{100, -30},
		toneSection{200, -20}, toneSection{100, -30}, toneSection{99, -14},
	)
	want := -20 + 10*math.Log10((0.55+0.775+0.55)/3)
	assertLoudness(t, "integrated LUFS", meter.Result().IntegratedLUFS, want, loudnessTolerance)
}

func Test_AUD_009_LoudnessWindowMaxima(t *testing.T) {
	// EBU Tech 3341, Table 1, cases 9 and 12. The loud part is shorter
	// than the applicable window, so its steady level is not the maximum.
	t.Run("ebu_9_short_term", func(t *testing.T) {
		var meter audio.LoudnessMeter
		for range 5 {
			addToneSections(&meter, toneSection{1340, -20}, toneSection{1660, -30})
		}
		assertLoudness(t, "maximum short-term LUFS", meter.Result().MaxShortTermLUFS, -23, loudnessTolerance)
	})
	t.Run("ebu_12_momentary", func(t *testing.T) {
		var meter audio.LoudnessMeter
		for range 25 {
			addToneSections(&meter, toneSection{180, -20}, toneSection{220, -30})
		}
		assertLoudness(t, "maximum momentary LUFS", meter.Result().MaxMomentaryLUFS, -23, loudnessTolerance)
	})

	// EBU Tech 3341 cases 10 and 13 shift a burst that is exactly one
	// window long. The maximum must capture it at every offset.
	for _, tc := range []struct {
		name       string
		windowMS   int
		offsetStep int
		maximum    func(audio.LoudnessResult) *float64
	}{
		{"ebu_10_short_term", 3000, 150, func(r audio.LoudnessResult) *float64 { return r.MaxShortTermLUFS }},
		{"ebu_13_momentary", 400, 20, func(r audio.LoudnessResult) *float64 { return r.MaxMomentaryLUFS }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := range 20 {
				offset := i * tc.offsetStep
				var meter audio.LoudnessMeter
				addToneSections(&meter, toneSection{offset, silenceDBFS}, toneSection{tc.windowMS, -23}, toneSection{1000, silenceDBFS})
				name := fmt.Sprintf("window maximum LUFS at %d ms offset", offset)
				assertLoudness(t, name, tc.maximum(meter.Result()), -23, loudnessTolerance)
			}
		})
	}
}

func Test_AUD_010_LoudnessRange(t *testing.T) {
	// EBU Tech 3342, Table 1, cases 1–4, followed by a percentile check.
	// The added fixture puts both extremes outside the 10th to 95th
	// percentile interval even after accounting for 3-second windows.
	// https://tech.ebu.ch/docs/tech/tech3342.pdf
	for _, tc := range []struct {
		name     string
		sections []toneSection
		want     float64
	}{
		{"ebu_1", []toneSection{{20000, -20}, {20000, -30}}, 10},
		{"ebu_2", []toneSection{{20000, -20}, {20000, -15}}, 5},
		{"ebu_3", []toneSection{{20000, -40}, {20000, -20}}, 20},
		{"ebu_4_relative_gate", []toneSection{{20000, -50}, {20000, -35}, {20000, -20}, {20000, -35}, {20000, -50}}, 15},
		{"percentiles", []toneSection{{20000, -30}, {600, -39}, {20000, -30}, {20000, -23}, {300, -8}, {20000, -23}}, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meter audio.LoudnessMeter
			addToneSections(&meter, tc.sections...)
			assertLoudness(t, "loudness range LU", meter.Result().RangeLU, tc.want, 1)
		})
	}
}

func Test_AUD_011_IntersampleTruePeak(t *testing.T) {
	// EBU Tech 3341 cases 16–19, followed by tones whose peaks land on
	// the 4× grid but miss the accuracy tolerance on the 2× or 3× grid.
	for _, tc := range []struct {
		name           string
		frequencyHz    int
		phaseDegrees   float64
		amplitude      float64
		peakChannel    int
		missesAtFactor int
	}{
		{"ebu_16_phase_45", 12000, 45, 0.5, 0, 0},
		{"ebu_17_phase_60", 8000, 60, 0.5, 1, 0},
		{"ebu_18_phase_67_5", 6000, 67.5, 0.5, 0, 0},
		{"ebu_19_above_full_scale", 12000, 45, 1.41, 1, 0},
		{"quarter_frame_peak", 12000, 22.5, 1, 0, 2},
		{"three_times_grid_misses_peak", 18000, 67.5, 0.5, 1, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const duration = 200 * framesPerMS
			const fade = 10 * framesPerMS
			const under, over = 0.4, 0.2 // dB
			toneSample := func(index, rate int) float64 {
				cycle := float64(index*tc.frequencyHz%rate) / float64(rate)
				return tc.amplitude * math.Sin(2*math.Pi*cycle+tc.phaseDegrees*math.Pi/180)
			}
			block := make([][2]float64, duration)
			var samplePeak float64
			for i := range block {
				envelope := float64(min(i, duration-1-i, fade)) / fade
				sample := envelope * toneSample(i, loudnessRate)
				block[i][tc.peakChannel], block[i][1-tc.peakChannel] = sample, -sample/2
				samplePeak = max(samplePeak, math.Abs(sample))
			}
			want := decibels(tc.amplitude)
			if !(decibels(samplePeak) < want-under) {
				t.Fatalf("fixture sample peak %.3f dBFS is too close to its %.3f dBTP true peak", decibels(samplePeak), want)
			}
			if tc.missesAtFactor != 0 {
				// Both diagnostic tones repeat after eight input frames. The
				// untapered cycle gives the largest possible sampled peak.
				gridPeak := func(factor int) float64 {
					var peak float64
					for i := range 8 * factor {
						peak = max(peak, math.Abs(toneSample(i, loudnessRate*factor)))
					}
					return decibels(peak)
				}
				if got := gridPeak(tc.missesAtFactor); got >= want-under {
					t.Fatalf("fixture peak at %d× is %.3f dBTP, want below %.3f dBTP", tc.missesAtFactor, got, want-under)
				}
				if got := gridPeak(4); got < want-under || got > want+over {
					t.Fatalf("fixture peak at 4× is %.3f dBTP, want %.3f dBTP (+%.1f/−%.1f dB)", got, want, over, under)
				}
			}
			var meter audio.LoudnessMeter
			meter.Add(block)
			got := meter.Result().TruePeakDBTP
			if got == nil {
				t.Fatalf("true peak absent, want %.3f dBTP", want)
			}
			if !(*got >= want-under && *got <= want+over) {
				t.Errorf("true peak %.3f dBTP, want %.3f dBTP (+%.1f/−%.1f dB), sample peak %.3f dBFS", *got, want, over, under, decibels(samplePeak))
			}
		})
	}
}

func Test_AUD_012_AbsentMeasurements(t *testing.T) {
	const momentaryFrames = 400 * framesPerMS
	const shortTermFrames = 3 * loudnessRate
	for _, tc := range []struct {
		name     string
		frames   int
		peakDBFS float64
		present  [5]bool
	}{
		{"empty", 0, silenceDBFS, [5]bool{}},
		{"silence", 4 * loudnessRate, silenceDBFS, [5]bool{}},
		{"below_absolute_gate", 4 * loudnessRate, -71, [5]bool{false, false, false, false, true}},
		{"just_short_of_400ms", momentaryFrames - 1, -23, [5]bool{false, false, false, false, true}},
		{"exactly_400ms", momentaryFrames, -23, [5]bool{true, true, false, false, true}},
		{"just_short_of_3s", shortTermFrames - 1, -23, [5]bool{true, true, false, false, true}},
		{"exactly_3s", shortTermFrames, -23, [5]bool{true, true, true, true, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meter audio.LoudnessMeter
			addToneFrames(&meter, tc.frames, tc.peakDBFS)
			for i, m := range measurements(meter.Result()) {
				if (m.value != nil) != tc.present[i] {
					t.Errorf("%s presence = %t, want %t", m.name, m.value != nil, tc.present[i])
				}
				if m.value != nil && (math.IsNaN(*m.value) || math.IsInf(*m.value, 0)) {
					t.Errorf("%s = %g, want a finite number", m.name, *m.value)
				}
			}
		})
	}
	t.Run("zero_range_is_present", func(t *testing.T) {
		var meter audio.LoudnessMeter
		addToneSections(&meter, toneSection{20000, -23})
		assertLoudness(t, "loudness range LU", meter.Result().RangeLU, 0, 1)
	})
}

func Test_AUD_013_BlockPartitionDoesNotChangeResults(t *testing.T) {
	program := make([][2]float64, 8*loudnessRate+13)
	for i := range program {
		cycle := float64(i % framesPerMS)
		amplitude := 0.04
		if i >= 4*loudnessRate+29 {
			amplitude = 0.15
		}
		program[i] = [2]float64{
			amplitude * math.Sin(2*math.Pi*cycle/framesPerMS),
			amplitude * math.Sin(math.Pi*cycle/2+math.Pi/4),
		}
	}
	var whole audio.LoudnessMeter
	whole.Add(program)
	want := measurements(whole.Result())
	// Require real measurements so two empty results cannot pass.
	for _, m := range want {
		if m.value == nil || math.IsNaN(*m.value) || math.IsInf(*m.value, 0) {
			t.Errorf("single-block %s must have a finite value for this signal", m.name)
		}
	}
	for _, tc := range []struct {
		name  string
		sizes []int
	}{
		{"single_frame", []int{1}},
		{"100ms_blocks", []int{4800}},
		{"irregular_blocks", []int{1, 17, 4799, 4801, 19199, 2, 4093}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meter audio.LoudnessMeter
			for start, block := 0, 0; start < len(program); block++ {
				end := min(start+tc.sizes[block%len(tc.sizes)], len(program))
				meter.Add(program[start:end])
				start = end
			}
			for i, m := range measurements(meter.Result()) {
				if m.value == nil || want[i].value == nil {
					if (m.value == nil) != (want[i].value == nil) {
						t.Errorf("%s presence changed from %t to %t", m.name, want[i].value != nil, m.value != nil)
					}
					continue
				}
				if *m.value != *want[i].value {
					t.Errorf("%s = %.17g, want single-block result %.17g", m.name, *m.value, *want[i].value)
				}
			}
		})
	}
}

func addToneSections(m *audio.LoudnessMeter, sections ...toneSection) {
	for _, section := range sections {
		addToneFrames(m, section.milliseconds*framesPerMS, section.peakDBFS)
	}
}

func addToneFrames(m *audio.LoudnessMeter, frames int, peakDBFS float64) {
	// Generate in-phase 1 kHz stereo. Every 100 ms block contains an
	// integer number of cycles, so reusing it preserves the phase.
	amplitude := math.Pow(10, peakDBFS/20)
	var block [100 * framesPerMS][2]float64
	for i := range framesPerMS {
		sample := amplitude * math.Sin(2*math.Pi*float64(i)/framesPerMS)
		block[i] = [2]float64{sample, sample}
	}
	for i := framesPerMS; i < len(block); i += framesPerMS {
		copy(block[i:], block[:framesPerMS])
	}
	for remaining := frames; remaining > 0; remaining -= len(block) {
		m.Add(block[:min(remaining, len(block))])
	}
}

type measurement struct {
	name  string
	value *float64
}

func measurements(r audio.LoudnessResult) [5]measurement {
	return [5]measurement{
		{"integrated LUFS", r.IntegratedLUFS}, {"maximum momentary LUFS", r.MaxMomentaryLUFS},
		{"maximum short-term LUFS", r.MaxShortTermLUFS}, {"loudness range LU", r.RangeLU}, {"true peak dBTP", r.TruePeakDBTP},
	}
}

func assertLoudness(t *testing.T, name string, got *float64, want, tolerance float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s absent, want %.3f ±%.3f", name, want, tolerance)
		return
	}
	if !(math.Abs(*got-want) <= tolerance) {
		t.Errorf("%s = %.3f, want %.3f ±%.3f", name, *got, want, tolerance)
	}
}
