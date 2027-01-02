package playback

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/lurkshark/cue/packages/audio"
)

const (
	masterTolerance      = 0.5
	masterReductionLimit = 6
	masterPasses         = 16
	masterBlockFrames    = 4096
	masterPeakMargin     = 0.005
)

type Measurements struct {
	FrameInterval
	IntegratedLUFS *float64
	TruePeakDBTP   *float64
	SamplePeak     float64
}

type WorkOptions struct {
	// Deprecated: set ReadOptions.Context. This fallback supports existing
	// keyed literals in callers migrating to the shared read options.
	Context context.Context
	ReadOptions
	Progress func(completedFrames, totalFrames int64)
}

var ErrUnmeasurable = errors.New("integrated loudness cannot be measured")

type UnreachableLoudnessError struct {
	LoudestLUFS float64
}

func (e *UnreachableLoudnessError) Error() string {
	return fmt.Sprintf("loudest target within the peak reduction limit is %.1f LUFS", e.LoudestLUFS)
}

func Master(value Value, targetLUFS, ceilingDBTP float64, options WorkOptions) (Value, Measurements, error) {
	options = options.withReadContext()
	if !value.valid() {
		return Value{}, Measurements{}, invalidValue("value")
	}
	if err := checkNumber("target loudness (LUFS)", targetLUFS, -40, -5); err != nil {
		return Value{}, Measurements{}, err
	}
	if err := checkNumber("true peak ceiling (dBTP)", ceilingDBTP, -9, 0); err != nil {
		return Value{}, Measurements{}, err
	}
	if err := options.check(); err != nil {
		return Value{}, Measurements{}, err
	}
	if value.frames < workingRate*400/1000 {
		return Value{}, Measurements{}, ErrUnmeasurable
	}
	selection := FrameInterval{0, value.frames}
	session, err := prepareMeasurement(value, []FrameInterval{selection}, options)
	if err != nil {
		return Value{}, Measurements{}, err
	}
	defer session.close()
	report, err := measurePCM(value.openPreview(session, selection.frameRange()), selection, options)
	if err != nil {
		return Value{}, Measurements{}, err
	}
	if report.IntegratedLUFS == nil {
		return Value{}, Measurements{}, ErrUnmeasurable
	}
	worker := masterWork{value: value, session: session, selection: selection, options: options}
	defer worker.closeSpool()
	return worker.finish(targetLUFS, ceilingDBTP, report)
}

func Measure(value Value, intervals []FrameInterval, options WorkOptions) ([]Measurements, error) {
	options = options.withReadContext()
	if err := options.check(); err != nil {
		return nil, err
	}
	if !value.valid() {
		return nil, invalidValue("value")
	}
	if len(intervals) == 0 {
		intervals = []FrameInterval{{0, value.frames}}
	} else {
		for _, interval := range intervals {
			if err := options.check(); err != nil {
				return nil, err
			}
			if _, err := selectInterval(value, &interval); err != nil {
				return nil, err
			}
		}
	}
	session, err := prepareMeasurement(value, intervals, options)
	if err != nil {
		return nil, err
	}
	defer session.close()
	reports := make([]Measurements, len(intervals))
	for i, interval := range intervals {
		reports[i], err = measurePCM(value.openPreview(session, interval.frameRange()), interval, options)
		if err != nil {
			return nil, err
		}
	}
	return reports, nil
}

func (o WorkOptions) withReadContext() WorkOptions {
	if o.ReadOptions.Context == nil {
		o.ReadOptions.Context = o.Context
	}
	return o
}

func prepareMeasurement(value Value, intervals []FrameInterval, options WorkOptions) (*readSession, error) {
	session := newReadSession(options.ReadOptions)
	var longest int64
	for _, interval := range intervals {
		longest = max(longest, interval.End-interval.Start)
		if err := options.check(); err != nil {
			session.close()
			return nil, err
		}
		if err := session.plan(value, interval.frameRange()); err != nil {
			session.close()
			return nil, err
		}
	}
	// The audio meter keeps power windows sampled every 100 ms. Allow
	// for both histories, their growth and the sort copy in its report.
	const loudnessHop = workingRate / 10
	session.extra = int64(len(intervals))*128 + (longest/loudnessHop)*64
	if err := session.checkMemory(0); err != nil {
		session.close()
		return nil, err
	}
	if err := session.prepare(1); err != nil {
		session.close()
		return nil, err
	}
	return session, nil
}

type finishedMeter struct {
	audio.LoudnessMeter
	peaks peakMeter
}

func (m *finishedMeter) add(pcm []Frame, block [][2]float64) {
	m.peaks.add(pcm)
	m.Add(block)
}

func (m *finishedMeter) report(interval FrameInterval) Measurements {
	levels := m.Result()
	return Measurements{
		FrameInterval: interval, IntegratedLUFS: levels.IntegratedLUFS,
		TruePeakDBTP: levels.TruePeakDBTP,
		SamplePeak:   float64(max(m.peaks.left, m.peaks.right)) / pcmFullScale,
	}
}

func measurePCM(input frameReader, selected FrameInterval, options WorkOptions) (Measurements, error) {
	var meter finishedMeter
	err := readWorkBlocks(input, selected.End-selected.Start, options, func(pcm []Frame, block [][2]float64) error {
		meter.add(pcm, block)
		return nil
	})
	if err != nil {
		return Measurements{}, err
	}
	report := meter.report(selected)
	return report, options.check()
}

