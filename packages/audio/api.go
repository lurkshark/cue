package audio

import (
	"github.com/lurkshark/cue/packages/audio/internal/limiter"
	"github.com/lurkshark/cue/packages/audio/internal/loudness"
	"github.com/lurkshark/cue/packages/audio/internal/resample"
)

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

// LoudnessMeter measures stereo audio at 48 kHz. Its zero value is ready to use.
type LoudnessMeter struct {
	meter loudness.Meter
}

// LoudnessResult contains the measurements for one program. A nil field
// indicates that the audio could not support that measurement.
type LoudnessResult struct {
	IntegratedLUFS   *float64
	MaxMomentaryLUFS *float64
	MaxShortTermLUFS *float64
	RangeLU          *float64
	TruePeakDBTP     *float64
}

// Add consumes the next block of frames in playback order. Each frame contains
// the left sample followed by the right sample, with 1 representing full scale.
func (m *LoudnessMeter) Add(block [][2]float64) {
	m.meter.Add(block)
}

// Result returns the measurements for the supplied audio.
func (m *LoudnessMeter) Result() LoudnessResult {
	return LoudnessResult(m.meter.Result())
}

// LoudnessTrialMeter measures integrated loudness and checks an optional
// true peak ceiling for a stream of 48 kHz stereo frames.
type LoudnessTrialMeter struct {
	meter *loudness.TrialMeter
}

// LoudnessTrialResult reports integrated LUFS, or nil when absent, and whether
// a measured true peak strictly exceeds the supplied ceiling. The flag is
// false when the ceiling or peak measurement is absent.
type LoudnessTrialResult struct {
	IntegratedLUFS     *float64
	PeakExceedsCeiling bool
}

// NewLoudnessTrialMeter starts a trial with the given dBTP ceiling. It returns
// an error for a nonfinite ceiling. Pass nil for integrated loudness alone.
func NewLoudnessTrialMeter(ceilingDBTP *float64) (*LoudnessTrialMeter, error) {
	meter, err := loudness.NewTrialMeter(ceilingDBTP)
	if err != nil {
		return nil, err
	}
	return &LoudnessTrialMeter{meter: meter}, nil
}

// Add consumes the next block of left-right sample pairs in playback order.
// The caller may reuse the block's storage after Add returns.
func (m *LoudnessTrialMeter) Add(block [][2]float64) {
	m.meter.Add(block)
}

// Result returns the measurements so far and leaves the meter open for Add.
func (m *LoudnessTrialMeter) Result() LoudnessTrialResult {
	return LoudnessTrialResult(m.meter.Result())
}

// LimitTruePeak applies gainDB and a true peak ceiling to 48 kHz stereo.
// Supply blocks in playback order, with left followed by right in each frame
// and 1 representing full scale. It returns the program in the same frame
// positions and the largest reduction from the requested gain, in dB. Gain,
// ceiling, and samples must be finite, and the ceiling must be at most 0 dBTP.
func LimitTruePeak(gainDB, ceilingDBTP float64, blocks ...[][2]float64) (frames [][2]float64, maxReductionDB float64, err error) {
	return limiter.Apply(gainDB, ceilingDBTP, blocks)
}

// TruePeakLimiter streams gain and true peak limiting for 48 kHz stereo.
type TruePeakLimiter struct {
	stream *limiter.Stream
}

// NewTruePeakLimiter starts a stream with the gain and ceiling used by
// LimitTruePeak. Add and Finish call emit synchronously with completed stereo
// frames in playback order. The callback may use a block until it returns.
// A callback error stops the stream and is returned by the active call.
func NewTruePeakLimiter(gainDB, ceilingDBTP float64, emit func([][2]float64) error) (*TruePeakLimiter, error) {
	stream, err := limiter.NewStream(gainDB, ceilingDBTP, emit)
	if err != nil {
		return nil, err
	}
	return &TruePeakLimiter{stream: stream}, nil
}

// Add consumes the next block in playback order. The caller may reuse the
// block's storage when Add returns.
func (l *TruePeakLimiter) Add(block [][2]float64) error {
	return l.stream.Add(block)
}

// Finish sends any remaining frames to the callback and returns the program's
// maximum reduction in dB.
func (l *TruePeakLimiter) Finish() (maxReductionDB float64, err error) {
	return l.stream.Finish()
}
