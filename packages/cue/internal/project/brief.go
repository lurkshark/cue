package project

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const briefRef = "brief"

const briefReplacementsSchema = `
CREATE TABLE IF NOT EXISTS brief_replacements (
	position INTEGER PRIMARY KEY,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	body TEXT NOT NULL
) STRICT`

const briefAnswerVersionsSchema = `
CREATE TABLE IF NOT EXISTS brief_answer_versions (
	revision TEXT PRIMARY KEY REFERENCES content_revisions(revision),
	body TEXT NOT NULL
) STRICT`

var (
	ErrDocumentRef   = errors.New("unsupported document reference")
	ErrBriefFile     = errors.New("cannot read brief file")
	ErrInvalidBrief  = errors.New("invalid Markdown brief")
	ErrBriefBase     = errors.New("replacing the brief requires --base")
	ErrStaleBrief    = errors.New("brief base does not match the current project revision")
	ErrBriefRevision = errors.New("brief revision was not found")
	ErrBriefAnswer   = errors.New("invalid brief answer")
)

type BriefVersion struct {
	Revision string `json:"revision"`
	Text     string `json:"text"`
}

func (v *Inspection) briefAnswer(field string) string {
	if field == "title" {
		return v.Title
	}
	if v.edits != nil {
		if answer, ok := v.edits.briefAnswers[field]; ok {
			return answer
		}
	}
	return v.answers[field]
}

func (v *Inspection) briefMissing() []string {
	missing := []string{}
	for _, field := range briefFields {
		if v.briefAnswer(field.key) == "" {
			missing = append(missing, field.key)
		}
	}
	return missing
}

func (v *Inspection) renderBrief() string {
	var text strings.Builder
	text.WriteString("# Production brief\n")
	for _, field := range briefFields {
		if answer := v.briefAnswer(field.key); answer != "" {
			fmt.Fprintf(&text, "\n## %s\n\n%s\n", field.label, answer)
		}
	}
	return text.String()
}

func (v *Inspection) BriefText() (string, error) {
	if v.edits != nil && v.edits.bible != nil {
		return *v.edits.bible, nil
	}
	return v.briefTextWithoutStagedReplacement()
}

func (v *Inspection) briefTextWithoutStagedReplacement() (string, error) {
	if v.tx != nil && v.tx.hasBriefReplacements {
		var text string
		err := v.tx.QueryRow(`SELECT body FROM brief_replacements ORDER BY position DESC LIMIT 1`).Scan(&text)
		if !errors.Is(err, sql.ErrNoRows) {
			return text, err
		}
	}
	return v.renderBrief(), nil
}

func (w *WorkingCopy) UpdateBrief(answers map[string]string) error {
	for _, field := range slices.Sorted(maps.Keys(answers)) {
		value := answers[field]
		if !slices.ContainsFunc(briefFields, func(known interviewField) bool { return known.key == field }) {
			return sceneProblem(ErrBriefAnswer, field, "choose title, audience, treatment, narrator, or sound")
		}
		if !validBriefText(value) {
			cause := ErrBriefAnswer
			if field == "title" {
				cause = ErrInvalidAnswers
			}
			return sceneProblem(cause, field, "supply a nonblank UTF-8 answer without NUL bytes")
		}
	}
	for field, value := range answers {
		if value == w.base.briefAnswer(field) {
			delete(w.edits.briefAnswers, field)
		} else {
			w.edits.briefAnswers[field] = value
		}
		if field == "title" {
			w.Title = value
		}
	}
	return nil
}

func (w *WorkingCopy) ReplaceBrief(text string) error {
	if !validBriefText(text) {
		return sceneProblem(ErrInvalidBrief, "text", "supply nonblank UTF-8 Markdown without NUL bytes")
	}
	baseline, err := w.briefTextWithoutStagedReplacement()
	if err != nil {
		return err
	}
	w.edits.bible = nil
	if text != baseline {
		w.edits.bible = new(text)
	}
	return nil
}

// Intake returns the story and brief prompts from the same content snapshot.
func (v *Inspection) Intake() (Question, error) {
	var source string
	if v.tx != nil && v.tx.hasSources {
		err := v.tx.QueryRow(`SELECT id FROM sources ORDER BY position LIMIT 1`).Scan(&source)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Question{}, err
		}
	}
	if source == "" {
		return Question{Field: "story", Question: "This project needs a story."}, nil
	}
	for _, field := range briefFields {
		if v.briefAnswer(field.key) == "" {
			return field.prompt(sourcePrefix + source), nil
		}
	}
	id, err := v.tx.authoringStrategy()
	if err != nil {
		return Question{}, err
	}
	if id == "" {
		return interviewFields[len(briefFields)].prompt(""), nil
	}
	return Question{Field: "ready", Question: "The production brief and strategy are ready."}, nil
}

type BriefReplacement struct {
	OldRevision string `json:"old_revision"`
	NewRevision string `json:"new_revision"`
}

