package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const takeSelectionPrefix = "take-selection:"

type takeSelection struct {
	Scene         string `json:"scene"`
	Job           string `json:"job"`
	Take          string `json:"take"`
	ScriptMatches bool   `json:"script_matches"`
}

func selectionRef(scene, job string) string { return takeSelectionPrefix + scene + ":" + job }

func (r *ChangeRun) recordingJob(id, job string, base bool) (InspectionScene, error) {
	scene, err := r.Scene(id, base, true)
	if err != nil {
		return scene, err
	}
	strategy, err := r.Strategy(base)
	if err != nil {
		return scene, err
	}
	jobs, err := recordingJobs(scene.Scene, strategy)
	if err == nil && !slices.Contains(jobs, job) {
		err = sceneProblem(ErrRecordingJob, job, "choose one of "+strings.Join(jobs, ", ")+" for "+scene.Ref)
	}
	return scene, err
}

func (r *ChangeRun) Take(id string, base bool) (Take, error) {
	ref := TakePrefix + strings.TrimPrefix(id, TakePrefix)
	if err := r.observe(ref); err != nil {
		return Take{}, err
	}
	if !base {
		for _, take := range r.work.edits.scriptTakes {
			if take.Ref == ref {
				return take, nil
			}
		}
	}
	return r.base.tx.requireTake(ref)
}

func (r *ChangeRun) takeSelection(scene, job string, base bool) (string, error) {
	ref := selectionRef(scene, job)
	if err := r.observe(ref); err != nil {
		return "", err
	}
	if !base {
		if selected, ok := r.work.edits.takeSelections[ref]; ok {
			return selected.Take, nil
		}
	}
	return r.base.tx.scriptTakeSelection(scene, job)
}

func (r *ChangeRun) SceneTake(id, job string, base bool) (Take, error) {
	if _, err := r.recordingJob(id, job, base); err != nil {
		return Take{}, err
	}
	selected, err := r.takeSelection(id, job, base)
	if err != nil || selected == "" {
		return Take{}, err
	}
	return r.Take(selected, base)
}

func (r *ChangeRun) SelectedTakes(id string, base bool) ([]Take, error) {
	scene, err := r.Scene(id, base, true)
	if err != nil {
		return nil, err
	}
	strategy, err := r.Strategy(base)
	if err != nil {
		return nil, err
	}
	jobs, err := recordingJobs(scene.Scene, strategy)
	if err != nil {
		return nil, err
	}
	var takes []Take
	for _, job := range jobs {
		selected, err := r.takeSelection(id, job, base)
		if err != nil {
			return nil, err
		}
		if selected != "" {
			take, err := r.Take(selected, base)
			if err != nil {
				return nil, err
			}
			takes = append(takes, take)
		}
	}
	return takes, nil
}

func (c *catalogTx) scriptTakeSelection(scene, job string) (string, error) {
	if c == nil || !c.hasRecordings {
		return "", nil
	}
	var id string
	err := c.QueryRow("SELECT take_id FROM raw_recordings WHERE scene_id = ? AND job = ?", scene, job).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return TakePrefix + id, err
}

func (r *ChangeRun) stageTakeSelection(id, job, ref string) {
	if r.work.edits.takeSelections == nil {
		r.work.edits.takeSelections = make(map[string]takeSelection)
	}
	r.work.edits.takeSelections[selectionRef(id, job)] = takeSelection{Scene: ScenePrefix + id, Job: job, Take: ref}
}

