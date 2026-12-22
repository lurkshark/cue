package project

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

const IssuePrefix = "issue:"

const issueSchema = `
CREATE TABLE review_issues (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	version TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL
) STRICT`

var (
	ErrIssueFile     = errors.New("cannot read issue report")
	ErrInvalidIssue  = errors.New("invalid issue report")
	ErrIssueID       = errors.New("invalid issue ID")
	ErrIssueConflict = errors.New("issue ID already holds a different report")
	ErrIssueMissing  = errors.New("issue is not in the catalog")
	ErrIssueRange    = errors.New("issue interval is empty or outside the recording")
)

type IssueRemedy struct {
	Action          string `json:"action"`
	Rationale       string `json:"rationale"`
	Significant     bool   `json:"significant"`
	AdditionalSpend bool   `json:"additional_spend"`
}

type IssueTradeoff struct {
	Quality         string `json:"quality"`
	Continuity      string `json:"continuity"`
	PerformanceRisk string `json:"performance_risk"`
	Cost            string `json:"cost"`
}

type issueInput struct {
	ID             string                   `json:"id"`
	Ref            string                   `json:"ref"`
	AudioSHA256    string                   `json:"audio_sha256"`
	Stage          string                   `json:"stage"`
	StartMS        int64                    `json:"start_ms"`
	EndMS          int64                    `json:"end_ms"`
	Expected       string                   `json:"expected"`
	Observed       string                   `json:"observed"`
	Evidence       string                   `json:"evidence"`
	Remedies       []IssueRemedy            `json:"remedies"`
	Recommendation string                   `json:"recommendation"`
	Tradeoffs      map[string]IssueTradeoff `json:"tradeoffs"`
	Supersedes     string                   `json:"supersedes,omitempty"`
}

type Issue struct {
	issueInput
	Scene               string             `json:"scene"`
	IssueVersion        string             `json:"issue_version"`
	Resolution          *IssueResolution   `json:"resolution"`
	PriorResolutions    []IssueResolution  `json:"prior_resolutions,omitempty"`
	Verification        *IssueVerification `json:"verification,omitempty"`
	SupersededBy        string             `json:"superseded_by,omitempty"`
	EvidenceUnavailable bool               `json:"-"`
	RepairRef           string             `json:"-"`
	RepairWindow        ReviewSpan         `json:"-"`
	RepairDurationMS    int64              `json:"-"`
	retired             bool
	history             []IssueEvent
}

func readIssue(path string) (issueInput, error) {
	var input issueInput
	body, err := readRegularFile(path)
	if err != nil {
		return input, sceneProblem(ErrIssueFile, path, err.Error())
	}
	if !utf8.Valid(body) {
		return input, sceneProblem(ErrInvalidIssue, path, "use UTF-8 JSON")
	}
	if err := input.decode(body); err != nil {
		return input, sceneProblem(ErrInvalidIssue, path, err.Error())
	}
	if !catalogID.MatchString(input.ID) {
		return input, sceneProblem(ErrIssueID, input.ID, "supply a bare issue ID")
	}
	return input, nil
}

func (input *issueInput) decode(body []byte) error {
	var remedies []json.RawMessage
	var tradeoffs json.RawMessage
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return err
	}
	fields := map[string]any{
		"id": &input.ID, "ref": &input.Ref, "audio_sha256": &input.AudioSHA256, "stage": &input.Stage,
		"start_ms": &input.StartMS, "end_ms": &input.EndMS, "expected": &input.Expected,
		"observed": &input.Observed, "evidence": &input.Evidence, "remedies": &remedies,
		"recommendation": &input.Recommendation, "tradeoffs": &tradeoffs,
	}
	if _, present := keys["supersedes"]; present {
		fields["supersedes"] = &input.Supersedes
	}
	if err := requiredJSONFields(body, fields); err != nil {
		return err
	}
	if _, present := keys["supersedes"]; present && !catalogID.MatchString(input.Supersedes) {
		return errors.New("supersedes requires the bare ID of a resolved issue")
	}
	if !issueText(input.Expected, input.Observed, input.Evidence) {
		return errors.New("expected, observed, and evidence each require nonblank text")
	}
	if input.Stage != RawReviewStage && input.Stage != EditReviewStage {
		return errors.New("use stage raw with a retained take:ID or edited with a committed edit reference")
	}
	if len(remedies) < 2 || len(remedies) > 3 {
		return errors.New("offer two or three distinct remedies")
	}
	return input.decodeChoices(remedies, tradeoffs)
}

