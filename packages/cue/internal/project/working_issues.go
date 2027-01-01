package project

import (
	"errors"
	"reflect"
	"slices"
	"strings"
)

// issueChange records enough of a staged event to revalidate and append it in
// order under the same write lock as its run receipt and performance edits.
type issueChange struct {
	ID, Version        string
	Report             *Issue
	BasedOn            string
	PredecessorVersion string
	SuccessorVersion   string
	PolicyVersion      string
	Resolution         *IssueResolution
	Check              *IssueVerification
}

func (v *Inspection) requireIssue(id string) (Issue, error) {
	if v.edits != nil {
		if issue, ok := v.edits.issues[id]; ok {
			return issue, nil
		}
	}
	return v.tx.requireIssue(id)
}

func (v *Inspection) prepareIssue(scene string, input issueInput) (Issue, Issue, error) {
	if err := v.project.verifyIssueEvidence(v.tx, scene, input); err != nil {
		return Issue{}, Issue{}, err
	}
	saved, err := v.requireIssue(input.ID)
	if err == nil {
		if saved.Scene != scene || !reflect.DeepEqual(saved.issueInput, input) {
			return Issue{}, Issue{}, sceneProblem(ErrIssueConflict, input.ID, "choose a new ID for the new report")
		}
		return saved, Issue{}, nil
	}
	if !errors.Is(err, ErrIssueMissing) {
		return Issue{}, Issue{}, err
	}
	var predecessor Issue
	if input.Supersedes != "" {
		predecessor, err = v.requireIssue(input.Supersedes)
		if errors.Is(err, ErrIssueMissing) || err == nil && (predecessor.Verification == nil || predecessor.SupersededBy != "") {
			return Issue{}, Issue{}, sceneProblem(ErrIssueSupersession, IssuePrefix+input.Supersedes, "choose a resolved issue with no successor")
		}
		if err != nil {
			return Issue{}, Issue{}, err
		}
	}
	return Issue{issueInput: input, Scene: scene, history: []IssueEvent{{Action: "file"}}}, predecessor, nil
}

func (w *WorkingCopy) FileIssue(sceneRef string, body []byte) (Issue, error) {
	input, err := parseIssue(body, sceneRef)
	if err != nil {
		return Issue{}, err
	}
	return w.fileIssue(sceneRef, input)
}

func (w *WorkingCopy) fileIssue(sceneRef string, input issueInput) (Issue, error) {
	id := strings.TrimPrefix(sceneRef, ScenePrefix)
	if !catalogID.MatchString(id) {
		return Issue{}, invalidSceneID(sceneRef)
	}
	scene, err := w.Scene(id)
	if err != nil {
		return Issue{}, sceneProblem(err, id, "choose an active scene")
	}
	issue, predecessor, err := w.prepareIssue(scene.Ref, input)
	if err != nil || issue.IssueVersion != "" {
		return issue, err
	}
	issue.IssueVersion = newIssueVersion()
	change := issueChange{ID: issue.ID, Version: issue.IssueVersion, Report: &issue, PredecessorVersion: predecessor.IssueVersion}
	if predecessor.ID != "" {
		change.SuccessorVersion = newIssueVersion()
		predecessor.IssueVersion, predecessor.SupersededBy = change.SuccessorVersion, issue.ID
		predecessor.history = append(slices.Clone(predecessor.history), IssueEvent{Action: "supersede", SupersededBy: issue.ID})
		w.edits.issues[predecessor.ID] = predecessor
	}
	w.stageIssueChange(issue, change)
	return issue, nil
}

func (w *WorkingCopy) editableIssue(id string) (Issue, error) {
	issue, err := w.requireIssue(id)
	if err != nil {
		return Issue{}, err
	}
	scene, err := w.Scene(strings.TrimPrefix(issue.Scene, ScenePrefix))
	issue.retired = scene.Retired
	return issue, err
}

