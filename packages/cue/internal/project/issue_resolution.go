package project

import (
	"errors"
	"slices"
	"time"
	"unicode/utf8"
)

const issueResolutionSchema = `
CREATE TABLE IF NOT EXISTS issue_resolutions (
	position INTEGER PRIMARY KEY,
	issue_id TEXT NOT NULL REFERENCES review_issues(id),
	version TEXT NOT NULL UNIQUE,
	based_on TEXT NOT NULL,
	audio_sha256 TEXT NOT NULL,
	policy TEXT NOT NULL,
	action TEXT NOT NULL CHECK (action IN ('edit', 'regenerate', 'accept')),
	actor TEXT NOT NULL CHECK (actor IN ('agent', 'producer')),
	attribution_source TEXT NOT NULL,
	reason TEXT NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS issue_resolutions_history ON issue_resolutions (issue_id, position);`

var (
	ErrIssueVersion   = errors.New("the issue version is stale or missing")
	ErrIssueResolved  = errors.New("the issue already has a selected remedy")
	ErrIssueClosed    = errors.New("the issue is closed")
	ErrIssueRemedy    = errors.New("the report does not offer this remedy")
	ErrIssueAuthority = errors.New("the producer must choose this remedy")
)

type IssueResolution struct {
	Action            string `json:"action"`
	Actor             string `json:"actor"`
	AttributionSource string `json:"attribution_source"`
	Reason            string `json:"reason"`
	BasedOn           string `json:"based_on"`
	AudioSHA256       string `json:"audio_sha256"`
	Policy            string `json:"policy"`
}

func (r IssueRemedy) RequiresProducer(policy string) bool {
	return policy == "consultative" || policy == delegated && (r.Significant || r.AdditionalSpend)
}

func (p *Project) DecideIssue(id, version, action, actor, reason string, now time.Time) (Identity, Issue, EditorialPolicy, error) {
	resolution, err := newIssueResolution(action, version, actor, reason)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	// Policy changes and remedy selections take the same catalog write lock.
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	issue, err := tx.requireIssue(id)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	interview, err := tx.interview()
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	policy := interview.Policy()
	resolution, err = p.prepareIssueResolution(tx, issue, resolution, policy.Policy)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if err := p.saveIssueChoice(tx, &issue, newIssueVersion(), resolution); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if err := p.checkSelectedIssueEvidence(tx, &issue, now); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	return identity, issue, policy, tx.Commit()
}

func newIssueResolution(action, version, actor, reason string) (IssueResolution, error) {
	resolution := IssueResolution{Action: action, Actor: actor, Reason: reason, BasedOn: version}
	switch actor {
	case "agent":
		resolution.AttributionSource = "agent"
	case "producer":
		resolution.AttributionSource = "agent_reported"
	default:
		return IssueResolution{}, ErrDecisionActor
	}
	if !issueText(reason) || !utf8.ValidString(reason) {
		return IssueResolution{}, ErrDecisionReason
	}

	return resolution, nil
}

func (p *Project) prepareIssueResolution(tx *catalogTx, issue Issue, resolution IssueResolution, policy string) (IssueResolution, error) {
	if issue.retired {
		return IssueResolution{}, sceneProblem(ErrSceneRetired, issue.Scene, "restore the scene before choosing a remedy")
	}
	if err := issue.checkVersion(resolution.BasedOn); err != nil {
		return IssueResolution{}, err
	}
	target := IssuePrefix + issue.ID
	if issue.Verification != nil {
		return IssueResolution{}, sceneProblem(ErrIssueClosed, target, "use a new report to supersede this outcome")
	}
	if issue.Resolution != nil {
		if err := p.checkRetakeChoice(tx, issue, resolution); err != nil {
			return IssueResolution{}, err
		}
	}
	index := slices.IndexFunc(issue.Remedies, func(remedy IssueRemedy) bool { return remedy.Action == resolution.Action })
	if index < 0 {
		return IssueResolution{}, sceneProblem(ErrIssueRemedy, target, "choose one of the remedies in cue issues "+issue.ID)
	}
	if resolution.Actor == "agent" && issue.Remedies[index].RequiresProducer(policy) {
		return IssueResolution{}, sceneProblem(ErrIssueAuthority, target, "the "+policy+" policy leaves the issue open for the producer's decision")
	}
	if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
		return IssueResolution{}, err
	}
	resolution.AudioSHA256, resolution.Policy = issue.AudioSHA256, policy
	return resolution, nil
}

