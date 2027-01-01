package playback

import (
	"fmt"
	"math"
)

type normalizeShape struct {
	dryShape
	target float64 // PCM amplitude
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

func (s *normalizeShape) scan(session *readSession, selected frameRange) error {
	if session.verifyOnly {
		return s.input.scan(session, frameRange{0, s.input.frames})
	}
	if session.peaks == nil {
		session.peaks = make(map[*normalizeShape]float64)
	}
	if _, exists := session.peaks[s]; !exists {
		session.peaks[s] = 0
		previous, nested := session.cost, session.peakCost
		if err := s.input.scan(session, frameRange{0, s.input.frames}); err != nil {
			return err
		}
		// The entire peak scan is shared across windows and read passes.
		// Nested measurements are already included in its cost.
		session.peakCost = nested + (session.cost - previous)
	}
	return s.input.scan(session, selected)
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
		peak := r.session.peaks[r.shape]
		if peak == 0 {
			dry := r.shape.input.openSamples(r.session, frameRange{0, r.shape.input.frames})
			for at := range r.shape.input.frames {
				if r.session.check != nil && at%blockFrames == 0 {
					if err := r.session.check(); err != nil {
						return stereoSample{}, err
					}
				}
				frame, err := dry.next()
				if err != nil {
					return stereoSample{}, err
				}
				peak = max(peak, math.Abs(frame[0]), math.Abs(frame[1]))
			}
			if peak == 0 || math.IsNaN(peak) || math.IsInf(peak, 0) {
				return stereoSample{}, fmt.Errorf("%w: normalization requires a finite nonzero peak in the trimmed sound", ErrInvalidRange)
			}
			r.session.peaks[r.shape] = peak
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
