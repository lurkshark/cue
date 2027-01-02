package playback

import (
	"fmt"
	"math"
)

type CrossfadeCurve uint8

const (
	CrossfadeEqualPower CrossfadeCurve = iota
	CrossfadeLinear
)

type JoinPart struct {
	Value   Value
	Gap     int64
	Overlap int64
	Curve   CrossfadeCurve
}

type Join struct{ Start, End int64 }

type CutWarning struct {
	Frame          int64
	SuggestedFrame *int64
}

type Reflection struct {
	DelayMS   int64
	GainDB    float64
	Pan       float64
	LowpassHz *float64
}

type EnvelopeInterval struct {
	Start, End      int64
	FadeIn, FadeOut int64
	Target          float64
}

type ClippedSample struct {
	Frame   int64   // Position on the value's working clock.
	Channel int     // 0 for left and 1 for right.
	Sample  float64 // Unclamped sample on the PCM16 scale.
}

func invalidValue(name string) error {
	return fmt.Errorf("%w: %s must be an audio value", ErrInvalidRange, name)
}

func checkInteger(name string, value, low, high int64) error {
	if value < low || value > high {
		return fmt.Errorf("%w: %s = %d, allowed range %d to %d", ErrInvalidRange, name, value, low, high)
	}
	return nil
}

func checkNumber(name string, value, low, high float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < low || value > high {
		return fmt.Errorf("%w: %s = %g, allowed range %g to %g (finite)", ErrInvalidRange, name, value, low, high)
	}
	return nil
}

func checkFades(name string, in, out, frames int64) error {
	if err := checkInteger(name+" in", in, 0, frames); err != nil {
		return err
	}
	if err := checkInteger(name+" out", out, 0, frames); err != nil {
		return err
	}
	if out > frames-in {
		return fmt.Errorf("%w: %s in and out must total at most %d frames, allowed %s out range 0 to %d", ErrInvalidRange, name, frames, name, frames-in)
	}
	return nil
}

type silentShape struct{}

func (silentShape) scan(*readSession, frameRange) (int64, error) { return 0, nil }
func (silentShape) open(*readSession, frameRange) sampleReader   { return silentShape{} }
func (silentShape) origins(out []Origin, _ int64) []Origin       { return out }
func (silentShape) joins(*joinScan, frameRange) error            { return nil }
func (silentShape) next() (stereoSample, error)                  { return stereoSample{}, nil }

func Silence(frames int64) (Value, error) {
	if err := checkInteger("frames", frames, 0, math.MaxInt64); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("silence")
	recipe.integer(frames)
	return recipe.value(silentShape{}, frames), nil
}
