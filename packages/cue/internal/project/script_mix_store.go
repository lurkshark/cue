package project

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

const scriptMixSchema = `
CREATE TABLE IF NOT EXISTS script_scene_mixes (
	position INTEGER PRIMARY KEY,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	ref TEXT NOT NULL UNIQUE,
	body BLOB NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS script_scene_mixes_scene ON script_scene_mixes (scene_id, position);`

type scriptMixRecord struct {
	Ref, Scene, Revision string `json:"-"`
	Dry                  savedRecipe
	DryPin               string
	Settings             SceneMixSettings
	Frames               int64
	Layered              bool
}

func (c *catalogTx) hasScriptMixes() (bool, error) {
	if c == nil {
		return false, nil
	}
	var exists bool
	err := c.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'script_scene_mixes')").Scan(&exists)
	return exists, err
}

func (c *catalogTx) scriptMixRecord(column, key string) (scriptMixRecord, error) {
	var record scriptMixRecord
	if exists, err := c.hasScriptMixes(); err != nil || !exists {
		return record, err
	}
	var body []byte
	err := c.QueryRow("SELECT scene_id, revision, ref, body FROM script_scene_mixes WHERE "+column+" = ? ORDER BY position DESC LIMIT 1", key).
		Scan(&record.Scene, &record.Revision, &record.Ref, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	return record, json.Unmarshal(body, &record)
}

func (r *ChangeRun) makeMixRecord(id string, settings SceneMixSettings, base bool) (scriptMixRecord, error) {
	record := scriptMixRecord{Scene: id}
	scene, err := r.Scene(id, base, true)
	if err != nil {
		return record, err
	}
	dry, err := r.mixDry(id, base)
	if err != nil {
		return record, err
	}
	record.Settings, err = r.resolveSceneMix(settings, dry, scene.Scene, base)
	record.Layered = dry.layered
	if err != nil {
		return record, err
	}
	record.DryPin, record.Frames = dry.pin, dry.frames
	recipe := dry.recipe
	if dry.take.Ref != "" && recipe == nil {
		recipe = mixTakeRecipe(dry.take)
	}
	if recipe != nil {
		record.Dry, err = recipe.saved()
		if err != nil {
			return record, err
		}
	}
	for _, gap := range record.Settings.Gaps {
		if gap.UnresolvedReason == "" {
			record.Frames += gap.EndFrame - gap.StartFrame
		}
	}
	for _, p := range record.Settings.Placements {
		if p.HasTiming {
			record.Frames = max(record.Frames, p.EndFrame)
		}
	}
	return record, nil
}

func (r *ChangeRun) mixUpdateIDs() (map[string]bool, error) {
	ids := make(map[string]bool)
	for id := range r.work.edits.scriptMixSettings {
		ids[id] = true
	}
	for key := range r.work.edits.scriptEdits {
		id, _ := splitScriptEditKey(key)
		ids[id] = true
	}
	for id := range r.work.edits.scenes {
		ids[id] = true
	}
	for _, selection := range r.work.edits.takeSelections {
		ids[strings.TrimPrefix(selection.Scene, ScenePrefix)] = true
	}
	if r.work.edits.strategy != "" {
		scenes, err := r.Scenes(false, false)
		if err != nil {
			return nil, err
		}
		for _, scene := range scenes {
			ids[strings.TrimPrefix(scene.Ref, ScenePrefix)] = true
		}
	}
	return ids, nil
}

func (r *ChangeRun) mixUpdates() (map[string]scriptMixRecord, error) {
	ids, err := r.mixUpdateIDs()
	if err != nil {
		return nil, err
	}
	result := make(map[string]scriptMixRecord)
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		settings, committed, err := r.mixSettings(id, false)
		if err != nil {
			return nil, err
		}
		if settings.empty() && committed.Ref == "" {
			continue
		}
		record, err := r.resolveMixRecord(id, settings, committed, false)
		if err != nil {
			return nil, err
		}
		if record.Ref != "" {
			continue
		}
		result[id] = record
	}
	return result, nil
}

func (record scriptMixRecord) sameSettings(other scriptMixRecord) bool {
	return record.Layered == other.Layered && record.DryPin == other.DryPin && record.Frames == other.Frames &&
		record.Dry.equal(other.Dry) && record.Settings.equal(other.Settings)
}

func (r *ChangeRun) currentMixRecord(id string, base bool) (scriptMixRecord, error) {
	settings, committed, err := r.mixSettings(id, base)
	if err != nil {
		return scriptMixRecord{}, err
	}
	return r.resolveMixRecord(id, settings, committed, base)
}

// Only a recipe matching the current inputs may use the retained mix identity.
func (r *ChangeRun) resolveMixRecord(id string, settings SceneMixSettings, committed scriptMixRecord, base bool) (scriptMixRecord, error) {
	record, err := r.makeMixRecord(id, settings, base)
	if err == nil && committed.Ref != "" && committed.sameSettings(record) {
		return committed, nil
	}
	return record, err
}

