package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

const scriptEditSchema = `
CREATE TABLE IF NOT EXISTS script_performance_edits (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	take_ref TEXT NOT NULL,
	digest TEXT NOT NULL,
	frames INTEGER NOT NULL,
	recipe BLOB NOT NULL,
	reason TEXT NOT NULL,
	UNIQUE (scene_id, revision)
) STRICT;
CREATE INDEX IF NOT EXISTS script_performance_edits_scene ON script_performance_edits (scene_id, position);`

type savedPerformanceEdit struct {
	Take   string      `json:"take"`
	Digest string      `json:"digest"`
	Frames int64       `json:"frames"`
	Recipe savedRecipe `json:"recipe"`
}

type stagedScriptEdit struct {
	savedPerformanceEdit
	audio ScriptAudio
}

type ScriptEditRevision struct {
	Scene    string `json:"scene"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
	Current  bool   `json:"current"`
}

type scriptEditRecord struct {
	ScriptEditRevision
	savedPerformanceEdit
}

type UnusedEdit struct {
	Scene    string `json:"scene"`
	Revision string `json:"revision"`
}

func (c *catalogTx) hasScriptEdits() (bool, error) {
	if c == nil {
		return false, nil
	}
	var exists bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'script_performance_edits')`).Scan(&exists)
	return exists, err
}

func (c *catalogTx) scriptEdit(scene, revision string) (scriptEditRecord, error) {
	var record scriptEditRecord
	if exists, err := c.hasScriptEdits(); err != nil || !exists {
		return record, err
	}
	query := `SELECT revision, take_ref, digest, frames, recipe, reason FROM script_performance_edits WHERE scene_id = ?`
	args := []any{scene}
	if revision != "" {
		query += " AND revision = ?"
		args = append(args, revision)
	}
	query += " ORDER BY position DESC LIMIT 1"
	var data []byte
	err := c.QueryRow(query, args...).Scan(&record.Revision, &record.Take, &record.Digest, &record.Frames, &data, &record.Reason)
	if errors.Is(err, sql.ErrNoRows) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	record.Scene = ScenePrefix + scene
	return record, json.Unmarshal(data, &record.Recipe)
}

func (c *catalogTx) scriptEditVersion(scene string) (string, error) {
	if exists, err := c.hasScriptEdits(); err != nil || !exists {
		return "", err
	}
	var revision string
	err := c.QueryRow(`SELECT revision FROM script_performance_edits WHERE scene_id = ? ORDER BY position DESC LIMIT 1`, scene).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}

func editPlaybackSource(scene, revision, digest string, frames int64) PlaybackSource {
	return PlaybackSource{Ref: EditPrefix + scene, Scene: ScenePrefix + scene, Revision: revision, Digest: digest,
		Stage: EditReviewStage, Frames: frames, SampleRate: mix.WorkingRate}
}

func (record scriptEditRecord) source() PlaybackSource {
	return editPlaybackSource(strings.TrimPrefix(record.Scene, ScenePrefix), record.Revision, record.Digest, record.Frames)
}

func (record scriptEditRecord) open(openSource func(audioAsset) (ScriptAudio, error)) (ScriptAudio, error) {
	audio, err := record.Recipe.open(openSource)
	if err != nil {
		return ScriptAudio{}, err
	}
	if audio.Value.RecipeDigest() != record.Digest {
		return ScriptAudio{}, ErrInvalidPerformanceEdit
	}
	audio.Origin = AudioOrigin{Kind: "edit"}
	audio.Source, audio.Playback, audio.PlaybackOffset, audio.Segments = nil, record.source(), 0, nil
	return audio, nil
}

func (p *Project) openEditSource(asset audioAsset) (ScriptAudio, error) {
	source := p.scriptAudioSource(asset, "")
	facts, value, err := mix.Open(source, mix.OpenOptions{})
	if err != nil {
		return ScriptAudio{}, sceneProblem(ErrStaleAudio, asset.Ref, err.Error())
	}
	if facts.Digest != asset.Digest {
		return ScriptAudio{}, sceneProblem(ErrStaleAudio, asset.Ref, "retained bytes are damaged or do not match their digest")
	}
	return ScriptAudio{Value: value, Recipe: recipeForSource(asset, facts, value)}, nil
}

func (r *ChangeRun) activeScriptEdit(scene, selected string, base bool) (scriptEditRecord, *ScriptAudio, error) {
	if err := r.observe(EditPrefix + scene); err != nil {
		return scriptEditRecord{}, nil, err
	}
	if !base {
		if edit, found := r.work.edits.scriptEdits[scene]; found {
			if edit.Take == selected && edit.Frames > 0 {
				return scriptEditRecord{}, &edit.audio, nil
			}
			return scriptEditRecord{}, nil, nil
		}
	}
	record, err := r.base.tx.scriptEdit(scene, "")
	if err == nil && (record.Frames == 0 || record.Take != selected) {
		record = scriptEditRecord{}
	}
	return record, nil, err
}

