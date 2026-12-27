package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

const (
	LineMixRate   = 24000
	maxLineFrames = (math.MaxUint32 - (wavHeader - 8)) / 2
)

var (
	ErrEmptyLineTake = errors.New("the take has no audio")
	ErrLineTrim      = errors.New("the trims leave no source frames")
	ErrLineOverload  = errors.New("the assembled audio exceeds full scale")
)

type LineSpan struct {
	SourceDigest string `json:"source_digest"`
	SourceRate   int64  `json:"source_sample_rate"`
	SourceStart  int64  `json:"source_start_frame"`
	SourceEnd    int64  `json:"source_end_frame"`
	OutputStart  int64  `json:"output_start_frame"`
	OutputEnd    int64  `json:"output_end_frame"`
}

type LineTake struct {
	window     Window
	start, end int64
}

func ReadLineTake(path string, headMS, tailMS int64) (LineTake, error) {
	file, err := OpenAudio(path)
	if err != nil {
		return LineTake{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return LineTake{}, err
	}
	if info.Size() == 0 {
		return LineTake{}, ErrEmptyLineTake
	}
	var start int64
	window, err := ReadWindowFrom(file, path, func(rate int64) (int64, int64) {
		start = FrameAtMS(headMS, rate)
		return start, math.MaxInt64
	})
	if err != nil {
		return LineTake{}, err
	}
	if window.Frames == 0 {
		return LineTake{}, ErrEmptyLineTake
	}
	end := window.Frames - FrameAtMS(tailMS, window.SampleRate)
	if end <= start {
		return LineTake{}, ErrLineTrim
	}
	return LineTake{window, start, end}, nil
}

// LineMix keeps decoded takes and their placements for both metering and export.
type LineMix struct {
	frames int64
	parts  []lineMixPart
}

type lineMixPart struct {
	LineSpan
	window          Window
	mix             string
	gain            float64
	fadeIn, fadeOut int64
}

func (m *LineMix) Append(take LineTake, gapMS, crossfadeMS int64, gainDB float64) (LineSpan, error) {
	frames := outputFrames(take.end-take.start, take.window.SampleRate, LineMixRate)
	gap, overlap := FrameAtMS(gapMS, LineMixRate), FrameAtMS(crossfadeMS, LineMixRate)
	if overlap > 0 {
		if len(m.parts) == 0 || gap != 0 || overlap > frames {
			return LineSpan{}, errors.New("crossfade requires two adjacent lines with sufficient audio and no gap")
		}
		previous := m.parts[len(m.parts)-1]
		if overlap > previous.OutputEnd-previous.OutputStart-previous.fadeIn {
			return LineSpan{}, errors.New("crossfade exceeds the remaining audio on the previous line")
		}
	}
	if gap > maxLineFrames-m.frames || frames > maxLineFrames-(m.frames+gap-overlap) {
		return LineSpan{}, errors.New("the assembly exceeds the mono PCM16 WAV size limit")
	}
	gain := math.Pow(10, gainDB/20)
	if math.IsNaN(gain) || gain > math.MaxFloat64/65536 {
		return LineSpan{}, errors.New("gain_db is too large to measure")
	}
	start := m.frames + gap - overlap
	span := LineSpan{
		SourceDigest: take.window.Digest, SourceRate: take.window.SampleRate, SourceStart: take.start, SourceEnd: take.end,
		OutputStart: start, OutputEnd: start + frames,
	}
	mix := "mono"
	if take.window.Channels == 2 {
		mix = "average"
	}
	if overlap > 0 {
		m.parts[len(m.parts)-1].fadeOut = overlap
	}
	m.parts = append(m.parts, lineMixPart{LineSpan: span, window: take.window, mix: mix, gain: gain, fadeIn: overlap})
	m.frames = span.OutputEnd
	return span, nil
}

func (m LineMix) DurationMS() int64 { return DurationMS(m.frames, LineMixRate) }

// Render meters the floating-point mix. When writing PCM16 WAV, it stops at
// the first overload so the caller can discard the staged output.
func (m LineMix) Render(out io.Writer) (MixLevels, error) {
	var levels MixLevels
	if out != nil {
		var header [wavHeader]byte
		writeWAVHeader(header[:], m.frames*2, LineMixRate, 1)
		if _, err := out.Write(header[:]); err != nil {
			return levels, err
		}
	}
	const blockFrames = resampleBlockFrames
	var signal [blockFrames]float64
	var pcm [2 * blockFrames]byte
	first := 0
	for start := int64(0); start < m.frames; {
		for first < len(m.parts) && m.parts[first].OutputEnd <= start {
			first++
		}
		if out == nil && m.parts[first].OutputStart > start {
			start = m.parts[first].OutputStart
		}
		end := min(start+blockFrames, m.frames)
		samples := signal[:end-start]
		clear(samples)
		for i := first; i < len(m.parts) && m.parts[i].OutputStart < end; i++ {
			if err := m.parts[i].addSamples(samples, start, end); err != nil {
				return levels, err
			}
		}
		for i, sample := range samples {
			level := math.Abs(sample) / 32768
			levels.Peak = max(levels.Peak, level)
			if level > 1 {
				levels.Overloads++
				if out != nil {
					return levels, ErrLineOverload
				}
			}
			if out != nil {
				binary.LittleEndian.PutUint16(pcm[2*i:], quantizePCM16(sample))
			}
		}
		if out != nil {
			if _, err := out.Write(pcm[:2*len(samples)]); err != nil {
				return levels, err
			}
		}
		start = end
	}
	return levels, nil
}

func (p lineMixPart) addSamples(samples []float64, start, end int64) error {
	first := max(start, p.OutputStart)
	last := min(end, p.OutputEnd)
	converted, err := p.window.resample(p.SourceEnd-p.SourceStart, first-p.OutputStart, last-p.OutputStart, LineMixRate, 0, p.mix)
	if err != nil {
		return err
	}
	fadeOutStart := p.OutputEnd - p.fadeOut
	for i, sample := range converted {
		frame := first + int64(i)
		local := frame - p.OutputStart
		gain := p.gain
		if local < p.fadeIn {
			incoming, _ := overlapWeights(local, p.fadeIn)
			gain *= incoming
		} else if frame >= fadeOutStart {
			_, outgoing := overlapWeights(frame-fadeOutStart, p.fadeOut)
			gain *= outgoing
		}
		samples[frame-start] += clampPCM16(sample) * gain
	}
	return nil
}
