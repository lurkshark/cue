package media

import (
	"encoding/binary"
	"io"
	"math"
	"sort"
)

const ReelGapMS = 180

// Reel keeps each excerpt's resampling origin fixed across page and export boundaries.
type Reel struct {
	Rate, Channels int
	Frames         int
	clips          []reelClip
}

type reelClip struct {
	window Window
	frames int64
	mix    string
	gain   float64
	start  int
	end    int
}

type ReelSlice struct {
	Clip       int
	Start, End int // Absolute output frames.
}

func (r *Reel) Append(window Window, frames int64) {
	start := r.Frames
	if len(r.clips) != 0 {
		start += ReelGapMS * r.Rate / 1000
	}
	end := start + window.OutputFrames(frames, r.Rate)
	clip := reelClip{window: window, frames: frames, start: start, end: end}
	if r.Channels == 1 {
		clip.mix = window.MixMethod(frames)
	}
	r.clips = append(r.clips, clip)
	r.Frames = end
}

func (r Reel) Slices(start, end int) []ReelSlice {
	var slices []ReelSlice
	first := r.clipAtOrAfter(start)
	for i := first; i < len(r.clips) && r.clips[i].start < end; i++ {
		clip := r.clips[i]
		from, to := max(start, clip.start), min(end, clip.end)
		if from < to {
			slices = append(slices, ReelSlice{i, from, to})
		}
	}
	return slices
}

func (r Reel) NextClipFrame(frame int) int {
	index := r.clipAtOrAfter(frame)
	if index == len(r.clips) {
		return r.Frames
	}
	return max(frame, r.clips[index].start)
}

func (r Reel) clipAtOrAfter(frame int) int {
	return sort.Search(len(r.clips), func(i int) bool { return r.clips[i].end > frame })
}

func (r Reel) SourceOffsets(span ReelSlice) (start, end int64) {
	clip := r.clips[span.Clip]
	boundary := func(frame int) int64 {
		offset := int64(frame-clip.start) * clip.window.SampleRate
		return min(clip.frames, (offset+int64(r.Rate)-1)/int64(r.Rate))
	}
	return boundary(span.Start), boundary(span.End)
}

func (r Reel) WAVSize(frames int) int {
	return wavHeader + frames*2*r.Channels
}

func (r Reel) ClipWAV(span ReelSlice) ([]byte, error) {
	clip := r.clips[span.Clip]
	wav, err := clip.window.WAVRange(clip.frames, span.Start-clip.start, span.End-clip.start, r.Rate, r.Channels, clip.mix)
	if err != nil {
		return nil, err
	}
	scalePreviewPCM(wav[wavHeader:], clip.gain)
	return wav, nil
}

func (r Reel) WAV(start, end int) ([]byte, error) {
	wav := make([]byte, wavHeader, r.WAVSize(end-start))
	writeWAVHeader(wav, int64(end-start)*int64(2*r.Channels), r.Rate, r.Channels)
	return r.appendPCM(wav, start, end)
}

func (r Reel) appendPCM(dst []byte, start, end int) ([]byte, error) {
	bytesPerFrame := 2 * r.Channels
	for _, span := range r.Slices(start, end) {
		dst = append(dst, make([]byte, (span.Start-start)*bytesPerFrame)...)
		clip := r.clips[span.Clip]
		offset := len(dst)
		var err error
		dst, err = clip.window.appendPCM(dst, clip.frames, span.Start-clip.start, span.End-clip.start, r.Rate, r.Channels, clip.mix)
		if err != nil {
			return nil, err
		}
		scalePreviewPCM(dst[offset:], clip.gain)
		start = span.End
	}
	return append(dst, make([]byte, (end-start)*bytesPerFrame)...), nil
}