func (r *ChangeRun) AddTake(ctx context.Context, sceneID, job, id string, audio ScriptAudio, work *AudioWork) (Take, error) {
	scene, err := r.recordingJob(sceneID, job, false)
	if err != nil {
		return Take{}, err
	}
	if scene.Retired {
		return Take{}, sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before adding a take")
	}
	if id == "" {
		id = sceneID + ":" + job + ":" + strings.ToLower(rand.Text())
	}
	if !validTakeID(id) {
		return Take{}, fmt.Errorf("%w %q", ErrTakeID, id)
	}
	selected, err := r.takeSelection(sceneID, job, false)
	if err != nil {
		return Take{}, err
	}
	stored, err := r.Take(id, false)
	if err == nil && (stored.Scene != scene.Ref || stored.Job != job ||
		(audio.Source != nil && stored.Digest != audio.Facts.Digest)) {
		return Take{}, fmt.Errorf("%w at %s", ErrTakeConflict, stored.Ref)
	}
	if err != nil && !errors.Is(err, ErrTakeMissing) {
		return Take{}, err
	}
	ref := TakePrefix + id
	if stored.Ref != "" && audio.Source != nil {
		asset := assetForTake(stored)
		if r.audioStages[asset.name()] != "" {
			return stored, nil
		}
		repair, err := r.needsAudioRepair(ctx, asset)
		if err != nil {
			return Take{}, err
		}
		if !repair {
			r.observeAudio(asset)
			return stored, nil
		}
	}
	facts, stage, err := r.materializeAudio(ctx, ref, audio, true, true, work)
	if err != nil {
		return Take{}, err
	}
	if stored.Ref != "" {
		if stored.Digest != facts.Digest {
			r.storage.metadata.Remove(stage)
			return Take{}, fmt.Errorf("%w at %s", ErrTakeConflict, stored.Ref)
		}
		asset := assetForTake(stored)
		if r.audioStages[asset.name()] != "" {
			r.storage.metadata.Remove(stage)
			return stored, nil
		}
		repair, err := r.needsAudioRepair(ctx, asset)
		if repair {
			r.keepAudioRepair(asset, stage)
		} else {
			r.storage.metadata.Remove(stage)
			if err != nil {
				return Take{}, err
			}
			r.observeAudio(asset)
		}
		return stored, nil
	}
	take := Take{Ref: ref, Scene: scene.Ref, Job: job, Origin: "imported", SourcePath: audio.Origin.Path,
		Format: facts.Format, ProbeResult: takeFacts(facts), Script: scene.ScriptText()}
	asset := assetForTake(take)
	r.keepAudioStage(asset, stage)
	take.recordedScript, err = r.captureTakeScript(scene.Scene, job)
	if err != nil {
		return Take{}, err
	}
	if err := r.repairSharedAudio(ctx, asset); err != nil {
		return Take{}, err
	}
	r.work.edits.scriptTakes = append(r.work.edits.scriptTakes, take)
	if selected == "" {
		r.stageTakeSelection(sceneID, job, take.Ref)
	}
	return take, nil
}

func (r *ChangeRun) SelectTake(id, job string, take Take) error {
	scene, err := r.recordingJob(id, job, false)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before selecting a take")
	}
	if take.Scene != scene.Ref || take.Job != job {
		return sceneProblem(ErrRecordingJob, take.Ref, "choose a take recorded for "+scene.Ref+" "+job)
	}
	asset := assetForTake(take)
	if r.audioStages[asset.name()] == "" {
		r.observeAudio(asset)
	}
	selected, err := r.takeSelection(id, job, false)
	if err != nil || selected == take.Ref {
		return err
	}
	previous, err := r.base.tx.scriptTakeSelection(id, job)
	if err != nil {
		return err
	}
	if previous == take.Ref {
		delete(r.work.edits.takeSelections, selectionRef(id, job))
	} else {
		r.stageTakeSelection(id, job, take.Ref)
	}
	return nil
}

func (r *ChangeRun) AddSound(ctx context.Context, id string, audio ScriptAudio, work *AudioWork) (Sound, error) {
	ref, err := soundRef(id)
	if err != nil {
		return Sound{}, err
	}
	existing, err := r.Sound(id, false)
	if err == nil {
		asset := assetForSound(existing)
		if audio.Source != nil && audio.Facts.Digest != existing.SourceDigest && audio.Facts.Digest != asset.Digest {
			return Sound{}, soundConflict(existing.Ref)
		}
		repair, err := r.needsAudioRepair(ctx, asset)
		if err != nil {
			return Sound{}, err
		}
		if !repair || (r.audioStages[asset.name()] != "" && r.audioRepairs[asset.name()].Digest == "") {
			return Sound{}, soundConflict(existing.Ref)
		}
		facts, stage, err := r.materializeAudio(ctx, ref, audio, false, true, work)
		if err != nil {
			return Sound{}, err
		}
		if facts.Digest != asset.Digest {
			r.storage.metadata.Remove(stage)
			return Sound{}, soundConflict(existing.Ref)
		}
		r.keepAudioRepair(asset, stage)
		return existing, nil
	}
	if !errors.Is(err, ErrSoundMissing) {
		return Sound{}, err
	}
	facts, stage, err := r.materializeAudio(ctx, ref, audio, false, true, work)
	if err != nil {
		return Sound{}, err
	}
	sound := Sound{Ref: ref, Digest: facts.Digest, Frames: facts.Frames, Origin: audio.Origin,
		SourceDigest: audio.Facts.Digest, SourceSampleRate: audio.Facts.SampleRate, SourceEndFrame: audio.Facts.Frames}
	sound.setFormat()
	asset := assetForSound(sound)
	r.keepAudioStage(asset, stage)
	if err := r.repairSharedAudio(ctx, asset); err != nil {
		return Sound{}, err
	}
	r.work.edits.scriptSounds = append(r.work.edits.scriptSounds, sound)
	return sound, nil
}

