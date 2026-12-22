package media

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrUnsupported  = errors.New("expected mono or stereo PCM16 WAV or MP3")
	ErrTruncatedPCM = errors.New("WAV ended before its declared data was complete")
	ErrPartialFrame = errors.New("PCM data ends with an incomplete frame")
	ErrDecode       = errors.New("cannot decode audio")
)

type ProbeResult struct {
	SampleRate int64  `json:"sample_rate"`
	Channels   int    `json:"channels"`
	DurationMS int64  `json:"duration_ms"`
	Digest     string `json:"digest"`
	pcmMeasurement
}

func Probe(path string) (ProbeResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ProbeResult{}, err
	}
	if !info.Mode().IsRegular() {
		return ProbeResult{}, fmt.Errorf("expected a regular audio file at %q", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return ProbeResult{}, err
	}
	defer file.Close()

	digest := sha256.New()
	input := bufio.NewReader(io.TeeReader(file, digest))
	signature, err := input.Peek(12)
	if err != nil && err != io.EOF {
		return ProbeResult{}, err
	}
	var result ProbeResult
	switch {
	case bytes.HasPrefix(signature, []byte("RIFF")):
		result, err = probeWAV(input)
	case bytes.HasPrefix(signature, []byte("ID3")),
		len(signature) >= 2 && signature[0] == 0xff && signature[1]&0xe0 == 0xe0,
		strings.EqualFold(filepath.Ext(path), ".mp3"):
		result, err = probeMP3(input)
	default:
		err = ErrUnsupported
	}
	if err != nil {
		return ProbeResult{}, fmt.Errorf("%q: %w", path, err)
	}

	// The digest covers the entire file, including bytes outside the RIFF form.
	if _, err := io.Copy(io.Discard, input); err != nil {
		return ProbeResult{}, err
	}
	seconds, remainder := result.Frames/result.SampleRate, result.Frames%result.SampleRate
	result.DurationMS = seconds*1000 + (remainder*1000+result.SampleRate-1)/result.SampleRate
	result.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return result, nil
}

type pcmMeasurement struct {
	Frames        int64   `json:"frames"`
	Peak          float64 `json:"peak"`
	DownmixedPeak float64 `json:"downmixed_peak"`
}

func measurePCM(input io.Reader, channels int) (pcmMeasurement, error) {
	const fullScale = 32768
	var buf [32 * 1024]byte
	var frames int64
	var peak, mixedPeak int32
	frameSize := 2 * channels
	for {
		n, err := io.ReadFull(input, buf[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return pcmMeasurement{}, err
		}
		if n%frameSize != 0 {
			return pcmMeasurement{}, ErrPartialFrame
		}
		for frame := buf[:n]; len(frame) > 0; frame = frame[frameSize:] {
			left := int32(int16(binary.LittleEndian.Uint16(frame)))
			sum := left
			peak = max(peak, left, -left)
			if channels == 2 {
				right := int32(int16(binary.LittleEndian.Uint16(frame[2:])))
				peak = max(peak, right, -right)
				sum += right
			}
			mixedPeak = max(mixedPeak, sum, -sum)
		}
		frames += int64(n / frameSize)
		if err != nil {
			return pcmMeasurement{frames, float64(peak) / fullScale, float64(mixedPeak) / float64(fullScale*channels)}, nil
		}
	}
}
