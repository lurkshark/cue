package project

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const decisionReadPrefix = "decisions:"

type DecisionPreview struct {
	Target   string          `json:"target"`
	Version  string          `json:"version"`
	Verdict  string          `json:"verdict"`
	Reason   string          `json:"reason"`
	Heard    []DecisionHeard `json:"heard"`
	Blockers []string        `json:"blockers"`
}

type DecisionHeard struct {
	ID    string        `json:"id"`
	Range PlaybackRange `json:"range"`
}

func (r *ChangeRun) StageDecision(target, verdict, reason string) error {
	if err := validateDecisionReason(reason); err != nil {
		return err
	}
	switch verdict {
	case "approve", "revise", "note":
	default:
		return ErrDecisionAction
	}
	if strings.HasPrefix(target, DeliveryPrefix) {
		return sceneProblem(ErrDecisionActor, target, "the producer reports delivery decisions")
	}
	if _, _, err := decisionTarget(target); err != nil {
		return err
	}
	view, err := r.base.project.approvalView(r.base.tx)
	if err != nil {
		return err
	}
	view.pending = r.decisions
	status, err := view.status(target)
	if err != nil {
		return err
	}
	if err := agentDecisionAllowed(view.policy, status, verdict); err != nil {
		return err
	}
	heard, err := r.decisionHeard(target)
	if err != nil {
		return err
	}
	r.decisions = append(r.decisions, DecisionPreview{target, status.Version, verdict, reason, heard, status.Blockers})
	return nil
}

func agentDecisionAllowed(policy string, status ApprovalStatus, verdict string) error {
	if policy == "consultative" && verdict == "approve" {
		return sceneProblem(ErrRunAuthority, status.Target, "the producer reports approvals under consultative policy")
	}
	if verdict == "approve" && status.revisionRequest != 0 && status.verdictActor == "producer" {
		detail := fmt.Sprintf("The producer's revision request (decision %d) still applies to this version.", status.revisionRequest)
		return sceneProblem(ErrApprovalBlocked, status.Target, detail)
	}
	return validateApproval(status, verdict)
}

func (r *ChangeRun) decisionHeard(target string) ([]DecisionHeard, error) {
	kind, id, err := decisionTarget(target)
	if err != nil {
		return nil, err
	}
	reports, err := r.base.ListeningReports()
	if err != nil {
		return nil, err
	}
	heard := []DecisionHeard{}
	for _, report := range reports {
		if report.WithdrawnReason != "" {
			continue
		}
		matches := report.Source.Ref == target
		if kind == "scene" || kind == "script" {
			matches = matches || report.Source.Scene == ScenePrefix+id
			for _, segment := range report.Segments {
				matches = matches || segment.Source.Scene == ScenePrefix+id
			}
		}
		if matches {
			heard = append(heard, DecisionHeard{report.ID, report.Range})
		}
	}
	return heard, nil
}

