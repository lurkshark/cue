package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

const renderCollection = "renders"
const sceneRenderSchema = `CREATE TABLE IF NOT EXISTS scene_renders (
	ref TEXT PRIMARY KEY,
	receipt TEXT NOT NULL
) STRICT`

type savedSceneRender struct {
	RenderedScene
	Scene   string
	Inputs  string
	Chapter ProgramChapter
	Mix     scriptMixRecord
}

type ScriptRender struct {
	Ref, Digest, Target, Revision string
	Frames                        int64
	Stale                         bool
	Scenes                        []ProgramChapter
	Stems                         map[string]RenderedAudio
	arrangement                   *ScriptProgram
	program                       bool
}

func (p *Project) recordSceneRender(ctx context.Context, result *RenderedScene, scene, sceneRevision string, record scriptMixRecord, staged map[string]string) error {
	receipt := savedSceneRender{
		RenderedScene: *result, Scene: scene, Inputs: fingerprint(record), Mix: record,
		Chapter: ProgramChapter{Scene: ScenePrefix + scene, SceneRevision: sceneRevision, EndFrame: result.Frames, Peak: result.Peak, Takes: deliveryTakes(record)},
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	defer tx.close()
	restored, err := p.publishRenderMedia(tx, staged, true, "", nil)
	if err != nil {
		return err
	}
	current, err := tx.identity(p.initial)
	if err != nil {
		return err
	}
	result.Stale = new(current.Revision != result.Revision)
	receipt.Stale, receipt.Cache = result.Stale, nil
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(sceneRenderSchema); err != nil {
		return err
	}
	// A plain repeat must preserve any stems already addressable from this master.
	if _, err := tx.Exec(`INSERT INTO scene_renders (ref, receipt) VALUES (?, ?)
		ON CONFLICT(ref) DO UPDATE SET receipt = CASE
			WHEN json_type(excluded.receipt, '$.stems') IS NULL AND json_type(scene_renders.receipt, '$.stems') = 'object'
			THEN json_set(excluded.receipt, '$.stems', json_extract(scene_renders.receipt, '$.stems'))
			ELSE excluded.receipt END
		WHERE json_type(excluded.receipt, '$.stems') = 'object' OR json_type(excluded.receipt, '$.stale') = 'true'`, result.Ref, string(body)); err != nil {
		return err
	}
	if err := tx.recordOutput(result.Ref); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	result.Restored = restored
	return nil
}

func (tx *catalogTx) sceneRender(ref string) (savedSceneRender, error) {
	var result savedSceneRender
	exists, err := tx.hasDeliveryTable("scene_renders")
	if err != nil || !exists {
		return result, err
	}
	var receipt string
	err = tx.QueryRow("SELECT receipt FROM scene_renders WHERE ref = ?", ref).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(receipt), &result)
	}
	if err == nil && result.Chapter.SceneRevision == result.Revision {
		// Older receipts used the project revision for both fields. Resolve
		// the scene document that was active at the render's snapshot.
		err = tx.sceneRenderRevision(&result)
	}
	return result, err
}

