package playback

import (
	"fmt"
	"math"
)

func (p PlacedSound) treated() (Value, error) {
	dry := p.Value
	if !dry.valid() {
		return Value{}, invalidValue("value")
	}
	if err := checkInteger("start", p.Start, 0, math.MaxInt64); err != nil {
		return Value{}, err
	}
	if err := checkInteger("trim from start", p.TrimStart, 0, dry.frames); err != nil {
		return Value{}, err
	}
	if err := checkInteger("trim from end", p.TrimEnd, 0, dry.frames-p.TrimStart); err != nil {
		return Value{}, err
	}
	if p.TrimStart+p.TrimEnd != 0 {
		if p.TrimStart+p.TrimEnd == dry.frames {
			dry, _ = Silence(0)
		} else {
			dry, _ = dry.Clip(p.TrimStart, dry.frames-p.TrimEnd)
		}
	}

	var err error
	if p.NormalizePeak != nil {
		dry, err = dry.normalize(*p.NormalizePeak)
		if err != nil {
			return Value{}, err
		}
	}
	if p.Loop != nil {
		dry, err = dry.loop(p.Start, *p.Loop)
		if err != nil {
			return Value{}, err
		}
	}
	if p.FadeIn != 0 || p.FadeOut != 0 {
		dry, err = dry.Fade(p.FadeIn, p.FadeOut)
		if err != nil {
			return Value{}, err
		}
	}
	pan, err := checkedPan(p.Pan, p.EndPan)
	if err != nil {
		return Value{}, err
	}
	if len(p.Reflections) != 0 {
		dry, err = dry.room(p.Reflections, pan)
		if err != nil {
			return Value{}, err
		}
	} else if pan != (stereoPan{}) {
		dry = dry.withPan(pan)
	}
	if p.GainDB != 0 {
		dry, err = dry.Gain(p.GainDB)
		if err != nil {
			return Value{}, err
		}
	}
	if err := checkInteger("placed frames", dry.frames, 0, math.MaxInt64-p.Start); err != nil {
		return Value{}, err
	}
	if p.Ducking != nil {
		return dry.duck(p.Start, *p.Ducking)
	}
	return dry, nil
}

func (v Value) loop(start int64, loop Loop) (Value, error) {
	if v.frames == 0 {
		return Value{}, fmt.Errorf("%w: looping requires a nonempty trimmed source", ErrInvalidRange)
	}
	if start == math.MaxInt64 {
		return Value{}, fmt.Errorf("%w: loop end must be after start %d", ErrInvalidRange, start)
	}
	if err := checkInteger("loop end", loop.End, start+1, math.MaxInt64); err != nil {
		return Value{}, err
	}
	if err := checkInteger("loop overlap in frames (source needs at least three overlap lengths)", loop.Overlap, 0, v.frames/3); err != nil {
		return Value{}, err
	}
	frames := loop.End - start
	stride := v.frames - loop.Overlap
	count := int64(1)
	if frames > v.frames {
		count = 2 + (frames-v.frames-1)/stride
	}
	recipe := recipeFor("loop")
	recipe.input(v)
	recipe.integer(frames)
	recipe.integer(loop.Overlap)
	repeat := &repetition{value: v, count: count, stride: stride, limit: frames, fade: crossfade{frames: loop.Overlap}}
	return recipe.value(&sequenceShape{repeat: repeat, strict: v.strictMixPCM()}, frames), nil
}
