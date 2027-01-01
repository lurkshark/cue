package evals

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func shapePCM(t *testing.T, name string, frames []mix.Frame) mix.Value {
	t.Helper()
	_, value := open(t, byteSource(name, wave(mix.WorkingRate, 2, frames)), mix.OpenOptions{})
	return value
}

func shapeResult(t *testing.T, value mix.Value, err error) mix.Value {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func checkShape(t *testing.T, value mix.Value, want []mix.Frame) {
	t.Helper()
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), want, 0)
}

type shapeOperation func() (mix.Value, error)

func requireShape(t *testing.T, operation shapeOperation) mix.Value {
	t.Helper()
	v, err := operation()
	return shapeResult(t, v, err)
}

func Test_MIX_010_ShapingIsLazyAndIndependent(t *testing.T) {
	input := []mix.Frame{{1000, -600}, {2000, -1200}, {1000, 0}, {-1500, 1500}}
	src := byteSource("independent alternatives", wave(mix.WorkingRate, 2, input))
	openInput := src.Open
	var reopens, decodes int
	locked := false
	denied := errors.New("shaping must not reopen audio")
	src.Open = func() (mix.SourceReader, int64, error) {
		if locked {
			reopens++
			return nil, 0, denied
		}
		return openInput()
	}
	_, base := open(t, src, mix.OpenOptions{BeforeDecode: func(int64) error {
		decodes++
		return denied
	}})
	locked = true
	digest := base.RecipeDigest()
	for _, tc := range []struct {
		name string
		edit shapeOperation
	}{
		{"clip", func() (mix.Value, error) { return base.Clip(1, 3) }},
		{"silence", func() (mix.Value, error) { return mix.Silence(4) }},
		{"gain", func() (mix.Value, error) { return base.Gain(6) }},
		{"fade", func() (mix.Value, error) { return base.Fade(2, 1) }},
		{"concat", func() (mix.Value, error) { return mix.Concat([]mix.JoinPart{{Value: base}, {Value: base}}) }},
		{"repeat", func() (mix.Value, error) { return base.Repeat(2, 0) }},
		{"insert", func() (mix.Value, error) { return base.Insert(2, base, 0) }},
		{"remove", func() (mix.Value, error) { return base.Remove(1, 2) }},
		{"replace", func() (mix.Value, error) { return base.Replace(1, 2, base) }},
		{"low-pass", func() (mix.Value, error) { return base.Lowpass(2000) }},
		{"high-pass", func() (mix.Value, error) { return base.Highpass(500) }},
		{"filter", func() (mix.Value, error) {
			low, high := 300.0, 2500.0
			return base.Filter(&low, &high)
		}},
		{"width", func() (mix.Value, error) { return base.Width(0) }},
		{"pan", func() (mix.Value, error) { return base.Pan(-1, nil) }},
		{"reflections", func() (mix.Value, error) { return base.Reflections([]mix.Reflection{{DelayMS: 1, GainDB: -6}}) }},
		{"envelope", func() (mix.Value, error) { return base.Envelope([]mix.EnvelopeInterval{{Start: 1, End: 3}}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := requireShape(t, tc.edit)
			second := requireShape(t, tc.edit)
			if first.Frames() <= 0 || first.RecipeDigest() == "" || first.RecipeDigest() == digest || first.RecipeDigest() != second.RecipeDigest() {
				t.Errorf("operation did not supply a distinct reproducible recipe")
			}
			if _, err := first.Origins(0); err != nil {
				t.Errorf("querying the result: %v", err)
			}
			_ = first.Joins()
		})
	}

	end := 1.0
	panned, panErr := base.Pan(-1, &end)
	end = 0
	intervals := []mix.EnvelopeInterval{{Start: 1, End: 3}}
	muted, muteErr := base.Envelope(intervals)
	intervals[0].Target = 1
	parts := []mix.JoinPart{{Value: base}, {Value: base, Gap: 1}}
	joined, joinErr := mix.Concat(parts)
	parts[1].Gap = 7
	if reopens != 0 || decodes != 0 || base.Frames() != 4 || base.RecipeDigest() != digest {
		t.Errorf("construction changed the source recipe or accessed audio: %d reopens, %d decode calls", reopens, decodes)
	}

	locked = false
	checkShape(t, base, input)
	t.Run("copied end pan", func(t *testing.T) {
		checkShape(t, shapeResult(t, panned, panErr), []mix.Frame{{1000, 0}, {2000, -800}, {667, 0}, {0, 1500}})
	})
	t.Run("copied envelope", func(t *testing.T) {
		checkShape(t, shapeResult(t, muted, muteErr), []mix.Frame{input[0], {}, {}, input[3]})
	})
	t.Run("copied joins and deterministic WAV", func(t *testing.T) {
		joined := shapeResult(t, joined, joinErr)
		joins := joined.Joins()
		if len(joins) != 2 {
			t.Fatalf("gap transitions = %v", joins)
		}
		joins[0].Start = -1
		if joined.Joins()[0].Start != 4 {
			t.Error("editing the returned joins changed the recipe")
		}
		want := slices.Concat(input, []mix.Frame{{}}, input)
		checkShape(t, joined, want)
		var first, second bytes.Buffer
		for _, output := range []*bytes.Buffer{&first, &second} {
			if err := mix.WriteWAV(output, joined, mix.ReadOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(first.Bytes(), second.Bytes()) {
			t.Fatal("same shaped recipe wrote different bytes")
		}
		_, reopened := open(t, byteSource("written shape", first.Bytes()), mix.OpenOptions{})
		checkShape(t, reopened, want)
	})
	checkShape(t, base, input)
}

func Test_MIX_010_ShapedReadRejectsChangedSourcesWithoutPublishingSamples(t *testing.T) {
	left := shapePCM(t, "first join source", waveform(12))
	data := wave(mix.WorkingRate, 2, waveform(8))
	const name = "second join source"
	src := mix.Source{Name: name, Open: func() (mix.SourceReader, int64, error) {
		return byteSource(name, data).Open()
	}}
	_, right := open(t, src, mix.OpenOptions{})
	joined, err := mix.Concat([]mix.JoinPart{{Value: left}, {Value: right, Overlap: 2}})
	joined = shapeResult(t, joined, err)
	data[44] ^= 0xff
	want := waveform(6)
	dst := slices.Clone(want)
	err = joined.Read(8, dst, mix.ReadOptions{})
	if !errors.Is(err, mix.ErrChangedSource) || !strings.Contains(err.Error(), name) {
		t.Errorf("reading the changed source returned %v", err)
	}
	assertFrames(t, dst, want, 8)
}

func Test_MIX_011_ConcatUsesExactFramesAndCrossfadeCurves(t *testing.T) {
	leftFrames := []mix.Frame{{100, 200}, {200, 300}, {300, 400}, {400, 500}, {500, 600}}
	rightFrames := []mix.Frame{{700, -700}, {800, -800}, {900, -900}, {1000, -1000}}
	left := shapePCM(t, "left take", leftFrames)
	right := shapePCM(t, "right take", rightFrames)
	for _, tc := range []struct {
		name  string
		part  mix.JoinPart
		want  []mix.Frame
		joins []mix.Join
	}{
		{"hard join", mix.JoinPart{Value: right}, slices.Concat(leftFrames, rightFrames), []mix.Join{{Start: 5, End: 5}}},
		{"gap", mix.JoinPart{Value: right, Gap: 2}, slices.Concat(leftFrames, []mix.Frame{{}, {}}, rightFrames), []mix.Join{{Start: 5, End: 5}, {Start: 7, End: 7}}},
		{"equal power", mix.JoinPart{Value: right, Overlap: 3}, []mix.Frame{{100, 200}, {200, 300}, {300, 400}, {849, -212}, {900, -900}, {1000, -1000}}, []mix.Join{{Start: 2, End: 5}}},
		{"linear", mix.JoinPart{Value: right, Overlap: 3, Curve: mix.CrossfadeLinear}, []mix.Frame{{100, 200}, {200, 300}, {300, 400}, {600, -150}, {900, -900}, {1000, -1000}}, []mix.Join{{Start: 2, End: 5}}},
		{"one-frame midpoint", mix.JoinPart{Value: right, Overlap: 1}, []mix.Frame{{100, 200}, {200, 300}, {300, 400}, {400, 500}, {849, -71}, {800, -800}, {900, -900}, {1000, -1000}}, []mix.Join{{Start: 4, End: 5}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := mix.Concat([]mix.JoinPart{{Value: left}, tc.part})
			v = shapeResult(t, v, err)
			checkShape(t, v, tc.want)
			if got := v.Joins(); !slices.Equal(got, tc.joins) {
				t.Errorf("Joins = %v, want %v", got, tc.joins)
			}
			if tc.name == "equal power" {
				cropped, err := v.Clip(3, 6)
				cropped = shapeResult(t, cropped, err)
				if got := cropped.Joins(); !slices.Equal(got, []mix.Join{{Start: 0, End: 2}}) {
					t.Errorf("cropped joins = %v, want [{0 2}]", got)
				}
			}
		})
	}
}

func Test_MIX_012_SplicesCloseExactlyTheRequestedRange(t *testing.T) {
	baseFrames := []mix.Frame{{10, -10}, {20, -20}, {30, -30}, {40, -40}, {50, -50}, {60, -60}, {70, -70}, {80, -80}}
	insertFrames := []mix.Frame{{100, -100}, {200, -200}, {300, -300}, {400, -400}}
	base := shapePCM(t, "edited take", baseFrames)
	material := shapePCM(t, "inserted line", insertFrames)
	for _, tc := range []struct {
		name  string
		edit  shapeOperation
		want  []mix.Frame
		joins []mix.Join
	}{
		{"interior insert", func() (mix.Value, error) { return base.Insert(4, material, 1) },
			[]mix.Frame{{10, -10}, {20, -20}, {30, -30}, {99, -99}, {200, -200}, {300, -300}, {318, -318}, {60, -60}, {70, -70}, {80, -80}},
			[]mix.Join{{Start: 3, End: 4}, {Start: 6, End: 7}}},
		{"leading insert", func() (mix.Value, error) { return base.Insert(0, material, 1) },
			slices.Concat(insertFrames[:3], []mix.Frame{{290, -290}}, baseFrames[1:]), []mix.Join{{Start: 3, End: 4}}},
		{"trailing insert", func() (mix.Value, error) { return base.Insert(base.Frames(), material, 1) },
			slices.Concat(baseFrames[:7], []mix.Frame{{127, -127}}, insertFrames[1:]), []mix.Join{{Start: 7, End: 8}}},
		{"remove", func() (mix.Value, error) { return base.Remove(2, 5) },
			slices.Concat(baseFrames[:2], baseFrames[5:]), []mix.Join{{Start: 2, End: 2}}},
		{"replace", func() (mix.Value, error) { return base.Replace(2, 5, material) },
			slices.Concat(baseFrames[:2], insertFrames, baseFrames[5:]), []mix.Join{{Start: 2, End: 2}, {Start: 6, End: 6}}},
		{"remove all", func() (mix.Value, error) { return base.Remove(0, base.Frames()) }, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := requireShape(t, tc.edit)
			checkShape(t, v, tc.want)
			if got := v.Joins(); !slices.Equal(got, tc.joins) {
				t.Errorf("Joins = %v, want %v", got, tc.joins)
			}
		})
	}
	checkShape(t, base, baseFrames)
	checkShape(t, material, insertFrames)
}

func Test_MIX_013_InvalidArgumentsNameTheirAllowedRangeBeforeDecode(t *testing.T) {
	src := byteSource("unavailable after open", wave(mix.WorkingRate, 2, waveform(8)))
	var reopens, decodes int
	locked := false
	readInput := src.Open
	src.Open = func() (mix.SourceReader, int64, error) {
		if locked {
			reopens++
			return nil, 0, errors.New("should not access source")
		}
		return readInput()
	}
	_, v := open(t, src, mix.OpenOptions{BeforeDecode: func(int64) error {
		decodes++
		return errors.New("should not decode")
	}})
	locked = true
	short, err := v.Clip(0, 5)
	short = shapeResult(t, short, err)
	lo, hi, nonfinite := 1500.0, 500.0, math.NaN()
	for _, tc := range []struct {
		name string
		edit shapeOperation
		want []string
	}{
		{"clip past end", func() (mix.Value, error) { return v.Clip(1, 9) }, []string{"end", "8"}},
		{"negative clip start", func() (mix.Value, error) { return v.Clip(-2, 4) }, []string{"start", "0"}},
		{"insert past end", func() (mix.Value, error) { return v.Insert(9, v, 0) }, []string{"at", "8"}},
		{"remove starts outside", func() (mix.Value, error) { return v.Remove(-1, 2) }, []string{"start", "0"}},
		{"replace ends outside", func() (mix.Value, error) { return v.Replace(1, 11, v) }, []string{"end", "8"}},
		{"negative silence", func() (mix.Value, error) { return mix.Silence(-1) }, []string{"frames", "0"}},
		{"long overlap", func() (mix.Value, error) {
			return mix.Concat([]mix.JoinPart{{Value: v}, {Value: v, Overlap: 9}})
		}, []string{"overlap", "8"}},
		{"overlap reuses a previous join", func() (mix.Value, error) {
			return mix.Concat([]mix.JoinPart{{Value: v}, {Value: v, Overlap: 5}, {Value: v, Overlap: 4}})
		}, []string{"overlap", "3"}},
		{"both gap and overlap", func() (mix.Value, error) {
			return mix.Concat([]mix.JoinPart{{Value: v}, {Value: v, Gap: 2, Overlap: 1}})
		}, []string{"gap", "overlap"}},
		{"repeat overlap too long", func() (mix.Value, error) { return v.Repeat(2, 9) }, []string{"overlap", "8"}},
		{"insert overlaps reuse material", func() (mix.Value, error) { return v.Insert(4, short, 3) }, []string{"overlap", "2"}},
		{"long fade", func() (mix.Value, error) { return v.Fade(10, 0) }, []string{"fade", "8"}},
		{"fades too long together", func() (mix.Value, error) { return v.Fade(5, 5) }, []string{"fade", "8"}},
		{"nonfinite gain", func() (mix.Value, error) { return v.Gain(math.Inf(1)) }, []string{"gain", "finite"}},
		{"nonfinite pan", func() (mix.Value, error) { return v.Pan(0, &nonfinite) }, []string{"pan", "-1", "1"}},
		{"nonfinite width", func() (mix.Value, error) { return v.Width(math.Inf(-1)) }, []string{"width", "0", "2"}},
		{"nonfinite cutoff", func() (mix.Value, error) { return v.Lowpass(nonfinite) }, []string{"cutoff", "20", "20000"}},
		{"reversed filter band", func() (mix.Value, error) { return v.Filter(&lo, &hi) }, []string{"high", "low"}},
		{"nonfinite reflection gain", func() (mix.Value, error) {
			return v.Reflections([]mix.Reflection{{DelayMS: 4, GainDB: math.Inf(-1)}})
		}, []string{"gain", "finite"}},
		{"nonfinite envelope target", func() (mix.Value, error) {
			return v.Envelope([]mix.EnvelopeInterval{{Start: 1, End: 3, Target: math.NaN()}})
		}, []string{"target", "finite"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.edit()
			if err == nil {
				t.Fatal("accepted invalid input")
			}
			message := strings.ReplaceAll(strings.ToLower(err.Error()), ",", "")
			for _, word := range tc.want {
				if !strings.Contains(message, word) {
					t.Errorf("error %q does not identify %q", err, word)
				}
			}
		})
	}
	if reopens != 0 || decodes != 0 {
		t.Errorf("invalid operations reopened %d sources and requested %d decodes", reopens, decodes)
	}
}

func Test_MIX_014_EveryFrameMapsToItsContributingNativeFrames(t *testing.T) {
	first, a := open(t, byteSource("main line", wave(48000, 2, waveform(8))), mix.OpenOptions{})
	second, b := open(t, byteSource("half-rate line", wave(24000, 1, waveform(3))), mix.OpenOptions{})
	clipped, err := a.Clip(2, 6)
	clipped = shapeResult(t, clipped, err)
	repeated, err := clipped.Repeat(2, 0)
	repeated = shapeResult(t, repeated, err)
	pause, err := mix.Silence(2)
	pause = shapeResult(t, pause, err)
	joined, err := mix.Concat([]mix.JoinPart{{Value: repeated}, {Value: pause, Gap: 1}, {Value: b}, {Value: clipped, Overlap: 3}})
	joined = shapeResult(t, joined, err)

	originA := func(frame int64) mix.Origin {
		return mix.Origin{Name: "main line", Digest: first.Digest, SampleRate: 48000, Frame: frame}
	}
	originB := func(frame int64) mix.Origin {
		return mix.Origin{Name: "half-rate line", Digest: second.Digest, SampleRate: 24000, Frame: frame}
	}
	want := [][]mix.Origin{
		{originA(2)}, {originA(3)}, {originA(4)}, {originA(5)},
		{originA(2)}, {originA(3)}, {originA(4)}, {originA(5)},
		nil, nil, nil,
		{originB(0)}, {originB(0)}, {originB(1)},
		{originB(1), originA(2)}, {originB(2), originA(3)}, {originB(2), originA(4)},
		{originA(5)},
	}
	if joined.Frames() != int64(len(want)) {
		t.Fatalf("length = %d, want %d", joined.Frames(), len(want))
	}
	for i, origins := range want {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			got, err := joined.Origins(int64(i))
			same := slices.Equal(got, origins) || len(got) == 2 && len(origins) == 2 && got[0] == origins[1] && got[1] == origins[0]
			if err != nil || !same {
				t.Errorf("Origins(%d) = (%v, %v), want %v", i, got, err, origins)
			}
		})
	}
	assertFrames(t, read(t, joined, 8, 11, mix.ReadOptions{}), make([]mix.Frame, 3), 8)

	t.Run("overlapped repetitions", func(t *testing.T) {
		loop, err := clipped.Repeat(3, 1)
		loop = shapeResult(t, loop, err)
		if loop.Frames() != 10 {
			t.Fatalf("repeat length = %d, want 10", loop.Frames())
		}
		for _, frame := range []int64{3, 6} {
			got, err := loop.Origins(frame)
			want := []mix.Origin{originA(5), originA(2)}
			if err != nil || (!slices.Equal(got, want) && !slices.Equal(got, []mix.Origin{want[1], want[0]})) {
				t.Errorf("Origins(%d) = (%v, %v), want %v", frame, got, err, want)
			}
		}
	})
}
