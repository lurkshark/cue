package evals

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func Test_MIX_015_FiltersTreatBothChannelsAndKeepTheInput(t *testing.T) {
	const frames = 1000
	input := make([]mix.Frame, frames)
	for i := range input {
		step := int16(3000)
		if i%2 != 0 {
			step = -step
		}
		input[i] = mix.Frame{8000 + step, -4000 + 2*step}
	}
	v := shapePCM(t, "DC and alternating stereo", input)
	for _, tc := range []struct {
		name string
		edit shapeOperation
		want mix.Frame
	}{
		{"low-pass rejects alternating component", func() (mix.Value, error) { return v.Lowpass(1000) }, mix.Frame{8000, -4000}},
		{"high-pass rejects DC", func() (mix.Value, error) { return v.Highpass(1000) }, mix.Frame{3000, 6000}},
		{"combined band removes both extremes", func() (mix.Value, error) {
			lower, upper := 300.0, 5000.0
			return v.Filter(&lower, &upper)
		}, mix.Frame{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := requireShape(t, tc.edit)
			if out.Frames() != v.Frames() {
				t.Fatalf("treated length = %d, source length = %d", out.Frames(), v.Frames())
			}
			got := read(t, out, 760, 778, mix.ReadOptions{})
			for i, sample := range got {
				want := tc.want
				if i%2 != 0 && strings.HasPrefix(tc.name, "high-pass") {
					want = mix.Frame{-want[0], -want[1]}
				}
				assertFrames(t, []mix.Frame{sample}, []mix.Frame{want}, int64(760+i))
			}
		})
	}

	for _, cutoff := range []float64{20, 20000} {
		for _, filter := range []func(float64) (mix.Value, error){v.Lowpass, v.Highpass} {
			if _, err := filter(cutoff); err != nil {
				t.Errorf("legal cutoff %.0f Hz: %v", cutoff, err)
			}
		}
	}
	for _, cutoff := range []float64{19, 20001} {
		for _, filter := range []func(float64) (mix.Value, error){v.Lowpass, v.Highpass} {
			if _, err := filter(cutoff); err == nil {
				t.Errorf("accepted out-of-range cutoff %.0f Hz", cutoff)
			}
		}
	}
	bypass, err := v.Filter(nil, nil)
	checkShape(t, shapeResult(t, bypass, err), input)
	checkShape(t, v, input)
}

func Test_MIX_015_FirstOrderFilterImpulse(t *testing.T) {
	input := []mix.Frame{{10000, -6000}, {}, {}, {}, {}}
	v := shapePCM(t, "asymmetric stereo impulse", input)
	const cutoff = 2000.0
	// The first-order bilinear filter's impulse response decays by one
	// pole coefficient after the first two samples.
	k := math.Tan(math.Pi * cutoff / mix.WorkingRate)
	pole := (1 - k) / (1 + k)
	for _, tc := range []struct {
		name    string
		apply   func(float64) (mix.Value, error)
		initial float64
		decay   float64
	}{
		{"low-pass", v.Lowpass, k / (1 + k), 2 * k / math.Pow(1+k, 2)},
		{"high-pass", v.Highpass, 1 / (1 + k), -2 * k / math.Pow(1+k, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]mix.Frame, len(input))
			for i := range want {
				response := tc.initial
				if i > 0 {
					response = tc.decay * math.Pow(pole, float64(i-1))
				}
				want[i] = mix.Frame{int16(math.Round(10000 * response)), int16(math.Round(-6000 * response))}
			}
			out, err := tc.apply(cutoff)
			checkShape(t, shapeResult(t, out, err), want)
		})
	}
}

