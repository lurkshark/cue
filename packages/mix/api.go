// Package mix describes source audio and decodes it on demand.
package mix

import (
	"io"

	"github.com/lurkshark/cue/packages/mix/internal/playback"
)

// WorkingRate is the sampling rate of every Value.
const WorkingRate = 48000

// Source supplies the name and a fresh random-access reader for each access.
// The reader's byte length is reported by Source.Open. The package closes the
// reader when it is done with the access.
type Source = playback.Source

// SourceReader is the random-access reader returned by Source.Open.
type SourceReader = playback.SourceReader

// DecodeBudget announces how many native source frames are about to be decoded.
// Returning an error refuses that work. A nil function allows the decode.
type DecodeBudget = playback.DecodeBudget

// OpenOptions requests optional peaks and supplies an optional saved MP3 index.
// A cached index can be reused for an identical source and ignored otherwise.
// A nil Context allows the operation to run without cancellation.
type OpenOptions = playback.OpenOptions

// ReadOptions supplies cancellation and the decode budget for operations that
// read samples. A nil Context allows the operation to run without cancellation.
type ReadOptions = playback.ReadOptions

// Facts describes the source on its native clock, after any confirmed MP3 trim.
type Facts = playback.Facts

// Peaks contains one absolute peak per native channel and the signed-average
// mono peak. The amplitudes are relative to PCM16 full scale.
type Peaks = playback.Peaks

// MP3Trim gives the encoder delay and padding declared for a usable trim.
type MP3Trim = playback.MP3Trim

// CheckResult reports whether the decoded source is silent in all channels.
type CheckResult = playback.CheckResult

// Frame is one signed PCM16 stereo pair, left channel first.
type Frame = playback.Frame

// Origin identifies a contributing source frame on its native, trimmed clock.
// Its frame number is the source timestamp rounded down to a frame.
type Origin = playback.Origin

// Value is immutable audio on the working clock. Frame ranges are half-open.
// Its frame count, recipe digest, origins and clips are available without decoding.
// ReadWithClipping reads preview samples and reports samples outside the PCM16 range.
type Value = playback.Value

// CrossfadeCurve selects the amplitude weights in an overlap.
type CrossfadeCurve = playback.CrossfadeCurve

const (
	CrossfadeEqualPower = playback.CrossfadeEqualPower
	CrossfadeLinear     = playback.CrossfadeLinear
)

// JoinPart places Value after Gap silent frames or Overlap crossfade frames.
// A zero Curve selects an equal-power crossfade.
type JoinPart = playback.JoinPart

// Join identifies a hard cut (Start == End) or crossfade on the value's clock.
type Join = playback.Join

// CutWarning identifies an audible hard cut and an optional quieter boundary.
type CutWarning = playback.CutWarning

// Reflection is a delayed mono return with its own level, pan and optional low-pass.
type Reflection = playback.Reflection

// EnvelopeInterval sets a linear amplitude multiplier in a half-open frame range.
// FadeIn and FadeOut are lengths in frames. A Target of zero mutes the interval.
type EnvelopeInterval = playback.EnvelopeInterval

// ClippedSample identifies a channel sample outside the PCM16 range during ReadWithClipping.
type ClippedSample = playback.ClippedSample

// FrameInterval is a half-open interval on the working clock.
type FrameInterval = playback.FrameInterval

// Loop repeats the trimmed source with equal-power overlaps. End is the
// exclusive end frame on the mix clock, before any reflection tail.
type Loop = playback.Loop

// Ducking attenuates only its placed sound. Speech intervals are on the mix
// clock. GainDB is nonpositive, with zero leaving the sound unchanged.
type Ducking = playback.Ducking

// PlacedSound describes a dry value and its placement and treatment. Start
// and SuppressBase use the mix clock. TrimStart and TrimEnd count frames
// inward from the dry value's ends. NormalizePeak, if set, is a linear peak
// target relative to full scale, applied to the trimmed source before other
// treatment. Fades and moving pan cover the whole direct span, including
// any loop. Pan balances the direct sound. Reflections have their own pan.
type PlacedSound = playback.PlacedSound

// StemGroup names a group and lists its placed sounds in summation order.
type StemGroup = playback.StemGroup

// StemOptions assigns the base to a named group and selects the groups that
// are summed into the unscored mix, in addition to the whole mix. It carries
// the shared read options.
type StemOptions = playback.StemOptions

// StemSet contains the named groups and their unscored and whole sums.
// Each value uses the entire mix clock. Read or write Whole to commit the
// mix using the same grouped PCM16 encoding as the stems.
type StemSet = playback.StemSet

// MixLevels reports the unclamped peak relative to full scale and the
// number of individual channel samples whose absolute amplitude exceeds it.
type MixLevels = playback.MixLevels

// ListeningChannel identifies the signal used in a mono listening file.
type ListeningChannel = playback.ListeningChannel

const (
	ListeningAverage = playback.ListeningAverage
	ListeningLeft    = playback.ListeningLeft
	ListeningRight   = playback.ListeningRight
)

var (
	ErrMissing       = playback.ErrMissing
	ErrUnsupported   = playback.ErrUnsupported
	ErrTruncated     = playback.ErrTruncated
	ErrPartialFrame  = playback.ErrPartialFrame
	ErrDecode        = playback.ErrDecode
	ErrChangedSource = playback.ErrChangedSource
	ErrInvalidRange  = playback.ErrInvalidRange
	ErrMixOverload   = playback.ErrMixOverload
)

