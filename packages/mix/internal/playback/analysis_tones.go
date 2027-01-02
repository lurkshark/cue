package playback

import (
	"math"
	"math/bits"
)

const (
	minToneFrames        = 80 * workingRate / 1000
	minToneConcentration = 0.75
	toneFrequencyDrift   = 0.03
)

type toneAnalyzer struct {
	samples       [2][]float64
	energy        [2]float64
	count         int
	spectrum      []complex128
	roots         []complex128
	start, end    int64
	frequency     float64
	concentration float64
}

func newToneAnalyzer(frames int) toneAnalyzer {
	size := 1 << bits.Len(uint(frames-1))
	t := toneAnalyzer{spectrum: make([]complex128, size), roots: fftRoots(size)}
	for channel := range t.samples {
		t.samples[channel] = make([]float64, frames)
	}
	return t
}

func fftRoots(size int) []complex128 {
	roots := make([]complex128, size/2)
	for k := range roots {
		sin, cos := math.Sincos(-2 * math.Pi * float64(k) / float64(size))
		roots[k] = complex(cos, sin)
	}
	return roots
}

func (t *toneAnalyzer) measureBlock(result *Analysis, start, end int64) {
	channel := 0
	if t.energy[1] > t.energy[0] {
		channel = 1
	}
	var frequency, concentration float64
	if t.count >= 8 && t.energy[channel] >= quietThreshold*quietThreshold*float64(t.count) {
		frequency, concentration = t.dominant(t.samples[channel][:t.count])
	}
	t.count, t.energy = 0, [2]float64{}
	if concentration < minToneConcentration {
		t.finish(result)
		return
	}
	if t.end != start || math.Abs(frequency-t.frequency) > toneFrequencyDrift*t.frequency {
		t.finish(result)
	}
	if t.end == t.start {
		t.start, t.end = start, start
	}
	weight := float64(end-start) / float64(end-t.start)
	t.frequency += (frequency - t.frequency) * weight
	t.concentration += (concentration - t.concentration) * weight
	t.end = end
}

func (t *toneAnalyzer) finish(result *Analysis) {
	if t.end-t.start >= minToneFrames {
		result.Tones = append(result.Tones, Tone{
			FrameInterval: FrameInterval{t.start, t.end}, FrequencyHz: t.frequency, Concentration: t.concentration,
		})
	}
	t.start, t.end, t.frequency, t.concentration = 0, 0, 0, 0
}

func (t *toneAnalyzer) dominant(samples []float64) (frequency, concentration float64) {
	var mean, energy float64
	for _, sample := range samples {
		mean += sample
	}
	mean /= float64(len(samples))
	clear(t.spectrum)
	for i, sample := range samples {
		centered := sample - mean
		energy += centered * centered
		// Apply a Hann taper to reduce leakage from the frame boundaries.
		weight := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(samples)-1))
		t.spectrum[i] = complex(centered*weight, 0)
	}
	if energy < quietThreshold*quietThreshold*float64(len(samples)) {
		return 0, 0
	}
	_ = fft(t.spectrum, t.roots, ReadOptions{})

	size := len(t.spectrum)
	// Require two cycles in the observed block. Keep low-frequency energy in
	// the denominator so a sub-cycle trend cannot make a harmonic look strong.
	firstBin := (2*size + len(samples) - 1) / len(samples)
	nyquist := size / 2
	peakBin, peak, total := firstBin, 0.0, 0.0
	for k := 1; k <= nyquist; k++ {
		power := spectralPower(t.spectrum[k])
		if k < nyquist {
			power *= 2 // Pair positive and negative frequencies.
		}
		total += power
		if k >= firstBin && power > peak {
			peakBin, peak = k, power
		}
	}
	if peak == 0 {
		return 0, 0
	}
	// Use approximately one unpadded bin on each side of the peak to include
	// the main lobe of a tone that falls between FFT bins.
	radius := max(1, int(math.Round(float64(size)/float64(len(samples)))))
	var concentrated float64
	for k := max(1, peakBin-radius); k <= min(nyquist, peakBin+radius); k++ {
		power := spectralPower(t.spectrum[k])
		if k < nyquist {
			power *= 2
		}
		concentrated += power
	}
	bin := float64(peakBin)
	if peakBin < nyquist {
		left := math.Log(max(spectralPower(t.spectrum[peakBin-1]), math.SmallestNonzeroFloat64))
		center := math.Log(spectralPower(t.spectrum[peakBin]))
		right := math.Log(max(spectralPower(t.spectrum[peakBin+1]), math.SmallestNonzeroFloat64))
		if curvature := left - 2*center + right; curvature < 0 {
			bin += max(-0.5, min(0.5, 0.5*(left-right)/curvature))
		}
	}
	return bin * workingRate / float64(size), min(1, concentrated/total)
}

func spectralPower(value complex128) float64 {
	return real(value)*real(value) + imag(value)*imag(value)
}

// In-place radix-2 FFT with reusable twiddle factors.
func fft(values, roots []complex128, options ReadOptions) error {
	shift := bits.UintSize - bits.Len(uint(len(values)-1))
	for i := range values {
		if i%8192 == 0 {
			if err := options.check(); err != nil {
				return err
			}
		}
		j := int(bits.Reverse(uint(i)) >> shift)
		if i < j {
			values[i], values[j] = values[j], values[i]
		}
	}
	for width := 2; width <= len(values); width *= 2 {
		half, step := width/2, len(values)/width
		for start := 0; start < len(values); start += width {
			for k := range half {
				if (start+k)%8192 == 0 {
					if err := options.check(); err != nil {
						return err
					}
				}
				left := values[start+k]
				right := values[start+k+half] * roots[k*step]
				values[start+k], values[start+k+half] = left+right, left-right
			}
		}
	}
	return options.check()
}
