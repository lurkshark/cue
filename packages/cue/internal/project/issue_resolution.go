package project

import (
	"crypto/rand"
	"errors"
	"slices"
	"unicode/utf8"
)

const issueResolutionSchema = `
CREATE TABLE issue_resolutions (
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
CREATE INDEX issue_resolutions_history ON issue_resolutions (issue_id, position);`

var (
	ErrIssueVersion   = errors.New("the issue version is stale or missing")
	ErrIssueResolved  = errors.New("the issue already has a selected remedy")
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

func (p *Project) DecideIssue(id, version, action, actor, reason string) (Identity, Issue, EditorialPolicy, error) {
	target := IssuePrefix + id
	if !catalogID.MatchString(id) {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueID, target, "supply issue:ID")
	}
	resolution := IssueResolution{Action: action, Actor: actor, Reason: reason, BasedOn: version}
	switch actor {
	case "agent":
		resolution.AttributionSource = "agent"
	case "producer":
		resolution.AttributionSource = "agent_reported"
	default:
		return Identity{}, Issue{}, EditorialPolicy{}, ErrDecisionActor
	}
	if !issueText(reason) || !utf8.ValidString(reason) {
		return Identity{}, Issue{}, EditorialPolicy{}, ErrDecisionReason
	}

	// Policy changes and remedy selections take the same catalog write lock.
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	issues, err := tx.issues(id, false)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if len(issues) == 0 {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueMissing, target, "choose an ID from cue issues")
	}
	issue := issues[0]
	if issue.retired {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrSceneRetired, issue.Scene, "restore the scene before choosing a remedy")
	}
	if version != issue.IssueVersion {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueVersion, target, "current issue version is "+issue.IssueVersion)
	}
	if issue.Resolution != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueResolved, target, "the selected remedy is "+issue.Resolution.Action)
	}
	index := slices.IndexFunc(issue.Remedies, func(remedy IssueRemedy) bool { return remedy.Action == action })
	if index < 0 {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueRemedy, target, "choose one of the remedies in cue issues "+id)
	}
	interview, err := tx.interview()
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	policy := interview.Policy()
	if actor == "agent" && issue.Remedies[index].RequiresProducer(policy.Policy) {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueAuthority, target, "the "+policy.Policy+" policy leaves the issue open for the producer's decision")
	}
	if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	resolution.AudioSHA256, resolution.Policy = issue.AudioSHA256, policy.Policy
	if err := tx.saveIssueResolution(&issue, resolution); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	return identity, issue, policy, tx.Commit()
}

func (c *catalogTx) saveIssueResolution(issue *Issue, resolution IssueResolution) error {
	if !c.hasIssueResolutions {
		if _, err := c.Exec(issueResolutionSchema); err != nil {
			return err
		}
	}
	version := "issue_" + rand.Text()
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
	issue.IssueVersion, issue.Resolution = version, &resolution
	return nil
}

func (c *catalogTx) readIssueResolutions(issue *Issue) error {
	rows, err := c.Query(`SELECT version, action, actor, attribution_source, reason, based_on, audio_sha256, policy
		FROM issue_resolutions WHERE issue_id = ? ORDER BY position`, issue.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var version string
		var resolution IssueResolution
		if err := rows.Scan(&version, &resolution.Action, &resolution.Actor, &resolution.AttributionSource,
			&resolution.Reason, &resolution.BasedOn, &resolution.AudioSHA256, &resolution.Policy); err != nil {
			return err
		}
		if version == issue.IssueVersion && resolution.AudioSHA256 == issue.AudioSHA256 {
			issue.Resolution = &resolution
		} else {
			issue.PriorResolutions = append(issue.PriorResolutions, resolution)
		}
	}
	return rows.Err()
}

func (c *catalogTx) reopenSelectedIssues() error {
	if !c.hasIssueResolutions {
		return nil
	}
	// Moving the current version away from the decision preserves the receipt
	// and prevents it from reviving if a later policy has the same name.
	_, err := c.Exec(`UPDATE review_issues SET version = 'issue_' || lower(hex(randomblob(16)))
		WHERE version IN (SELECT version FROM issue_resolutions)`)
	return err
}

func (p *Project) resumeIssues(tx *catalogTx, state *Production) error {
	issues, err := tx.issues("", true)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if issue.Resolution == nil {
			state.OpenIssues = append(state.OpenIssues, issue)
		} else if state.SelectedIssue == nil {
			state.SelectedIssue = &issue
		}
	}
	if issue := state.SelectedIssue; issue != nil && len(state.OpenIssues) == 0 {
		// Only the selected remedy that can lead resume needs its source checked.
		p.checkSelectedIssueEvidence(tx, issue)
	}
	return nil
}

func (p *Project) checkSelectedIssueEvidence(tx *catalogTx, issue *Issue) {
	if issue.Resolution != nil {
		issue.EvidenceUnavailable = p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput) != nil
	}
}