func (c *catalogTx) saveIssueResolution(issue *Issue, version string, resolution IssueResolution) error {
	if !c.hasIssueResolutions {
		if _, err := c.Exec(issueResolutionSchema); err != nil {
			return err
		}
	}
	c.hasIssueResolutions = true
	if _, err := c.Exec(`INSERT INTO issue_resolutions
		(issue_id, version, based_on, audio_sha256, policy, action, actor, attribution_source, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		issue.ID, version, resolution.BasedOn, resolution.AudioSHA256, resolution.Policy, resolution.Action,
		resolution.Actor, resolution.AttributionSource, resolution.Reason); err != nil {
		return err
	}
	if _, err := c.Exec(`UPDATE review_issues SET version = ? WHERE id = ?`, version, issue.ID); err != nil {
		return err
	}
	issue.IssueVersion, issue.resolutionVersion, issue.Resolution = version, version, &resolution
	return nil
}

func (c *catalogTx) reopenSelectedIssues() error {
	if !c.hasIssueResolutions {
		return nil
	}
	// Moving the current version away from the decision preserves the receipt
	// and prevents it from reviving if a later policy has the same name.
	query := `UPDATE review_issues SET version = 'issue_' || lower(hex(randomblob(16)))
		WHERE version IN (SELECT version FROM issue_resolutions)`
	if c.hasPerformanceEdits {
		query += ` OR version IN (SELECT issue_version FROM performance_repair_links)`
	}
	_, err := c.Exec(query)
	return err
}

func (p *Project) resumeIssues(tx *catalogTx, state *Production, mode ProductionView, now time.Time) error {
	issues, err := tx.issues("", true)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		switch {
		case issue.SupersededBy != "":
		case issue.Verification != nil:
			summary := *issue.Verification
			if summary.Stage != ProgramReviewStage {
				summary.Evidence = ""
			}
			state.IssueOutcomes = append(state.IssueOutcomes, IssueOutcome{issue.ID, summary})
		case issue.Resolution == nil:
			state.OpenIssues = append(state.OpenIssues, issue)
		default:
			state.SelectedIssues = append(state.SelectedIssues, issue)
		}
	}
	if mode == ProductionResume {
		for i := range state.OpenIssues {
			if err := p.checkSelectedIssueEvidence(tx, &state.OpenIssues[i], now); err != nil {
				return err
			}
		}
		for i := range state.SelectedIssues {
			if err := p.checkSelectedIssueEvidence(tx, &state.SelectedIssues[i], now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Project) checkSelectedIssueEvidence(tx *catalogTx, issue *Issue, now time.Time) error {
	if err := p.inspectRegeneration(tx, issue, now); err != nil {
		return err
	}
	if issue.Verification == nil {
		if p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput) != nil {
			issue.UnavailableEvidence = issue.Ref
		}
		if issue.Resolution != nil && issue.Resolution.Action == "edit" {
			result, window, err := tx.currentRepairSource(*issue)
			if err != nil {
				return err
			}
			if result.Ref != "" {
				if issue.UnavailableEvidence == "" && p.verifyReviewSource(result) != nil {
					issue.UnavailableEvidence = result.Ref
				}
				issue.RepairRef = result.Ref
				issue.RepairWindow = window
				issue.RepairDurationMS = result.DurationMS
			}
		}
	}
	return nil
}
