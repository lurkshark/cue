package project

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

func (w *WorkingCopy) glossaryImpact() (ImpactSummary, error) {
	impact := EmptyImpact()
	if len(w.edits.readings) == 0 {
		return impact, nil
	}
	scenes, err := w.Scenes()
	if err != nil {
		return impact, err
	}
	active := make([]Scene, 0, len(scenes))
	for _, scene := range scenes {
		active = append(active, scene.Scene)
	}
	current, err := w.base.pronunciations()
	if err != nil {
		return impact, err
	}
	proposed, err := w.pronunciations()
	if err != nil {
		return impact, err
	}
	beforeMatcher, afterMatcher := compileReadings(current), compileReadings(proposed)
	terms := slices.Sorted(maps.Keys(w.edits.readings))
	impact.CaseVariants = make(map[string][]GlossarySpelling, len(terms))
	for _, term := range terms {
		impact.CaseVariants[term] = glossarySpellings(active, term, proposed)
	}
	for _, scene := range active {
		deliveries := scene.deliveries()
		firstChange := len(impact.SpokenChanges)
		for _, cue := range scene.Cues {
			if cue.Kind != "dialogue" {
				continue
			}
			before, after, err := compareGlossarySpeech(cue, deliveries[cue.ID], beforeMatcher, afterMatcher)
			if err != nil {
				return impact, &glossaryLineError{err, scene.Ref}
			}
			if before != after {
				impact.SpokenChanges = append(impact.SpokenChanges, GlossaryChange{
					GlossaryLine{scene.Ref, cue.ID, cue.Voice}, before, after,
				})
			}
		}
		if firstChange != len(impact.SpokenChanges) {
			impact.AffectedScenes = append(impact.AffectedScenes, scene.Ref)
		}
	}
	return impact, nil
}

type glossaryLineError struct {
	cause error
	scene string
}

func (e *glossaryLineError) Error() string { return e.cause.Error() }
func (e *glossaryLineError) Unwrap() error { return e.cause }

func compareGlossarySpeech(cue Cue, delivery string, before, after readingMatcher) (string, string, error) {
	directed, reason := projectDirectedLine(cue.Text, delivery)
	if reason != "" {
		spoken := projectSpeech(cue.Text).text
		speech := spokenProjection{text: spoken}
		previous, _ := before.render(spoken, speech)
		proposed, _ := after.render(spoken, speech)
		if previous != proposed {
			return "", "", sceneProblem(ErrReadingBlocked, cue.ID, reason)
		}
		return previous, proposed, nil
	}
	previous, priorBlock := before.render(directed.source, directed.speech)
	proposed, block := after.render(directed.source, directed.speech)
	if block != "" && (block != priorBlock || previous != proposed) {
		return "", "", sceneProblem(ErrReadingBlocked, cue.ID, block)
	}
	if len(directed.speech.gaps) != 0 {
		previous = strings.TrimSpace(projectSpeech(previous).text)
		proposed = strings.TrimSpace(projectSpeech(proposed).text)
	}
	return previous, proposed, nil
}

func (w *WorkingCopy) checkSavedGlossaryImpact(preview ImpactSummary) error {
	current, err := w.glossaryImpact()
	if err != nil {
		var blocked *glossaryLineError
		if errors.As(err, &blocked) {
			return &StaleChange{Changed: []string{blocked.scene}}
		}
		return err
	}
	var changed []string
	if !slices.Equal(preview.SpokenChanges, current.SpokenChanges) {
		changed = append(changed, differentGlossaryScenes(preview, current)...)
	}
	for term, variants := range preview.CaseVariants {
		if !slices.Equal(variants, current.CaseVariants[term]) {
			changed = append(changed, glossaryReadingPrefix+term)
		}
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		return &StaleChange{Changed: slices.Compact(changed)}
	}
	return w.project.checkReadingChoices(w.tx, current.SpokenChanges)
}

func differentGlossaryScenes(preview, current ImpactSummary) []string {
	changesByScene := func(changes []GlossaryChange) map[string][]GlossaryChange {
		scenes := make(map[string][]GlossaryChange)
		for _, change := range changes {
			scenes[change.Scene] = append(scenes[change.Scene], change)
		}
		return scenes
	}
	before, after := changesByScene(preview.SpokenChanges), changesByScene(current.SpokenChanges)
	var changed []string
	for scene, lines := range before {
		if !slices.Equal(lines, after[scene]) {
			changed = append(changed, scene)
		}
	}
	for scene := range after {
		if _, existed := before[scene]; !existed {
			changed = append(changed, scene)
		}
	}
	if len(changed) == 0 {
		// The same affected lines now play in a different order.
		changed = slices.Collect(maps.Keys(before))
	}
	return changed
}
