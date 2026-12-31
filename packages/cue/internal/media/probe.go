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
	audioInfo
	Format          string  `json:"-"`
	Peak            float64 `json:"peak"`
	DownmixedPeak   float64 `json:"downmixed_peak"`
	StartTrimFrames *int64  `json:"start_trim_frames"`
	EndTrimFrames   *int64  `json:"end_trim_frames"`
}

type audioInfo struct {
	SampleRate int64  `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Frames     int64  `json:"frames"`
	DurationMS int64  `json:"duration_ms"`
	Digest     string `json:"digest"`
	trim       mp3Trim
}

func Probe(path string) (ProbeResult, error) {
	file, err := OpenAudio(path)
	if err != nil {
		return ProbeResult{}, err
	}
	defer file.Close()
	return Inspect(file, path)
}

func Inspect(source io.Reader, label string) (ProbeResult, error) {
	return InspectChecked(source, label, nil)
}

// InspectEnding locates terminal quiet during the same decode that verifies the original.
func InspectEnding(source io.Reader, label string, check func() error) (ProbeResult, QuietEnding, error) {
	var meter endingMeter
	facts, err := inspect(source, label, check, &meter)
	if err != nil {
		return ProbeResult{}, QuietEnding{}, err
	}
	return facts, meter.terminalQuiet(), nil
}

func inspect(source io.Reader, label string, check func() error, ending *endingMeter) (ProbeResult, error) {
	if check != nil {
		source = checkedReader{source, check}
	}
	var result ProbeResult
	info, format, err := readAudio(source, label, func(input io.Reader, rate int64, _, pcmChannels int) (int64, error) {
		if ending != nil {
			ending.hop = int64(envelopeFrames(rate))
			ending.bridge = FrameAtMS(endingBridgeMS, rate)
		}
		measurement, err := measurePCM(input, pcmChannels, ending)
		result.Peak, result.DownmixedPeak = measurement.Peak, measurement.DownmixedPeak
		return measurement.Frames, err
	})
	if err != nil {
		return ProbeResult{}, err
	}
	result.audioInfo = info
	result.Format = format
	if info.trim.start != 0 {
		result.StartTrimFrames = &info.trim.start
		result.EndTrimFrames = &info.trim.end
	}
	return result, nil
}

// InspectChecked checks the caller's limit between reads while probing audio.
func InspectChecked(source io.Reader, label string, check func() error) (ProbeResult, error) {
	return inspect(source, label, check, nil)
}

// The MP3 decoder emits stereo PCM even when the source has one channel.
type consumePCM func(input io.Reader, rate int64, channels, pcmChannels int) (frames int64, err error)

func OpenAudio(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular audio file at %q", path)
	}
	return os.Open(path)
}

func Digest(source io.Reader) (string, error) {
	digest := sha256.New()
	if _, err := io.Copy(digest, source); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func DigestChecked(source io.Reader, check func() error) (string, error) {
	return Digest(checkedReader{source, check})
}

func readAudio(source io.Reader, label string, consume consumePCM) (audioInfo, string, error) {
	digest := sha256.New()
	input := bufio.NewReader(io.TeeReader(source, digest))
	signature, err := input.Peek(12)
	if err != nil && err != io.EOF {
		return audioInfo{}, "", err
	}
	var result audioInfo
	var format string
	switch {
	case bytes.HasPrefix(signature, []byte("RIFF")):
		format = "wav"
		result, err = readWAV(input, consume)
	case isMP3(signature, label):
		format = "mp3"
		result, err = readMP3(input, consume)
	default:
		err = ErrUnsupported
	}
	if err != nil {
		return audioInfo{}, "", fmt.Errorf("%q: %w", label, err)
	}

	// The digest covers the entire file, including bytes outside the RIFF form.
	if _, err := io.Copy(io.Discard, input); err != nil {
		return audioInfo{}, "", err
	}
	result.DurationMS = DurationMS(result.Frames, result.SampleRate)
	result.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return result, format, nil
}

func isMP3(signature []byte, label string) bool {
	return bytes.HasPrefix(signature, []byte("ID3")) ||
		len(signature) >= 2 && signature[0] == 0xff && signature[1]&0xe0 == 0xe0 ||
		strings.EqualFold(filepath.Ext(label), ".mp3")
}

type pcmMeasurement struct {
	Frames        int64
	Peak          float64
	DownmixedPeak float64
}

func measurePCM(input io.Reader, channels int, ending *endingMeter) (pcmMeasurement, error) {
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
			var right int32
			peak = max(peak, left, -left)
			if channels == 2 {
				right = int32(int16(binary.LittleEndian.Uint16(frame[2:])))
				peak = max(peak, right, -right)
			}
			if ending != nil {
				ending.add(left, right)
			}
			sum := left + right
			mixedPeak = max(mixedPeak, sum, -sum)
		}
		frames += int64(n / frameSize)
		if err != nil {
			return pcmMeasurement{frames, float64(peak) / pcmFullScale, float64(mixedPeak) / float64(pcmFullScale*channels)}, nil
		}
	}
}
