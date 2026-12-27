package truepeak

import "math"

const (
	peakFactor = 8
	Radius     = 48
	peakTaps   = 2 * Radius
)

var peakWeights = makePeakWeights()

// The original frames are the integer phase. The other phases are a
// Blackman-windowed sinc, each normalized to unity gain at DC. Eight phases
// reduce the peak-estimation error from sampling the reconstructed waveform.
func makePeakWeights() [peakFactor - 1][peakTaps]float64 {
	var table [peakFactor - 1][peakTaps]float64
	for phase := range table {
		fraction := float64(phase+1) / peakFactor
		var sum float64
		for i := range table[phase] {
			distance := float64(i-Radius+1) - fraction
			angle := math.Pi * distance
			x := angle / Radius
			window := 0.42 + 0.5*math.Cos(x) + 0.08*math.Cos(2*x)
			weight := window * math.Sin(angle) / angle
			table[phase][i] = weight
			sum += weight
		}
		for i := range table[phase] {
			table[phase][i] /= sum
		}
	}
	return table
}

// MaxWeightSum bounds the absolute contribution of the taps in any phase.
func MaxWeightSum() float64 {
	var maximum float64
	for _, weights := range peakWeights {
		var sum float64
		for _, weight := range weights {
			sum += math.Abs(weight)
		}
		maximum = max(maximum, sum)
	}
	return maximum
}

// Interpolator estimates the peak between integer frames. Its initial state
// supplies zeros before the program. Feed zeros afterward to finish its last
// gaps if needed.
type Interpolator struct {
	// Mirror the ring so each convolution reads a contiguous window.
	samples [2 * peakTaps][2]float64
	next    int
	fill    int
	signal  bool
}

// Add returns the peak between the frames Radius and Radius-1 positions
// before frame. It returns zero until the first gap has enough samples.
func (p *Interpolator) Add(frame [2]float64) float64 {
	p.samples[p.next] = frame
	p.samples[p.next+peakTaps] = frame
	p.next = (p.next + 1) % peakTaps
	p.signal = p.signal || frame[0] != 0 || frame[1] != 0
	if p.fill < Radius {
		p.fill++
		return 0
	}
	if !p.signal {
		return 0
	}

	return GapPeak(p.samples[p.next:])
}

// GapPeak measures the gap after the first Radius frames in a window of
// 2*Radius samples. Include zeros for any taps outside the program.
func GapPeak(samples [][2]float64) float64 {
	window := (*[peakTaps][2]float64)(samples)
	peak := convolve(window)
	if peak >= 0x1p-1010 {
		return peak
	}

	var maximum float64
	for _, frame := range window {
		maximum = max(maximum, math.Abs(frame[0]), math.Abs(frame[1]))
	}
	if maximum == 0 || maximum >= 0x1p-970 {
		return peak
	}

	// Avoid rounding every tap separately into the subnormal range. That
	// rounding can make a one-ULP decrease in a sample raise a measured gap.
	var scaled [peakTaps][2]float64
	for i, frame := range window {
		scaled[i] = [2]float64{frame[0] * 0x1p54, frame[1] * 0x1p54}
	}
	return convolve(&scaled) * 0x1p-54
}

func convolve(window *[peakTaps][2]float64) float64 {
	var peak float64
	for phase := range peakWeights {
		weights := &peakWeights[phase]
		var left, right float64
		for i, weight := range weights {
			left += weight * window[i][0]
			right += weight * window[i][1]
		}
		peak = max(peak, math.Abs(left), math.Abs(right))
	}
	return peak
}

// Level converts a peak amplitude to dBTP.
func Level(peak float64) float64 {
	return 20 * math.Log10(peak)
}
