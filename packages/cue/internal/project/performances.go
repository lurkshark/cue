package project

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const currentPerformance = "current"

const performanceNamesSchema = `
CREATE TABLE performance_names (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL,
	job TEXT NOT NULL CHECK (job = 'performance'),
	take_id TEXT NOT NULL,
	name TEXT NOT NULL,
	reason TEXT NOT NULL,
	UNIQUE (scene_id, name),
	FOREIGN KEY (scene_id, job, take_id) REFERENCES recording_takes(scene_id, job, id)
) STRICT`

var (
	ErrPerformanceMissing   = errors.New("performance reference was not found")
	ErrPerformanceAmbiguous = errors.New("performance reference is ambiguous")
	ErrPerformanceName      = errors.New("invalid performance name")
	ErrPerformanceReason    = errors.New("keeping a performance requires a nonblank UTF-8 reason")
	ErrPerformanceConflict  = errors.New("performance name is already in use")
)

type PerformanceName struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type Performance struct {
	Ref           string            `json:"ref"`
	Take          string            `json:"take"`
	Job           string            `json:"job"`
	Digest        string            `json:"digest"`
	Origin        string            `json:"origin"`
	SourcePath    string            `json:"source_path"`
	Available     bool              `json:"available"`
	DurationMS    int64             `json:"duration_ms"`
	SceneRevision string            `json:"scene_revision,omitempty"`
	Names         []PerformanceName `json:"names"`
}

type PerformanceCatalog struct {
	Identity
	Scene     string        `json:"scene"`
	Current   string        `json:"current"`
	Earlier   []Performance `json:"earlier"`
	Matching  []Performance `json:"matching"`
	Auditions []Performance `json:"auditions"`
	SoundJobs []Performance `json:"sound_jobs"`
}

type sceneTake struct {
	id, ref, job, sceneRevision string
	current                     bool
	names                       []PerformanceName
}

func (t sceneTake) summary(take Take, available bool) Performance {
	return Performance{
		Ref: t.ref, Take: take.Ref, Job: take.Job, Digest: take.Digest,
		Origin: take.Origin, SourcePath: take.SourcePath, Available: available,
		DurationMS: take.DurationMS, SceneRevision: t.sceneRevision, Names: t.names,
	}
}

