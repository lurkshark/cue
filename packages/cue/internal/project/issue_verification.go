package project

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const issueOutcomeSchema = `
CREATE TABLE issue_outcome_events (
	version TEXT PRIMARY KEY NOT NULL,
	based_on TEXT NOT NULL UNIQUE,
	verification TEXT,
	superseded_by TEXT UNIQUE REFERENCES review_issues(id),
	CHECK ((verification IS NULL) <> (superseded_by IS NULL))
) STRICT`

var (
	ErrIssueSupersession    = errors.New("issue cannot be superseded")
	ErrVerificationRemedy   = errors.New("verification requires a selected remedy")
	ErrVerificationEvidence = errors.New("verification requires nonblank UTF-8 evidence")
	ErrVerificationOutcome  = errors.New("invalid verification outcome")
	ErrVerificationResult   = errors.New("the reference does not identify the applicable remedy result")
)

type IssueVerification struct {
	Ref         string `json:"ref"`
	AudioSHA256 string `json:"audio_sha256"`
	Stage       string `json:"stage"`
	StartMS     int64  `json:"start_ms"`
	EndMS       int64  `json:"end_ms"`
	Actor       string `json:"actor"`
	Outcome     string `json:"outcome"`
	Evidence    string `json:"evidence,omitempty"`
}

type IssueOutcome struct {
	ID           string            `json:"id"`
	Verification IssueVerification `json:"verification"`
}

type IssueEvent struct {
	Action       string             `json:"action"`
	Resolution   *IssueResolution   `json:"resolution,omitempty"`
	Verification *IssueVerification `json:"verification,omitempty"`
	SupersededBy string             `json:"superseded_by,omitempty"`
}

func (issue Issue) checkVersion(version string) error {
	if version != issue.IssueVersion {
		return sceneProblem(ErrIssueVersion, IssuePrefix+issue.ID, "current issue version is "+issue.IssueVersion)
	}
	return nil
}

func (p *Project) VerifyIssue(id, version string, check IssueVerification) (Identity, string, IssueVerification, error) {
	target := IssuePrefix + id
	if check.Outcome != "pass" && check.Outcome != "fail" {
		return Identity{}, "", IssueVerification{}, sceneProblem(ErrVerificationOutcome, target, "choose pass or fail")
	}
	if !issueText(check.Evidence) || !utf8.ValidString(check.Evidence) {
		return Identity{}, "", IssueVerification{}, sceneProblem(ErrVerificationEvidence, target, "describe what you heard")
	}

	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	issue, err := tx.requireIssue(id)
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	if err := issue.checkVersion(version); err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	if issue.retired {
		return Identity{}, "", IssueVerification{}, sceneProblem(ErrSceneRetired, issue.Scene, "restore the scene before verifying a remedy")
	}
	if issue.Verification != nil {
		return Identity{}, "", IssueVerification{}, sceneProblem(ErrIssueClosed, target, "use a new report to supersede this outcome")
	}
	if issue.Resolution == nil {
		return Identity{}, "", IssueVerification{}, sceneProblem(ErrVerificationRemedy, target, "record a remedy before checking its result")
	}
	if err := p.verifyRemedyResult(tx, issue, &check); err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	check.Actor = "agent"
	newVersion, err := tx.saveIssueOutcome(issue, &check, "")
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	return identity, newVersion, check, tx.Commit()
}

