package playback

import "math"

const (
	envelopeFrames    = workingRate / 100
	quietThreshold    = 0.00316227766 // -50 dBFS RMS.
	attackThreshold   = 0.01          // -40 dBFS RMS.
	minAttackRiseDB   = 12
	attackGroupFrames = 6 * envelopeFrames
	pcmFullScale      = 32768
)

type Analysis struct {
	FrameInterval
	Peaks
	RMS        float64
	QuietSpans []FrameInterval
	Tones      []Tone
	Attacks    []Attack
	Events     []FrameInterval
	Endings    []FrameInterval
}

type Tone struct {
	FrameInterval
	FrequencyHz   float64
	Concentration float64
}

type Attack struct {
	Frame  int64
	RiseDB float64
}

func selectInterval(value Value, interval *FrameInterval) (FrameInterval, error) {
	if !value.valid() {
		return FrameInterval{}, invalidValue("value")
	}
	if interval == nil {
		return FrameInterval{0, value.frames}, nil
	}
	if err := checkInteger("start", interval.Start, 0, value.frames); err != nil {
		return FrameInterval{}, err
	}
	return *interval, checkInteger("end", interval.End, interval.Start, value.frames)
}

func (interval FrameInterval) frameRange() frameRange {
	return frameRange{interval.Start, interval.End}
}

func Analyze(value Value, interval *FrameInterval, options ReadOptions) (Analysis, error) {
	selection, err := selectInterval(value, interval)
	if err != nil {
		return Analysis{}, err
	}
	session, err := value.prepareRead(selection.frameRange(), options, 1)
	if err != nil {
		return Analysis{}, err
	}
	defer session.close()
	input := value.openPreview(session, selection.frameRange())
	return analyzeSignal(input, selection, session)
}

func analyzeSignal(input frameReader, selection FrameInterval, session *readSession) (Analysis, error) {
	result := Analysis{FrameInterval: selection, Peaks: Peaks{Channels: make([]float64, 2)}}
	var history [3]float64
	var sumSquares float64
	var peaks peakMeter
	var block [envelopeFrames]Frame
	tones := newToneAnalyzer(4 * envelopeFrames)
	for first := selection.Start; first < selection.End; {
		frames := block[:min(envelopeFrames, selection.End-first)]
		if err := input.readFrames(frames); err != nil {
			return Analysis{}, err
		}
		peaks.add(frames)
		var energy [2]float64
		for i, frame := range frames {
			left, right := float64(frame[0])/pcmFullScale, float64(frame[1])/pcmFullScale
			energy[0] += left * left
			energy[1] += right * right
			mono := (left + right) / 2
			sumSquares += mono * mono
			tones.samples[0][tones.count+i] = left
			tones.samples[1][tones.count+i] = right
		}
		last := first + int64(len(frames))
		level := math.Sqrt(max(energy[0], energy[1]) / float64(len(frames)))
		result.describeEnvelope(first, last, level, max(history[0], history[1], history[2]))
		history = [3]float64{level, history[0], history[1]}
		tones.count += len(frames)
		tones.energy[0] += energy[0]
		tones.energy[1] += energy[1]
		if tones.count == len(tones.samples[0]) || last == selection.End {
			tones.measureBlock(&result, last-int64(tones.count), last)
		}
		// Allow for growth and the event, run and ending spans derived
		// from the quiet spans after the audio has been consumed.
		session.extra = int64(cap(result.Attacks))*32 + int64(cap(result.Tones))*64 + int64(cap(result.QuietSpans))*128
		if err := session.checkMemory(0); err != nil {
			return Analysis{}, err
		}
		first = last
	}
	tones.finish(&result)
	result.Channels[0] = float64(peaks.left) / pcmFullScale
	result.Channels[1] = float64(peaks.right) / pcmFullScale
	result.Mono = float64(peaks.sum) / (2 * pcmFullScale)
	if length := selection.End - selection.Start; length > 0 {
		result.RMS = math.Sqrt(sumSquares / float64(length))
	}
	var err error
	result.Events, err = activitySpans(result.QuietSpans, selection, 3*envelopeFrames, session.options)
	if err != nil {
		return Analysis{}, err
	}
	result.Endings, err = endingSpans(result.QuietSpans, selection, session.options)
	if err != nil {
		return Analysis{}, err
	}
	return result, nil
}

func (a *Analysis) describeEnvelope(start, end int64, level, baseline float64) {
	if level < quietThreshold {
		if n := len(a.QuietSpans); n > 0 && a.QuietSpans[n-1].End == start {
			a.QuietSpans[n-1].End = end
		} else {
			a.QuietSpans = append(a.QuietSpans, FrameInterval{start, end})
		}
	}
	if level < attackThreshold || start == a.Start {
		return
	}
	if n := len(a.Attacks); n > 0 && start-a.Attacks[n-1].Frame < attackGroupFrames {
		return
	}
	rise := 20 * math.Log10(level/max(baseline, 1.0/pcmFullScale))
	if rise >= minAttackRiseDB {
		a.Attacks = append(a.Attacks, Attack{Frame: start, RiseDB: rise})
	}
}

func activitySpans(quiet []FrameInterval, selection FrameInterval, bridge int64, options ReadOptions) ([]FrameInterval, error) {
	var spans []FrameInterval
	start := selection.Start
	for i, gap := range quiet {
		if i%256 == 0 {
			if err := options.check(); err != nil {
				return nil, err
			}
		}
		if gap.Start > selection.Start && gap.End < selection.End && gap.End-gap.Start <= bridge {
			continue
		}
		if gap.Start > start {
			spans = append(spans, FrameInterval{start, gap.Start})
		}
		start = gap.End
	}
	if start < selection.End {
		spans = append(spans, FrameInterval{start, selection.End})
	}
	return spans, options.check()
}

func endingSpans(quiet []FrameInterval, selection FrameInterval, options ReadOptions) ([]FrameInterval, error) {
	const (
		bridge = 15 * envelopeFrames
		minRun = 8 * envelopeFrames
		tail   = 45 * envelopeFrames
	)
	runs, err := activitySpans(quiet, selection, bridge, options)
	if err != nil {
		return nil, err
	}
	var endings []FrameInterval
	for i, run := range runs {
		if i%256 == 0 {
			if err := options.check(); err != nil {
				return nil, err
			}
		}
		if run.End-run.Start >= minRun || i == len(runs)-1 {
			endings = append(endings, FrameInterval{max(run.Start, run.End-tail), run.End})
		}
	}
	return endings, options.check()
}

func Windows(value Value, length, overlap int64) ([]FrameInterval, error) {
	if !value.valid() {
		return nil, invalidValue("value")
	}
	if err := checkInteger("length", length, 1, math.MaxInt64); err != nil {
		return nil, err
	}
	if err := checkInteger("overlap", overlap, 0, length-1); err != nil {
		return nil, err
	}
	var windows []FrameInterval
	for start := int64(0); start < value.frames; start += length - overlap {
		end := start + min(length, value.frames-start)
		windows = append(windows, FrameInterval{start, end})
		if end == value.frames {
			break
		}
	}
	return windows, nil
}
