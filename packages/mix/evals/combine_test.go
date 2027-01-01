package evals

import (
	"bytes"
	"cmp"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func mixSource(t *testing.T, name string, frames []mix.Frame) mix.Value {
	t.Helper()
	_, value := open(t, byteSource(name, wave(mix.WorkingRate, 2, frames)), mix.OpenOptions{})
	return value
}

func mixSilence(t *testing.T, frames int64) mix.Value {
	t.Helper()
	value, err := mix.Silence(frames)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func combine(t *testing.T, base mix.Value, sounds ...mix.PlacedSound) mix.Value {
	t.Helper()
	value, err := mix.Mix(base, sounds)
	if err != nil {
		t.Fatalf("Mix: %v", err)
	}
	return value
}

func Test_MIX_020_PlacedFramesOverlapAndKeepTail(t *testing.T) {
	base := mixSource(t, "dialogue", []mix.Frame{{3, 4}, {8, 7}, {5, 6}, {2, 9}})
	first := mixSource(t, "footstep", []mix.Frame{{40, -45}, {60, -65}, {80, -85}})
	second := mixSource(t, "door", []mix.Frame{{-10, 11}, {-20, 21}, {-30, 31}, {-40, 41}})
	// The later onset comes first in the input. Adding it must not move the earlier sound.
	value := combine(t, base, mix.PlacedSound{Value: second, Start: 2}, mix.PlacedSound{Value: first, Start: 1})
	want := []mix.Frame{{3, 4}, {48, -38}, {55, -48}, {62, -55}, {-30, 31}, {-40, 41}}
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), want, 0)
	assertFrames(t, read(t, value, 3, 6, mix.ReadOptions{}), want[3:], 3)
}

func Test_MIX_020_TrimAndNormalizeBeforeTreatment(t *testing.T) {
	raw := slices.Repeat([]mix.Frame{{1000, 1000}}, 53)
	raw[0], raw[1], raw[52] = mix.Frame{23000, 23000}, mix.Frame{2000, 2000}, mix.Frame{28000, 28000}
	opens := 0
	src := byteSource("room tone", wave(mix.WorkingRate, 2, raw))
	openBytes := src.Open
	src.Open = func() (mix.SourceReader, int64, error) {
		opens++
		return openBytes()
	}
	_, source := open(t, src, mix.OpenOptions{})
	sourceOpens := opens
	target := 0.25
	halfGain := 20 * math.Log10(0.5)
	sound := mix.PlacedSound{
		Value: source, Start: 3, TrimStart: 1, TrimEnd: 1, NormalizePeak: &target,
		GainDB: halfGain, FadeIn: 3, Pan: 0.5,
		Reflections: []mix.Reflection{{DelayMS: 1, GainDB: halfGain}},
	}
	value := combine(t, mixSilence(t, 0), sound)
	if opens != sourceOpens {
		t.Fatalf("Mix reopened its dry source %d times before reading", opens-sourceOpens)
	}
	if value.Frames() != 102 {
		t.Fatalf("trimmed sound with return has %d frames, want 102", value.Frames())
	}
	assertFrames(t, read(t, value, 2, 6, mix.ReadOptions{}), []mix.Frame{{}, {}, {512, 1024}, {1024, 2048}}, 2)
	assertFrames(t, read(t, value, 53, 56, mix.ReadOptions{}), []mix.Frame{{2048, 3072}, {1024, 1024}, {1024, 1024}}, 53)
	assertFrames(t, read(t, value, 101, 102, mix.ReadOptions{}), []mix.Frame{{1024, 1024}}, 101)

	for _, invalid := range []float64{0, -0.125, 1.01, math.NaN()} {
		sound.NormalizePeak = &invalid
		if _, err := mix.Mix(mixSilence(t, 0), []mix.PlacedSound{sound}); !errors.Is(err, mix.ErrInvalidRange) {
			t.Errorf("normalization target %g: got %v, want invalid range", invalid, err)
		}
	}
	full := 1.0
	fullScale := combine(t, mixSilence(t, 0), mix.PlacedSound{
		Value: mixSource(t, "negative peak", []mix.Frame{{-1000, -1000}}), NormalizePeak: &full,
	})
	assertFrames(t, read(t, fullScale, 0, 1, mix.ReadOptions{}), []mix.Frame{{-32768, -32768}}, 0)

	sound.NormalizePeak, sound.Value = &target, mixSource(t, "silent take", make([]mix.Frame, 53))
	silent := combine(t, mixSilence(t, 0), sound)
	if err := silent.Read(5, make([]mix.Frame, 1), mix.ReadOptions{}); err == nil {
		t.Fatal("reading normalization of silent dry audio succeeded")
	}
}

