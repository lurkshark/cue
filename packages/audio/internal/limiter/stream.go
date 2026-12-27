package limiter

import (
	"errors"
	"math"

	"github.com/lurkshark/cue/packages/audio/internal/truepeak"
)

const blockFrames = 4096

// Stream limits one stereo program. Work blocks have fixed boundaries
// independent of the blocks supplied to Add.
type Stream struct {
	emit     func([][2]float64) error
	err      error
	finished bool

	gain, gainDB                         float64
	ceiling, ceilingDB, target, targetDB float64
	maximum                              float64

	raw           [][2]float64
	past          int
	sampleRelease float64
	limits        [blockFrames + attack + 1]sampleLimit

	// pcm starts with the left interpolation halo. Each frame after the
	// halo has a sample reduction and, once its gap is analyzed, an envelope.
	pcm        [][2]float64
	reductions []float64
	envelope   []float64
	gapRelease float64
	output     [blockFrames][2]float64
}

func NewStream(gainDB, ceilingDBTP float64, emit func([][2]float64) error) (*Stream, error) {
	if !finite(gainDB) || !finite(ceilingDBTP) || ceilingDBTP > 0 {
		return nil, errors.New("gain and ceiling must be finite, with ceiling at or below 0 dBTP")
	}
	if emit == nil {
		return nil, errors.New("an output callback is required")
	}
	ceiling := math.Pow(10, ceilingDBTP/20)
	target := ceiling * headroom
	if truepeak.Level(target) > ceilingDBTP {
		target = math.Nextafter(target, 0)
	}
	return &Stream{
		emit:          emit,
		gain:          math.Pow(10, gainDB/20),
		gainDB:        gainDB,
		ceiling:       ceiling,
		ceilingDB:     ceilingDBTP,
		target:        target,
		targetDB:      truepeak.Level(target),
		raw:           make([][2]float64, 0, holdFrames+blockFrames+sampleLookahead),
		sampleRelease: 1,
		pcm:           make([][2]float64, truepeak.Radius-1),
	}, nil
}

func (s *Stream) Add(block [][2]float64) error {
	if s.err != nil {
		return s.err
	}
	if s.finished {
		return errors.New("limiter stream is finished")
	}

	for len(block) > 0 {
		count := min(len(block), s.past+blockFrames+sampleLookahead-len(s.raw))
		for _, frame := range block[:count] {
			if !finite(frame[0]) || !finite(frame[1]) {
				s.err = errors.New("stereo samples must be finite")
				return s.err
			}
		}
		s.raw = append(s.raw, block[:count]...)
		block = block[count:]
		if len(s.raw)-s.past == blockFrames+sampleLookahead {
			s.limitSamples(blockFrames)
			s.analyzeGaps(false)
			for len(s.envelope) >= blockFrames+gapLookahead {
				if err := s.write(blockFrames); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Stream) Finish() (float64, error) {
	if s.err != nil {
		return 0, s.err
	}
	if s.finished {
		return s.maximum, nil
	}
	s.finished = true
	for len(s.raw) > s.past {
		s.limitSamples(min(blockFrames, len(s.raw)-s.past))
	}
	s.analyzeGaps(true)
	for len(s.envelope) > 0 {
		if err := s.write(min(blockFrames, len(s.envelope))); err != nil {
			return 0, err
		}
	}
	return s.maximum, nil
}

func (s *Stream) write(count int) error {
	s.limitGaps(count)
	if err := s.emit(s.output[:count:count]); err != nil {
		s.err = err
		return err
	}
	s.pcm = s.pcm[:copy(s.pcm, s.pcm[count:])]
	s.reductions = s.reductions[:copy(s.reductions, s.reductions[count:])]
	s.envelope = s.envelope[:copy(s.envelope, s.envelope[count:])]
	return nil
}
