package resample

import (
	"math"
	"math/bits"
)

const (
	support        = 34   // Filter radius, in frames at the lower rate.
	cutoff         = 0.96 // Fraction of the lower Nyquist frequency.
	kaiserBeta     = 10
	maxPhases      = 256
	maxPhaseRadius = 512
)

func filterRadius(scale float64) int64 {
	radius := math.Ceil(support / scale)
	if radius >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(radius)
}

func coefficient(distance, windowScale float64) float64 {
	if math.Abs(distance) >= support {
		return 0
	}
	angle := math.Pi * cutoff * distance
	sinc := 1.0
	if angle != 0 {
		sinc = math.Sin(angle) / angle
	}
	x := distance / support
	window := besselI0(kaiserBeta*math.Sqrt(1-x*x)) * windowScale
	return sinc * window
}

// besselI0 computes the Kaiser window's modified Bessel function by its
// power series. The argument is bounded by kaiserBeta.
func besselI0(x float64) float64 {
	sum, term := 1.0, 1.0
	square := x * x / 4
	for k := 1.0; term > sum*1e-16; k++ {
		term *= square / (k * k)
		sum += term
	}
	return sum
}

type phaseBank struct {
	count   uint64
	taps    int
	weights []float64
}

func newPhaseBank(sourceRate, outputRate, radius int64, scale float64) phaseBank {
	a, b := sourceRate, outputRate
	for b != 0 {
		a, b = b, a%b
	}
	// Store every phase for small denominators. For larger denominators the
	// same grid interpolates any requested fraction, including near 1.
	count := min(outputRate/a, maxPhases)
	taps := int(2 * radius)
	bank := phaseBank{count: uint64(count), taps: taps, weights: make([]float64, int(count+1)*taps)}
	windowScale := 1 / besselI0(kaiserBeta)
	for p := int64(0); p <= count; p++ {
		phase := float64(p) / float64(count)
		weights := bank.weights[int(p)*taps:][:taps]
		var sum float64
		for i := range weights {
			distance := (float64(int64(i)-radius+1) - phase) * scale
			weights[i] = coefficient(distance, windowScale)
			sum += weights[i]
		}
		// Unit DC gain preserves the level of held and constant signals.
		for i := range weights {
			weights[i] /= sum
		}
	}
	return bank
}

func (b phaseBank) apply(phase, outputRate uint64, samples []float64, leftHeld int) float64 {
	hi, lo := bits.Mul64(phase, b.count)
	index, remainder := bits.Div64(hi, lo, outputRate)
	offset := int(index) * b.taps
	first := dot(b.weights[offset:][:b.taps], samples, leftHeld)
	if remainder == 0 {
		return first
	}
	second := dot(b.weights[offset+b.taps:][:b.taps], samples, leftHeld)
	return first + (second-first)*(float64(remainder)/float64(outputRate))
}

func dot(weights, samples []float64, leftHeld int) float64 {
	var sum float64
	for _, weight := range weights[:leftHeld] {
		sum += weight * samples[0]
	}
	middle := weights[leftHeld:][:len(samples)]
	for i, sample := range samples {
		sum += middle[i] * sample
	}
	for _, weight := range weights[leftHeld+len(samples):] {
		sum += weight * samples[len(samples)-1]
	}
	return sum
}
