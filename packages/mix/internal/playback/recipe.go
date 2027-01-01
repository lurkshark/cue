package playback

import (
	"fmt"
	"math"
)

// An audioShape works on its own frame clock. A Value can select any window
// on that clock without restarting effects or rebasing their parameters.
type audioShape interface {
	scan(*readSession, frameRange) error
	open(*readSession, frameRange) sampleReader
	origins([]Origin, int64) []Origin
	joins([]Join, frameRange) []Join
}

type stereoSample [2]float64

type sampleReader interface {
	next() (stereoSample, error)
}

// First walk the requested ranges to check every source and reserve the entire
// decode cost. The same recipe is then streamed using those verified readers.
type readSession struct {
	sources map[*mediaSource]SourceReader
	cost    int64
}

func (s *readSession) close() {
	for _, source := range s.sources {
		source.Close()
	}
}

func (s *readSession) add(source *mediaSource, cost int64) error {
	if s.sources[source] == nil {
		input, err := source.reopen()
		if err != nil {
			return err
		}
		s.sources[source] = input
	}
	if cost > math.MaxInt64-s.cost {
		return fmt.Errorf("%w: decode frame count exceeds %d", ErrInvalidRange, int64(math.MaxInt64))
	}
	s.cost += cost
	return nil
}

func (v Value) prepareRead(selected frameRange, options ReadOptions, passes int64) (*readSession, error) {
	s := &readSession{sources: make(map[*mediaSource]SourceReader)}
	err := v.scan(s, selected)
	if err == nil {
		if s.cost > math.MaxInt64/passes {
			err = fmt.Errorf("%w: decode frame count exceeds %d", ErrInvalidRange, int64(math.MaxInt64))
		} else {
			err = reserve(options.BeforeDecode, s.cost*passes)
		}
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (v Value) scan(s *readSession, selected frameRange) error {
	if selected.length() == 0 {
		return nil
	}
	selected.start += v.start
	selected.end += v.start
	if v.media != nil {
		return s.add(v.media, v.plan(selected).cost())
	}
	return v.shape.scan(s, selected)
}

func (v Value) openSamples(s *readSession, selected frameRange) sampleReader {
	selected.start += v.start
	selected.end += v.start
	if v.media == nil {
		return v.shape.open(s, selected)
	}
	return &sourceSamples{value: v, source: s.sources[v.media], remaining: selected}
}

type sourceSamples struct {
	value     Value
	source    SourceReader
	remaining frameRange
	pcm       frameReader
	buffer    []Frame
	pending   []Frame
}

func (r *sourceSamples) next() (stereoSample, error) {
	if len(r.pending) == 0 {
		if err := r.fill(); err != nil {
			return stereoSample{}, named(r.value.media.source, err)
		}
	}
	frame := r.pending[0]
	r.pending = r.pending[1:]
	return stereoSample{float64(frame[0]), float64(frame[1])}, nil
}

func (r *sourceSamples) fill() error {
	if r.pcm == nil {
		var err error
		r.pcm, err = r.value.render(r.source, r.remaining, r.value.plan(r.remaining))
		if err != nil {
			return err
		}
		r.buffer = make([]Frame, min(blockFrames, r.remaining.length()))
	}
	count := min(int64(len(r.buffer)), r.remaining.length())
	r.pending = r.buffer[:count]
	r.remaining.start += count
	return r.pcm.readFrames(r.pending)
}

type previewReader struct {
	input  sampleReader
	at     int64
	onClip func(ClippedSample)
}

func (p *previewReader) readFrames(dst []Frame) error {
	for i := range dst {
		samples, err := p.input.next()
		if err != nil {
			return err
		}
		for channel, sample := range samples {
			if p.onClip != nil && (sample > 32767 || sample < -32768) {
				p.onClip(ClippedSample{Frame: p.at, Channel: channel, Sample: sample})
			}
			dst[i][channel] = quantizePCM16(sample)
		}
		p.at++
	}
	return nil
}
