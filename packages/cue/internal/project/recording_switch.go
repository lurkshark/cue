package project

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

const recordingSwitchSchema = `
CREATE TABLE IF NOT EXISTS recording_switches (
	revision TEXT PRIMARY KEY NOT NULL REFERENCES content_revisions(revision),
	scene_id TEXT NOT NULL,
	scene_revision TEXT NOT NULL,
	job TEXT NOT NULL,
	take_id TEXT NOT NULL,
	previous_take_id TEXT,
	action TEXT NOT NULL CHECK (action IN ('select', 'restore')),
	reason TEXT NOT NULL,
	name TEXT NOT NULL,
	from_name TEXT NOT NULL,
	FOREIGN KEY (scene_id, scene_revision) REFERENCES scene_documents(scene_id, revision),
	FOREIGN KEY (scene_id, job, take_id) REFERENCES recording_takes(scene_id, job, id),
	FOREIGN KEY (scene_id, job, previous_take_id) REFERENCES recording_takes(scene_id, job, id)
) STRICT;
CREATE INDEX IF NOT EXISTS recording_switches_scene ON recording_switches (scene_id, action);
CREATE VIEW IF NOT EXISTS scene_document_activations AS
	SELECT d.scene_id, d.revision AS scene_revision, r.position
	FROM scene_documents AS d JOIN content_revisions AS r ON r.revision = d.revision
	UNION ALL
	SELECT s.scene_id, s.scene_revision, r.position
	FROM recording_switches AS s JOIN content_revisions AS r ON r.revision = s.revision
	WHERE s.action = 'restore';
DROP VIEW current_scenes;
` + currentScenesView + `
JOIN scene_documents AS d ON d.scene_id = b.id AND d.revision = (
	SELECT scene_revision FROM scene_document_activations
	WHERE scene_id = b.id ORDER BY position DESC LIMIT 1
);`

var (
	ErrRecordingSwitch = errors.New("recording switch conflicts with the scene inputs")
	ErrSelectionReason = errors.New("selecting a recording requires a nonblank UTF-8 reason")
)

