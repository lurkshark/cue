package playback

import (
	"context"
	"errors"
	"io"
)

type Source struct {
	Name string
	Open func() (SourceReader, int64, error)
}

type SourceReader interface {
	io.ReaderAt
	io.Closer
}

type DecodeBudget func(sourceFrames int64) error

type OpenOptions struct {
	Context      context.Context
	Peaks        bool
	MP3Index     []byte
	BeforeDecode DecodeBudget
}

type ReadOptions struct {
	Context      context.Context
	BeforeDecode DecodeBudget
}

func (o ReadOptions) check() error {
	if o.Context != nil {
		return o.Context.Err()
	}
	return nil
}

func (o ReadOptions) reserve(frames int64) error {
	if err := o.check(); err != nil {
		return err
	}
	err := reserve(o.BeforeDecode, frames)
	if canceled := o.check(); canceled != nil {
		return canceled
	}
	return err
}

type Facts struct {
	Format     string
	SampleRate int64
	Channels   int
	Frames     int64
	DurationMS int64
	Digest     string
	Peaks      *Peaks   // Nil unless requested.
	Trim       *MP3Trim // Nil when unknown or not MP3.
}

type Peaks struct {
	Channels []float64
	Mono     float64
}

type MP3Trim struct {
	EncoderDelayFrames   int64
	EncoderPaddingFrames int64
}

type CheckResult struct {
	Silent bool
}

type Frame = [2]int16

type Origin struct {
	Name       string
	Digest     string
	SampleRate int64
	Frame      int64
}

type ListeningChannel string

const (
	ListeningAverage ListeningChannel = "average"
	ListeningLeft    ListeningChannel = "left"
	ListeningRight   ListeningChannel = "right"
)

var (
	ErrTooComplex    = errors.New("audio read exceeds the working-memory limit")
	ErrMissing       = errors.New("missing audio source")
	ErrUnsupported   = errors.New("unsupported audio format")
	ErrTruncated     = errors.New("truncated audio source")
	ErrPartialFrame  = errors.New("incomplete final audio frame")
	ErrDecode        = errors.New("cannot decode audio")
	ErrChangedSource = errors.New("audio source changed")
	ErrInvalidRange  = errors.New("invalid audio frame range")
)
