package project

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	TakePrefix          = "take:"
	performanceJob      = "performance"
	recordingTakeSchema = `
CREATE TABLE IF NOT EXISTS recording_takes (
	id TEXT PRIMARY KEY NOT NULL,
	scene_id TEXT REFERENCES scene_book(id),
	job TEXT NOT NULL,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	source_path BLOB NOT NULL,
	format TEXT NOT NULL CHECK (format IN ('wav', 'mp3')),
	digest TEXT NOT NULL,
	sample_rate INTEGER NOT NULL,
	channels INTEGER NOT NULL,
	frames INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL,
	peak REAL NOT NULL,
	downmixed_peak REAL NOT NULL,
	start_trim_frames INTEGER,
	end_trim_frames INTEGER,
	UNIQUE (scene_id, job, id),
	CHECK (scene_id IS NOT NULL OR job GLOB 'job:*')
) STRICT;
`
	recordingSchema = recordingTakeSchema + `
CREATE TABLE IF NOT EXISTS raw_recordings (
	scene_id TEXT NOT NULL,
	job TEXT NOT NULL,
	take_id TEXT NOT NULL,
	PRIMARY KEY (scene_id, job),
	FOREIGN KEY (scene_id, job, take_id) REFERENCES recording_takes(scene_id, job, id)
) STRICT;`
)

var (
	ErrTakeID       = errors.New("invalid take ID")
	ErrTakeConflict = errors.New("take ID is already in use")
	ErrTakeMissing  = errors.New("take is not in the catalog")
	ErrRecordingJob = errors.New("invalid recording job")
	ErrSceneDraft   = errors.New("scene is still a draft")
	ErrTakeStore    = errors.New("cannot store original recording")
)

type Take struct {
	Ref         string `json:"ref"`
	Scene       string `json:"scene,omitempty"`
	Job         string `json:"job"`
	Origin      string `json:"origin"`
	SourcePath  string `json:"source_path"`
	Script      string `json:"script,omitempty"`
	Format      string `json:"format"`
	Provider    string `json:"provider,omitempty"`
	ProviderJob string `json:"provider_job,omitempty"`
	media.ProbeResult
	revision       string
	recordedScript *recordedScript
}

func validTakeID(id string) bool {
	for part := range strings.SplitSeq(id, ":") {
		if !catalogID.MatchString(part) {
			return false
		}
	}
	return true
}