// ErrTooComplex indicates that reading the selected audio would exceed the
// working-memory limit.
var ErrTooComplex = playback.ErrTooComplex

// Open identifies the format by content, validates its structure and returns
// source facts and an immutable value. It decodes only if peaks are requested.
// On failure the facts and value are zero.
func Open(source Source, options OpenOptions) (Facts, Value, error) {
	return playback.Open(source, options)
}

// Check decodes the full source once and distinguishes silence from damage.
func Check(source Source, options ReadOptions) (CheckResult, error) {
	return playback.Check(source, options)
}

// Silence describes frames of stereo silence without a source.
func Silence(frames int64) (Value, error) {
	return playback.Silence(frames)
}

// Concat describes an ordered sequence with optional gaps and crossfades.
func Concat(parts []JoinPart) (Value, error) {
	return playback.Concat(parts)
}

// Mix describes the base and ordered sounds, retaining the last sound or
// reflection tail. Use ReadMix for preview PCM and overload measurements. A mix read
// or write without a clipping report fails if a sample would saturate.
func Mix(base Value, sounds []PlacedSound) (Value, error) {
	return playback.Mix(base, sounds)
}

// SpeechIntervals measures active speech in 20 ms windows on a dry dialogue
// value after any boundary fades. It joins breaks shorter than 500 ms.
func SpeechIntervals(dialogue Value, options ReadOptions) ([]FrameInterval, error) {
	return playback.SpeechIntervals(dialogue, options)
}

// Stems describes the groups, their unscored sum, and the whole mix. The
// base is suppressed as in Mix. Reads and writes fail if a group or sum
// being rendered does not fit in signed PCM16.
func Stems(base Value, groups []StemGroup, options StemOptions) (StemSet, error) {
	return playback.Stems(base, groups, options)
}

// ReadMix reads preview PCM and optional reports of each overloaded channel
// sample, even when more than one channel overloads in the same frame.
// The reported samples are on the unclamped PCM16 scale.
func ReadMix(value Value, start int64, dst []Frame, options ReadOptions, onOverload func(ClippedSample)) (MixLevels, error) {
	return playback.ReadMix(value, start, dst, options, onOverload)
}

// WriteWAV writes the value as stereo PCM16 at WorkingRate.
func WriteWAV(w io.Writer, value Value, options ReadOptions) error {
	return playback.WriteWAV(w, value, options)
}

// WriteListeningWAV writes the value as mono PCM16 at 16 kHz and reports
// which channel or combination of channels it used.
func WriteListeningWAV(w io.Writer, value Value, options ReadOptions) (ListeningChannel, error) {
	return playback.WriteListeningWAV(w, value, options)
}

// Measurements describes finished PCM in one half-open interval of the value.
// Nil loudness and true peak indicate that the signal cannot support the
// respective measurement. Sample peak is linear relative to full scale.
type Measurements = playback.Measurements

// WorkOptions carries ReadOptions and progress for Measure and Master.
// Progress runs synchronously and receives the completed and total frames in
// the current pass. It may cancel the read context. The completed count can
// restart when a new pass begins.
type WorkOptions = playback.WorkOptions

// ErrUnmeasurable indicates that integrated loudness cannot be measured.
var ErrUnmeasurable = playback.ErrUnmeasurable

// UnreachableLoudnessError reports the loudest target the audio could reach
// at the requested ceiling within the allowed peak reduction.
type UnreachableLoudnessError = playback.UnreachableLoudnessError

// Master measures value and returns a value with one program-wide gain and
// any needed peak reduction. The report describes the returned audio.
func Master(value Value, targetLUFS, ceilingDBTP float64, options WorkOptions) (Value, Measurements, error) {
	return playback.Master(value, targetLUFS, ceilingDBTP, options)
}

// Measure reports finished PCM in each half-open interval, in the supplied
// order. An empty slice selects the whole value and returns one report.
func Measure(value Value, intervals []FrameInterval, options WorkOptions) ([]Measurements, error) {
	return playback.Measure(value, intervals, options)
}

// Analysis describes levels and time-localized observations in one interval
// of a value. Peaks and RMS are linear amplitudes relative to full scale.
type Analysis = playback.Analysis

// Tone describes a sustained frequency and its spectral concentration.
type Tone = playback.Tone

// Attack describes an onset at a frame and the rise above its recent level.
type Attack = playback.Attack

// Analyze measures the selected range and returns positions in the value's
// frame clock. A nil interval selects the whole value.
func Analyze(value Value, interval *FrameInterval, options ReadOptions) (Analysis, error) {
	return playback.Analyze(value, interval, options)
}

// SoundMatch describes one candidate occurrence of a sample within a value.
type SoundMatch = playback.SoundMatch

// SearchSound finds occurrences of sample in the selected target interval,
// in score order. A nil interval selects the whole target.
func SearchSound(value, sample Value, interval *FrameInterval, options ReadOptions) ([]SoundMatch, error) {
	return playback.SearchSound(value, sample, interval, options)
}

// Windows partitions a value into half-open intervals of the given length
// and overlap in frames. The last window can be shorter than length.
func Windows(value Value, length, overlap int64) ([]FrameInterval, error) {
	return playback.Windows(value, length, overlap)
}
