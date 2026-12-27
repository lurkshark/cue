package loudness

import (
	"math"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

type peakMeter struct {
	interpolator truepeak.Interpolator
	frames       int64
	peak         float64
}

func (p *peakMeter) add(frame [2]float64) {
	p.frames++
	p.peak = max(p.peak, math.Abs(frame[0]), math.Abs(frame[1]), p.interpolator.Add(frame))
}

func (p peakMeter) result() *float64 {
	if p.peak == 0 {
		return nil
	}
	if p.frames >= 2 {
		// Finish the gaps between supplied frames with zero padding. Work on
		// a copy so a call to Result does not affect the next Add.
		for range truepeak.Radius - 1 {
			p.add([2]float64{})
		}
	}
	value := truepeak.Level(p.peak)
	return &value
}