func (input *issueInput) decodeChoices(remedies []json.RawMessage, tradeoffs json.RawMessage) error {
	fields := make(map[string]any, len(remedies))
	tradeoffBodies := make([]json.RawMessage, len(remedies))
	for i, body := range remedies {
		remedy, err := decodeIssueRemedy(body)
		if err != nil {
			return fmt.Errorf("remedy %d: %w", i+1, err)
		}
		switch remedy.Action {
		case "edit", "regenerate", "accept":
		default:
			return fmt.Errorf("unknown remedy %q", remedy.Action)
		}
		if _, exists := fields[remedy.Action]; exists || !issueText(remedy.Rationale) {
			return fmt.Errorf("offer %s once with a nonblank rationale", remedy.Action)
		}
		fields[remedy.Action] = &tradeoffBodies[i]
		input.Remedies = append(input.Remedies, remedy)
	}
	if _, offered := fields[input.Recommendation]; !offered {
		return errors.New("recommendation must name one of the offered actions")
	}
	// The exact set of tradeoff keys must match the offered remedies.
	if err := requiredJSONFields(tradeoffs, fields); err != nil {
		return fmt.Errorf("tradeoffs: %w", err)
	}
	input.Tradeoffs = make(map[string]IssueTradeoff, len(remedies))
	for i, remedy := range input.Remedies {
		action := remedy.Action
		var comparison IssueTradeoff
		err := requiredJSONFields(tradeoffBodies[i], map[string]any{
			"quality": &comparison.Quality, "continuity": &comparison.Continuity,
			"performance_risk": &comparison.PerformanceRisk, "cost": &comparison.Cost,
		})
		if err != nil {
			return fmt.Errorf("tradeoffs for %s: %w", action, err)
		}
		if !issueText(comparison.Quality, comparison.Continuity, comparison.PerformanceRisk, comparison.Cost) {
			return fmt.Errorf("tradeoffs for %s require nonblank quality, continuity, performance_risk, and cost", action)
		}
		input.Tradeoffs[action] = comparison
	}
	return nil
}

func decodeIssueRemedy(body json.RawMessage) (IssueRemedy, error) {
	var remedy IssueRemedy
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return remedy, err
	}
	// The original format omitted both flags. Validate exact keys, duplicates,
	// and value types with the same decoder used by the rest of the report.
	fields := map[string]any{"action": &remedy.Action, "rationale": &remedy.Rationale}
	if _, found := keys["significant"]; found {
		fields["significant"] = &remedy.Significant
	}
	if _, found := keys["additional_spend"]; found {
		fields["additional_spend"] = &remedy.AdditionalSpend
	}
	err := requiredJSONFields(body, fields)
	return remedy, err
}

func issueText(fields ...string) bool {
	for _, field := range fields {
		if strings.TrimSpace(field) == "" || strings.ContainsRune(field, 0) {
			return false
		}
	}
	return true
}

func (p *Project) FileIssue(scene, path string) (Identity, Issue, EditorialPolicy, error) {
	sceneID := strings.TrimPrefix(scene, ScenePrefix)
	if !catalogID.MatchString(sceneID) {
		return Identity{}, Issue{}, EditorialPolicy{}, invalidSceneID(scene)
	}
	input, err := readIssue(path)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	storedScene, err := tx.scene(sceneID)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	if err := p.verifyIssueEvidence(tx, storedScene.Ref, input); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	interview, err := tx.interview()
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, err
	}
	issue, err := tx.saveIssue(sceneID, input)
	return identity, issue, interview.Policy(), err
}

func (p *Project) verifyIssueEvidence(tx *catalogTx, scene string, input issueInput) error {
	source, err := tx.reviewSource(input.Ref)
	if err != nil {
		return sceneProblem(err, input.Ref, "cite retained audio in "+scene)
	}
	if source.Scene != scene || input.Stage != source.Stage {
		return sceneProblem(ErrInvalidIssue, source.Ref, "cite audio in "+scene+" with its recorded stage")
	}
	if input.AudioSHA256 != source.Digest {
		return sceneProblem(ErrReviewSource, source.Ref, "use the cited audio's digest")
	}
	if input.StartMS < 0 || input.EndMS <= input.StartMS {
		return sceneProblem(ErrIssueRange, source.Ref, "use whole milliseconds with 0 <= start_ms < end_ms")
	}
	if _, _, valid := source.WindowAtMS(input.StartMS, input.EndMS); !valid {
		return sceneProblem(ErrIssueRange, source.Ref, "choose an interval containing at least one source frame")
	}
	if err := p.verifyReviewSource(source); err != nil {
		return sceneProblem(ErrReviewSource, source.Ref, err.Error())
	}
	return nil
}

