package evals

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
	"github.com/lurkshark/cue/packages/mix"
)

func Test_MIX_004_WorkingStereoAndSaturation(t *testing.T) {
	frames := []mix.Frame{{-32768, 32767}, {0, -1}, {2023, -2101}, {-16384, 16384}}
	_, stereo := open(t, byteSource("exact stereo", wave(48000, 2, frames)), mix.OpenOptions{})
	assertFrames(t, read(t, stereo, 0, stereo.Frames(), mix.ReadOptions{}), frames, 0)

	_, mono := open(t, byteSource("exact mono", wave(48000, 1, frames)), mix.OpenOptions{})
	dual := slices.Clone(frames)
	for i := range dual {
		dual[i][1] = dual[i][0]
	}
	assertFrames(t, read(t, mono, 0, mono.Frames(), mix.ReadOptions{}), dual, 0)

	const rate = 44100
	source := make([]mix.Frame, 301)
	left := make([]float64, len(source))
	for i := range source {
		sample := int16(32767)
		if i < 150 {
			sample = -32768
		}
		source[i][0], left[i] = sample, float64(sample)
	}
	_, upsampled := open(t, byteSource("fractional step", wave(rate, 1, source)), mix.OpenOptions{})
	wantFrames := int64((len(source)*48000 + rate - 1) / rate)
	if upsampled.Frames() != wantFrames {
		t.Fatalf("converted length = %d, want %d", upsampled.Frames(), wantFrames)
	}

	// Locate definite overshoots using the project's public resampler so the
	// checks exercise clamping, including on the negative side.
	converted, err := audio.Resample(rate, 48000, int64(len(source)), 0, wantFrames, func(start int64, dst []float64) error {
		copy(dst, left[start:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, upsampled, 0, wantFrames, mix.ReadOptions{})
	var positive, negative bool
	for i, sample := range converted {
		var expected int16
		switch {
		case sample > 32768:
			positive, expected = true, 32767
		case sample < -32769:
			negative, expected = true, -32768
		default:
			continue
		}
		if want := (mix.Frame{expected, expected}); got[i] != want {
			t.Errorf("overshoot at frame %d: got %v, want %v", i, got[i], want)
		}
	}
	if !positive || !negative {
		t.Fatal("synthetic step must overshoot both PCM16 limits")
	}
}

func Test_MIX_005_RangesMatchColdWholeRead(t *testing.T) {
	active := relayMP3(t)
	trimmed := append(silentMP3Frame(false), active...)
	tagMP3(trimmed, 576, 1200)
	for _, fixture := range []struct {
		name string
		data []byte
	}{
		{"near-equal WAV", wave(47999, 2, waveform(5003))},
		{"integer upsampled WAV", wave(24000, 1, waveform(5009))},
		{"fractionally downsampled WAV", wave(88200, 2, waveform(16005))},
		{"MP3", active},
		{"trimmed MP3", trimmed},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			src := byteSource(fixture.name, fixture.data)
			_, value := open(t, src, mix.OpenOptions{})
			n := value.Frames()
			if n < 3000 {
				t.Fatalf("expected a multi-block value, got %d frames", n)
			}
			early := read(t, value, n-131, n, mix.ReadOptions{})
			_, cold := open(t, src, mix.OpenOptions{})
			whole := read(t, cold, 0, n, mix.ReadOptions{})
			assertFrames(t, early, whole[n-131:], n-131)
			cuts := []int64{0, 1, 43, 1023, 1025, n / 2, n - 1551, n - 2, n}
			// In addition to partition boundaries, read deterministic overlapping
			// windows to exercise MP3 frame and bit-reservoir boundaries.
			for _, i := range rand.New(rand.NewPCG(21, 34)).Perm(len(cuts) - 1) {
				start, end := cuts[i], cuts[i+1]
				assertFrames(t, read(t, value, start, end, mix.ReadOptions{}), whole[start:end], start)
				end = min(end+7, n)
				assertFrames(t, read(t, value, max(start-3, 0), end, mix.ReadOptions{}), whole[max(start-3, 0):end], max(start-3, 0))
			}
			assertFrames(t, read(t, value, n-131, n, mix.ReadOptions{}), early, n-131)
		})
	}
}

func Test_MIX_006_ClipOriginsAndRecipeWithoutDecode(t *testing.T) {
	const rate = 44100
	var opens, budgetCalls int
	src := byteSource("irregular mono", wave(rate, 1, waveform(10001)))
	realOpen := src.Open
	src.Open = func() (mix.SourceReader, int64, error) {
		opens++
		return realOpen()
	}
	facts, value := open(t, src, mix.OpenOptions{BeforeDecode: func(int64) error {
		budgetCalls++
		return errors.New("unexpected decode while constructing value")
	}})
	afterOpen := opens
	outer, err := value.Clip(100, 4000)
	if err != nil {
		t.Fatal(err)
	}
	inner, err := outer.Clip(30, 804)
	if err != nil {
		t.Fatal(err)
	}
	if value.Frames() != (10001*48000+rate-1)/rate || outer.Frames() != 3900 || inner.Frames() != 774 {
		t.Errorf("unexpected extents: original %d, outer %d, inner %d", value.Frames(), outer.Frames(), inner.Frames())
	}
	for _, frame := range []int64{0, 12, 773} {
		want := []mix.Origin{{Name: src.Name, Digest: facts.Digest, SampleRate: rate, Frame: (130 + frame) * rate / 48000}}
		if got, err := inner.Origins(frame); err != nil || !slices.Equal(got, want) {
			t.Errorf("Origins(%d) = (%+v, %v), want %+v", frame, got, err, want)
		}
	}
	if digest := inner.RecipeDigest(); digest == "" || digest == value.RecipeDigest() || digest == outer.RecipeDigest() {
		t.Errorf("clip recipe digest %q does not identify the selection", digest)
	}
	for _, bounds := range [][2]int64{{-1, 2}, {10, 9}, {0, outer.Frames() + 1}} {
		if _, err := outer.Clip(bounds[0], bounds[1]); !errors.Is(err, mix.ErrInvalidRange) {
			t.Errorf("Clip%v error = %v, want %v", bounds, err, mix.ErrInvalidRange)
		}
	}
	if _, err := inner.Origins(inner.Frames()); !errors.Is(err, mix.ErrInvalidRange) {
		t.Errorf("out of bounds origin error = %v, want %v", err, mix.ErrInvalidRange)
	}
	for _, start := range []int64{-1, inner.Frames(), 1 << 62} {
		err := inner.Read(start, make([]mix.Frame, 1), mix.ReadOptions{BeforeDecode: func(int64) error {
			budgetCalls++
			return nil
		}})
		if !errors.Is(err, mix.ErrInvalidRange) {
			t.Errorf("out of bounds read at %d error = %v, want %v", start, err, mix.ErrInvalidRange)
		}
	}
	if opens != afterOpen || budgetCalls != 0 {
		t.Fatalf("metadata and clips accessed audio: %d extra opens, %d decode calls", opens-afterOpen, budgetCalls)
	}
	_, reopened := open(t, byteSource(src.Name, wave(rate, 1, waveform(10001))), mix.OpenOptions{})
	reopenedOuter, err := reopened.Clip(100, 4000)
	if err != nil {
		t.Fatal(err)
	}
	reopenedInner, err := reopenedOuter.Clip(30, 804)
	if err != nil || inner.RecipeDigest() != reopenedInner.RecipeDigest() {
		t.Errorf("same clip recipe has different digests after reopening: %v", err)
	}
	want := read(t, value, 130, 904, mix.ReadOptions{})
	assertFrames(t, read(t, inner, 0, inner.Frames(), mix.ReadOptions{}), want, 130)
}

func Test_MIX_006_BoundedLateReadsAndCachedMP3Index(t *testing.T) {
	// This invalid first payload remains part of the digest and index. Decoding
	// from the beginning cannot produce a successful late audition.
	prefix := append(invalidMP3Frame(), bytes.Repeat(silentMP3Frame(false), 90)...)
	data := append(prefix, relayMP3(t)...)
	for _, fixture := range []struct {
		name  string
		data  []byte
		start int64
	}{
		{"WAV", wave(48000, 2, waveform(200000)), 175797},
		{"MP3", data, 91*mp3FrameSamples + 33003},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			src := byteSource(fixture.name, fixture.data)
			facts, origin := open(t, src, mix.OpenOptions{})
			var index []byte
			if fixture.name == "MP3" {
				index = bytes.Clone(origin.MP3Index())
				if len(index) == 0 {
					t.Fatal("MP3 did not export a reusable index")
				}
			} else if len(origin.MP3Index()) != 0 {
				t.Error("WAV has an MP3 index")
			}
			const count = 197
			for _, options := range []mix.OpenOptions{{}, {MP3Index: index}} {
				cachedFacts, value := open(t, src, options)
				if cachedFacts.Digest != facts.Digest || cachedFacts.Frames != facts.Frames || value.RecipeDigest() != origin.RecipeDigest() {
					t.Fatal("saved index changed the source facts or recipe")
				}
				var charged int64
				got := read(t, value, fixture.start, fixture.start+count, mix.ReadOptions{BeforeDecode: func(frames int64) error {
					if frames <= 0 {
						t.Errorf("nonpositive decode charge %d", frames)
					}
					charged += frames
					if charged > count+facts.SampleRate {
						return errors.New("more than one second of decode margin")
					}
					return nil
				}})
				if charged < count {
					t.Errorf("charged only %d source frames for %d output frames at 48 kHz", charged, count)
				}
				switch fixture.name {
				case "WAV":
					assertFrames(t, got, waveform(int(fixture.start) + count)[fixture.start:], fixture.start)
				case "MP3":
					clean := append(silentMP3Frame(false), data[mp3FrameBytes:]...)
					_, reference := open(t, byteSource("clean prefix", clean), mix.OpenOptions{})
					want := read(t, reference, fixture.start, fixture.start+count, mix.ReadOptions{})
					assertFrames(t, got, want, fixture.start)
					if slices.Equal(got, make([]mix.Frame, count)) {
						t.Error("late MP3 audition missed the active test tone")
					}
				}
			}
		})
	}
}

