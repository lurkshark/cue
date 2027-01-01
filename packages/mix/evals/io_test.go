package evals

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func Test_MIX_008_BudgetRefusesBeforeDamageIsDecoded(t *testing.T) {
	src := byteSource("undecodable payload", invalidMP3Frame())
	_, value := open(t, src, mix.OpenOptions{})
	rejected := errors.New("offline test budget exhausted")
	var calls int
	refuse := func(frames int64) error {
		calls++
		if frames <= 0 {
			t.Errorf("budget was asked about %d frames before decoding", frames)
		}
		return rejected
	}
	want := waveform(20)
	dst := slices.Clone(want)
	readOptions := mix.ReadOptions{BeforeDecode: refuse}
	if err := value.Read(0, dst, readOptions); !errors.Is(err, rejected) || calls != 1 {
		t.Errorf("budgeted Read = %v after %d callbacks, want the caller's error after one callback", err, calls)
	}
	assertFrames(t, dst, want, 0)

	calls = 0
	if _, err := mix.Check(src, readOptions); !errors.Is(err, rejected) || calls != 1 {
		t.Errorf("budgeted Check = %v after %d callbacks, want the caller's error after one callback", err, calls)
	}
	calls = 0
	facts, unused, err := mix.Open(src, mix.OpenOptions{Peaks: true, BeforeDecode: refuse})
	if !errors.Is(err, rejected) || calls != 1 {
		t.Errorf("budgeted Open with peaks = %v after %d callbacks, want the caller's error after one callback", err, calls)
	}
	assertNoValue(t, facts, unused)
}

type virtualWAV struct {
	header, finalFrame []byte
	size               int64
	processed          int64
	nextObservation    int64
	observe            func()
}

func (v *virtualWAV) ReadAt(dst []byte, off int64) (int, error) {
	if off >= v.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(dst)), v.size-off))
	clear(dst[:n])
	if off < int64(len(v.header)) {
		copy(dst[:n], v.header[off:])
	}
	start := v.size - int64(len(v.finalFrame))
	if off+int64(n) > start {
		copy(dst[max(0, start-off):n], v.finalFrame[max(0, off-start):])
	}
	v.processed += int64(n)
	if v.processed >= v.nextObservation {
		v.observe()
		v.nextObservation = v.processed + (8 << 20)
	}
	if n < len(dst) {
		return n, io.EOF
	}
	return n, nil
}

func (v *virtualWAV) Close() error { return nil }

func Test_MIX_008_LongSourceKeepsReadingMemoryBounded(t *testing.T) {
	// Hashing can read all these virtual bytes without allocating them. An
	// implementation which buffers the source or all decoded PCM exceeds the
	// limit even though the caller's range takes just one stereo frame.
	const pcmBytes = 192 << 20
	const frames = pcmBytes / 4
	header := wave(48000, 2, nil)
	little.PutUint32(header[4:], pcmBytes+36)
	little.PutUint32(header[40:], pcmBytes)
	finalFrame := wave(48000, 2, []mix.Frame{{29381, -17817}})[44:]

	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	baseline, peak := stats.HeapAlloc, stats.HeapAlloc
	observe := func() {
		runtime.ReadMemStats(&stats)
		peak = max(peak, stats.HeapAlloc)
	}
	src := mix.Source{Name: "virtual 192 MiB PCM", Open: func() (mix.SourceReader, int64, error) {
		const size = pcmBytes + 44
		return &virtualWAV{header: header, finalFrame: finalFrame, size: size, observe: observe}, size, nil
	}}
	facts, value := open(t, src, mix.OpenOptions{})
	if facts.Frames != frames || value.Frames() != frames {
		t.Fatalf("long source extents = %d native and %d working, want %d", facts.Frames, value.Frames(), frames)
	}
	got := read(t, value, frames-1, frames, mix.ReadOptions{})
	assertFrames(t, got, []mix.Frame{{29381, -17817}}, frames-1)
	observe()
	if memory := peak - baseline; memory >= 64<<20 {
		t.Errorf("reading held at least %.2f MiB of heap over baseline, want under 64 MiB", float64(memory)/(1<<20))
	}
	runtime.KeepAlive(value)
}