func (p *Project) ImportBrief(path, ref, base string) (Identity, string, error) {
	if ref != briefRef {
		return Identity{}, "", fmt.Errorf("%w %q", ErrDocumentRef, ref)
	}
	if base == "" {
		return Identity{}, "", ErrBriefBase
	}
	data, err := readRegularFile(path)
	if err != nil {
		return Identity{}, "", fmt.Errorf("%w %q: %w", ErrBriefFile, path, err)
	}
	body := string(data)
	if !validBriefText(body) {
		return Identity{}, "", fmt.Errorf("%w %q: supply nonblank UTF-8 text without NUL bytes", ErrInvalidBrief, path)
	}

	// An immediate transaction keeps the base check and replacement together.
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, "", err
	}
	if tx == nil {
		return Identity{}, "", ErrBriefMissing
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, "", err
	}
	if base != identity.Revision {
		return Identity{}, "", fmt.Errorf("%w %s", ErrStaleBrief, identity.Revision)
	}
	current, err := tx.brief("")
	if err != nil {
		return Identity{}, "", err
	}
	if body == current.Text {
		return identity, current.BriefRevision, nil
	}
	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, "", err
	}
	if err := tx.saveBriefReplacement(identity.Revision, body); err != nil {
		return Identity{}, "", err
	}
	return identity, identity.Revision, tx.Commit()
}

func (c *catalogTx) saveBriefReplacement(revision, body string) error {
	if !c.hasBriefReplacements {
		if _, err := c.Exec(briefReplacementsSchema); err != nil {
			return err
		}
		c.hasBriefReplacements = true
	}
	_, err := c.Exec(`INSERT INTO brief_replacements (revision, body) VALUES (?, ?)`, revision, body)
	return err
}

func (c *catalogTx) saveBriefAnswers(revision, body string) error {
	if !c.hasBriefAnswers {
		if _, err := c.Exec(briefAnswerVersionsSchema); err != nil {
			return err
		}
		c.hasBriefAnswers = true
	}
	_, err := c.Exec(`INSERT INTO brief_answer_versions (revision, body) VALUES (?, ?)`, revision, body)
	return err
}

func (c *catalogTx) briefVersionsQuery() string {
	query := `SELECT revision, body FROM brief`
	if c.hasBriefReplacements {
		query += ` UNION ALL SELECT revision, body FROM brief_replacements`
	}
	if c.hasBriefAnswers {
		query += ` UNION ALL SELECT revision, body FROM brief_answer_versions`
	}
	return `SELECT b.revision, b.body FROM (` + query + `) AS b
		JOIN content_revisions AS r ON r.revision = b.revision`
}

func (c *catalogTx) visitBriefVersions(add func(BriefVersion) error) error {
	if c == nil || !c.versioned {
		return nil
	}
	rows, err := c.Query(c.briefVersionsQuery() + ` ORDER BY r.position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var version BriefVersion
		if err := rows.Scan(&version.Revision, &version.Text); err != nil {
			return err
		}
		if err := add(version); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (c *catalogTx) briefVersion() (string, error) {
	if c == nil || !c.versioned {
		return "", nil
	}
	var revision string
	query := `SELECT b.revision FROM (` + c.briefVersionsQuery() + ` ORDER BY r.position DESC LIMIT 1) AS b`
	err := c.QueryRow(query).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}

func validBriefText(body string) bool {
	return utf8.ValidString(body) && strings.IndexByte(body, 0) < 0 && strings.TrimSpace(body) != ""
}

func (p *Project) ShowBrief(at string) (Identity, Brief, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Brief{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	brief, err := tx.brief(at)
	if err != nil {
		return Identity{}, Brief{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, brief, err
}

func (c *catalogTx) brief(at string) (Brief, error) {
	var brief Brief
	if c == nil || !c.versioned {
		return brief, ErrBriefMissing
	}
	query := c.briefVersionsQuery()
	var row *sql.Row
	if at != "" {
		row = c.QueryRow(query+` WHERE b.revision = ?`, at)
	} else {
		row = c.QueryRow(query + ` ORDER BY r.position DESC LIMIT 1`)
	}
	err := row.Scan(&brief.BriefRevision, &brief.Text)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrBriefMissing
		if at != "" {
			err = fmt.Errorf("%w %q", ErrBriefRevision, at)
		}
	}
	return brief, err
}

func (p *Project) BriefHistory(ref string) (Identity, []BriefReplacement, error) {
	if ref != briefRef {
		return Identity{}, nil, fmt.Errorf("%w %q", ErrDocumentRef, ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx == nil {
		return Identity{}, nil, ErrBriefMissing
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	view := Inspection{tx: tx}
	history, err := view.BriefHistory()
	return identity, history, err
}

func (v *Inspection) BriefHistory() ([]BriefReplacement, error) {
	tx := v.tx
	if tx == nil || !tx.versioned {
		return nil, ErrBriefMissing
	}
	var previous string
	if err := tx.QueryRow(`SELECT revision FROM brief WHERE id = 1`).Scan(&previous); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrBriefMissing
		}
		return nil, err
	}
	history := []BriefReplacement{}
	if !tx.hasBriefReplacements {
		return history, nil
	}
	rows, err := tx.Query(`SELECT revision FROM brief_replacements ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		change := BriefReplacement{OldRevision: previous}
		if err := rows.Scan(&change.NewRevision); err != nil {
			return nil, err
		}
		history = append(history, change)
		previous = change.NewRevision
	}
	return history, rows.Err()
}
