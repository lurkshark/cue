package project

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type programRepairChapter struct {
	timing  ProgramChapter
	spans   []media.AudioSpan
	takes   map[string]bool
	edit    string
	mix     string
	layered bool
}

type programRepairClock struct {
	timeline programTimeline
	chapters map[string]programRepairChapter
}

type programRepair struct {
	before, after programRepairClock
	changes       []ReviewSpan
	inputs        []programMediaInput
}

func (w *WorkingCopy) StageProgramRepair(load MixAudioLoader, reserve func(int64) error, check func() error) error {
	if !w.HasProgramChanges() {
		return nil
	}

	plan := *w.edits.program
	options := programAudioOptions{load: load, reserve: reserve, check: check}
	after := programRepairClock{chapters: make(map[string]programRepairChapter)}
	options.capture = after.capture(w.Inspection, reserve)
	var inputs []programMediaInput
	seen := make(map[string]bool)
	options.track = func(input programMediaInput) {
		if input.name != "" && !seen[input.name] {
			seen[input.name] = true
			inputs = append(inputs, input)
		}
	}
	var err error
	options.measureDry = len(plan.DryPins) != 0
	if len(plan.Transitions) != 0 || len(plan.Placements) != 0 {
		pcm, err := os.CreateTemp("", "cue-program-review-*.pcm")
		if err != nil {
			return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		defer os.Remove(pcm.Name())
		defer pcm.Close()
		after.timeline, err = w.spoolProgramPCM(plan, pcm, options)
		if err != nil {
			return err
		}
	} else {
		after.timeline, err = w.inspectProgramTimeline(plan, options, nil)
		if err != nil {
			return err
		}
	}

	base, err := w.base.activeProgramPlan(nil)
	if err != nil {
		return err
	}
	repairablePriorProgram(&base)
	before := programRepairClock{chapters: make(map[string]programRepairChapter)}
	if len(base.Order) != 0 {
		options.capture = before.capture(w.base, reserve)
		options.track = nil
		options.priorClock = true
		options.measureDry = false
		before.timeline, err = w.base.inspectProgramTimeline(base, options, nil)
		if err != nil {
			return err
		}
	}
	w.edits.programRepair = &programRepair{
		before: before, after: after, changes: programChangedSpans(before.timeline, after.timeline), inputs: inputs,
	}
	return nil
}

// A retired chapter cannot contribute to the baseline of an explicit repair.
// Hold on to the surviving joins and placements to check their old clock.
func repairablePriorProgram(plan *ProgramPlan) {
	plan.GapBeforeMS = maps.Clone(plan.GapBeforeMS)
	plan.Transitions = slices.Clone(plan.Transitions)
	plan.Placements = slices.Clone(plan.Placements)
	index := make(map[string]int, len(plan.Order))
	for i, id := range plan.Order {
		index[id] = i + 1
	}
	for id := range plan.GapBeforeMS {
		if index[id] == 0 {
			delete(plan.GapBeforeMS, id)
		}
	}
	plan.Transitions = slices.DeleteFunc(plan.Transitions, func(t programTransition) bool {
		return index[t.From] == 0 || index[t.To] != index[t.From]+1
	})
	plan.Placements = slices.DeleteFunc(plan.Placements, func(p programPlacement) bool {
		return p.Chapter != nil && index[*p.Chapter] == 0
	})
}

func (clock *programRepairClock) capture(v *Inspection, reserve func(int64) error) func(programScene, ProgramChapter, media.Audio) error {
	return func(chapter programScene, report ProgramChapter, audio media.Audio) error {
		if err := reserve(256); err != nil {
			return err
		}
		item := programRepairChapter{timing: report, takes: make(map[string]bool)}
		settings, err := v.placementSettings(chapter.id)
		if err != nil {
			return err
		}
		if settings.Layered != nil {
			item.layered = true
			item.takes[settings.Layered.Manifest.Take] = true
			for _, layer := range settings.Layered.Manifest.Layers {
				item.takes[layer.Take] = true
			}
		} else {
			take, edit, err := v.placementPerformance(chapter.scene)
			if err != nil {
				return err
			}
			item.takes[take.Ref] = true
			if edit != nil {
				item.edit = edit.Ref
			}
		}
		mix, err := v.tx.placementMix("scene_id", chapter.id)
		if err != nil {
			return err
		}
		if mix != nil {
			item.mix = mix.ref
		}
		for span := range audio.Contributors() {
			if err := reserve(160); err != nil {
				return err
			}
			item.spans = append(item.spans, span)
		}
		clock.chapters[chapter.scene.Ref] = item
		return nil
	}
}

func programChangedSpans(before, after programTimeline) []ReviewSpan {
	changes := changedPlacementSpans(stagedPlacements{
		before: placementSettings{Placements: before.placements}, current: placementSettings{Placements: after.placements},
	})
	for _, t := range before.transitions {
		if !slices.Contains(after.transitions, t) {
			changes = append(changes, ReviewSpan{t.StartFrame, t.EndFrame})
		}
	}
	for _, t := range after.transitions {
		if !slices.Contains(before.transitions, t) {
			changes = append(changes, ReviewSpan{t.StartFrame, t.EndFrame})
		}
	}
	return changes
}

func (r *programRepair) affectsIssue(tx *catalogTx, issue Issue) (bool, error) {
	old, new := r.before.chapters[issue.Scene], r.after.chapters[issue.Scene]
	if old.timing.Scene == "" && new.timing.Scene == "" {
		return false, nil
	}
	before, err := old.issueWindows(tx, issue)
	if err != nil {
		return false, err
	}
	after, err := new.issueWindows(tx, issue)
	if err != nil {
		return false, err
	}
	affected, unchanged := false, false
	for _, pair := range [][2][]ReviewSpan{{before, after}, {after, before}} {
		for _, window := range pair[0] {
			if !slices.Contains(pair[1], window) || overlapsPlacement(window, r.changes) {
				affected = true
			} else {
				unchanged = true
			}
		}
	}
	if affected && unchanged {
		return false, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID,
			"clarify which passage needs repair because the program changes only some occurrences of the cited audio")
	}
	return affected, nil
}