func Test_MIX_009_DeterministicStereoPCM16(t *testing.T) {
	frames := waveform(2007)
	data := wave(48000, 2, frames)
	for _, name := range []string{"first access", "separate access"} {
		_, value := open(t, byteSource(name, data), mix.OpenOptions{})
		clip, err := value.Clip(17, 1235)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := mix.WriteWAV(&out, clip, mix.ReadOptions{}); err != nil {
			t.Fatal(err)
		}
		data := writtenPCM(t, out.Bytes(), 48000, 2)
		got := make([]mix.Frame, len(data)/4)
		for i := range got {
			got[i] = mix.Frame{int16(little.Uint16(data[4*i:])), int16(little.Uint16(data[4*i+2:]))}
		}
		assertFrames(t, got, frames[17:1235], 0)
	}
}

func Test_MIX_009_ListeningAveragesOrUsesStrongerChannel(t *testing.T) {
	for _, tc := range []struct {
		name    string
		frame   mix.Frame
		channel mix.ListeningChannel
		level   int16
	}{
		{"left stronger", mix.Frame{19000, -18999}, mix.ListeningLeft, 19000},
		{"right stronger", mix.Frame{12000, -12001}, mix.ListeningRight, -12001},
		{"ordinary average", mix.Frame{14000, -2000}, mix.ListeningAverage, 6000},
		{"quiet but nonzero average", mix.Frame{20000, -19998}, mix.ListeningAverage, 1},
		{"silence", mix.Frame{}, mix.ListeningAverage, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const start, end = 7, 309
			frames := make([]mix.Frame, 315)
			for i := range frames {
				frames[i] = mix.Frame{18000, 18000}
			}
			for i := range frames[start:end] {
				frames[start+i] = tc.frame
			}
			_, source := open(t, byteSource(tc.name, wave(48000, 2, frames)), mix.OpenOptions{})
			value, err := source.Clip(start, end)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			channel, err := mix.WriteListeningWAV(&out, value, mix.ReadOptions{})
			if err != nil || channel != tc.channel {
				t.Fatalf("WriteListeningWAV = (%s, %v), want (%s, nil)", channel, err, tc.channel)
			}
			data := writtenPCM(t, out.Bytes(), 16000, 1)
			if n := len(data) / 2; n != (end-start+2)/3 {
				t.Errorf("listening file has %d frames, want %d", n, (end-start+2)/3)
			}
			for i := 0; i < len(data); i += 2 {
				if got := int16(little.Uint16(data[i:])); got != tc.level {
					t.Fatalf("listening frame %d = %d, want %d", i/2, got, tc.level)
				}
			}
		})
	}
}

func writtenPCM(t *testing.T, wave []byte, rate, channels int) []byte {
	t.Helper()
	if len(wave) < 12 || string(wave[:4]) != "RIFF" || string(wave[8:12]) != "WAVE" || int(little.Uint32(wave[4:])) != len(wave)-8 {
		t.Fatal("writer did not produce a complete RIFF WAVE")
	}
	var format, data []byte
	for chunks := wave[12:]; len(chunks) > 0; {
		if len(chunks) < 8 {
			t.Fatal("truncated output chunk header")
		}
		size := int(little.Uint32(chunks[4:]))
		padded := size + size%2
		if padded > len(chunks)-8 {
			t.Fatal("output chunk extends past the WAV")
		}
		switch string(chunks[:4]) {
		case "fmt ":
			format = chunks[8 : 8+size]
		case "data":
			data = chunks[8 : 8+size]
		}
		chunks = chunks[8+padded:]
	}
	if len(format) < 16 || little.Uint16(format) != 1 || int(little.Uint16(format[2:])) != channels ||
		int(little.Uint32(format[4:])) != rate || int(little.Uint32(format[8:])) != rate*channels*2 ||
		int(little.Uint16(format[12:])) != channels*2 || little.Uint16(format[14:]) != 16 || data == nil || len(data)%(channels*2) != 0 {
		t.Fatalf("writer did not produce %d-channel PCM16 at %d Hz with complete frames", channels, rate)
	}
	return data
}
