package project

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

const regenerationSchema = `
CREATE TABLE IF NOT EXISTS issue_regenerations (
	version TEXT PRIMARY KEY REFERENCES issue_resolutions(version),
	prior_take TEXT NOT NULL,
	baseline_digest TEXT NOT NULL,
	replacement_take TEXT,
	request_digest TEXT
) STRICT;`

const regenerationGrantSchema = `
CREATE TABLE IF NOT EXISTS regeneration_grants (
	grant_id TEXT PRIMARY KEY REFERENCES spend_grants(id),
	version TEXT NOT NULL REFERENCES issue_regenerations(version)
) STRICT;
CREATE INDEX IF NOT EXISTS regeneration_grants_by_version ON regeneration_grants(version);`

const orderRetakeSchema = `
CREATE TABLE IF NOT EXISTS recording_order_retakes (
	grant_id TEXT NOT NULL,
	part_id TEXT NOT NULL,
	version TEXT NOT NULL REFERENCES issue_regenerations(version),
	PRIMARY KEY (grant_id, part_id),
	FOREIGN KEY (grant_id, part_id) REFERENCES recording_order_allocations(grant_id, part_id)
) STRICT;
CREATE INDEX IF NOT EXISTS recording_order_retakes_version ON recording_order_retakes(version);`

var ErrRegenerationOrder = errors.New("the order does not satisfy the regeneration choice")

type Regeneration struct {
	Issue                 string `json:"issue"`
	IssueVersion          string `json:"issue_version"`
	PriorTake             string `json:"prior_take"`
	RequestDigest         string `json:"request_digest,omitempty"`
	Grant                 string `json:"grant,omitempty"`
	ReplacementTake       string `json:"replacement_take,omitempty"`
	IncrementalCostMicros *int64 `json:"incremental_cost_micros,omitempty"`

	baseline            string
	PriorSelector       string       `json:"-"`
	ReplacementSelector string       `json:"-"`
	ReplacementMS       int64        `json:"-"`
	ReplacementDamaged  bool         `json:"-"`
	Named               bool         `json:"-"`
	Adopted             bool         `json:"-"`
	Quote               string       `json:"-"`
	Attempt             SpendAttempt `json:"-"`
}

// Save the request in effect at the choice, even for an originally imported
// performance with no provider receipt.
func (p *Project) saveIssueChoice(tx *catalogTx, issue *Issue, version string, resolution IssueResolution) error {
	if issue.ScriptEvidence != nil && resolution.Action == "regenerate" {
		if err := tx.pinIssueRecording(*issue, version); err != nil {
			return err
		}
	}
	if err := tx.saveIssueResolution(issue, version, resolution); err != nil {
		return err
	}
	if resolution.Action != "regenerate" || issue.ScriptEvidence == nil && issue.Stage != RawReviewStage {
		return nil
	}
	job, priorRef, err := tx.issueRecording(*issue)
	if err != nil || job != performanceJob || priorRef == "" {
		return err
	}
	prior, err := tx.requireTake(priorRef)
	if err != nil {
		return err
	}
	previous, err := tx.regenerationForVersion(resolution.BasedOn)
	if err != nil {
		return err
	}
	var baseline string
	if previous != nil {
		baseline = previous.baseline
	} else {
		view := Inspection{tx: tx, project: p}
		request, err := view.takeRecordedRequest(prior)
		if err != nil {
			return err
		}
		if request != nil {
			baseline = request.RequestDigest
		} else {
			baseline, err = view.performanceRequest(strings.TrimPrefix(issue.Scene, ScenePrefix))
			if err != nil {
				return err
			}
		}
	}
	if !tx.hasRegenerations {
		if _, err := tx.Exec(regenerationSchema); err != nil {
			return err
		}
		tx.hasRegenerations = true
	}
	_, err = tx.Exec(`INSERT INTO issue_regenerations (version, prior_take, baseline_digest) VALUES (?, ?, ?)`,
		version, prior.Ref, baseline)
	return err
}

func (v *Inspection) performanceRequest(scene string) (string, error) {
	request, err := v.currentQuoteRequest(scene, CompiledRequest{RequestSummary: RequestSummary{Job: performanceJob}}, CompileOptions{})
	if isQuoteInputBlocker(err) {
		return "", nil
	}
	return request.RequestDigest, err
}

