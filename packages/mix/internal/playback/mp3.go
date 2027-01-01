package playback

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/hajimehoshi/go-mp3"
)

const (
	indexMagic       = "cue-mp3\x01"
	indexHeaderBytes = len(indexMagic) + sha256.Size
	maxIndexEntries  = 65536
	mp3WarmupFrames  = 10
	maxMP3FrameBytes = 1441
)

type mp3Layout struct {
	index           []byte
	stride          int64
	frames, samples int64 // Raw PCM extent and samples per MPEG frame.
	end, lead       int64 // End of compressed data and start of the presentation clock.
	trim            *MP3Trim
}

type mp3Header struct {
	bytes, channels int
	rate, samples   int64
	version         byte
}

func parseMP3Header(header []byte) (mp3Header, error) {
	version, layer := (header[1]>>3)&3, (header[1]>>1)&3
	bitrateIndex, rateIndex := header[2]>>4, (header[2]>>2)&3
	if header[0] != 0xff || header[1]&0xe0 != 0xe0 || layer != 1 ||
		version < 2 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 || header[3]&3 == 2 {
		return mp3Header{}, fmt.Errorf("%w: invalid MPEG-1 or MPEG-2 Layer III header", ErrUnsupported)
	}
	rates := [...]int64{44100, 48000, 32000}
	mpeg1Bitrates := [...]int64{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	mpeg2Bitrates := [...]int64{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	rate, bitrate, samples := rates[rateIndex], mpeg1Bitrates[bitrateIndex], int64(1152)
	if version == 2 {
		rate, bitrate, samples = rate/2, mpeg2Bitrates[bitrateIndex], 576
	}
	channels := 2
	if header[3]>>6 == 3 {
		channels = 1
	}
	padding := int((header[2] >> 1) & 1)
	size := int(samples*bitrate*125/rate) + padding
	return mp3Header{size, channels, rate, samples, version}, nil
}

func (h mp3Header) sideInfoSize() int {
	if h.version == 2 {
		if h.channels == 1 {
			return 9
		}
		return 17
	}
	if h.channels == 1 {
		return 17
	}
	return 32
}

func parseMP3Trim(frame []byte, header mp3Header) *MP3Trim {
	// Xing and Info use the same position even on CRC-protected frames.
	offset := 4 + header.sideInfoSize()
	if len(frame) < offset+8 {
		return nil
	}
	switch string(frame[offset : offset+4]) {
	case "Xing", "Info":
	default:
		return nil
	}
	flags := binary.BigEndian.Uint32(frame[offset+4:])
	offset += 8
	for i, size := range [...]int{4, 4, 100, 4} { // Frame count, byte count, TOC, quality.
		if flags&(1<<i) != 0 {
			offset += size
		}
	}
	if len(frame) < offset+24 {
		return nil
	}
	switch string(frame[offset : offset+4]) {
	case "LAME", "Lavf", "Lavc":
	default:
		return nil
	}
	tag := frame[offset:]
	return &MP3Trim{
		EncoderDelayFrames:   int64(tag[21])<<4 | int64(tag[22]>>4),
		EncoderPaddingFrames: int64(tag[22]&0x0f)<<8 | int64(tag[23]),
	}
}

func (s *mediaSource) inspectMP3(source io.ReaderAt, saved []byte) error {
	digest := sha256.New()
	input := bufio.NewReaderSize(io.TeeReader(io.NewSectionReader(source, 0, s.size), digest), 32<<10)
	// Every supported frame is at least 24 bytes. Adapt the stride to
	// keep the index bounded even for long streams with variable bitrate.
	stride := max(64, s.size/(24*maxIndexEntries)+1)
	layout := &mp3Layout{stride: stride}
	index := checkIndex(saved)
	offset, err := skipID3v2(input)
	if err != nil {
		return err
	}
	var count int64
	var trim *MP3Trim
	for offset < s.size {
		raw, err := input.Peek(4)
		if err != nil {
			return readError(err, ErrTruncated)
		}
		if string(raw[:3]) == "TAG" && count > 0 {
			if s.size-offset < 128 {
				return ErrTruncated
			}
			if s.size-offset != 128 {
				return fmt.Errorf("%w: unexpected bytes after ID3v1 tag", ErrDecode)
			}
			if _, err := input.Discard(128); err != nil {
				return readError(err, ErrTruncated)
			}
			break
		}

		header, err := parseMP3Header(raw)
		if err != nil {
			return err
		}
		if int64(header.bytes) > s.size-offset {
			return ErrTruncated
		}
		if count == 0 {
			first, err := input.Peek(header.bytes)
			if err != nil {
				return readError(err, ErrTruncated)
			}
			s.clock.rate, s.channels = header.rate, header.channels
			layout.samples = header.samples
			trim = parseMP3Trim(first, header)
		} else if s.clock.rate != header.rate || s.channels != header.channels {
			return fmt.Errorf("%w: MPEG sample rate or channel count changes between frames", ErrUnsupported)
		}
		if count%stride == 0 {
			index.add(offset)
		}
		if _, err := input.Discard(header.bytes); err != nil {
			return readError(err, ErrTruncated)
		}
		count++
		offset += int64(header.bytes)
	}
	if count == 0 {
		return ErrUnsupported
	}
	if count > math.MaxInt64/layout.samples {
		return fmt.Errorf("%w: MPEG sample count exceeds int64", ErrUnsupported)
	}
	layout.frames, layout.end = count*layout.samples, offset
	s.clock.frames = layout.frames
	if trim != nil {
		const decoderDelay = 529
		removed := layout.samples + trim.EncoderDelayFrames + trim.EncoderPaddingFrames
		// go-mp3 emits the Xing frame and moves part of the end padding
		// to the start. A tag that cannot compensate for that delay is unusable.
		if trim.EncoderPaddingFrames >= decoderDelay && removed < layout.frames {
			layout.trim = trim
			layout.lead = layout.samples + trim.EncoderDelayFrames + decoderDelay
			s.clock.frames -= removed
		}
	}
	s.digest = [sha256.Size]byte(digest.Sum(nil))
	layout.index = index.finish(s.digest)
	s.mp3 = layout
	return nil
}

type indexCheck struct {
	saved, rebuilt []byte
	next           int
}

func checkIndex(saved []byte) indexCheck {
	if len(saved) < indexHeaderBytes || len(saved) > indexHeaderBytes+8*maxIndexEntries ||
		(len(saved)-indexHeaderBytes)%8 != 0 || string(saved[:len(indexMagic)]) != indexMagic {
		saved = nil
	}
	return indexCheck{saved: saved, next: indexHeaderBytes}
}

func (c *indexCheck) add(offset int64) {
	if c.rebuilt == nil {
		if c.next+8 <= len(c.saved) && binary.LittleEndian.Uint64(c.saved[c.next:]) == uint64(offset) {
			c.next += 8
			return
		}
		c.rebuildPrefix()
	}
	c.rebuilt = binary.LittleEndian.AppendUint64(c.rebuilt, uint64(offset))
}

func (c *indexCheck) rebuildPrefix() {
	c.rebuilt = make([]byte, indexHeaderBytes, c.next+8)
	if c.next > indexHeaderBytes {
		c.rebuilt = append(c.rebuilt, c.saved[indexHeaderBytes:c.next]...)
	}
}

func (c *indexCheck) finish(digest [sha256.Size]byte) []byte {
	if c.rebuilt == nil {
		if len(c.saved) == c.next && bytes.Equal(c.saved[len(indexMagic):indexHeaderBytes], digest[:]) {
			return bytes.Clone(c.saved)
		}
		c.rebuildPrefix()
	}
	copy(c.rebuilt, indexMagic)
	copy(c.rebuilt[len(indexMagic):], digest[:])
	return c.rebuilt
}

func skipID3v2(input *bufio.Reader) (int64, error) {
	prefix, _ := input.Peek(3)
	if string(prefix) != "ID3" {
		return 0, nil
	}
	var tag [10]byte
	if _, err := io.ReadFull(input, tag[:]); err != nil {
		return 0, readError(err, ErrTruncated)
	}
	if tag[3] < 2 || tag[3] > 4 {
		return 0, fmt.Errorf("%w: unsupported ID3v2 version", ErrUnsupported)
	}
	var size int
	for _, b := range tag[6:] {
		if b >= 128 {
			return 0, fmt.Errorf("%w: invalid ID3v2 tag size", ErrDecode)
		}
		size = size<<7 | int(b)
	}
	if tag[3] == 4 && tag[5]&0x10 != 0 {
		size += 10
	}
	if _, err := input.Discard(size); err != nil {
		return 0, readError(err, ErrTruncated)
	}
	return int64(len(tag) + size), nil
}

func (m *mp3Layout) offset(source io.ReaderAt, frame int64) (int64, error) {
	if frame == m.frames/m.samples {
		return m.end, nil
	}
	checkpoint := frame / m.stride
	index := m.index[indexHeaderBytes+8*int(checkpoint):]
	pos := int64(binary.LittleEndian.Uint64(index))
	for at := checkpoint * m.stride; at < frame; at++ {
		_, header, err := headerAt(source, pos)
		if err != nil {
			return 0, err
		}
		pos += int64(header.bytes)
	}
	return pos, nil
}

func headerAt(source io.ReaderAt, pos int64) ([4]byte, mp3Header, error) {
	var raw [4]byte
	if _, err := source.ReadAt(raw[:], pos); err != nil {
		return raw, mp3Header{}, decodeError(err)
	}
	header, err := parseMP3Header(raw[:])
	if err != nil {
		return raw, mp3Header{}, decodeError(err)
	}
	return raw, header, nil
}

func (m *mp3Layout) decoder(source io.ReaderAt, plan decodePlan) (io.Reader, error) {
	start, end := plan.raw.start/m.samples, plan.raw.end/m.samples
	first, err := m.offset(source, start)
	if err != nil {
		return nil, err
	}
	last, err := m.offset(source, end)
	if err != nil {
		return nil, err
	}
	// Hide the seek interface. go-mp3 would scan the entire stream on
	// construction, and its Seek warms up only one prior frame.
	compressed := io.Reader(io.NewSectionReader(source, first, last-first))
	if plan.primer {
		primer, err := m.primer(source, start, first)
		if err != nil {
			return nil, err
		}
		compressed = io.MultiReader(bytes.NewReader(primer), compressed)
	}
	pcm, err := newMP3Decoder(bufio.NewReaderSize(compressed, 32<<10))
	if err != nil {
		return nil, err
	}
	skip := plan.target.start - plan.raw.start
	if plan.primer {
		skip += m.samples
	}
	if _, err := io.CopyN(io.Discard, pcm, skip*4); err != nil {
		return nil, decodeError(err)
	}
	return pcm, nil
}

// primer populates the decoder's bit reservoir using compressed bytes alone.
// Without them, a valid first warmup frame can be interpreted as corrupt.
// All primer samples and the filter state from the warmup are discarded.
func (m *mp3Layout) primer(source io.ReaderAt, frame, first int64) ([]byte, error) {
	raw, header, err := headerAt(source, first)
	if err != nil {
		return nil, err
	}
	// At the smallest supported bitrates, the main data area can be
	// 58 bytes per MPEG-1 frame or one byte per MPEG-2 frame.
	depth, lookback := 511, int64(9)
	if header.version == 2 {
		depth, lookback = 255, 255
	}
	pos, err := m.offset(source, max(0, frame-lookback))
	if err != nil {
		return nil, err
	}
	var tail [511]byte
	for pos < first {
		h, layout, err := headerAt(source, pos)
		if err != nil {
			return nil, err
		}
		size := layout.bytes - 4 - layout.sideInfoSize()
		if h[1]&1 == 0 {
			size -= 2 // CRC.
		}
		pos += int64(layout.bytes)
		n := min(size, depth)
		copy(tail[:], tail[n:depth])
		if _, err := source.ReadAt(tail[depth-n:depth], pos-int64(n)); err != nil {
			return nil, decodeError(err)
		}
	}
	raw[1] |= 1                 // No CRC.
	raw[2] = raw[2]&0x0c | 0xe0 // Highest bitrate, no frame padding.
	raw[3] &= 0xc0              // Keep only the channel mode.
	seed, err := parseMP3Header(raw[:])
	if err != nil {
		return nil, decodeError(err)
	}
	var buf [maxMP3FrameBytes]byte
	copy(buf[:], raw[:])
	copy(buf[seed.bytes-depth:], tail[:depth])
	return buf[:seed.bytes], nil
}

type mp3PCM struct{ io.Reader }

func newMP3Decoder(input io.Reader) (pcm mp3PCM, err error) {
	defer recoverMP3(&err)
	reader, err := mp3.NewDecoder(input)
	if err != nil {
		return mp3PCM{}, decodeError(err)
	}
	return mp3PCM{reader}, nil
}

func (p mp3PCM) Read(dst []byte) (n int, err error) {
	defer recoverMP3(&err)
	return p.Reader.Read(dst)
}

func recoverMP3(err *error) {
	if recover() != nil {
		*err = fmt.Errorf("%w: invalid MP3 frame data", ErrDecode)
	}
}