func Test_MIX_015_WidthPanGainAndFadeUseAmplitude(t *testing.T) {
	input := []mix.Frame{{4000, 2000}, {4000, 2000}, {4000, 2000}, {4000, 2000}, {4000, 2000}, {4000, 2000}, {4000, 2000}}
	v := shapePCM(t, "constant stereo sides", input)
	for _, tc := range []struct {
		width float64
		want  mix.Frame
	}{
		{0, mix.Frame{3000, 3000}},
		{1, mix.Frame{4000, 2000}},
		{2, mix.Frame{5000, 1000}},
	} {
		out, err := v.Width(tc.width)
		out = shapeResult(t, out, err)
		checkShape(t, out, slices.Repeat([]mix.Frame{tc.want}, len(input)))
	}
	for _, width := range []float64{-0.1, 2.1} {
		if _, err := v.Width(width); err == nil {
			t.Errorf("accepted width %.1f", width)
		}
	}

	panned, err := v.Pan(1, nil)
	checkShape(t, shapeResult(t, panned, err), slices.Repeat([]mix.Frame{{0, 2000}}, len(input)))
	endPan := 1.0
	moving, err := v.Pan(-1, &endPan)
	checkShape(t, shapeResult(t, moving, err), []mix.Frame{{4000, 0}, {4000, 667}, {4000, 1333}, {4000, 2000}, {2667, 2000}, {1333, 2000}, {0, 2000}})
	single, err := v.Clip(0, 1)
	single = shapeResult(t, single, err)
	panned, err = single.Pan(-1, &endPan)
	checkShape(t, shapeResult(t, panned, err), []mix.Frame{{4000, 0}})
	illegal := -1.01
	if _, err := v.Pan(illegal, nil); err == nil {
		t.Error("accepted an out-of-range starting pan")
	}
	if _, err := v.Pan(0, &illegal); err == nil {
		t.Error("accepted an out-of-range ending pan")
	}

	louder := shapePCM(t, "both PCM16 limits", []mix.Frame{{25000, -25000}, {-20000, 10000}, {0, 0}})
	gained, err := louder.Gain(20 * math.Log10(2))
	checkShape(t, shapeResult(t, gained, err), []mix.Frame{{32767, -32768}, {-32768, 20000}, {0, 0}})
	faded, err := v.Fade(3, 3)
	checkShape(t, shapeResult(t, faded, err), []mix.Frame{{}, {2000, 1000}, {4000, 2000}, {4000, 2000}, {4000, 2000}, {2000, 1000}, {}})
	checkShape(t, v, input)
}

func Test_MIX_016_ReflectionsKeepExactDelayPanFilterAndTail(t *testing.T) {
	input := []mix.Frame{{8000, 4000}, {4000, 2000}, {1000, 3000}}
	v := shapePCM(t, "dry stereo", input)
	const minDelay = 48
	const maxDelay = 24000
	cutoff := 1200.0
	returns := []mix.Reflection{
		{DelayMS: 1, GainDB: 20 * math.Log10(0.5), Pan: -1},
		{DelayMS: 500, GainDB: 20 * math.Log10(0.25), Pan: 1, LowpassHz: &cutoff},
	}
	for i := 2; i < 12; i++ {
		returns = append(returns, mix.Reflection{DelayMS: int64(i * 3), GainDB: 20 * math.Log10(0.25), Pan: -0.5})
	}
	wet, err := v.Reflections(returns)
	wet = shapeResult(t, wet, err)
	returns[0].DelayMS = 2
	cutoff = 19000

	// Scale the reference before filtering so it needs only one PCM16 rounding.
	filtered, err := shapePCM(t, "scaled return", []mix.Frame{{1500, 1500}, {750, 750}, {500, 500}}).Lowpass(1200)
	filtered = shapeResult(t, filtered, err)
	filteredGiven := read(t, filtered, 0, filtered.Frames(), mix.ReadOptions{})
	want := make([]mix.Frame, maxDelay+len(input))
	copy(want, input)
	copy(want[minDelay:], []mix.Frame{{3000, 0}, {1500, 0}, {1000, 0}})
	for i := 2; i < 12; i++ {
		copy(want[i*3*48:], []mix.Frame{{1500, 750}, {750, 375}, {500, 250}})
	}
	for i := range input {
		want[maxDelay+i][1] = filteredGiven[i][1]
	}
	if want[maxDelay][1] == 0 || want[maxDelay][1] == 1500 {
		t.Fatal("fixture needs an audible filtered return distinct from the bypass")
	}
	checkShape(t, wet, want)
	checkShape(t, v, input)
	got, err := wet.Origins(maxDelay + 1)
	if err != nil || len(got) != 1 || got[0].Name != "dry stereo" || got[0].Frame != 1 {
		t.Errorf("reflection tail origin = %v, %v", got, err)
	}
}