func (p *Project) verifyRemedyResult(tx *catalogTx, issue Issue, check *IssueVerification) error {
	switch issue.Resolution.Action {
	case "accept":
		if check.Ref != issue.Ref {
			return sceneProblem(ErrVerificationResult, check.Ref, "acceptance rechecks "+issue.Ref)
		}
		input := issue.issueInput
		input.StartMS, input.EndMS = check.StartMS, check.EndMS
		if err := p.verifyIssueEvidence(tx, issue.Scene, input); err != nil {
			return err
		}
		check.AudioSHA256, check.Stage = issue.AudioSHA256, issue.Stage
		return nil
	case "edit":
		edit, window, err := tx.currentIssueRepair(issue)
		if err != nil {
			return err
		}
		if edit == nil || check.Ref != edit.Ref {
			detail := "editing requires a committed repair for this issue"
			if edit != nil {
				detail = "recheck the current committed repair " + edit.Ref
			}
			return sceneProblem(ErrVerificationResult, check.Ref, detail)
		}
		if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
			return err
		}
		input := issue.issueInput
		input.Ref, input.AudioSHA256, input.Stage = edit.Ref, edit.Digest, EditReviewStage
		input.StartMS, input.EndMS = check.StartMS, check.EndMS
		if err := p.verifyIssueEvidence(tx, issue.Scene, input); err != nil {
			return err
		}
		start, end := sourceInterval(edit.Probe(), check.StartMS, check.EndMS)
		if start > window.StartFrame || end < window.EndFrame {
			return sceneProblem(ErrIssueRange, check.Ref, "include the repaired passage in the recheck interval")
		}
		check.AudioSHA256, check.Stage = edit.Digest, EditReviewStage
		return nil
	case "regenerate":
		return sceneProblem(ErrVerificationResult, check.Ref, "regeneration requires a new recording committed as the replacement for this issue")
	default:
		return sceneProblem(ErrVerificationResult, check.Ref, "use the result of the selected remedy")
	}
}

func (c *catalogTx) saveIssueOutcome(issue Issue, check *IssueVerification, successor string) (string, error) {
	if !c.hasIssueOutcomeEvents {
		if _, err := c.Exec(issueOutcomeSchema); err != nil {
			return "", err
		}
		c.hasIssueOutcomeEvents = true
	}
	var verification any
	if check != nil {
		body, err := json.Marshal(check)
		if err != nil {
			return "", err
		}
		verification = string(body)
	}
	version := "issue_" + rand.Text()
	if _, err := c.Exec(`INSERT INTO issue_outcome_events (version, based_on, verification, superseded_by)
		VALUES (?, ?, ?, NULLIF(?, ''))`, version, issue.IssueVersion, verification, successor); err != nil {
		return "", err
	}
	_, err := c.Exec(`UPDATE review_issues SET version = ? WHERE id = ?`, version, issue.ID)
	return version, err
}

func (p *Project) IssueHistory(id string) (Identity, []IssueEvent, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	issue, err := tx.requireIssue(id)
	if err != nil {
		return Identity{}, nil, err
	}
	identity, err := tx.identity(p.initial)
	return identity, issue.history, err
}

func (c *catalogTx) readIssueEvents(issue *Issue) error {
	issue.history = []IssueEvent{{Action: "file"}}
	if !c.hasIssueResolutions {
		return nil
	}
	const resolutionFields = `SELECT r.version, r.action, r.actor, r.attribution_source, r.reason, r.based_on, r.audio_sha256, r.policy, `
	query := resolutionFields + `'', '' FROM issue_resolutions AS r`
	if c.hasIssueOutcomeEvents {
		// Each check follows its exact choice. A successor can only follow a
		// passing check, so the original decision order also orders the events.
		query = resolutionFields + `COALESCE(v.verification, ''), COALESCE(s.superseded_by, '')
			FROM issue_resolutions AS r
			LEFT JOIN issue_outcome_events AS v ON v.based_on = r.version
			LEFT JOIN issue_outcome_events AS s ON s.based_on = v.version`
	}
	rows, err := c.Query(query+` WHERE r.issue_id = ? ORDER BY r.position`, issue.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var version, verification, successor string
		var choice IssueResolution
		if err := rows.Scan(&version, &choice.Action, &choice.Actor, &choice.AttributionSource,
			&choice.Reason, &choice.BasedOn, &choice.AudioSHA256, &choice.Policy, &verification, &successor); err != nil {
			return err
		}
		issue.history = append(issue.history, IssueEvent{Action: "decide", Resolution: &choice})
		current := version == issue.IssueVersion && choice.AudioSHA256 == issue.AudioSHA256
		if verification != "" {
			var check IssueVerification
			if err := json.Unmarshal([]byte(verification), &check); err != nil {
				return err
			}
			issue.history = append(issue.history, IssueEvent{Action: "verify", Verification: &check})
			if check.Outcome == "pass" {
				issue.Verification = &check
				current = true
			}
		}
		if successor != "" {
			issue.SupersededBy = successor
			issue.history = append(issue.history, IssueEvent{Action: "supersede", SupersededBy: successor})
		}
		if current {
			issue.Resolution = &choice
		} else {
			issue.PriorResolutions = append(issue.PriorResolutions, choice)
		}
	}
	return rows.Err()
}
