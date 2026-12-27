package audio

import "github.com/lurkshark/cue/packages/audio/internal/resample"

// OutputFrames reports the length of a full conversion, rounded up to a whole frame.
func OutputFrames(sourceRate, outputRate, sourceFrames int64) (int64, error) {
	return resample.OutputFrames(sourceRate, outputRate, sourceFrames)
}

// Resample converts one channel for the half-open range [start, end) of the
// output timeline. An empty range within the timeline returns zero samples.
// For a nonempty range, read fills each requested block of in-bounds source
// frames beginning at the given absolute source frame. A read error ends the
// conversion with no samples.
func Resample(sourceRate, outputRate, sourceFrames, start, end int64, read func(start int64, dst []float64) error) ([]float64, error) {
	return resample.Range(sourceRate, outputRate, sourceFrames, start, end, read)
}
