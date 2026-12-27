package loudness

import (
	"errors"
	"math"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

// TrialMeter measures integrated loudness and optionally checks a peak ceiling.
type TrialMeter struct {
	power powerMeter
	peak  *trialPeakMeter
}

type TrialResult struct {
	IntegratedLUFS     *float64
	PeakExceedsCeiling bool
}

func NewTrialMeter(ceilingDBTP *float64) (*TrialMeter, error) {
	if ceilingDBTP == nil {
		return &TrialMeter{}, nil
	}
	ceiling := *ceilingDBTP
	if math.IsNaN(ceiling) || math.IsInf(ceiling, 0) {
		return nil, errors.New("true peak ceiling must be finite")
	}
	return &TrialMeter{peak: &trialPeakMeter{
		ceiling: ceiling,
		count:   truepeak.Radius - 1,
	}}, nil
}

func (m *TrialMeter) Add(block [][2]float64) {
	m.power.add(block, false)
	if m.peak != nil {
		m.peak.add(block)
	}
}

func (m *TrialMeter) Result() TrialResult {
	return TrialResult{
		IntegratedLUFS:     integrated(m.power.integratedBlocks),
		PeakExceedsCeiling: m.peak != nil && m.peak.result(),
	}
}

const (
	trialGapGroup     = 128
	trialGroupSamples = trialGapGroup + 2*truepeak.Radius - 1

	// Allow for logarithm rounding when settling a comparison permanently.
	// Close comparisons use the report's conversion of the maximum amplitude.
	trialLevelMargin = 1e-10
)

// Allow for floating-point rounding in the convolution and in the bound.
var trialWeightBound = truepeak.MaxWeightSum() * (1 + 1e-12)

type trialPeakMeter struct {
	ceiling float64
	peak    float64
	exceeds bool

	// Keep the interpolation halo on both sides of each group, with extra
	// space for the zero padding used to measure the current prefix.
	samples [trialGroupSamples + truepeak.Radius - 1][2]float64
	count   int
}

func (p *trialPeakMeter) add(block [][2]float64) {
	for len(block) != 0 && !p.exceeds {
		copied := copy(p.samples[p.count:trialGroupSamples], block)
		p.count += copied
		block = block[copied:]
		if p.count == trialGroupSamples {
			p.peak = p.measure(p.samples[:p.count])
			p.exceeds = truepeak.Level(p.peak) > p.ceiling+trialLevelMargin
			p.count = copy(p.samples[:], p.samples[trialGapGroup:p.count])
		}
	}
}

func (p *trialPeakMeter) result() bool {
	if p.exceeds {
		return true
	}
	// Only the gaps between supplied frames count. Pad a copy so that a
	// later Add can supply real samples for the same interpolation windows.
	samples := p.samples
	end := p.count + truepeak.Radius - 1
	clear(samples[p.count:end])
	return truepeak.Level(p.measure(samples[:end])) > p.ceiling
}

func (p *trialPeakMeter) measure(samples [][2]float64) float64 {
	var maxSample float64
	for _, frame := range samples {
		maxSample = max(maxSample, math.Abs(frame[0]), math.Abs(frame[1]))
	}
	// Use the bound only away from the subnormal range, where its rounding
	// margin covers both the regular and the scaled interpolation paths.
	if maxSample == 0 || maxSample >= 0x1p-970 &&
		truepeak.Level(maxSample*trialWeightBound) < p.ceiling-trialLevelMargin {
		return p.peak
	}
	peak := max(p.peak, maxSample)
	if truepeak.Level(peak) > p.ceiling+trialLevelMargin {
		return peak
	}
	const window = 2 * truepeak.Radius
	for start := range len(samples) - window + 1 {
		peak = max(peak, truepeak.GapPeak(samples[start:start+window]))
	}
	return peak
}
