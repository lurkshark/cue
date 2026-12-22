package project

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	openingID  = "01"
	OpeningRef = "scene:" + openingID
)

var (
	ErrSetupIncomplete = errors.New("production setup is incomplete")
	ErrBriefMissing    = errors.New("no frozen brief")
	ErrSceneMissing    = errors.New("scene is not in the catalog")
)

type Production struct {
	Identity
	Sources   []SourceSummary
	Scenes    []Scene
	Voices    []VoiceSummary
	Interview Interview
}

func (p Production) FirstSource() string {
	if len(p.Sources) == 0 {
		return ""
	}
	return p.Sources[0].Ref
}

type Scene struct {
	Ref    string `json:"ref"`
	Source string `json:"source"`
	Draft  bool   `json:"draft"`
}

type Brief struct {
	BriefRevision string `json:"brief_revision"`
	Text          string `json:"text"`
}

func (p *Project) Production() (Production, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Production{}, err
	}
	if tx == nil {
		return Production{Identity: p.initial, Sources: []SourceSummary{}, Scenes: []Scene{}, Voices: []VoiceSummary{}}, nil
	}
	defer tx.close()
	return tx.production(p.initial)
}

func (c *catalogTx) production(initial Identity) (Production, error) {
	var state Production
	var err error
	if state.Identity, err = c.identity(initial); err != nil {
		return Production{}, err
	}
	if state.Sources, err = c.sources(); err != nil {
		return Production{}, err
	}
	if state.Interview, err = c.interview(); err != nil {
		return Production{}, err
	}
	if state.Scenes, err = c.scenes(); err != nil {
		return Production{}, err
	}
	state.Voices, err = c.voices()
	return state, err
}

func (p Production) Bible() string {
	var text strings.Builder
	text.WriteString("# Production bible\n\n## Source\n\n")
	if source := p.FirstSource(); source != "" {
		fmt.Fprintf(&text, "`%s`\n", source)
	} else {
		text.WriteString("Awaiting a story import.\n")
	}
	for _, field := range interviewFields {
		value := p.Interview.Answers[field.key]
		if value == "" {
			value = "*Awaiting producer answer.*"
		}
		fmt.Fprintf(&text, "\n## %s\n\n%s\n", field.label, value)
	}
	return text.String()
}

func (p *Project) Setup() (Identity, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, err
	}
	missingSource := fmt.Errorf("%w: import a story first", ErrSetupIncomplete)
	if tx == nil {
		return Identity{}, missingSource
	}
	defer tx.close()
	state, err := tx.production(p.initial)
	if err != nil {
		return Identity{}, err
	}
	if len(state.Scenes) > 0 {
		return state.Identity, nil
	}
	ref := state.FirstSource()
	if ref == "" {
		return Identity{}, missingSource
	}
	if remaining := state.Interview.Remaining(ref); len(remaining) > 0 {
		keys := make([]string, 0, len(remaining))
		for _, question := range remaining {
			keys = append(keys, question.Field)
		}
		return Identity{}, fmt.Errorf("%w: answer %s", ErrSetupIncomplete, strings.Join(keys, ", "))
	}
	if err := tx.recordRevision(&state.Identity, nil); err != nil {
		return Identity{}, err
	}
	if _, err := tx.Exec(`INSERT INTO brief (id, revision, body) VALUES (1, ?, ?)`,
		state.Revision, state.Bible()); err != nil {
		return Identity{}, err
	}
	if _, err := tx.Exec(`INSERT INTO scenes (id, source_id, draft) VALUES (?, ?, 1)`,
		openingID, strings.TrimPrefix(ref, sourcePrefix)); err != nil {
		return Identity{}, err
	}
	return state.Identity, tx.Commit()
}

func (c *catalogTx) scenes() ([]Scene, error) {
	scenes := []Scene{}
	if !c.versioned {
		return scenes, nil
	}
	rows, err := c.Query(`SELECT 'scene:' || id, 'source:' || source_id, draft FROM scenes ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var scene Scene
		if err := rows.Scan(&scene.Ref, &scene.Source, &scene.Draft); err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	return scenes, rows.Err()
}

func (p *Project) ShowBrief() (Identity, Brief, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Brief{}, err
	}
	if tx == nil {
		return Identity{}, Brief{}, ErrBriefMissing
	}
	defer tx.close()
	if !tx.versioned {
		return Identity{}, Brief{}, ErrBriefMissing
	}
	var brief Brief
	err = tx.QueryRow(`SELECT revision, body FROM brief WHERE id = 1`).Scan(&brief.BriefRevision, &brief.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Brief{}, ErrBriefMissing
	}
	if err != nil {
		return Identity{}, Brief{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, brief, err
}

func (p *Project) ShowScene(ref string) (Identity, Scene, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Scene{}, err
	}
	missing := fmt.Errorf("%w: %s", ErrSceneMissing, ref)
	if tx == nil {
		return Identity{}, Scene{}, missing
	}
	defer tx.close()
	if !tx.versioned {
		return Identity{}, Scene{}, missing
	}
	scene := Scene{Ref: ref}
	err = tx.QueryRow(`SELECT 'source:' || source_id, draft FROM scenes WHERE id = ?`,
		strings.TrimPrefix(ref, "scene:")).Scan(&scene.Source, &scene.Draft)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Scene{}, missing
	}
	if err != nil {
		return Identity{}, Scene{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, scene, err
}
