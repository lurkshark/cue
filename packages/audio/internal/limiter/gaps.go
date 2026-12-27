package limiter

import (
	"math"
	"slices"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

const (
	gapAttack = 8 * framesPerMS

	// At this distance even full attenuation rounds to unity gain. The
	// envelope needs less than a third of a second of future gaps.
	gapLookahead = 38 * gapAttack
	unityCutoff  = 0x1p-54

	// Scan a group and its interpolation halo for a cheap upper bound before
	// evaluating the individual gaps.
	gapGroup = 128
)

var (
	gapAttackDecay  = math.Exp(-1.0 / gapAttack)
	gapReleaseDecay = math.Exp(-1.0 / release)
	weightSum       = truepeak.MaxWeightSum()
	// The integer samples are bounded by the ceiling. Bound the interpolation
	// error caused by applying different attenuations across a gap's taps.
	gapErrorFraction = weightSum * math.Expm1(float64(truepeak.Radius)/gapAttack)
)

func (s *Stream) analyzeGaps(final bool) {
	end := len(s.reductions) - truepeak.Radius
	if final {
		// Only measure gaps between real frames. The last one uses Radius-1
		// zeros on the right, matching the loudness meter's end padding.
		end = len(s.reductions) - 1
		s.pcm = append(s.pcm, make([][2]float64, truepeak.Radius-1)...)
	}
	for start := len(s.envelope); start < end; {
		stop := min(start+gapGroup, end)
		s.analyzeGapGroup(start, stop)
		start = stop
	}
	if final && len(s.envelope) < len(s.reductions) {
		s.envelope = append(s.envelope, s.gapRelease*gapReleaseDecay)
	}
}

func (s *Stream) analyzeGapGroup(start, end int) {
	s.envelope = slices.Grow(s.envelope, end-start)
	var maxSample float64
	for _, frame := range s.pcm[start : end+2*truepeak.Radius-1] {
		maxSample = max(maxSample, amplitude(frame))
	}
	// The margin covers rounding in the convolution and in the bound itself.
	skip := maxSample == 0 || s.ceiling == 0 ||
		s.ceiling >= 0x1p-1000 && truepeak.Level(maxSample*weightSum*(1+1e-12)) <= s.ceilingDB
	for i := start; i < end; i++ {
		next := s.gapRelease * gapReleaseDecay
		if next <= unityCutoff {
			next = 0
		}
		if !skip {
			peak := truepeak.GapPeak(s.pcm[i : i+2*truepeak.Radius])
			if truepeak.Level(peak) > s.ceilingDB {
				// Solve (1-a)*peak + a*gapErrorFraction*ceiling <= target.
				ratio := peak / s.ceiling
				attenuation := (ratio - headroom) / (ratio - gapErrorFraction)
				if s.ceiling < 0x1p-1057 {
					// Rounding the attenuated subnormal samples can use
					// up the normal headroom.
					attenuation = max(attenuation, 0.75)
				}
				next = max(next, attenuation)
			}
		}
		s.envelope = append(s.envelope, next)
		s.gapRelease = next
	}
}

func (s *Stream) limitGaps(count int) {
	frames := s.pcm[truepeak.Radius-1:]
	copy(s.output[:count], frames[:count])
	var next float64
	for i := min(len(s.envelope), count+gapLookahead) - 1; i >= 0; i-- {
		next = max(s.envelope[i], next*gapAttackDecay)
		if i >= count || next <= unityCutoff {
			continue
		}
		frame := frames[i]
		gain := 1 - next
		s.output[i] = [2]float64{frame[0] * gain, frame[1] * gain}
		if frame != ([2]float64{}) {
			s.maximum = max(s.maximum, s.reductions[i]-truepeak.Level(gain))
		}
	}
}
