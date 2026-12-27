package media

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/hajimehoshi/go-mp3"
)

func readMP3(input *bufio.Reader, consume consumePCM) (audioInfo, error) {
	return decodeMP3(input, consume, true)
}

func decodeMP3(input *bufio.Reader, consume consumePCM, whole bool) (result audioInfo, err error) {
	if err := skipID3v2(input); err != nil {
		return audioInfo{}, fmt.Errorf("%w: %v", ErrDecode, err)
	}
	stream := &mp3Frames{input: input}
	// Convert decoder panics on invalid compressed data to the command diagnostic.
	defer func() {
		if recover() != nil {
			result, err = audioInfo{}, fmt.Errorf("%w: invalid MP3 frame data", ErrDecode)
		}
	}()
	decoder, err := mp3.NewDecoder(stream)
	if err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	rate := int64(decoder.SampleRate())
	pcm, trim, err := stream.trim.apply(decoder)
	if err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	frames, err := consume(pcm, rate, stream.channels, 2)
	if err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	if whole {
		// Analysis can read exactly to the final frame without testing EOF.
		var extra [1]byte
		_, err := io.ReadFull(pcm, extra[:])
		if err != nil && err != io.EOF {
			return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
		}
		if err == nil || frames+trim.total() != stream.expectedFrames {
			return audioInfo{}, fmt.Errorf("%w: MP3 decoder stopped before the end of the audio", ErrDecode)
		}
	}
	return audioInfo{SampleRate: rate, Channels: stream.channels, Frames: frames, trim: trim}, nil
}

type mp3Trim struct {
	start, end int64
}

func (t mp3Trim) total() int64 { return t.start + t.end }

func parseMP3Trim(frame []byte, version byte, channels, samplesPerFrame int) mp3Trim {
	sideInfo := 32
	if version == 2 {
		sideInfo = 17
		if channels == 1 {
			sideInfo = 9
		}
	} else if channels == 1 {
		sideInfo = 17
	}
	// Xing and Info use the same position even on CRC-protected frames.
	offset := 4 + sideInfo
	if len(frame) < offset+8 {
		return mp3Trim{}
	}
	switch string(frame[offset : offset+4]) {
	case "Xing", "Info":
	default:
		return mp3Trim{}
	}
	flags := binary.BigEndian.Uint32(frame[offset+4:])
	offset += 8
	for i, size := range [...]int{4, 4, 100, 4} { // Frame count, byte count, TOC, quality.
		if flags&(1<<i) != 0 {
			offset += size
		}
	}
	if len(frame) < offset+24 {
		return mp3Trim{}
	}
	switch string(frame[offset : offset+4]) {
	case "LAME", "Lavf", "Lavc":
	default:
		return mp3Trim{}
	}
	tag := frame[offset:]
	delay := int64(tag[21])<<4 | int64(tag[22]>>4)
	padding := int64(tag[22]&0x0f)<<8 | int64(tag[23])
	const decoderDelay = 529
	if padding < decoderDelay {
		return mp3Trim{}
	}
	// go-mp3 emits the header frame and moves decoder delay from the tail
	// padding to the start. These counts apply to its decoded PCM.
	return mp3Trim{start: int64(samplesPerFrame) + delay + decoderDelay, end: padding - decoderDelay}
}

func (t mp3Trim) apply(decoded io.Reader) (io.Reader, mp3Trim, error) {
	if t.start == 0 {
		return decoded, t, nil
	}
	// Confirm that the actual decode fits both trims before dropping samples.
	// The two 12-bit tag fields keep this lookahead bounded.
	minBytes := int((t.total() + 1) * StereoFrameBytes)
	pcm := bufio.NewReaderSize(decoded, minBytes)
	if _, err := pcm.Peek(minBytes); err != nil {
		if err == io.EOF {
			return pcm, mp3Trim{}, nil
		}
		return nil, mp3Trim{}, err
	}
	if _, err := pcm.Discard(int(t.start * StereoFrameBytes)); err != nil {
		return nil, mp3Trim{}, err
	}
	return mp3TrimReader{pcm: pcm, tailBytes: int(t.end * StereoFrameBytes)}, t, nil
}

type mp3TrimReader struct {
	pcm       *bufio.Reader
	tailBytes int
}

