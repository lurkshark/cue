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
	masterBlockFrames       = 4096
	masterReadScratch       = masterBlockFrames * (16 + media.StereoFrameBytes)
	// Space for the streaming limiter's lookahead, envelopes, and work blocks.
	masterLimiterScratch = 2 << 20
)

// Each trial rereads the original PCM and writes from the start of a private
// destination. The caller keeps the destination only if a trial succeeds.
func masterLoudnessPCM(src io.ReaderAt, newOutput func() (io.Writer, error), count int64, profile MasterProfile, reserve func(int64) error, check func() error) (MasterMeasurements, error) {
	measurements := MasterMeasurements{MasterProfile: profile}
	unmeasurable := func() error {
		return sceneProblem(ErrLoudnessUnreachable, "program", "the program is too short or quiet to measure integrated loudness")
	}
	if count < media.StereoRate*400/1000 {
		return measurements, unmeasurable()
	}
	level, peak, err := measureMasterSource(src, count, reserve, check)
	if err != nil {
		return measurements, err
	}
	measurements.PrePeak = peak
	if level == nil {
		return measurements, unmeasurable()
	}

	target, ceiling := *profile.LoudnessLUFS, *profile.TruePeakDBTP
	initialGain := target - *level
	gain := initialGain
	lower := math.Inf(-1)
	upper := math.Inf(1)
	loudest := math.Inf(-1)
	for range masterLoudnessPasses {
		result, reduction, peak, err := limitMasterPCM(src, newOutput, count, gain, ceiling, reserve, check)
		if err != nil {
			return measurements, err
		}
		switch {
		case reduction > masterReductionLimit || result.PeakExceedsCeiling:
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
				return measurements, nil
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
			if math.IsInf(lower, -1) {
				// The first bisection needs a lower bound if no trial supplied
				// one. Leave room for PCM16 rounding at the source true peak.
				sourcePeak, err := measureMasterSourceTruePeak(src, count, reserve, check)
				if err != nil {
					return measurements, err
				}
				lower = min(initialGain, ceiling-sourcePeak-0.01)
			}
			gain = lower + (upper-lower)/2
		}
	}
	if math.IsInf(loudest, -1) {
		return measurements, unmeasurable()
	}
	return measurements, sceneProblem(ErrLoudnessUnreachable, "program",
		fmt.Sprintf("the loudest target within the 6 dB peak reduction limit is about %.1f LUFS at %g dBTP", min(loudest, -5), ceiling))
}

func masterMeterScratch(count int64) int64 {
	// The meter keeps three seconds of power and two gated histories at
	// 100 ms intervals. Allow for growing the histories and sorting a copy.
	return 3*media.StereoRate*8 + (count/4800+1)*64
}

func readMasterBlocks(src io.ReaderAt, count int64, check func() error, consume func([][2]float64) error) error {
	reader := io.NewSectionReader(src, 0, count*media.StereoFrameBytes)
	var pcm [masterBlockFrames * media.StereoFrameBytes]byte
	var block [masterBlockFrames][2]float64
	for remaining := count; remaining > 0; {
		if err := check(); err != nil {
			return err
		}
		frames := block[:min(remaining, masterBlockFrames)]
		data := pcm[:len(frames)*media.StereoFrameBytes]
		if _, err := io.ReadFull(reader, data); err != nil {
			return err
		}
		decodeMasterPCM(data, frames)
		if err := consume(frames); err != nil {
			return err
		}
		remaining -= int64(len(frames))
	}
	return check()
}

