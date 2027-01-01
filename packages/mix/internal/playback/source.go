package playback

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
)

type mediaSource struct {
	source   Source
	size     int64
	digest   [sha256.Size]byte
	clock    sampleClock
	channels int
	wavData  int64
	mp3      *mp3Layout
}

func Open(source Source, options OpenOptions) (Facts, Value, error) {
	stored, input, err := inspect(source, options.MP3Index)
	if err != nil {
		return Facts{}, Value{}, err
	}
	defer input.Close()

	facts := Facts{
		Format: "wav", SampleRate: stored.clock.rate, Channels: stored.channels,
		Frames: stored.clock.frames, Digest: fmt.Sprintf("%x", stored.digest),
	}
	if stored.mp3 != nil {
		facts.Format = "mp3"
		if stored.mp3.trim != nil {
			trim := *stored.mp3.trim
			facts.Trim = &trim
		}
	}
	facts.DurationMS, err = stored.clock.lengthAt(1000)
	if err != nil {
		return Facts{}, Value{}, named(source, err)
	}
	length, err := stored.clock.lengthAt(workingRate)
	if err != nil {
		return Facts{}, Value{}, named(source, err)
	}
	if options.Peaks {
		facts.Peaks, err = stored.measure(input, options.BeforeDecode)
		if err != nil {
			return Facts{}, Value{}, err
		}
	}
	digest := sha256.Sum256(append([]byte("mix:source:v1\x00"), stored.digest[:]...))
	return facts, Value{media: stored, frames: length, digest: digest}, nil
}

func Check(source Source, options ReadOptions) (CheckResult, error) {
	stored, input, err := inspect(source, nil)
	if err != nil {
		return CheckResult{}, err
	}
	defer input.Close()

	peaks, err := stored.measure(input, options.BeforeDecode)
	if err != nil {
		return CheckResult{}, err
	}
	return CheckResult{Silent: peaks.Channels[0] == 0 && (stored.channels == 1 || peaks.Channels[1] == 0)}, nil
}

func inspect(source Source, savedIndex []byte) (*mediaSource, SourceReader, error) {
	input, size, err := openInput(source)
	if err != nil {
		return nil, nil, named(source, err)
	}
	stored := &mediaSource{source: source, size: size}
	if err := stored.inspect(input, savedIndex); err != nil {
		input.Close()
		return nil, nil, named(source, err)
	}
	return stored, input, nil
}

func (s *mediaSource) inspect(input io.ReaderAt, savedIndex []byte) error {
	var signature [4]byte
	n, err := input.ReadAt(signature[:min(int64(len(signature)), s.size)], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	switch {
	case bytes.Equal(signature[:n], []byte("RIFF")):
		if err := s.inspectWAV(input); err != nil {
			return err
		}
	case bytes.HasPrefix(signature[:n], []byte("ID3")),
		n >= 2 && signature[0] == 0xff && signature[1]&0xe0 == 0xe0:
		return s.inspectMP3(input, savedIndex)
	default:
		return ErrUnsupported
	}
	s.digest, err = byteDigest(input, s.size)
	return err
}

func openInput(source Source) (SourceReader, int64, error) {
	if source.Open == nil {
		return nil, 0, ErrMissing
	}
	input, size, err := source.Open()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, 0, fmt.Errorf("%w: %w", ErrMissing, err)
		}
		return nil, 0, err
	}
	if input == nil {
		return nil, 0, ErrMissing
	}
	if size < 0 {
		input.Close()
		return nil, 0, fmt.Errorf("%w: negative source size", ErrDecode)
	}
	return input, size, nil
}

func named(source Source, err error) error {
	return fmt.Errorf("%q: %w", source.Name, err)
}

func byteDigest(input io.ReaderAt, size int64) ([sha256.Size]byte, error) {
	digest := sha256.New()
	if _, err := io.CopyN(digest, io.NewSectionReader(input, 0, size), size); err != nil {
		return [sha256.Size]byte{}, readError(err, ErrTruncated)
	}
	return [sha256.Size]byte(digest.Sum(nil)), nil
}

type checkedSourceReader struct {
	io.ReaderAt
	check func() error
}

func (r checkedSourceReader) ReadAt(p []byte, at int64) (int, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	return r.ReaderAt.ReadAt(p, at)
}

func (s *mediaSource) reopen(check func() error) (SourceReader, error) {
	if check != nil {
		if err := check(); err != nil {
			return nil, err
		}
	}
	input, size, err := openInput(s.source)
	if err != nil {
		return nil, named(s.source, fmt.Errorf("%w: %w", ErrChangedSource, err))
	}
	if size != s.size {
		input.Close()
		return nil, named(s.source, ErrChangedSource)
	}
	var reader io.ReaderAt = input
	if check != nil {
		reader = checkedSourceReader{input, check}
	}
	digest, err := byteDigest(reader, size)
	if err != nil {
		input.Close()
		if check != nil {
			if canceled := check(); canceled != nil {
				return nil, canceled
			}
		}
		return nil, named(s.source, fmt.Errorf("%w: %w", ErrChangedSource, err))
	}
	if digest != s.digest {
		input.Close()
		return nil, named(s.source, ErrChangedSource)
	}
	return input, nil
}

func readError(err, kind error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return kind
	}
	return err
}

func decodeError(err error) error {
	return fmt.Errorf("%w: %v", ErrDecode, err)
}

func reserve(budget DecodeBudget, frames int64) error {
	if budget != nil && frames > 0 {
		return budget(frames)
	}
	return nil
}

func (s *mediaSource) measure(input io.ReaderAt, budget DecodeBudget) (*Peaks, error) {
	raw := s.clock.frames
	var skip int64
	if s.mp3 != nil {
		raw, skip = s.mp3.frames, s.mp3.lead
	}
	plan := s.planDecode(frameRange{0, raw}, true)
	if err := reserve(budget, plan.cost()); err != nil {
		return nil, err
	}
	meter := peakMeter{}
	if raw > 0 {
		reader, err := s.openPCM(input, plan)
		if err != nil {
			return nil, named(s.source, err)
		}
		block := make([]Frame, blockFrames)
		for at := int64(0); at < raw; {
			n := min(int64(len(block)), raw-at)
			if err := reader.readFrames(block[:n]); err != nil {
				return nil, named(s.source, err)
			}
			first, end := max(at, skip), min(at+n, skip+s.clock.frames)
			if first < end {
				meter.add(block[first-at : end-at])
			}
			at += n
		}
	}
	return &Peaks{
		Channels: []float64{float64(meter.left) / 32768, float64(meter.right) / 32768}[:s.channels:s.channels],
		Mono:     float64(meter.sum) / (2 * 32768),
	}, nil
}

type peakMeter struct {
	left, right, sum int32
}

func (m *peakMeter) add(frames []Frame) {
	for _, frame := range frames {
		left, right := int32(frame[0]), int32(frame[1])
		m.left = max(m.left, left, -left)
		m.right = max(m.right, right, -right)
		m.sum = max(m.sum, left+right, -left-right)
	}
}
