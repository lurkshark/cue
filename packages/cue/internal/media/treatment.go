package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const MaxReflections = 12

var ErrInvalidTreatment = errors.New("invalid room treatment")

type Treatment struct {
	FadeInMS, FadeOutMS int64
	GainDB, Pan         float64
	Acoustics           Acoustics
}

type Acoustics struct {
	HighpassHz, LowpassHz *float64
	Width, EndPan         *float64
	Reflections           []Reflection
}

type Reflection struct {
	DelayMS     int64
	GainDB, Pan float64
	LowpassHz   *float64
}

func (s Treatment) validate(frames, fadeIn, fadeOut int64) error {
	a := s.Acoustics
	switch {
	case s.FadeInMS < 0 || s.FadeOutMS < 0 || fadeIn > frames || fadeOut > frames-fadeIn:
		return fmt.Errorf("%w: fades must be nonnegative and fit within the source together", ErrInvalidTreatment)
	case math.IsNaN(s.GainDB) || math.IsInf(s.GainDB, 0):
		return fmt.Errorf("%w: gain_db must be finite", ErrInvalidTreatment)
	case !validPan(s.Pan) || a.EndPan != nil && !validPan(*a.EndPan):
		return fmt.Errorf("%w: pan and end_pan must be between -1 and 1", ErrInvalidTreatment)
	case a.Width != nil && !(*a.Width >= 0 && *a.Width <= 2):
		return fmt.Errorf("%w: width must be between 0 and 2", ErrInvalidTreatment)
	case !validCutoff(a.HighpassHz) || !validCutoff(a.LowpassHz):
		return fmt.Errorf("%w: highpass_hz and lowpass_hz must be above 0 and below %d Hz", ErrInvalidTreatment, StereoRate/2)
	case a.HighpassHz != nil && a.LowpassHz != nil && *a.HighpassHz >= *a.LowpassHz:
		return fmt.Errorf("%w: highpass_hz must be lower than lowpass_hz", ErrInvalidTreatment)
	case len(a.Reflections) > MaxReflections:
		return fmt.Errorf("%w: supply at most %d reflections", ErrInvalidTreatment, MaxReflections)
	}
	for i, r := range a.Reflections {
		var reason string
		switch {
		case r.DelayMS < 1 || r.DelayMS > 500:
			reason = "delay_ms must be between 1 and 500"
		case !(r.GainDB < 0) || math.IsInf(r.GainDB, 0):
			reason = "gain_db must be finite and negative"
		case !validPan(r.Pan):
			reason = "pan must be between -1 and 1"
		case !validCutoff(r.LowpassHz):
			reason = fmt.Sprintf("lowpass_hz must be above 0 and below %d Hz", StereoRate/2)
		}
		if reason != "" {
			return fmt.Errorf("%w: reflection %d %s", ErrInvalidTreatment, i+1, reason)
		}
	}
	return nil
}

func validPan(pan float64) bool { return pan >= -1 && pan <= 1 }

func validCutoff(hz *float64) bool { return hz == nil || *hz > 0 && *hz < StereoRate/2 }

// Extent validates the treatment and returns the direct signal plus its longest delay.
func (s Treatment) Extent(frames int64) (int64, error) {
	fadeIn, fadeOut := FrameAtMS(s.FadeInMS, StereoRate), FrameAtMS(s.FadeOutMS, StereoRate)
	if err := s.validate(frames, fadeIn, fadeOut); err != nil {
		return 0, err
	}
	var delay int64
	for _, r := range s.Acoustics.Reflections {
		delay = max(delay, r.DelayMS)
	}
	return frames + FrameAtMS(delay, StereoRate), nil
}

func (s Treatment) balances() (width, endPan float64) {
	width, endPan = 1, s.Pan
	if s.Acoustics.Width != nil {
		width = *s.Acoustics.Width
	}
	if s.Acoustics.EndPan != nil {
		endPan = *s.Acoustics.EndPan
	}
	return width, endPan
}

