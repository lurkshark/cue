package playback

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
)

const wavHeaderBytes = 44

func (s *mediaSource) inspectWAV(source io.ReaderAt) error {
	var header [12]byte
	if _, err := source.ReadAt(header[:], 0); err != nil {
		return readError(err, ErrTruncated)
	}
	if string(header[8:]) != "WAVE" {
		return ErrUnsupported
	}
	end := int64(binary.LittleEndian.Uint32(header[4:])) + 8
	if end > s.size {
		return ErrTruncated
	}
	var dataSeen bool
	for pos := int64(len(header)); pos < end; {
		var chunk [8]byte
		if end-pos < int64(len(chunk)) {
			return fmt.Errorf("%w: incomplete RIFF chunk header", ErrTruncated)
		}
		if _, err := source.ReadAt(chunk[:], pos); err != nil {
			return readError(err, ErrTruncated)
		}
		pos += int64(len(chunk))
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		padding := size % 2
		if size+padding > end-pos {
			return fmt.Errorf("%w: chunk %q extends beyond the RIFF form", ErrTruncated, chunk[:4])
		}
		switch string(chunk[:4]) {
		case "fmt ":
			if s.channels != 0 {
				return fmt.Errorf("%w: duplicate WAV format chunk", ErrDecode)
			}
			format := &io.LimitedReader{R: io.NewSectionReader(source, pos, size), N: size}
			rate, channels, err := wavFormat(format)
			if err != nil {
				return err
			}
			s.clock.rate, s.channels = rate, channels
		case "data":
			if s.channels == 0 || dataSeen {
				return fmt.Errorf("%w: expected one WAV data chunk after the format", ErrDecode)
			}
			width := int64(s.channels * 2)
			if size%width != 0 {
				return ErrPartialFrame
			}
			s.wavData, s.clock.frames, dataSeen = pos, size/width, true
		}
		pos += size + padding
	}
	if !dataSeen {
		return fmt.Errorf("%w: missing WAV data chunk", ErrDecode)
	}
	return nil
}
func wavFormat(chunk *io.LimitedReader) (int64, int, error) {
	const pcm, extensible = 1, 0xfffe
	var format [16]byte
	if chunk.N < int64(len(format)) {
		return 0, 0, fmt.Errorf("%w: incomplete WAV format chunk", ErrDecode)
	}
	if _, err := io.ReadFull(chunk, format[:]); err != nil {
		return 0, 0, readError(err, ErrTruncated)
	}
	encoding := binary.LittleEndian.Uint16(format[:])
	channels := int(binary.LittleEndian.Uint16(format[2:]))
	rate := int64(binary.LittleEndian.Uint32(format[4:]))
	align := int(binary.LittleEndian.Uint16(format[12:]))
	bits := binary.LittleEndian.Uint16(format[14:])
	if (encoding != pcm && encoding != extensible) || (channels != 1 && channels != 2) || bits != 16 {
		return 0, 0, ErrUnsupported
	}
	if rate == 0 || align != 2*channels {
		return 0, 0, fmt.Errorf("%w: invalid WAV sample rate or frame alignment", ErrDecode)
	}
	if encoding == extensible {
		var extension [24]byte
		if chunk.N < int64(len(extension)) {
			return 0, 0, fmt.Errorf("%w: incomplete extensible WAV format chunk", ErrDecode)
		}
		if _, err := io.ReadFull(chunk, extension[:]); err != nil {
			return 0, 0, readError(err, ErrTruncated)
		}
		const pcmSubtype = "\x01\x00\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
		size := int64(binary.LittleEndian.Uint16(extension[:]))
		if size < 22 || size-22 > chunk.N {
			return 0, 0, fmt.Errorf("%w: invalid WAV format extension size", ErrDecode)
		}
		if binary.LittleEndian.Uint16(extension[2:]) != 16 || string(extension[8:]) != pcmSubtype {
			return 0, 0, ErrUnsupported
		}
	}
	return rate, channels, nil
}

func makeWAVHeader(frames int64, rate, channels int) ([wavHeaderBytes]byte, error) {
	const riffOverhead = wavHeaderBytes - 8
	var wav [wavHeaderBytes]byte
	width := 2 * channels
	if frames < 0 || frames > (math.MaxUint32-riffOverhead)/int64(width) {
		return wav, fmt.Errorf("output exceeds the PCM16 WAV size limit")
	}
	dataSize := uint32(frames * int64(width))
	copy(wav[:], "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00")
	binary.LittleEndian.PutUint32(wav[4:], riffOverhead+dataSize)
	binary.LittleEndian.PutUint16(wav[22:], uint16(channels))
	binary.LittleEndian.PutUint32(wav[24:], uint32(rate))
	binary.LittleEndian.PutUint32(wav[28:], uint32(rate*width))
	binary.LittleEndian.PutUint16(wav[32:], uint16(width))
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], dataSize)
	return wav, nil
}

func writeBytes(output io.Writer, data []byte) error {
	n, err := output.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
