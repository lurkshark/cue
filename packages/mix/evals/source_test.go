package evals

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func Test_MIX_001_FactsPeaksAndOddChunks(t *testing.T) {
	const rate = 44100
	frames := []mix.Frame{{-32768, 16384}, {8192, -24576}, {5, 7}, {1, 2}, {3, -6}}
	basic := wave(rate, 2, frames)
	format, data := basic[12:36], basic[36:]
	odd := waveChunk("JUNK", []byte{0x12, 0x34, 0x56})
	odd[len(odd)-1] = 0xa5
	for _, fixture := range []struct {
		name string
		data []byte
	}{
		{"ordinary.mp3", basic},
		{"extra-chunks", append(riff(odd, format, waveChunk("LIST", []byte("INFO")), data, waveChunk("JUNK", []byte{1})), "outside RIFF"...)},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			src := byteSource(fixture.name, fixture.data)
			plain, _ := open(t, src, mix.OpenOptions{})
			measured, _ := open(t, src, mix.OpenOptions{Peaks: true})
			for _, facts := range []mix.Facts{plain, measured} {
				if facts.Format != "wav" || facts.SampleRate != rate || facts.Channels != 2 || facts.Frames != int64(len(frames)) || facts.DurationMS != 1 {
					t.Fatalf("wrong source facts: %+v", facts)
				}
				if want := fmt.Sprintf("%x", sha256.Sum256(fixture.data)); facts.Digest != want {
					t.Errorf("byte digest = %q, want %q", facts.Digest, want)
				}
			}
			if plain.Peaks != nil {
				t.Errorf("ordinary Open measured peaks: %+v", plain.Peaks)
			}
			if got := measured.Peaks; got == nil || !slices.Equal(got.Channels, []float64{1, 0.75}) || got.Mono != 0.25 {
				t.Errorf("peaks = %+v, want left 1, right 0.75 and mono 0.25", got)
			}
		})
	}
}

func Test_MIX_001_NearCancellationAndSilence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		frame    mix.Frame
		silent   bool
		channels []float64
		mono     float64
	}{
		{"nearly canceled", mix.Frame{20000, -19999}, false, []float64{20000.0 / 32768, 19999.0 / 32768}, 0.5 / 32768},
		{"exactly canceled", mix.Frame{20000, -20000}, false, []float64{20000.0 / 32768, 20000.0 / 32768}, 0},
		{"silence", mix.Frame{}, true, []float64{0, 0}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := byteSource(tc.name, wave(48000, 2, []mix.Frame{tc.frame}))
			facts, _ := open(t, src, mix.OpenOptions{Peaks: true})
			if facts.Peaks == nil || !slices.Equal(facts.Peaks.Channels, tc.channels) || facts.Peaks.Mono != tc.mono {
				t.Errorf("peaks = %+v, want channels %v and mono %g", facts.Peaks, tc.channels, tc.mono)
			}
			check, err := mix.Check(src, mix.ReadOptions{})
			if err != nil || check.Silent != tc.silent {
				t.Errorf("Check = (%+v, %v), want Silent=%v", check, err, tc.silent)
			}
		})
	}
}

func Test_MIX_002_OpenFailureKinds(t *testing.T) {
	missing := mix.Source{Name: "missing.wav", Open: func() (mix.SourceReader, int64, error) {
		return nil, 0, fs.ErrNotExist
	}}
	complete := wave(48000, 2, waveform(8))
	truncated := byteSource("truncated", complete[:len(complete)-1])
	partial := byteSource("partial", riff(waveFormat(48000, 2), waveChunk("data", []byte{0, 0, 0, 0, 1, 2})))
	for _, tc := range []struct {
		source mix.Source
		want   error
	}{
		{missing, mix.ErrMissing},
		{byteSource("not-really.mp3", []byte("ordinary text")), mix.ErrUnsupported},
		{truncated, mix.ErrTruncated},
		{byteSource("truncated layer III", silentMP3Frame(false)[:mp3FrameBytes-1]), mix.ErrTruncated},
		{partial, mix.ErrPartialFrame},
	} {
		t.Run(tc.source.Name, func(t *testing.T) {
			for _, peaks := range []bool{false, true} {
				facts, value, err := mix.Open(tc.source, mix.OpenOptions{Peaks: peaks})
				if !errors.Is(err, tc.want) {
					t.Errorf("Open(peaks=%v) error = %v, want %v", peaks, err, tc.want)
				}
				assertNoValue(t, facts, value)
			}
		})
	}
}

func assertNoValue(t *testing.T, facts mix.Facts, value mix.Value) {
	t.Helper()
	if !reflect.DeepEqual(facts, mix.Facts{}) || value.Frames() != 0 || value.RecipeDigest() != "" {
		t.Errorf("failed Open returned facts %+v or a value with %d frames and digest %q", facts, value.Frames(), value.RecipeDigest())
	}
}

func Test_MIX_002_LazyDamageAndWholeCheck(t *testing.T) {
	const goodFrames = 72
	data := append(bytes.Repeat(silentMP3Frame(false), goodFrames), invalidMP3Frame()...)
	src := byteSource("bad final payload.wav", data)
	charges := int64(0)
	facts, value := open(t, src, mix.OpenOptions{
		BeforeDecode: func(frames int64) error {
			charges += frames
			return nil
		},
	})
	if charges != 0 || facts.Peaks != nil || facts.Frames != (goodFrames+1)*mp3FrameSamples {
		t.Fatalf("structural open charged %d frames and produced %+v", charges, facts)
	}
	assertFrames(t, read(t, value, 0, 16, mix.ReadOptions{}), make([]mix.Frame, 16), 0)
	last := int64(goodFrames * mp3FrameSamples)
	if err := value.Read(last, make([]mix.Frame, 16), mix.ReadOptions{}); !errors.Is(err, mix.ErrDecode) {
		t.Errorf("read of corrupt payload = %v, want %v", err, mix.ErrDecode)
	}
	if _, err := mix.Check(src, mix.ReadOptions{}); !errors.Is(err, mix.ErrDecode) {
		t.Errorf("full Check = %v, want %v", err, mix.ErrDecode)
	}
	measured, invalid, err := mix.Open(src, mix.OpenOptions{Peaks: true})
	if !errors.Is(err, mix.ErrDecode) {
		t.Errorf("Open with peaks detected %v, want %v", err, mix.ErrDecode)
	}
	assertNoValue(t, measured, invalid)
}

