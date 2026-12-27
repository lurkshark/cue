package project

import (
	"database/sql"
	"errors"
	"fmt"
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

var (
	ErrDocumentRef   = errors.New("unsupported document reference")
	ErrBriefFile     = errors.New("cannot read brief file")
	ErrInvalidBrief  = errors.New("invalid Markdown brief")
	ErrBriefBase     = errors.New("replacing the brief requires --base")
	ErrStaleBrief    = errors.New("brief base does not match the current project revision")
	ErrBriefRevision = errors.New("brief revision was not found")
)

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
	if c.hasBriefReplacements {
		var row *sql.Row
		if at == "" {
			row = c.QueryRow(`SELECT revision, body FROM brief_replacements ORDER BY position DESC LIMIT 1`)
		} else {
			row = c.QueryRow(`SELECT revision, body FROM brief_replacements WHERE revision = ?`, at)
		}
		if err := row.Scan(&brief.BriefRevision, &brief.Text); !errors.Is(err, sql.ErrNoRows) {
			return brief, err
		}
	}
	if err := c.QueryRow(`SELECT revision, body FROM brief WHERE id = 1`).Scan(&brief.BriefRevision, &brief.Text); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrBriefMissing
		}
		return Brief{}, err
	}
	if at != "" && at != brief.BriefRevision {
		return Brief{}, fmt.Errorf("%w %q", ErrBriefRevision, at)
	}
	return brief, nil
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