func (r *ChangeRun) SceneEditAudio(scene, revision string, base bool) (ScriptAudio, error) {
	if revision != "" {
		record, err := r.base.tx.scriptEdit(scene, revision)
		if err != nil {
			return ScriptAudio{}, err
		}
		if record.Frames == 0 {
			return ScriptAudio{}, sceneProblem(ErrEditMissing, revision, "choose an edit revision from scene.edit.history()")
		}
		return r.openScriptEdit(record, base)
	}
	if _, err := r.Scene(scene, base, true); err != nil {
		return ScriptAudio{}, err
	}
	selected, err := r.takeSelection(scene, performanceJob, base)
	if err != nil {
		return ScriptAudio{}, err
	}
	record, staged, err := r.activeScriptEdit(scene, selected, base)
	if err != nil {
		return ScriptAudio{}, err
	}
	if staged != nil {
		return *staged, nil
	}
	if record.Frames > 0 {
		return r.openScriptEdit(record, base)
	}
	if selected == "" {
		return ScriptAudio{}, sceneProblem(ErrTakeMissing, ScenePrefix+scene, "select a performance take for the scene")
	}
	take, err := r.Take(selected, base)
	if err != nil {
		return ScriptAudio{}, err
	}
	return r.TakeAudio(take, base)
}

func (r *ChangeRun) openScriptEdit(record scriptEditRecord, base bool) (ScriptAudio, error) {
	return record.open(func(asset audioAsset) (ScriptAudio, error) {
		return r.storedAudio(asset, AudioOrigin{Kind: "edit"}, base)
	})
}

func (r *ChangeRun) SetSceneEdit(id string, audio ScriptAudio) error {
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before editing its performance")
	}
	take, err := r.selectedPerformance(id, false)
	if err != nil {
		return err
	}
	if take.Ref == "" {
		return sceneProblem(ErrTakeMissing, scene.Ref, "select a performance take before editing")
	}
	if audio.Value.Frames() == 0 {
		return sceneProblem(ErrInvalidPerformanceEdit, scene.Ref, "supply nonempty audio made from the selected take, project sounds or silence")
	}
	recipe, err := audio.Recipe.saved()
	if err != nil {
		return sceneProblem(ErrInvalidPerformanceEdit, scene.Ref, err.Error())
	}
	for _, node := range recipe {
		if node.Asset != nil && !strings.HasPrefix(node.Asset.Ref, SoundPrefix) && *node.Asset != assetForTake(take) {
			return sceneProblem(ErrInvalidPerformanceEdit, node.Asset.Ref, "use the scene's selected performance take")
		}
	}
	asset := assetForTake(take)
	if r.audioStages[asset.name()] == "" {
		r.observeAudio(asset)
	}
	if err := r.observe(EditPrefix + id); err != nil {
		return err
	}
	edit := savedPerformanceEdit{Take: take.Ref, Digest: audio.Value.RecipeDigest(), Frames: audio.Value.Frames(), Recipe: recipe}
	audio.Source, audio.PlaybackOffset, audio.Segments = nil, 0, nil
	audio.Origin = AudioOrigin{Kind: "edit"}
	audio.Playback = editPlaybackSource(id, "", edit.Digest, edit.Frames)
	audio.Playback.Stage = previewPlaybackStage
	r.work.edits.scriptEdits[id] = stagedScriptEdit{savedPerformanceEdit: edit, audio: audio}
	return nil
}

func (r *ChangeRun) RemoveSceneEdit(id string) error {
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before removing its performance edit")
	}
	selected, err := r.takeSelection(id, performanceJob, false)
	if err != nil {
		return err
	}
	record, staged, err := r.activeScriptEdit(id, selected, false)
	if err != nil || (record.Frames == 0 && staged == nil) {
		return err
	}
	original, err := r.base.tx.scriptEdit(id, "")
	if err != nil {
		return err
	}
	if original.Frames != 0 && original.Take == selected {
		r.work.edits.scriptEdits[id] = stagedScriptEdit{}
	} else {
		delete(r.work.edits.scriptEdits, id)
	}
	return nil
}

