package hosted

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func audioTreat(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if len(args) > 1 {
		return nil, errors.New("audio.treat accepts treatment settings by keyword")
	}
	var settings media.Treatment
	var source, acoustics starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "source", &source,
		"fade_in_ms?", &settings.FadeInMS, "fade_out_ms?", &settings.FadeOutMS,
		"gain_db?", treatmentNumber(&settings.GainDB), "pan?", treatmentNumber(&settings.Pan), "acoustics?", &acoustics); err != nil {
		return nil, err
	}
	audio, err := audioValue(source)
	if err != nil {
		return nil, err
	}
	if acoustics != nil {
		settings.Acoustics, err = unpackAcoustics(acoustics)
		if err != nil {
			return nil, err
		}
	}
	return o.host.spliceResult(audio.Treat(settings, o.host.debitScratch, o.host.checkTime))
}

func unpackAcoustics(value starlark.Value) (media.Acoustics, error) {
	var acoustics media.Acoustics
	var refs starlark.Value
	err := unpackTreatmentDict("acoustics", value,
		"highpass_hz?", treatmentOptionalNumber(&acoustics.HighpassHz), "lowpass_hz?", treatmentOptionalNumber(&acoustics.LowpassHz),
		"width?", treatmentOptionalNumber(&acoustics.Width), "end_pan?", treatmentOptionalNumber(&acoustics.EndPan), "reflections?", &refs)
	if err != nil || refs == nil {
		return acoustics, err
	}
	list, ok := audioSequence(refs)
	if !ok {
		return acoustics, errors.New("reflections must be a list or tuple of dictionaries")
	}
	if list.Len() > media.MaxReflections {
		return acoustics, fmt.Errorf("supply at most %d reflections", media.MaxReflections)
	}
	for i := range list.Len() {
		var r media.Reflection
		name := fmt.Sprintf("reflection %d", i+1)
		if err := unpackTreatmentDict(name, list.Index(i), "delay_ms", &r.DelayMS, "gain_db", treatmentNumber(&r.GainDB),
			"pan?", treatmentNumber(&r.Pan), "lowpass_hz?", treatmentOptionalNumber(&r.LowpassHz)); err != nil {
			return acoustics, err
		}
		acoustics.Reflections = append(acoustics.Reflections, r)
	}
	return acoustics, nil
}

func unpackTreatmentDict(name string, value starlark.Value, fields ...any) error {
	dict, ok := value.(*starlark.Dict)
	if !ok {
		return fmt.Errorf("%s must be a dictionary", name)
	}
	if dict.Len() > len(fields)/2 {
		return fmt.Errorf("%s contains unknown fields", name)
	}
	items := dict.Items()
	for _, pair := range items {
		if _, ok := pair[0].(starlark.String); !ok {
			return fmt.Errorf("%s field names must be strings", name)
		}
	}
	return starlark.UnpackArgs(name, nil, items, fields...)
}

type treatmentNumberArg func(starlark.Value) error

func (arg treatmentNumberArg) Unpack(value starlark.Value) error { return arg(value) }

func treatmentNumber(dest *float64) treatmentNumberArg {
	return func(value starlark.Value) error {
		num, ok := starlark.AsFloat(value)
		if !ok {
			return errors.New("expected a number")
		}
		*dest = num
		return nil
	}
}

func treatmentOptionalNumber(dest **float64) treatmentNumberArg {
	return func(value starlark.Value) error {
		var num float64
		if err := treatmentNumber(&num).Unpack(value); err != nil {
			return err
		}
		*dest = &num
		return nil
	}
}
