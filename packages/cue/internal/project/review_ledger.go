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
	action TEXT NOT NULL CHECK (action IN ('approve', 'revise', 'note', 'choose', 'delegated', 'consultative', 'autonomous')),
	actor TEXT NOT NULL CHECK (actor IN ('agent', 'producer')),
	attribution_source TEXT NOT NULL,
	reason TEXT NOT NULL,
	recorded_at INTEGER NOT NULL,
	revision TEXT NOT NULL,
	scene_revision TEXT REFERENCES content_revisions(revision)
) STRICT;
CREATE INDEX IF NOT EXISTS review_decisions_target ON review_decisions (target, position DESC);
CREATE INDEX IF NOT EXISTS review_decisions_verdict ON review_decisions (target, position DESC) WHERE action <> 'note';
CREATE TABLE IF NOT EXISTS consumed_revision_requests (
	position INTEGER PRIMARY KEY REFERENCES review_decisions(position)
) STRICT;
CREATE TABLE IF NOT EXISTS editorial_content_changes (
	target TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	PRIMARY KEY (target, revision)
) STRICT;`

var (
	ErrDecisionTarget  = errors.New("invalid decision target")
	ErrDecisionReason  = errors.New("a decision requires a nonblank UTF-8 reason")
	ErrDecisionActor   = errors.New("the CLI cannot attribute a decision to this actor")
	ErrDecisionAction  = errors.New("invalid decision action")
	ErrApprovalBlocked = errors.New("the target cannot be approved with its current inputs")
	ErrStaleDecision   = errors.New("the reviewed target or its decisions changed")
	ErrDecisionEdits   = errors.New("the change also edits this decision's target")
)

const (
	ApprovalPending           = "pending"
	ApprovalApproved          = "approved"
	ApprovalRevisionRequested = "revision_requested"
	ApprovalStale             = "stale"
)

type ApprovalStatus struct {
	Target   string   `json:"target"`
	Token    string   `json:"-"`
	Version  string   `json:"version,omitempty"`
	State    string   `json:"state"`
	Blockers []string `json:"blockers"`

	inputs, sceneRevision string
	verdictActor          string
	revisionRequest       int64
	retired               bool
	staleApproval         bool
	takeScript            *recordedScript
}

type DecisionEvent struct {
	Position          int64  `json:"position"`
	Target            string `json:"target"`
	Token             string `json:"-"`
	Version           string `json:"version"`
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
	Deliveries        *[]Delivery          `json:"deliveries,omitempty"`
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

func (c *catalogTx) appendDecision(identity Identity, status ApprovalStatus, action, actor, reason string, now time.Time) (DecisionEvent, error) {
	event := DecisionEvent{
		Target: status.Target, Token: status.Token, Version: status.inputs, Action: action, Actor: actor,
		AttributionSource: "agent", Reason: reason, RecordedAt: now.UnixMilli(),
		Revision: identity.Revision, SceneRevision: status.sceneRevision,
	}
	if actor == "producer" {
		event.AttributionSource = "agent_reported"
	}
	result, err := c.Exec(`INSERT INTO review_decisions
		(target, inputs, token, action, actor, attribution_source, reason, recorded_at, revision, scene_revision)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
		event.Target, event.Version, event.Token, action, actor, event.AttributionSource, reason,
		event.RecordedAt, event.Revision, event.SceneRevision)
	if err != nil {
		return DecisionEvent{}, err
	}
	event.Position, err = result.LastInsertId()
	if err == nil && action == "approve" && status.takeScript != nil {
		err = c.saveTakeScriptAcceptance(event.Position, status.takeScript)
	}
	return event, err
}

func validateDecisionReason(reason string) error {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return ErrDecisionReason
	}
	return nil
}

func validateApproval(status ApprovalStatus, action string) error {
	if action == "approve" && len(status.Blockers) != 0 {
		return sceneProblem(ErrApprovalBlocked, status.Target, strings.Join(status.Blockers, " "))
	}
	return nil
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
	return tx.readDecisionEvents(history)
}