func (v *Inspection) refreshRecordedMix(id string) error {
	committed, err := v.tx.scriptMixRecord("scene_id", id)
	if err != nil || committed.Ref == "" {
		return err
	}
	record, err := programRun(v).resolveMixRecord(id, committed.Settings, committed, true)
	if errors.Is(err, ErrInvalidPlacement) || errors.Is(err, ErrInvalidLayeredMix) {
		// The retained recording can still be used after correcting the mix.
		return nil
	}
	if err != nil || record.Ref != "" {
		return err
	}
	edits := savedEdits{Mixes: map[string]scriptMixRecord{id: record}}
	return edits.writeScriptMixes(v.tx, v.Revision)
}

func (record scriptMixRecord) visitAssets(visit func(audioAsset)) {
	visitRecipe := func(recipe savedRecipe) {
		for _, node := range recipe {
			if node.Asset != nil {
				visit(*node.Asset)
			}
		}
	}
	visitRecipe(record.Dry)
	for _, p := range record.Settings.Placements {
		if record.Layered {
			visitRecipe(p.Layer.Input)
		} else if p.supportsIntegratedMix() {
			visit(mixSoundAsset(p))
		}
	}
}

func (r *ChangeRun) captureMixInputs(records map[string]scriptMixRecord) {
	for _, record := range records {
		record.visitAssets(func(asset audioAsset) {
			if r.audioStages[asset.name()] == "" {
				r.observeAudio(asset)
			}
		})
	}
}

