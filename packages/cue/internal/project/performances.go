package project

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	currentPerformance = "current"
	editedPerformance  = "edited"
)

const performanceNamesSchema = `
CREATE TABLE IF NOT EXISTS performance_names (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL,
	job TEXT NOT NULL CHECK (job = 'performance'),
	take_id TEXT NOT NULL,
	name TEXT NOT NULL,
	reason TEXT NOT NULL,
	UNIQUE (scene_id, name),
	FOREIGN KEY (scene_id, job, take_id) REFERENCES recording_takes(scene_id, job, id)
) STRICT`

const editNamesSchema = `
CREATE TABLE IF NOT EXISTS performance_edit_names (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	edit_ref TEXT NOT NULL REFERENCES performance_edits(ref),
	name TEXT NOT NULL,
	reason TEXT NOT NULL,
	UNIQUE (scene_id, name)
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
	Scene     string                   `json:"scene"`
	Current   string                   `json:"current"`
	Earlier   []Performance            `json:"earlier"`
	Matching  []Performance            `json:"matching"`
	Auditions []Performance            `json:"auditions"`
	SoundJobs []Performance            `json:"sound_jobs"`
	Edits     []PerformanceEditHistory `json:"edits"`
}

type editName struct {
	PerformanceName
	ref string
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
	id := strings.TrimPrefix(stored.Ref, ScenePrefix)
	names, err := tx.editNames(id)
	if err != nil {
		return PerformanceCatalog{}, err
	}
	history, err := tx.performanceEditHistory(id, names)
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
		Matching: []Performance{}, Auditions: []Performance{}, SoundJobs: []Performance{}, Edits: history}
	for i, item := range items {
		take := takes[i]
		row := item.summary(take, p.verifyOriginal(take) == nil)
		if item.current {
			result.Current = item.ref
		}
		switch {
		case take.isAudition():
			result.Auditions = append(result.Auditions, row)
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
	id := strings.TrimPrefix(stored.Ref, ScenePrefix)
	names, err := tx.editNames(id)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	saved := PerformanceName{Name: name, Reason: reason}
	if ref == editedPerformance {
		return p.keepPerformanceEdit(tx, id, items, names, saved)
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
	if slices.ContainsFunc(names, func(n editName) bool { return n.Name == name }) {
		return Identity{}, Performance{}, performanceNameConflict(name)
	}
	for _, existing := range items {
		if i := slices.IndexFunc(existing.names, func(n PerformanceName) bool { return n.Name == name }); i >= 0 {
			if existing.id == item.id && existing.names[i] == saved {
				return identity, item.summary(take, true), nil
			}
			return Identity{}, Performance{}, performanceNameConflict(name)
		}
	}
	if !tx.hasPerformanceNames {
		if _, err := tx.Exec(performanceNamesSchema); err != nil {
			return Identity{}, Performance{}, err
		}
	}
	// The take and its historical document already live in immutable project history.
	if _, err := tx.Exec(`INSERT INTO performance_names (scene_id, job, take_id, name, reason) VALUES (?, ?, ?, ?, ?)`,
		id, item.job, item.id, name, reason); err != nil {
		return Identity{}, Performance{}, err
	}
	item.names = append(item.names, saved)
	return identity, item.summary(take, true), tx.Commit()
}

func performanceNameConflict(name string) error {
	return sceneProblem(ErrPerformanceConflict, name, "choose a new name for a different performance or reason")
}

func (p *Project) keepPerformanceEdit(tx *catalogTx, scene string, takes []sceneTake, names []editName, saved PerformanceName) (Identity, Performance, error) {
	edit, err := tx.performanceEdit("scene_id", scene)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	if edit == nil {
		return Identity{}, Performance{}, sceneProblem(ErrPerformanceMissing, editedPerformance, "commit a scene edit before keeping it")
	}
	for _, take := range takes {
		if slices.ContainsFunc(take.names, func(n PerformanceName) bool { return n.Name == saved.Name }) {
			return Identity{}, Performance{}, performanceNameConflict(saved.Name)
		}
	}
	alreadySaved := false
	resultNames := []PerformanceName{}
	for _, name := range names {
		if name.Name == saved.Name {
			if name.ref != edit.Ref || name.PerformanceName != saved {
				return Identity{}, Performance{}, performanceNameConflict(saved.Name)
			}
			alreadySaved = true
		}
		if name.ref == edit.Ref {
			resultNames = append(resultNames, name.PerformanceName)
		}
	}
	take, err := tx.performanceEditTake(*edit)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	source := editedReviewSource(edit, take)
	if err := p.verifyReviewSource(source); err != nil {
		return Identity{}, Performance{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Performance{}, err
	}
	result := Performance{Ref: edit.Ref, Take: take.Ref, Job: take.Job, Digest: edit.Digest,
		Origin: EditReviewStage, SourcePath: take.SourcePath, Available: true, DurationMS: source.DurationMS, Names: resultNames}
	if alreadySaved {
		return identity, result, nil
	}
	if !tx.hasEditNames {
		if _, err := tx.Exec(editNamesSchema); err != nil {
			return Identity{}, Performance{}, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO performance_edit_names (scene_id, edit_ref, name, reason) VALUES (?, ?, ?, ?)`,
		scene, edit.Ref, saved.Name, saved.Reason); err != nil {
		return Identity{}, Performance{}, err
	}
	result.Names = append(result.Names, saved)
	return identity, result, tx.Commit()
}