type RecordingSwitch struct {
	Action        string `json:"action"`
	Revision      string `json:"revision,omitempty"`
	Scene         string `json:"scene"`
	SceneRevision string `json:"scene_revision"`
	Job           string `json:"job"`
	Take          string `json:"take"`
	PreviousTake  string `json:"previous_take,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Name          string `json:"name,omitempty"`
	From          string `json:"from,omitempty"`
}

func (p *Project) SelectRecording(scene, ref, base, reason string) (Identity, RecordingSwitch, error) {
	id := strings.TrimPrefix(scene, ScenePrefix)
	if !catalogID.MatchString(id) {
		return Identity{}, RecordingSwitch{}, invalidSceneID(scene)
	}
	if strings.TrimSpace(reason) == "" || strings.ContainsRune(reason, 0) || !utf8.ValidString(reason) {
		return Identity{}, RecordingSwitch{}, sceneProblem(ErrSelectionReason, ScenePrefix+id, "supply the reason for selecting this take")
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if err := checkSceneBase(ScenePrefix+id, base, identity.Revision, true); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	stored, items, err := tx.sceneTakes(id)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	current, jobs, err := tx.switchDocument(stored, strategy)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return Identity{}, RecordingSwitch{}, sceneProblem(err, ref, "choose a retained take belonging to "+stored.Ref)
	}
	if take.Scene != stored.Ref || !slices.Contains(jobs, take.Job) {
		return Identity{}, RecordingSwitch{}, sceneProblem(ErrRecordingSwitch, ref, "choose a take for a current job in "+stored.Ref)
	}
	item := takeForSwitch(items, strings.TrimPrefix(take.Ref, TakePrefix))
	if err := tx.matchRecordingScript(id, item, current, stored.revision); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if err := p.verifySwitchAudio(take); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	event := RecordingSwitch{Action: "select", Scene: stored.Ref, SceneRevision: stored.revision,
		Job: take.Job, Take: take.Ref, Reason: reason}
	return p.commitRecordingSwitch(tx, identity, event, selections[id][take.Job], stored.revision)
}

func (p *Project) RestorePerformance(scene, name, from string) (Identity, RecordingSwitch, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, items, err := tx.sceneTakes(scene)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	destination, err := namedPerformance(items, name)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	origin, err := namedPerformance(items, from)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	id := strings.TrimPrefix(stored.Ref, ScenePrefix)
	if !origin.current || origin.sceneRevision != stored.revision || !stored.script.Valid {
		return Identity{}, RecordingSwitch{}, sceneProblem(ErrRecordingSwitch, from, "--from must identify the current scene document and selected performance")
	}
	if destination.sceneRevision == "" {
		return Identity{}, RecordingSwitch{}, sceneProblem(ErrSceneRevision, name, "the saved performance has no scene document revision")
	}
	saved, err := tx.sceneAt(id, destination.sceneRevision)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	// Confirm that --from still points to a usable document even when the
	// catalog contains an unreadable body at that revision.
	if stored.revision != saved.revision {
		if _, _, err := tx.switchDocument(stored, strategy); err != nil {
			return Identity{}, RecordingSwitch{}, err
		}
	}
	proposed, jobs, err := tx.switchDocument(saved, strategy)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	take, err := tx.take(destination.id)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if err := p.verifySwitchAudio(take); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if err := p.verifyAttachedRecordings(tx, proposed, saved.revision, jobs, items, selections[id]); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	event := RecordingSwitch{Action: "restore", Scene: stored.Ref, SceneRevision: saved.revision,
		Job: performanceJob, Take: TakePrefix + destination.id, Name: name, From: from}
	return p.commitRecordingSwitch(tx, identity, event, origin.id, stored.revision)
}

func namedPerformance(items []sceneTake, name string) (sceneTake, error) {
	for _, item := range items {
		if item.job == performanceJob && slices.ContainsFunc(item.names, func(saved PerformanceName) bool { return saved.Name == name }) {
			return item, nil
		}
	}
	return sceneTake{}, sceneProblem(ErrPerformanceMissing, name, "choose a name saved for a take of this scene")
}

func (c *catalogTx) switchDocument(stored storedScene, strategy Strategy) (Scene, []string, error) {
	switch {
	case stored.retired:
		return Scene{}, nil, sceneProblem(ErrSceneRetired, stored.Ref, "return the scene to active work before switching takes")
	case stored.Draft:
		return Scene{}, nil, sceneProblem(ErrSceneDraft, stored.Ref, "finish the scene document before switching takes")
	case !stored.script.Valid:
		return Scene{}, nil, sceneProblem(ErrSceneRevision, stored.Ref, "recover the scene document at "+stored.revision)
	case strategy.Layout == "":
		return Scene{}, nil, ErrBriefMissing
	}
	scene, err := stored.document()
	if err != nil {
		return Scene{}, nil, sceneProblem(ErrInvalidScene, stored.Ref, err.Error())
	}
	doc := sceneInput{SceneScript: scene.SceneScript, Source: scene.Source}
	if err := doc.validate(c, scene.Ref, true); err != nil {
		return Scene{}, nil, err
	}
	jobs, err := recordingJobs(scene, strategy)
	return scene, jobs, err
}

func takeForSwitch(items []sceneTake, id string) sceneTake {
	if index := slices.IndexFunc(items, func(item sceneTake) bool { return item.id == id }); index >= 0 {
		return items[index]
	}
	return sceneTake{id: id}
}

func (c *catalogTx) matchRecordingScript(id string, item sceneTake, scene Scene, revision string) error {
	ref := TakePrefix + item.id
	if item.sceneRevision == "" {
		return sceneProblem(ErrSceneRevision, ref, "recover the scene document recorded for this take")
	}
	if item.sceneRevision == revision {
		return nil
	}
	if item.job != performanceJob {
		// An isolated recording can follow its unchanged cue across script edits.
		stored, err := c.sceneAt(id, item.sceneRevision)
		if err != nil {
			return err
		}
		original, err := stored.document()
		if err != nil {
			return err
		}
		cue := timingCue(original.Cues, item.job)
		if isTimingSound(cue) && original.Source == scene.Source && reflect.DeepEqual(cue, timingCue(scene.Cues, item.job)) {
			return nil
		}
	}
	return sceneProblem(ErrRecordingSwitch, ref, "the retained take was recorded for different script inputs")
}

func (p *Project) verifyAttachedRecordings(tx *catalogTx, scene Scene, revision string, jobs []string, items []sceneTake, selected map[string]string) error {
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	// A saved performance replaces the performance job. Every attached
	// sound selection must still be usable for the restored scene.
	for _, item := range items {
		if item.job == performanceJob || selected[item.job] != item.id {
			continue
		}
		ref := TakePrefix + item.id
		if !slices.Contains(jobs, item.job) {
			return sceneProblem(ErrRecordingSwitch, ref, "the restored scene has no recording job "+item.job)
		}
		if err := tx.matchRecordingScript(id, item, scene, revision); err != nil {
			return err
		}
		take, err := tx.take(item.id)
		if err != nil {
			return err
		}
		if err := p.verifySwitchAudio(take); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) verifySwitchAudio(take Take) error {
	if err := p.verifyOriginal(take); err != nil {
		return sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	return nil
}

func (p *Project) commitRecordingSwitch(c *catalogTx, identity Identity, event RecordingSwitch, previousID, previousSceneRevision string) (Identity, RecordingSwitch, error) {
	if previousID != "" {
		event.PreviousTake = TakePrefix + previousID
	}
	if event.Take == event.PreviousTake && event.SceneRevision == previousSceneRevision {
		return identity, event, nil
	}
	if err := p.checkSwitchChoice(c, event); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	id := strings.TrimPrefix(event.Scene, ScenePrefix)
	if event.Job == performanceJob {
		if err := c.checkRegenerationSwitch(event); err != nil {
			return Identity{}, RecordingSwitch{}, err
		}
		edit, err := c.performanceEdit("scene_id", id)
		if err != nil {
			return Identity{}, RecordingSwitch{}, err
		}
		if edit != nil {
			return Identity{}, RecordingSwitch{}, sceneProblem(ErrRecordingSwitch, event.Scene,
				"the current performance edit "+edit.Ref+" depends on the selected take and scene")
		}
	}
	if !c.hasRecordingSwitches {
		if _, err := c.Exec(recordingSwitchSchema); err != nil {
			return Identity{}, RecordingSwitch{}, err
		}
	}
	if err := c.recordRevision(&identity, nil); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	event.Revision = identity.Revision
	takeID := strings.TrimPrefix(event.Take, TakePrefix)
	if _, err := c.Exec(`INSERT INTO raw_recordings (scene_id, job, take_id) VALUES (?, ?, ?)
		ON CONFLICT (scene_id, job) DO UPDATE SET take_id = excluded.take_id`, id, event.Job, takeID); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	if _, err := c.Exec(`INSERT INTO recording_switches
		(revision, scene_id, scene_revision, job, take_id, previous_take_id, action, reason, name, from_name)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?)`, event.Revision, id, event.SceneRevision, event.Job, takeID,
		previousID, event.Action, event.Reason, event.Name, event.From); err != nil {
		return Identity{}, RecordingSwitch{}, err
	}
	return identity, event, c.Commit()
}

func (c *catalogTx) recordingSwitchHistory(scene string) ([]RecordingSwitch, error) {
	if c == nil || !c.hasRecordingSwitches {
		return nil, nil
	}
	rows, err := c.Query(`SELECT s.action, s.revision, s.scene_revision, s.job, 'take:' || s.take_id,
		COALESCE('take:' || s.previous_take_id, ''), s.reason, s.name, s.from_name
		FROM recording_switches AS s JOIN content_revisions AS r ON r.revision = s.revision
		WHERE s.scene_id = ? ORDER BY r.position`, strings.TrimPrefix(scene, ScenePrefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []RecordingSwitch
	for rows.Next() {
		event := RecordingSwitch{Scene: scene}
		if err := rows.Scan(&event.Action, &event.Revision, &event.SceneRevision, &event.Job, &event.Take,
			&event.PreviousTake, &event.Reason, &event.Name, &event.From); err != nil {
			return nil, err
		}
		history = append(history, event)
	}
	return history, rows.Err()
}
