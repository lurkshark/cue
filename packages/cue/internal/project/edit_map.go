package project

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/lurkshark/cue/packages/mix"
)

type EditMapSpan struct {
	Kind               string `json:"kind"`
	Source             string `json:"source,omitempty"`
	ResultStart        int64  `json:"result_start_frame"`
	ResultEnd          int64  `json:"result_end_frame"`
	SourceStart        int64  `json:"source_start_frame"`
	SourceEnd          int64  `json:"source_end_frame"`
	workStart, workEnd int64
}

type EditTimeMap struct {
	Spans []EditMapSpan `json:"spans"`
}

type recipeWindow struct {
	input                 *AudioRecipe
	offset, start, frames int64
	fadeIn, fadeOut       int64
	reflection            *RecipeReflection
}

const editMapWorkLimit = 100_000

var ErrEditMapSize = fmt.Errorf("the edit has too many parts to describe in one result")

// windows enumerates the inputs to an operation on the output clock. Repeats
// jump to the requested region before enumerating any copies.
func (r *AudioRecipe) windows(start, end int64, visit func(recipeWindow) error) error {
	send := func(w recipeWindow) error {
		if w.frames == 0 || w.start >= end || w.start+w.frames <= start {
			return nil
		}
		return visit(w)
	}
	t := r.Times
	switch r.Operation {
	case "silence", "source":
		return nil
	case "clip":
		return send(recipeWindow{input: r.Inputs[0], offset: t["start_ms"], frames: r.Frames})
	case "repeat":
		input, count, overlap := r.Inputs[0], t["count"], t["crossfade_ms"]
		stride := input.Frames - overlap
		if stride == 0 {
			return r.repeatWindows(0, count, stride, send)
		}
		first := max(0, (start-input.Frames+stride)/stride)
		last := min(count, (end-1)/stride+1)
		return r.repeatWindows(first, last, stride, send)
	case "concat", "insert", "remove", "replace":
		return r.sequenceWindows(send)
	case "mix":
		if err := send(recipeWindow{input: r.Inputs[0], frames: r.Inputs[0].Frames}); err != nil {
			return err
		}
		if at := t["at_ms"]; at > r.Inputs[0].Frames {
			if err := send(recipeWindow{start: r.Inputs[0].Frames, frames: at - r.Inputs[0].Frames}); err != nil {
				return err
			}
		}
		return send(recipeWindow{input: r.Inputs[1], start: t["at_ms"], frames: r.Inputs[1].Frames})
	case "reflections":
		input := r.Inputs[0]
		if err := send(recipeWindow{input: input, frames: input.Frames}); err != nil {
			return err
		}
		taps := slices.Clone(r.Reflections)
		slices.SortStableFunc(taps, func(a, b RecipeReflection) int { return cmp.Compare(a.Delay, b.Delay) })
		cursor := input.Frames
		for _, tap := range taps {
			if tap.Delay > cursor {
				if err := send(recipeWindow{start: cursor, frames: tap.Delay - cursor}); err != nil {
					return err
				}
			}
			if err := send(recipeWindow{input: input, start: tap.Delay, frames: input.Frames, reflection: &tap}); err != nil {
				return err
			}
			cursor = max(cursor, tap.Delay+input.Frames)
		}
		return nil
	default:
		return send(recipeWindow{input: r.Inputs[0], frames: r.Frames})
	}
}

func (r *AudioRecipe) repeatWindows(first, last, stride int64, send func(recipeWindow) error) error {
	input, count, overlap := r.Inputs[0], r.Times["count"], r.Times["crossfade_ms"]
	if input.Frames == 0 {
		return nil
	}
	for i := first; i < last; i++ {
		w := recipeWindow{input: input, start: i * stride, frames: input.Frames}
		if i > 0 {
			w.fadeIn = overlap
		}
		if i+1 < count {
			w.fadeOut = overlap
		}
		if err := send(w); err != nil {
			return err
		}
	}
	return nil
}