func Test_MIX_016_ReflectionSumRoundsOnceAndReportsClipping(t *testing.T) {
	input := make([]mix.Frame, 49)
	input[0], input[48] = mix.Frame{3, 3}, mix.Frame{0, 0}
	v := shapePCM(t, "subsample returns", input)
	refl := mix.Reflection{DelayMS: 1, GainDB: -20}
	wet, err := v.Reflections([]mix.Reflection{refl, refl})
	wet = shapeResult(t, wet, err)
	assertFrames(t, read(t, wet, 48, 49, mix.ReadOptions{}), []mix.Frame{{1, 1}}, 48)

	input[0], input[48] = mix.Frame{30000, -10000}, mix.Frame{30000, -6000}
	v = shapePCM(t, "overload with direct sound", input)
	refl.GainDB = 20 * math.Log10(0.5)
	wet, err = v.Reflections([]mix.Reflection{refl, refl})
	wet = shapeResult(t, wet, err)
	var clipped []mix.ClippedSample
	got := make([]mix.Frame, 3)
	if err := wet.ReadWithClipping(47, got, mix.ReadOptions{}, func(sample mix.ClippedSample) {
		clipped = append(clipped, sample)
	}); err != nil {
		t.Fatal(err)
	}
	assertFrames(t, got, []mix.Frame{{}, {32767, 4000}, {}}, 47)
	if len(clipped) != 1 || clipped[0].Frame != 48 || clipped[0].Channel != 0 || math.Abs(clipped[0].Sample-40000) > 1e-6 {
		t.Errorf("clipping report = %v, want left sample 40000 at frame 48", clipped)
	}
}

func Test_MIX_016_ReflectionLimits(t *testing.T) {
	v := shapePCM(t, "return limits", waveform(12))
	ok := mix.Reflection{DelayMS: 25, GainDB: -12}
	badCutoff := 20001.0
	for _, tc := range []struct {
		name     string
		settings []mix.Reflection
	}{
		{"thirteenth return", slices.Repeat([]mix.Reflection{ok}, 13)},
		{"delay below one ms", []mix.Reflection{{DelayMS: 0, GainDB: -6}}},
		{"delay above 500 ms", []mix.Reflection{{DelayMS: 501, GainDB: -6}}},
		{"pan out of bounds", []mix.Reflection{{DelayMS: 1, GainDB: -6, Pan: 1.1}}},
		{"cutoff out of bounds", []mix.Reflection{{DelayMS: 1, GainDB: -6, LowpassHz: &badCutoff}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := v.Reflections(tc.settings); err == nil {
				t.Error("accepted settings beyond reflection limits")
			}
		})
	}
}

func Test_MIX_017_EnvelopeStaysInItsIntervalsAndMutesExactly(t *testing.T) {
	input := slices.Repeat([]mix.Frame{{4000, -2000}}, 15)
	v := shapePCM(t, "local level changes", input)
	settings := []mix.EnvelopeInterval{
		{Start: 2, End: 10, FadeIn: 3, FadeOut: 3, Target: 0},
		{Start: 10, End: 13, FadeIn: 0, FadeOut: 2, Target: 0.25},
	}
	out, err := v.Envelope(settings)
	out = shapeResult(t, out, err)
	want := []mix.Frame{
		{4000, -2000}, {4000, -2000},
		{4000, -2000}, {2000, -1000}, {}, {}, {}, {}, {2000, -1000}, {4000, -2000},
		{1000, -500}, {1000, -500}, {4000, -2000},
		{4000, -2000}, {4000, -2000},
	}
	checkShape(t, out, want)
	checkShape(t, v, input)
	for _, tc := range []struct {
		name      string
		intervals []mix.EnvelopeInterval
	}{
		{"overlapping", []mix.EnvelopeInterval{{Start: 2, End: 6}, {Start: 5, End: 7}}},
		{"one long ramp", []mix.EnvelopeInterval{{Start: 2, End: 6, FadeIn: 5}}},
		{"ramps too long together", []mix.EnvelopeInterval{{Start: 2, End: 6, FadeIn: 3, FadeOut: 2}}},
		{"range outside value", []mix.EnvelopeInterval{{Start: 13, End: 16}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := v.Envelope(tc.intervals); err == nil {
				t.Error("accepted an invalid envelope")
			}
		})
	}
}

