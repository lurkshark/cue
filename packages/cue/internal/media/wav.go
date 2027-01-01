package media

import (
	"encoding/binary"
	"fmt"
	"io"
)

// StereoWAVHeader describes canonical working-rate PCM16 without its payload.
func StereoWAVHeader(frames int64) ([wavHeader]byte, error) {
	var header [wavHeader]byte
	if frames < 0 || frames > MaxStereoWAVFrames {
		return header, ErrWAVTooLarge
	}
	writeWAVHeader(header[:], frames*StereoFrameBytes, StereoRate, 2)
	return header, nil
}

// WriteStereoWAV writes a canonical header and exactly frames of PCM16.
func WriteStereoWAV(w io.Writer, frames int64, pcm io.Reader) error {
	header, err := StereoWAVHeader(frames)
	if err != nil {
		return err
	}
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err = io.CopyN(w, pcm, frames*StereoFrameBytes)
	return err
}

func readWAV(input io.Reader, consume consumePCM) (audioInfo, error) {
	return readWAVChunks(input, func(chunk *io.LimitedReader, rate int64, channels int) (int64, error) {
		frames, err := consume(chunk, rate, channels, channels)
		if chunk.N != 0 && (err == nil || err == ErrPartialFrame) {
			return 0, ErrTruncatedPCM
		}
		return frames, err
	}, func(size int64) error {
		_, err := io.CopyN(io.Discard, input, size)
		return err
	})
}

// readWAVChunks checks the RIFF structure. The caller can consume or seek past
// a chunk body and must check that skipped bytes exist.
func readWAVChunks(input io.Reader, data func(*io.LimitedReader, int64, int) (int64, error), skip func(int64) error) (audioInfo, error) {
	var header [12]byte
	if _, err := io.ReadFull(input, header[:]); err != nil {
		return audioInfo{}, wavReadError(err)
	}
	if string(header[8:]) != "WAVE" {
		return audioInfo{}, ErrUnsupported
	}
	remaining := int64(binary.LittleEndian.Uint32(header[4:])) - 4
	var result audioInfo
	var dataSeen bool
	for remaining > 0 {
		var chunkHeader [8]byte
		if remaining < int64(len(chunkHeader)) {
			return audioInfo{}, fmt.Errorf("%w: invalid RIFF chunk header size", ErrDecode)
		}
		if _, err := io.ReadFull(input, chunkHeader[:]); err != nil {
			return audioInfo{}, wavReadError(err)
		}
		size := int64(binary.LittleEndian.Uint32(chunkHeader[4:]))
		padding := size % 2
		remaining -= int64(len(chunkHeader)) + size + padding
		if remaining < 0 {
			return audioInfo{}, fmt.Errorf("%w: chunk %q extends beyond the RIFF form", ErrTruncatedPCM, chunkHeader[:4])
		}

		chunk := &io.LimitedReader{R: input, N: size}
		switch string(chunkHeader[:4]) {
		case "fmt ":
			if result.Channels != 0 {
				return audioInfo{}, fmt.Errorf("%w: duplicate WAV format chunk", ErrDecode)
			}
			rate, channels, err := wavFormat(chunk)
			if err != nil {
				return audioInfo{}, err
			}
			result.SampleRate, result.Channels = rate, channels
		case "data":
			if result.Channels == 0 || dataSeen {
				return audioInfo{}, fmt.Errorf("%w: expected a WAV format chunk followed by one data chunk", ErrDecode)
			}
			frames, err := data(chunk, result.SampleRate, result.Channels)
			if err != nil {
				return audioInfo{}, err
			}
			result.Frames, dataSeen = frames, true
		}
		if err := skip(chunk.N + padding); err != nil {
			return audioInfo{}, wavReadError(err)
		}
	}
	if !dataSeen {
		return audioInfo{}, fmt.Errorf("%w: missing WAV data chunk", ErrDecode)
	}
	return result, nil
}

func wavFormat(chunk *io.LimitedReader) (int64, int, error) {
	const pcm, extensible = 1, 0xfffe
	var format [16]byte
	if chunk.N < int64(len(format)) {
		return 0, 0, fmt.Errorf("%w: incomplete WAV format chunk", ErrDecode)
	}
	if _, err := io.ReadFull(chunk, format[:]); err != nil {
		return 0, 0, wavReadError(err)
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
			return 0, 0, wavReadError(err)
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

func wavReadError(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return ErrTruncatedPCM
	}
	return err
}