func (tx *catalogTx) regenerationForVersion(version string) (*Regeneration, error) {
	if !tx.hasRegenerations || version == "" {
		return nil, nil
	}
	task := Regeneration{IssueVersion: version}
	err := tx.QueryRow(`SELECT r.issue_id, g.prior_take, g.baseline_digest, COALESCE(g.replacement_take, ''),
		COALESCE(g.request_digest, '') FROM issue_regenerations g JOIN issue_resolutions r ON r.version = g.version
		WHERE g.version = ?`, version).Scan(&task.Issue, &task.PriorTake, &task.baseline, &task.ReplacementTake, &task.RequestDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &task, err
}

func (v *Inspection) regenerationAttempt(task *Regeneration) (SpendAttempt, error) {
	orders, err := v.tx.hasTable("recording_order_retakes")
	if err != nil {
		return SpendAttempt{}, err
	}
	if !v.tx.hasRegenerationGrants && !orders {
		return SpendAttempt{}, nil
	}
	var links []string
	var versions []any
	if v.tx.hasRegenerationGrants {
		links = append(links, `EXISTS(SELECT 1 FROM regeneration_grants g
			WHERE g.grant_id = a.grant_id AND g.version = ?)`)
		versions = append(versions, task.IssueVersion)
	}
	if orders {
		links = append(links, `EXISTS(SELECT 1 FROM recording_order_retakes g
			JOIN recording_order_parts p ON p.id = g.part_id
			WHERE p.attempt_ref = a.ref AND g.grant_id = a.grant_id AND g.version = ?)`)
		versions = append(versions, task.IssueVersion)
	}
	attempts, err := v.tx.readSpendAttempts(" AND ("+strings.Join(links, " OR ")+")", versions)
	if err != nil {
		return SpendAttempt{}, err
	}
	for _, attempt := range attempts {
		if task.ReplacementTake != "" && attempt.Take != task.ReplacementTake {
			continue
		}
		if blocks, err := v.blocksNewSubmission(attempt); blocks || err != nil {
			return attempt, err
		}
	}
	return SpendAttempt{}, nil
}

// A purchase is scoped to the current resolution for this scene's performance.
// Other jobs in the scene, including auditions, retain their own purchase path.
func (tx *catalogTx) activeRegeneration(scene string) (*Regeneration, error) {
	if !tx.hasRegenerations {
		return nil, nil
	}
	rows, err := tx.Query(`SELECT DISTINCT i.id FROM review_issues i
		JOIN issue_resolutions r ON r.issue_id = i.id JOIN issue_regenerations g ON g.version = r.version
		WHERE i.scene_id = ?`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var current *Regeneration
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		issue, err := tx.requireIssue(id)
		if err != nil {
			return nil, err
		}
		if issue.Resolution == nil || issue.Resolution.Action != "regenerate" || issue.Verification != nil || issue.SupersededBy != "" {
			continue
		}
		task, err := tx.regenerationForVersion(issue.resolutionVersion)
		if err != nil {
			return nil, err
		}
		if task != nil {
			if current != nil {
				return nil, sceneProblem(ErrRegenerationOrder, ScenePrefix+scene, "more than one current issue requests a retake of this performance")
			}
			current = task
		}
	}
	return current, rows.Err()
}

func (p *Project) checkRegenerationOrder(tx *catalogTx, quote RecordingQuote) (*Regeneration, error) {
	if quote.request.audition != nil || quote.request.Job != performanceJob {
		return nil, nil
	}
	task, err := tx.activeRegeneration(quote.sceneID)
	if err != nil || task == nil {
		return nil, err
	}
	subject := IssuePrefix + task.Issue
	var actor, policy string
	if err := tx.QueryRow(`SELECT actor, policy FROM issue_resolutions WHERE version = ?`, task.IssueVersion).Scan(&actor, &policy); err != nil {
		return nil, err
	}
	if (policy == delegated || policy == "consultative") && actor != "producer" {
		return nil, sceneProblem(ErrIssueAuthority, subject, "report the producer's regeneration choice before authorizing a paid retake")
	}
	if quote.request.RequestDigest == task.baseline {
		return nil, sceneProblem(ErrRegenerationOrder, subject, "revise the performance request before ordering another reading")
	}
	if task.ReplacementTake != "" {
		return nil, sceneProblem(ErrRegenerationOrder, subject, "compare the delivered retake before making another decision")
	}
	view := Inspection{project: p, tx: tx}
	attempt, err := view.regenerationAttempt(task)
	if err != nil {
		return nil, err
	}
	if attempt.Ref != "" {
		return nil, sceneProblem(ErrRegenerationOrder, subject, "resolve the existing retake order "+attempt.Ref)
	}
	prior, err := tx.requireTake(task.PriorTake)
	if err != nil {
		return nil, err
	}
	if err := p.verifySwitchAudio(prior); err != nil {
		return nil, err
	}
	return task, nil
}

func (tx *catalogTx) isNamedPerformance(ref string) (bool, error) {
	var named bool
	if !tx.hasPerformanceNames {
		return false, nil
	}
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM performance_names WHERE take_id = ?)`,
		strings.TrimPrefix(ref, TakePrefix)).Scan(&named)
	return named, err
}

func (tx *catalogTx) checkRegenerationSwitch(event RecordingSwitch) error {
	if !tx.hasRegenerations || event.PreviousTake == "" || event.PreviousTake == event.Take {
		return nil
	}
	var prior bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM issue_regenerations g
		JOIN review_issues i ON i.version = g.version WHERE g.prior_take = ?)`, event.PreviousTake).Scan(&prior); err != nil || !prior {
		return err
	}
	named, err := tx.isNamedPerformance(event.PreviousTake)
	if err != nil || named {
		return err
	}
	return sceneProblem(ErrRecordingSwitch, event.PreviousTake, "name the prior reading before changing selection")
}

