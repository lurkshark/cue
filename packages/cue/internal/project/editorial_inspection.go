package project

import (
	"slices"
	"strings"
	"time"
)

func (v *Inspection) ScopedScenes(ref string) ([]InspectionScene, error) {
	if ref == "" {
		return v.Scenes()
	}
	id := strings.TrimPrefix(ref, ScenePrefix)
	scene, err := v.Scene(id)
	if err != nil {
		return nil, sceneProblem(err, id, "choose a scene from cue status")
	}
	return []InspectionScene{scene}, nil
}

func (v *Inspection) Status() (Production, error) {
	state, err := v.tx.production(v.Identity)
	if err != nil {
		return state, err
	}
	view, err := v.approvals()
	if err != nil {
		return state, err
	}
	if v.edits != nil && (v.edits.documentsChanged() || len(v.edits.performance) != 0) {
		ids := make([]string, 0, len(state.Scenes)+len(state.RetiredScenes)+len(v.edits.newScenes))
		stored, err := v.tx.orderedScenes(true, true)
		if err != nil {
			return state, err
		}
		for _, scene := range stored {
			ids = append(ids, strings.TrimPrefix(scene.Ref, ScenePrefix))
		}
		ids = append(ids, v.edits.newScenes...)
		state.Scenes, state.RetiredScenes = []SceneStatus{}, []SceneStatus{}
		for _, id := range ids {
			scene, err := v.Scene(id)
			if err != nil {
				return state, err
			}
			status, err := v.sceneStatus(scene.Scene, view)
			if err != nil {
				return state, err
			}
			if scene.Retired {
				state.RetiredScenes = append(state.RetiredScenes, status)
			} else {
				state.Scenes = append(state.Scenes, status)
			}
		}
		for _, id := range v.edits.newVoices {
			state.Voices = append(state.Voices, v.edits.voices[id].VoiceSummary)
		}
	}
	state.Approvals, err = view.projectStatuses(state)
	return state, err
}

func (v *Inspection) Issues(scene, target string) ([]Issue, error) {
	id := strings.TrimPrefix(target, IssuePrefix)
	issues := []Issue{}
	if target != "" {
		issue, err := v.requireIssue(id)
		if err != nil {
			return nil, err
		}
		issues = append(issues, issue)
	} else {
		var err error
		issues, err = v.tx.issues("", false)
		if err != nil {
			return nil, err
		}
		if v.edits != nil {
			for i, issue := range issues {
				if staged, ok := v.edits.issues[issue.ID]; ok {
					issues[i] = staged
				}
			}
			for _, change := range v.edits.issueChanges {
				if change.report != nil {
					issues = append(issues, v.edits.issues[change.id])
				}
			}
		}
	}
	if scene != "" {
		scenes, err := v.ScopedScenes(scene)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(issues, func(issue Issue) bool { return issue.Scene != scenes[0].Ref }), nil
	}
	return issues, nil
}

func (v *Inspection) IssueVersion(id string) (string, error) {
	issue, err := v.requireIssue(id)
	return issue.IssueVersion, err
}

func (v *Inspection) IssueHistory(scene, target string) ([]IssueEvent, error) {
	issues, err := v.Issues(scene, target)
	if err != nil {
		return nil, err
	}
	if len(issues) == 0 {
		return []IssueEvent{}, nil
	}
	return issues[0].history, nil
}

func (v *Inspection) DecisionHistory(scene, target string) (DecisionHistory, error) {
	history := DecisionHistory{Identity: v.Identity, Ref: target, Decisions: []DecisionEvent{}}
	// A staged addition has no committed events or prior listening evidence.
	if v.edits != nil {
		kind, id, _ := decisionTarget(target)
		if (kind == "script" || kind == "scene") && slices.Contains(v.edits.newScenes, id) ||
			kind == "voice" && slices.Contains(v.edits.newVoices, id) {
			return history, nil
		}
	}
	history, err := v.tx.decisionHistory(v.Identity, target)
	if err != nil || scene == "" {
		return history, err
	}
	history.Deliveries = nil
	id := strings.TrimPrefix(scene, ScenePrefix)
	view, err := v.approvals()
	if err != nil {
		return history, err
	}
	targets, err := view.sceneTargets(id)
	if err != nil {
		return history, err
	}
	matches := map[string]bool{}
	for _, ref := range targets {
		matches[ref] = true
	}
	belongs := func(ref string) (bool, error) {
		if match, ok := matches[ref]; ok {
			return match, nil
		}
		if strings.HasPrefix(ref, TakePrefix) || strings.HasPrefix(ref, EditPrefix) {
			source, err := v.tx.reviewSource(ref)
			if err != nil {
				return false, err
			}
			matches[ref] = source.Scene == ScenePrefix+id
		}
		return matches[ref], nil
	}
	if target != "" {
		match, err := belongs(target)
		if err != nil || match {
			return history, err
		}
		history.Decisions = []DecisionEvent{}
		history.Observations, history.RecordingSwitches, history.Receipts = nil, nil, nil
		return history, nil
	}
	filtered := []DecisionEvent{}
	for _, event := range history.Decisions {
		match, err := belongs(event.Target)
		if err != nil {
			return history, err
		}
		if match {
			filtered = append(filtered, event)
		}
	}
	history.Decisions = filtered
	return history, nil
}

func (v *Inspection) Proposals(scene, target string, now time.Time) ([]ProposalSummary, *Proposal, error) {
	if scene != "" {
		if _, err := v.ScopedScenes(scene); err != nil {
			return nil, nil, err
		}
	}
	records, err := v.proposalsAt(target, now)
	if err != nil {
		return nil, nil, err
	}
	summaries := make([]ProposalSummary, 0, len(records))
	scene = strings.TrimPrefix(scene, ScenePrefix)
	for _, record := range records {
		if scene != "" && record.Source.Scene != ScenePrefix+scene &&
			!slices.ContainsFunc(record.Dependencies, func(input performanceInput) bool { return input.Source.Scene == ScenePrefix+scene }) &&
			!slices.Contains(record.Impact.AffectedScenes, ScenePrefix+scene) {
			continue
		}
		if target != "" {
			return nil, &record.Proposal, nil
		}
		summaries = append(summaries, record.ProposalSummary)
	}
	if target != "" {
		return nil, nil, sceneProblem(ErrProposalMissing, target, "choose an ID from cue proposals")
	}
	return summaries, nil, nil
}
