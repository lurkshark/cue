package project

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

const policyTarget = "policy"

func (v *Inspection) EditorialPolicy() (EditorialPolicy, error) {
	interview, err := v.tx.interview()
	return interview.Policy(), err
}

func (p *Project) AttestDecision(target, verdict, reason, reviewed string, now time.Time) (Identity, DecisionEvent, error) {
	if err := validateDecisionReason(reason); err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	if tx == nil {
		return Identity{}, DecisionEvent{}, ErrMissingCatalog
	}
	defer tx.close()
	if err := tx.ensureEditorialSchema(); err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	if strings.HasPrefix(target, IssuePrefix) {
		event, err := p.attestScriptIssue(tx, identity, target, verdict, reason, reviewed, now)
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
		return identity, event, tx.Commit()
	}
	status := ApprovalStatus{Target: target}
	switch {
	case target == policyTarget:
		switch verdict {
		case delegated, "consultative", "autonomous":
			status.inputs = verdict
		default:
			err = ErrDecisionAction
		}
	case strings.HasPrefix(target, DeliveryPrefix):
		switch verdict {
		case "approve", "revise":
			status, err = p.currentApproval(tx, target)
		default:
			err = ErrDecisionAction
		}
	case strings.HasPrefix(target, "change_"):
		var change ChangeDetails
		change, err = tx.changeDetails(target, now.UnixMilli())
		if err == nil {
			switch verdict {
			case "choose", "approve", "revise", "note":
			default:
				err = ErrDecisionAction
			}
			status.inputs = target
			if verdict == "choose" || verdict == "approve" {
				if change.State != "pending" && change.State != "applied" {
					status.Blockers = []string{"Choose a pending saved change."}
					if verdict == "choose" {
						err = sceneProblem(ErrApprovalBlocked, target, status.Blockers[0])
					}
				}
			}
		}
	default:
		switch verdict {
		case "approve", "revise", "note":
			status, err = p.currentApproval(tx, target)
		default:
			err = ErrDecisionAction
		}
	}
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	if reviewed != "" {
		if err := tx.checkReviewedDecision(p.initial.Revision, reviewed, target); err != nil {
			return Identity{}, DecisionEvent{}, err
		}
	}
	if err := validateApproval(status, verdict); err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	if target == policyTarget {
		old, err := tx.interview()
		if err != nil {
			return Identity{}, DecisionEvent{}, err
		}
		if old.Policy().Policy != verdict {
			if err := tx.reopenSelectedIssues(); err != nil {
				return Identity{}, DecisionEvent{}, err
			}
			if verdict == "consultative" {
				if err := tx.endOrderGrants(); err != nil {
					return Identity{}, DecisionEvent{}, err
				}
			}
		}
	}
	event, err := tx.appendDecision(identity, status, verdict, "producer", reason, now)
	if err != nil {
		return Identity{}, DecisionEvent{}, err
	}
	return identity, event, tx.Commit()
}

func (p *Project) currentApproval(tx *catalogTx, target string) (ApprovalStatus, error) {
	if strings.HasPrefix(target, DeliveryPrefix) {
		saved, err := tx.deliveryRender(target)
		if err != nil {
			return ApprovalStatus{}, err
		}
		return tx.deliveryApproval(saved.delivery(tx.projectID), p.verifyProgramMaster(saved))
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return ApprovalStatus{}, err
	}
	return view.status(target)
}

// The reviewed content revision is a lower bound for independent decisions.
// A decision recorded against that revision can invalidate a second report
// against the same revision, without changing the project's content.
func (c *catalogTx) checkReviewedDecision(initial, reviewed, target string) error {
	var position int64
	if reviewed != initial {
		err := c.QueryRow("SELECT position FROM content_revisions WHERE revision = ?", reviewed).Scan(&position)
		if errors.Is(err, sql.ErrNoRows) {
			return sceneProblem(ErrStaleDecision, target, "the reviewed project revision is unknown")
		}
		if err != nil {
			return err
		}
	}
	query := `SELECT 1 FROM editorial_content_changes e JOIN content_revisions r USING (revision)
		WHERE e.target = ? AND r.position > ?
		UNION ALL
		SELECT 1 FROM review_decisions d LEFT JOIN content_revisions r USING (revision)
		WHERE d.target = ? AND COALESCE(r.position, 0) >= ?`
	args := []any{target, position, target, position}
	if kind, id, err := decisionTarget(target); err == nil {
		if native := nativeTargetRevisions(kind); native != "" {
			query += ` UNION ALL SELECT 1 FROM (` + native + `) v
				JOIN content_revisions r USING (revision) WHERE r.position > ?`
			args = append(args, id, position)
		}
	}
	if strings.HasPrefix(target, IssuePrefix) {
		exists, err := c.hasTable("script_issue_revisions")
		if err != nil {
			return err
		}
		if exists {
			query += " UNION ALL SELECT 1 FROM script_issue_revisions i LEFT JOIN content_revisions r USING (revision) WHERE i.target = ? AND COALESCE(r.position, 0) >= ?"
			args = append(args, target, position)
		}
	}
	var changed bool
	err := c.QueryRow("SELECT EXISTS("+query+")", args...).Scan(&changed)
	if err == nil && changed {
		return sceneProblem(ErrStaleDecision, target, "review the current version and its decisions")
	}
	return err
}

func (c *catalogTx) decisionPosition(target string, includeNotes bool) (int64, error) {
	var position int64
	if c == nil || !c.hasDecisions {
		return position, nil
	}
	err := c.QueryRow(`SELECT COALESCE(max(position), 0) FROM review_decisions
		WHERE (? = '' OR target = ?) AND (? OR action <> 'note')`, target, target, includeNotes).Scan(&position)
	return position, err
}

func (c *catalogTx) hasEditorialSchema() (bool, error) {
	if c == nil || !c.hasDecisions {
		return false, nil
	}
	var exists bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'editorial_content_changes')`).Scan(&exists)
	return exists, err
}

func (c *catalogTx) ensureEditorialSchema() error {
	exists, err := c.hasEditorialSchema()
	if err != nil || exists {
		return err
	}
	if c.hasDecisions {
		if _, err := c.Exec("ALTER TABLE review_decisions RENAME TO legacy_review_decisions"); err != nil {
			return err
		}
	}
	if _, err := c.Exec(decisionSchema); err != nil {
		return err
	}
	if c.hasDecisions {
		if _, err := c.Exec(`INSERT INTO review_decisions SELECT * FROM legacy_review_decisions;
			DROP TABLE legacy_review_decisions;` + decisionSchema); err != nil {
			return err
		}
	}
	c.hasDecisions = true
	return nil
}

func (c *catalogTx) decisionReadVersion(target string) (string, error) {
	verdict, err := c.decisionPosition(target, false)
	if err != nil {
		return "", err
	}
	version := strconv.FormatInt(verdict, 10)
	if target == "" || target == policyTarget {
		return version, nil
	}
	exists, err := c.hasEditorialSchema()
	if err != nil || !exists {
		return version + ":0", err
	}
	var content int64
	err = c.QueryRow(`SELECT COALESCE(max(r.position), 0)
		FROM editorial_content_changes e JOIN content_revisions r USING (revision) WHERE e.target = ?`, target).Scan(&content)
	return version + ":" + strconv.FormatInt(content, 10), err
}
