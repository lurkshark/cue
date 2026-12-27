package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

const sceneBookSchema = `
CREATE TABLE IF NOT EXISTS scene_book (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE
) STRICT;
CREATE TABLE IF NOT EXISTS scene_documents (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	source_id TEXT REFERENCES sources(id),
	draft INTEGER NOT NULL CHECK (draft IN (0, 1)),
	script TEXT,
	UNIQUE (scene_id, revision)
) STRICT;
CREATE INDEX IF NOT EXISTS scene_documents_latest ON scene_documents (scene_id, position DESC);
CREATE TABLE IF NOT EXISTS scene_membership (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	action TEXT NOT NULL CHECK (action IN ('retire', 'restore')),
	reason TEXT NOT NULL,
	UNIQUE (scene_id, revision)
) STRICT;
CREATE INDEX IF NOT EXISTS scene_membership_latest ON scene_membership (scene_id, position DESC);
CREATE TABLE IF NOT EXISTS pronunciations (
	term TEXT PRIMARY KEY NOT NULL,
	reading TEXT NOT NULL
) STRICT;` + currentScenesView + `
JOIN scene_documents AS d ON d.position = (SELECT position FROM scene_documents
	WHERE scene_id = b.id ORDER BY position DESC LIMIT 1);`

const currentScenesView = `
CREATE VIEW IF NOT EXISTS current_scenes AS
SELECT b.position, b.id, COALESCE('source:' || d.source_id, '') AS source, d.draft, d.script,
	COALESCE((SELECT action = 'retire' FROM scene_membership
		WHERE scene_id = b.id ORDER BY position DESC LIMIT 1), 0) AS retired,
	d.revision AS document_revision
FROM scene_book AS b
`

func (c *catalogTx) ensureSceneBook() error {
	if c.hasSceneBook {
		return nil
	}
	if err := c.ensureSchema(); err != nil {
		return err
	}
	if _, err := c.Exec(sceneBookSchema); err != nil {
		return err
	}
	if c.legacyScenes {
		// Earlier versions stored only the setup-created opening draft.
		if _, err := c.Exec(`
			INSERT INTO scene_book (id) SELECT id FROM scenes ORDER BY id;
			INSERT INTO scene_documents (scene_id, revision, source_id, draft)
				SELECT s.id, b.revision, s.source_id, s.draft FROM scenes AS s CROSS JOIN brief AS b;
			DROP TABLE scenes;`); err != nil {
			return err
		}
		c.legacyScenes = false
	}
	c.hasSceneBook = true
	return nil
}

func (c *catalogTx) appendScene(id, revision, source string, draft bool, script *string) error {
	if _, err := c.Exec(`INSERT INTO scene_book (id) VALUES (?)`, id); err != nil {
		return err
	}
	return c.saveSceneDocument(id, revision, source, draft, script)
}

func (c *catalogTx) saveSceneDocument(id, revision, source string, draft bool, script *string) error {
	_, err := c.Exec(`INSERT INTO scene_documents (scene_id, revision, source_id, draft, script)
		VALUES (?, ?, NULLIF(?, ''), ?, ?)`, id, revision, strings.TrimPrefix(source, sourcePrefix), draft, script)
	return err
}

func (c *catalogTx) saveSceneMembership(id, revision, action, reason string) error {
	_, err := c.Exec(`INSERT INTO scene_membership (scene_id, revision, action, reason)
		VALUES (?, ?, ?, ?)`, id, revision, action, reason)
	return err
}

func (c *catalogTx) scenes() (active, retired []SceneStatus, err error) {
	active, retired = []SceneStatus{}, []SceneStatus{}
	var query string
	switch {
	case c.hasSceneBook:
		query = `SELECT id, source, draft, script, retired FROM current_scenes ORDER BY position`
	case c.legacyScenes:
		query = `SELECT id, 'source:' || source_id, draft, NULL, 0 FROM scenes ORDER BY id`
	default:
		return active, retired, nil
	}
	strategy, selections, err := c.recordingState()
	if err != nil {
		return nil, nil, err
	}
	rows, err := c.Query(query)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var scene storedScene
		if err := rows.Scan(&id, &scene.Source, &scene.Draft, &scene.script, &scene.retired); err != nil {
			return nil, nil, err
		}
		scene.Ref = ScenePrefix + id
		doc, err := scene.document()
		if err != nil {
			return nil, nil, err
		}
		status, err := c.sceneStatus(doc, strategy, selections[id], stagedPerformance{})
		if err != nil {
			return nil, nil, err
		}
		if scene.retired {
			retired = append(retired, status)
		} else {
			active = append(active, status)
		}
	}
	return active, retired, rows.Err()
}

type storedScene struct {
	SceneSummary
	script   sql.NullString
	retired  bool
	revision string
}

