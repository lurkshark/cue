package loudness

import (
	"math"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

const (
	peakGapGroup     = 128
	peakGroupSamples = peakGapGroup + 2*truepeak.Radius - 1
)

// Avoid pruning when an intermediate convolution sum could overflow.
var maxBoundedSample = math.MaxFloat64 / (2 * truepeak.MaxWeightSum())

type peakMeter struct {
	// Retain both interpolation halos and space for Result's zero padding.
	samples [peakGroupSamples + truepeak.Radius - 1][2]float64
	count   int
	peak    float64
}

func (p *peakMeter) add(block [][2]float64) {
	if len(block) == 0 {
		return
	}
	if p.count == 0 {
		p.count = truepeak.Radius - 1
	}
	for len(block) != 0 {
		copied := copy(p.samples[p.count:peakGroupSamples], block)
		p.count += copied
		block = block[copied:]
		if p.count == peakGroupSamples {
			p.measure(p.samples[:p.count])
			p.count = copy(p.samples[:], p.samples[peakGapGroup:p.count])
		}
	}
}

func (p peakMeter) result() *float64 {
	if p.count == 0 {
		return nil
	}
	// Pad the copy so later input can revise the interpolation in these gaps.
	end := p.count + truepeak.Radius - 1
	clear(p.samples[p.count:end])
	p.measure(p.samples[:end])
	if p.peak == 0 {
		return nil
	}
	value := truepeak.Level(p.peak)
	return &value
}

func (p *peakMeter) measure(samples [][2]float64) {
	var maximum float64
	for _, frame := range samples {
		maximum = max(maximum, math.Abs(frame[0]), math.Abs(frame[1]))
	}
	p.peak = max(p.peak, maximum)
	if maximum <= maxBoundedSample && truepeak.BelowCeiling(samples, maximum, truepeak.Level(p.peak)) {
		return
	}
	const window = 2 * truepeak.Radius
	for start := range len(samples) - window + 1 {
		p.peak = max(p.peak, truepeak.GapPeak(samples[start:start+window]))
	}
}