func (c *catalogTx) saveIssue(sceneID string, input issueInput) (Issue, error) {
	issue := Issue{issueInput: input, Scene: ScenePrefix + sceneID}
	existing, err := c.issues(input.ID, false)
	if err != nil {
		return Issue{}, err
	}
	if len(existing) != 0 {
		saved := existing[0]
		if saved.Scene != issue.Scene || !reflect.DeepEqual(saved.issueInput, input) {
			return Issue{}, sceneProblem(ErrIssueConflict, input.ID, "choose a new ID for the new report")
		}
		return saved, nil
	}
	var predecessor Issue
	if input.Supersedes != "" {
		predecessor, err = c.requireIssue(input.Supersedes)
		if errors.Is(err, ErrIssueMissing) || err == nil && (predecessor.Verification == nil || predecessor.SupersededBy != "") {
			return Issue{}, sceneProblem(ErrIssueSupersession, IssuePrefix+input.Supersedes, "choose a resolved issue with no successor")
		}
		if err != nil {
			return Issue{}, err
		}
	}
	body, err := json.Marshal(input)
	if err != nil {
		return Issue{}, err
	}
	if !c.hasIssues {
		if _, err := c.Exec(issueSchema); err != nil {
			return Issue{}, err
		}
	}
	issue.IssueVersion = "issue_" + rand.Text()
	if _, err := c.Exec(`INSERT INTO review_issues (id, scene_id, version, body) VALUES (?, ?, ?, ?)`,
		input.ID, sceneID, issue.IssueVersion, string(body)); err != nil {
		return Issue{}, err
	}
	if input.Supersedes != "" {
		if _, err := c.saveIssueOutcome(predecessor, nil, input.ID); err != nil {
			return Issue{}, err
		}
	}
	return issue, c.Commit()
}

func (p *Project) Issues(id string) (Identity, []Issue, EditorialPolicy, error) {
	if id != "" && !catalogID.MatchString(id) {
		return Identity{}, nil, EditorialPolicy{}, sceneProblem(ErrIssueID, id, "supply a bare issue ID")
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, EditorialPolicy{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, EditorialPolicy{}, err
	}
	issues, err := tx.issues(id, false)
	if err != nil || id == "" {
		return identity, issues, EditorialPolicy{}, err
	}
	if len(issues) == 0 {
		return identity, nil, EditorialPolicy{}, sceneProblem(ErrIssueMissing, id, "choose an ID from cue issues")
	}
	if err := p.checkSelectedIssueEvidence(tx, &issues[0]); err != nil {
		return Identity{}, nil, EditorialPolicy{}, err
	}
	interview, err := tx.interview()
	return identity, issues, interview.Policy(), err
}

func (c *catalogTx) issues(id string, activeOnly bool) ([]Issue, error) {
	issues := []Issue{}
	if c == nil || !c.hasIssues {
		return issues, nil
	}
	rows, err := c.Query(`SELECT s.id, s.retired, i.version, i.body FROM review_issues AS i
		JOIN current_scenes AS s ON s.id = i.scene_id
		WHERE (? = '' OR i.id = ?) AND (NOT ? OR NOT s.retired) ORDER BY i.position`, id, id, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var issue Issue
		var scene, body string
		if err := rows.Scan(&scene, &issue.retired, &issue.IssueVersion, &body); err != nil {
			return nil, err
		}
		issue.Scene = ScenePrefix + scene
		if err := json.Unmarshal([]byte(body), &issue.issueInput); err != nil {
			return nil, err
		}
		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range issues {
		if err := c.readIssueEvents(&issues[i]); err != nil {
			return nil, err
		}
	}
	return issues, nil
}

func (c *catalogTx) requireIssue(id string) (Issue, error) {
	if !catalogID.MatchString(id) {
		return Issue{}, sceneProblem(ErrIssueID, id, "supply a bare issue ID")
	}
	issues, err := c.issues(id, false)
	if err != nil {
		return Issue{}, err
	}
	if len(issues) == 0 {
		return Issue{}, sceneProblem(ErrIssueMissing, IssuePrefix+id, "choose an ID from cue issues")
	}
	return issues[0], nil
}