func (c *catalogTx) activeSceneDocuments(includeDrafts bool) ([]Scene, error) {
	records, err := c.orderedScenes(includeDrafts, false)
	if err != nil {
		return nil, err
	}
	var scenes []Scene
	for _, stored := range records {
		scene, err := stored.document()
		if err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	return scenes, nil
}

func (c *catalogTx) orderedScenes(includeDrafts, includeRetired bool) ([]storedScene, error) {
	var query string
	args := []any{includeDrafts, includeRetired}
	switch {
	case c == nil:
		return nil, nil
	case c.hasRecordingSwitches:
		query = `SELECT id, source, draft, script, retired, document_revision FROM current_scenes
			WHERE (? OR NOT draft) AND (? OR NOT retired) ORDER BY position`
	case c.hasSceneBook:
		query = `SELECT id, source, draft, script, retired, (
			SELECT revision FROM scene_documents WHERE scene_id = s.id ORDER BY position DESC LIMIT 1
		) FROM current_scenes AS s WHERE (? OR NOT draft) AND (? OR NOT retired) ORDER BY position`
	case c.legacyScenes:
		query = `SELECT s.id, 'source:' || s.source_id, s.draft, NULL, 0, b.revision
			FROM scenes AS s CROSS JOIN brief AS b WHERE (? OR NOT s.draft) ORDER BY s.id`
		args = args[:1]
	default:
		return nil, nil
	}
	rows, err := c.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var scenes []storedScene
	for rows.Next() {
		var id string
		var stored storedScene
		if err := rows.Scan(&id, &stored.Source, &stored.Draft, &stored.script, &stored.retired, &stored.revision); err != nil {
			return nil, err
		}
		stored.Ref = ScenePrefix + id
		scenes = append(scenes, stored)
	}
	return scenes, rows.Err()
}

func (c *catalogTx) scene(id string) (storedScene, error) {
	ref := ScenePrefix + id
	scene := storedScene{SceneSummary: SceneSummary{Ref: ref}}
	var err error
	switch {
	case c == nil:
		err = sql.ErrNoRows
	case c.hasRecordingSwitches:
		err = c.QueryRow(`SELECT source, draft, script, retired, document_revision FROM current_scenes WHERE id = ?`, id).
			Scan(&scene.Source, &scene.Draft, &scene.script, &scene.retired, &scene.revision)
	case c.hasSceneBook:
		err = c.QueryRow(`SELECT source, draft, script, retired, (
			SELECT revision FROM scene_documents WHERE scene_id = s.id ORDER BY position DESC LIMIT 1
		) FROM current_scenes AS s WHERE id = ?`, id).
			Scan(&scene.Source, &scene.Draft, &scene.script, &scene.retired, &scene.revision)
	case c.legacyScenes:
		err = c.QueryRow(`SELECT 'source:' || s.source_id, s.draft, b.revision
			FROM scenes AS s CROSS JOIN brief AS b WHERE s.id = ?`, id).
			Scan(&scene.Source, &scene.Draft, &scene.revision)
	default:
		err = sql.ErrNoRows
	}
	if errors.Is(err, sql.ErrNoRows) {
		return storedScene{}, sceneProblem(ErrSceneMissing, ref, "no scene has this reference")
	}
	return scene, err
}

func (c *catalogTx) sceneAt(id, revision string) (storedScene, error) {
	scene, err := c.scene(id)
	if err != nil || revision == "" || scene.revision == revision {
		return scene, err
	}
	if !c.hasSceneBook {
		return storedScene{}, sceneProblem(ErrSceneRevision, scene.Ref, "no document at "+revision)
	}
	expression := "?"
	args := []any{id, revision}
	if c.hasRecordingSwitches {
		expression = `COALESCE((SELECT scene_revision FROM recording_switches
			WHERE revision = ? AND scene_id = ? AND action = 'restore'), ?)`
		args = []any{id, revision, id, revision}
	}
	err = c.QueryRow(`SELECT COALESCE('source:' || source_id, ''), draft, script, revision
		FROM scene_documents WHERE scene_id = ? AND revision = `+expression, args...).
		Scan(&scene.Source, &scene.Draft, &scene.script, &scene.revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = sceneProblem(ErrSceneRevision, scene.Ref, "no document at "+revision)
	}
	return scene, err
}

func (s storedScene) document() (Scene, error) {
	scene := Scene{SceneSummary: s.SceneSummary, Retired: s.retired}
	if !s.script.Valid {
		return scene, nil
	}
	err := json.Unmarshal([]byte(s.script.String), &scene.SceneScript)
	return scene, err
}

func (c *catalogTx) sceneHistory(id string) ([]SceneEvent, error) {
	history := []SceneEvent{}
	if !c.hasSceneBook {
		return history, nil
	}
	rows, err := c.Query(`SELECT action, revision, reason FROM scene_membership WHERE scene_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var event SceneEvent
		if err := rows.Scan(&event.Action, &event.Revision, &event.Reason); err != nil {
			return nil, err
		}
		history = append(history, event)
	}
	return history, rows.Err()
}
