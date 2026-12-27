package limiter

import (
	"math"
	"slices"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

const (
	framesPerMS = 48
	holdFrames  = 5 * framesPerMS
	attack      = 3 * framesPerMS
	release     = 50 * framesPerMS
	headroom    = 0.999 // Allow for rounding during PCM16 export.

	// One extra attack step allows for rounding in the linear ramp.
	sampleLookahead = holdFrames + attack + 1
)

// Apply limits one ordered stereo program at 48 kHz.
func Apply(gainDB, ceilingDBTP float64, blocks [][][2]float64) ([][2]float64, float64, error) {
	var frames [][2]float64
	stream, err := NewStream(gainDB, ceilingDBTP, func(block [][2]float64) error {
		frames = append(frames, block...)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	var count int
	for _, block := range blocks {
		count += len(block)
	}
	frames = make([][2]float64, 0, count)
	for _, block := range blocks {
		if err := stream.Add(block); err != nil {
			return nil, 0, err
		}
	}
	maximum, err := stream.Finish()
	return frames, maximum, err
}

func finite(value float64) bool {
	return !math.IsInf(value, 0) && !math.IsNaN(value)
}

func amplitude(frame [2]float64) float64 {
	return max(math.Abs(frame[0]), math.Abs(frame[1]))
}

func scale(sample, gain, gainDB float64) float64 {
	// Apply ordinary gain by multiplication. An extreme dB value can put
	// the gain outside the float range even when the product is in range.
	const smallestNormal = 0x1p-1022
	if sample == 0 {
		return sample
	}
	if gain >= smallestNormal && !math.IsInf(gain, 0) {
		return sample * gain
	}
	exponent := math.Log2(math.Abs(sample)) + gainDB/(20*math.Log10(2))
	return math.Copysign(math.Exp2(exponent), sample)
}

type sampleLimit struct {
	peak float64
	gain float64
}

// limitSamples first bounds the integer samples. The five-millisecond hold
// on both sides spans successive 100 Hz peaks. Release carries forward across
// blocks, and the reverse attack needs only enough lookahead to ramp to unity.
func (s *Stream) limitSamples(count int) {
	end := s.past + count
	window := s.raw[:min(len(s.raw), end+sampleLookahead)]
	s.pcm = slices.Grow(s.pcm, count)
	s.reductions = slices.Grow(s.reductions, count)
	var inputPeak float64
	for _, frame := range window {
		inputPeak = max(inputPeak, amplitude(frame))
	}
	if s.sampleRelease == 1 && truepeak.Level(scale(inputPeak, s.gain, s.gainDB)) <= s.ceilingDB {
		for _, frame := range window[s.past:end] {
			s.pcm = append(s.pcm, scaleFrame(frame, s.gain, s.gainDB))
		}
		s.reductions = s.reductions[:len(s.reductions)+count]
		clear(s.reductions[len(s.reductions)-count:])
	} else {
		limits := s.sampleLimits(window, count)
		for i, frame := range window[s.past:end] {
			hasSignal := frame != ([2]float64{})
			limit := limits[i]
			var reduction float64
			if limit.peak != 0 {
				// Dividing first handles gain that would overflow before reduction.
				frame = [2]float64{frame[0] / limit.peak * s.target, frame[1] / limit.peak * s.target}
				reduction = s.gainDB + truepeak.Level(limit.peak) - s.targetDB
			} else if limit.gain == 1 {
				frame = scaleFrame(frame, s.gain, s.gainDB)
			} else {
				reduction = -truepeak.Level(limit.gain)
				frame = scaleFrame(frame, s.gain*limit.gain, s.gainDB-reduction)
			}
			if hasSignal {
				s.maximum = max(s.maximum, reduction)
			}
			s.pcm = append(s.pcm, frame)
			s.reductions = append(s.reductions, reduction)
		}
	}

	// Keep the raw input needed for the next hold window.
	start := max(0, end-holdFrames)
	s.raw = s.raw[:copy(s.raw, s.raw[start:])]
	s.past = end - start
}

func (s *Stream) sampleLimits(window [][2]float64, count int) []sampleLimit {
	length := min(len(window)-s.past, count+attack+1)
	limits := s.limits[:length]
	// Indices are ordered by descending peak amplitude in the hold window.
	var deque [2*holdFrames + 1]int
	head, size, next := 0, 0, 0
	previous := s.sampleRelease
	var lastPeak, bound float64
	for j := range limits {
		i := s.past + j
		if size > 0 && deque[head] < i-holdFrames {
			head = (head + 1) % len(deque)
			size--
		}
		for next < len(window) && next-i <= holdFrames {
			for size > 0 && amplitude(window[deque[(head+size-1)%len(deque)]]) <= amplitude(window[next]) {
				size--
			}
			deque[(head+size)%len(deque)] = next
			size++
			next++
		}
		peak := amplitude(window[deque[head]])
		if j == 0 || peak != lastPeak {
			gainedPeak := scale(peak, s.gain, s.gainDB)
			bound = 1
			if truepeak.Level(gainedPeak) > s.ceilingDB {
				bound = s.target / gainedPeak
				if math.IsInf(gainedPeak, 0) {
					bound = math.Pow(10, (s.targetDB-truepeak.Level(peak)-s.gainDB)/20)
				}
			}
			lastPeak = peak
		}

		limit := sampleLimit{gain: min(bound, previous+1.0/release)}
		if limit.gain == bound && bound < 1 {
			limit.peak = peak
		}
		limits[j] = limit
		previous = limit.gain
		if j == count-1 {
			s.sampleRelease = previous
		}
	}
	nextGain := 1.0
	for i := len(limits) - 1; i >= 0; i-- {
		if attackGain := nextGain + 1.0/attack; attackGain < limits[i].gain {
			limits[i] = sampleLimit{gain: attackGain}
		}
		nextGain = limits[i].gain
	}
	return limits
}

func scaleFrame(frame [2]float64, gain, gainDB float64) [2]float64 {
	const smallestNormal = 0x1p-1022
	if gain >= smallestNormal && !math.IsInf(gain, 0) {
		return [2]float64{frame[0] * gain, frame[1] * gain}
	}
	return [2]float64{scale(frame[0], gain, gainDB), scale(frame[1], gain, gainDB)}
}
