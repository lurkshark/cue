package project

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const SoundPrefix = "sound:"
const SoundStage = "sound"

var (
	ErrSoundID       = errors.New("invalid sound ID")
	ErrSoundMissing  = errors.New("sound is not in the catalog")
	ErrSoundConflict = errors.New("sound ID is already in use")
	ErrSoundRange    = errors.New("sound selection is empty or outside the recording")
)

const soundSchema = `
CREATE TABLE IF NOT EXISTS sound_assets (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE,
	digest TEXT NOT NULL,
	frames INTEGER NOT NULL CHECK (frames > 0),
	source_digest TEXT NOT NULL,
	source_sample_rate INTEGER NOT NULL,
	source_start_frame INTEGER NOT NULL,
	source_end_frame INTEGER NOT NULL
) STRICT;`

type Sound struct {
	Ref              string `json:"ref"`
	Digest           string `json:"digest"`
	Frames           int64  `json:"frames"`
	SampleRate       int64  `json:"sample_rate"`
	Channels         int    `json:"channels"`
	DurationMS       int64  `json:"duration_ms"`
	SourceDigest     string `json:"source_digest"`
	SourceSampleRate int64  `json:"source_sample_rate"`
	SourceStartFrame int64  `json:"source_start_frame"`
	SourceEndFrame   int64  `json:"source_end_frame"`
}

func (s *Sound) setFormat() {
	s.SampleRate, s.Channels = media.StereoRate, 2
	s.DurationMS = media.DurationMS(s.Frames, s.SampleRate)
}

func (s Sound) Probe() media.ProbeResult {
	var facts media.ProbeResult
	facts.Digest, facts.SampleRate, facts.Channels, facts.Frames, facts.DurationMS =
		s.Digest, s.SampleRate, s.Channels, s.Frames, s.DurationMS
	return facts
}

func (s Sound) wavName() string { return "sound-" + s.Digest + ".wav" }

func soundRef(id string) (string, error) {
	if !catalogID.MatchString(id) {
		return "", sceneProblem(ErrSoundID, id, "use a bare ID such as blade or garden-bell")
	}
	return SoundPrefix + id, nil
}

const soundColumns = "ref, digest, frames, source_digest, source_sample_rate, source_start_frame, source_end_frame"

func scanSound(scan func(...any) error) (Sound, error) {
	var s Sound
	err := scan(&s.Ref, &s.Digest, &s.Frames, &s.SourceDigest, &s.SourceSampleRate, &s.SourceStartFrame, &s.SourceEndFrame)
	s.setFormat()
	return s, err
}

func (c *catalogTx) requireSound(ref string) (Sound, error) {
	if c != nil && c.hasSounds {
		s, err := scanSound(c.QueryRow("SELECT "+soundColumns+" FROM sound_assets WHERE ref = ?", ref).Scan)
		if !errors.Is(err, sql.ErrNoRows) {
			return s, err
		}
	}
	return Sound{}, sceneProblem(ErrSoundMissing, ref, "choose a reference from cue sounds")
}

func (c *catalogTx) requireNewSound(ref string) error {
	_, err := c.requireSound(ref)
	switch {
	case err == nil:
		return soundConflict(ref)
	case errors.Is(err, ErrSoundMissing):
		return nil
	default:
		return err
	}
}

func soundConflict(ref string) error {
	return sceneProblem(ErrSoundConflict, ref, "choose an unused sound ID")
}

func (c *catalogTx) saveSound(s Sound) error {
	if !c.hasSounds {
		if _, err := c.Exec(soundSchema); err != nil {
			return err
		}
		c.hasSounds = true
	}
	_, err := c.Exec("INSERT INTO sound_assets ("+soundColumns+") VALUES (?, ?, ?, ?, ?, ?, ?)",
		s.Ref, s.Digest, s.Frames, s.SourceDigest, s.SourceSampleRate, s.SourceStartFrame, s.SourceEndFrame)
	return err
}

func (p *Project) Sounds() (Identity, []Sound, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	list := []Sound{}
	if tx != nil {
		defer tx.close()
		if tx.hasSounds {
			rows, err := tx.Query("SELECT " + soundColumns + " FROM sound_assets ORDER BY position")
			if err != nil {
				return Identity{}, nil, err
			}
			defer rows.Close()
			for rows.Next() {
				s, err := scanSound(rows.Scan)
				if err != nil {
					return Identity{}, nil, err
				}
				list = append(list, s)
			}
			if err := rows.Err(); err != nil {
				return Identity{}, nil, err
			}
		}
	}
	id, err := tx.identity(p.initial)
	return id, list, err
}

func (p *Project) ShowSound(ref string) (Identity, Sound, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	s, err := tx.requireSound(ref)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	id, err := tx.identity(p.initial)
	return id, s, err
}

func IsRetainedPlaybackRef(ref string) bool {
	return strings.HasPrefix(ref, TakePrefix) || strings.HasPrefix(ref, EditPrefix) || strings.HasPrefix(ref, SoundPrefix) || strings.HasPrefix(ref, PlacementMixPrefix) || strings.HasPrefix(ref, MixArtifactPrefix) || strings.HasPrefix(ref, DeliveryPrefix)
}