func (r *ChangeRun) SceneEditHistory(scene string, base bool) ([]ScriptEditRevision, error) {
	history := []ScriptEditRevision{}
	selected, err := r.takeSelection(scene, performanceJob, base)
	if err != nil {
		return nil, err
	}
	current, _, err := r.activeScriptEdit(scene, selected, base)
	if err != nil {
		return nil, err
	}
	if exists, err := r.base.tx.hasScriptEdits(); err != nil || !exists {
		return history, err
	}
	rows, err := r.base.tx.Query(`SELECT revision, reason FROM script_performance_edits WHERE scene_id = ? AND frames > 0 ORDER BY position`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item := ScriptEditRevision{Scene: ScenePrefix + scene}
		if err := rows.Scan(&item.Revision, &item.Reason); err != nil {
			return nil, err
		}
		item.Current = item.Revision == current.Revision
		history = append(history, item)
	}
	return history, rows.Err()
}

func (r *ChangeRun) unusedEdits(selections []takeSelection) ([]UnusedEdit, error) {
	var unused []UnusedEdit
	for _, selection := range selections {
		if selection.Job != performanceJob {
			continue
		}
		scene := strings.TrimPrefix(selection.Scene, ScenePrefix)
		priorTake, err := r.base.tx.scriptTakeSelection(scene, performanceJob)
		if err != nil {
			return nil, err
		}
		prior, _, err := r.activeScriptEdit(scene, priorTake, true)
		if err != nil {
			return nil, err
		}
		if prior.Frames != 0 && prior.Take != selection.Take {
			unused = append(unused, UnusedEdit{Scene: selection.Scene, Revision: prior.Revision})
		}
	}
	return unused, nil
}

func (w *WorkingCopy) savedPerformanceEdits() map[string]savedPerformanceEdit {
	var saved map[string]savedPerformanceEdit
	if len(w.edits.scriptEdits) != 0 {
		saved = make(map[string]savedPerformanceEdit, len(w.edits.scriptEdits))
	}
	for id, edit := range w.edits.scriptEdits {
		saved[id] = edit.savedPerformanceEdit
	}
	return saved
}

func (e savedEdits) writePerformanceRecipes(tx *catalogTx, revision, reason string) error {
	edits := maps.Clone(e.PerformanceEdits)
	for _, selection := range e.TakeSelections {
		if selection.Job != performanceJob {
			continue
		}
		id := strings.TrimPrefix(selection.Scene, ScenePrefix)
		edit, staged := edits[id]
		if staged && (edit.Frames == 0 || edit.Take == selection.Take) {
			continue
		}
		prior, err := tx.scriptEdit(id, "")
		if err != nil {
			return err
		}
		if prior.Frames == 0 {
			delete(edits, id)
			continue
		}
		if edits == nil {
			edits = make(map[string]savedPerformanceEdit)
		}
		edits[id] = savedPerformanceEdit{}
	}
	if len(edits) == 0 {
		return nil
	}
	if _, err := tx.Exec(scriptEditSchema); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(edits)) {
		edit := edits[id]
		data, err := json.Marshal(edit.Recipe)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO script_performance_edits (scene_id, revision, take_ref, digest, frames, recipe, reason)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, revision, edit.Take, edit.Digest, edit.Frames, data, reason); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChangeRun) SceneEditSummary(scene, revision string, base bool) (map[string]any, error) {
	result := map[string]any{"ref": EditPrefix + scene}
	if revision != "" {
		record, err := r.base.tx.scriptEdit(scene, revision)
		if err != nil {
			return nil, err
		}
		if record.Frames == 0 {
			return nil, sceneProblem(ErrEditMissing, revision, "choose an edit revision from scene.edit.history()")
		}
		result["revision"], result["frames"], result["reason"] = record.Revision, record.Frames, record.Reason
		return result, nil
	}
	selected, err := r.takeSelection(scene, performanceJob, base)
	if err != nil {
		return nil, err
	}
	record, staged, err := r.activeScriptEdit(scene, selected, base)
	if err != nil {
		return nil, err
	}
	result["revision"] = record.Revision
	if record.Revision == "" {
		result["revision"] = r.base.Revision
	}
	result["frames"] = record.Frames
	if staged != nil {
		result["frames"] = staged.Value.Frames()
	} else if record.Frames == 0 && selected != "" {
		take, err := r.Take(selected, base)
		if err != nil {
			return nil, err
		}
		if take.Revision() != "" {
			result["revision"] = take.Revision()
		}
		result["frames"] = workingTakeFrames(take)
	}
	return result, nil
}

func workingTakeFrames(take Take) int64 {
	rate, frames := take.SampleRate, take.Frames
	return frames/rate*mix.WorkingRate + (frames%rate*mix.WorkingRate+rate-1)/rate
}
