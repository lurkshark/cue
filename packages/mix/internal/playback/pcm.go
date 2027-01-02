package playback

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/bits"

	"github.com/lurkshark/cue/packages/audio"
)

const (
	workingRate   = 48000
	blockFrames   = 8192
	filterSupport = 34 // audio.Resample's radius on the slower clock.
)

type frameRange struct {
	start, end int64
}

func (r frameRange) length() int64 { return r.end - r.start }

type sampleClock struct {
	rate, frames int64
}

func (c sampleClock) lengthAt(rate int64) (int64, error) {
	if c.frames == 0 {
		return 0, nil
	}
	length, err := audio.OutputFrames(c.rate, rate, c.frames)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return length, nil
}

func (c sampleClock) at(frame, rate int64) int64 {
	hi, lo := bits.Mul64(uint64(frame), uint64(c.rate))
	native, _ := bits.Div64(hi, lo, uint64(rate))
	return int64(native)
}

func (c sampleClock) window(output frameRange, rate int64) frameRange {
	if output.length() == 0 {
		return frameRange{}
	}
	if c.rate == rate {
		return output
	}
	radius := int64(math.Ceil(filterSupport / min(1, float64(rate)/float64(c.rate))))
	first, last := c.at(output.start, rate), c.at(output.end-1, rate)
	return frameRange{first - min(first, radius-1), last + min(radius, c.frames-1-last) + 1}
}

type decodePlan struct {
	raw, target frameRange
	primer      bool
	samples     int64
}

func (p decodePlan) cost() int64 {
	count := p.raw.length()
	if p.primer {
		count += p.samples
	}
	return count
}

func (s *mediaSource) planDecode(native frameRange, wholeRaw bool) decodePlan {
	plan := decodePlan{raw: native, target: native}
	m := s.mp3
	if m == nil || wholeRaw || native.length() == 0 {
		return plan
	}
	plan.target.start += m.lead
	plan.target.end += m.lead
	start := max(0, plan.target.start/m.samples-mp3WarmupFrames)
	end := (plan.target.end-1)/m.samples + 1
	plan.raw = frameRange{start * m.samples, end * m.samples}
	plan.primer, plan.samples = start > 0, m.samples
	return plan
}

type frameReader interface {
	readFrames([]Frame) error
}

type pcmReader struct {
	input    io.Reader
	channels int
	scratch  []byte
	options  ReadOptions
}

func (s *mediaSource) openPCM(input io.ReaderAt, plan decodePlan, options ReadOptions) (*pcmReader, error) {
	if err := options.check(); err != nil {
		return nil, err
	}
	input = checkSource(input, options)
	if s.mp3 != nil {
		pcm, err := s.mp3.decoder(input, plan)
		if canceled := options.check(); canceled != nil {
			return nil, canceled
		}
		if err != nil {
			return nil, err
		}
		return &pcmReader{input: pcm, channels: 2, options: options}, nil
	}
	width := int64(s.channels * 2)
	return &pcmReader{
		input:    io.NewSectionReader(input, s.wavData+plan.target.start*width, plan.target.length()*width),
		channels: s.channels,
		options:  options,
	}, nil
}

func (p *pcmReader) readFrames(dst []Frame) error {
	width := p.channels * 2
	capacity := min(len(dst), blockFrames) * width
	if len(p.scratch) < capacity {
		p.scratch = make([]byte, capacity)
	}
	for len(dst) > 0 {
		count := min(len(dst), blockFrames)
		buf := p.scratch[:count*width]
		_, err := io.ReadFull(p.input, buf)
		if canceled := p.options.check(); canceled != nil {
			return canceled
		}
		if err != nil {
			return decodeError(err)
		}
		for i := range dst[:count] {
			left := int16(binary.LittleEndian.Uint16(buf[i*width:]))
			right := left
			if p.channels == 2 {
				right = int16(binary.LittleEndian.Uint16(buf[i*width+2:]))
			}
			dst[i] = Frame{left, right}
		}
		dst = dst[count:]
	}
	return nil
}

type converter struct {
	source    frameReader
	clock     sampleClock
	rate      int64
	remaining frameRange
	window    frameRange
	native    []Frame
	channels  int
	listening ListeningChannel
	block     int64
	options   ReadOptions
}

func (c sampleClock) converterBlock(rate int64) int64 {
	return max(1, min(blockFrames, 4*blockFrames*rate/c.rate))
}

func (c sampleClock) converterWindow(rate, frames int64) int64 {
	radius := int64(math.Ceil(filterSupport / min(1, float64(rate)/float64(c.rate))))
	block := min(c.converterBlock(rate), frames)
	return min(c.frames, block*c.rate/rate+2*radius+3)
}

func newConverter(source frameReader, clock sampleClock, rate int64, output frameRange, channels int, listening ListeningChannel, options ReadOptions) *converter {
	// Hold only the filter margin and a block of native PCM, independent
	// of the length of the requested range or the source.
	block := clock.converterBlock(rate)
	first := clock.window(output, rate).start
	return &converter{
		source: source, clock: clock, rate: rate, window: frameRange{first, first},
		remaining: output, channels: channels, listening: listening, block: block, options: options,
	}
}

func (c *converter) readFrames(dst []Frame) error {
	if int64(len(dst)) > c.remaining.length() {
		return io.ErrUnexpectedEOF
	}
	for len(dst) > 0 {
		n := min(c.block, int64(len(dst)))
		output := frameRange{c.remaining.start, c.remaining.start + n}
		native := c.clock.window(output, c.rate)

		// Reuse the filter overlap between adjacent output blocks. Decoding
		// it twice would make the charged frames depend on the block size.
		offset := native.start - c.window.start
		kept := copy(c.native, c.native[offset:])
		if native.length() > int64(cap(c.native)) {
			buffer := make([]Frame, native.length()+2)
			copy(buffer, c.native[:kept])
			c.native = buffer
		}
		c.native = c.native[:native.length()]
		if err := c.source.readFrames(c.native[kept:]); err != nil {
			return err
		}
		c.window = native

		for ch := range c.channels {
			samples, err := audio.Resample(c.clock.rate, c.rate, c.clock.frames, output.start, output.end,
				func(start int64, dest []float64) error {
					if err := c.options.check(); err != nil {
						return err
					}
					if start < native.start || int64(len(dest)) > native.end-start {
						return io.ErrUnexpectedEOF
					}
					frames := c.native[start-native.start:][:len(dest)]
					if c.rate == workingRate {
						for i, frame := range frames {
							dest[i] = float64(frame[ch])
						}
					} else {
						for i, frame := range frames {
							dest[i] = listeningSample(frame, c.listening)
						}
					}
					return nil
				})
			if canceled := c.options.check(); canceled != nil {
				return canceled
			}
			if err != nil {
				return decodeError(err)
			}
			for i, sample := range samples {
				dst[i][ch] = quantizePCM16(sample)
			}
		}
		if c.channels == 1 {
			for i := range dst[:n] {
				dst[i][1] = dst[i][0]
			}
		}
		c.remaining.start = output.end
		dst = dst[n:]
	}
	return nil
}

func listeningSample(frame Frame, channel ListeningChannel) float64 {
	switch channel {
	case ListeningLeft:
		return float64(frame[0])
	case ListeningRight:
		return float64(frame[1])
	default:
		return float64(int32(frame[0])+int32(frame[1])) * 0.5
	}
}

func quantizePCM16(sample float64) int16 {
	return int16(math.Round(min(32767, max(-32768, sample))))
}