func readWorkBlocks(input frameReader, length int64, options WorkOptions, consume func([]Frame, [][2]float64) error) error {
	var pcm [masterBlockFrames]Frame
	var block [masterBlockFrames][2]float64
	const progressStep = 60 * workingRate
	nextProgress := int64(progressStep)
	for done := int64(0); done < length; {
		if err := options.check(); err != nil {
			return err
		}
		count := min(int64(len(pcm)), length-done, nextProgress-done)
		frames, levels := pcm[:count], block[:count]
		if err := input.readFrames(frames); err != nil {
			return err
		}
		pcmLevels(frames, levels)
		if err := consume(frames, levels); err != nil {
			return err
		}
		done += count
		if done == nextProgress || done == length {
			if options.Progress != nil {
				options.Progress(done, length)
			}
			nextProgress = done + min(progressStep, length-done)
		}
	}
	return options.check()
}

func pcmLevels(pcm []Frame, levels [][2]float64) {
	for i, frame := range pcm {
		levels[i] = [2]float64{float64(frame[0]) / pcmFullScale, float64(frame[1]) / pcmFullScale}
	}
}

type masterWork struct {
	value     Value
	session   *readSession
	selection FrameInterval
	options   WorkOptions
	spool     *masterSpool
}

func (w *masterWork) finish(target, ceiling float64, source Measurements) (Value, Measurements, error) {
	sourcePeak := *source.TruePeakDBTP
	initialGain := target - *source.IntegratedLUFS
	gain := initialGain
	lower, upper := math.Inf(-1), math.Inf(1)
	loudest := math.Inf(-1)
	for range masterPasses {
		// The first pass has already reserved normalization scans, if any.
		if err := w.options.reserve(w.session.cost - w.session.peakCost); err != nil {
			return Value{}, Measurements{}, err
		}
		limiting := gain+sourcePeak > ceiling-masterPeakMargin
		result, reduction, err := w.trial(gain, ceiling, limiting)
		if err != nil {
			return Value{}, Measurements{}, err
		}
		switch {
		case reduction > masterReductionLimit || result.TruePeakDBTP != nil && *result.TruePeakDBTP > ceiling:
			upper = gain
		case result.IntegratedLUFS == nil:
			lower = gain
		default:
			level := *result.IntegratedLUFS
			loudest = max(loudest, level)
			if math.Abs(level-target) <= masterTolerance {
				recipe := recipeFor("master")
				recipe.input(w.value)
				recipe.number(target + 0)
				recipe.number(ceiling + 0)
				shape := &masterShape{dryShape: dryShape{w.value}, gain: math.Pow(10, gain/20)}
				if limiting {
					shape.spool = w.spool
					w.spool = nil
				}
				return recipe.value(shape, w.value.frames), result, nil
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
			gain++
		} else {
			if math.IsInf(lower, -1) {
				lower = min(initialGain, ceiling-sourcePeak-2*masterPeakMargin)
			}
			gain = lower + (upper-lower)/2
		}
	}
	if math.IsInf(loudest, -1) {
		return Value{}, Measurements{}, ErrUnmeasurable
	}
	return Value{}, Measurements{}, &UnreachableLoudnessError{LoudestLUFS: min(loudest, -5)}
}

func (w *masterWork) trial(gain, ceiling float64, limiting bool) (Measurements, float64, error) {
	if err := w.options.check(); err != nil {
		return Measurements{}, 0, err
	}
	selected := w.selection.frameRange()
	input := w.value.openPreview(w.session, selected)
	if !limiting {
		result, err := measurePCM(&gainFrames{input, math.Pow(10, gain/20)}, w.selection, w.options)
		return result, 0, err
	}
	return w.limit(input, gain, ceiling)
}

func (w *masterWork) limit(input frameReader, gain, ceiling float64) (Measurements, float64, error) {
	if err := w.rewindSpool(); err != nil {
		return Measurements{}, 0, err
	}
	var meter finishedMeter
	var pcm [masterBlockFrames]Frame
	var quantized [masterBlockFrames][2]float64
	var data [4 * masterBlockFrames]byte
	limiter, err := audio.NewTruePeakLimiter(gain, ceiling-masterPeakMargin, func(block [][2]float64) error {
		if err := w.options.check(); err != nil {
			return err
		}
		frames := pcm[:len(block)]
		for i, frame := range block {
			frames[i] = Frame{quantizePCM16(frame[0] * pcmFullScale), quantizePCM16(frame[1] * pcmFullScale)}
		}
		levels := quantized[:len(block)]
		pcmLevels(frames, levels)
		meter.add(frames, levels)
		return w.spool.write(frames, data[:4*len(frames)])
	})
	if err != nil {
		return Measurements{}, 0, err
	}
	err = readWorkBlocks(input, w.value.frames, w.options, func(_ []Frame, levels [][2]float64) error {
		return limiter.Add(levels)
	})
	if err != nil {
		return Measurements{}, 0, err
	}
	reduction, err := limiter.Finish()
	if err != nil {
		return Measurements{}, 0, err
	}
	return meter.report(w.selection), reduction, w.options.check()
}
