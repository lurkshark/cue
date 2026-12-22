package entry

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

type waveInfo struct {
	Rate     int64  `json:"sample_rate_hz"`
	Channels int64  `json:"channels"`
	Frames   int64  `json:"frames"`
	Duration int64  `json:"duration_ms"`
	Digest   string `json:"sha256"`
	offset   int64
}

func probe(path string) (*waveInfo, *diagnostic) {
	f, problem := openAudio(path)
	if problem != nil {
		return nil, problem
	}
	defer f.Close()
	return inspect(f)
}

// Hash the entire input in one pass, including padding and any bytes
// outside the RIFF container. Never allocate from a declared chunk size.
func inspect(input io.Reader) (*waveInfo, *diagnostic) {
	invalid := &diagnostic{"INVALID_AUDIO", "Supply an intact mono or stereo signed 16-bit PCM WAV file."}
	hash := sha256.New()
	stream := io.TeeReader(input, hash)
	var header [12]byte
	if _, err := io.ReadFull(stream, header[:]); err != nil || string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return nil, invalid
	}
	le := binary.LittleEndian
	body := &io.LimitedReader{R: stream, N: int64(le.Uint32(header[4:])) - 4}
	var info waveInfo
	dataSize := int64(-1)
	var chunk [8]byte
	for body.N > 0 {
		if _, err := io.ReadFull(body, chunk[:]); err != nil {
			return nil, invalid
		}
		size := int64(le.Uint32(chunk[4:]))
		skip := size + size%2
		if skip > body.N {
			return nil, invalid
		}
		switch string(chunk[:4]) {
		case "fmt ":
			var format [16]byte
			if info.Rate != 0 || size < 16 {
				return nil, invalid
			}
			if _, err := io.ReadFull(body, format[:]); err != nil {
				return nil, invalid
			}
			skip -= 16
			info.Channels = int64(le.Uint16(format[2:]))
			info.Rate = int64(le.Uint32(format[4:]))
			if le.Uint16(format[:]) != 1 || le.Uint16(format[14:]) != 16 ||
				info.Channels < 1 || info.Channels > 2 || info.Rate == 0 ||
				int64(le.Uint16(format[12:])) != info.Channels*2 {
				return nil, invalid
			}
		case "data":
			if dataSize >= 0 {
				return nil, invalid
			}
			dataSize = size
			info.offset = int64(le.Uint32(header[4:])) + 8 - body.N
		}
		if _, err := io.CopyN(io.Discard, body, skip); err != nil {
			return nil, invalid
		}
	}
	if info.Rate == 0 || dataSize < 0 || dataSize%(2*info.Channels) != 0 {
		return nil, invalid
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return nil, invalid
	}
	info.Frames = dataSize / (info.Channels * 2)
	info.Duration = (info.Frames*1000 + info.Rate - 1) / info.Rate
	info.Digest = hex.EncodeToString(hash.Sum(nil))
	return &info, nil
}

func openAudio(path string) (*os.File, *diagnostic) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &diagnostic{"AUDIO_NOT_FOUND", "Check the recording path relative to the current folder."}
	}
	if err != nil {
		return nil, &diagnostic{"AUDIO_UNREADABLE", "Check read access to the recording."}
	}
	return f, nil
}