func (p *Project) ImportTake(path, sceneID, job, id string) (Identity, Take, error) {
	if !validTakeID(id) {
		return Identity{}, Take{}, fmt.Errorf("%w %q", ErrTakeID, id)
	}
	if !catalogID.MatchString(sceneID) {
		return Identity{}, Take{}, invalidSceneID(sceneID)
	}
	sourcePath, err := absoluteAudioPath(path)
	if err != nil {
		return Identity{}, Take{}, &AudioInputError{err}
	}
	stage := "recording-stage-" + rand.Text()
	facts, err := p.stageOriginal(sourcePath, stage)
	if err != nil {
		return Identity{}, Take{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	defer p.metadata.Remove(stage)
	take := Take{
		Ref: TakePrefix + id, Scene: ScenePrefix + sceneID, Job: job,
		Origin: "imported", SourcePath: sourcePath, Format: facts.Format, ProbeResult: facts,
	}

	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	jobs, err := tx.readyRecordingJobs(sceneID)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if !slices.Contains(jobs, job) {
		return Identity{}, Take{}, sceneProblem(ErrRecordingJob, job, "choose one of "+strings.Join(jobs, ", ")+" for "+take.Scene)
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Take{}, err
	}
	stored, err := tx.take(id)
	switch {
	case err == nil:
		if stored.Scene != take.Scene || stored.Job != take.Job || stored.Digest != take.Digest {
			return Identity{}, Take{}, fmt.Errorf("%w at %s", ErrTakeConflict, take.Ref)
		}
		return identity, stored, p.verifyOriginal(stored)
	case !errors.Is(err, sql.ErrNoRows):
		return Identity{}, Take{}, err
	}

	if err := tx.insertTake(&identity, &take); err != nil {
		return Identity{}, Take{}, err
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	scene, err := view.Scene(sceneID)
	if err != nil {
		return Identity{}, Take{}, err
	}
	script, err := view.captureTakeScript(scene.Scene, job)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if err := tx.saveTakeScript(take, script); err != nil {
		return Identity{}, Take{}, err
	}
	if err := view.selectFirstRecording(sceneID, job, id); err != nil {
		return Identity{}, Take{}, err
	}
	// Publish the complete original before committing any catalog reference to it.
	if err := p.publishMedia(stage, take.originalName(), take.Digest); err != nil {
		return Identity{}, Take{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	return identity, take, tx.Commit()
}

func (v *Inspection) selectFirstRecording(sceneID, job, takeID string) error {
	insert, err := v.tx.Exec(`INSERT INTO raw_recordings (scene_id, job, take_id)
		VALUES (?, ?, ?) ON CONFLICT (scene_id, job) DO NOTHING`, sceneID, job, takeID)
	if err != nil {
		return err
	}
	if selected, err := insert.RowsAffected(); err != nil || selected == 0 {
		return err
	}
	return v.refreshRecordedMix(sceneID)
}

func (tx *catalogTx) ensureRecordings() error {
	if !tx.hasRecordings {
		if _, err := tx.Exec(recordingSchema); err != nil {
			return err
		}
		tx.hasRecordings = true
	}
	return nil
}

func (tx *catalogTx) insertTake(identity *Identity, take *Take) error {
	if err := tx.ensureRecordings(); err != nil {
		return err
	}
	takeIdentity := *identity
	if err := tx.recordRevision(&takeIdentity, nil); err != nil {
		return err
	}
	take.revision = takeIdentity.Revision
	err := tx.saveTakeRow(*take)
	if err == nil && take.Scene != "" {
		*identity = takeIdentity
	}
	return err
}

func (tx *catalogTx) saveTakeRow(take Take) error {
	_, err := tx.Exec(`INSERT INTO recording_takes
		(id, scene_id, job, revision, source_path, format, digest, sample_rate, channels, frames, duration_ms, peak, downmixed_peak,
			start_trim_frames, end_trim_frames)
		VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		strings.TrimPrefix(take.Ref, TakePrefix), strings.TrimPrefix(take.Scene, ScenePrefix), take.Job,
		take.revision, []byte(take.SourcePath), take.Format, take.Digest, take.SampleRate, take.Channels,
		take.Frames, take.DurationMS, take.Peak, take.DownmixedPeak, take.StartTrimFrames, take.EndTrimFrames)
	return err
}

func (p *Project) RootPath() string { return filepath.Dir(p.metadata.Name()) }

func (p *Project) ShowTake(ref string) (Identity, Take, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return Identity{}, Take{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, take, err
}

func (c *catalogTx) requireTake(ref string) (Take, error) {
	id, ok := strings.CutPrefix(ref, TakePrefix)
	if !ok || !validTakeID(id) {
		return Take{}, fmt.Errorf("%w in %q", ErrTakeID, ref)
	}
	take, err := c.take(id)
	if errors.Is(err, sql.ErrNoRows) {
		return Take{}, fmt.Errorf("%w: %s", ErrTakeMissing, ref)
	}
	return take, err
}

func (c *catalogTx) take(id string) (Take, error) {
	if c == nil || !c.hasRecordings {
		return Take{}, sql.ErrNoRows
	}
	take := Take{Ref: TakePrefix + id, Origin: "imported"}
	var scene string
	var path []byte
	err := c.QueryRow(`SELECT COALESCE(t.scene_id, ''), t.job, t.source_path, t.format, t.digest, t.sample_rate, t.channels,
		t.frames, t.duration_ms, t.peak, t.downmixed_peak, t.start_trim_frames, t.end_trim_frames, t.revision
		FROM recording_takes t WHERE t.id = ?`, id).
		Scan(&scene, &take.Job, &path, &take.Format, &take.Digest, &take.SampleRate, &take.Channels,
			&take.Frames, &take.DurationMS, &take.Peak, &take.DownmixedPeak, &take.StartTrimFrames, &take.EndTrimFrames, &take.revision)
	if err != nil {
		return Take{}, err
	}
	if scene != "" {
		take.Scene = ScenePrefix + scene
	}
	take.SourcePath = string(path)
	if take.isAudition() {
		take.Origin = "verified_audition"
	}
	if c.hasProviderRecordings {
		err := c.QueryRow(`SELECT provider, job_ref FROM provider_recording_takes WHERE take_id = ?`, id).
			Scan(&take.Provider, &take.ProviderJob)
		switch {
		case err == nil:
			take.Origin = "provider"
		case !errors.Is(err, sql.ErrNoRows):
			return Take{}, err
		}
	}
	var scriptTexts bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='script_take_texts')`).Scan(&scriptTexts); err != nil {
		return Take{}, err
	}
	if scriptTexts {
		err := c.QueryRow("SELECT body FROM script_take_texts WHERE id = ?", id).Scan(&take.Script)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Take{}, err
		}
		if err == nil && c.hasRecordingReceipts {
			var reused bool
			err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM recording_receipts WHERE take_id = ?
				AND CASE WHEN json_valid(inputs) THEN json_type(inputs, '$.ReusedFor') = 'text' END)`, id).Scan(&reused)
			if err != nil {
				return Take{}, err
			}
			if reused {
				take.Origin = "reused"
			}
		}
	}
	return take, nil
}

func (t Take) Revision() string { return t.revision }

func (t Take) originalName() string { return recordingMediaName(t.Digest, t.Format) }

func recordingMediaName(digest, format string) string { return "recording-" + digest + "." + format }

func (p *Project) OpenTakeOriginal(take Take) (*os.File, error) {
	if !validMediaDigest(take.Digest) ||
		(take.Format != "wav" && take.Format != "mp3") {
		return nil, errors.New("invalid original recording identity")
	}
	return p.openStoredMedia(take.originalName())
}

func (p *Project) verifyOriginal(take Take) error {
	return p.verifyOriginalWith(take, media.Digest)
}

func (p *Project) verifyOriginalWith(take Take, readDigest func(io.Reader) (string, error)) error {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	defer file.Close()
	digest, err := readDigest(file)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	if digest != take.Digest {
		return fmt.Errorf("%w: retained bytes for %s do not match their digest", ErrTakeStore, take.Ref)
	}
	return nil
}
