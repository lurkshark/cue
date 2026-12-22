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

// Treat processes immutable stereo working audio. Each return reads the same
// filtered input and writes once into a bounded delay line.
func (a Audio) Treat(s Treatment, reserve func(int64) error, check func() error) (Audio, error) {
	frames := a.Frames()
	fadeIn, fadeOut := FrameAtMS(s.FadeInMS, StereoRate), FrameAtMS(s.FadeOutMS, StereoRate)
	if err := s.validate(frames, fadeIn, fadeOut); err != nil {
		return Audio{}, err
	}
	acoustics := s.Acoustics
	width, endPan := 1.0, s.Pan
	if acoustics.Width != nil {
		width = *acoustics.Width
	}
	if acoustics.EndPan != nil {
		endPan = *acoustics.EndPan
	}
	if frames == 0 || (fadeIn == 0 && fadeOut == 0 && s.GainDB == 0 && s.Pan == 0 && endPan == 0 && width == 1 &&
		acoustics.HighpassHz == nil && acoustics.LowpassHz == nil && len(acoustics.Reflections) == 0) {
		return a, nil
	}

	var filters [2]treatmentBand
	for i := range filters {
		filters[i] = treatmentBand{newTreatmentFilter(acoustics.HighpassHz), newTreatmentFilter(acoustics.LowpassHz)}
	}
	var returns [MaxReflections]treatmentReturn
	var tail int64
	for i, r := range acoustics.Reflections {
		delay := FrameAtMS(r.DelayMS, StereoRate)
		left, right := panBalance(r.Pan)
		gain := math.Pow(10, r.GainDB/20)
		returns[i] = treatmentReturn{delay, left * gain, right * gain, newTreatmentFilter(r.LowpassHz)}
		tail = max(tail, delay)
	}
	// One extra slot lets a delay at the full tail length wrap independently
	// of the slot being read. Each slot holds two float64s and a clipping flag.
	var wet []treatmentFrame
	outFrames := frames + tail
	if outFrames > (math.MaxUint32-(wavHeader-8))/StereoFrameBytes {
		return Audio{}, ErrWAVTooLarge
	}
	if err := reserve(outFrames * StereoFrameBytes); err != nil {
		return Audio{}, err
	}
	if tail > 0 {
		if err := reserve((tail + 1) * 24); err != nil {
			return Audio{}, err
		}
		wet = make([]treatmentFrame, tail+1)
	}
	out := a
	out.pcm, out.stage, out.clipped = make([]byte, outFrames*StereoFrameBytes), "preview", nil
	if tail > 0 {
		if err := out.mapReturns(a, returns[:len(acoustics.Reflections)], reserve); err != nil {
			return Audio{}, err
		}
	}

	// The same gain feeds every linear stage. Carry it separately through
	// those stages so very large gains cannot overflow filter or delay state.
	gain := math.Pow(10, s.GainDB/20)
	for frame := range outFrames {
		if frame%4096 == 0 {
			if err := check(); err != nil {
				return Audio{}, err
			}
		}
		var mixed treatmentFrame
		if tail > 0 {
			index := frame % int64(len(wet))
			mixed, wet[index] = wet[index], treatmentFrame{}
		}
		if frame < frames {
			offset := frame * StereoFrameBytes
			fade := fadeLevel(frame, frames, fadeIn, fadeOut)
			left := filters[0].apply(float64(pcm16(a.pcm[offset:])) * fade)
			right := filters[1].apply(float64(pcm16(a.pcm[offset+2:])) * fade)
			mid := (left + right) * 0.5
			clipped := fade != 0 && a.clipped != nil && a.clipped[frame]
			for i := range acoustics.Reflections {
				r := &returns[i]
				dst := &wet[(frame+r.delay)%int64(len(wet))]
				sample := r.lowpass.apply(mid, false)
				dst.left += sample * r.leftGain
				dst.right += sample * r.rightGain
				dst.clipped = dst.clipped || clipped
			}
			if width != 1 {
				side := (left - right) * (0.5 * width)
				left, right = mid+side, mid-side
			}
			pan := s.Pan + (endPan-s.Pan)*float64(frame)/float64(max(1, frames-1))
			leftBalance, rightBalance := panBalance(pan)
			mixed.left += left * leftBalance
			mixed.right += right * rightBalance
			mixed.clipped = mixed.clipped || clipped
		}
		left := treatmentGain(mixed.left, gain, s.GainDB)
		right := treatmentGain(mixed.right, gain, s.GainDB)
		if gain != 0 && (mixed.clipped || max(math.Abs(left), math.Abs(right)) > 32768) {
			if err := out.markClipped(frame, reserve); err != nil {
				return Audio{}, err
			}
		}
		pcm := out.pcm[frame*StereoFrameBytes:]
		binary.LittleEndian.PutUint16(pcm, treatmentPCM(left))
		binary.LittleEndian.PutUint16(pcm[2:], treatmentPCM(right))
	}
	return out, check()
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

func (out *Audio) mapReturns(source Audio, returns []treatmentReturn, reserve func(int64) error) error {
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
		if err := appendSpans(r.delay); err != nil {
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