func Test_MIX_002_RejectChangedMP3Layout(t *testing.T) {
	otherRate := make([]byte, 417) // 128 kb/s at 44.1 kHz.
	copy(otherRate, []byte{0xff, 0xfb, 0x90, 0})
	for _, tc := range []struct {
		name  string
		frame []byte
	}{
		{"changed rate", otherRate},
		{"changed channels", silentMP3Frame(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := byteSource(tc.name, append(bytes.Repeat(silentMP3Frame(false), 3), tc.frame...))
			facts, value, err := mix.Open(src, mix.OpenOptions{})
			if err == nil {
				t.Error("Open accepted contradictory MPEG stream headers")
			}
			assertNoValue(t, facts, value)
		})
	}
}

func Test_MIX_002_CheckDecodesThroughFinalFrameOnce(t *testing.T) {
	frames := make([]mix.Frame, 10001)
	frames[len(frames)-1] = mix.Frame{1, 0}
	src := byteSource("activity at end", wave(44100, 2, frames))
	open := src.Open
	var opens int
	src.Open = func() (mix.SourceReader, int64, error) {
		opens++
		return open()
	}
	var decoded int64
	check, err := mix.Check(src, mix.ReadOptions{BeforeDecode: func(frames int64) error {
		decoded += frames
		return nil
	}})
	if err != nil || check.Silent || decoded != int64(len(frames)) || opens != 1 {
		t.Errorf("Check = (%+v, %v), %d opened readers and %d charged frames; want active, one reader and %d frames", check, err, opens, decoded, len(frames))
	}
}

func Test_MIX_003_EncoderDelayAndPadding(t *testing.T) {
	// Use a synthetic metadata carrier followed by the project's original
	// unplugged test tones. Only the metadata differs between the two sources.
	raw := append(silentMP3Frame(false), relayMP3(t)...)
	const delay, padding = 576, 700
	tagged := bytes.Clone(raw)
	tagMP3(tagged[:mp3FrameBytes], delay, padding)
	rawFacts, rawValue := open(t, byteSource("no gapless tag", raw), mix.OpenOptions{})
	wantRawFrames := int64(1+(len(raw)-mp3FrameBytes)/288) * mp3FrameSamples
	if rawFacts.Trim != nil || rawFacts.Frames != wantRawFrames || rawValue.Frames() != wantRawFrames {
		t.Fatalf("untagged source = %+v, working frames %d, want no trim and %d frames", rawFacts, rawValue.Frames(), wantRawFrames)
	}
	facts, value := open(t, byteSource("gapless", tagged), mix.OpenOptions{})
	wantTrim := mix.MP3Trim{EncoderDelayFrames: delay, EncoderPaddingFrames: padding}
	wantFrames := rawFacts.Frames - mp3FrameSamples - delay - padding
	if facts.Trim == nil || *facts.Trim != wantTrim || facts.Frames != wantFrames || value.Frames() != wantFrames {
		t.Fatalf("tagged source = %+v, trim %v and working frames %d, want %v and %d frames", facts, facts.Trim, value.Frames(), wantTrim, wantFrames)
	}
	const decoderDelay = 529
	rawPCM := read(t, rawValue, 0, rawValue.Frames(), mix.ReadOptions{})
	want := rawPCM[mp3FrameSamples+delay+decoderDelay : rawValue.Frames()-padding+decoderDelay]
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), want, 0)
	wantOrigin := []mix.Origin{{Name: "gapless", Digest: facts.Digest, SampleRate: 48000, Frame: 0}}
	if got, err := value.Origins(0); err != nil || !slices.Equal(got, wantOrigin) {
		t.Errorf("first encoder frame origin = (%+v, %v), want %+v", got, err, wantOrigin)
	}
}

func Test_MIX_003_InvalidTrimKeepsWholeMonoStream(t *testing.T) {
	data := bytes.Repeat(silentMP3Frame(true), 2)
	// A mono Xing carrier follows 17 bytes of MPEG-1 side info. The declared
	// delay and padding cannot fit in this two-frame stream.
	tagged := silentMP3Frame(false)
	tagMP3(tagged, 4095, 4095)
	copy(data[4+17:], tagged[4+32:4+32+32])
	facts, value := open(t, byteSource("mono", data), mix.OpenOptions{Peaks: true})
	if facts.Format != "mp3" || facts.Channels != 1 || facts.SampleRate != 48000 ||
		facts.Trim != nil || facts.Frames != 2*mp3FrameSamples || facts.DurationMS != 48 || value.Frames() != 2*mp3FrameSamples ||
		facts.Peaks == nil || !slices.Equal(facts.Peaks.Channels, []float64{0}) || facts.Peaks.Mono != 0 {
		t.Errorf("invalid mono trim source = %+v, peaks %+v, working frames %d", facts, facts.Peaks, value.Frames())
	}
	assertFrames(t, read(t, value, 0, value.Frames(), mix.ReadOptions{}), make([]mix.Frame, 2*mp3FrameSamples), 0)
}