func Test_MIX_007_ChangedSourceNamesAssetAndReturnsNoAudio(t *testing.T) {
	original := wave(48000, 2, waveform(400))
	name := "named source underneath recipe"
	for _, change := range []struct {
		name string
		edit func([]byte) []byte
	}{
		{"replaced earlier sample", func(data []byte) []byte { data[44] ^= 0xff; return data }},
		{"changed bytes outside RIFF", func(data []byte) []byte { return append(data, 1, 2, 3) }},
	} {
		t.Run(change.name, func(t *testing.T) {
			data := original
			src := mix.Source{Name: name, Open: func() (mix.SourceReader, int64, error) {
				return byteSource(name, data).Open()
			}}
			_, value := open(t, src, mix.OpenOptions{})
			clip, err := value.Clip(200, 260)
			if err != nil {
				t.Fatal(err)
			}
			data = change.edit(bytes.Clone(original))
			want := waveform(12)
			dst := slices.Clone(want)
			err = clip.Read(10, dst, mix.ReadOptions{})
			if !errors.Is(err, mix.ErrChangedSource) || !strings.Contains(err.Error(), name) {
				t.Errorf("changed source error = %v, want %v naming %q", err, mix.ErrChangedSource, name)
			}
			assertFrames(t, dst, want, 10)
		})
	}
}
