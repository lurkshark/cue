package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
)

const (
	CompactRate = 16000
	StereoRate  = 48000
	wavHeader   = 44
)

type Window struct {
	audioInfo
	pcm         []byte
	pcmChannels int
}

// ReadWindow retains only the selected PCM and validates and hashes the entire
// input in the same pass. The selection may be clipped by EOF.
func ReadWindow(path string, bounds func(rate int64) (start, end int64)) (Window, error) {
	file, err := OpenAudio(path)
	if err != nil {
		return Window{}, err
	}
	defer file.Close()
	return ReadWindowFrom(file, path, bounds)
}

func ReadWindowFrom(source io.Reader, label string, bounds func(rate int64) (start, end int64)) (Window, error) {
	return ReadWindowFromChecked(source, label, bounds, nil)
}

func ReadWindowFromChecked(source io.Reader, label string, bounds func(rate int64) (start, end int64), check func() error) (Window, error) {
	if check != nil {
		source = checkedReader{source, check}
	}
	var window Window
	info, _, err := readAudio(source, label, func(input io.Reader, rate int64, _, pcmChannels int) (int64, error) {
		start, end := bounds(rate)
		frameSize := int64(2 * pcmChannels)
		var selected bytes.Buffer
		before, err := io.Copy(io.Discard, io.LimitReader(input, min(start, math.MaxInt64/frameSize)*frameSize))
		if err != nil {
			return 0, err
		}
		if before/frameSize == start {
			if _, err := io.Copy(&selected, io.LimitReader(input, min(end-start, math.MaxInt64/frameSize)*frameSize)); err != nil {
				return 0, err
			}
		}
		after, err := io.Copy(io.Discard, input)
		if err != nil {
			return 0, err
		}
		length := before + int64(selected.Len()) + after
		if length%frameSize != 0 {
			return 0, ErrPartialFrame
		}
		window.pcm, window.pcmChannels = selected.Bytes(), pcmChannels
		return length / frameSize, nil
	})
	window.audioInfo = info
	return window, err
}

func DurationMS(frames, rate int64) int64 {
	return frames/rate*1000 + (frames%rate*1000+rate-1)/rate
}

func FloorMS(frames, rate int64) int64 {
	return frames/rate*1000 + frames%rate*1000/rate
}

// FrameAtMS returns the first frame at or after a millisecond boundary.
func FrameAtMS(ms, rate int64) int64 {
	seconds, fraction := ms/1000, (ms%1000*rate+999)/1000
	if seconds > (math.MaxInt64-fraction)/rate {
		return math.MaxInt64
	}
	return seconds*rate + fraction
}

func (w Window) MixMethod(frames int64) string {
	if w.Channels == 1 {
		return "mono"
	}
	var leftPeak, rightPeak int
	for i := int64(0); i < frames; i++ {
		left, right := w.sample(i, 0), w.sample(i, 1)
		if sum := left + right; sum < -1 || sum > 1 {
			return "average"
		}
		leftPeak = max(leftPeak, left, -left)
		rightPeak = max(rightPeak, right, -right)
	}
	switch {
	case rightPeak > leftPeak:
		return "right"
	case leftPeak > 0:
		return "left"
	default:
		return "average"
	}
}

func (w Window) WAVSize(frames int64, rate, channels int) int {
	return wavHeader + 2*channels*w.OutputFrames(frames, rate)
}

func (w Window) OutputFrames(frames int64, rate int) int {
	return int(outputFrames(frames, w.SampleRate, int64(rate)))
}

func outputFrames(frames, sourceRate, rate int64) int64 {
	return (frames*rate + sourceRate - 1) / sourceRate
}

func (w Window) WAV(frames int64, rate, channels int, mix string) []byte {
	return w.WAVRange(frames, 0, w.OutputFrames(frames, rate), rate, channels, mix)
}

// WAVRange uses output frame indices relative to this window's original
// resampling origin, including when the selected range ends before the window.
func (w Window) WAVRange(frames int64, start, end, rate, channels int, mix string) []byte {
	wav := make([]byte, wavHeader, wavHeader+(end-start)*2*channels)
	writeWAVHeader(wav, int64(end-start)*int64(2*channels), rate, channels)
	return w.appendPCM(wav, frames, start, end, rate, channels, mix)
}

func writeWAVHeader(wav []byte, dataSize int64, rate, channels int) {
	copy(wav, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00")
	binary.LittleEndian.PutUint32(wav[4:], uint32(wavHeader-8+dataSize))
	binary.LittleEndian.PutUint16(wav[22:], uint16(channels))
	binary.LittleEndian.PutUint32(wav[24:], uint32(rate))
	binary.LittleEndian.PutUint32(wav[28:], uint32(rate*2*channels))
	binary.LittleEndian.PutUint16(wav[32:], uint16(2*channels))
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(dataSize))
}

func (w Window) appendPCM(dst []byte, frames int64, start, end, rate, channels int, mix string) []byte {
	if int64(rate) == w.SampleRate && channels == w.pcmChannels && (mix == "" || mix == "mono") {
		return append(dst, w.pcm[start*2*channels:end*2*channels]...)
	}
	for i := start; i < end; i++ {
		for channel := range channels {
			sample := w.resample(int64(i), frames, int64(rate), channel, mix)
			pcm := int16(math.Round(sample))
			dst = binary.LittleEndian.AppendUint16(dst, uint16(pcm))
		}
	}
	return dst
}

func (w Window) sample(frame int64, channel int) int {
	offset := 2 * (frame*int64(w.pcmChannels) + int64(channel))
	return int(int16(binary.LittleEndian.Uint16(w.pcm[offset:])))
}

func (w Window) mixedSample(frame int64, channel int, mix string) float64 {
	switch mix {
	case "average":
		return float64(w.sample(frame, 0)+w.sample(frame, 1)) / 2
	case "right":
		return float64(w.sample(frame, 1))
	default:
		return float64(w.sample(frame, min(channel, w.Channels-1)))
	}
}

func (w Window) resample(index, frames, rate int64, channel int, mix string) float64 {
	// Use integer time units of 1/rate source frames, including at the tail.
	start := index * w.SampleRate
	frame, fraction := start/rate, start%rate
	if w.SampleRate <= rate {
		left := w.mixedSample(frame, channel, mix)
		right := w.mixedSample(min(frame+1, frames-1), channel, mix)
		return left + (right-left)*float64(fraction)/float64(rate)
	}
	// Average the source over each output sample period before decimating.
	end := min(start+w.SampleRate, frames*rate)
	var sum float64
	for pos := start; pos < end; {
		next := min((pos/rate+1)*rate, end)
		sum += float64(next-pos) * w.mixedSample(pos/rate, channel, mix)
		pos = next
	}
	return sum / float64(end-start)
}

func WriteWAV(path string, wav []byte) error {
	parent, name := filepath.Split(path)
	if parent == "" {
		parent = "."
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	file, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(wav)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}
