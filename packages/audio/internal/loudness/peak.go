package loudness

import "math"

const (
	peakFactor = 8
	peakRadius = 48
	peakTaps   = 2 * peakRadius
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
			distance := float64(i-peakRadius+1) - fraction
			angle := math.Pi * distance
			x := angle / peakRadius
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

type peakMeter struct {
	// Mirror the ring so each convolution reads a contiguous window.
	samples [2 * peakTaps][2]float64
	next    int
	frames  int64
	peak    float64
}

func (p *peakMeter) add(frame [2]float64) {
	p.peak = max(p.peak, math.Abs(frame[0]), math.Abs(frame[1]))
	p.samples[p.next] = frame
	p.samples[p.next+peakTaps] = frame
	p.next = (p.next + 1) % peakTaps
	p.frames++
	if p.frames <= peakRadius || p.peak == 0 {
		return
	}

	// Wait for the right half of the kernel before estimating the gap.
	window := (*[peakTaps][2]float64)(p.samples[p.next:])
	for phase := range peakWeights {
		weights := &peakWeights[phase]
		var left, right float64
		for i, weight := range weights {
			left += weight * window[i][0]
			right += weight * window[i][1]
		}
		p.peak = max(p.peak, math.Abs(left), math.Abs(right))
	}
}

func (p peakMeter) result() *float64 {
	if p.peak == 0 {
		return nil
	}
	if p.frames >= 2 {
		// Finish the gaps between supplied frames with zero padding. Work on
		// a copy so a call to Result does not affect the next Add.
		for range peakRadius - 1 {
			p.add([2]float64{})
		}
	}
	value := 20 * math.Log10(p.peak)
	return &value
}
