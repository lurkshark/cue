package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const issueOutcomeSchema = `
CREATE TABLE IF NOT EXISTS issue_outcome_events (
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
	if err := validateIssueVerification(id, check); err != nil {
		return Identity{}, "", IssueVerification{}, err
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
	check, err = p.prepareIssueVerification(tx, issue, version, check)
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	newVersion := newIssueVersion()
	if err := tx.saveIssueOutcome(issue, newVersion, &check, ""); err != nil {
		return Identity{}, "", IssueVerification{}, err
	}
	return identity, newVersion, check, tx.Commit()
}

func validateIssueVerification(id string, check IssueVerification) error {
	target := IssuePrefix + id
	if check.Outcome != "pass" && check.Outcome != "fail" {
		return sceneProblem(ErrVerificationOutcome, target, "choose pass or fail")
	}
	if !issueText(check.Evidence) || !utf8.ValidString(check.Evidence) {
		return sceneProblem(ErrVerificationEvidence, target, "describe what you heard")
	}
	return nil
}

func (p *Project) prepareIssueVerification(tx *catalogTx, issue Issue, version string, check IssueVerification) (IssueVerification, error) {
	target := IssuePrefix + issue.ID
	if err := issue.checkVersion(version); err != nil {
		return IssueVerification{}, err
	}
	if issue.retired && !issue.programRecheck() {
		return IssueVerification{}, sceneProblem(ErrSceneRetired, issue.Scene, "restore the scene before verifying a remedy")
	}
	if issue.Verification != nil {
		return IssueVerification{}, sceneProblem(ErrIssueClosed, target, "use a new report to supersede this outcome")
	}
	if issue.Resolution == nil {
		return IssueVerification{}, sceneProblem(ErrVerificationRemedy, target, "record a remedy before checking its result")
	}
	verify := p.verifyRemedyResult
	if issue.ScriptEvidence != nil {
		verify = p.verifyScriptIssueResult
	}
	if err := verify(tx, issue, &check); err != nil {
		return IssueVerification{}, err
	}
	check.Actor = "agent"
	return check, nil
}

func (p *Project) verifyRemedyResult(tx *catalogTx, issue Issue, check *IssueVerification) error {
	switch issue.Resolution.Action {
	case "accept":
		if check.Ref != issue.Ref {
			return sceneProblem(ErrVerificationResult, check.Ref, "acceptance rechecks "+issue.Ref)
		}
		task, err := tx.regenerationForVersion(issue.Resolution.BasedOn)
		if err != nil {
			return err
		}
		if task != nil {
			if err := tx.requireSelectedPerformance(issue.Scene, task.PriorTake); err != nil {
				return err
			}
		}
		input := issue.issueInput
		input.StartMS, input.EndMS = check.StartMS, check.EndMS
		if err := p.verifyIssueEvidence(tx, issue.Scene, input); err != nil {
			return err
		}
		check.AudioSHA256, check.Stage = issue.AudioSHA256, issue.Stage
		return nil
	case "edit":
		result, window, err := tx.currentRepairSource(issue)
		if err != nil {
			return err
		}
		if result.Ref == "" || check.Ref != result.Ref {
			detail := "editing requires a committed repair for this issue"
			if result.Ref != "" {
				detail = "recheck the current committed repair " + result.Ref
			}
			return sceneProblem(ErrVerificationResult, check.Ref, detail)
		}
		if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
			return err
		}
		if result.Stage == ProgramReviewStage {
			if err := p.verifyCurrentProgramRepair(tx, result.Ref); err != nil {
				return sceneProblem(ErrVerificationResult, check.Ref, "audition the current committed program repair: "+err.Error())
			}
			if _, _, valid := result.WindowAtMS(check.StartMS, check.EndMS); !valid {
				return sceneProblem(ErrIssueRange, check.Ref, "choose an interval within the committed program clock")
			}
			if err := p.verifyReviewSource(result); err != nil {
				return sceneProblem(ErrReviewSource, check.Ref, err.Error())
			}
		} else {
			input := issue.issueInput
			input.Ref, input.AudioSHA256, input.Stage = result.Ref, result.Digest, result.Stage
			input.StartMS, input.EndMS = check.StartMS, check.EndMS
			if err := p.verifyIssueEvidence(tx, issue.Scene, input); err != nil {
				return err
			}
		}
		start, end := sourceInterval(result.ProbeResult, check.StartMS, check.EndMS)
		if start > window.StartFrame || end < window.EndFrame {
			return sceneProblem(ErrIssueRange, check.Ref, "include the repaired passage in the recheck interval")
		}
		check.AudioSHA256, check.Stage = result.Digest, result.Stage
		return nil
	case "regenerate":
		return p.verifyRegeneration(tx, issue, check)
	default:
		return sceneProblem(ErrVerificationResult, check.Ref, "use the result of the selected remedy")
	}
}

func (c *catalogTx) saveIssueOutcome(issue Issue, version string, check *IssueVerification, successor string) error {
	if !c.hasIssueOutcomeEvents {
		if _, err := c.Exec(issueOutcomeSchema); err != nil {
			return err
		}
		c.hasIssueOutcomeEvents = true
	}
	var verification any
	if check != nil {
		body, err := json.Marshal(check)
		if err != nil {
			return err
		}
		verification = string(body)
	}
	if _, err := c.Exec(`INSERT INTO issue_outcome_events (version, based_on, verification, superseded_by)
		VALUES (?, ?, ?, NULLIF(?, ''))`, version, issue.IssueVersion, verification, successor); err != nil {
		return err
	}
	_, err := c.Exec(`UPDATE review_issues SET version = ? WHERE id = ?`, version, issue.ID)
	return err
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
	rows, err := c.Query(`SELECT version, action, actor, attribution_source, reason, based_on, audio_sha256, policy
		FROM issue_resolutions WHERE issue_id = ? ORDER BY position`, issue.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var version string
		var choice IssueResolution
		if err := rows.Scan(&version, &choice.Action, &choice.Actor, &choice.AttributionSource,
			&choice.Reason, &choice.BasedOn, &choice.AudioSHA256, &choice.Policy); err != nil {
			return err
		}
		issue.history = append(issue.history, IssueEvent{Action: "decide", Resolution: &choice})
		current, err := c.readIssueOutcomes(issue, version)
		if err != nil {
			return err
		}
		if current && choice.AudioSHA256 == issue.AudioSHA256 {
			issue.Resolution = &choice
			issue.resolutionVersion = version
		} else {
			issue.PriorResolutions = append(issue.PriorResolutions, choice)
		}
	}
	return rows.Err()
}

// A recheck follows the preceding pass. The chain keeps every listening
// result under the decision that authorized the repair.
func (c *catalogTx) readIssueOutcomes(issue *Issue, version string) (bool, error) {
	var last *IssueVerification
	var successor string
	var latest *scriptIssueResult
	var moved bool
	for {
		nextResult, result, err := c.scriptIssueResultAfter(version)
		if err != nil {
			return false, err
		}
		if result != nil {
			version, latest, moved = nextResult, result, result.Moved
			if !moved {
				last = nil
			}
			continue
		}
		if !c.hasIssueOutcomeEvents {
			break
		}
		var next, verification string
		err = c.QueryRow(`SELECT version, COALESCE(verification, ''), COALESCE(superseded_by, '')
			FROM issue_outcome_events WHERE based_on = ?`, version).Scan(&next, &verification, &successor)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return false, err
		}
		version = next
		if successor != "" {
			issue.history = append(issue.history, IssueEvent{Action: "supersede", SupersededBy: successor})
			break
		}
		var check IssueVerification
		if err := json.Unmarshal([]byte(verification), &check); err != nil {
			return false, err
		}
		last = &check
		moved = false
		issue.history = append(issue.history, IssueEvent{Action: "verify", Verification: last})
	}
	if version != issue.IssueVersion || last != nil && last.Outcome == "fail" {
		return false, nil
	}
	if last != nil {
		ref, _, err := c.issueRepair(issue.ID, version)
		if err != nil {
			return false, err
		}
		mix, _, err := c.placementRepair(*issue)
		if err != nil {
			return false, err
		}
		if ref == "" && mix == nil {
			issue.Verification = last
		}
	}
	issue.SupersededBy, issue.Result = successor, latest
	issue.programCheckMoved = moved
	return true, nil
}
