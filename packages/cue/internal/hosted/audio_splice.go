package hosted

import (
	"errors"
	"fmt"
	"strings"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func audioValue(value starlark.Value) (media.Audio, error) {
	if o, ok := value.(*object); ok && o.family == "Audio" {
		return o.data.(media.Audio), nil
	}
	return media.Audio{}, fmt.Errorf("expected an Audio value, got %s", value.Type())
}

func audioSequence(value starlark.Value) (starlark.Indexable, bool) {
	switch value := value.(type) {
	case *starlark.List:
		return value, true
	case starlark.Tuple:
		return value, true
	default:
		return nil, false
	}
}

func overlapArgument(b *starlark.Builtin) string {
	if strings.HasSuffix(b.Name(), "_frames") {
		return "crossfade_frames"
	}
	return "crossfade_ms"
}

func overlapFrames(duration int64, argument string) (int64, error) {
	if duration < 0 {
		return 0, errors.New("crossfade duration must be nonnegative")
	}
	if argument == "crossfade_ms" {
		return media.FrameAtMS(duration, media.StereoRate), nil
	}
	return duration, nil
}

func audioJoin(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var input starlark.Value
	var overlaps starlark.Value = starlark.MakeInt(0)
	argument := overlapArgument(b)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "parts", &input, argument+"?", &overlaps); err != nil {
		return nil, err
	}
	values, ok := audioSequence(input)
	if !ok || values.Len() == 0 {
		return nil, errors.New("parts must be a nonempty list or tuple of Audio values")
	}
	var scalar int64
	perJoin, listed := audioSequence(overlaps)
	if listed {
		if perJoin.Len() != values.Len()-1 {
			return nil, errors.New("supply one crossfade duration per join")
		}
	} else {
		var err error
		scalar, err = joinOverlap(overlaps, argument)
		if err != nil {
			return nil, err
		}
	}
	// Reserve space for the temporary list of part descriptors.
	const partScratchBytes = 160
	if err := o.host.debitScratch(int64(values.Len()) * partScratchBytes); err != nil {
		return nil, err
	}
	parts := make([]media.JoinPart, values.Len())
	for i := range parts {
		if err := o.host.checkTime(); err != nil {
			return nil, err
		}
		value, err := audioValue(values.Index(i))
		if err != nil {
			return nil, fmt.Errorf("part %d: %w", i+1, err)
		}
		parts[i].Audio = value
		if i > 0 {
			parts[i].Overlap = scalar
			if listed {
				parts[i].Overlap, err = joinOverlap(perJoin.Index(i-1), argument)
				if err != nil {
					return nil, fmt.Errorf("crossfade before part %d: %w", i+1, err)
				}
			}
		}
	}
	return o.host.spliceResult(media.JoinAudio(parts, o.host.debitScratch, o.host.checkTime))
}

func joinOverlap(value starlark.Value, argument string) (int64, error) {
	var duration int64
	if err := starlark.AsInt(value, &duration); err != nil {
		return 0, fmt.Errorf("%s requires integer durations: %w", argument, err)
	}
	return overlapFrames(duration, argument)
}

func audioInsert(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var at, duration int64
	var value starlark.Value
	argument := overlapArgument(b)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "at", &at, "material", &value, argument+"?", &duration); err != nil {
		return nil, err
	}
	material, err := audioValue(value)
	if err != nil {
		return nil, err
	}
	overlap, err := overlapFrames(duration, argument)
	if err != nil {
		return nil, err
	}
	source := o.data.(media.Audio)
	if argument == "crossfade_ms" {
		at, err = cutFrame(source, at)
		if err != nil {
			return nil, err
		}
	}
	return o.host.spliceResult(source.Insert(at, material, overlap, o.host.debitScratch, o.host.checkTime))
}

func audioReplace(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var start, end int64
	var value starlark.Value
	params := []any{"start", &start, "end", &end}
	if b.Name() == "Audio.replace" || b.Name() == "Audio.replace_frames" {
		params = append(params, "material", &value)
	}
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, params...); err != nil {
		return nil, err
	}
	var material media.Audio
	if value != nil {
		var err error
		material, err = audioValue(value)
		if err != nil {
			return nil, err
		}
	}
	source := o.data.(media.Audio)
	if !strings.HasSuffix(b.Name(), "_frames") {
		var err error
		start, err = cutFrame(source, start)
		if err != nil {
			return nil, err
		}
		end, err = cutFrame(source, end)
		if err != nil {
			return nil, err
		}
	}
	return o.host.spliceResult(source.Replace(start, end, material, o.host.debitScratch, o.host.checkTime))
}

func cutFrame(source media.Audio, ms int64) (int64, error) {
	duration := media.DurationMS(source.Frames(), media.StereoRate)
	if ms < 0 || ms > duration {
		return 0, fmt.Errorf("choose a cut point within the audio's %d ms duration", duration)
	}
	return min(source.Frames(), media.FrameAtMS(ms, media.StereoRate)), nil
}

func (e *execution) spliceResult(output media.Audio, err error) (starlark.Value, error) {
	if err != nil {
		return nil, err
	}
	return e.audioObject(output), nil
}
