package project

import (
	"cmp"
	"database/sql"
	"errors"
	"slices"
	"strings"
)

type TargetHistoryEvent struct {
	Kind          string `json:"kind"`
	OriginProject string `json:"origin_project,omitempty"`
	DecisionEvent
	order int64
}

func (r *ChangeRun) TargetHistory(target string, base bool) ([]TargetHistoryEvent, error) {
	if err := r.observeDecisionTarget(target); err != nil {
		return nil, err
	}
	history, err := r.base.tx.targetHistory(r.base.Identity, target)
	if err != nil || base {
		return history, err
	}
	if voice, ok := strings.CutPrefix(target, VoicePrefix); ok {
		if edit := r.voiceGeneration[voice]; edit.Withdrawal.Digest != "" {
			history = append(history, TargetHistoryEvent{Kind: "generation_withdrawal",
				DecisionEvent: DecisionEvent{Target: target, Action: "withdraw", Reason: edit.Reason}})
		}
	}
	for _, decision := range r.decisions {
		if decision.Target == target {
			history = append(history, TargetHistoryEvent{Kind: "decision", DecisionEvent: r.stagedDecisionEvent(decision)})
		}
	}
	return history, nil
}

func (c *catalogTx) targetHistory(identity Identity, target string) ([]TargetHistoryEvent, error) {
	history := []TargetHistoryEvent{}
	kind, id, err := decisionTarget(target)
	if err != nil {
		return nil, err
	}
	native := nativeTargetRevisions(kind)
	if native == "" {
		return nil, sceneProblem(ErrDecisionTarget, target, "choose a voice, script, take, or scene")
	}
	exists, err := c.hasEditorialSchema()
	if err != nil {
		return nil, err
	}
	args := []any{id}
	if exists {
		native += ` UNION SELECT revision FROM editorial_content_changes WHERE target = ?`
		args = append(args, target)
	}
	query := `WITH versions AS (` + native + `)
		SELECT v.revision, r.position FROM versions v JOIN content_revisions r USING (revision) ORDER BY r.position`
	rows, err := c.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		event := TargetHistoryEvent{Kind: "edit", DecisionEvent: DecisionEvent{Target: target, Action: "edit"}}
		if err := rows.Scan(&event.Revision, &event.order); err != nil {
			return nil, err
		}
		event.Version = event.Revision
		if kind == "scene" {
			err := c.QueryRow("SELECT action, reason FROM scene_membership WHERE scene_id = ? AND revision = ?", id, event.Revision).
				Scan(&event.Action, &event.Reason)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		history = append(history, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if kind == "voice" {
		permissions, err := c.generationHistory(id, target)
		if err != nil {
			return nil, err
		}
		history = append(history, permissions...)
	}
	events, err := c.decisionHistory(identity, target)
	if err != nil {
		return nil, err
	}
	for _, event := range events.Decisions {
		entry := TargetHistoryEvent{Kind: "decision", DecisionEvent: event}
		if err := c.QueryRow("SELECT COALESCE((SELECT position FROM content_revisions WHERE revision = ?), 0)", event.Revision).
			Scan(&entry.order); err != nil {
			return nil, err
		}
		history = append(history, entry)
	}
	slices.SortStableFunc(history, func(a, b TargetHistoryEvent) int { return cmp.Compare(a.order, b.order) })
	return history, nil
}

func ScriptDecisionTarget(scene string) string {
	return scriptPrefix + strings.TrimPrefix(scene, ScenePrefix)
}

func (r *ChangeRun) ChangeHistory(id string) ([]TargetHistoryEvent, error) {
	change, err := r.Change(id, false)
	if err != nil {
		return nil, err
	}
	if err := r.observe(decisionReadPrefix + id); err != nil {
		return nil, err
	}
	events, err := r.base.tx.targetDecisions(r.base.Identity, id)
	if err != nil {
		return nil, err
	}
	created := DecisionEvent{Target: id, Version: id, Revision: change.BaseRevision, Action: "preview"}
	history := []TargetHistoryEvent{{Kind: "edit", DecisionEvent: created}}
	for _, event := range events.Decisions {
		history = append(history, TargetHistoryEvent{Kind: "decision", DecisionEvent: event, order: event.Position})
	}
	if change.Receipt != nil {
		applied := DecisionEvent{Target: id, Version: id, Revision: change.Receipt.Revision,
			Action: "apply", Actor: change.Receipt.Actor, Reason: change.Receipt.Reason}
		history = append(history, TargetHistoryEvent{Kind: "edit", DecisionEvent: applied, order: change.appliedAfter})
		slices.SortStableFunc(history, func(a, b TargetHistoryEvent) int { return cmp.Compare(a.order, b.order) })
	}
	return history, nil
}

func nativeTargetRevisions(kind string) string {
	switch kind {
	case "voice":
		return "SELECT revision FROM voices WHERE id = ?"
	case "script", "scene":
		return "SELECT revision FROM scene_documents WHERE scene_id = ?"
	case "take":
		return "SELECT revision FROM recording_takes WHERE id = ?"
	default:
		return ""
	}
}

func (c *catalogTx) generationHistory(voice, target string) ([]TargetHistoryEvent, error) {
	if c == nil || !c.hasVoiceSamples {
		return nil, nil
	}
	details, err := c.hasTable("voice_generation_details")
	if err != nil {
		return nil, err
	}
	scoped, err := c.hasTable("voice_generation_scope")
	if err != nil {
		return nil, err
	}
	permissionReason, originProject := "''", "''"
	from := ` FROM voice_generation_events e JOIN content_revisions r USING (revision)`
	if details {
		permissionReason = "coalesce(d.permission_reason, '')"
		from += " LEFT JOIN voice_generation_details d ON d.event = e.position"
	}
	if scoped {
		originProject = "coalesce(s.origin_project, '')"
		from += " LEFT JOIN voice_generation_scope s ON s.event = e.position"
	}
	query := `SELECT e.revision, r.position, e.withdrawal_reason, ` + permissionReason + ", " + originProject +
		from + " WHERE e.voice_id = ? ORDER BY e.position"
	rows, err := c.Query(query, voice)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []TargetHistoryEvent
	for rows.Next() {
		event := TargetHistoryEvent{Kind: "generation_permission", DecisionEvent: DecisionEvent{Target: target, Action: "permit"}}
		var withdrawal string
		if err := rows.Scan(&event.Revision, &event.order, &withdrawal, &event.Reason, &event.OriginProject); err != nil {
			return nil, err
		}
		event.Version = event.Revision
		if withdrawal != "" {
			event.Kind, event.Action, event.Reason = "generation_withdrawal", "withdraw", withdrawal
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
