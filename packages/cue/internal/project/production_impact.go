package project

import (
	"errors"
	"strings"
)

func (r *ChangeRun) recordingImpact(summary *ImpactSummary, track bool) error {
	edits := r.work.edits
	if len(edits.scenes)+len(edits.membership)+len(edits.voices)+len(edits.readings)+len(r.voiceGeneration) == 0 && edits.strategy == "" {
		return nil
	}
	old, err := r.productionInputs(true, track, CompileOptions{})
	if err != nil {
		return err
	}
	next, err := r.productionInputs(false, track, CompileOptions{references: old.options.references})
	if err != nil {
		return err
	}
	if track && (edits.strategy != "" || len(edits.voices)+len(edits.readings)+len(r.voiceGeneration) != 0) {
		if err := r.observe("scenes"); err != nil {
			return err
		}
	}
	var existing []string
	for _, ref := range summary.AffectedScenes {
		id := strings.TrimPrefix(ref, ScenePrefix)
		before, err := r.Scene(id, true, false)
		hasPrior := err == nil
		if err != nil && !errors.Is(err, ErrSceneMissing) {
			return err
		}
		after, err := r.Scene(id, false, false)
		if err != nil {
			return err
		}
		if hasPrior {
			existing = append(existing, id)
		}
		oldRequests, oldOrder, err := r.impactProductionRequests(before, old, track)
		if err != nil {
			return err
		}
		newRequests, newOrder, err := r.impactProductionRequests(after, next, track)
		if err != nil {
			return err
		}
		jobs := append(oldOrder, newOrder...)
		for _, job := range jobs {
			a, b := oldRequests[job], newRequests[job]
			if a == "" && b == "" {
				continue
			}
			delete(oldRequests, job)
			delete(newRequests, job)
			entry := ImpactJob{Scene: ref, Job: job}
			if a == b {
				summary.ReusableRequests = append(summary.ReusableRequests, entry)
				continue
			}
			dependency := "changed"
			if a == "" {
				dependency = "added"
			}
			summary.Recordings = append(summary.Recordings, ImpactRecording{
				ImpactJob: entry, Dependency: dependency, BeforeRequestDigest: a, AfterRequestDigest: b,
			})
		}
	}
	if len(existing) == 0 || r.base.tx == nil || !r.base.tx.hasDecisions {
		return nil
	}
	before, err := r.decisionView(true)
	if err != nil {
		return err
	}
	after, err := r.decisionView(false)
	if err != nil {
		return err
	}
	if track {
		for _, id := range existing {
			targets, err := before.sceneTargets(id)
			if err != nil {
				return err
			}
			targets, err = r.base.tx.appendTakeDecisionTargets(id, targets)
			if err != nil {
				return err
			}
			for _, target := range targets {
				if err := r.observeDecisionTarget(target); err != nil {
					return err
				}
			}
		}
	}
	return summary.compareDecisions(before, after, existing, nil)
}

func (r *ChangeRun) impactProductionRequests(scene InspectionScene, inputs productionInputs, track bool) (map[string]string, []string, error) {
	digests := make(map[string]string)
	if scene.Ref == "" {
		return digests, nil, nil
	}
	if track {
		if err := r.observeRequestScene(scene, inputs.strategy); err != nil {
			return nil, nil, err
		}
	}
	if scene.Retired || scene.Draft || inputs.strategy.Layout == "" {
		return digests, nil, nil
	}
	compiled, err := inputs.inspect.sceneRequests(scene.Scene, inputs.strategy, inputs.readings, inputs.options, inputs.generationEdits)
	if err != nil {
		if isCompileBlocker(err) {
			return digests, nil, nil
		}
		return nil, nil, err
	}
	order := make([]string, 0, len(compiled))
	for _, request := range compiled {
		digests[request.Job] = request.RequestDigest
		order = append(order, request.Job)
	}
	return digests, order, nil
}
