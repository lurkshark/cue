package project

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const voiceSamplesSchema = `
CREATE TABLE voice_listening_samples (
	position INTEGER PRIMARY KEY,
	voice_id TEXT NOT NULL,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	source_path BLOB NOT NULL,
	source_digest TEXT NOT NULL,
	format TEXT NOT NULL CHECK (format IN ('wav', 'mp3')),
	UNIQUE (voice_id, source_digest)
) STRICT;
CREATE TABLE voice_generation_events (
	position INTEGER PRIMARY KEY,
	voice_id TEXT NOT NULL,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	source_path BLOB NOT NULL,
	source_digest TEXT NOT NULL,
	digest TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	withdrawal_reason TEXT NOT NULL
) STRICT;
CREATE INDEX voice_generation_latest ON voice_generation_events (voice_id, position DESC);`

var ErrVoiceSampleStore = errors.New("cannot access retained voice sample")

type VoiceDetails struct {
	Voice
	GenerationReference   *GenerationReference   `json:"generation_reference"`
	GenerationWithdrawals []GenerationWithdrawal `json:"generation_withdrawals"`
}

type ListeningSample struct {
	SourcePath   string
	SourceDigest string
	format       string
	WAV          []byte
}

func (s ListeningSample) filename() string {
	return "voice-listening-" + s.SourceDigest + "." + s.format
}

func (p *Project) beginVoiceSampleWrite(id string) (*catalogTx, Identity, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return nil, Identity{}, err
	}
	_, err = tx.requireVoice(id)
	identity := p.initial
	if err == nil {
		identity, err = tx.identity(identity)
	}
	if err != nil {
		if tx != nil {
			tx.close()
		}
		return nil, Identity{}, err
	}
	return tx, identity, nil
}

func (c *catalogTx) ensureVoiceSamples() error {
	if c.hasVoiceSamples {
		return nil
	}
	if _, err := c.Exec(voiceSamplesSchema); err != nil {
		return err
	}
	c.hasVoiceSamples = true
	return nil
}

func (p *Project) AttachListeningSample(id, path string) (Identity, error) {
	sourcePath, err := absoluteAudioPath(path)
	if err != nil {
		return Identity{}, &AudioInputError{err}
	}
	stage := "voice-listening-stage-" + rand.Text()
	facts, err := p.stageOriginal(sourcePath, stage)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	defer p.metadata.Remove(stage)
	sample := ListeningSample{SourcePath: sourcePath, SourceDigest: facts.Digest, format: facts.Format}

	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, err
	}
	defer tx.close()
	if err := tx.ensureVoiceSamples(); err != nil {
		return Identity{}, err
	}
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM voice_listening_samples WHERE voice_id = ? AND source_digest = ?)`,
		id, sample.SourceDigest).Scan(&exists); err != nil {
		return Identity{}, err
	}
	if !exists {
		if err := tx.recordRevision(&identity, nil); err != nil {
			return Identity{}, err
		}
		if _, err := tx.Exec(`INSERT INTO voice_listening_samples (voice_id, revision, source_path, source_digest, format)
			VALUES (?, ?, ?, ?, ?)`, id, identity.Revision, []byte(sample.SourcePath), sample.SourceDigest, sample.format); err != nil {
			return Identity{}, err
		}
	}
	if err := p.publishMedia(stage, sample.filename(), sample.SourceDigest); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	return identity, tx.Commit()
}

func (p *Project) CompareVoice(id string) (Identity, Voice, []ListeningSample, error) {
	id = strings.TrimPrefix(id, VoicePrefix)
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Voice{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	voice, err := tx.requireVoice(id)
	if err != nil {
		return Identity{}, Voice{}, nil, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Voice{}, nil, err
	}
	samples, err := tx.listeningSamples(id)
	if err != nil {
		return Identity{}, Voice{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, Voice{}, nil, err
	}
	for i := range samples {
		wav, err := p.listeningClip(samples[i])
		if err != nil {
			return Identity{}, Voice{}, nil, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
		}
		samples[i].WAV = wav
	}
	return identity, voice, samples, nil
}

func (c *catalogTx) listeningSamples(id string) ([]ListeningSample, error) {
	samples := []ListeningSample{}
	if !c.hasVoiceSamples {
		return samples, nil
	}
	rows, err := c.Query(`SELECT source_path, source_digest, format FROM voice_listening_samples WHERE voice_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sample ListeningSample
		var path []byte
		if err := rows.Scan(&path, &sample.SourceDigest, &sample.format); err != nil {
			return nil, err
		}
		sample.SourcePath = string(path)
		samples = append(samples, sample)
	}
	return samples, rows.Err()
}

func (p *Project) listeningClip(sample ListeningSample) ([]byte, error) {
	const clipMS = 3500
	if !validMediaDigest(sample.SourceDigest) || (sample.format != "wav" && sample.format != "mp3") {
		return nil, errors.New("invalid listening sample identity")
	}
	file, err := p.openStoredMedia(sample.filename())
	if err != nil {
		return nil, err
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, sample.filename(), func(rate int64) (int64, int64) {
		return 0, clipMS * rate / 1000
	})
	if err != nil {
		return nil, err
	}
	if window.Digest != sample.SourceDigest {
		return nil, errors.New("listening sample does not match its source digest")
	}
	frames := min(window.Frames, clipMS*window.SampleRate/1000)
	return window.WAV(frames, media.CompactRate, 1, window.MixMethod(frames)), nil
}
