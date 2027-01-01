package playback

import (
	"errors"
	"io"
)

var errUnavailable = errors.New("audio playback unavailable")

type Value struct{}

func Open(Source, OpenOptions) (Facts, Value, error) {
	return Facts{}, Value{}, errUnavailable
}

func Check(Source, ReadOptions) (CheckResult, error) {
	return CheckResult{}, errUnavailable
}

// Frames reports the length of v on the working clock.
func (Value) Frames() int64 { return 0 }

// RecipeDigest identifies the input bytes and operations that produced v.
func (Value) RecipeDigest() string { return "" }

// Origins lists the source contributions for one frame on v's working clock.
func (Value) Origins(int64) ([]Origin, error) { return nil, errUnavailable }

// Clip selects a nonempty range relative to v's first frame.
func (Value) Clip(start, end int64) (Value, error) { return Value{}, errUnavailable }

// Read fills dst with the frames starting at start on v's working clock.
// A refused decode or changed source leaves dst untouched.
func (Value) Read(start int64, dst []Frame, options ReadOptions) error { return errUnavailable }

// MP3Index returns a caller-owned copy of the reusable index, or nil for WAV.
func (Value) MP3Index() []byte { return nil }

func WriteWAV(io.Writer, Value, ReadOptions) error {
	return errUnavailable
}

func WriteListeningWAV(io.Writer, Value, ReadOptions) (ListeningChannel, error) {
	return "", errUnavailable
}
