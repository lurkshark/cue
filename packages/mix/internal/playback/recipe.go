package playback

import (
	"fmt"
	"math"
)

// An audioShape works on its own frame clock. A Value can select any window
// on that clock without restarting effects or rebasing their parameters.
type audioShape interface {
	scan(*readSession, frameRange) (int64, error)
	open(*readSession, frameRange) sampleReader
	origins([]Origin, int64) []Origin
	joins(*joinScan, frameRange) error
}

type stereoSample [2]float64

type sampleReader interface {
	next() (stereoSample, error)
}

// Plan memory and native decoding for the selected ranges first. Only then
// verify the sources, reserve decoding and stream the recipe.
const (
	readMemoryLimit = 64 << 20
	readOverhead    = 4 << 20 // Stack, I/O and fixed operation scratch space.
	readerOverhead  = 512     // Reader object, allocator rounding and links.
	sourceOverhead  = 256     // Source registry, input and file bookkeeping.
	maxReadDepth    = 512     // Bound stack used while planning and rendering.
)

type readSession struct {
	sources     map[*mediaSource]SourceReader
	sourceOrder []*mediaSource
	peaks       map[*normalizeShape]normalizationPeak
	cost        int64
	peakCost    int64
	options     ReadOptions
	memory      int64
	extra       int64
	depth       int
	verifyOnly  bool
}

func (s *readSession) close() {
	for _, source := range s.sources {
		if source != nil {
			source.Close()
		}
	}
}

func (s *readSession) add(source *mediaSource, cost int64) error {
	if _, exists := s.sources[source]; !exists {
		s.sources[source] = nil
		s.sourceOrder = append(s.sourceOrder, source)
		if err := s.checkMemory(0); err != nil {
			return err
		}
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
	s := newReadSession(options)
	err := s.plan(v, selected)
	if err == nil {
		err = s.prepare(passes)
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func newReadSession(options ReadOptions) *readSession {
	return &readSession{options: options, sources: make(map[*mediaSource]SourceReader)}
}

func (s *readSession) checkMemory(memory int64) error {
	registry := int64(len(s.sources)+len(s.peaks)) * sourceOverhead
	if readOverhead+registry+max(memory, s.memory)+s.extra >= readMemoryLimit {
		return ErrTooComplex
	}
	return nil
}

func (s *readSession) plan(v Value, selected frameRange) error {
	memory, err := v.scan(s, selected)
	if err != nil {
		return err
	}
	s.memory = max(s.memory, memory)
	return s.checkMemory(0)
}

func (s *readSession) prepare(passes int64) error {
	for _, source := range s.sourceOrder {
		input, err := source.reopen(s.options)
		if err != nil {
			return err
		}
		s.sources[source] = input
	}
	streamCost := s.cost - s.peakCost
	if streamCost > (math.MaxInt64-s.peakCost)/passes {
		return fmt.Errorf("%w: decode frame count exceeds %d", ErrInvalidRange, int64(math.MaxInt64))
	}
	return s.options.reserve(s.peakCost + streamCost*passes)
}

func (v Value) scan(s *readSession, selected frameRange) (int64, error) {
	if err := s.options.check(); err != nil {
		return 0, err
	}
	if selected.length() == 0 {
		return 0, nil
	}
	if s.depth == maxReadDepth {
		return 0, ErrTooComplex
	}
	s.depth++
	defer func() { s.depth-- }()
	selected.start += v.start
	selected.end += v.start
	if v.media != nil {
		plan := v.plan(selected)
		var memory int64
		if !s.verifyOnly {
			memory = readerOverhead + 8*min(blockFrames, max(selected.length(), plan.target.length()))
			if v.media.clock.rate != workingRate {
				memory += 8 * v.media.clock.converterWindow(workingRate, selected.length())
			}
			if v.media.mp3 != nil {
				memory += 256 << 10
			}
		}
		return memory, s.add(v.media, plan.cost())
	}
	return v.shape.scan(s, selected)
}

func (v Value) openSamples(s *readSession, selected frameRange) sampleReader {
	selected.start += v.start
	selected.end += v.start
	if v.media == nil {
		return v.shape.open(s, selected)
	}
	return &sourceSamples{value: v, source: s.sources[v.media], remaining: selected, options: s.options}
}

func (v Value) openPreview(session *readSession, selected frameRange) *previewReader {
	return &previewReader{input: v.openSamples(session, selected), at: selected.start, options: session.options, strict: v.strictMixPCM()}
}

type sourceSamples struct {
	value     Value
	source    SourceReader
	remaining frameRange
	pcm       frameReader
	buffer    []Frame
	pending   []Frame
	options   ReadOptions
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
		r.pcm, err = r.value.render(r.source, r.remaining, r.value.plan(r.remaining), r.options)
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
	options ReadOptions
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
		if i%256 == 0 {
			if err := p.options.check(); err != nil {
				return err
			}
		}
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
					if err := p.options.check(); err != nil {
						return err
					}
				}
			}
			if p.measure != nil {
				p.measure(position)
				if err := p.options.check(); err != nil {
					return err
				}
			}
		}
		dst[i] = Frame{quantizePCM16(samples[0]), quantizePCM16(samples[1])}
		p.at++
	}
	return p.options.check()
}