func (r *AudioRecipe) sequenceWindows(send func(recipeWindow) error) error {
	var parts []recipeWindow
	t := r.Times
	overlap, gap := t["crossfade_ms"], t["gap_ms"]
	var cursor int64
	appendPart := func(input *AudioRecipe, offset, frames int64) {
		var fade int64
		if len(parts) != 0 {
			if gap > 0 {
				parts = append(parts, recipeWindow{start: cursor, frames: gap})
				cursor += gap
			}
			fade = overlap
			parts[len(parts)-1].fadeOut = fade
		}
		start := cursor - fade
		parts = append(parts, recipeWindow{input: input, offset: offset, start: start, frames: frames, fadeIn: fade})
		cursor = start + frames
	}
	if r.Operation == "concat" {
		for _, input := range r.Inputs {
			appendPart(input, 0, input.Frames)
		}
	} else {
		input := r.Inputs[0]
		from, to := t["start_ms"], t["end_ms"]
		if r.Operation == "insert" {
			from, to = t["at_ms"], t["at_ms"]
		}
		if r.Operation == "insert" && r.Inputs[1].Frames == 0 {
			return send(recipeWindow{input: input, frames: input.Frames})
		}
		if from > 0 {
			appendPart(input, 0, from)
		}
		if len(r.Inputs) > 1 && r.Inputs[1].Frames > 0 {
			appendPart(r.Inputs[1], 0, r.Inputs[1].Frames)
		}
		if to < input.Frames {
			appendPart(input, to, input.Frames-to)
		}
	}
	for _, part := range parts {
		if err := send(part); err != nil {
			return err
		}
	}
	return nil
}

func (r *AudioRecipe) TimeMap() (EditTimeMap, error) {
	result := EditTimeMap{Spans: []EditMapSpan{}}
	if r == nil {
		return result, nil
	}
	remaining := editMapWorkLimit
	var appendSpans func(*AudioRecipe, int64, int64, int64) error
	appendSpans = func(input *AudioRecipe, start, end, resultStart int64) error {
		remaining--
		if remaining < 0 {
			return ErrEditMapSize
		}
		if start >= end {
			return nil
		}
		switch {
		case input == nil || input.Operation == "silence":
			result.Spans = append(result.Spans, EditMapSpan{Kind: "gap", ResultStart: resultStart, ResultEnd: resultStart + end - start})
		case input.Operation == "source":
			native := workingPlaybackRange(PlaybackSource{Frames: input.SourceFrames, SampleRate: input.Rate}, start, end)
			result.Spans = append(result.Spans, EditMapSpan{Kind: "source", Source: input.Asset.Ref, ResultStart: resultStart,
				ResultEnd: resultStart + end - start, SourceStart: native.StartFrame, SourceEnd: native.EndFrame, workStart: start, workEnd: end})
		default:
			return input.windows(start, end, func(w recipeWindow) error {
				from, to := max(start, w.start), min(end, w.start+w.frames)
				return appendSpans(w.input, from-w.start+w.offset, to-w.start+w.offset, resultStart+from-start)
			})
		}
		return nil
	}
	err := appendSpans(r, 0, r.Frames, 0)
	slices.SortStableFunc(result.Spans, func(a, b EditMapSpan) int { return cmp.Compare(a.ResultStart, b.ResultStart) })
	return result, err
}

func editJoinWindows(audio ScriptAudio) ([]mix.Join, error) {
	if audio.Recipe == nil {
		return nil, nil
	}
	remaining := editMapWorkLimit
	var check func(*AudioRecipe, int64, int64) error
	check = func(recipe *AudioRecipe, start, end int64) error {
		remaining--
		if remaining < 0 {
			return ErrEditMapSize
		}
		if recipe == nil {
			return nil
		}
		return recipe.windows(start, end, func(w recipeWindow) error {
			return check(w.input, max(start, w.start)-w.start+w.offset, min(end, w.start+w.frames)-w.start+w.offset)
		})
	}
	if err := check(audio.Recipe, 0, audio.Value.Frames()); err != nil {
		return nil, err
	}
	return audio.Value.Joins(), nil
}

func (a ScriptAudio) EditJoins() ([]mix.Join, error) { return editJoinWindows(a) }
