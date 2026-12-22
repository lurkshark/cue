package media

import (
	"cmp"
	"errors"
	"io"
	"slices"
)

var ErrReelSourceChanged = errors.New("the audio changed while building the reel")

// ReadReelWindows decodes the target once, retaining only the requested
// ranges. Overlapping excerpts share the PCM retained for their union.
func ReadReelWindows(source io.Reader, label string, expected ProbeResult, ranges []ReelRange) ([]Window, error) {
	type selection struct {
		ReelRange
		index int
	}
	ordered := make([]selection, len(ranges))
	for i, span := range ranges {
		if span.StartFrame < 0 || span.StartFrame >= span.EndFrame || span.EndFrame > expected.Frames {
			return nil, ErrAnalysisRange
		}
		ordered[i] = selection{span, i}
	}
	slices.SortFunc(ordered, func(a, b selection) int { return cmp.Compare(a.StartFrame, b.StartFrame) })
	windows := make([]Window, len(ranges))
	info, _, err := readAudio(source, label, func(input io.Reader, rate int64, channels, pcmChannels int) (int64, error) {
		if rate != expected.SampleRate || channels != expected.Channels {
			return 0, ErrReelSourceChanged
		}
		frameSize := int64(2 * pcmChannels)
		var position int64
		for lo := 0; lo < len(ordered); {
			start, end := ordered[lo].StartFrame, ordered[lo].EndFrame
			hi := lo + 1
			for hi < len(ordered) && ordered[hi].StartFrame <= end {
				end = max(end, ordered[hi].EndFrame)
				hi++
			}
			if _, err := io.CopyN(io.Discard, input, (start-position)*frameSize); err != nil {
				return 0, ErrReelSourceChanged
			}
			pcm := make([]byte, (end-start)*frameSize)
			if _, err := io.ReadFull(input, pcm); err != nil {
				return 0, ErrReelSourceChanged
			}
			for _, s := range ordered[lo:hi] {
				windows[s.index] = Window{pcm: pcm[(s.StartFrame-start)*frameSize : (s.EndFrame-start)*frameSize], pcmChannels: pcmChannels}
			}
			lo, position = hi, end
		}
		remaining, err := io.Copy(io.Discard, input)
		if err != nil {
			return 0, err
		}
		if remaining%frameSize != 0 {
			return 0, ErrPartialFrame
		}
		return position + remaining/frameSize, nil
	})
	if err != nil {
		return nil, err
	}
	if info.Digest != expected.Digest || info.Frames != expected.Frames {
		return nil, ErrReelSourceChanged
	}
	for i := range windows {
		windows[i].audioInfo = info
	}
	return windows, nil
}
