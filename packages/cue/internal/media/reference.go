package media

import (
	"errors"
	"io"
	"math"
	"slices"
)

var (
	ErrSilentAudio = errors.New("audio has no nonzero samples")
	ErrWAVTooLarge = errors.New("the converted take exceeds the PCM16 WAV size limit")
)

func ReadWholeTake(path string) (Window, error) {
	return ReadWindow(path, func(int64) (int64, int64) {
		return 0, math.MaxInt64 / 4
	})
}

// WriteStereoTake preserves the whole source clock, including its final
// fractional millisecond. The output uses the same resampler as stereo playback.
func (w Window) WriteStereoTake(out io.Writer) error {
	return w.WriteStereoSelection(out, w.Frames)
}

// WriteStereoSelection converts the frames retained in this window, starting
// at the window's first sample.
func (w Window) WriteStereoSelection(out io.Writer, frames int64) error {
	if !slices.ContainsFunc(w.pcm, nonzeroByte) {
		return ErrSilentAudio
	}
	const channels = 2
	const maxFrames = (math.MaxUint32 - (wavHeader - 8)) / (2 * channels)
	if frames > maxFrames*w.SampleRate/StereoRate {
		return ErrWAVTooLarge
	}
	total := w.OutputFrames(frames, StereoRate)
	var header [wavHeader]byte
	writeWAVHeader(header[:], int64(total)*2*channels, StereoRate, channels)
	if _, err := out.Write(header[:]); err != nil {
		return err
	}
	pcm := make([]byte, 0, resampleBlockFrames*2*channels)
	var signal bool
	for start := 0; start < total; start += resampleBlockFrames {
		end := min(start+resampleBlockFrames, total)
		var err error
		pcm, err = w.appendPCM(pcm[:0], frames, start, end, StereoRate, channels, "")
		if err != nil {
			return err
		}
		signal = signal || slices.ContainsFunc(pcm, nonzeroByte)
		if _, err := out.Write(pcm); err != nil {
			return err
		}
	}
	if !signal {
		return ErrSilentAudio
	}
	return nil
}

func nonzeroByte(b byte) bool { return b != 0 }
