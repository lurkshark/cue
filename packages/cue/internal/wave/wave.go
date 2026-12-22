// Package wave reads and excerpts mono and stereo 16-bit PCM RIFF files.
package wave

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"strings"
)

var ErrInvalid = errors.New("invalid or unsupported PCM WAV")

// Info describes a whole recording. Only a fresh inspection locates its PCM data.
type Info struct {
	Rate     int64  `json:"sample_rate_hz"`
	Channels int64  `json:"channels"`
	Frames   int64  `json:"frames"`
	Duration int64  `json:"duration_ms"`
	Digest   string `json:"sha256"`
	offset   int64
}

// Valid reports whether stored metadata is consistent with a 16-bit PCM file.
func (w Info) Valid() bool {
	if (w.Channels != 1 && w.Channels != 2) || w.Rate <= 0 || w.Rate > 0xffffffff/(2*w.Channels) ||
		w.Frames < 0 || w.Frames > 0xffffffff/(2*w.Channels) || w.Duration != (w.Frames*1000+w.Rate-1)/w.Rate {
		return false
	}
	if len(w.Digest) != sha256.Size*2 || strings.ToLower(w.Digest) != w.Digest {
		return false
	}
	_, err := hex.DecodeString(w.Digest)
	return err == nil
}

// Inspect hashes the whole file including any bytes outside the RIFF
// container. It never allocates from a declared chunk size.
func Inspect(input io.Reader) (*Info, error) {
	hash := sha256.New()
	stream := io.TeeReader(input, hash)
	info, err := readRIFF(stream)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return nil, err
	}
	info.Digest = hex.EncodeToString(hash.Sum(nil))
	return info, nil
}

func readRIFF(stream io.Reader) (*Info, error) {
	var header [12]byte
	if _, err := io.ReadFull(stream, header[:]); err != nil {
		return nil, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return nil, ErrInvalid
	}
	le := binary.LittleEndian
	body := &io.LimitedReader{R: stream, N: int64(le.Uint32(header[4:])) - 4}
	var info Info
	dataSize := int64(-1)
	var chunk [8]byte
	for body.N > 0 {
		if _, err := io.ReadFull(body, chunk[:]); err != nil {
			return nil, err
		}
		size := int64(le.Uint32(chunk[4:]))
		skip := size + size%2
		if skip > body.N {
			return nil, ErrInvalid
		}
		switch string(chunk[:4]) {
		case "fmt ":
			var format [16]byte
			if info.Rate != 0 || size < 16 {
				return nil, ErrInvalid
			}
			if _, err := io.ReadFull(body, format[:]); err != nil {
				return nil, err
			}
			skip -= 16
			info.Channels = int64(le.Uint16(format[2:]))
			info.Rate = int64(le.Uint32(format[4:]))
			if le.Uint16(format[:]) != 1 || le.Uint16(format[14:]) != 16 ||
				info.Channels < 1 || info.Channels > 2 || info.Rate == 0 ||
				int64(le.Uint16(format[12:])) != info.Channels*2 ||
				int64(le.Uint32(format[8:])) != info.Rate*info.Channels*2 {
				return nil, ErrInvalid
			}
		case "data":
			if info.Rate == 0 || dataSize >= 0 {
				return nil, ErrInvalid
			}
			dataSize = size
			info.offset = int64(le.Uint32(header[4:])) + 8 - body.N
		}
		if _, err := io.CopyN(io.Discard, body, skip); err != nil {
			return nil, err
		}
	}
	if info.Rate == 0 || dataSize < 0 || dataSize%(2*info.Channels) != 0 {
		return nil, ErrInvalid
	}

	info.Frames = dataSize / (info.Channels * 2)
	info.Duration = (info.Frames*1000 + info.Rate - 1) / info.Rate
	return &info, nil
}

// WriteExcerpt copies [start,end) without resampling or decoding. Use the
// same input passed to Inspect, since ancillary chunks affect byte offsets.
func (w Info) WriteExcerpt(input io.ReaderAt, output io.Writer, start, end int64) error {
	if w.offset == 0 || start < 0 || start >= end || end > w.Frames {
		return ErrInvalid
	}
	width := w.Channels * 2
	size := (end - start) * width
	if _, err := output.Write(header(w.Rate, w.Channels, end-start)); err != nil {
		return err
	}
	_, err := io.CopyN(output, io.NewSectionReader(input, w.offset+start*width, size), size)
	return err
}

func header(rate, channels, frames int64) []byte {
	width := channels * 2
	size := frames * width
	header := []byte("RIFF....WAVEfmt ....................data....")
	le := binary.LittleEndian
	le.PutUint32(header[4:], uint32(36+size))
	le.PutUint32(header[16:], 16)
	le.PutUint16(header[20:], 1)
	le.PutUint16(header[22:], uint16(channels))
	le.PutUint32(header[24:], uint32(rate))
	le.PutUint32(header[28:], uint32(rate*width))
	le.PutUint16(header[32:], uint16(width))
	le.PutUint16(header[34:], 16)
	le.PutUint32(header[40:], uint32(size))

	return header
}