func (r *ChangeRun) Sound(id string, base bool) (Sound, error) {
	ref, err := soundRef(strings.TrimPrefix(id, SoundPrefix))
	if err != nil {
		return Sound{}, err
	}
	if err := r.observe(ref); err != nil {
		return Sound{}, err
	}
	if !base {
		for _, sound := range r.work.edits.scriptSounds {
			if sound.Ref == ref {
				return sound, nil
			}
		}
	}
	return r.base.tx.scriptSound(ref)
}

func (c *catalogTx) scriptSound(ref string) (Sound, error) {
	sound, err := c.requireSound(ref)
	if err != nil {
		return sound, err
	}
	var origin []byte
	// The sidecar is independently optional for existing catalog sounds.
	var exists bool
	err = c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='script_sound_origins')`).Scan(&exists)
	if err != nil || !exists {
		return sound, err
	}
	err = c.QueryRow("SELECT origin FROM script_sound_origins WHERE ref = ?", ref).Scan(&origin)
	if errors.Is(err, sql.ErrNoRows) {
		return sound, nil
	}
	if err == nil {
		err = json.Unmarshal(origin, &sound.Origin)
	}
	return sound, err
}

func (r *ChangeRun) VisitTakes(base, observe bool, add func(Take) error) error {
	if observe {
		if err := r.observe("takes"); err != nil {
			return err
		}
	}
	if r.base.tx.hasRecordings {
		rows, err := r.base.tx.Query("SELECT id FROM recording_takes ORDER BY rowid")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			take, err := r.base.tx.take(id)
			if err != nil {
				return err
			}
			if err := add(take); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if !base {
		for _, take := range r.work.edits.scriptTakes {
			if err := add(take); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) VisitSounds(base, observe bool, add func(Sound) error) error {
	if observe {
		if err := r.observe("sounds"); err != nil {
			return err
		}
	}
	if r.base.tx.hasSounds {
		rows, err := r.base.tx.Query("SELECT ref FROM sound_assets ORDER BY position")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ref string
			if err := rows.Scan(&ref); err != nil {
				return err
			}
			sound, err := r.base.tx.scriptSound(ref)
			if err != nil {
				return err
			}
			if err := add(sound); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if !base {
		for _, sound := range r.work.edits.scriptSounds {
			if err := add(sound); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *catalogTx) audioVersion(ref string) (string, error) {
	switch ref {
	case "takes", "sounds":
		table := "recording_takes"
		hasTable := c.hasRecordings
		if ref == "sounds" {
			table, hasTable = "sound_assets", c.hasSounds
		}
		if !hasTable {
			return "", nil
		}
		var version string
		err := c.QueryRow("SELECT coalesce(max(rowid), 0) FROM " + table).Scan(&version)
		return version, err
	}
	if id, ok := strings.CutPrefix(ref, TakePrefix); ok {
		take, err := c.take(id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return take.revision, err
	}
	if strings.HasPrefix(ref, SoundPrefix) {
		sound, err := c.requireSound(ref)
		if errors.Is(err, ErrSoundMissing) {
			return "", nil
		}
		return sound.Digest, err
	}
	scene, job, _ := strings.Cut(strings.TrimPrefix(ref, takeSelectionPrefix), ":")
	return c.scriptTakeSelection(scene, job)
}

func (e *workingEdits) orderedTakeSelections() []takeSelection {
	var selections []takeSelection
	for _, key := range slices.Sorted(maps.Keys(e.takeSelections)) {
		selections = append(selections, e.takeSelections[key])
	}
	return selections
}

func (r *ChangeRun) selectionImpact() ([]takeSelection, error) {
	var impact []takeSelection
	for _, selection := range r.work.edits.orderedTakeSelections() {
		take, err := r.Take(selection.Take, false)
		if err != nil {
			return nil, err
		}
		scene, err := r.work.Scene(strings.TrimPrefix(selection.Scene, ScenePrefix))
		if err != nil {
			return nil, err
		}
		selection.ScriptMatches = take.Script == scene.ScriptText()
		impact = append(impact, selection)
	}
	return impact, nil
}

func (e savedEdits) newAudioAssets() []audioAsset {
	assets := make([]audioAsset, 0, len(e.Takes)+len(e.Sounds))
	for _, take := range e.Takes {
		assets = append(assets, assetForTake(take))
	}
	for _, sound := range e.Sounds {
		assets = append(assets, assetForSound(sound))
	}
	for _, sample := range e.VoiceSamples {
		if !sample.Existing {
			assets = append(assets, sample.Asset)
		}
	}
	for _, voice := range slices.Sorted(maps.Keys(e.VoiceGeneration)) {
		if ref := e.VoiceGeneration[voice].Grant; ref.Digest != "" {
			assets = append(assets, voiceSampleAsset(voice, ref.SourceDigest, ref.SourceFormat), generationAsset(voice, ref))
		}
	}
	return assets
}

func (e savedEdits) writeRecordingRevisions(tx *catalogTx) ([]string, error) {
	revisions := make([]string, 0, len(e.Takes))
	for range e.Takes {
		revision := newContentRevision()
		if err := tx.insertRevision(revision, nil); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	return revisions, nil
}

const scriptTakeSchema = `
CREATE TABLE IF NOT EXISTS script_take_texts (
	id TEXT PRIMARY KEY REFERENCES recording_takes(id),
	body TEXT NOT NULL
) STRICT;
`

const scriptSoundSchema = `
CREATE TABLE IF NOT EXISTS script_sound_origins (
	ref TEXT PRIMARY KEY REFERENCES sound_assets(ref),
	origin BLOB NOT NULL
) STRICT;
`

func (e savedEdits) writeAudio(tx *catalogTx, revisions []string) error {
	if len(e.Takes) > 0 {
		if err := tx.ensureRecordings(); err != nil {
			return err
		}
		if _, err := tx.Exec(scriptTakeSchema); err != nil {
			return err
		}
	}
	for i, take := range e.Takes {
		take.revision = revisions[i]
		if err := tx.saveTakeRow(take); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO script_take_texts (id, body) VALUES (?, ?)",
			strings.TrimPrefix(take.Ref, TakePrefix), take.Script); err != nil {
			return err
		}
		if err := tx.saveTakeScript(take, e.TakeScripts[take.Ref]); err != nil {
			return err
		}
		if inputs, ok := e.ReusedRequests[take.Ref]; ok {
			receipt := RecordingReceipt{RequestDigest: inputs.Request.RequestDigest, Provider: inputs.Request.Via, AudioSHA256: take.Digest}
			if err := tx.writeRecordingReceipt(take, receipt, inputs); err != nil {
				return err
			}
		}
	}
	for _, selection := range e.TakeSelections {
		if _, err := tx.Exec(`INSERT INTO raw_recordings (scene_id, job, take_id) VALUES (?, ?, ?)
			ON CONFLICT (scene_id, job) DO UPDATE SET take_id = excluded.take_id`,
			strings.TrimPrefix(selection.Scene, ScenePrefix), selection.Job, strings.TrimPrefix(selection.Take, TakePrefix)); err != nil {
			return err
		}
	}
	if len(e.Sounds) > 0 {
		if err := tx.ensureSounds(); err != nil {
			return err
		}
		if _, err := tx.Exec(scriptSoundSchema); err != nil {
			return err
		}
	}
	for _, sound := range e.Sounds {
		if err := tx.saveSound(sound); err != nil {
			return err
		}
		body, err := json.Marshal(sound.Origin)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO script_sound_origins (ref, origin) VALUES (?, ?)", sound.Ref, body); err != nil {
			return err
		}
	}
	return nil
}
