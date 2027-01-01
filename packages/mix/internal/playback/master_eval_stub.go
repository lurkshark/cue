package playback

import (
	"context"
	"errors"
	"fmt"
)

type Measurements struct {
	FrameInterval
	IntegratedLUFS *float64
	TruePeakDBTP   *float64
	SamplePeak     float64
}

type WorkOptions struct {
	Context context.Context
	ReadOptions
	Progress func(completedFrames, totalFrames int64)
}

var ErrUnmeasurable = errors.New("integrated loudness cannot be measured")

type UnreachableLoudnessError struct {
	LoudestLUFS float64
}

func (e *UnreachableLoudnessError) Error() string {
	return fmt.Sprintf("loudest target within the peak reduction limit is %.1f LUFS", e.LoudestLUFS)
}

func Master(value Value, targetLUFS, ceilingDBTP float64, options WorkOptions) (Value, Measurements, error) {
	return Value{}, Measurements{}, errors.New("mastering is unavailable")
}

func Measure(value Value, intervals []FrameInterval, options WorkOptions) ([]Measurements, error) {
	return nil, errors.New("measurement is unavailable")
}
