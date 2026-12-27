package loudness

import (
	"math"
	"slices"
)

const (
	sampleRate     = 48000
	hopFrames      = sampleRate / 10
	momentarySize  = 4 * hopFrames
	shortTermSize  = 3 * sampleRate
	loudnessOffset = -0.691
)

// The power thresholds include the offset in BS.1770's conversion to LUFS.
var absoluteGate = math.Pow(10, (-70-loudnessOffset)/10)

type Result struct {
	IntegratedLUFS   *float64
	MaxMomentaryLUFS *float64
	MaxShortTermLUFS *float64
	RangeLU          *float64
	TruePeakDBTP     *float64
}

// Meter measures a single ordered stream of stereo frames at 48 kHz.
type Meter struct {
	channels [2]kWeighting
	peak     peakMeter

	// The ring holds only enough power values for the two sliding windows.
	// Only complete windows above the absolute gate enter the 100 ms history.
	powers []float64
	frames int64
	next   int

	momentary, shortTerm slidingPower
	integratedBlocks     []float64
	rangeBlocks          []float64
}

func (m *Meter) Add(block [][2]float64) {
	if len(block) == 0 {
		return
	}
	if m.powers == nil {
		m.powers = make([]float64, shortTermSize)
	}

	for _, frame := range block {
		left := m.channels[0].apply(frame[0])
		right := m.channels[1].apply(frame[1])
		power := left*left + right*right
		m.peak.add(frame)

		olderMomentary := m.next - momentarySize
		if olderMomentary < 0 {
			olderMomentary += shortTermSize
		}
		momentary := m.momentary.add(power, m.powers[olderMomentary], momentarySize)
		shortTerm := m.shortTerm.add(power, m.powers[m.next], shortTermSize)
		m.powers[m.next] = power
		m.next++
		if m.next == shortTermSize {
			m.next = 0
		}
		m.frames++

		if m.frames%hopFrames == 0 {
			if m.frames >= momentarySize && momentary > absoluteGate {
				m.integratedBlocks = append(m.integratedBlocks, momentary)
			}
			if m.frames >= shortTermSize && shortTerm >= absoluteGate {
				m.rangeBlocks = append(m.rangeBlocks, shortTerm)
			}
		}
	}
}

func (m *Meter) Result() Result {
	return Result{
		IntegratedLUFS:   integrated(m.integratedBlocks),
		MaxMomentaryLUFS: aboveGate(m.momentary.maximum),
		MaxShortTermLUFS: aboveGate(m.shortTerm.maximum),
		RangeLU:          loudnessRange(m.rangeBlocks),
		TruePeakDBTP:     m.peak.result(),
	}
}

// In addition to the sliding sum, sum each nonoverlapping window from
// scratch. Replacing the sliding sum at those boundaries limits roundoff
// from subtracting old frames during a long program.
type slidingPower struct {
	sum, windowSum, maximum float64
	frames                  int
	filled                  bool
}

func (w *slidingPower) add(power, outgoing float64, size int) float64 {
	w.sum += power - outgoing
	w.windowSum += power
	w.frames++
	if w.frames == size {
		w.sum = w.windowSum
		w.windowSum = 0
		w.frames = 0
		w.filled = true
	}
	mean := w.sum / float64(size)
	if w.filled {
		w.maximum = max(w.maximum, mean)
	}
	return mean
}

func lufs(power float64) float64 {
	return loudnessOffset + 10*math.Log10(power)
}

func aboveGate(power float64) *float64 {
	if power < absoluteGate {
		return nil
	}
	level := lufs(power)
	return &level
}

// The caller has already applied the absolute gate. A reduction of 10 LU
// in the relative gate is a factor of 0.1 in power.
func integrated(blocks []float64) *float64 {
	if len(blocks) == 0 {
		return nil
	}
	gate := meanPower(blocks) * 0.1
	var sum float64
	var count int
	for _, power := range blocks {
		if power > gate {
			sum += power
			count++
		}
	}
	level := lufs(sum / float64(count))
	return &level
}

func loudnessRange(blocks []float64) *float64 {
	if len(blocks) == 0 {
		return nil
	}
	// Tech 3342 uses a 20 LU relative gate on short-term power.
	gate := meanPower(blocks) * 0.01
	sorted := make([]float64, 0, len(blocks))
	for _, power := range blocks {
		if power >= gate {
			sorted = append(sorted, power)
		}
	}
	slices.Sort(sorted)
	last := float64(len(sorted) - 1)
	low := sorted[int(math.Round(0.10*last))]
	high := sorted[int(math.Round(0.95*last))]
	value := lufs(high) - lufs(low)
	return &value
}

func meanPower(blocks []float64) float64 {
	var sum float64
	for _, power := range blocks {
		sum += power
	}
	return sum / float64(len(blocks))
}