func Test_MIX_021_ChangingPlacementIsLocal(t *testing.T) {
	base := mixSource(t, "dialogue", slices.Repeat([]mix.Frame{{11, 17}}, 12))
	other := mixSource(t, "second effect", slices.Repeat([]mix.Frame{{23, 31}}, 9))
	oldSound := mixSource(t, "old effect", []mix.Frame{{101, 103}, {}, {105, 107}})
	newSound := mixSource(t, "new effect", []mix.Frame{{-101, -103}, {112, 113}})
	sounds := []mix.PlacedSound{{Value: oldSound, Start: 2}, {Value: other, Start: 1}}
	previous := combine(t, base, sounds...)
	sounds[0] = mix.PlacedSound{Value: newSound, Start: 7}
	current := combine(t, base, sounds...)
	before := read(t, previous, 0, previous.Frames(), mix.ReadOptions{})
	after := read(t, current, 0, current.Frames(), mix.ReadOptions{})
	var changed []int
	for i := range before {
		if before[i] != after[i] {
			changed = append(changed, i)
		}
	}
	if want := []int{2, 4, 7, 8}; !slices.Equal(changed, want) {
		t.Errorf("changed frames = %v, want %v", changed, want)
	}
	assertFrames(t, before[2:5], []mix.Frame{{135, 151}, {34, 48}, {139, 155}}, 2)
	assertFrames(t, after[7:9], []mix.Frame{{-67, -55}, {146, 161}}, 7)
}

func Test_MIX_022_SuppressionOnlyMutesTheBaseInHalfOpenRange(t *testing.T) {
	baseFrames := []mix.Frame{{11, -12}, {21, -22}, {31, -32}, {41, -42}, {51, -52}, {61, -62}, {71, -72}}
	base := mixSource(t, "dialogue", baseFrames)
	insert := mixSource(t, "insert", []mix.Frame{{100, 200}, {130, 230}, {150, 250}})
	other := mixSource(t, "background", slices.Repeat([]mix.Frame{{10, 20}}, 6))
	result := combine(t, base,
		mix.PlacedSound{Value: insert, Start: 2, SuppressBase: &mix.FrameInterval{Start: 2, End: 4}},
		mix.PlacedSound{Value: other, Start: 1})
	want := []mix.Frame{{11, -12}, {31, -2}, {110, 220}, {140, 250}, {211, 218}, {71, -42}, {81, -52}}
	assertFrames(t, read(t, result, 0, result.Frames(), mix.ReadOptions{}), want, 0)
	assertFrames(t, read(t, base, 0, base.Frames(), mix.ReadOptions{}), baseFrames, 0)
}

func Test_MIX_023_LoopEqualPowerWithExactEnd(t *testing.T) {
	frames := []mix.Frame{{1000, 2000}, {2000, -1000}, {3000, 1000}, {4000, 1000}, {5000, 1000}, {6000, 1000}, {7000, 1000}, {8000, 4000}, {9000, 1000}}
	base := mixSilence(t, 0)
	source := mixSource(t, "loop", frames)
	value := combine(t, base, mix.PlacedSound{Value: source, Start: 2, Loop: &mix.Loop{End: 18, Overlap: 3}})
	// The joining weights are (1,0), (sqrt(1/2),sqrt(1/2)), (0,1).
	want := []mix.Frame{{}, {}, {1000, 2000}, {2000, -1000}, {3000, 1000}, {4000, 1000}, {5000, 1000}, {6000, 1000},
		{7000, 1000}, {7071, 2121}, {3000, 1000}, {4000, 1000}, {5000, 1000}, {6000, 1000},
		{7000, 1000}, {7071, 2121}, {3000, 1000}, {4000, 1000}}
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), want, 0)
	assertFrames(t, read(t, value, 14, 18, mix.ReadOptions{}), want[14:18], 14)
	short := mixSource(t, "too short for overlap", frames[:8])
	if _, err := mix.Mix(base, []mix.PlacedSound{{Value: short, Start: 2, Loop: &mix.Loop{End: 18, Overlap: 3}}}); !errors.Is(err, mix.ErrInvalidRange) {
		t.Fatalf("eight source frames for three-frame overlaps: got %v, want invalid range", err)
	}
}

