package project

import (
	"database/sql"
	"errors"
	"strings"
)

type Pronunciation struct {
	Term    string `json:"term"`
	Reading string `json:"reading"`
}

type SceneContext struct {
	SceneSummary
	SceneScript
	Brief          Brief            `json:"brief"`
	SourceText     string           `json:"source_text"`
	Voices         []Voice          `json:"voices"`
	Pronunciations []Pronunciation  `json:"pronunciations"`
	Strategy       string           `json:"strategy"`
	Guidance       string           `json:"guidance"`
	DirectionGuide string           `json:"direction_guide"`
	Readiness      string           `json:"readiness"`
	MissingInputs  []string         `json:"missing_inputs"`
	Review         []ReviewCoverage `json:"review"`
	Approvals      []ApprovalStatus `json:"approvals"`
	Budget         SpendBudget      `json:"-"`
	SpendAttempts  []SpendAttempt   `json:"-"`
}

func (p *Project) SceneContext(id string) (Identity, SceneContext, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, SceneContext{}, invalidSceneID(id)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, SceneContext{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, err := tx.scene(id)
	if err != nil {
		return Identity{}, SceneContext{}, err
	}
	scene, err := stored.document()
	if err != nil {
		return Identity{}, SceneContext{}, err
	}
	view := SceneContext{SceneSummary: scene.SceneSummary, SceneScript: scene.SceneScript, Voices: []Voice{}}
	if view.Brief, err = tx.brief(""); err != nil {
		return Identity{}, SceneContext{}, err
	}
	if view.Source != "" {
		err := tx.QueryRow(`SELECT body FROM sources WHERE id = ?`, strings.TrimPrefix(view.Source, sourcePrefix)).
			Scan(&view.SourceText)
		if err != nil {
			return Identity{}, SceneContext{}, err
		}
	}
	seen := make(map[string]bool)
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" || cue.Voice == "" || seen[cue.Voice] {
			continue
		}
		voice, err := tx.sceneVoice(cue.Voice)
		if err != nil {
			return Identity{}, SceneContext{}, err
		}
		view.Voices = append(view.Voices, voice)
		seen[cue.Voice] = true
	}
	if view.Pronunciations, err = tx.pronunciations(); err != nil {
		return Identity{}, SceneContext{}, err
	}
	strategy, err := tx.recordingStrategy()
	if err != nil {
		return Identity{}, SceneContext{}, err
	}
	view.Strategy = strategy.id()
	view.Guidance = strategy.Guidance
	view.DirectionGuide = strategy.directionGuide()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return identity, view, err
	}
	inspection := Inspection{Identity: identity, tx: tx, project: p}
	status, err := inspection.SceneStatus(id)
	if err != nil {
		return identity, view, err
	}
	if err := p.checkSceneReviewMedia(tx, &status); err != nil {
		return identity, view, err
	}
	view.Readiness, view.Review, view.Approvals = status.Readiness, status.Review, status.Approvals
	view.MissingInputs = []string{}
	if !scene.Retired {
		view.MissingInputs = append(view.MissingInputs, status.Blockers...)
		for _, review := range status.Review {
			if review.Unavailable {
				view.MissingInputs = append(view.MissingInputs, "Restore the exact retained audio for "+review.Ref+".")
			}
		}
	}
	if view.Budget, err = tx.spendBudget(); err != nil {
		return identity, view, err
	}
	view.SpendAttempts, err = tx.sceneSpendAttempts(id)
	return identity, view, err
}

const strategyChangesSchema = `
CREATE TABLE IF NOT EXISTS strategy_changes (
	position INTEGER PRIMARY KEY,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	strategy TEXT NOT NULL
) STRICT;`

func (c *catalogTx) recordingStrategy() (Strategy, error) {
	id, err := c.recordingStrategyID()
	if err != nil {
		return Strategy{}, err
	}
	return c.strategy(id)
}

func (c *catalogTx) recordingStrategyID() (string, error) {
	if c == nil || !c.versioned {
		return "", sql.ErrNoRows
	}
	var strategy string
	if c.hasStrategyChanges {
		err := c.QueryRow(`SELECT strategy FROM strategy_changes ORDER BY position DESC LIMIT 1`).Scan(&strategy)
		if !errors.Is(err, sql.ErrNoRows) {
			return strategy, err
		}
	}
	return c.frozenStrategy()
}

func (c *catalogTx) authoringStrategy() (string, error) {
	if c == nil {
		return "", nil
	}
	strategy, err := c.recordingStrategyID()
	if !errors.Is(err, sql.ErrNoRows) {
		return strategy, err
	}
	interview, err := c.interview()
	return interview.Answers["strategy"], err
}

func (c *catalogTx) frozenStrategy() (string, error) {
	var strategy string
	// The setup brief anchors strategy even after its Markdown is replaced.
	err := c.QueryRow(`SELECT json_extract(i.interview, '$.answers.strategy')
		FROM brief AS setup JOIN content_revisions AS b ON b.revision = setup.revision
		CROSS JOIN content_revisions AS i
		WHERE i.interview IS NOT NULL AND i.position <= b.position
		ORDER BY i.position DESC LIMIT 1`).Scan(&strategy)
	return strategy, err
}

func (c *catalogTx) pronunciations() ([]Pronunciation, error) {
	entries := []Pronunciation{}
	if c == nil || !c.hasSceneBook {
		return entries, nil
	}
	rows, err := c.Query(`SELECT term, reading FROM pronunciations ORDER BY term`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry Pronunciation
		if err := rows.Scan(&entry.Term, &entry.Reading); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