func (tx *catalogTx) bindRegenerationGrant(task *Regeneration, grant string) error {
	if task == nil {
		return nil
	}
	if !tx.hasRegenerationGrants {
		if _, err := tx.Exec(regenerationGrantSchema); err != nil {
			return err
		}
		tx.hasRegenerationGrants = true
	}
	_, err := tx.Exec(`INSERT INTO regeneration_grants (grant_id, version) VALUES (?, ?)`, grant, task.IssueVersion)
	return err
}

func (tx *catalogTx) grantRegenerationVersion(grant string) (string, error) {
	if !tx.hasRegenerationGrants {
		return "", nil
	}
	var version string
	err := tx.QueryRow(`SELECT version FROM regeneration_grants WHERE grant_id = ?`, grant).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return version, err
}

func (tx *catalogTx) retainRegenerationDelivery(attempt SpendAttempt, take Take) error {
	version, err := tx.grantRegenerationVersion(attempt.Grant)
	if err == nil && version == "" {
		version, err = tx.orderRetakeVersion(attempt.Grant, "", attempt.Ref)
	}
	if err != nil || version == "" {
		return err
	}
	// A settled fal order can arrive after its reorder. Keep the first
	// delivered replacement attached to the decision.
	_, err = tx.Exec(`UPDATE issue_regenerations SET replacement_take = ?, request_digest = ?
		WHERE version = ? AND replacement_take IS NULL`,
		take.Ref, attempt.RequestDigest, version)
	return err
}