func measureMasterSource(src io.ReaderAt, count int64, reserve func(int64) error, check func() error) (*float64, float64, error) {
	scratch := masterReadScratch + masterMeterScratch(count)
	if err := reserve(scratch); err != nil {
		return nil, 0, err
	}
	defer reserve(-scratch)
	meter, err := audio.NewLoudnessTrialMeter(nil)
	if err != nil {
		return nil, 0, err
	}
	var peak float64
	err = readMasterBlocks(src, count, check, func(frames [][2]float64) error {
		for _, frame := range frames {
			peak = max(peak, math.Abs(frame[0]), math.Abs(frame[1]))
		}
		meter.Add(frames)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return meter.Result().IntegratedLUFS, peak, nil
}

func measureMasterSourceTruePeak(src io.ReaderAt, count int64, reserve func(int64) error, check func() error) (float64, error) {
	scratch := masterReadScratch + masterMeterScratch(count)
	if err := reserve(scratch); err != nil {
		return 0, err
	}
	defer reserve(-scratch)
	var meter audio.LoudnessMeter
	if err := readMasterBlocks(src, count, check, func(frames [][2]float64) error {
		meter.Add(frames)
		return nil
	}); err != nil {
		return 0, err
	}
	// The source already yielded an integrated loudness measurement, so it
	// has a true peak.
	return *meter.Result().TruePeakDBTP, nil
}

func limitMasterPCM(src io.ReaderAt, newOutput func() (io.Writer, error), count int64, gain, ceiling float64, reserve func(int64) error, check func() error) (audio.LoudnessTrialResult, float64, float64, error) {
	var result audio.LoudnessTrialResult
	var reduction, peak float64
	// An intersample peak that just fit before rounding can move above the
	// ceiling. In that case give the limiter extra room for encoding.
	for _, margin := range [...]float64{0, 0.005} {
		if err := check(); err != nil {
			return result, 0, 0, err
		}
		dst, err := newOutput()
		if err != nil {
			return result, 0, 0, err
		}
		result, reduction, peak, err = runMasterLimitPass(src, dst, count, gain, ceiling, margin, reserve, check)
		if err != nil || reduction > masterReductionLimit || !result.PeakExceedsCeiling {
			return result, reduction, peak, err
		}
	}
	return result, reduction, peak, nil
}

func runMasterLimitPass(src io.ReaderAt, dst io.Writer, count int64, gain, ceiling, margin float64, reserve func(int64) error, check func() error) (audio.LoudnessTrialResult, float64, float64, error) {
	var result audio.LoudnessTrialResult
	// The full-meter allowance also covers the trial meter's shorter history
	// and the second quantized block used while metering overlaps limiting.
	scratch := 2*masterReadScratch + masterLimiterScratch + masterMeterScratch(count)
	if err := reserve(scratch); err != nil {
		return result, 0, 0, err
	}
	defer reserve(-scratch)
	meter, err := audio.NewLoudnessTrialMeter(&ceiling)
	if err != nil {
		return result, 0, 0, err
	}
	reduction, peak, err := writeLimitedMasterPCM(src, dst, count, gain, ceiling-margin, meter, check)
	if err != nil {
		return result, 0, 0, err
	}
	if err := check(); err != nil {
		return result, 0, 0, err
	}
	if reduction <= masterReductionLimit {
		result = meter.Result()
	}
	return result, reduction, peak, nil
}

func writeLimitedMasterPCM(src io.ReaderAt, dst io.Writer, count int64, gain, ceiling float64, meter *audio.LoudnessTrialMeter, check func() error) (float64, float64, error) {
	blocks := make(chan [][2]float64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for block := range blocks {
			meter.Add(block)
		}
	}()
	defer func() {
		close(blocks)
		<-done
	}()

	var pcm [masterBlockFrames * media.StereoFrameBytes]byte
	var quantized [2][masterBlockFrames][2]float64
	next := 0
	var peak float64
	limiter, err := audio.NewTruePeakLimiter(gain, ceiling, func(frames [][2]float64) error {
		for len(frames) != 0 {
			if err := check(); err != nil {
				return err
			}
			block := frames[:min(len(frames), masterBlockFrames)]
			data := pcm[:len(block)*media.StereoFrameBytes]
			samples := quantized[next][:len(block)]
			for i, frame := range block {
				for channel, sample := range frame {
					rounded := math.Round(sample * 32768)
					encoded := int16(min(max(rounded, -32768), 32767))
					binary.LittleEndian.PutUint16(data[i*media.StereoFrameBytes+channel*2:], uint16(encoded))
					level := float64(encoded) / 32768
					samples[i][channel] = level
					peak = max(peak, math.Abs(level))
				}
			}
			n, err := dst.Write(data)
			if err != nil {
				return err
			}
			if n != len(data) {
				return io.ErrShortWrite
			}
			// With an unbuffered send, the meter has finished the previous
			// block before we can reuse its buffer on the next iteration.
			blocks <- samples
			next = 1 - next
			frames = frames[len(block):]
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if err := readMasterBlocks(src, count, check, limiter.Add); err != nil {
		return 0, 0, err
	}
	reduction, err := limiter.Finish()
	if err != nil {
		return 0, 0, err
	}
	return reduction, peak, nil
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

func roundedLoudness(result audio.LoudnessResult, truePeakCeiling *float64) *ProgramLoudness {
	round := func(value *float64) *float64 {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			return nil
		}
		rounded := roundMasterLoudness(*value)
		return &rounded
	}
	truePeak := round(result.TruePeakDBTP)
	// Rounding to tenths can put a compliant peak above a fractional ceiling.
	if truePeakCeiling != nil && truePeak != nil &&
		*result.TruePeakDBTP <= *truePeakCeiling && *truePeak > *truePeakCeiling {
		truePeak = result.TruePeakDBTP
	}
	return &ProgramLoudness{
		IntegratedLUFS:   round(result.IntegratedLUFS),
		MaxMomentaryLUFS: round(result.MaxMomentaryLUFS),
		MaxShortTermLUFS: round(result.MaxShortTermLUFS),
		RangeLU:          round(result.RangeLU),
		TruePeakDBTP:     truePeak,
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

	truePeakCeiling *float64
	partial         [media.StereoFrameBytes]byte
	partialBytes    int
}

func newProgramLoudnessMeter(chapters []ProgramChapter, truePeakCeiling *float64) *programLoudnessMeter {
	return &programLoudnessMeter{
		chapters:        chapters,
		active:          make(map[*ProgramChapter]*audio.LoudnessMeter),
		truePeakCeiling: truePeakCeiling,
	}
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
			selected := block[start-m.frame : stop-m.frame]
			meter.Add(selected)
			for _, sample := range selected {
				chapter.Peak = max(chapter.Peak, math.Abs(sample[0]), math.Abs(sample[1]))
			}
		}
		if chapter.EndFrame <= end {
			chapter.Loudness = &ProgramLoudness{}
			if meter != nil {
				chapter.Loudness = roundedLoudness(meter.Result(), m.truePeakCeiling)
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
	return roundedLoudness(m.master.Result(), m.truePeakCeiling)
}