func Test_MIX_023_NormalizedLoopFadesOnceAndKeepsReturns(t *testing.T) {
	base := mixSilence(t, 24)
	frames := []mix.Frame{{27000, 27000}, {1000, 1000}, {4000, 4000}, {2000, 2000}, {3900, 3900}, {3000, 3000}, {3000, 3000}, {3900, 3900}, {3900, 3900}, {3000, 3000}, {28000, 28000}}
	quarter := 0.25
	value := combine(t, base, mix.PlacedSound{
		Value: mixSource(t, "ambience", frames), Start: 5, TrimStart: 1, TrimEnd: 1, NormalizePeak: &quarter,
		Loop: &mix.Loop{End: 21, Overlap: 3}, FadeIn: 3, FadeOut: 3,
		Reflections: []mix.Reflection{{DelayMS: 1, GainDB: 20 * math.Log10(0.5)}},
	})
	if value.Frames() != 69 {
		t.Fatalf("loop and return have %d frames, want 69", value.Frames())
	}
	// Normalization uses the 4000 PCM peak in the trimmed copy even though
	// the equal-power overlap of 3900 and 4000 is louder.
	assertFrames(t, read(t, value, 5, 8, mix.ReadOptions{}), []mix.Frame{{}, {4096, 4096}, {4096, 4096}}, 5)
	overlap := int16(math.Round((3900 + 4000) * math.Sqrt(0.5) * 8192 / 4000))
	assertFrames(t, read(t, value, 12, 13, mix.ReadOptions{}), []mix.Frame{{overlap, overlap}}, 12)
	assertFrames(t, read(t, value, 19, 22, mix.ReadOptions{}), []mix.Frame{{2048, 2048}, {}, {}}, 19)
	assertFrames(t, read(t, value, 67, 69, mix.ReadOptions{}), []mix.Frame{{1024, 1024}, {}}, 67)
}

func Test_MIX_026_MixReportsUnclampedOverloadsPerChannel(t *testing.T) {
	base := mixSource(t, "base", []mix.Frame{{}, {20000, -18000}, {30000, 30000}, {32767, -32768}, {32766, -32767}})
	layer := mixSource(t, "layer", []mix.Frame{{18000, -20000}, {10000, 0}, {1, 0}, {1, -1}})
	value := combine(t, base, mix.PlacedSound{Value: layer, Start: 1})
	got := make([]mix.Frame, 4)
	var overloads []mix.ClippedSample
	levels, err := mix.ReadMix(value, 1, got, mix.ReadOptions{}, func(sample mix.ClippedSample) {
		overloads = append(overloads, sample)
	})
	if err != nil {
		t.Fatal(err)
	}
	assertFrames(t, got, []mix.Frame{{32767, -32768}, {32767, 30000}, {32767, -32768}, {32767, -32768}}, 1)
	wantOverloads := []mix.ClippedSample{{Frame: 1, Channel: 0, Sample: 38000}, {Frame: 1, Channel: 1, Sample: -38000}, {Frame: 2, Channel: 0, Sample: 40000}}
	slices.SortFunc(overloads, func(a, b mix.ClippedSample) int {
		return cmp.Or(cmp.Compare(a.Frame, b.Frame), cmp.Compare(a.Channel, b.Channel))
	})
	if !slices.Equal(overloads, wantOverloads) || levels.Peak != 40000.0/32768 || levels.Overloads != int64(len(wantOverloads)) {
		t.Errorf("preview measured %+v with overloads %v, want peak %g and %v", levels, overloads, 40000.0/32768, wantOverloads)
	}
	levels, err = mix.ReadMix(value, 3, got[:1], mix.ReadOptions{}, nil)
	if err != nil || levels.Peak != 1 || levels.Overloads != 0 {
		t.Errorf("samples +32768 and -32768 measured %+v, %v, want full scale without overloads", levels, err)
	}
	if err := value.Read(3, got[:1], mix.ReadOptions{}); !errors.Is(err, mix.ErrMixOverload) {
		t.Errorf("ordinary read rounded an unrepresentable +32768: %v", err)
	}
	assertFrames(t, read(t, value, 4, 5, mix.ReadOptions{}), []mix.Frame{{32767, -32768}}, 4)
	var clipped []mix.ClippedSample
	if err := value.ReadWithClipping(3, got[:1], mix.ReadOptions{}, func(sample mix.ClippedSample) { clipped = append(clipped, sample) }); err != nil {
		t.Fatal(err)
	}
	if want := []mix.ClippedSample{{Frame: 3, Channel: 0, Sample: 32768}}; !slices.Equal(clipped, want) {
		t.Errorf("signed PCM16 clipping at full scale = %v, want %v", clipped, want)
	}
	if err := mix.WriteWAV(&bytes.Buffer{}, value, mix.ReadOptions{}); !errors.Is(err, mix.ErrMixOverload) {
		t.Errorf("writing with no overload report got %v, want a mix overload error", err)
	}
}
