package project

import (
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func (mix stagedPlacementMix) changedSpans() []ReviewSpan {
	if mix.placements.current.Layered != nil {
		return mix.changes
	}
	edits := mix.placements
	spans := changedPlacementSpans(edits)
	before, current := edits.before.Envelopes, edits.current.Envelopes
	if before.equal(current) {
		return spans
	}
	sameMaster := before.MasterSHA256 == current.MasterSHA256
	// Use the actual dry length so a rounded-up EOF cannot widen a fade-out's
	// affected span beyond the last changed frame.
	byInterval := make(map[EnvelopeInterval]int64, len(before.Intervals)+len(current.Intervals))
	for _, e := range before.Intervals {
		byInterval[e] = before.DryFrames
	}
	for _, e := range current.Intervals {
		if _, exists := byInterval[e]; sameMaster && exists {
			delete(byInterval, e)
		} else {
			byInterval[e] = max(byInterval[e], current.DryFrames)
		}
	}
	for e, dryFrames := range byInterval {
		if !e.Mute && e.GainDB == 0 {
			continue
		}
		start, end := e.frameBounds(dryFrames)
		if e.FadeInMS != 0 {
			start++
		}
		if e.FadeOutMS != 0 {
			end--
		}
		spans = append(spans, ReviewSpan{start, end})
	}
	return spans
}

func changedPlacementSpans(edits stagedPlacements) []ReviewSpan {
	var spans []ReviewSpan
	before := make(map[string]Placement, len(edits.before.Placements))
	for _, p := range edits.before.Placements {
		before[p.ID] = p
	}
	for _, p := range edits.current.Placements {
		old, exists := before[p.ID]
		delete(before, p.ID)
		if exists && equalPlacements(old, p) {
			continue
		}
		if exists {
			spans = appendPlacementSpans(spans, old)
		}
		spans = appendPlacementSpans(spans, p)
	}
	for _, p := range before {
		spans = appendPlacementSpans(spans, p)
	}
	return spans
}

func appendPlacementSpans(spans []ReviewSpan, p Placement) []ReviewSpan {
	spans = append(spans, ReviewSpan{p.StartFrame, p.DirectEndFrame})
	for _, reflection := range p.Treatment.Acoustics.Reflections {
		delay := media.FrameAtMS(reflection.DelayMS, media.StereoRate)
		spans = append(spans, ReviewSpan{p.StartFrame + delay, p.DirectEndFrame + delay})
	}
	return spans
}

func overlapsPlacement(window ReviewSpan, changes []ReviewSpan) bool {
	return slices.ContainsFunc(changes, func(change ReviewSpan) bool {
		return window.StartFrame < window.EndFrame && window.StartFrame < change.EndFrame && change.StartFrame < window.EndFrame
	})
}

func (w *WorkingCopy) placementIssueWindow(tx *catalogTx, id string, issue Issue, changes []ReviewSpan) (ReviewSpan, error) {
	mix := w.edits.placementMixes[id]
	if mix.placements.current.Layered != nil && strings.HasPrefix(issue.Ref, TakePrefix) {
		return mix.layeredTakeIssueWindow(tx, issue, changes)
	}
	if len(changes) == 0 {
		return ReviewSpan{}, nil
	}
	var windows []ReviewSpan
	switch {
	case mix.take.Ref != "" && issue.Ref == mix.take.Ref:
		start, end := sourceInterval(mix.take.ProbeResult, issue.StartMS, issue.EndMS)
		var spans []media.AudioSpan
		for span := range mix.performance.Contributors() {
			if span.SourceDigest == issue.AudioSHA256 && (span.SourceRef == "" || span.SourceRef == issue.Ref) {
				spans = append(spans, span)
			}
		}
		for _, part := range projectEvidence(spans, start, end) {
			windows = append(windows, part.window())
		}
		if len(windows) == 0 && mix.edit != nil {
			windows = append(windows, replacementWindow(spans, start, end, mix.performance.Frames()))
		}
	case strings.HasPrefix(issue.Ref, EditPrefix) && mix.edit != nil:
		evidence, err := tx.performanceEdit("ref", issue.Ref)
		if err != nil || evidence == nil || evidence.TakeRef != mix.take.Ref {
			return ReviewSpan{}, err
		}
		start, end := sourceInterval(evidence.Probe(), issue.StartMS, issue.EndMS)
		windows = append(windows, ReviewSpan{start, end})
		if edit, staged := w.edits.performance[id]; staged {
			window, err := edit.remapEditedWindow(windows[0], issue)
			if err != nil {
				return ReviewSpan{}, err
			}
			windows = []ReviewSpan{window}
		}
	case strings.HasPrefix(issue.Ref, PlacementMixPrefix):
		evidence, err := tx.reviewSource(issue.Ref)
		if err != nil {
			return ReviewSpan{}, err
		}
		start, end := sourceInterval(evidence.ProbeResult, issue.StartMS, issue.EndMS)
		windows = append(windows, ReviewSpan{start, end})
	}

	var affected ReviewSpan
	for _, window := range windows {
		if overlapsPlacement(window, changes) {
			affected = unionWindow(affected, window)
		}
	}
	if affected.EndFrame == 0 {
		return affected, nil
	}
	for _, window := range windows {
		if !overlapsPlacement(window, changes) {
			return ReviewSpan{}, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID,
				"the evidence maps to multiple passages and only some are changed by the mix; clarify which passage needs repair")
		}
	}
	frames := mix.frames
	if frames == 0 {
		return ReviewSpan{}, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID, "the new mix has no audio to recheck")
	}
	return ReviewSpan{min(affected.StartFrame, frames-1), min(affected.EndFrame, frames)}, nil
}
