package project

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/lurkshark/cue/packages/audio"
	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	masterLoudnessTolerance = 0.5
	masterReductionLimit    = 6
	masterLoudnessPasses    = 16
)

func masterLoudnessPCM(src io.Reader, count int64, profile MasterProfile, reserve func(int64) error, check func() error) ([]byte, MasterMeasurements, error) {
	measurements := MasterMeasurements{MasterProfile: profile}
	unmeasurable := func() error {
		return sceneProblem(ErrLoudnessUnreachable, "program", "the program is too short or quiet to measure integrated loudness")
	}
	if count < media.StereoRate*400/1000 {
		return nil, measurements, unmeasurable()
	}
	// Account for the input and the limiter's output and envelopes, plus the
	// meter histories. Each pass uses the same PCM buffer for measurement.
	scratch := 64*count + 2*(3*media.StereoRate*8+count/4800*32)
	if err := reserve(scratch); err != nil {
		return nil, measurements, err
	}
	defer reserve(-scratch)
	input := make([][2]float64, count)
	var meter audio.LoudnessMeter
	var block [4096 * media.StereoFrameBytes]byte
	for start := 0; start < len(input); {
		if err := check(); err != nil {
			return nil, measurements, err
		}
		end := min(start+len(block)/media.StereoFrameBytes, len(input))
		pcm := block[:(end-start)*media.StereoFrameBytes]
		if _, err := io.ReadFull(src, pcm); err != nil {
			return nil, measurements, err
		}
		frames := input[start:end]
		decodeMasterPCM(pcm, frames)
		for _, frame := range frames {
			measurements.PrePeak = max(measurements.PrePeak, math.Abs(frame[0]), math.Abs(frame[1]))
		}
		meter.Add(frames)
		start = end
	}
	source := meter.Result()
	if source.IntegratedLUFS == nil {
		return nil, measurements, unmeasurable()
	}
	pcmBytes := count * media.StereoFrameBytes
	if err := reserve(pcmBytes); err != nil {
		return nil, measurements, err
	}
	pcm := make([]byte, pcmBytes)
	keepPCM := false
	defer func() {
		if !keepPCM {
			reserve(-pcmBytes)
		}
	}()

	target, ceiling := *profile.LoudnessLUFS, *profile.TruePeakDBTP
	gain := target - *source.IntegratedLUFS
	// Gain below this starting bound leaves room for PCM16 rounding. Once
	// a pass overshoots either the target or the reduction budget, bisect.
	lower := min(gain, ceiling-*source.TruePeakDBTP-0.01)
	upper := math.Inf(1)
	loudest := math.Inf(-1)
	for range masterLoudnessPasses {
		result, reduction, peak, err := limitMasterPCM(input, pcm, gain, ceiling, check)
		if err != nil {
			return nil, measurements, err
		}
		switch {
		case reduction > masterReductionLimit || result.TruePeakDBTP != nil && *result.TruePeakDBTP > ceiling:
			upper = gain
		case result.IntegratedLUFS == nil:
			lower = gain
		default:
			level := *result.IntegratedLUFS
			loudest = max(loudest, level)
			if math.Abs(level-target) <= masterLoudnessTolerance &&
				math.Abs(roundMasterLoudness(level)-target) <= masterLoudnessTolerance+1e-12 {
				measurements.GainDB = gain + 0
				measurements.MaxReductionDB = &reduction
				measurements.PostPeak = peak
				keepPCM = true
				return pcm, measurements, nil
			}
			if level < target {
				lower = gain
				if math.IsInf(upper, 1) {
					gain += target - level
					continue
				}
			} else {
				upper = gain
			}
		}
		if math.IsInf(upper, 1) {
			gain += 1
		} else {
			gain = lower + (upper-lower)/2
		}
	}
	if math.IsInf(loudest, -1) {
		return nil, measurements, unmeasurable()
	}
	return nil, measurements, sceneProblem(ErrLoudnessUnreachable, "program",
		fmt.Sprintf("the loudest target within the 6 dB peak reduction limit is about %.1f LUFS at %g dBTP", min(loudest, -5), ceiling))
}

func limitMasterPCM(input [][2]float64, pcm []byte, gain, ceiling float64, check func() error) (audio.LoudnessResult, float64, float64, error) {
	var result audio.LoudnessResult
	var reduction, peak float64
	// An intersample peak that just fit before rounding can move above the
	// ceiling. In that case give the limiter extra room for encoding.
	for _, margin := range [...]float64{0, 0.005} {
		if err := check(); err != nil {
			return result, 0, 0, err
		}
		frames, maxReduction, err := audio.LimitTruePeak(gain, ceiling-margin, input)
		if err != nil {
			return result, 0, 0, err
		}
		if err := check(); err != nil {
			return result, 0, 0, err
		}
		if maxReduction > masterReductionLimit {
			return result, maxReduction, 0, nil
		}
		var meter audio.LoudnessMeter
		reduction, peak = maxReduction, 0
		for start := 0; start < len(frames); {
			if err := check(); err != nil {
				return result, 0, 0, err
			}
			end := min(start+4096, len(frames))
			for i := start; i < end; i++ {
				for channel, sample := range frames[i] {
					quantized := math.Round(sample * 32768)
					encoded := int16(min(max(quantized, -32768), 32767))
					binary.LittleEndian.PutUint16(pcm[i*media.StereoFrameBytes+channel*2:], uint16(encoded))
					frames[i][channel] = float64(encoded) / 32768
					peak = max(peak, math.Abs(frames[i][channel]))
				}
			}
			meter.Add(frames[start:end])
			start = end
		}
		result = meter.Result()
		if result.TruePeakDBTP == nil || *result.TruePeakDBTP <= ceiling {
			break
		}
	}
	return result, reduction, peak, nil
}

func decodeMasterPCM(pcm []byte, block [][2]float64) {
	for i := range block {
		offset := i * media.StereoFrameBytes
		left := int16(binary.LittleEndian.Uint16(pcm[offset:]))
		right := int16(binary.LittleEndian.Uint16(pcm[offset+2:]))
		block[i] = [2]float64{float64(left) / 32768, float64(right) / 32768}
	}
}

type ProgramLoudness struct {
	IntegratedLUFS   *float64 `json:"integrated_lufs"`
	MaxMomentaryLUFS *float64 `json:"max_momentary_lufs"`
	MaxShortTermLUFS *float64 `json:"max_short_term_lufs"`
	RangeLU          *float64 `json:"range_lu"`
	TruePeakDBTP     *float64 `json:"true_peak_dbtp"`
}

func roundMasterLoudness(value float64) float64 {
	return math.Round(value*10)/10 + 0
}

func roundedLoudness(result audio.LoudnessResult) *ProgramLoudness {
	round := func(value *float64) *float64 {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			return nil
		}
		rounded := roundMasterLoudness(*value)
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
	decodeMasterPCM(pcm, block)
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

func (m *programLoudnessMeter) finish(ceiling *float64) *ProgramLoudness {
	// Empty chapters at EOF may not have touched any PCM block.
	for i := range m.chapters {
		m.chapters[i].Loudness = &ProgramLoudness{}
	}
	result := m.master.Result()
	report := roundedLoudness(result)
	if ceiling != nil && report.TruePeakDBTP != nil && *report.TruePeakDBTP > *ceiling {
		// Rounding to tenths can put a compliant peak above a fractional ceiling.
		report.TruePeakDBTP = result.TruePeakDBTP
	}
	return report
}
