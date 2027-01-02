package playback

import (
	"fmt"
	"math"
)

type normalizeShape struct {
	dryShape
	target float64 // PCM amplitude
}

type normalizationPeak struct {
	level  float64
	memory int64
}

func (v Value) normalize(target float64) (Value, error) {
	if err := checkNumber("normalization target", target, math.SmallestNonzeroFloat64, 1); err != nil {
		return Value{}, err
	}
	if v.frames == 0 {
		return Value{}, fmt.Errorf("%w: normalization requires a nonempty trimmed sound", ErrInvalidRange)
	}
	recipe := recipeFor("normalize")
	recipe.input(v)
	recipe.number(target)
	return recipe.value(&normalizeShape{dryShape{v}, target * 32768}, v.frames), nil
}

func (s *normalizeShape) scan(session *readSession, selected frameRange) (int64, error) {
	if session.verifyOnly {
		return s.input.scan(session, frameRange{0, s.input.frames})
	}
	if session.peaks == nil {
		session.peaks = make(map[*normalizeShape]normalizationPeak)
	}
	peak, exists := session.peaks[s]
	if !exists {
		session.peaks[s] = peak
		previous, nested := session.cost, session.peakCost
		var err error
		peak.memory, err = s.input.scan(session, frameRange{0, s.input.frames})
		if err != nil {
			return 0, err
		}
		// The entire peak scan is shared across windows and read passes.
		// Nested measurements are already included in its cost.
		session.peakCost = nested + (session.cost - previous)
		session.peaks[s] = peak
	}
	memory, err := s.input.scan(session, selected)
	return readerOverhead + memory + peak.memory, err
}

func (s *normalizeShape) open(session *readSession, selected frameRange) sampleReader {
	return &normalizeReader{shape: s, session: session, input: s.input.openSamples(session, selected)}
}

type normalizeReader struct {
	shape   *normalizeShape
	session *readSession
	input   sampleReader
	peak    float64
}

func (r *normalizeReader) next() (stereoSample, error) {
	if r.peak == 0 {
		cached := r.session.peaks[r.shape]
		peak := cached.level
		if peak == 0 {
			dry := r.shape.input.openSamples(r.session, frameRange{0, r.shape.input.frames})
			for at := range r.shape.input.frames {
				if at%256 == 0 {
					if err := r.session.options.check(); err != nil {
						return stereoSample{}, err
					}
				}
				frame, err := dry.next()
				if err != nil {
					return stereoSample{}, err
				}
				peak = max(peak, math.Abs(frame[0]), math.Abs(frame[1]))
			}
			if err := r.session.options.check(); err != nil {
				return stereoSample{}, err
			}
			if peak == 0 || math.IsNaN(peak) || math.IsInf(peak, 0) {
				return stereoSample{}, fmt.Errorf("%w: normalization requires a finite nonzero peak in the trimmed sound", ErrInvalidRange)
			}
			cached.level = peak
			r.session.peaks[r.shape] = cached
		}
		r.peak = peak
	}
	frame, err := r.input.next()
	if err != nil {
		return stereoSample{}, err
	}
	for ch, sample := range frame {
		frame[ch] = sample / r.peak * r.shape.target
	}
	return frame, nil
}