func (r Reel) WriteWAV(out io.Writer) error {
	const blockFrames = 16384
	dataSize := int64(r.Frames) * int64(2*r.Channels)
	if dataSize > math.MaxUint32-(wavHeader-8) {
		return ErrWAVTooLarge
	}
	var header [wavHeader]byte
	writeWAVHeader(header[:], dataSize, r.Rate, r.Channels)
	if _, err := out.Write(header[:]); err != nil {
		return err
	}
	pcm := make([]byte, 0, blockFrames*2*r.Channels)
	for start := 0; start < r.Frames; start += blockFrames {
		var err error
		pcm, err = r.appendPCM(pcm[:0], start, min(start+blockFrames, r.Frames))
		if err != nil {
			return err
		}
		if _, err := out.Write(pcm); err != nil {
			return err
		}
	}
	return nil
}

type PreviewLevels struct {
	GainDB     float64  `json:"gain_db"`
	HeadroomDB *float64 `json:"headroom_db"`
}

// MatchGain peak-matches the full compact excerpt to -6 dBFS.
func (r Reel) MatchGain(index int) (float64, error) {
	peak, err := r.clipPeak(r.clips[index], func() error { return nil })
	if err != nil {
		return 0, err
	}
	gain, _ := matchedGain(peak)
	return gain, nil
}

func (r Reel) clipPeak(clip reelClip, check func() error) (int, error) {
	const blockFrames = 16384
	pcm := make([]byte, 0, min(blockFrames, clip.end-clip.start)*2*r.Channels)
	peak := 0
	for start := 0; start < clip.end-clip.start; start += blockFrames {
		if err := check(); err != nil {
			return 0, err
		}
		end := min(start+blockFrames, clip.end-clip.start)
		var err error
		pcm, err = clip.window.appendPCM(pcm[:0], clip.frames, start, end, r.Rate, r.Channels, clip.mix)
		if err != nil {
			return 0, err
		}
		peak = max(peak, pcmPeak(pcm))
	}
	return peak, nil
}

func matchedGain(peak int) (float64, *PreviewLevels) {
	levels := &PreviewLevels{}
	if peak == 0 {
		return 1, levels
	}
	gain := 32768 * math.Pow(10, -6.0/20) / float64(peak)
	levels.GainDB = 20 * math.Log10(gain)
	headroom := 20 * math.Log10(32768/math.Round(float64(peak)*gain))
	levels.HeadroomDB = &headroom
	return gain, levels
}

// ApplyPreviewGain changes only a newly rendered WAV and measures its sample peak.
func ApplyPreviewGain(wav []byte, gain float64) *PreviewLevels {
	pcm := wav[wavHeader:]
	scalePreviewPCM(pcm, gain)
	levels := &PreviewLevels{GainDB: 20 * math.Log10(gain)}
	if peak := pcmPeak(pcm); peak != 0 {
		headroom := 20 * math.Log10(32768/float64(peak))
		levels.HeadroomDB = &headroom
	}
	return levels
}

func scalePreviewPCM(pcm []byte, gain float64) {
	if gain == 0 || gain == 1 {
		return
	}
	for offset := 0; offset < len(pcm); offset += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm[offset:]))
		scaled := int16(math.Round(float64(sample) * gain))
		binary.LittleEndian.PutUint16(pcm[offset:], uint16(scaled))
	}
}

func pcmPeak(pcm []byte) int {
	peak := 0
	for offset := 0; offset < len(pcm); offset += 2 {
		sample := int(int16(binary.LittleEndian.Uint16(pcm[offset:])))
		peak = max(peak, sample, -sample)
	}
	return peak
}

// WindowAtMS converts a validated half-open time range to a nonempty source window.
func (w audioInfo) WindowAtMS(startMS, endMS int64) (start, end int64, valid bool) {
	start = FrameAtMS(startMS, w.SampleRate)
	end = min(w.Frames, FrameAtMS(endMS, w.SampleRate))
	return start, end, startMS >= 0 && endMS <= w.DurationMS && start < end
}