func (c programRepairChapter) issueWindows(tx *catalogTx, issue Issue) ([]ReviewSpan, error) {
	if c.timing.Scene == "" {
		return nil, nil
	}
	var windows []ReviewSpan
	switch {
	case c.takes[issue.Ref]:
		take, err := tx.requireTake(issue.Ref)
		if err != nil {
			return nil, err
		}
		start, end := sourceInterval(take.ProbeResult, issue.StartMS, issue.EndMS)
		spans := slices.DeleteFunc(slices.Clone(c.spans), func(span media.AudioSpan) bool {
			if span.SourceDigest != issue.AudioSHA256 || span.SourceRef != "" && span.SourceRef != issue.Ref {
				return true
			}
			return c.layered && span.Name != take.Job && (span.Name != "" || take.Job != performanceJob)
		})
		for _, part := range projectEvidence(spans, start, end) {
			windows = append(windows, part.window())
		}
		if len(windows) == 0 && c.edit != "" {
			windows = append(windows, replacementWindow(spans, start, end, c.timing.EndFrame-c.timing.StartFrame))
		}
	case c.edit != "" && issue.Ref == c.edit, c.mix != "" && issue.Ref == c.mix:
		evidence, err := tx.reviewSource(issue.Ref)
		if err != nil {
			return nil, err
		}
		start, end := sourceInterval(evidence.ProbeResult, issue.StartMS, issue.EndMS)
		windows = append(windows, ReviewSpan{start, end})
	}
	for i := range windows {
		windows[i].StartFrame += c.timing.StartFrame
		windows[i].EndFrame += c.timing.StartFrame
	}
	return windows, nil
}

// Only program edits request assembly authorization. Earlier component and
// program renders remain available under their original identities.
func (w *WorkingCopy) programAffectsIssue(tx *catalogTx, issue Issue) (bool, error) {
	if w.edits.programRepair == nil {
		return false, nil
	}
	return w.edits.programRepair.affectsIssue(tx, issue)
}