func (tx *catalogTx) sceneRenderRevision(saved *savedSceneRender) error {
	query := `SELECT d.revision FROM scene_documents AS d
		JOIN content_revisions AS authored ON authored.revision = d.revision
		WHERE d.scene_id = ? AND authored.position <= (SELECT position FROM content_revisions WHERE revision = ?)
		ORDER BY authored.position DESC LIMIT 1`
	if tx.hasRecordingSwitches {
		query = `SELECT scene_revision FROM scene_document_activations
			WHERE scene_id = ? AND position <= (SELECT position FROM content_revisions WHERE revision = ?)
			ORDER BY position DESC LIMIT 1`
	}
	err := tx.QueryRow(query, saved.Scene, saved.Revision).Scan(&saved.Chapter.SceneRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (tx *catalogTx) sceneRenderRefs(scene string) ([]string, error) {
	exists, err := tx.hasDeliveryTable("scene_renders")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT ref FROM scene_renders
		WHERE ? = '' OR json_extract(receipt, '$.Scene') = ? ORDER BY rowid DESC`, scene, programSceneID(scene))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func (tx *catalogTx) renderVersion() (string, error) {
	program, err := tx.programRenderRefs("")
	if err != nil {
		return "", err
	}
	scene, err := tx.sceneRenderRefs("")
	if err != nil {
		return "", err
	}
	// A scene render can acquire additional stems without changing its ref.
	var stems string
	if len(scene) != 0 {
		err = tx.QueryRow("SELECT coalesce(group_concat(ref, ','), '') FROM scene_renders WHERE json_type(receipt, '$.stems') = 'object' ORDER BY ref").Scan(&stems)
	}
	return fingerprint(program, scene, stems), err
}

func (r *ChangeRun) Renders(base bool) ([]ScriptRender, error) {
	if err := r.observe(renderCollection); err != nil {
		return nil, err
	}
	tx := r.base.tx
	programs, err := tx.programRenderRefs("")
	if err != nil {
		return nil, err
	}
	scenes, err := tx.sceneRenderRefs("")
	if err != nil {
		return nil, err
	}
	out := make([]ScriptRender, 0, len(programs)+len(scenes))
	if len(programs) != 0 {
		current, currentErr := r.Program(base)
		var healthy *bool
		for _, ref := range programs {
			saved, err := tx.programRender(ref)
			if err != nil {
				return nil, err
			}
			stale := currentErr != nil || saved.Stale != nil && *saved.Stale || current.deliveryFingerprint() != saved.Inputs
			if saved.Arrangement == nil {
				stale = r.base.programRenderStale(saved)
			} else if !stale {
				if healthy == nil {
					issues, _ := r.storage.deliveryInputProblems(current)
					healthy = new(len(issues) == 0)
				}
				stale = !*healthy
			}
			out = append(out, ScriptRender{
				Ref: ref, Digest: saved.Digest, Target: "program", Revision: saved.Manifest.InputRevision,
				Frames: saved.Manifest.Frames, Stale: stale, Scenes: saved.Manifest.Chapters,
				arrangement: saved.Arrangement, program: true,
			})
		}
	}
	for _, ref := range scenes {
		saved, err := tx.sceneRender(ref)
		if err != nil {
			return nil, err
		}
		current, currentErr := r.soundRecord(saved.Scene, base)
		scene, sceneErr := r.Scene(saved.Scene, base, true)
		_, staged := r.work.edits.scenes[saved.Scene]
		out = append(out, ScriptRender{
			Ref: ref, Digest: saved.Digest, Target: ScenePrefix + saved.Scene, Revision: saved.Revision,
			Frames: saved.Frames, Stale: currentErr != nil || sceneErr != nil || saved.Stale != nil && *saved.Stale ||
				scene.Retired || scene.Draft || scene.Revision != saved.Chapter.SceneRevision || !base && staged || fingerprint(current) != saved.Inputs,
			Scenes: []ProgramChapter{saved.Chapter}, Stems: saved.Stems,
			arrangement: &ScriptProgram{Frames: saved.Frames, Scenes: []ScriptProgramScene{{ID: saved.Scene, Revision: saved.Chapter.SceneRevision, EndFrame: saved.Frames, Mix: saved.Mix}}},
		})
	}
	return out, nil
}

func (r *ChangeRun) RenderAudio(ctx context.Context, render ScriptRender) (ScriptAudio, error) {
	storage := "scene"
	if render.program {
		storage = "program"
	}
	asset := audioAsset{Ref: render.Ref, Digest: render.Digest, Format: "wav", Render: storage}
	audio, err := r.storedAudio(ctx, asset, AudioOrigin{Kind: "render"}, true)
	if err != nil {
		return ScriptAudio{}, err
	}
	audio.Recipe = nil
	audio.Playback = PlaybackSource{
		Ref: render.Ref, Digest: render.Digest, Stage: renderPlaybackStage,
		Revision: render.Revision, Frames: render.Frames, SampleRate: mix.WorkingRate,
	}
	if !render.program {
		audio.Playback.Scene = render.Target
	}
	audio.scriptProgram = render.arrangement
	return audio, nil
}

func (tx *catalogTx) retainedProgram(ref string) (savedProgramRender, error) {
	exists, err := tx.hasDeliveryTable("program_renders")
	if err != nil || !exists {
		return savedProgramRender{}, err
	}
	saved, err := tx.programRender(ref)
	if errors.Is(err, sql.ErrNoRows) {
		return savedProgramRender{}, nil
	}
	return saved, err
}

func (p *Project) retainedRenderPlayback(tx *catalogTx, ref, scene, stem string) (PlaybackSource, string, error) {
	program, err := tx.retainedProgram(ref)
	if err != nil {
		return PlaybackSource{}, "", err
	}
	if program.Ref != "" {
		artifact := program.MixArtifactRef
		frames := program.Manifest.Frames
		target := ""
		if stem != "" {
			return PlaybackSource{}, "", fmt.Errorf("%w: choose a stem from a layered scene render", ErrPlaybackUnavailable)
		}
		if scene != "" {
			artifact = program.ChapterArtifacts[programSceneID(scene)]
			if artifact.Ref == "" {
				return PlaybackSource{}, "", fmt.Errorf("%w: this render has no chapter for %s", ErrPlaybackUnavailable, scene)
			}
			for _, chapter := range program.Manifest.Chapters {
				if programSceneID(chapter.Scene) == programSceneID(scene) {
					frames, target = chapter.EndFrame-chapter.StartFrame, chapter.Scene
					break
				}
			}
		}
		name := mixWAVName(artifact.Digest)
		if program.Arrangement == nil {
			file, err := p.openRenderWAV(artifact.Ref, artifact.Digest)
			if err != nil {
				return PlaybackSource{}, "", err
			}
			name = filepath.Base(file.Name())
			file.Close()
		}
		return PlaybackSource{Ref: artifact.Ref, Digest: artifact.Digest, Stage: renderPlaybackStage,
			Scene: target, Revision: program.Manifest.InputRevision, Frames: frames, SampleRate: mix.WorkingRate}, name, nil
	}
	saved, err := tx.sceneRender(ref)
	if err != nil {
		return PlaybackSource{}, "", err
	}
	selected := saved.RenderedAudio
	if scene != "" && (saved.Scene == "" || programSceneID(scene) != saved.Scene) {
		return PlaybackSource{}, "", fmt.Errorf("%w: this render has no chapter for %s", ErrPlaybackUnavailable, scene)
	}
	if stem != "" {
		selected = saved.Stems[stem]
		if selected.Ref == "" {
			return PlaybackSource{}, "", fmt.Errorf("%w: this render has no %s stem", ErrPlaybackUnavailable, stem)
		}
	}
	if selected.Ref != "" {
		return PlaybackSource{Ref: selected.Ref, Digest: selected.Digest, Stage: renderPlaybackStage,
			Scene: ScenePrefix + saved.Scene, Revision: saved.Revision, Frames: selected.Frames, SampleRate: mix.WorkingRate}, renderWAVName(selected.Digest), nil
	}
	id := strings.TrimPrefix(ref, RenderPrefix)
	source, storage, err := p.renderPlayback(id)
	if err == nil {
		return source, storage, nil
	}
	// A program chapter also has its own directly addressable artifact ref.
	_, digest, lookup := p.mixArtifactDigest(id)
	if lookup != nil {
		return PlaybackSource{}, "", err
	}
	file, lookup := p.openRenderWAV(ref, digest)
	if lookup != nil {
		return PlaybackSource{}, "", lookup
	}
	defer file.Close()
	info, lookup := file.Stat()
	if lookup != nil || info.Size() < 44 || (info.Size()-44)%4 != 0 {
		return PlaybackSource{}, "", ErrPlaybackUnavailable
	}
	return PlaybackSource{Ref: ref, Digest: digest, Stage: renderPlaybackStage,
		Frames: (info.Size() - 44) / 4, SampleRate: mix.WorkingRate}, filepath.Base(file.Name()), nil
}