func (e savedEdits) writeScriptMixes(tx *catalogTx, revision string) error {
	if len(e.Mixes) == 0 {
		return nil
	}
	if _, err := tx.Exec(scriptMixSchema); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(e.Mixes)) {
		record := e.Mixes[id]
		ref := PlacementMixPrefix + revision + ":" + id
		body, err := json.Marshal(record)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO script_scene_mixes (scene_id, revision, ref, body)
			VALUES (?, ?, ?, ?)`, id, revision, ref, body); err != nil {
			return err
		}
	}
	return nil
}

func mixSoundAsset(p ScenePlacement) audioAsset {
	return audioAsset{Ref: SoundPrefix + p.SoundID, Digest: p.DryDigest, Format: "wav"}
}

func (record scriptMixRecord) source() PlaybackSource {
	stage := MixReviewStage
	if record.Ref == "" {
		stage = previewPlaybackStage
	}
	return PlaybackSource{Ref: record.Ref, Scene: ScenePrefix + record.Scene, Revision: record.Revision,
		Digest: fingerprint(record.Dry, record.Settings), Stage: stage, Frames: record.Frames, SampleRate: mix.WorkingRate}
}

func (record scriptMixRecord) snapshotSource(revision string) PlaybackSource {
	source := record.source()
	source.Ref, source.Stage, source.Revision = source.Scene+":mix", MixReviewStage, revision
	return source
}

func (record scriptMixRecord) open(openSource func(audioAsset) (ScriptAudio, error)) (ScriptAudio, error) {
	return record.openWithOptions(openSource, mix.ReadOptions{})
}

func (record scriptMixRecord) openWithOptions(openSource func(audioAsset) (ScriptAudio, error), options mix.ReadOptions) (ScriptAudio, error) {
	if record.Layered {
		audio, _, err := record.openLayered(openSource, options, false)
		return audio, err
	}
	if len(record.Dry) == 0 {
		return ScriptAudio{}, sceneProblem(ErrTakeMissing, ScenePrefix+record.Scene, "select a performance take for this mix")
	}
	dry, err := record.Dry.open(openSource)
	if err != nil {
		return ScriptAudio{}, err
	}
	base, err := sceneMixEnvelopes(dry.Value, record.Settings.Envelopes)
	if err != nil {
		return ScriptAudio{}, err
	}
	sounds := make([]mix.PlacedSound, 0, len(record.Settings.Placements))
	positions := make(map[string]ReviewSpan, len(record.Settings.Placements))
	for _, p := range record.Settings.Placements {
		if !p.HasTiming {
			continue
		}
		audio, err := openSource(mixSoundAsset(p))
		if err != nil {
			return ScriptAudio{}, err
		}
		item := mix.PlacedSound{Value: audio.Value, Start: p.StartFrame, GainDB: p.GainDB, Pan: p.Pan,
			TrimStart: p.SourceStart, TrimEnd: audio.Value.Frames() - p.SourceEnd,
			FadeIn: media.FrameAtMS(p.Treatment.FadeInMS, mix.WorkingRate), FadeOut: media.FrameAtMS(p.Treatment.FadeOutMS, mix.WorkingRate)}
		if p.ReplaceMS > 0 {
			end := min(base.Frames(), p.StartFrame+media.FrameAtMS(p.ReplaceMS, mix.WorkingRate))
			if end > p.StartFrame {
				item.SuppressBase = &mix.FrameInterval{Start: p.StartFrame, End: end}
			}
		}
		sounds = append(sounds, item)
		positions[p.ID] = ReviewSpan{p.StartFrame, p.EndFrame}
	}
	value, err := mix.Mix(base, sounds)
	if err != nil {
		return ScriptAudio{}, err
	}
	return ScriptAudio{Value: value, Origin: AudioOrigin{Kind: "edit"}, Playback: record.source(), PlacementPositions: positions}, nil
}

func (r *ChangeRun) RenderSceneMix(id string, base bool, options mix.ReadOptions) (ScriptAudio, error) {
	record, err := r.currentMixRecord(id, base)
	if err != nil {
		return ScriptAudio{}, err
	}
	audio, err := record.openWithOptions(r.mixAudioOpener(options.Context, base), options)
	if err == nil {
		// A working mix with unapplied audio is useful for auditions only.
		if staged, e := r.sceneAudioStaged(id); e != nil {
			return ScriptAudio{}, e
		} else if base || !staged {
			if record.Ref == "" && !record.Settings.empty() {
				audio.Playback = record.snapshotSource(r.base.Revision)
			}
			canonical := record
			canonical.Ref, canonical.Scene, canonical.Revision = "", "", ""
			audio.sceneMix = &canonical
		}
	}
	return audio, err
}

func meterScriptMix(check func() error, id string, value mix.Value) error {
	return meterScriptMixWithOptions(check, id, value, mix.ReadOptions{BeforeDecode: func(int64) error { return check() }})
}

func meterScriptMixWithOptions(check func() error, id string, value mix.Value, options mix.ReadOptions) error {
	first, peak := int64(-1), float64(0)
	buffer := make([]mix.Frame, min(sceneReadBlock, value.Frames()))
	for at := int64(0); at < value.Frames(); at += int64(len(buffer)) {
		if err := check(); err != nil {
			return err
		}
		levels, err := mix.ReadMix(value, at, buffer[:min(int64(len(buffer)), value.Frames()-at)],
			options, func(sample mix.ClippedSample) {
				if first < 0 {
					first = sample.Frame
				}
			})
		if err != nil {
			return err
		}
		peak = max(peak, levels.Peak)
	}
	if first >= 0 {
		return mixOverload(id, first, peak)
	}
	return nil
}

func (p *Project) playbackMixRecord(source PlaybackSource) (scriptMixRecord, error) {
	var record scriptMixRecord
	if p == nil {
		return record, ErrPlaybackUnavailable
	}
	err := p.ReadInspection(func(v *Inspection) error {
		var err error
		record, err = v.tx.scriptMixRecord("ref", source.Ref)
		return err
	})
	if err != nil {
		return record, err
	}
	if record.Ref == "" || record.Revision != source.Revision {
		return record, ErrPlaybackUnavailable
	}
	return record, nil
}

func (p *Project) playbackScriptMix(h playbackHandle) ([]byte, string, error) {
	var record scriptMixRecord
	if h.SceneMix != nil {
		record = *h.SceneMix
		record.Scene = strings.TrimPrefix(h.Source.Scene, ScenePrefix)
	} else {
		var err error
		record, err = p.playbackMixRecord(h.Source)
		if err != nil {
			return nil, "", err
		}
	}
	audio, err := record.open(p.openEditSource)
	if err != nil {
		return nil, "", err
	}
	if audio.Playback.Digest != h.Source.Digest {
		return nil, "", ErrPlaybackUnavailable
	}
	value, err := audio.Value.Clip(h.PhysicalStart, h.PhysicalEnd)
	if err != nil {
		return nil, "", err
	}
	var wav bytes.Buffer
	if h.Stereo {
		err = mix.WriteWAV(&wav, value, mix.ReadOptions{})
		return wav.Bytes(), "stereo", err
	}
	method, err := mix.WriteListeningWAV(&wav, value, mix.ReadOptions{})
	return wav.Bytes(), string(method), err
}

func sceneMixEnvelopes(base mix.Value, settings []SceneEnvelope) (mix.Value, error) {
	var envelopes []mix.EnvelopeInterval
	for _, e := range settings {
		start, authoredEnd := e.frameBounds(base.Frames())
		end := min(authoredEnd, base.Frames())
		if start >= end {
			continue
		}
		length := end - start
		fadeIn := min(length, media.FrameAtMS(e.FadeInMS, mix.WorkingRate))
		fadeOut := min(length-fadeIn, media.FrameAtMS(e.FadeOutMS, mix.WorkingRate))
		envelopes = append(envelopes, mix.EnvelopeInterval{Start: start, End: end, FadeIn: fadeIn, FadeOut: fadeOut, Target: math.Pow(10, e.GainDB/20)})
	}
	if len(envelopes) != 0 {
		return base.Envelope(envelopes)
	}
	return base, nil
}