// Treat processes immutable stereo working audio. The standalone result is
// encoded once, after summing the direct sound and all returns.
func (a Audio) Treat(s Treatment, reserve func(int64) error, check func() error) (Audio, error) {
	frames := a.Frames()
	outFrames, err := s.Extent(frames)
	if err != nil {
		return Audio{}, err
	}
	acoustics := s.Acoustics
	width, endPan := s.balances()
	if frames == 0 || (s.FadeInMS == 0 && s.FadeOutMS == 0 && s.GainDB == 0 && s.Pan == 0 && endPan == 0 && width == 1 &&
		acoustics.HighpassHz == nil && acoustics.LowpassHz == nil && len(acoustics.Reflections) == 0) {
		return a, nil
	}
	if outFrames > MaxStereoWAVFrames {
		return Audio{}, ErrWAVTooLarge
	}
	if err := reserve(outFrames * StereoFrameBytes); err != nil {
		return Audio{}, err
	}
	out := a
	out.pcm, out.stage, out.clipped = make([]byte, outFrames*StereoFrameBytes), "preview", nil
	if outFrames > frames {
		if err := out.mapReturns(a, acoustics.Reflections, reserve); err != nil {
			return Audio{}, err
		}
	}
	input := PositionedTreatment{Audio: a, Treatment: s}
	err = input.treatedFrames(outFrames, reserve, check, func(frame int64, left, right float64, clipped bool) error {
		if clipped || max(math.Abs(left), math.Abs(right)) > 32768 {
			if err := out.markClipped(frame, reserve); err != nil {
				return err
			}
		}
		out.encodeTreatmentFrame(frame, left, right)
		return nil
	})
	return out, err
}

func (a Audio) encodeTreatmentFrame(frame int64, left, right float64) {
	pcm := a.pcm[frame*StereoFrameBytes:]
	binary.LittleEndian.PutUint16(pcm, treatmentPCM(left))
	binary.LittleEndian.PutUint16(pcm[2:], treatmentPCM(right))
}

func (a Audio) stereoSample(frame int64) (left, right float64, clipped bool) {
	offset := frame * StereoFrameBytes
	return float64(pcm16(a.pcm[offset:])), float64(pcm16(a.pcm[offset+2:])), a.clipped != nil && a.clipped[frame]
}

// A treatment reader keeps filter and return state between consecutive blocks.
type treatmentReader struct {
	input           PositionedTreatment
	frame, frames   int64
	fadeIn, fadeOut int64
	gain, inputGain float64
	width, endPan   float64
	filters         [2]treatmentBand
	returns         [MaxReflections]treatmentReturn
	wet             []treatmentFrame
}

func (r *treatmentReader) start(p PositionedTreatment, outFrames int64, reserve func(int64) error) error {
	frames, settings := p.Frames(), p.Treatment
	r.input, r.frames = p, frames
	r.inputGain = p.InputGain
	if r.inputGain == 0 {
		r.inputGain = 1
	}
	r.gain = math.Pow(10, settings.GainDB/20)
	r.width, r.endPan = settings.balances()
	r.fadeIn, r.fadeOut = FrameAtMS(settings.FadeInMS, StereoRate), FrameAtMS(settings.FadeOutMS, StereoRate)
	acoustics := settings.Acoustics
	for i := range r.filters {
		r.filters[i] = treatmentBand{newTreatmentFilter(acoustics.HighpassHz), newTreatmentFilter(acoustics.LowpassHz)}
	}
	for i, reflection := range acoustics.Reflections {
		delay := FrameAtMS(reflection.DelayMS, StereoRate)
		left, right := panBalance(reflection.Pan)
		gain := math.Pow(10, reflection.GainDB/20)
		r.returns[i] = treatmentReturn{delay, left * gain, right * gain, newTreatmentFilter(reflection.LowpassHz)}
	}
	if tail := outFrames - frames; tail > 0 {
		// The extra slot keeps the longest delay separate from the read slot.
		if err := reserve((tail + 1) * 24); err != nil {
			return err
		}
		r.wet = make([]treatmentFrame, tail+1)
	}
	return nil
}

func (r *treatmentReader) release(reserve func(int64) error) {
	if len(r.wet) != 0 {
		_ = reserve(-int64(len(r.wet)) * 24)
		r.wet = nil
	}
}

func (r *treatmentReader) next() (float64, float64, bool) {
	frame := r.frame
	r.frame++
	var mixed treatmentFrame
	if len(r.wet) != 0 {
		index := frame % int64(len(r.wet))
		mixed, r.wet[index] = r.wet[index], treatmentFrame{}
	}
	s := r.input.Treatment
	if frame < r.frames {
		fade := r.inputGain * fadeLevel(frame, r.frames, r.fadeIn, r.fadeOut)
		var left, right float64
		var clipped bool
		if r.input.loop.frames == 0 {
			left, right, clipped = r.input.Audio.stereoSample(frame)
		} else {
			left, right, clipped = r.input.loop.sample(r.input.Audio, frame)
		}
		left = r.filters[0].apply(left * fade)
		right = r.filters[1].apply(right * fade)
		mid := (left + right) * 0.5
		clipped = fade != 0 && clipped
		for i := range s.Acoustics.Reflections {
			reflection := &r.returns[i]
			dst := &r.wet[(frame+reflection.delay)%int64(len(r.wet))]
			sample := reflection.lowpass.apply(mid, false)
			dst.left += sample * reflection.leftGain
			dst.right += sample * reflection.rightGain
			dst.clipped = dst.clipped || clipped
		}
		if r.width != 1 {
			side := (left - right) * (0.5 * r.width)
			left, right = mid+side, mid-side
		}
		pan := s.Pan + (r.endPan-s.Pan)*float64(frame)/float64(max(1, r.frames-1))
		leftBalance, rightBalance := panBalance(pan)
		mixed.left += left * leftBalance
		mixed.right += right * rightBalance
		mixed.clipped = mixed.clipped || clipped
	}
	return treatmentGain(mixed.left, r.gain, s.GainDB), treatmentGain(mixed.right, r.gain, s.GainDB), r.gain != 0 && mixed.clipped
}