func (c *catalogTx) commitAgentDecisions(p *Project, identity Identity, updates []DecisionPreview, now time.Time) error {
	for _, update := range updates {
		view, err := p.approvalView(c)
		if err != nil {
			return err
		}
		status, err := view.status(update.Target)
		if err != nil {
			return err
		}
		if status.Version != update.Version {
			return &StaleChange{Changed: []string{update.Target}}
		}
		if err := agentDecisionAllowed(view.policy, status, update.Verdict); err != nil {
			return err
		}
		if _, err := c.appendDecision(identity, status, update.Verdict, "agent", update.Reason, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChangeRun) DecisionEvents(base bool) ([]DecisionEvent, error) {
	if err := r.observe(decisionReadPrefix); err != nil {
		return nil, err
	}
	history, err := r.base.tx.decisionHistory(r.base.Identity, "")
	if err != nil || base {
		return history.Decisions, err
	}
	events := history.Decisions
	for _, decision := range r.decisions {
		events = append(events, r.stagedDecisionEvent(decision))
	}
	return events, nil
}

func (r *ChangeRun) stagedDecisionEvent(decision DecisionPreview) DecisionEvent {
	return DecisionEvent{Target: decision.Target, Version: decision.Version, Action: decision.Verdict,
		Actor: "agent", AttributionSource: "agent", Reason: decision.Reason, Revision: r.base.Revision}
}

func (r *ChangeRun) ApprovalStatuses(base bool) ([]ApprovalStatus, error) {
	for _, ref := range []string{"strategy", glossaryReadingsRef, decisionReadPrefix + policyTarget} {
		if err := r.observe(ref); err != nil {
			return nil, err
		}
	}
	view, err := r.decisionView(base)
	if err != nil {
		return nil, err
	}
	voices, err := r.Voices(base, true)
	if err != nil {
		return nil, err
	}
	scenes, err := r.Scenes(base, true)
	if err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(voices)+len(scenes)*3)
	for _, id := range voices {
		targets = append(targets, VoicePrefix+id)
	}
	active := make(map[string]bool, len(scenes))
	for _, scene := range scenes {
		active[scene.Ref] = true
		related, err := view.sceneTargets(strings.TrimPrefix(scene.Ref, ScenePrefix))
		if err != nil {
			return nil, err
		}
		targets = append(targets, related...)
	}
	if err := r.VisitTakes(base, true, func(take Take) error {
		if active[take.Scene] {
			targets = append(targets, take.Ref)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, target := range targets {
		if err := r.observeDecisionTarget(target); err != nil {
			return nil, err
		}
	}
	statuses, err := view.statusesFor(targets)
	if err != nil {
		return nil, err
	}
	deliveries, err := r.Deliveries(base)
	if err != nil {
		return nil, err
	}
	for _, delivery := range deliveries {
		if err := r.observe(decisionReadPrefix + delivery.Ref); err != nil {
			return nil, err
		}
		status, err := r.base.tx.deliveryApproval(delivery, nil)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, status)
	}
	for i := range statuses {
		if statuses[i].State == ApprovalPending {
			statuses[i].Version = ""
		}
	}
	return statuses, err
}

func (r *ChangeRun) decisionView(base bool) (*approvalView, error) {
	if base {
		return r.base.approvals()
	}
	working := *r.work.Inspection
	working.approval = nil
	view, err := working.approvals()
	if err != nil {
		return nil, err
	}
	view.pending = r.decisions
	view.voiceAssets = r
	view.takeEdits = make(map[string]Take, len(working.edits.scriptTakes))
	for _, take := range working.edits.scriptTakes {
		view.takeEdits[take.Ref] = take
	}
	if view.selections == nil {
		view.selections = make(map[string]map[string]string)
	}
	for _, selection := range working.edits.takeSelections {
		id := strings.TrimPrefix(selection.Scene, ScenePrefix)
		if view.selections[id] == nil {
			view.selections[id] = make(map[string]string)
		}
		view.selections[id][selection.Job] = strings.TrimPrefix(selection.Take, TakePrefix)
	}
	view.stagedMixSettings = working.edits.scriptMixSettings
	view.stagedTrackEdits = working.edits.scriptEdits
	readings, err := working.pronunciations()
	view.readings = compileReadings(readings)
	return view, err
}

func (r *ChangeRun) observeDecisionTarget(target string) error {
	if err := r.observe(decisionReadPrefix + target); err != nil {
		return err
	}
	kind, id, err := decisionTarget(target)
	if err != nil {
		return err
	}
	switch kind {
	case "script", "scene":
		return r.observe(ScenePrefix + id)
	case "voice":
		if err := r.observe(voiceSamplePrefix + id); err != nil {
			return err
		}
		if err := r.observe(voiceReferencePrefix + id); err != nil {
			return err
		}
		return r.observe(target)
	case "take":
		return r.observe(target)
	default:
		return nil
	}
}

func (r *ChangeRun) SceneApprovalStale(id string, base bool) (bool, error) {
	view, err := r.decisionView(base)
	if err != nil {
		return false, err
	}
	targets, err := view.sceneStaleTargets(id)
	if err != nil {
		return false, err
	}
	for _, target := range targets {
		if err := r.observeDecisionTarget(target); err != nil {
			return false, err
		}
	}
	return view.anyStaleApproval(targets)
}

func (v *approvalView) sceneStaleTargets(id string) ([]string, error) {
	targets, err := v.sceneTargets(id)
	if err != nil || !v.tx.hasRecordings || !v.tx.hasDecisions {
		return targets, err
	}
	rows, err := v.tx.Query(`SELECT t.id FROM recording_takes t
		WHERE t.scene_id = ? AND EXISTS(SELECT 1 FROM review_decisions d WHERE d.target = 'take:' || t.id AND d.action = 'approve')
		ORDER BY t.rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var take string
		if err := rows.Scan(&take); err != nil {
			return nil, err
		}
		if ref := TakePrefix + take; !slices.Contains(targets, ref) {
			targets = append(targets, ref)
		}
	}
	return targets, rows.Err()
}

func (v *approvalView) anyStaleApproval(targets []string) (bool, error) {
	for _, target := range targets {
		status, err := v.status(target)
		if err != nil || status.staleApproval {
			return status.staleApproval, err
		}
	}
	return false, nil
}

func choiceGuidance(id, revision string, scenes []string) string {
	return fmt.Sprintf("Producer choice for %s: cue attest decision %s choose --reason TEXT --revision %s",
		strings.Join(scenes, ", "), id, revision)
}
