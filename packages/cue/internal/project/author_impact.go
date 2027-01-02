package project

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
)

func (e savedEdits) authoringChanged() bool {
	return len(e.Scenes)+len(e.Membership)+len(e.Voices) != 0
}

func (e savedEdits) equalAuthoring(other savedEdits) bool {
	return maps.EqualFunc(e.Scenes, other.Scenes, func(a, b InspectionScene) bool { return reflect.DeepEqual(a, b) }) &&
		maps.Equal(e.SceneCueNumbers, other.SceneCueNumbers) &&
		slices.Equal(e.NewScenes, other.NewScenes) && maps.Equal(e.SceneAfter, other.SceneAfter) &&
		maps.Equal(e.Membership, other.Membership) && maps.Equal(e.Voices, other.Voices) &&
		slices.Equal(e.NewVoices, other.NewVoices)
}

func (e savedEdits) authoringRefs() []string {
	refs := make(map[string]bool)
	for id := range e.Scenes {
		refs[ScenePrefix+id] = true
	}
	for id := range e.Membership {
		refs[ScenePrefix+id] = true
	}
	for id := range e.Voices {
		refs[VoicePrefix+id] = true
	}
	return slices.Sorted(maps.Keys(refs))
}

func (r *ChangeRun) authoringImpact(track bool) (ImpactSummary, error) {
	summary := EmptyImpact()
	fields, affected := make(map[string]bool), make(map[string]bool)
	w := r.work
	var err error
	if len(r.publications) != 0 {
		fields["deliveries"] = true
		summary.Deliveries, err = r.publicationImpact()
		if err != nil {
			return summary, err
		}
	}
	summary.TakeSelections, err = r.selectionImpact()
	if err != nil {
		return summary, err
	}
	summary.UnusedEdits, err = r.unusedEdits(summary.TakeSelections)
	if err != nil {
		return summary, err
	}
	for key := range w.edits.scriptEdits {
		id, _ := splitScriptEditKey(key)
		fields["edit"] = true
		affected[ScenePrefix+id] = true
	}
	for _, selection := range summary.TakeSelections {
		affected[selection.Scene] = true
		fields["take_selections"] = true
	}
	for _, take := range w.edits.scriptTakes {
		affected[take.Scene] = true
		fields["takes"] = true
	}
	for ref, marks := range w.edits.takeMarks {
		if len(marks) == 0 {
			continue
		}
		take, err := r.Take(ref, false)
		if err != nil {
			return summary, err
		}
		affected[take.Scene] = true
		fields["marks"] = true
	}
	for _, transcript := range w.edits.takeTranscripts {
		take, err := r.Take(transcript.Take, false)
		if err != nil {
			return summary, err
		}
		affected[take.Scene] = true
		fields["transcript"] = true
	}
	for _, sound := range w.edits.scriptSounds {
		summary.AddedSounds = append(summary.AddedSounds, sound.Ref)
		fields["sounds"] = true
	}
	if w.Title != w.base.Title {
		fields["title"] = true
	}
	for key := range w.edits.briefAnswers {
		fields[key] = true
	}
	if w.edits.bible != nil {
		fields["bible"] = true
	}
	if w.edits.strategy != "" {
		fields["strategy"] = true
	}
	if len(w.edits.strategies) != 0 {
		fields["strategies"] = true
	}
	for _, source := range r.sources {
		fields["text"] = true
		if source.New {
			fields["sources"] = true
		}
	}
	if len(r.programs) != 0 {
		for ref := range r.programs {
			if strings.HasPrefix(ref, RecipeLibraryPrefix) {
				fields["libraries"] = true
			} else {
				fields["recipes"] = true
			}
		}
	}
	for id, scene := range w.edits.scenes {
		original, err := w.base.Scene(id)
		if errors.Is(err, ErrSceneMissing) {
			fields["scenes"] = true
		} else if err != nil {
			return summary, err
		}
		affected[scene.Ref] = true
		addSceneFields(fields, original.Scene, scene.Scene)
	}
	for id := range w.edits.membership {
		fields["membership"] = true
		affected[ScenePrefix+id] = true
	}
	for id, voice := range w.edits.voices {
		original, err := w.base.Voice(id)
		if errors.Is(err, ErrVoiceMissing) {
			fields["voices"] = true
		} else if err != nil {
			return summary, err
		}
		if original.Name != voice.Name {
			fields["name"] = true
		}
		if original.Direction != voice.Direction {
			fields["direction"] = true
		}
		if original.Character != voice.Character {
			fields["character"] = true
		}
		if original.FishID != voice.FishID {
			fields["provider_voice"] = true
		}
	}
	if len(w.edits.glossaryNotes) != 0 {
		fields["pronunciation_note"] = true
	}
	if len(w.edits.readings) != 0 {
		glossary, err := w.glossaryImpact()
		if err != nil {
			return summary, err
		}
		fields["reading"] = true
		summary.SpokenChanges, summary.CaseVariants = glossary.SpokenChanges, glossary.CaseVariants
		summary.AffectedScenes = glossary.AffectedScenes
		for _, scene := range summary.AffectedScenes {
			delete(affected, scene)
		}
	}
	mediaVoices := make(map[string]bool)
	for _, sample := range r.voiceSamples {
		fields["samples"] = true
		mediaVoices[sample.Voice] = true
	}
	for voice := range r.voiceGeneration {
		fields["generation_ref"] = true
		mediaVoices[voice] = true
	}
	if len(w.edits.voices)+len(mediaVoices) != 0 || w.edits.strategy != "" {
		scenes, err := w.Scenes()
		if err != nil {
			return summary, err
		}
		for _, scene := range scenes {
			if w.edits.strategy != "" || slices.ContainsFunc(scene.Cues, func(cue Cue) bool {
				_, changed := w.edits.voices[cue.Voice]
				return cue.Kind == "dialogue" && (changed || mediaVoices[cue.Voice])
			}) {
				affected[scene.Ref] = true
			}
		}
	}
	mixes, err := r.mixUpdates()
	if err != nil {
		return summary, err
	}
	for id, settings := range w.edits.scriptMixSettings {
		committed, err := r.base.tx.scriptMixRecord("scene_id", id)
		if err != nil {
			return summary, err
		}
		if !((SceneMixSettings{Placements: settings.Placements}).equal(SceneMixSettings{Placements: committed.Settings.Placements})) {
			fields["placements"] = true
		}
		if !slices.Equal(settings.Envelopes, committed.Settings.Envelopes) {
			fields["envelopes"] = true
		}
		if !(SceneMixSettings{Gaps: settings.Gaps}).equal(SceneMixSettings{Gaps: committed.Settings.Gaps}) {
			fields["gaps"] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(mixes)) {
		record := mixes[id]
		affected[ScenePrefix+id] = true
		summary.Listening = append(summary.Listening, ImpactJob{Scene: ScenePrefix + id, Job: MixReviewStage})
		placements, envelopes := record.Settings.timingErrors(id)
		summary.UnresolvedPlacements = append(summary.UnresolvedPlacements, placements...)
		summary.UnresolvedEnvelopes = append(summary.UnresolvedEnvelopes, envelopes...)
		for _, gap := range record.Settings.Gaps {
			if gap.UnresolvedReason != "" {
				summary.UnresolvedGaps = append(summary.UnresolvedGaps, UnresolvedGap{ScenePrefix + id, gap.ID, gap.UnresolvedReason})
			}
		}
		for _, p := range record.Settings.Placements {
			if p.ReplaceMS > 0 {
				summary.MixWarnings = append(summary.MixWarnings, UnresolvedPlacement{ScenePrefix + id, p.ID, "This placement silences the dialogue underneath its replacement interval."})
			}
		}
	}
	if w.edits.scriptProgram != nil || w.edits.scriptSceneOrder != nil || len(mixes)+len(w.edits.scriptEdits)+len(w.edits.takeSelections)+len(w.edits.membership) != 0 {
		quiet := *r
		quiet.reads = make(map[string]string)
		p, err := quiet.Program(false)
		if err != nil {
			return summary, err
		}
		before, err := quiet.Program(true)
		if err != nil {
			return summary, err
		}
		if w.edits.scriptProgram != nil || w.edits.scriptSceneOrder != nil {
			fields["program"] = true
		}
		for _, ref := range programChangedScenes(before, p) {
			affected[ref] = true
		}
		for _, item := range p.Placements {
			if item.UnresolvedReason != "" {
				summary.UnresolvedPlacements = append(summary.UnresolvedPlacements, UnresolvedPlacement{ScenePrefix + item.Position.Scene, item.ID, item.UnresolvedReason})
			}
		}
	}
	summary.ChangedFields = append(summary.ChangedFields, slices.Sorted(maps.Keys(fields))...)
	// Scene references are stable even when their playback position changes.
	summary.AffectedScenes = append(summary.AffectedScenes, slices.Sorted(maps.Keys(affected))...)
	err = r.recordingImpact(&summary, track)
	return summary, err
}

func addSceneFields(fields map[string]bool, original, scene Scene) {
	if original.Title != scene.Title {
		fields["title"] = true
	}
	if original.Beat != scene.Beat {
		fields["beat"] = true
	}
	if original.Source != scene.Source || original.SourceRevision != scene.SourceRevision {
		fields["source"] = true
	}
	if original.Location != scene.Location || !reflect.DeepEqual(original.Exterior, scene.Exterior) {
		fields["location"] = true
	}
	if original.Notes != scene.Notes {
		fields["notes"] = true
	}
	old := make(map[string]Cue, len(original.Cues))
	for _, cue := range original.Cues {
		old[cue.ID] = cue
	}
	for i, cue := range scene.Cues {
		prior, exists := old[cue.ID]
		if !exists || i >= len(original.Cues) || original.Cues[i].ID != cue.ID || prior.Kind != cue.Kind {
			fields["cues"] = true
		}
		if prior.Voice != cue.Voice {
			fields["voice"] = true
		}
		if prior.Text != cue.Text {
			fields["text"] = true
		}
		if prior.Description != cue.Description {
			fields["description"] = true
		}
		if prior.Sound != cue.Sound {
			fields["name"] = true
		}
		if prior.DurationMS != cue.DurationMS {
			fields["duration_ms"] = true
		}
		if !reflect.DeepEqual(prior.StartMS, cue.StartMS) {
			fields["at_ms"] = true
		}
	}
	if len(original.Cues) != len(scene.Cues) {
		fields["cues"] = true
	}
	if !maps.Equal(original.deliveries(), scene.deliveries()) {
		fields["direction"] = true
	}
}
