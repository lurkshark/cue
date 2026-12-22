package hosted

import (
	"errors"
	"fmt"
	"strings"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func reviewReel(o *object) (starlark.Value, error) {
	return bind(o, "reel", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var input starlark.Value
		var sample starlark.Value = starlark.None
		var before, after int64
		var matchLevel bool
		err := starlark.UnpackArgs(b.Name(), args, kwargs, "parts", &input, "sample?", &sample,
			"before_ms?", &before, "after_ms?", &after, "match_level?", &matchLevel)
		if err != nil {
			return nil, err
		}
		if before < 0 || after < 0 {
			return nil, errors.New("reel context must use nonnegative milliseconds")
		}
		if sample == starlark.None {
			if before != 0 || after != 0 {
				return nil, errors.New("supply a dry sample to use before_ms and after_ms")
			}
			return o.host.spliceResult(o.host.reelSelections(input, matchLevel))
		}
		target, err := audioValue(input)
		if err != nil {
			return nil, err
		}
		dry, err := audioValue(sample)
		if err != nil {
			return nil, err
		}
		return o.host.spliceResult(o.host.reelOccurrences(target, dry, before, after, matchLevel))
	})
}

func (e *execution) reelSelections(input starlark.Value, matchLevel bool) (media.Audio, error) {
	selections, ok := audioSequence(input)
	if !ok || selections.Len() == 0 {
		return media.Audio{}, errors.New("supply a nonempty list of Audio values or (label, audio) pairs")
	}
	if err := e.reserveReel(selections.Len(), matchLevel); err != nil {
		return media.Audio{}, err
	}
	reel := media.NewComparison(media.ReelReport{})
	for i := 0; i < selections.Len(); i++ {
		item := selections.Index(i)
		var label string
		if pair, ok := audioSequence(item); ok {
			if pair.Len() != 2 {
				return media.Audio{}, fmt.Errorf("excerpt %d must have one label and one Audio value", i+1)
			}
			label, ok = starlark.AsString(pair.Index(0))
			if !ok || strings.TrimSpace(label) == "" {
				return media.Audio{}, fmt.Errorf("excerpt %d must have a nonblank label", i+1)
			}
			item = pair.Index(1)
		}
		audio, err := audioValue(item)
		if err != nil {
			return media.Audio{}, err
		}
		if err := reel.AppendAudio(audio, label, matchLevel, e.checkTime); err != nil {
			return media.Audio{}, err
		}
	}
	return reel.Audio(e.debitScratch, e.checkTime)
}

func (e *execution) reelOccurrences(target, dry media.Audio, before, after int64, matchLevel bool) (media.Audio, error) {
	sampleDigest, err := dry.WAVDigest(e.checkTime)
	if err != nil {
		return media.Audio{}, err
	}
	layout := target.ReelLayout()
	if layout != nil {
		if err := e.debitScratch(int64(len(layout.Placements)) * 256); err != nil {
			return media.Audio{}, err
		}
	}
	report, err := media.FindReelOccurrences(layout, sampleDigest, func(excluded func(int64, int64) bool) ([]media.SoundMatch, error) {
		return target.SearchReel(dry, excluded, e.debitScratch, e.checkTime)
	})
	if err != nil {
		return media.Audio{}, err
	}
	if err := e.reserveReel(len(*report.Occurrences), matchLevel); err != nil {
		return media.Audio{}, err
	}
	reel := media.NewComparison(report)
	digest, err := target.WAVDigest(e.checkTime)
	if err != nil {
		return media.Audio{}, err
	}
	for _, hit := range *report.Occurrences {
		span := hit.Context(before, after, target.Frames(), media.StereoRate)
		if err := reel.AppendAudioRange(target, span, digest, hit.Label(media.StereoRate), matchLevel, e.checkTime); err != nil {
			return media.Audio{}, err
		}
	}
	return reel.Audio(e.debitScratch, e.checkTime)
}

func (e *execution) reserveReel(clips int, matchLevel bool) error {
	size := int64(clips) * 384
	if matchLevel && clips > 0 {
		size += 64 << 10
	}
	return e.debitScratch(size)
}

func reviewCompare(o *object) (starlark.Value, error) {
	return bind(o, "compare", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var before, after starlark.Value
		beforeRange, afterRange := starlark.Value(starlark.None), starlark.Value(starlark.None)
		var around string
		var beforeMS, afterMS int64
		var matchLevel bool
		err := starlark.UnpackArgs(b.Name(), args, kwargs, "before", &before, "after", &after, "around?", &around,
			"before_range?", &beforeRange, "after_range?", &afterRange, "before_ms?", &beforeMS, "after_ms?", &afterMS, "match_level?", &matchLevel)
		if err != nil {
			return nil, err
		}
		if beforeMS < 0 || afterMS < 0 {
			return nil, errors.New("comparison context must use nonnegative milliseconds")
		}
		if around != "" && (beforeRange != starlark.None || afterRange != starlark.None) ||
			around == "" && (beforeMS != 0 || afterMS != 0) {
			return nil, errors.New("supply around with optional context, or supply both explicit ranges")
		}
		if err := o.host.reserveReel(2, matchLevel); err != nil {
			return nil, err
		}
		reel := media.NewComparison(media.ReelReport{})
		var occurrences []media.ReelOccurrence
		if around != "" {
			reel.Occurrences = &occurrences
		}
		for _, choice := range []struct {
			input, bounds starlark.Value
			label         string
		}{{before, beforeRange, "Before"}, {after, afterRange, "After"}} {
			audio, err := audioValue(choice.input)
			if err != nil {
				return nil, err
			}
			var span media.ReelRange
			if around != "" {
				placement, ok := audio.ReelLayout().Placement(around)
				if !ok {
					return nil, &Error{Operation: b.Name(), Subject: &around, Err: media.ErrReelRangesRequired}
				}
				occurrences = append(occurrences, placement.Occurrence())
				span = placement.Context(beforeMS, afterMS, audio.Frames(), media.StereoRate)
			} else {
				span, err = comparisonRange(audio, choice.bounds)
				if err != nil {
					return nil, &Error{Operation: b.Name(), Err: err}
				}
			}
			digest, err := audio.WAVDigest(o.host.checkTime)
			if err != nil {
				return nil, err
			}
			if err := reel.AppendAudioRange(audio, span, digest, choice.label, matchLevel, o.host.checkTime); err != nil {
				return nil, err
			}
		}
		return o.host.spliceResult(reel.Audio(o.host.debitScratch, o.host.checkTime))
	})
}

func comparisonRange(audio media.Audio, bounds starlark.Value) (media.ReelRange, error) {
	if bounds == starlark.None {
		return media.ReelRange{}, media.ErrReelRangesRequired
	}
	pair, ok := audioSequence(bounds)
	var startMS, endMS int64
	if !ok || pair.Len() != 2 || starlark.AsInt(pair.Index(0), &startMS) != nil ||
		starlark.AsInt(pair.Index(1), &endMS) != nil || startMS < 0 || startMS >= endMS ||
		endMS > media.DurationMS(audio.Frames(), media.StereoRate) {
		return media.ReelRange{}, media.ErrAnalysisRange
	}
	return media.ReelRange{StartFrame: media.FrameAtMS(startMS, media.StereoRate),
		EndFrame: min(audio.Frames(), media.FrameAtMS(endMS, media.StereoRate))}, nil
}
