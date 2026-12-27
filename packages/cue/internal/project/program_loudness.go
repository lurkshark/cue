package project

import (
	"encoding/binary"
	"math"

	"github.com/lurkshark/cue/packages/audio"
	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type ProgramLoudness struct {
	IntegratedLUFS   *float64 `json:"integrated_lufs"`
	MaxMomentaryLUFS *float64 `json:"max_momentary_lufs"`
	MaxShortTermLUFS *float64 `json:"max_short_term_lufs"`
	RangeLU          *float64 `json:"range_lu"`
	TruePeakDBTP     *float64 `json:"true_peak_dbtp"`
}

func roundedLoudness(result audio.LoudnessResult) *ProgramLoudness {
	round := func(value *float64) *float64 {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			return nil
		}
		rounded := math.Round(*value*10)/10 + 0
		return &rounded
	}
	return &ProgramLoudness{
		IntegratedLUFS:   round(result.IntegratedLUFS),
		MaxMomentaryLUFS: round(result.MaxMomentaryLUFS),
		MaxShortTermLUFS: round(result.MaxShortTermLUFS),
		RangeLU:          round(result.RangeLU),
		TruePeakDBTP:     round(result.TruePeakDBTP),
	}
}

// The meter observes the finished stereo PCM as the master WAV is written.
// Each chapter meter starts at its own boundary, including shared overlap frames.
type programLoudnessMeter struct {
	master   audio.LoudnessMeter
	chapters []ProgramChapter
	active   map[*ProgramChapter]*audio.LoudnessMeter
	frame    int64
	block    [1024][2]float64

	partial      [media.StereoFrameBytes]byte
	partialBytes int
}

func newProgramLoudnessMeter(chapters []ProgramChapter) *programLoudnessMeter {
	return &programLoudnessMeter{chapters: chapters, active: make(map[*ProgramChapter]*audio.LoudnessMeter)}
}

func (m *programLoudnessMeter) Write(pcm []byte) (int, error) {
	size := len(pcm)
	if m.partialBytes != 0 {
		n := copy(m.partial[m.partialBytes:], pcm)
		m.partialBytes += n
		if m.partialBytes < len(m.partial) {
			return size, nil
		}
		m.addPCM(m.partial[:])
		pcm = pcm[n:]
	}
	for len(pcm) >= media.StereoFrameBytes {
		frames := min(len(pcm)/media.StereoFrameBytes, len(m.block))
		bytes := frames * media.StereoFrameBytes
		m.addPCM(pcm[:bytes])
		pcm = pcm[bytes:]
	}
	m.partialBytes = copy(m.partial[:], pcm)
	return size, nil
}

func (m *programLoudnessMeter) addPCM(pcm []byte) {
	block := m.block[:len(pcm)/media.StereoFrameBytes]
	for i := range block {
		offset := i * media.StereoFrameBytes
		left := int16(binary.LittleEndian.Uint16(pcm[offset:]))
		right := int16(binary.LittleEndian.Uint16(pcm[offset+2:]))
		block[i] = [2]float64{float64(left) / 32768, float64(right) / 32768}
	}
	m.master.Add(block)
	end := m.frame + int64(len(block))
	finished := 0
	// The timeline orders both starts and ends, and excludes triple overlaps.
	for i := range m.chapters {
		chapter := &m.chapters[i]
		if chapter.StartFrame >= end {
			break
		}
		start := max(chapter.StartFrame, m.frame)
		stop := min(chapter.EndFrame, end)
		meter := m.active[chapter]
		if start < stop {
			if meter == nil {
				meter = new(audio.LoudnessMeter)
				m.active[chapter] = meter
			}
			meter.Add(block[start-m.frame : stop-m.frame])
		}
		if chapter.EndFrame <= end {
			chapter.Loudness = &ProgramLoudness{}
			if meter != nil {
				chapter.Loudness = roundedLoudness(meter.Result())
				delete(m.active, chapter)
			}
			finished++
		}
	}
	m.chapters = m.chapters[finished:]
	m.frame = end
}

func (m *programLoudnessMeter) finish() *ProgramLoudness {
	// Empty chapters at EOF may not have touched any PCM block.
	for i := range m.chapters {
		m.chapters[i].Loudness = &ProgramLoudness{}
	}
	return roundedLoudness(m.master.Result())
}
