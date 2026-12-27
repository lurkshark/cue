package resample

import "math"

// Wide downsampling filters stretch the same kernel over many source
// samples. A table indexed by distance keeps their memory use bounded.
const subdivisions = 512

type wideKernel struct {
	values  []float64
	spacing float64 // Distance in table entries between adjacent source frames.
}

func newWideKernel(scale float64) wideKernel {
	k := wideKernel{values: make([]float64, support*subdivisions+1), spacing: scale * subdivisions}
	windowScale := 1 / besselI0(kaiserBeta)
	for i := range k.values {
		k.values[i] = coefficient(float64(i)/subdivisions, windowScale)
	}
	return k
}

func (k wideKernel) weight(distance float64) float64 {
	x := math.Abs(distance) * k.spacing
	index := int(x)
	if index >= len(k.values)-1 {
		return 0
	}
	return k.values[index] + (k.values[index+1]-k.values[index])*(x-float64(index))
}

// tail sums the weights of out-of-bounds samples, all of which hold the
// same endpoint value. Within each table interval the weights form an
// arithmetic progression, so even a very long held tail takes bounded work.
func (k wideKernel) tail(distance float64) float64 {
	x := distance * k.spacing
	var sum, start float64
	for i := int(x); i < len(k.values)-1; i++ {
		end := math.Ceil((float64(i+1) - x) / k.spacing)
		count := end - start
		if count > 0 {
			midpoint := start + (count-1)/2
			fraction := math.FMA(midpoint, k.spacing, x-float64(i))
			weight := k.values[i] + (k.values[i+1]-k.values[i])*fraction
			sum += count * weight
		}
		start = end
	}
	return sum
}

func (k wideKernel) apply(source *sourceBlocks, sourceFrames, center, radius int64, phase float64) (float64, error) {
	first, end := bounds(center, radius, sourceFrames)
	var sum, gain float64
	for first < end {
		last := first + min(blockSize, end-first)
		samples, err := source.window(first, last)
		if err != nil {
			return 0, err
		}
		if first == 0 {
			weight := k.tail(float64(center) + 1 + phase)
			sum += weight * samples[0]
			gain += weight
		}
		for i, sample := range samples {
			weight := k.weight(float64(first-center+int64(i)) - phase)
			sum += weight * sample
			gain += weight
		}
		if last == sourceFrames {
			weight := k.tail(float64(sourceFrames-center) - phase)
			sum += weight * samples[len(samples)-1]
			gain += weight
		}
		first = last
	}
	return sum / gain, nil
}