func (r mp3TrimReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	// Hold back just the trailing padding. At EOF it stays in the buffer.
	if _, err := r.pcm.Peek(r.tailBytes + 1); err != nil {
		return 0, err
	}
	return r.pcm.Read(p[:min(len(p), r.pcm.Buffered()-r.tailBytes)])
}

// mp3Frames exposes complete MPEG Layer III frames without a seek interface.
// The decoder tolerates cut-off audio at EOF and always emits stereo PCM, so
// check frame boundaries and retain the encoded channel count here.
type mp3Frames struct {
	input          *bufio.Reader
	remaining      int
	sampleRate     int
	channels       int
	expectedFrames int64
	trim           mp3Trim
}

func (s *mp3Frames) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s.remaining == 0 {
		if err := s.startFrame(); err != nil {
			return 0, err
		}
	}
	n, err := s.input.Read(p[:min(len(p), s.remaining)])
	s.remaining -= n
	return n, err
}

func (s *mp3Frames) startFrame() error {
	header, err := s.input.Peek(4)
	if err == io.EOF && len(header) > 0 {
		return fmt.Errorf("incomplete MP3 frame header")
	}
	if err != nil {
		return err
	}
	if s.channels != 0 && string(header[:3]) == "TAG" {
		if _, err := s.input.Discard(128); err != nil {
			return fmt.Errorf("incomplete ID3v1 tag")
		}
		if _, err := s.input.Peek(1); err == io.EOF {
			return io.EOF
		}
		return fmt.Errorf("unexpected bytes after the ID3v1 tag")
	}

	version, layer := (header[1]>>3)&3, (header[1]>>1)&3
	bitrateIndex, rateIndex := header[2]>>4, (header[2]>>2)&3
	if header[0] != 0xff || header[1]&0xe0 != 0xe0 || layer != 1 ||
		version == 1 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 || header[3]&3 == 2 {
		return fmt.Errorf("invalid or unsupported MPEG Layer III frame header")
	}
	if version == 0 {
		return fmt.Errorf("the MP3 decoder does not support MPEG 2.5")
	}
	rates := [...]int{44100, 48000, 32000}
	mpeg1Bitrates := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	mpeg2Bitrates := [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	rate, bitrate := rates[rateIndex], mpeg1Bitrates[bitrateIndex]
	samplesPerFrame := 1152
	if version == 2 {
		rate /= 2
		bitrate = mpeg2Bitrates[bitrateIndex]
		samplesPerFrame = 576
	}
	channels := 2
	if header[3]>>6 == 3 {
		channels = 1
	}
	if s.sampleRate != 0 && (s.sampleRate != rate || s.channels != channels) {
		return fmt.Errorf("MP3 sample rate or channel count changes between frames")
	}
	// There are eight bits per byte and the bitrate table is in kilobits/sec.
	padding := int((header[2] >> 1) & 1)
	size := samplesPerFrame*bitrate*125/rate + padding
	frame, err := s.input.Peek(size)
	if err != nil {
		if err == io.EOF {
			return fmt.Errorf("incomplete MP3 frame")
		}
		return err
	}
	if s.expectedFrames == 0 {
		s.trim = parseMP3Trim(frame, version, channels, samplesPerFrame)
	}
	s.sampleRate, s.channels = rate, channels
	s.expectedFrames += int64(samplesPerFrame)
	s.remaining = size
	return nil
}

func skipID3v2(input *bufio.Reader) error {
	prefix, _ := input.Peek(3)
	if string(prefix) != "ID3" {
		return nil
	}
	var tag [10]byte
	if _, err := io.ReadFull(input, tag[:]); err != nil {
		return fmt.Errorf("incomplete ID3v2 header")
	}
	if tag[3] < 2 || tag[3] > 4 {
		return fmt.Errorf("unsupported ID3v2 version")
	}
	var size int64
	for _, b := range tag[6:] {
		if b >= 128 {
			return fmt.Errorf("invalid ID3v2 tag size")
		}
		size = size<<7 | int64(b)
	}
	if tag[3] == 4 && tag[5]&0x10 != 0 {
		size += 10 // ID3v2.4 can declare a footer outside the tag body.
	}
	if _, err := io.CopyN(io.Discard, input, size); err != nil {
		return fmt.Errorf("incomplete ID3v2 tag")
	}
	return nil
}
