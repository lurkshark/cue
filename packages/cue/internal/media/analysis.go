package media

import (
	"encoding/binary"
	"io"
	"math"
)

const (
	envelopeMS      = 10
	quietThreshold  = 0.00316227766 // -50 dBFS RMS.
	attackThreshold = 0.01          // -40 dBFS RMS.
	minAttackRiseDB = 12
	attackGroupMS   = 60
	pcmFullScale    = 32768
)

type SignalAnalysis struct {
	SourceSampleRate int64            `json:"source_sample_rate"`
	StartFrame       int64            `json:"start_frame"`
	EndFrame         int64            `json:"end_frame"`
	DurationMS       int64            `json:"duration_ms"`
	ChannelPeaks     []float64        `json:"channel_peaks"`
	DownmixedPeak    float64          `json:"downmixed_peak"`
	RMS              float64          `json:"rms"`
	QuietSpans       []AnalysisSpan   `json:"quiet_spans"`
	Tones            []AnalysisTone   `json:"tones"`
	AttackCandidates []AnalysisAttack `json:"attack_candidates"`
}

type AnalysisSpan struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

type AnalysisTone struct {
	AnalysisSpan
	FrequencyHz   float64 `json:"frequency_hz"`
	Concentration float64 `json:"concentration"`
}

type AnalysisAttack struct {
	TimeMS int64   `json:"time_ms"`
	RiseDB float64 `json:"rise_db"`
}

type signalAnalyzer struct {
	result SignalAnalysis
	endMS  int64
	quiet  bool
}

func newSignalAnalyzer(rate int64, channels int, start, end, endMS int64) signalAnalyzer {
	return signalAnalyzer{endMS: endMS, result: SignalAnalysis{
		SourceSampleRate: rate, StartFrame: start, EndFrame: end, DurationMS: DurationMS(end-start, rate),
		ChannelPeaks: make([]float64, channels), QuietSpans: []AnalysisSpan{},
		Tones: []AnalysisTone{}, AttackCandidates: []AnalysisAttack{},
	}}
}

func (a *signalAnalyzer) measure(input io.Reader, pcmChannels int, measureTones bool) error {
	r := &a.result
	rate, start, end := r.SourceSampleRate, r.StartFrame, r.EndFrame
	channels := len(r.ChannelPeaks)
	// Four envelope blocks form one spectrum. Cap their size for WAVs with
	// unusually high sample rates, while measuring levels on every source frame.
	hop := envelopeFrames(rate)
	frameSize := 2 * pcmChannels
	pcm := make([]byte, hop*frameSize)
	var tone toneAnalyzer
	if measureTones {
		tone = newToneAnalyzer(hop*4, channels, rate)
	}
	var history [3]float64
	var monoEnergy float64
	for first := start; first < end; {
		count := int(min(int64(hop), end-first))
		if _, err := io.ReadFull(input, pcm[:count*frameSize]); err != nil {
			return err
		}
		var energy [2]float64
		for i := range count {
			var sum float64
			for channel := range channels {
				sample := float64(int16(binary.LittleEndian.Uint16(pcm[i*frameSize+2*channel:]))) / pcmFullScale
				r.ChannelPeaks[channel] = max(r.ChannelPeaks[channel], math.Abs(sample))
				energy[channel] += sample * sample
				if measureTones {
					tone.samples[channel][tone.count+i] = sample
				}
				sum += sample
			}
			mono := sum / float64(channels)
			r.DownmixedPeak = max(r.DownmixedPeak, math.Abs(mono))
			monoEnergy += mono * mono
		}
		last := first + int64(count)
		level := math.Sqrt(max(energy[0], energy[1]) / float64(count))
		a.describeEnvelope(first, last, level, max(history[0], history[1], history[2]))
		history = [3]float64{level, history[0], history[1]}
		if measureTones {
			tone.count += count
			tone.energy[0] += energy[0]
			tone.energy[1] += energy[1]
			if tone.count == hop*4 || last == end {
				tone.measureBlock(a, last-int64(tone.count), last)
			}
		}
		first = last
	}
	if measureTones {
		tone.finish(a)
	}
	if end > start {
		r.RMS = math.Sqrt(monoEnergy / float64(end-start))
	}
	return nil
}

func envelopeFrames(rate int64) int {
	return int(max(1, min(4096, rate*envelopeMS/1000)))
}

func (a *signalAnalyzer) span(start, end int64) AnalysisSpan {
	rate := a.result.SourceSampleRate
	endMS := FloorMS(end, rate)
	if end == a.result.EndFrame {
		endMS = min(a.endMS, DurationMS(end, rate))
	}
	return AnalysisSpan{FloorMS(start, rate), endMS}
}

func (a *signalAnalyzer) describeEnvelope(start, end int64, level, baseline float64) {
	r := &a.result
	span := a.span(start, end)
	if level < quietThreshold {
		if a.quiet {
			r.QuietSpans[len(r.QuietSpans)-1].EndMS = span.EndMS
		} else if span.EndMS > span.StartMS {
			r.QuietSpans = append(r.QuietSpans, span)
			a.quiet = true
		}
	} else {
		a.quiet = false
	}
	if level < attackThreshold || start == r.StartFrame {
		return
	}
	if len(r.AttackCandidates) != 0 && span.StartMS-r.AttackCandidates[len(r.AttackCandidates)-1].TimeMS < attackGroupMS {
		return
	}
	rise := 20 * math.Log10(level/max(baseline, 1.0/pcmFullScale))
	if rise >= minAttackRiseDB {
		r.AttackCandidates = append(r.AttackCandidates, AnalysisAttack{TimeMS: span.StartMS, RiseDB: rise})
	}
}
