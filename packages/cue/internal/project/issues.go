package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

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
	Action    string `json:"action"`
	Rationale string `json:"rationale"`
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
}

type Issue struct {
	issueInput
	Scene        string `json:"scene"`
	IssueVersion string `json:"issue_version"`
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
	err := requiredJSONFields(body, map[string]any{
		"id": &input.ID, "ref": &input.Ref, "audio_sha256": &input.AudioSHA256, "stage": &input.Stage,
		"start_ms": &input.StartMS, "end_ms": &input.EndMS, "expected": &input.Expected,
		"observed": &input.Observed, "evidence": &input.Evidence, "remedies": &remedies,
		"recommendation": &input.Recommendation, "tradeoffs": &tradeoffs,
	})
	if err != nil {
		return err
	}
	if !issueText(input.Expected, input.Observed, input.Evidence) {
		return errors.New("expected, observed, and evidence each require nonblank text")
	}
	if input.Stage != RawReviewStage {
		return errors.New("use stage raw with a retained take:ID")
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
		var remedy IssueRemedy
		if err := requiredJSONFields(body, map[string]any{"action": &remedy.Action, "rationale": &remedy.Rationale}); err != nil {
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
	take, err := tx.requireTake(input.Ref)
	if err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(err, input.Ref, "cite a retained take in "+storedScene.Ref)
	}
	if take.Scene != storedScene.Ref {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrInvalidIssue, take.Ref, "the take belongs to "+take.Scene)
	}
	if input.AudioSHA256 != take.Digest {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrReviewSource, take.Ref, "use the cited take's original digest")
	}
	if input.StartMS < 0 || input.EndMS <= input.StartMS {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueRange, take.Ref, "use whole milliseconds with 0 <= start_ms < end_ms")
	}
	if _, _, valid := take.WindowAtMS(input.StartMS, input.EndMS); !valid {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrIssueRange, take.Ref, "choose an interval containing at least one source frame")
	}
	if err := p.verifyOriginal(take); err != nil {
		return Identity{}, Issue{}, EditorialPolicy{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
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

func (c *catalogTx) saveIssue(sceneID string, input issueInput) (Issue, error) {
	issue := Issue{issueInput: input, Scene: ScenePrefix + sceneID}
	body, err := json.Marshal(input)
	if err != nil {
		return Issue{}, err
	}
	if !c.hasIssues {
		if _, err := c.Exec(issueSchema); err != nil {
			return Issue{}, err
		}
	} else {
		var existingScene, existingBody string
		err := c.QueryRow(`SELECT scene_id, version, body FROM review_issues WHERE id = ?`, input.ID).
			Scan(&existingScene, &issue.IssueVersion, &existingBody)
		switch {
		case err == nil:
			if existingScene != sceneID || existingBody != string(body) {
				return Issue{}, sceneProblem(ErrIssueConflict, input.ID, "choose a new ID for the new report")
			}
			return issue, nil
		case !errors.Is(err, sql.ErrNoRows):
			return Issue{}, err
		}
	}
	issue.IssueVersion = "issue_" + rand.Text()
	if _, err := c.Exec(`INSERT INTO review_issues (id, scene_id, version, body) VALUES (?, ?, ?, ?)`,
		input.ID, sceneID, issue.IssueVersion, string(body)); err != nil {
		return Issue{}, err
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
	interview, err := tx.interview()
	return identity, issues, interview.Policy(), err
}

func (c *catalogTx) issues(id string, activeOnly bool) ([]Issue, error) {
	issues := []Issue{}
	if c == nil || !c.hasIssues {
		return issues, nil
	}
	rows, err := c.Query(`SELECT s.id, i.version, i.body FROM review_issues AS i
		JOIN current_scenes AS s ON s.id = i.scene_id
		WHERE (? = '' OR i.id = ?) AND (NOT ? OR NOT s.retired) ORDER BY i.position`, id, id, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var issue Issue
		var scene, body string
		if err := rows.Scan(&scene, &issue.IssueVersion, &body); err != nil {
			return nil, err
		}
		issue.Scene = ScenePrefix + scene
		if err := json.Unmarshal([]byte(body), &issue.issueInput); err != nil {
			return nil, err
		}
		issues = append(issues, issue)
	}
	return issues, rows.Err()
}