func (p *Project) Performances(scene string) (PerformanceCatalog, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return PerformanceCatalog{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, items, err := tx.sceneTakes(scene)
	if err != nil {
		return PerformanceCatalog{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return PerformanceCatalog{}, err
	}
	takes := make([]Take, len(items))
	for i, item := range items {
		takes[i], err = tx.take(item.id)
		if err != nil {
			return PerformanceCatalog{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return PerformanceCatalog{}, err
	}

	result := PerformanceCatalog{Identity: identity, Scene: stored.Ref, Earlier: []Performance{},
		Matching: []Performance{}, Auditions: []Performance{}, SoundJobs: []Performance{}}
	for i, item := range items {
		take := takes[i]
		row := item.summary(take, p.verifyOriginal(take) == nil)
		if item.current {
			result.Current = item.ref
		}
		switch {
		case item.job != performanceJob:
			result.SoundJobs = append(result.SoundJobs, row)
		case item.sceneRevision != "" && item.sceneRevision == stored.revision:
			result.Matching = append(result.Matching, row)
		default:
			result.Earlier = append(result.Earlier, row)
		}
	}
	return result, nil
}

func (p *Project) KeepPerformance(scene, name, ref, reason string) (Identity, Performance, error) {
	if name == currentPerformance || strings.HasPrefix(name, "--") || strings.ContainsAny(name, ":\x00") ||
		!utf8.ValidString(name) || strings.TrimSpace(name) == "" {
		return Identity{}, Performance{}, sceneProblem(ErrPerformanceName, name, "choose a name usable as a comparison selector")
	}
	if !utf8.ValidString(reason) || strings.TrimSpace(reason) == "" || strings.ContainsRune(reason, 0) {
		return Identity{}, Performance{}, sceneProblem(ErrPerformanceReason, name, "supply a nonblank reason")
	}

	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, items, err := tx.sceneTakes(scene)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	item, err := resolvePerformance(items, ref, false)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	take, err := tx.take(item.id)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	if err := p.verifyOriginal(take); err != nil {
		return Identity{}, Performance{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	saved := PerformanceName{Name: name, Reason: reason}
	for _, existing := range items {
		if i := slices.IndexFunc(existing.names, func(n PerformanceName) bool { return n.Name == name }); i >= 0 {
			if existing.id == item.id && existing.names[i] == saved {
				return identity, item.summary(take, true), nil
			}
			return Identity{}, Performance{}, sceneProblem(ErrPerformanceConflict, name, "choose a new name for a different take or reason")
		}
	}
	if !tx.hasPerformanceNames {
		if _, err := tx.Exec(performanceNamesSchema); err != nil {
			return Identity{}, Performance{}, err
		}
	}
	// The take and its historical document already live in immutable project history.
	if _, err := tx.Exec(`INSERT INTO performance_names (scene_id, job, take_id, name, reason) VALUES (?, ?, ?, ?, ?)`,
		strings.TrimPrefix(stored.Ref, ScenePrefix), item.job, item.id, name, reason); err != nil {
		return Identity{}, Performance{}, err
	}
	item.names = append(item.names, saved)
	return identity, item.summary(take, true), tx.Commit()
}

// ComparisonTakes resolves all selectors against the same scene and catalog revision.
func (p *Project) ComparisonTakes(scene string, refs []string, savedOnly bool) (Identity, []Take, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	_, items, err := tx.sceneTakes(scene)
	if err != nil {
		return Identity{}, nil, err
	}
	takes := make([]Take, 0, len(refs))
	for _, ref := range refs {
		item, err := resolvePerformance(items, ref, savedOnly)
		if err != nil {
			return Identity{}, nil, err
		}
		take, err := tx.take(item.id)
		if err != nil {
			return Identity{}, nil, err
		}
		takes = append(takes, take)
	}
	identity, err := tx.identity(p.initial)
	return identity, takes, err
}

func resolvePerformance(items []sceneTake, ref string, savedOnly bool) (sceneTake, error) {
	var match sceneTake
	var saved bool
	for _, item := range items {
		if item.job != performanceJob {
			continue
		}
		named := slices.ContainsFunc(item.names, func(n PerformanceName) bool { return n.Name == ref })
		if !named && item.ref != ref && !(item.current && ref == currentPerformance) {
			continue
		}
		if match.id != "" {
			return sceneTake{}, sceneProblem(ErrPerformanceAmbiguous, ref, "the short reference and saved name identify different takes")
		}
		match, saved = item, named
	}
	if match.id == "" || savedOnly && !saved {
		return sceneTake{}, sceneProblem(ErrPerformanceMissing, ref, "choose an available performance from cue takes SCENE")
	}
	return match, nil
}

func (c *catalogTx) sceneTakes(scene string) (storedScene, []sceneTake, error) {
	id := strings.TrimPrefix(scene, ScenePrefix)
	if !catalogID.MatchString(id) {
		return storedScene{}, nil, invalidSceneID(scene)
	}
	stored, err := c.scene(id)
	if err != nil || !c.hasRecordings {
		return stored, nil, err
	}
	items, err := c.recordedSceneTakes(id)
	if err != nil {
		return storedScene{}, nil, err
	}
	return stored, items, c.loadPerformanceNames(id, items)
}

func (c *catalogTx) recordedSceneTakes(scene string) ([]sceneTake, error) {
	// Take provenance follows the document active at import, including a
	// historical document reactivated by a named restoration.
	revision := `(
		SELECT d.revision FROM scene_documents AS d
		JOIN content_revisions AS authored ON authored.revision = d.revision
		WHERE d.scene_id = t.scene_id AND authored.position < imported.position
		ORDER BY d.position DESC LIMIT 1
	)`
	if c.hasRecordingSwitches {
		revision = `(
			SELECT scene_revision FROM scene_document_activations
			WHERE scene_id = t.scene_id AND position < imported.position
			ORDER BY position DESC LIMIT 1
		)`
	}
	rows, err := c.Query(`SELECT t.id, t.job, r.take_id IS NOT NULL, COALESCE(`+revision+`, '')
	FROM recording_takes AS t
	JOIN content_revisions AS imported ON imported.revision = t.revision
	LEFT JOIN raw_recordings AS r ON r.scene_id = t.scene_id AND r.job = 'performance' AND r.take_id = t.id
	WHERE t.scene_id = ? ORDER BY imported.position`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []sceneTake
	for rows.Next() {
		item := sceneTake{ref: "t" + strconv.Itoa(len(items)+1), names: []PerformanceName{}}
		if err := rows.Scan(&item.id, &item.job, &item.current, &item.sceneRevision); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (c *catalogTx) loadPerformanceNames(scene string, items []sceneTake) error {
	if !c.hasPerformanceNames {
		return nil
	}
	byID := make(map[string]*sceneTake, len(items))
	for i := range items {
		byID[items[i].id] = &items[i]
	}
	rows, err := c.Query(`SELECT take_id, name, reason FROM performance_names WHERE scene_id = ? ORDER BY position`, scene)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var name PerformanceName
		if err := rows.Scan(&id, &name.Name, &name.Reason); err != nil {
			return err
		}
		if item := byID[id]; item != nil {
			item.names = append(item.names, name)
		}
	}
	return rows.Err()
}