// ShowPlaybackSource also accepts library assets, which have no review scene.
func (p *Project) ShowPlaybackSource(ref string) (Identity, ReviewSource, error) {
	if !strings.HasPrefix(ref, SoundPrefix) {
		return p.ShowReviewSource(ref)
	}
	id, s, err := p.ShowSound(ref)
	return id, ReviewSource{Ref: s.Ref, Stage: SoundStage, ProbeResult: s.Probe()}, err
}

func (p *Project) ImportSound(id, input string, startMS, endMS int64) (Identity, Sound, error) {
	ref, err := soundRef(id)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	if startMS < 0 || endMS < 0 || endMS != 0 && endMS <= startMS {
		return Identity{}, Sound{}, sceneProblem(ErrSoundRange, input, "use 0 <= START_MS < END_MS")
	}
	bounds := func(rate int64) (int64, int64) {
		if endMS == 0 {
			return 0, math.MaxInt64
		}
		return media.FrameAtMS(startMS, rate), media.FrameAtMS(endMS, rate)
	}
	window, err := p.readSoundInput(input, bounds)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	start, end := int64(0), window.Frames
	if endMS != 0 {
		var valid bool
		start, end, valid = window.WindowAtMS(startMS, endMS)
		if !valid {
			return Identity{}, Sound{}, sceneProblem(ErrSoundRange, input, "choose a nonempty range within the source duration")
		}
	}
	if end <= start {
		return Identity{}, Sound{}, sceneProblem(ErrSoundRange, input, "choose a recording with at least one frame")
	}

	stage := "sound-stage-" + rand.Text()
	hash := sha256.New()
	if err := p.stageMedia(stage, func(file *os.File) error {
		return window.WriteStereoSelection(io.MultiWriter(file, hash), end-start)
	}); err != nil {
		return Identity{}, Sound{}, err
	}
	defer p.metadata.Remove(stage)
	s := Sound{
		Ref: ref, Digest: fmt.Sprintf("%x", hash.Sum(nil)), Frames: media.StereoFrames(end-start, window.SampleRate),
		SourceDigest: window.Digest, SourceSampleRate: window.SampleRate, SourceStartFrame: start, SourceEndFrame: end,
	}
	s.setFormat()

	tx, err := p.beginCatalog(catalogCreate)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	defer tx.close()
	if err := tx.requireNewSound(ref); err != nil {
		return Identity{}, Sound{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	if err := tx.ensureSchema(); err != nil {
		return Identity{}, Sound{}, err
	}
	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, Sound{}, err
	}
	created, err := p.publishSound(tx, stage, s)
	if err != nil {
		return Identity{}, Sound{}, err
	}
	if err := tx.Commit(); err != nil {
		if created {
			p.metadata.Remove(s.wavName())
		}
		return Identity{}, Sound{}, err
	}
	return identity, s, nil
}

func (p *Project) readSoundInput(input string, bounds func(int64) (int64, int64)) (media.Window, error) {
	if IsRetainedPlaybackRef(input) {
		_, source, err := p.ShowPlaybackSource(input)
		if err != nil {
			return media.Window{}, err
		}
		window, err := p.ReadReviewExcerpt(source, bounds)
		if err != nil {
			return media.Window{}, sceneProblem(ErrReviewSource, input, err.Error())
		}
		return window, nil
	}
	path, err := absoluteAudioPath(input)
	if err != nil {
		return media.Window{}, &AudioInputError{err}
	}
	window, err := media.ReadWindow(path, bounds)
	if err != nil {
		return media.Window{}, &AudioInputError{err}
	}
	return window, nil
}

func (p *Project) openSoundWAV(s Sound) (*os.File, error) {
	if !validMediaDigest(s.Digest) {
		return nil, sceneProblem(ErrReviewSource, s.Ref, "invalid retained WAV digest")
	}
	file, err := p.openStoredMedia(s.wavName())
	if err != nil {
		return nil, sceneProblem(ErrReviewSource, s.Ref, err.Error())
	}
	return file, nil
}

func (p *Project) publishSound(tx *catalogTx, stage string, s Sound) (bool, error) {
	if err := tx.saveSound(s); err != nil {
		return false, err
	}
	created, err := p.linkMedia(stage, s.wavName(), s.Digest)
	if err != nil {
		// Check whether an existing digest path failed verification.
		if _, statErr := p.metadata.Lstat(s.wavName()); statErr == nil {
			return false, sceneProblem(ErrReviewSource, s.Ref, err.Error())
		}
	}
	return created, err
}

func (p *Project) ExportSound(ref, path string) (Identity, error) {
	id, s, err := p.ShowSound(ref)
	if err != nil {
		return Identity{}, err
	}
	file, err := p.openSoundWAV(s)
	if err != nil {
		return Identity{}, err
	}
	defer file.Close()
	err = WriteAudioExport(path, func(out io.Writer) error {
		hash := sha256.New()
		if _, err := io.Copy(io.MultiWriter(out, hash), file); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != s.Digest {
			return sceneProblem(ErrReviewSource, s.Ref, "retained WAV differs from its digest")
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrReviewSource) {
		err = exportDestinationError(path, err)
	}
	return id, err
}
