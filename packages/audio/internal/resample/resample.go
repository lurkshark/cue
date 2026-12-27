package resample

import (
	"errors"
	"math"
	"math/bits"
)

const blockSize = 8192

var errFrameCountOverflow = errors.New("output frame count exceeds int64")

func OutputFrames(sourceRate, outputRate, sourceFrames int64) (int64, error) {
	if sourceRate <= 0 || outputRate <= 0 || sourceFrames <= 0 {
		return 0, errors.New("sample rates and source frame count must be positive")
	}
	hi, lo := bits.Mul64(uint64(sourceFrames), uint64(outputRate))
	if hi >= uint64(sourceRate) {
		return 0, errFrameCountOverflow
	}
	frames, remainder := bits.Div64(hi, lo, uint64(sourceRate))
	if frames > math.MaxInt64 || (frames == math.MaxInt64 && remainder != 0) {
		return 0, errFrameCountOverflow
	}
	if remainder != 0 {
		frames++
	}
	return int64(frames), nil
}

func Range(sourceRate, outputRate, sourceFrames, start, end int64, read func(start int64, dst []float64) error) ([]float64, error) {
	frames, err := OutputFrames(sourceRate, outputRate, sourceFrames)
	if err != nil {
		return nil, err
	}
	if start < 0 || end < start || end > frames {
		return nil, errors.New("output range is outside the conversion")
	}
	if start == end {
		return []float64{}, nil
	}
	if read == nil {
		return nil, errors.New("nonempty conversion requires a source reader")
	}
	if end-start > int64(math.MaxInt)/8 {
		return nil, errors.New("output range is too large for a sample slice")
	}

	output := make([]float64, end-start)
	if sourceRate == outputRate {
		for offset := 0; offset < len(output); {
			count := min(blockSize, len(output)-offset)
			if err := read(start+int64(offset), output[offset:offset+count]); err != nil {
				return nil, err
			}
			offset += count
		}
		return output, nil
	}
	if sourceFrames == 1 {
		if err := read(0, output[:1]); err != nil {
			return nil, err
		}
		for i := 1; i < len(output); i++ {
			output[i] = output[0]
		}
		return output, nil
	}

	scale := min(1, float64(outputRate)/float64(sourceRate))
	radius := filterRadius(scale)
	lastCenter, _ := position(end-1, sourceRate, outputRate)
	_, sourceEnd := bounds(lastCenter, radius, sourceFrames)
	source := sourceBlocks{read: read, end: sourceEnd, samples: make([]float64, 0, blockSize)}
	if radius <= maxPhaseRadius {
		phases := newPhaseBank(sourceRate, outputRate, radius, scale)
		for i := range output {
			center, phase := position(start+int64(i), sourceRate, outputRate)
			first, last := bounds(center, radius, sourceFrames)
			samples, err := source.window(first, last)
			if err != nil {
				return nil, err
			}
			leftHeld := radius - 1 - (center - first)
			output[i] = phases.apply(phase, uint64(outputRate), samples, int(leftHeld))
		}
	} else {
		kernel := newWideKernel(scale)
		for i := range output {
			center, phase := position(start+int64(i), sourceRate, outputRate)
			fraction := float64(phase) / float64(outputRate)
			sample, err := kernel.apply(&source, sourceFrames, center, radius, fraction)
			if err != nil {
				return nil, err
			}
			output[i] = sample
		}
	}
	return output, nil
}

// position gives the source frame and fractional numerator on the output
// clock. Computing from the absolute index keeps split ranges identical.
func position(frame, sourceRate, outputRate int64) (int64, uint64) {
	hi, lo := bits.Mul64(uint64(frame), uint64(sourceRate))
	center, phase := bits.Div64(hi, lo, uint64(outputRate))
	return int64(center), phase
}

func bounds(center, radius, sourceFrames int64) (first, end int64) {
	return center - min(center, radius-1), center + min(radius, sourceFrames-1-center) + 1
}

type sourceBlocks struct {
	read    func(int64, []float64) error
	start   int64
	end     int64
	samples []float64
}

// window serves a bounded source span from a reusable block. Start reads at
// the requested position so even a small range on a large source can seek.
func (b *sourceBlocks) window(start, end int64) ([]float64, error) {
	if start < b.start || end-b.start > int64(len(b.samples)) {
		b.samples = b.samples[:min(int64(cap(b.samples)), b.end-start)]
		if err := b.read(start, b.samples); err != nil {
			return nil, err
		}
		b.start = start
	}
	return b.samples[start-b.start : end-b.start], nil
}
