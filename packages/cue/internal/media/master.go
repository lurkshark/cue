package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

var (
	ErrMasterOverload = errors.New("master gain exceeds the PCM16 range")
	ErrMasterCeiling  = errors.New("master exceeds the sample peak ceiling")
)

// MasterStereoPCM measures and scales the assembled PCM in bounded blocks.
// The caller keeps the output private until the entire stream is validated.
func MasterStereoPCM(src io.Reader, dst io.Writer, frames int64, gain, ceiling float64, check func() error) (float64, float64, error) {
	const fullScale = 32768
	var block [32 << 10]byte
	var pre, scaledPeak, post float64
	for remaining := frames * StereoFrameBytes; remaining > 0; {
		if err := check(); err != nil {
			return 0, 0, err
		}
		pcm := block[:min(remaining, int64(len(block)))]
		if _, err := io.ReadFull(src, pcm); err != nil {
			return 0, 0, err
		}
		for offset := 0; offset < len(pcm); offset += 2 {
			input := float64(pcm16(pcm[offset:]))
			scaled := input * gain
			rounded := math.Round(scaled)
			if math.IsNaN(scaled) || math.Abs(scaled) > fullScale || rounded > fullScale-1 {
				return 0, 0, ErrMasterOverload
			}
			pre = max(pre, math.Abs(input))
			scaledPeak = max(scaledPeak, math.Abs(scaled))
			post = max(post, math.Abs(rounded))
			if dst != nil {
				binary.LittleEndian.PutUint16(pcm[offset:], uint16(int16(rounded)))
			}
		}
		if dst != nil {
			if _, err := dst.Write(pcm); err != nil {
				return 0, 0, err
			}
		}
		remaining -= int64(len(pcm))
	}
	if max(scaledPeak, post)/fullScale > ceiling {
		return 0, 0, ErrMasterCeiling
	}
	return pre / fullScale, post / fullScale, nil
}

// Master applies delivery gain to an immutable working value.
func (a Audio) Master(gain, ceiling float64, reserve func(int64) error, check func() error) (Audio, error) {
	var pcm bytes.Buffer
	var dst io.Writer
	if gain != 1 {
		if err := reserve(int64(len(a.pcm))); err != nil {
			return Audio{}, err
		}
		pcm.Grow(len(a.pcm))
		dst = &pcm
	}
	if _, _, err := MasterStereoPCM(bytes.NewReader(a.pcm), dst, a.Frames(), gain, ceiling, check); err != nil {
		return Audio{}, err
	}
	if dst != nil {
		return a.WithMasterPCM(pcm.Bytes(), check)
	}
	return a.withMasterDigest(check)
}

func (a Audio) PCMReader() io.ReaderAt {
	return bytes.NewReader(a.pcm)
}

// WithMasterPCM takes ownership of the freshly mastered samples on the same clock.
func (a Audio) WithMasterPCM(pcm []byte, check func() error) (Audio, error) {
	a.pcm = pcm
	return a.withMasterDigest(check)
}

func (a Audio) withMasterDigest(check func() error) (Audio, error) {
	digest, err := a.WAVDigest(check)
	if err != nil {
		return Audio{}, err
	}
	a.source.Digest = digest
	return a, nil
}
