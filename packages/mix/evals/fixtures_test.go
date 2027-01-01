package evals

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

type byteReader struct{ *bytes.Reader }

func (byteReader) Close() error { return nil }

func byteSource(name string, data []byte) mix.Source {
	return mix.Source{
		Name: name,
		Open: func() (mix.SourceReader, int64, error) {
			return byteReader{bytes.NewReader(data)}, int64(len(data)), nil
		},
	}
}

func open(t *testing.T, src mix.Source, options mix.OpenOptions) (mix.Facts, mix.Value) {
	t.Helper()
	facts, value, err := mix.Open(src, options)
	if err != nil {
		t.Fatalf("Open(%q): %v", src.Name, err)
	}
	return facts, value
}

func read(t *testing.T, value mix.Value, start, end int64, options mix.ReadOptions) []mix.Frame {
	t.Helper()
	got := make([]mix.Frame, end-start)
	if err := value.Read(start, got, options); err != nil {
		t.Fatalf("Read [%d,%d): %v", start, end, err)
	}
	return got
}

func assertFrames(t *testing.T, got, want []mix.Frame, origin int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d frames, want %d", len(got), len(want))
	}
	for i, frame := range got {
		if frame != want[i] {
			t.Fatalf("frame %d = %v, want %v", origin+int64(i), frame, want[i])
		}
	}
}

var little = binary.LittleEndian

func waveChunk(name string, body []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(name)
	binary.Write(&buf, little, uint32(len(body)))
	buf.Write(body)
	if len(body)%2 != 0 {
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

func waveFormat(rate, channels int) []byte {
	body := make([]byte, 16)
	little.PutUint16(body[0:], 1) // PCM.
	little.PutUint16(body[2:], uint16(channels))
	little.PutUint32(body[4:], uint32(rate))
	little.PutUint32(body[8:], uint32(rate*channels*2))
	little.PutUint16(body[12:], uint16(channels*2))
	little.PutUint16(body[14:], 16)
	return waveChunk("fmt ", body)
}

func riff(chunks ...[]byte) []byte {
	return waveChunk("RIFF", append([]byte("WAVE"), slices.Concat(chunks...)...))
}

func wave(rate, channels int, frames []mix.Frame) []byte {
	body := make([]byte, len(frames)*channels*2)
	for i, frame := range frames {
		for ch := range channels {
			little.PutUint16(body[(i*channels+ch)*2:], uint16(frame[ch]))
		}
	}
	return riff(waveFormat(rate, channels), waveChunk("data", body))
}

func waveform(count int) []mix.Frame {
	frames := make([]mix.Frame, count)
	for i := range frames {
		frames[i] = mix.Frame{int16(i*2371%50021 - 25010), int16(i*797%40009 - 20004)}
	}
	return frames
}

const (
	mp3FrameSamples = 1152 // MPEG-1 Layer III selected by silentMP3Frame.
	mp3FrameBytes   = 384  // 128 kb/s at 48 kHz with no frame padding.
)

func silentMP3Frame(mono bool) []byte {
	frame := make([]byte, mp3FrameBytes)
	copy(frame, []byte{0xff, 0xfb, 0x94, 0x00})
	if mono {
		frame[3] = 0xc0
	}
	return frame
}

func invalidMP3Frame() []byte {
	frame := silentMP3Frame(false)
	// Keep the frame header and length intact, but make the first granule
	// claim 511 frequency pairs. Layer III can contain at most 288 pairs.
	const bigValuesBit = 32 + 9 + 3 + 8 + 12
	frame[(bigValuesBit-1)/8] |= 1 // A nonzero part_2_3_length engages Huffman decoding.
	for bit := bigValuesBit; bit < bigValuesBit+9; bit++ {
		frame[bit/8] |= 1 << (7 - bit%8)
	}
	return frame
}

func tagMP3(frame []byte, delay, padding int) {
	const xing = 4 + 32 // Four header bytes and 32 bytes of stereo side info.
	copy(frame[xing:], "Xing")
	const encoder = xing + 8 // No optional Xing fields.
	copy(frame[encoder:], "LAME3.100")
	frame[encoder+21] = byte(delay >> 4)
	frame[encoder+22] = byte(delay<<4) | byte(padding>>8)
	frame[encoder+23] = byte(padding)
}

func relayMP3(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
