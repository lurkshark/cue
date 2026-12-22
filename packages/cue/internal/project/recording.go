package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	TakePrefix      = "take:"
	performanceJob  = "performance"
	recordingSchema = `
CREATE TABLE recording_takes (
	id TEXT PRIMARY KEY NOT NULL,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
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
	UNIQUE (scene_id, job, id)
) STRICT;
CREATE TABLE raw_recordings (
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
	ErrSilentAudio  = errors.New("recording has no nonzero samples")
	ErrTakeStore    = errors.New("cannot store original recording")
)

type RecordingInputError struct{ Err error }

func (e *RecordingInputError) Error() string { return e.Err.Error() }
func (e *RecordingInputError) Unwrap() error { return e.Err }

type Take struct {
	Ref        string `json:"ref"`
	Scene      string `json:"scene"`
	Job        string `json:"job"`
	Origin     string `json:"origin"`
	SourcePath string `json:"source_path"`
	Format     string `json:"format"`
	media.ProbeResult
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
	sourcePath := path
	if !filepath.IsAbs(path) {
		caller, err := physicalCaller()
		if err != nil {
			return Identity{}, Take{}, &RecordingInputError{err}
		}
		// Preserve the meaning of a symlink followed by ".." in a caller path.
		sourcePath = caller + string(filepath.Separator) + path
	}
	stage := "recording-stage-" + rand.Text()
	facts, err := p.stageRecording(sourcePath, stage)
	if err != nil {
		return Identity{}, Take{}, err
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

	if !tx.hasRecordings {
		if _, err := tx.Exec(recordingSchema); err != nil {
			return Identity{}, Take{}, err
		}
	}
	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, Take{}, err
	}
	if _, err := tx.Exec(`INSERT INTO recording_takes
		(id, scene_id, job, revision, source_path, format, digest, sample_rate, channels, frames, duration_ms, peak, downmixed_peak)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, sceneID, job, identity.Revision, []byte(take.SourcePath), take.Format, take.Digest, take.SampleRate, take.Channels,
		take.Frames, take.DurationMS, take.Peak, take.DownmixedPeak); err != nil {
		return Identity{}, Take{}, err
	}
	if _, err := tx.Exec(`INSERT INTO raw_recordings (scene_id, job, take_id)
		VALUES (?, ?, ?) ON CONFLICT (scene_id, job) DO NOTHING`, sceneID, job, id); err != nil {
		return Identity{}, Take{}, err
	}
	// Publish the complete original before committing any catalog reference to it.
	if err := p.publishOriginal(stage, take); err != nil {
		return Identity{}, Take{}, err
	}
	return identity, take, tx.Commit()
}

func (p *Project) publishOriginal(stage string, take Take) error {
	name := take.originalName()
	switch err := p.metadata.Link(stage, name); {
	case errors.Is(err, fs.ErrExist):
		return p.verifyOriginal(take)
	case err != nil:
		return fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	// Sync the published name before SQLite durably commits the reference.
	if runtime.GOOS != "windows" {
		dir, err := p.metadata.Open(".")
		if err == nil {
			err = errors.Join(dir.Sync(), dir.Close())
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTakeStore, errors.Join(err, p.metadata.Remove(name)))
		}
	}
	return nil
}

func (p *Project) stageRecording(path, stage string) (media.ProbeResult, error) {
	input, err := media.OpenAudio(path)
	if err != nil {
		return media.ProbeResult{}, &RecordingInputError{err}
	}
	defer input.Close()

	file, err := p.metadata.OpenFile(stage, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return media.ProbeResult{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	var complete bool
	defer func() {
		if !complete {
			file.Close()
			p.metadata.Remove(stage)
		}
	}()
	if _, err := io.Copy(file, input); err != nil {
		return media.ProbeResult{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return media.ProbeResult{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	facts, err := media.Inspect(file, path)
	if err != nil {
		return media.ProbeResult{}, &RecordingInputError{err}
	}
	if facts.Peak == 0 {
		return media.ProbeResult{}, ErrSilentAudio
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return media.ProbeResult{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	complete = true
	return facts, nil
}

func (p *Project) RootPath() string { return filepath.Dir(p.metadata.Name()) }

func (p *Project) ShowTake(ref string) (Identity, Take, error) {
	id, ok := strings.CutPrefix(ref, TakePrefix)
	if !ok || !validTakeID(id) {
		return Identity{}, Take{}, fmt.Errorf("%w in %q", ErrTakeID, ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.take(id)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Take{}, fmt.Errorf("%w: %s", ErrTakeMissing, ref)
	}
	if err != nil {
		return Identity{}, Take{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, take, err
}

func (c *catalogTx) take(id string) (Take, error) {
	if c == nil || !c.hasRecordings {
		return Take{}, sql.ErrNoRows
	}
	take := Take{Ref: TakePrefix + id, Origin: "imported"}
	var scene string
	var path []byte
	err := c.QueryRow(`SELECT scene_id, job, source_path, format, digest, sample_rate, channels,
		frames, duration_ms, peak, downmixed_peak FROM recording_takes WHERE id = ?`, id).
		Scan(&scene, &take.Job, &path, &take.Format, &take.Digest, &take.SampleRate, &take.Channels,
			&take.Frames, &take.DurationMS, &take.Peak, &take.DownmixedPeak)
	take.Scene, take.SourcePath = ScenePrefix+scene, string(path)
	return take, err
}

func (t Take) originalName() string { return "recording-" + t.Digest + "." + t.Format }

func (p *Project) OpenTakeOriginal(take Take) (*os.File, error) {
	if _, err := hex.DecodeString(take.Digest); err != nil || len(take.Digest) != 64 ||
		(take.Format != "wav" && take.Format != "mp3") {
		return nil, errors.New("invalid original recording identity")
	}
	name := take.originalName()
	info, err := p.metadata.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("original recording must be a regular file")
	}
	file, err := p.metadata.Open(name)
	if err != nil {
		return nil, err
	}
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		file.Close()
		return nil, errors.New("original recording changed while opening it")
	}
	return file, nil
}

func (p *Project) verifyOriginal(take Take) error {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	defer file.Close()
	digest, err := media.Digest(file)
	if err != nil || digest != take.Digest {
		return fmt.Errorf("%w: retained bytes for %s do not match their digest", ErrTakeStore, take.Ref)
	}
	return nil
}
