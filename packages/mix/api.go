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
type OpenOptions = playback.OpenOptions

// ReadOptions supplies the decode budget for a read, check or write.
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
type Value = playback.Value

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
)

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

// WriteWAV writes the value as stereo PCM16 at WorkingRate.
func WriteWAV(w io.Writer, value Value, options ReadOptions) error {
	return playback.WriteWAV(w, value, options)
}

// WriteListeningWAV writes the value as mono PCM16 at 16 kHz and reports
// which channel or combination of channels it used.
func WriteListeningWAV(w io.Writer, value Value, options ReadOptions) (ListeningChannel, error) {
	return playback.WriteListeningWAV(w, value, options)
}