func Test_MIX_019_LateTreatedRangesMatchWholeWithBoundedDecode(t *testing.T) {
	const frames = 275001
	const late = 231073
	const length = 337
	input := waveform(frames)
	v := shapePCM(t, "long independent stereo", input)

	for _, tc := range []struct {
		name   string
		apply  func(mix.Value) (mix.Value, error)
		margin int64
	}{
		{"20 Hz low-pass", func(v mix.Value) (mix.Value, error) { return v.Lowpass(20) }, 2 * mix.WorkingRate},
		{"20 Hz high-pass", func(v mix.Value) (mix.Value, error) { return v.Highpass(20) }, 2 * mix.WorkingRate},
		{"overlapping delayed returns", func(v mix.Value) (mix.Value, error) {
			low := 20.0
			return v.Reflections([]mix.Reflection{{DelayMS: 1, GainDB: -13}, {DelayMS: 500, GainDB: -17, Pan: 0.25, LowpassHz: &low}})
		}, 2 * mix.WorkingRate},
		{"stateless operations", func(v mix.Value) (mix.Value, error) {
			v, err := v.Gain(-1)
			if err != nil {
				return mix.Value{}, err
			}
			v, err = v.Fade(123, 924)
			if err != nil {
				return mix.Value{}, err
			}
			v, err = v.Width(0.75)
			if err != nil {
				return mix.Value{}, err
			}
			end := 0.85
			v, err = v.Pan(-0.6, &end)
			if err != nil {
				return mix.Value{}, err
			}
			return v.Envelope([]mix.EnvelopeInterval{{Start: late - 100, End: late + 270, FadeIn: 130, FadeOut: 111, Target: 0}})
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			treatment, err := tc.apply(v)
			treatment = shapeResult(t, treatment, err)
			ranges := [][2]int64{{late, late + length}, {late - 3937, late - 3904}, {treatment.Frames() - 99, treatment.Frames()}}
			results := make([][]mix.Frame, len(ranges))
			for i, window := range ranges {
				var decoded int64
				results[i] = read(t, treatment, window[0], window[1], mix.ReadOptions{BeforeDecode: func(frames int64) error {
					decoded += frames
					if decoded > window[1]-window[0]+tc.margin {
						return errors.New("late audition exceeded its decode margin")
					}
					return nil
				}})
				if decoded < window[1]-window[0] {
					t.Errorf("late audition charged only %d frames for %v", decoded, window)
				}
			}
			cold, err := tc.apply(shapePCM(t, "long independent stereo", input))
			cold = shapeResult(t, cold, err)
			whole := read(t, cold, 0, cold.Frames(), mix.ReadOptions{})
			for i, window := range ranges {
				assertFrames(t, results[i], whole[window[0]:window[1]], window[0])
			}
			dst := []mix.Frame{{111, 222}, {333, 444}}
			refused := errors.New("no remaining decode budget")
			err = treatment.Read(late, dst, mix.ReadOptions{BeforeDecode: func(int64) error { return refused }})
			if !errors.Is(err, refused) {
				t.Errorf("refused read returned %v, want %v", err, refused)
			}
			assertFrames(t, dst, []mix.Frame{{111, 222}, {333, 444}}, late)
		})
	}
}