func (p PositionedTreatment) treatedFrames(outFrames int64, reserve func(int64) error, check func() error, emit func(int64, float64, float64, bool) error) error {
	var reader treatmentReader
	if err := reader.start(p, outFrames, reserve); err != nil {
		return err
	}
	defer reader.release(reserve)
	for frame := range outFrames {
		if frame%mixBlockFrames == 0 {
			if err := check(); err != nil {
				return err
			}
		}
		left, right, clipped := reader.next()
		if err := emit(frame, left, right, clipped); err != nil {
			return err
		}
	}
	return check()
}

// PeakNormalization measures the trimmed stereo signal before any treatment.
func (a Audio) PeakNormalization(target float64, check func() error) (float64, error) {
	if !(target > 0 && target <= 1) {
		return 0, errors.New("normalize_peak must be greater than zero and at most one")
	}
	var peak int
	for offset := 0; offset < len(a.pcm); offset += 2 {
		if offset%16384 == 0 {
			if err := check(); err != nil {
				return 0, err
			}
		}
		sample := int(pcm16(a.pcm[offset:]))
		peak = max(peak, sample, -sample)
	}
	if peak == 0 {
		return 0, errors.New("normalize_peak requires a nonsilent trimmed signal")
	}
	return (32768 * target) / float64(peak), nil
}

type treatmentFrame struct {
	left, right float64
	clipped     bool
}

type treatmentReturn struct {
	delay               int64
	leftGain, rightGain float64
	lowpass             treatmentFilter
}

func (out *Audio) mapReturns(source Audio, returns []Reflection, reserve func(int64) error) error {
	out.spans = nil
	appendSpans := func(delay int64) error {
		for span := range source.Contributors() {
			// Include spare capacity from growing the span slice.
			if err := reserve(160); err != nil {
				return err
			}
			span.ResultStart += out.origin + delay
			span.ResultEnd += out.origin + delay
			out.spans = append(out.spans, span)
		}
		return nil
	}
	if err := appendSpans(0); err != nil {
		return err
	}
	for _, r := range returns {
		if err := appendSpans(FrameAtMS(r.DelayMS, StereoRate)); err != nil {
			return err
		}
	}
	return nil
}

func panBalance(pan float64) (left, right float64) {
	return 1 - max(0, pan), 1 + min(0, pan)
}

func treatmentGain(sample, gain, db float64) float64 {
	if sample == 0 {
		return 0
	}
	if math.IsInf(gain, 0) {
		// Combine in dB if the multiplier alone is too large to represent.
		level := db + 20*math.Log10(math.Abs(sample))
		return math.Copysign(math.Pow(10, level/20), sample)
	}
	return sample * gain
}

func treatmentPCM(sample float64) uint16 {
	return uint16(int16(min(32767, max(-32768, math.Round(sample)))))
}

type treatmentBand struct{ highpass, lowpass treatmentFilter }

func (b *treatmentBand) apply(sample float64) float64 {
	return b.lowpass.apply(b.highpass.apply(sample, true), false)
}

// A first-order bilinear filter has complementary low-pass and high-pass
// outputs. Sine and cosine keep the coefficients finite near either limit.
type treatmentFilter struct {
	active           bool
	low, high, state float64
}

func newTreatmentFilter(hz *float64) treatmentFilter {
	if hz == nil {
		return treatmentFilter{}
	}
	sin, cos := math.Sincos(*hz * (math.Pi / StereoRate))
	return treatmentFilter{active: true, low: sin / (sin + cos), high: cos / (sin + cos)}
}

func (f *treatmentFilter) apply(sample float64, highpass bool) float64 {
	if !f.active {
		return sample
	}
	state := f.state
	f.state = (f.high-f.low)*state + 2*f.low*sample
	if highpass {
		return f.high * (sample - state)
	}
	return f.low*sample + f.high*state
}
