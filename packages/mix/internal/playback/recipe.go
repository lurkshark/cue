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
	sources    map[*mediaSource]SourceReader
	peaks      map[*normalizeShape]float64
	cost       int64
	peakCost   int64
	check      func() error
	verifyOnly bool
}

func (s *readSession) close() {
	for _, source := range s.sources {
		source.Close()
	}
}

func (s *readSession) add(source *mediaSource, cost int64) error {
	if s.sources[source] == nil {
		input, err := source.reopen(s.check)
		if err != nil {
			return err
		}
		s.sources[source] = input
	}
	if s.verifyOnly {
		return nil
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
		err = s.reserve(options, passes)
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *readSession) reserve(options ReadOptions, passes int64) error {
	streamCost := s.cost - s.peakCost
	if streamCost > (math.MaxInt64-s.peakCost)/passes {
		return fmt.Errorf("%w: decode frame count exceeds %d", ErrInvalidRange, int64(math.MaxInt64))
	}
	return reserve(options.BeforeDecode, s.peakCost+streamCost*passes)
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

func (v Value) openPreview(session *readSession, selected frameRange) *previewReader {
	return &previewReader{input: v.openSamples(session, selected), at: selected.start, strict: v.strictMixPCM()}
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
	input   sampleReader
	at      int64
	onClip  func(ClippedSample)
	measure func(ClippedSample)
	strict  bool
}

func (v Value) strictMixPCM() bool {
	shape, ok := v.shape.(interface{ strictMixPCM() bool })
	return ok && shape.strictMixPCM()
}

func outsidePCM16(sample float64) bool {
	return sample > math.MaxInt16 || sample < math.MinInt16 || math.IsNaN(sample)
}

func mixOverload(name string, frame int64, channel int, sample float64) error {
	return fmt.Errorf("%w: %s at frame %d channel %d has sample %g", ErrMixOverload, name, frame, channel, sample)
}

func (p *previewReader) readFrames(dst []Frame) error {
	for i := range dst {
		samples, err := p.input.next()
		if err != nil {
			return err
		}
		for channel, sample := range samples {
			position := ClippedSample{Frame: p.at, Channel: channel, Sample: sample}
			if outsidePCM16(sample) {
				nonNumeric := math.IsNaN(sample)
				if (p.strict && (p.onClip == nil || nonNumeric)) || (nonNumeric && p.measure != nil) {
					return mixOverload("mix", p.at, channel, sample)
				}
				if p.onClip != nil && !nonNumeric {
					p.onClip(position)
				}
			}
			if p.measure != nil {
				p.measure(position)
			}
		}
		dst[i] = Frame{quantizePCM16(samples[0]), quantizePCM16(samples[1])}
		p.at++
	}
	return nil
}
