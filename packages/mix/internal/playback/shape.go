package playback

import "errors"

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

var errShapePending = errors.New("audio shaping is pending")

func Silence(frames int64) (Value, error) { return Value{}, errShapePending }

func Concat(parts []JoinPart) (Value, error) { return Value{}, errShapePending }

// Gain applies a decibel change to both channels.
func (v Value) Gain(db float64) (Value, error) { return Value{}, errShapePending }

// Fade applies amplitude-linear fades of the supplied lengths in frames.
func (v Value) Fade(inFrames, outFrames int64) (Value, error) { return Value{}, errShapePending }

// Repeat plays count copies, with an optional equal-power overlap in frames.
func (v Value) Repeat(count, overlap int64) (Value, error) { return Value{}, errShapePending }

// Insert places material at a frame boundary, overlapping each existing neighbor.
func (v Value) Insert(at int64, material Value, overlap int64) (Value, error) {
	return Value{}, errShapePending
}

// Remove deletes the half-open range and closes the resulting gap.
func (v Value) Remove(start, end int64) (Value, error) { return Value{}, errShapePending }

// Replace substitutes material for the half-open range without overlaps.
func (v Value) Replace(start, end int64, material Value) (Value, error) {
	return Value{}, errShapePending
}

// Lowpass applies a first-order low-pass filter to both channels.
func (v Value) Lowpass(hz float64) (Value, error) { return Value{}, errShapePending }

// Highpass applies a first-order high-pass filter to both channels.
func (v Value) Highpass(hz float64) (Value, error) { return Value{}, errShapePending }

// Filter applies a high-pass followed by a low-pass. Nil bypasses that stage.
func (v Value) Filter(highpassHz, lowpassHz *float64) (Value, error) {
	return Value{}, errShapePending
}

// Width scales the stereo side signal while preserving the middle.
func (v Value) Width(width float64) (Value, error) { return Value{}, errShapePending }

// Pan balances both channels starting at start and moving linearly to end if supplied.
func (v Value) Pan(start float64, end *float64) (Value, error) { return Value{}, errShapePending }

// Reflections adds the supplied delayed returns and retains the final tail.
func (v Value) Reflections(reflections []Reflection) (Value, error) {
	return Value{}, errShapePending
}

// Envelope applies level changes within the supplied intervals.
func (v Value) Envelope(intervals []EnvelopeInterval) (Value, error) {
	return Value{}, errShapePending
}

// Joins returns the transitions in the value's frame coordinates.
func (v Value) Joins() []Join { return nil }

// CutWarnings measures the audio near hard cuts using the caller's decode budget.
func (v Value) CutWarnings(options ReadOptions) ([]CutWarning, error) { return nil, errShapePending }

// ReadWithClipping fills dst as Read does and calls onClip once per clipped channel
// sample if supplied. Reported positions are on the value's working clock.
func (v Value) ReadWithClipping(start int64, dst []Frame, options ReadOptions, onClip func(ClippedSample)) error {
	return errShapePending
}
