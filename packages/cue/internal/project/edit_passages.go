package project

import (
	"cmp"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type passageEditMap struct {
	frames int64
	spans  []EditMapSpan
}

func (r *ChangeRun) passageEdit(scene string, take Take, base bool) (*passageEditMap, error) {
	if take.Ref == "" {
		return nil, nil
	}
	id := strings.TrimPrefix(scene, ScenePrefix)
	record, staged, err := r.activeScriptEdit(id, take.Ref, base)
	if err != nil {
		return nil, err
	}
	var recipe *AudioRecipe
	if staged != nil {
		recipe = staged.Recipe
	} else if record.Frames != 0 {
		recipe, err = record.Recipe.shape()
		if err != nil {
			return nil, err
		}
	}
	if recipe == nil {
		return nil, nil
	}
	timing, err := recipe.TimeMap()
	return &passageEditMap{frames: recipe.Frames, spans: timing.Spans}, err
}

func (m *passageEditMap) mapPosition(take Take, startMS, endMS int64) (*int64, bool) {
	start, end := m.sourceFrames(take, TranscriptRange{StartMS: startMS, EndMS: endMS})
	if start != end {
		parts := m.mapRanges(take, TranscriptRange{StartMS: startMS, EndMS: endMS})
		for _, part := range parts {
			if part.EndFrame-part.StartFrame == end-start {
				return new(media.FloorMS(part.StartFrame, mix.WorkingRate)), true
			}
		}
		return nil, false
	}
	for _, span := range m.spans {
		if span.Source == take.Ref && span.workStart <= start && start < span.workEnd {
			return new(media.FloorMS(span.ResultStart+start-span.workStart, mix.WorkingRate)), true
		}
	}
	return nil, false
}

func (m *passageEditMap) sourceFrames(take Take, span TranscriptRange) (int64, int64) {
	return media.FrameAtMS(span.StartMS, mix.WorkingRate), min(workingTakeFrames(take), media.FrameAtMS(span.EndMS, mix.WorkingRate))
}

func (m *passageEditMap) mapRanges(take Take, span TranscriptRange) []ReviewSpan {
	start, end := m.sourceFrames(take, span)
	type projected struct {
		ReviewSpan
		offset int64
	}
	var spans []projected
	for _, source := range m.spans {
		if source.Source != take.Ref {
			continue
		}
		from, to := max(start, source.workStart), min(end, source.workEnd)
		if from < to {
			offset := source.ResultStart - source.workStart
			spans = append(spans, projected{ReviewSpan{StartFrame: from + offset, EndFrame: to + offset}, offset})
		}
	}
	// Consecutive mapped source ranges with the same translation are one part.
	slices.SortStableFunc(spans, func(a, b projected) int {
		if order := cmp.Compare(a.offset, b.offset); order != 0 {
			return order
		}
		return cmp.Compare(a.StartFrame, b.StartFrame)
	})
	var combined []projected
	for _, span := range spans {
		if len(combined) > 0 {
			last := &combined[len(combined)-1]
			if span.offset == last.offset && span.StartFrame <= last.EndFrame {
				last.EndFrame = max(last.EndFrame, span.EndFrame)
				continue
			}
		}
		combined = append(combined, span)
	}
	parts := make([]ReviewSpan, 0, len(combined))
	for _, span := range combined {
		parts = append(parts, span.ReviewSpan)
	}
	slices.SortStableFunc(parts, func(a, b ReviewSpan) int { return cmp.Compare(a.StartFrame, b.StartFrame) })
	return parts
}

func mappedPassageRange(part ReviewSpan) TranscriptRange {
	return TranscriptRange{StartMS: media.FloorMS(part.StartFrame, mix.WorkingRate), EndMS: media.DurationMS(part.EndFrame, mix.WorkingRate)}
}

func (m *passageEditMap) mapConfirmedRanges(take Take, positions map[string]TranscriptRange) map[string]TranscriptRange {
	mapped := make(map[string]TranscriptRange, len(positions))
	for cue, source := range positions {
		parts := m.mapRanges(take, source)
		start, end := m.sourceFrames(take, source)
		for _, part := range parts {
			if part.EndFrame-part.StartFrame == end-start {
				mapped[cue] = mappedPassageRange(part)
				break
			}
		}
	}
	return mapped
}

func (m *passageEditMap) remap(passage *ScriptPassage) {
	passage.Edited = true
	if passage.TranscriptRange == nil {
		return
	}
	source := *passage.TranscriptRange
	if passage.Timing == TimingExplicit {
		passage.Parts = []TranscriptRange{source}
		return
	}
	parts := m.mapRanges(passage.Take, source)
	passage.Parts = make([]TranscriptRange, 0, len(parts))
	for _, part := range parts {
		passage.Parts = append(passage.Parts, mappedPassageRange(part))
	}
	if passage.Timing == timingConfirmed {
		start, end := m.sourceFrames(passage.Take, source)
		parts = slices.DeleteFunc(parts, func(part ReviewSpan) bool { return part.EndFrame-part.StartFrame != end-start })
	}
	passage.EditedFrames = parts
	if len(parts) == 0 {
		passage.TranscriptRange = nil
		passage.Timing = "untimed"
		return
	}
	passage.TranscriptRange = new(mappedPassageRange(parts[0]))
}
