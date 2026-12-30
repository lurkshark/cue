package project

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const decisionSchema = `
CREATE TABLE IF NOT EXISTS review_decisions (
	position INTEGER PRIMARY KEY,
	target TEXT NOT NULL,
	inputs TEXT NOT NULL,
	token TEXT NOT NULL,
	action TEXT NOT NULL CHECK (action IN ('approve', 'revise', 'note')),
	actor TEXT NOT NULL CHECK (actor IN ('agent', 'producer')),
	attribution_source TEXT NOT NULL,
	reason TEXT NOT NULL,
	recorded_at INTEGER NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	scene_revision TEXT REFERENCES content_revisions(revision)
) STRICT;
CREATE INDEX IF NOT EXISTS review_decisions_target ON review_decisions (target, position DESC);
CREATE INDEX IF NOT EXISTS review_decisions_verdict ON review_decisions (target, position DESC) WHERE action <> 'note';`

var (
	ErrDecisionTarget  = errors.New("invalid decision target")
	ErrDecisionToken   = errors.New("the decision token is stale")
	ErrDecisionReason  = errors.New("a decision requires a nonblank UTF-8 reason")
	ErrDecisionActor   = errors.New("the CLI cannot attribute a decision to this actor")
	ErrDecisionAction  = errors.New("invalid decision action")
	ErrApprovalBlocked = errors.New("the target cannot be approved with its current inputs")
)

const (
	ApprovalPending           = "pending"
	ApprovalApproved          = "approved"
	ApprovalRevisionRequested = "revision_requested"
	ApprovalStale             = "stale"
)

type ApprovalStatus struct {
	Target   string   `json:"target"`
	Token    string   `json:"token"`
	State    string   `json:"state"`
	Blockers []string `json:"blockers"`

	inputs, sceneRevision string
	verdictActor          string
	retired               bool
}

type DecisionEvent struct {
	Position          int64  `json:"position"`
	Target            string `json:"target"`
	Token             string `json:"token"`
	Action            string `json:"action"`
	Actor             string `json:"actor"`
	AttributionSource string `json:"attribution_source"`
	Reason            string `json:"reason"`
	RecordedAt        int64  `json:"recorded_at"`
	Revision          string `json:"revision"`
	SceneRevision     string `json:"scene_revision,omitempty"`
	InputRevision     string `json:"input_revision,omitempty"`
	Digest            string `json:"digest,omitempty"`
}

type DecisionHistory struct {
	Identity
	Ref               string               `json:"ref,omitempty"`
	Decisions         []DecisionEvent      `json:"decisions"`
	Observations      *[]ReviewObservation `json:"observations,omitempty"`
	Receipts          *[]RecordingReceipt  `json:"receipts,omitempty"`
	RecordingSwitches []RecordingSwitch    `json:"recording_switches,omitempty"`
	Deliveries        *[]DeliveryRef       `json:"deliveries,omitempty"`
	Approval          *ApprovalStatus      `json:"approval,omitempty"`
}

func decisionTarget(ref string) (kind, id string, err error) {
	kind, id, _ = strings.Cut(ref, ":")
	switch kind {
	case "script", "voice", "scene":
		if catalogID.MatchString(id) {
			return kind, id, nil
		}
	case "delivery":
		if validMediaDigest(id) {
			return kind, id, nil
		}
	case "take":
		if validTakeID(id) {
			return kind, id, nil
		}
	}
	return "", "", sceneProblem(ErrDecisionTarget, ref, "use script:ID, voice:ID, take:ID, scene:ID, or delivery:ID")
}

