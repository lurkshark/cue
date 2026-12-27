package limiter

import (
	"errors"
	"math"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

const (
	framesPerMS = 48
	holdFrames  = 5 * framesPerMS
	attack      = 3 * framesPerMS
	release     = 50 * framesPerMS
	headroom    = 0.999 // Allow for rounding during PCM16 export.
)

// Apply limits one ordered stereo program at 48 kHz.
func Apply(gainDB, ceilingDBTP float64, blocks [][][2]float64) ([][2]float64, float64, error) {
	if !finite(gainDB) || !finite(ceilingDBTP) || ceilingDBTP > 0 {
		return nil, 0, errors.New("gain and ceiling must be finite, with ceiling at or below 0 dBTP")
	}
	var count int
	for _, block := range blocks {
		count += len(block)
	}
	frames := make([][2]float64, 0, count)
	var inputPeak float64
	for _, block := range blocks {
		for _, frame := range block {
			if !finite(frame[0]) || !finite(frame[1]) {
				return nil, 0, errors.New("stereo samples must be finite")
			}
			inputPeak = max(inputPeak, amplitude(frame))
		}
		frames = append(frames, block...)
	}

	gain := math.Pow(10, gainDB/20)
	ceiling := math.Pow(10, ceilingDBTP/20)
	var reductions []float64
	var maximum float64
	if truepeak.Level(scale(inputPeak, gain, gainDB)) > ceilingDBTP {
		target := ceiling * headroom
		if truepeak.Level(target) > ceilingDBTP {
			target = math.Nextafter(target, 0)
		}
		reductions, maximum = limitSamples(frames, gain, gainDB, ceilingDBTP, target)
	} else {
		for i, frame := range frames {
			frames[i] = [2]float64{scale(frame[0], gain, gainDB), scale(frame[1], gain, gainDB)}
		}
	}
	return frames, max(maximum, limitGaps(frames, ceiling, ceilingDBTP, reductions)), nil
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

// limitSamples bounds the integer samples before estimating the gaps. A
// five-millisecond hold in both directions spans successive 100 Hz peaks.
// Ramps on either side of the hold keep the gain from jumping.
func limitSamples(frames [][2]float64, gain, gainDB, ceilingDB, target float64) ([]float64, float64) {
	limits := make([]sampleLimit, len(frames))
	// The deque holds indices in the current window in descending peak order.
	var deque [2*holdFrames + 1]int
	head, size, next := 0, 0, 0
	previous := 1.0
	for i := range frames {
		if size > 0 && deque[head] < i-holdFrames {
			head = (head + 1) % len(deque)
			size--
		}
		for next < len(frames) && next-i <= holdFrames {
			for size > 0 && amplitude(frames[deque[(head+size-1)%len(deque)]]) <= amplitude(frames[next]) {
				size--
			}
			deque[(head+size)%len(deque)] = next
			size++
			next++
		}
		peak := amplitude(frames[deque[head]])
		gainedPeak := scale(peak, gain, gainDB)
		bound := 1.0
		if truepeak.Level(gainedPeak) > ceilingDB {
			bound = target / gainedPeak
			if math.IsInf(gainedPeak, 0) {
				bound = math.Pow(10, (truepeak.Level(target)-truepeak.Level(peak)-gainDB)/20)
			}
			limits[i].peak = peak
		}
		limits[i].gain = min(bound, previous+1.0/release)
		if limits[i].gain < bound {
			limits[i].peak = 0
		}
		previous = limits[i].gain
	}

	nextGain := 1.0
	for i := len(limits) - 1; i >= 0; i-- {
		if attackGain := nextGain + 1.0/attack; attackGain < limits[i].gain {
			limits[i] = sampleLimit{gain: attackGain}
		}
		nextGain = limits[i].gain
	}

	reductions := make([]float64, len(frames))
	var maximum float64
	for i, frame := range frames {
		limit := limits[i]
		if limit.peak != 0 {
			// Dividing first also handles a requested gain that would overflow
			// before reduction. Both channels share the same divisor.
			frames[i] = [2]float64{frame[0] / limit.peak * target, frame[1] / limit.peak * target}
			reductions[i] = gainDB + truepeak.Level(limit.peak) - truepeak.Level(target)
		} else {
			reductions[i] = -truepeak.Level(limit.gain)
			appliedGain := gain * limit.gain
			appliedDB := gainDB - reductions[i]
			frames[i] = [2]float64{
				scale(frame[0], appliedGain, appliedDB),
				scale(frame[1], appliedGain, appliedDB),
			}
		}
		if frame[0] != 0 || frame[1] != 0 {
			maximum = max(maximum, reductions[i])
		}
	}
	return reductions, maximum
}

// limitGaps attenuates remaining intersample overs after the sample pass.
func limitGaps(frames [][2]float64, ceiling, ceilingDB float64, reductions []float64) float64 {
	if len(frames) < 2 || ceiling == 0 {
		return 0
	}
	attenuation := gapAttenuation(frames, ceiling, ceilingDB, 0)
	if attenuation == nil {
		return 0
	}
	if ceiling >= 0x1p-1000 {
		return applyAttenuation(frames, attenuation, reductions)
	}

	// A ceiling near the bottom of the float range can have so few
	// representable sample levels that rounding the output defeats the
	// envelope's margin. Recheck those programs. Each repair reduces every
	// nonzero sample in the offending gap's support by more than half,
	// so it makes progress even when a sample can only round to zero.
	if reductions == nil {
		reductions = make([]float64, len(frames))
	}
	maximum := applyAttenuation(frames, attenuation, reductions)
	for {
		repair := gapAttenuation(frames, ceiling, ceilingDB, 0.75)
		if repair == nil {
			return maximum
		}
		maximum = max(maximum, applyAttenuation(frames, repair, reductions))
	}
}

const gapAttack = 8 * framesPerMS

func gapAttenuation(frames [][2]float64, ceiling, ceilingDB, minimum float64) []float64 {
	// Attenuation can vary across the taps of a gap. Bound the error
	// relative to using the center's attenuation for the whole sum.
	// Integer samples are already bounded by the ceiling. Therefore a
	// gap with attenuation a has interpolation error at most a times
	// this fraction of the ceiling.
	errorFraction := truepeak.MaxWeightSum() * math.Expm1(float64(truepeak.Radius)/gapAttack)

	var interpolator truepeak.Interpolator
	var attenuation []float64
	for i := 0; i < len(frames)+truepeak.Radius-1; i++ {
		var frame [2]float64
		if i < len(frames) {
			frame = frames[i]
		}
		peak := interpolator.Add(frame)
		if truepeak.Level(peak) <= ceilingDB {
			continue
		}
		if attenuation == nil {
			attenuation = make([]float64, len(frames))
		}
		// Solve (1-a)*peak + a*errorFraction*ceiling <= target.
		ratio := peak / ceiling
		attenuation[i-truepeak.Radius] = max(minimum, (ratio-headroom)/(ratio-errorFraction))
	}
	return attenuation
}

func applyAttenuation(frames [][2]float64, attenuation, reductions []float64) float64 {
	attackDecay := math.Exp(-1.0 / gapAttack)
	releaseDecay := math.Exp(-1.0 / release)
	var previous float64
	for i, value := range attenuation {
		attenuation[i] = max(value, previous*releaseDecay)
		previous = attenuation[i]
	}
	var next, maximum float64
	for i := len(frames) - 1; i >= 0; i-- {
		next = max(attenuation[i], next*attackDecay)
		// Leave enough attenuation for floating-point roundoff even at the
		// far end of a decay. This is about 0.000000000009 dB.
		gain := 1 - max(next, 1e-12)
		frame := frames[i]
		frames[i] = [2]float64{frame[0] * gain, frame[1] * gain}
		if frame[0] != 0 || frame[1] != 0 {
			reduction := -truepeak.Level(gain)
			if reductions != nil {
				reduction += reductions[i]
				reductions[i] = reduction
			}
			maximum = max(maximum, reduction)
		}
	}
	return maximum
}