func (tx *catalogTx) bindOrderRetakes(order Order, grant OrderGrant) error {
	for _, part := range order.Parts {
		if !part.needsGrant() || part.Job != performanceJob || part.request.audition != nil {
			continue
		}
		task, err := tx.activeRegeneration(strings.TrimPrefix(part.Scene, ScenePrefix))
		if errors.Is(err, ErrRegenerationOrder) {
			continue
		}
		if err != nil {
			return err
		}
		if task == nil {
			continue
		}
		if _, err := tx.Exec(orderRetakeSchema); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO recording_order_retakes (grant_id, part_id, version) VALUES (?, ?, ?)`,
			grant.ID, part.ID, task.IssueVersion); err != nil {
			return err
		}
	}
	return nil
}

func (tx *catalogTx) orderRetakeVersion(grantID, partID, attempt string) (string, error) {
	exists, err := tx.hasTable("recording_order_retakes")
	if err != nil || !exists {
		return "", err
	}
	var version string
	err = tx.QueryRow(`SELECT g.version FROM recording_order_retakes g
		JOIN recording_order_parts p ON p.id = g.part_id WHERE g.grant_id = ?
		AND (p.id = ? OR p.attempt_ref = ?)`, grantID, partID, attempt).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return version, err
}

func (v *Inspection) checkOrderRetake(part OrderPart, grantID string) error {
	if part.Job != performanceJob || part.request.audition != nil {
		return nil
	}
	scene := strings.TrimPrefix(part.Scene, ScenePrefix)
	current, err := v.tx.activeRegeneration(scene)
	if err != nil {
		return err
	}
	granted, err := v.tx.orderRetakeVersion(grantID, part.ID, "")
	if err != nil {
		return err
	}
	active := ""
	if current != nil {
		active = current.IssueVersion
	}
	if granted != active {
		return sceneProblem(ErrRegenerationOrder, part.ID, "obtain a grant under the current regeneration choice")
	}
	if current == nil {
		return nil
	}
	_, err = v.project.checkRegenerationOrder(v.tx, RecordingQuote{sceneID: scene, request: part.request})
	return err
}

func (p *Project) inspectRegeneration(tx *catalogTx, issue *Issue, now time.Time) error {
	if issue.Resolution == nil {
		return nil
	}
	version := issue.resolutionVersion
	if issue.Resolution.Action == "accept" {
		version = issue.Resolution.BasedOn
	}
	task, err := tx.regenerationForVersion(version)
	if err != nil || task == nil {
		return err
	}
	issue.Regeneration = task
	view := Inspection{Identity: Identity{Project: tx.projectID}, project: p, tx: tx}
	task.Attempt, err = view.regenerationAttempt(task)
	if err != nil {
		return err
	}
	scene := strings.TrimPrefix(issue.Scene, ScenePrefix)
	if task.Attempt.Ref != "" {
		task.RequestDigest, task.Grant = task.Attempt.RequestDigest, task.Attempt.Grant
		task.IncrementalCostMicros = task.Attempt.ChargeMicros
	} else if task.ReplacementTake == "" {
		digest, err := view.performanceRequest(scene)
		if err != nil {
			return err
		}
		if digest != task.baseline {
			task.RequestDigest = digest
		}
		if err := view.findRegenerationGrant(task, now); err != nil {
			return err
		}
	}
	task.Named, err = tx.isNamedPerformance(task.PriorTake)
	if err != nil || task.ReplacementTake == "" || issue.Verification != nil || issue.Resolution.Action != "regenerate" {
		return err
	}
	_, items, err := tx.sceneTakes(scene)
	if err != nil {
		return err
	}
	prior := takeForSwitch(items, strings.TrimPrefix(task.PriorTake, TakePrefix))
	replacement := takeForSwitch(items, strings.TrimPrefix(task.ReplacementTake, TakePrefix))
	take, err := tx.requireTake(task.ReplacementTake)
	if err != nil {
		return err
	}
	names, err := tx.editNames(scene)
	if err != nil {
		return err
	}
	task.PriorSelector = comparisonTakeSelector(items, names, prior, task.PriorTake)
	task.ReplacementSelector = comparisonTakeSelector(items, names, replacement, task.ReplacementTake)
	task.ReplacementMS, task.Adopted = take.DurationMS, replacement.current
	task.ReplacementDamaged = p.verifyOriginal(take) != nil
	return nil
}

func (v *Inspection) findRegenerationGrant(task *Regeneration, now time.Time) error {
	if !v.tx.hasRegenerationGrants || task.RequestDigest == "" || now.IsZero() {
		return nil
	}
	rows, err := v.tx.Query(`SELECT s.id, s.quote_id FROM spend_grants s
		JOIN regeneration_grants g ON g.grant_id = s.id
		WHERE g.version = ? AND s.project_id = ? AND s.request_digest = ? AND s.expires_at > ?
		AND NOT EXISTS (SELECT 1 FROM spend_attempts a
			WHERE a.project_id = s.project_id AND (a.quote_id = s.quote_id OR a.grant_id = s.id))
		ORDER BY s.rowid DESC`, task.IssueVersion, v.Project, task.RequestDigest, now.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var grant, id string
		if err := rows.Scan(&grant, &id); err != nil {
			return err
		}
		quote, err := v.InspectRecordingQuote(id, now)
		if err != nil {
			return err
		}
		if quote.summary.Applicability == "applicable" {
			task.Grant, task.Quote = grant, id
			return nil
		}
	}
	return rows.Err()
}

func comparisonTakeSelector(items []sceneTake, edits []editName, item sceneTake, take string) string {
	match, err := resolvePerformance(items, item.ref, false)
	if err == nil && match.id == item.id && !slices.ContainsFunc(edits, func(n editName) bool { return n.Name == item.ref }) {
		return item.ref
	}
	return take
}

func (p *Project) checkRetakeChoice(tx *catalogTx, issue Issue, choice IssueResolution) error {
	alreadyChosen := sceneProblem(ErrIssueResolved, IssuePrefix+issue.ID, "the selected remedy is "+issue.Resolution.Action)
	if issue.Resolution.Action != "regenerate" {
		return alreadyChosen
	}
	if issue.ScriptEvidence != nil {
		linked, err := tx.scriptIssueReplacement(issue.resolutionVersion, "")
		if err != nil {
			return err
		}
		if linked && choice.Action == "accept" {
			job, prior, err := tx.issueRecording(issue)
			if err != nil {
				return err
			}
			current, err := tx.scriptTakeSelection(strings.TrimPrefix(issue.Scene, ScenePrefix), job)
			if err != nil {
				return err
			}
			if current != prior {
				return sceneProblem(ErrIssueResolved, IssuePrefix+issue.ID, "select the earlier reading before choosing to keep it")
			}
			if choice.Actor != "producer" {
				return sceneProblem(ErrIssueAuthority, IssuePrefix+issue.ID, "report the producer's decision to keep the earlier reading")
			}
			return nil
		}
	}
	task, err := tx.regenerationForVersion(issue.resolutionVersion)
	if err != nil {
		return err
	}
	if task == nil {
		return alreadyChosen
	}
	if choice.Action == "regenerate" && choice.Actor == "producer" &&
		issue.Resolution.Policy == delegated && issue.Resolution.Actor == "agent" {
		return nil
	}
	if choice.Action != "accept" || task.ReplacementTake == "" {
		return alreadyChosen
	}
	if choice.Actor != "producer" {
		return sceneProblem(ErrIssueAuthority, IssuePrefix+issue.ID, "report the producer's decision to keep the original after comparing both readings")
	}
	if err := tx.requireSelectedPerformance(issue.Scene, task.PriorTake); err != nil {
		return err
	}
	take, err := tx.requireTake(task.ReplacementTake)
	if err != nil {
		return err
	}
	return p.verifySwitchAudio(take)
}

func (tx *catalogTx) requireSelectedPerformance(scene, ref string) error {
	selections, err := tx.rawSelections()
	if err != nil {
		return err
	}
	if selections[strings.TrimPrefix(scene, ScenePrefix)][performanceJob] != strings.TrimPrefix(ref, TakePrefix) {
		return sceneProblem(ErrVerificationResult, ref, "this reading must be the selected performance for "+scene)
	}
	return nil
}

func (p *Project) verifyRegeneration(tx *catalogTx, issue Issue, check *IssueVerification) error {
	task, err := tx.regenerationForVersion(issue.resolutionVersion)
	if err != nil {
		return err
	}
	if task == nil || task.ReplacementTake == "" || check.Ref != task.ReplacementTake {
		return sceneProblem(ErrVerificationResult, check.Ref, "adopt the delivered replacement before verifying this regeneration")
	}
	if err := tx.requireSelectedPerformance(issue.Scene, check.Ref); err != nil {
		return err
	}
	if err := p.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
		return err
	}
	scene := strings.TrimPrefix(issue.Scene, ScenePrefix)
	stored, items, err := tx.sceneTakes(scene)
	if err != nil {
		return err
	}
	item := takeForSwitch(items, strings.TrimPrefix(check.Ref, TakePrefix))
	if item.sceneRevision != stored.revision {
		return sceneProblem(ErrVerificationResult, check.Ref, "the delivered replacement must match the current scene document")
	}
	take, err := tx.requireTake(check.Ref)
	if err != nil {
		return err
	}
	input := issue.issueInput
	input.Ref, input.AudioSHA256, input.Stage = take.Ref, take.Digest, RawReviewStage
	input.StartMS, input.EndMS = check.StartMS, check.EndMS
	if err := p.verifyIssueEvidence(tx, issue.Scene, input); err != nil {
		return err
	}
	check.AudioSHA256, check.Stage = take.Digest, RawReviewStage
	return nil
}