func (w *WorkingCopy) ResolveIssue(id, version, action, reason string) (Issue, error) {
	resolution, err := newIssueResolution(action, version, "agent", reason)
	if err != nil {
		return Issue{}, sceneProblem(err, IssuePrefix+id, "record the rationale for the remedy")
	}
	issue, err := w.editableIssue(id)
	if err != nil {
		return Issue{}, err
	}
	interview, err := w.tx.interview()
	if err != nil {
		return Issue{}, err
	}
	resolution, err = w.project.prepareIssueResolution(w.tx, issue, resolution, interview.Policy().Policy)
	if err != nil {
		return Issue{}, err
	}
	if issue.Resolution != nil {
		issue.PriorResolutions = append(slices.Clone(issue.PriorResolutions), *issue.Resolution)
	}
	issue.Result = nil
	issue.IssueVersion, issue.Resolution = newIssueVersion(), &resolution
	issue.history = append(slices.Clone(issue.history), IssueEvent{Action: "decide", Resolution: &resolution})
	policyVersion, err := w.tx.decisionReadVersion(policyTarget)
	if err != nil {
		return Issue{}, err
	}
	w.stageIssueChange(issue, issueChange{ID: id, Version: issue.IssueVersion, BasedOn: version, Resolution: &resolution, PolicyVersion: policyVersion})
	return issue, nil
}

func (w *WorkingCopy) VerifyIssue(id, version string, check IssueVerification) (Issue, error) {
	if err := validateIssueVerification(id, check); err != nil {
		return Issue{}, err
	}
	issue, err := w.editableIssue(id)
	if err != nil {
		return Issue{}, err
	}
	check, err = w.project.prepareIssueVerification(w.tx, issue, version, check)
	if err != nil {
		return Issue{}, err
	}
	issue.IssueVersion = newIssueVersion()
	issue.history = append(slices.Clone(issue.history), IssueEvent{Action: "verify", Verification: &check})
	if check.Outcome == "pass" {
		issue.Verification = &check
	} else {
		issue.PriorResolutions = append(slices.Clone(issue.PriorResolutions), *issue.Resolution)
		issue.Resolution = nil
	}
	w.stageIssueChange(issue, issueChange{ID: id, Version: issue.IssueVersion, BasedOn: version, Check: &check})
	return issue, nil
}

func (w *WorkingCopy) stageIssueChange(issue Issue, change issueChange) {
	w.edits.issues[issue.ID] = issue
	w.edits.issueChanges = append(w.edits.issueChanges, change)
}

func (w *WorkingCopy) HasIssueChanges() bool { return len(w.edits.issueChanges) != 0 }

func (w *WorkingCopy) writeIssueChanges(tx *catalogTx, policy string) error {
	view := Inspection{tx: tx, project: w.project}
	for _, change := range w.edits.issueChanges {
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		if err := change.write(&view, policy); err != nil {
			return err
		}
	}
	return nil
}

func (change issueChange) write(v *Inspection, policy string) error {
	tx := v.tx
	if change.Report != nil {
		issue, predecessor, err := v.prepareIssue(change.Report.Scene, change.Report.issueInput)
		if err != nil {
			return err
		}
		if issue.IssueVersion != "" {
			return sceneProblem(ErrIssueConflict, IssuePrefix+issue.ID, "an issue with this ID was filed during the run")
		}
		if predecessor.ID != "" {
			if err := predecessor.checkVersion(change.PredecessorVersion); err != nil {
				return err
			}
		}
		if err := tx.insertIssue(*change.Report); err != nil {
			return err
		}
		if predecessor.ID != "" {
			return tx.saveIssueOutcome(predecessor, change.SuccessorVersion, nil, change.ID)
		}
		return nil
	}

	issue, err := tx.requireIssue(change.ID)
	if err != nil {
		return err
	}
	// Staging checked membership at the point of the operation. The run base
	// check protects the committed membership, including a staged restoration.
	issue.retired = false
	if change.Resolution != nil {
		if change.PolicyVersion != "" {
			current, err := tx.decisionReadVersion(policyTarget)
			if err != nil {
				return err
			}
			if current != change.PolicyVersion {
				return sceneProblem(ErrIssueVersion, IssuePrefix+issue.ID, "the editorial policy changed; choose a remedy under the current policy")
			}
		}
		resolution, err := v.project.prepareIssueResolution(tx, issue, *change.Resolution, policy)
		if err != nil {
			return err
		}
		return v.project.saveIssueChoice(tx, &issue, change.Version, resolution)
	}
	check, err := v.project.prepareIssueVerification(tx, issue, change.BasedOn, *change.Check)
	if err != nil {
		return err
	}
	return tx.saveIssueOutcome(issue, change.Version, &check, "")
}
