package project

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Unlike a repair, a document revision needs a decision on a review target.
var ErrSceneChoice = fmt.Errorf("%w for this recorded scene", ErrRunAuthority)

func (v *approvalView) producerRevision(target string) (bool, error) {
	status, err := v.status(target)
	return status.State == ApprovalRevisionRequested && status.verdictActor == "producer", err
}

// A producer decision on the scene covers every part of the change. Otherwise
// each affected script and voice must be covered by its own current decision.
func (v *approvalView) requireChoice(scene string, targets ...string) error {
	covered, err := v.producerRevision(scene)
	if err != nil || covered {
		return err
	}
	for _, target := range targets {
		ok, err := v.producerRevision(target)
		if err != nil {
			return err
		}
		if !ok {
			return missingSceneChoice(scene)
		}
	}
	if len(targets) == 0 {
		return missingSceneChoice(scene)
	}
	return nil
}

func missingSceneChoice(ref string) error {
	return sceneProblem(ErrSceneChoice, ref, "record a current producer revision request before changing the scene")
}

// Check the committed selection and cast, even if this edit removes the
// speaker, changes the strategy or retires the scene.
func (w *WorkingCopy) checkDocumentChoices(tx *catalogTx, policy string) error {
	if policy != "consultative" || !w.documentsChanged() {
		return nil
	}
	view, err := w.project.approvalView(tx)
	if err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(view.selections)) {
		scene, err := view.scene(id)
		if err != nil {
			return err
		}
		if scene.Retired {
			continue
		}
		if w.edits.strategy != "" || w.edits.membership[id].Action == "retire" {
			if err := view.requireChoice(scene.Ref); err != nil {
				return err
			}
			continue
		}
		var targets []string
		if _, changed := w.edits.scenes[id]; changed {
			targets = append(targets, scriptPrefix+id)
		}
		for _, voice := range scene.voices {
			if _, changed := w.edits.voices[voice]; changed {
				targets = append(targets, VoicePrefix+voice)
			}
		}
		if len(targets) > 0 {
			if err := view.requireChoice(scene.Ref, targets...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Project) checkReadingChoices(tx *catalogTx, changes []GlossaryChange) error {
	if len(changes) == 0 {
		return nil
	}
	interview, err := tx.interview()
	if err != nil || interview.Policy().Policy != "consultative" {
		return err
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, change := range changes {
		id := strings.TrimPrefix(change.Scene, ScenePrefix)
		if seen[id] || len(view.selections[id]) == 0 {
			continue
		}
		seen[id] = true
		if err := view.requireChoice(change.Scene, scriptPrefix+id); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) checkSwitchChoice(tx *catalogTx, event RecordingSwitch) error {
	if event.PreviousTake == "" {
		return nil
	}
	interview, err := tx.interview()
	if err != nil || interview.Policy().Policy != "consultative" {
		return err
	}
	if event.Job == performanceJob && tx.hasRegenerations {
		// Only the exact pair linked to the current producer choice can be
		// exchanged. The ordinary script, job and media checks have already run.
		var pair bool
		err := tx.QueryRow(`SELECT EXISTS (
    SELECT 1 FROM issue_regenerations g
    JOIN review_issues i ON i.version = g.version
    JOIN issue_resolutions r ON r.version = g.version
    WHERE i.scene_id = ? AND r.action = 'regenerate' AND r.actor = 'producer'
    AND ((g.prior_take = ? AND g.replacement_take = ?)
      OR (g.replacement_take = ? AND g.prior_take = ?)))`,
			strings.TrimPrefix(event.Scene, ScenePrefix), event.PreviousTake, event.Take, event.PreviousTake, event.Take).Scan(&pair)
		if err != nil || pair {
			return err
		}
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return err
	}
	return view.requireChoice(event.Scene)
}