func (tx *catalogTx) targetDecisions(identity Identity, target string) (DecisionHistory, error) {
	return tx.readDecisionEvents(DecisionHistory{Identity: identity, Ref: target, Decisions: []DecisionEvent{}})
}

func (tx *catalogTx) readDecisionEvents(history DecisionHistory) (DecisionHistory, error) {
	if tx == nil || !tx.hasDecisions {
		return history, nil
	}
	target := history.Ref
	query := `SELECT position, target, token, action, actor, attribution_source, reason, recorded_at,
		revision, COALESCE(scene_revision, ''), inputs FROM review_decisions`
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
			&event.AttributionSource, &event.Reason, &event.RecordedAt, &event.Revision, &event.SceneRevision, &event.Version); err != nil {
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

func (c *catalogTx) applyDecisions(projectID string, status *ApprovalStatus, producerOnly bool) error {
	var position, verdictPosition, producerRequest int64
	var action, coveredInputs, approvalInputs string
	if c != nil && c.hasDecisions {
		err := c.QueryRow(`SELECT latest.position, COALESCE(verdict.action, ''), COALESCE(verdict.inputs, ''), COALESCE(verdict.actor, ''),
			COALESCE(verdict.position, 0), COALESCE(producer.position, 0),
			COALESCE((SELECT inputs FROM review_decisions WHERE target = latest.target AND action = 'approve' ORDER BY position DESC LIMIT 1), '')
			FROM review_decisions AS latest
			LEFT JOIN review_decisions AS verdict ON verdict.position = (
				SELECT position FROM review_decisions WHERE target = latest.target AND action IN ('approve', 'revise')
				AND (? = 0 OR action <> 'approve' OR actor = 'producer') ORDER BY position DESC LIMIT 1
			) LEFT JOIN review_decisions AS producer ON producer.position = (
				SELECT position FROM review_decisions WHERE target = latest.target AND actor = 'producer' AND action = 'revise'
				ORDER BY position DESC LIMIT 1
			) AND producer.inputs = ? AND NOT EXISTS (
				SELECT 1 FROM review_decisions WHERE target = producer.target AND actor = 'producer' AND action = 'approve'
				AND inputs = producer.inputs AND position > producer.position
			)
			WHERE latest.target = ? ORDER BY latest.position DESC LIMIT 1`, producerOnly, status.inputs, status.Target).
			Scan(&position, &action, &coveredInputs, &status.verdictActor, &verdictPosition, &producerRequest, &approvalInputs)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	status.Version = status.inputs
	status.staleApproval = approvalInputs != "" && approvalInputs != status.inputs
	status.Token = fingerprint(projectID, status.Target, status.inputs, strconv.FormatInt(position, 10))
	switch {
	case producerRequest != 0:
		status.State = ApprovalRevisionRequested
		status.verdictActor = "producer"
		status.revisionRequest = producerRequest
	case action == "":
		status.State = ApprovalPending
	case coveredInputs != status.inputs:
		status.State = ApprovalStale
	case action == "revise":
		status.State = ApprovalRevisionRequested
		status.revisionRequest = verdictPosition
	default:
		status.State = ApprovalApproved
	}
	return nil
}

func (v *approvalView) firstRevisionRequest() (string, error) {
	if v.tx == nil || !v.tx.hasDecisions {
		return "", nil
	}
	rows, err := v.tx.Query(`SELECT d.target, d.position FROM review_decisions AS d WHERE d.action = 'revise' AND (
		d.position = (SELECT position FROM review_decisions WHERE target = d.target AND action <> 'note' ORDER BY position DESC LIMIT 1)
		OR (d.actor = 'producer' AND d.position = (
			SELECT position FROM review_decisions WHERE target = d.target AND actor = 'producer' AND action = 'revise'
			ORDER BY position DESC LIMIT 1
		))
	) ORDER BY d.position`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var target string
		var position int64
		if err := rows.Scan(&target, &position); err != nil {
			return "", err
		}
		kind, id, err := decisionTarget(target)
		if err != nil || kind == "delivery" {
			continue
		}
		if kind == "take" {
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
		if status.revisionRequest == position && !status.retired {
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
	err := tx.applyDecisions(tx.projectID, &status, true)
	return status, err
}