func (p *Project) Decide(target, token, action, actor, reason string, now func() time.Time) (Identity, DecisionEvent, error) {
	event := DecisionEvent{Target: target, Token: token, Action: action, Actor: actor, Reason: reason}
	switch actor {
	case "agent":
		event.AttributionSource = "agent"
	case "producer":
		event.AttributionSource = "agent_reported"
	default:
		return Identity{}, DecisionEvent{}, ErrDecisionActor
	}
	if strings.HasPrefix(target, DeliveryPrefix) && actor != "producer" {
		return Identity{}, DecisionEvent{}, sceneProblem(ErrDecisionActor, target, "report the producer's choice with --actor producer")
	}
	switch action {
	case "approve", "revise", "note":
	default:
		return Identity{}, DecisionEvent{}, ErrDecisionAction
	}
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, DecisionEvent{}, ErrDecisionReason
	}

	// The immediate transaction serializes token validation and appending an event.
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	var status ApprovalStatus
	if strings.HasPrefix(target, DeliveryPrefix) {
		saved, err := tx.deliveryRender(target)
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
		event.InputRevision, event.Digest = saved.Manifest.InputRevision, saved.Digest
		status, err = tx.deliveryApproval(saved.delivery(identity.Project), p.verifyProgramMaster(saved))
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
	} else {
		view, err := p.approvalView(tx)
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
		status, err = view.status(target)
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
	}
	if token != status.Token {
		return Identity{}, DecisionEvent{}, ErrDecisionToken
	}
	if action == "approve" && len(status.Blockers) != 0 {
		return Identity{}, DecisionEvent{}, sceneProblem(ErrApprovalBlocked, target, strings.Join(status.Blockers, " "))
	}
	if !tx.hasDecisions {
		if _, err := tx.Exec(decisionSchema); err != nil {
			return Identity{}, DecisionEvent{}, err
		}
	}
	event.Revision, event.SceneRevision = identity.Revision, status.sceneRevision
	event.RecordedAt = now().UnixMilli()
	result, err := tx.Exec(`INSERT INTO review_decisions
		(target, inputs, token, action, actor, attribution_source, reason, recorded_at, revision, scene_revision)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
		target, status.inputs, token, action, actor, event.AttributionSource, reason,
		event.RecordedAt, event.Revision, event.SceneRevision)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	event.Position, err = result.LastInsertId()
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	return identity, event, tx.Commit()
}

func (p *Project) DecisionHistory(target string) (DecisionHistory, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return DecisionHistory{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return DecisionHistory{}, err
	}
	history, err := tx.decisionHistory(identity, target)
	if err != nil || !strings.HasPrefix(target, DeliveryPrefix) {
		return history, err
	}
	saved, err := tx.deliveryRender(target)
	if err != nil {
		return history, err
	}
	status, err := tx.deliveryApproval(saved.delivery(identity.Project), p.verifyProgramMaster(saved))
	history.Approval = &status
	return history, err
}

func (tx *catalogTx) decisionHistory(identity Identity, target string) (DecisionHistory, error) {
	history := DecisionHistory{Identity: identity, Ref: target, Decisions: []DecisionEvent{}}
	if target == "" {
		deliveries, err := tx.deliveryHistory()
		if err != nil {
			return history, err
		}
		history.Deliveries = &deliveries
	} else {
		observations, err := tx.decisionTargetHistory(target)
		if err != nil {
			return history, err
		}
		history.Observations = observations
		if takeID, ok := strings.CutPrefix(target, TakePrefix); ok {
			receipts, err := tx.recordingReceiptHistory(takeID)
			if err != nil {
				return history, err
			}
			history.Receipts = &receipts
		}
		if strings.HasPrefix(target, ScenePrefix) {
			history.RecordingSwitches, err = tx.recordingSwitchHistory(target)
			if err != nil {
				return history, err
			}
		}
	}
	if tx == nil || !tx.hasDecisions {
		return history, nil
	}
	query := `SELECT position, target, token, action, actor, attribution_source, reason, recorded_at,
		revision, COALESCE(scene_revision, '') FROM review_decisions`
	var args []any
	if target != "" {
		query += " WHERE target = ?"
		args = append(args, target)
	}
	rows, err := tx.Query(query+" ORDER BY position", args...)
	if err != nil {
		return history, err
	}
	defer rows.Close()
	for rows.Next() {
		var event DecisionEvent
		if err := rows.Scan(&event.Position, &event.Target, &event.Token, &event.Action, &event.Actor,
			&event.AttributionSource, &event.Reason, &event.RecordedAt, &event.Revision, &event.SceneRevision); err != nil {
			return history, err
		}
		history.Decisions = append(history.Decisions, event)
	}
	if err := rows.Err(); err != nil {
		return history, err
	}
	deliveries := make(map[string]savedProgramRender)
	for i, event := range history.Decisions {
		if !strings.HasPrefix(event.Target, DeliveryPrefix) {
			continue
		}
		saved, ok := deliveries[event.Target]
		if !ok {
			saved, err = tx.deliveryRender(event.Target)
			if err != nil {
				return history, err
			}
			deliveries[event.Target] = saved
		}
		history.Decisions[i].InputRevision, history.Decisions[i].Digest = saved.Manifest.InputRevision, saved.Digest
	}
	return history, nil
}

func (c *catalogTx) decisionTargetHistory(target string) (*[]ReviewObservation, error) {
	if strings.HasPrefix(target, EditPrefix) || strings.HasPrefix(target, PlacementMixPrefix) ||
		strings.HasPrefix(target, MixArtifactPrefix) || strings.HasPrefix(target, DeliveryPrefix) {
		source, err := c.reviewSource(target)
		if err != nil {
			return nil, err
		}
		observations, err := c.reviewHistory(source)
		return &observations, err
	}
	kind, id, err := decisionTarget(target)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "script", "scene":
		_, err = c.scene(id)
	case "voice":
		_, err = c.requireVoice(id)
	case "take":
		source, err := c.reviewSource(target)
		if err != nil {
			return nil, err
		}
		observations, err := c.reviewHistory(source)
		return &observations, err
	}
	return nil, err
}

func (c *catalogTx) applyDecisions(projectID string, status *ApprovalStatus) error {
	var position int64
	var action, coveredInputs string
	if c != nil && c.hasDecisions {
		err := c.QueryRow(`SELECT latest.position, COALESCE(verdict.action, ''), COALESCE(verdict.inputs, ''), COALESCE(verdict.actor, '')
			FROM review_decisions AS latest LEFT JOIN review_decisions AS verdict ON verdict.position = (
				SELECT position FROM review_decisions WHERE target = ? AND action <> 'note' ORDER BY position DESC LIMIT 1
			) WHERE latest.target = ? ORDER BY latest.position DESC LIMIT 1`, status.Target, status.Target).
			Scan(&position, &action, &coveredInputs, &status.verdictActor)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	status.Token = fingerprint(projectID, status.Target, status.inputs, strconv.FormatInt(position, 10))
	switch {
	case action == "":
		status.State = ApprovalPending
	case coveredInputs != status.inputs || action == "approve" && len(status.Blockers) != 0:
		status.State = ApprovalStale
	case action == "revise":
		status.State = ApprovalRevisionRequested
	default:
		status.State = ApprovalApproved
	}
	return nil
}

func (v *approvalView) firstRevisionRequest() (string, error) {
	if v.tx == nil || !v.tx.hasDecisions {
		return "", nil
	}
	rows, err := v.tx.Query(`SELECT d.target FROM review_decisions AS d WHERE d.action = 'revise' AND d.position = (
		SELECT position FROM review_decisions WHERE target = d.target AND action <> 'note' ORDER BY position DESC LIMIT 1
	) ORDER BY d.position`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var target string
		if err := rows.Scan(&target); err != nil {
			return "", err
		}
		if strings.HasPrefix(target, DeliveryPrefix) {
			continue
		}
		if id, isTake := strings.CutPrefix(target, TakePrefix); isTake {
			take, err := v.tx.take(id)
			if err != nil {
				return "", err
			}
			scene := strings.TrimPrefix(take.Scene, ScenePrefix)
			if v.selections[scene][take.Job] != id {
				continue
			}
		}
		status, err := v.status(target)
		if err != nil {
			return "", err
		}
		if status.State == ApprovalRevisionRequested && !status.retired {
			return target, nil
		}
	}
	return "", rows.Err()
}

// Delivery identity is immutable. Unlike component approvals it has no
// upstream verdicts, and it can be reopened after a newer master is saved.
func (tx *catalogTx) deliveryApproval(delivery Delivery, mediaErr error) (ApprovalStatus, error) {
	status := ApprovalStatus{
		Target: delivery.Ref, Blockers: []string{},
		inputs: fingerprint(delivery.Manifest.InputRevision, delivery.Digest),
	}
	if mediaErr != nil {
		status.Blockers = append(status.Blockers, "Restore the exact retained master before approving this delivery.")
	}
	err := tx.applyDecisions(tx.projectID, &status)
	return status, err
}
