package project

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrUnresolvedPlacementAnchor = errors.New("unresolved placement anchor")

// PlacementSource identifies the exact confirmation used when placing a sound.
// The original millisecond bounds survive every subsequent performance edit.
type PlacementSource struct {
	TakeMark
	OffsetMS  int64 `json:"offset_ms"`
	Confirmed bool  `json:"confirmed"`
}

func (v *Inspection) PlacementSource(scene, name string, markerTake *Take, offsetMS int64) (*PlacementSource, error) {
	var take Take
	if markerTake != nil {
		take = *markerTake
	} else {
		var err error
		take, _, err = v.PlacementPerformance(scene)
		if err != nil {
			return nil, err
		}
	}
	source := &PlacementSource{TakeMark: TakeMark{Take: take.Ref, Digest: take.Digest, Name: name}, OffsetMS: offsetMS}
	mark, err := v.tx.takeMark(take, name)
	if err != nil {
		return nil, err
	}
	if mark != nil && mark.Digest == take.Digest && (mark.StartMS == mark.EndMS) == (markerTake != nil) {
		source.TakeMark, source.Confirmed = *mark, true
	}
	return source, nil
}

type UnresolvedPlacement struct {
	Scene     string `json:"scene"`
	Placement string `json:"placement"`
	Reason    string `json:"reason"`
}

func RequireResolvedPlacements(items []Placement) error {
	for _, p := range items {
		if p.UnresolvedReason != "" {
			return sceneProblem(ErrUnresolvedPlacementAnchor, p.ID, p.UnresolvedReason)
		}
	}
	return nil
}

// ResolvedPlacements overlays output positions on the authored placements.
// When every placement is fixed, the original slice can be reused.
func (v *Inspection) ResolvedPlacements(scene string, items []Placement) ([]Placement, error) {
	if !slices.ContainsFunc(items, func(p Placement) bool { return p.Source != nil }) {
		return items, nil
	}

	current, err := v.Scene(scene)
	if err != nil {
		return nil, err
	}
	take, edit, err := v.placementPerformance(current)
	if err != nil {
		return nil, err
	}
	var spans []media.AudioSpan
	if staged, ok := v.StagedPerformance(scene); ok {
		spans = slices.Collect(staged.Contributors())
	} else if edit != nil {
		spans = slices.Clone(edit.Spans)
	} else if take.Ref != "" {
		frames := media.StereoFrames(take.Frames, take.SampleRate)
		spans = []media.AudioSpan{{SourceRef: take.Ref, SourceDigest: take.Digest, SourceEnd: frames, ResultEnd: frames}}
	}
	slices.SortFunc(spans, func(a, b media.AudioSpan) int { return cmp.Compare(a.SourceStart, b.SourceStart) })

	resolved := slices.Clone(items)
	for i, p := range resolved {
		if p.Source == nil {
			continue
		}
		if v.tx != nil {
			if err := v.tx.ctx.Err(); err != nil {
				return nil, err
			}
		}
		resolved[i] = p.resolveAnchor(take, current.Cues, spans)
	}
	return resolved, nil
}

func (p Placement) resolveAnchor(take Take, cues []Cue, spans []media.AudioSpan) Placement {
	source := p.Source
	reason := ""
	switch {
	case take.Ref == "":
		reason = "Select a performance and confirm the source position."
	case take.Ref != source.Take || take.Digest != source.Digest:
		reason = "The selected performance changed. Confirm the position on the selected take and recreate the placement."
	case (p.Anchor == "after" || p.Anchor == "before") && (!source.Confirmed || timingCue(cues, source.Name).Kind != "dialogue"):
		reason = "Confirm the dialogue span and recreate the placement."
	case p.Anchor == "marker" && !source.Confirmed:
		reason = "Confirm the point and recreate the placement."
	}

	direct, extent := p.DirectEndFrame-p.StartFrame, p.EndFrame-p.StartFrame
	if reason == "" {
		start, end := sourceInterval(take.ProbeResult, source.StartMS, source.EndMS)
		if p.Anchor == "marker" {
			// A point follows the frame at its boundary, including at a cut.
			end = start + 1
		}
		var position, mappedStart int64
		mappedStart, position, reason = mapAnchor(take, spans, start, end)
		if reason == "" {
			if p.Anchor == "marker" {
				position--
			} else if p.Anchor == "before" {
				position = mappedStart
			}
			position += source.OffsetMS * (media.StereoRate / 1000)
			if position < 0 || position > media.MaxStereoWAVFrames-extent {
				reason = "Choose an offset that keeps the entire occurrence on the scene timeline."
			} else {
				p.StartFrame, p.DirectEndFrame, p.EndFrame = position, position+direct, position+extent
			}
		}
	}
	p.UnresolvedReason = reason
	return p
}

// mapAnchor requires every source frame to contribute exactly once and in
// order. A line end uses the exclusive end of its last retained contribution.
func mapAnchor(take Take, spans []media.AudioSpan, start, end int64) (int64, int64, string) {
	var firstMapped int64
	cursor, resultStart, resultEnd := start, int64(-1), int64(-1)
	for _, span := range spans {
		if span.SourceStart >= end {
			break
		}
		if span.SourceRef != take.Ref || span.SourceDigest != take.Digest {
			continue
		}
		first, last := max(start, span.SourceStart), min(end, span.SourceEnd)
		if first >= last {
			continue
		}
		if first < cursor {
			return 0, 0, "The anchor is duplicated by the edit. Restore a single occurrence or remap the placement."
		}
		if first > cursor {
			break
		}
		offset := span.ResultStart - span.SourceStart
		mappedStart, mappedEnd := first+offset, last+offset
		if first == start {
			firstMapped = mappedStart
		}
		if mappedStart < resultStart || mappedEnd < resultEnd {
			return 0, 0, "The edit reorders the anchor. Remap the placement."
		}
		cursor, resultStart, resultEnd = last, mappedStart, mappedEnd
	}
	if cursor != end {
		return 0, 0, "The edit removes all or part of the anchor. Restore the source passage or remap the placement."
	}
	return firstMapped, resultEnd, ""
}

func (v *Inspection) UnresolvedPlacements() ([]UnresolvedPlacement, error) {
	if (v.tx == nil || !v.tx.hasPlacementMixes) && (v.edits == nil || len(v.edits.placements) == 0) {
		return nil, nil
	}
	scenes, err := v.Scenes()
	if err != nil {
		return nil, err
	}
	var unresolved []UnresolvedPlacement
	for _, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		items, err := v.Placements(id)
		if err != nil {
			return nil, err
		}
		resolved, err := v.ResolvedPlacements(id, items)
		if err != nil {
			return nil, err
		}
		for _, p := range resolved {
			if p.UnresolvedReason != "" {
				unresolved = append(unresolved, UnresolvedPlacement{scene.Ref, p.ID, p.UnresolvedReason})
			}
		}
	}
	return unresolved, nil
}
