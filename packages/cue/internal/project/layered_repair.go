package project

import (
	"reflect"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// StageLayeredRepair supplies the previous audition clock and affected ranges
// to the same authority check used by other scene mixes.
func (w *WorkingCopy) StageLayeredRepair(id string, load MixAudioLoader, reserve func(int64) error, check func() error) (bool, error) {
	mix, ok := w.edits.placementMixes[id]
	if !ok || mix.placements.current.Layered == nil {
		return false, nil
	}
	scene, view, err := w.layeredMixScene(id)
	if err != nil {
		return true, err
	}
	current := mix.placements.current.Layered
	if err := w.project.verifyLayeredInputs(w.tx, scene.Scene, view.selections[id], current.Manifest, check); err != nil {
		return true, err
	}
	saved, err := w.tx.placementMix("scene_id", id)
	if err != nil {
		return true, err
	}
	if saved != nil {
		mix.before, err = load(saved.ref, saved.reviewSource().ProbeResult, func() (media.Audio, error) {
			return w.project.readLayeredMix(saved, check)
		})
	} else {
		mix.before, err = load(mix.take.Ref, mix.take.ProbeResult, func() (media.Audio, error) {
			return w.TakeAudio(mix.take, check)
		})
	}
	if err != nil {
		return true, err
	}
	// Like placements, changed layer settings affect their direct and
	// reflection ranges. Compare the PCM as well to catch changes to the
	// dialogue clock and indirect changes such as ducking around a new gap.
	prior := mix.placements.before.Layered
	nextDraft, err := parseLayeredDraft(current.Draft, scene.Ref)
	if err != nil {
		return true, err
	}
	var priorDraft layeredDraft
	if prior != nil {
		priorDraft, err = parseLayeredDraft(prior.Draft, scene.Ref)
		if err != nil {
			return true, err
		}
		for id, span := range prior.Manifest.Layers {
			if !reflect.DeepEqual(priorDraft.layers[id], nextDraft.layers[id]) || span != current.Manifest.Layers[id] {
				mix.changes = appendLayerRanges(mix.changes, priorDraft.layers[id], span)
			}
		}
	}
	for id, span := range current.Manifest.Layers {
		if prior == nil || !reflect.DeepEqual(priorDraft.layers[id], nextDraft.layers[id]) || span != prior.Manifest.Layers[id] {
			mix.changes = appendLayerRanges(mix.changes, nextDraft.layers[id], span)
		}
	}
	if err := mix.before.ComparePCM(mix.audio, check, func(start, end int64) error {
		if err := reserve(32); err != nil {
			return err
		}
		mix.changes = append(mix.changes, ReviewSpan{start, end})
		return nil
	}); err != nil {
		return true, err
	}
	w.edits.placementMixes[id] = mix
	return true, nil
}

func appendLayerRanges(spans []ReviewSpan, draft layeredSoundDraft, layer layeredSoundSpan) []ReviewSpan {
	spans = append(spans, ReviewSpan{layer.Start, layer.DirectEnd})
	for _, reflection := range draft.treatment.Acoustics.Reflections {
		delay := media.FrameAtMS(reflection.DelayMS, media.StereoRate)
		spans = append(spans, ReviewSpan{layer.Start + delay, layer.DirectEnd + delay})
	}
	return spans
}

func (mix stagedPlacementMix) layeredTakeIssueWindow(tx *catalogTx, issue Issue, changes []ReviewSpan) (ReviewSpan, error) {
	take, err := tx.requireTake(issue.Ref)
	if err != nil {
		return ReviewSpan{}, err
	}
	start, end := sourceInterval(take.ProbeResult, issue.StartMS, issue.EndMS)
	mapped := func(audio media.Audio, settings *layeredMixSettings) []mappedEvidence {
		if settings != nil {
			ref := settings.Manifest.Take
			if take.Job != performanceJob {
				ref = settings.Manifest.Layers[take.Job].Take
			}
			if ref != take.Ref {
				return nil
			}
		}
		var spans []media.AudioSpan
		for span := range audio.Contributors() {
			isJob := span.Name == take.Job || span.Name == "" && take.Job == performanceJob
			if isJob && span.SourceDigest == issue.AudioSHA256 && (span.SourceRef == "" || span.SourceRef == issue.Ref) {
				spans = append(spans, span)
			}
		}
		return projectEvidence(spans, start, end)
	}
	before := mapped(mix.before, mix.placements.before.Layered)
	after := mapped(mix.audio, mix.placements.current.Layered)
	affected := false
	var window ReviewSpan
	for _, part := range before {
		if !slices.Contains(after, part) || overlapsPlacement(part.window(), changes) {
			affected = true
			window = unionWindow(window, part.window())
		}
	}
	for _, part := range after {
		if !slices.Contains(before, part) || overlapsPlacement(part.window(), changes) {
			affected = true
			window = unionWindow(window, part.window())
		}
	}
	if !affected {
		return ReviewSpan{}, nil
	}
	// A looped recording can contribute multiple occurrences of the same
	// evidence. Use the existing ambiguity diagnostic if only some changed.
	for _, part := range after {
		if slices.Contains(before, part) && !overlapsPlacement(part.window(), changes) {
			return ReviewSpan{}, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID, "the layered edit changes only some occurrences of the cited audio; clarify the passage to repair")
		}
	}
	return ReviewSpan{min(window.StartFrame, mix.frames-1), min(window.EndFrame, mix.frames)}, nil
}

func (w *WorkingCopy) verifyStagedLayeredInputs(tx *catalogTx, id string, mix stagedPlacementMix) error {
	live := *w.Inspection
	live.tx, live.approval = tx, nil
	scene, view, err := live.layeredMixScene(id)
	if err != nil {
		return err
	}
	return w.project.verifyLayeredInputs(tx, scene.Scene, view.selections[id], mix.placements.current.Layered.Manifest, tx.ctx.Err)
}
