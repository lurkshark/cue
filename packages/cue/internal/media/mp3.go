package media

import (
	"bufio"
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
	frames, err := consume(decoder, rate, stream.channels, 2)
	if err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	if whole && frames != stream.expectedFrames {
		return audioInfo{}, fmt.Errorf("%w: MP3 decoder stopped before the end of the audio", ErrDecode)
	}
	return audioInfo{SampleRate: rate, Channels: stream.channels, Frames: frames}, nil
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
	if _, err := s.input.Peek(size); err != nil {
		if err == io.EOF {
			return fmt.Errorf("incomplete MP3 frame")
		}
		return err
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