// ComparisonSources resolves all selectors against the same scene and catalog revision.
func (p *Project) ComparisonSources(scene string, refs []string, savedOnly bool) (Identity, []ReviewSource, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, items, err := tx.sceneTakes(scene)
	if err != nil {
		return Identity{}, nil, err
	}
	names, err := tx.editNames(strings.TrimPrefix(stored.Ref, ScenePrefix))
	if err != nil {
		return Identity{}, nil, err
	}
	edits := make(map[string]string, len(names))
	for _, name := range names {
		edits[name.Name] = name.ref
	}
	sources := make([]ReviewSource, 0, len(refs))
	for _, ref := range refs {
		if !savedOnly && strings.HasPrefix(ref, TakePrefix) {
			take, err := tx.requireTake(ref)
			if err != nil || take.Scene != stored.Ref || take.Job != performanceJob {
				return Identity{}, nil, sceneProblem(ErrPerformanceMissing, ref, "choose a performance from "+stored.Ref)
			}
			sources = append(sources, rawReviewSource(take))
			continue
		}
		if editRef, ok := edits[ref]; ok {
			_, err := resolvePerformance(items, ref, false)
			if !errors.Is(err, ErrPerformanceMissing) {
				return Identity{}, nil, sceneProblem(ErrPerformanceAmbiguous, ref, "the short reference and saved name identify different performances")
			}
			source, err := tx.reviewSource(editRef)
			if err != nil {
				return Identity{}, nil, err
			}
			if source.Scene != stored.Ref {
				return Identity{}, nil, sceneProblem(ErrReviewSource, editRef, "the saved edit belongs to a different scene")
			}
			sources = append(sources, source)
			continue
		}
		item, err := resolvePerformance(items, ref, savedOnly)
		if err != nil {
			return Identity{}, nil, err
		}
		take, err := tx.take(item.id)
		if err != nil {
			return Identity{}, nil, err
		}
		sources = append(sources, rawReviewSource(take))
	}
	identity, err := tx.identity(p.initial)
	return identity, sources, err
}

func (c *catalogTx) editNames(scene string) ([]editName, error) {
	if !c.hasEditNames {
		return nil, nil
	}
	rows, err := c.Query(`SELECT edit_ref, name, reason FROM performance_edit_names WHERE scene_id = ? ORDER BY position`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []editName
	for rows.Next() {
		var name editName
		if err := rows.Scan(&name.ref, &name.Name, &name.Reason); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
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
	if c.hasProviderRecordings {
		revision = `COALESCE((SELECT scene_revision FROM provider_recording_takes WHERE take_id = t.id), ` + revision + `)`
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
