package project

import (
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const voiceListeningSchema = `
CREATE TABLE IF NOT EXISTS voice_listening_samples (
	position INTEGER PRIMARY KEY,
	voice_id TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	source_path BLOB NOT NULL,
	source_digest TEXT NOT NULL,
	format TEXT NOT NULL CHECK (format IN ('wav', 'mp3')),
	UNIQUE (voice_id, source_digest)
) STRICT;`

const voiceGenerationSchema = `
CREATE TABLE IF NOT EXISTS voice_generation_events (
	position INTEGER PRIMARY KEY,
	voice_id TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	source_path BLOB NOT NULL,
	source_digest TEXT NOT NULL,
	digest TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	withdrawal_reason TEXT NOT NULL,
	source_take TEXT NOT NULL DEFAULT '',
	source_job TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX IF NOT EXISTS voice_generation_latest ON voice_generation_events (voice_id, position DESC);`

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
	switch {
	case !c.hasVoiceSamples:
		if _, err := c.Exec(voiceListeningSchema + voiceGenerationSchema); err != nil {
			return err
		}
	case !c.hasReferenceProvenance:
		// Older schemas allowed only one sample event at each revision.
		// Hosted apply can commit several assignments in one revision.
		if _, err := c.Exec(`
			ALTER TABLE voice_listening_samples RENAME TO old_listening_samples;
			ALTER TABLE voice_generation_events RENAME TO old_generation_events;
			DROP INDEX voice_generation_latest;` + voiceListeningSchema + voiceGenerationSchema + `
			INSERT INTO voice_listening_samples SELECT * FROM old_listening_samples;
			INSERT INTO voice_generation_events
				(position, voice_id, revision, source_path, source_digest, digest, duration_ms, withdrawal_reason)
				SELECT * FROM old_generation_events;
			DROP TABLE old_listening_samples;
			DROP TABLE old_generation_events;`); err != nil {
			return err
		}
	}
	c.hasVoiceSamples, c.hasReferenceProvenance = true, true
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
	exists, err := tx.hasListeningSample(id, sample.SourceDigest)
	if err != nil {
		return Identity{}, err
	}
	if !exists {
		if err := tx.recordRevision(&identity, nil); err != nil {
			return Identity{}, err
		}
		if err := tx.insertListeningSample(id, identity.Revision, sample); err != nil {
			return Identity{}, err
		}
	}
	if err := p.publishMedia(stage, sample.filename(), sample.SourceDigest); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	return identity, tx.Commit()
}

func (c *catalogTx) hasListeningSample(id, digest string) (bool, error) {
	if !c.hasVoiceSamples {
		return false, nil
	}
	var exists bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM voice_listening_samples WHERE voice_id = ? AND source_digest = ?)`, id, digest).Scan(&exists)
	return exists, err
}

func (c *catalogTx) insertListeningSample(id, revision string, sample ListeningSample) error {
	_, err := c.Exec(`INSERT INTO voice_listening_samples (voice_id, revision, source_path, source_digest, format)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (voice_id, source_digest) DO NOTHING`,
		id, revision, []byte(sample.SourcePath), sample.SourceDigest, sample.format)
	return err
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

const referenceExcerptMS = 3500

func (p *Project) listeningExcerpt(sample ListeningSample) (media.Window, error) {
	if !validMediaDigest(sample.SourceDigest) || (sample.format != "wav" && sample.format != "mp3") {
		return media.Window{}, errors.New("invalid listening sample identity")
	}
	return p.referenceExcerpt(sample.filename(), sample.SourceDigest)
}

func (p *Project) referenceExcerpt(name, digest string) (media.Window, error) {
	file, err := p.openStoredMedia(name)
	if err != nil {
		return media.Window{}, err
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, name, func(rate int64) (int64, int64) {
		return 0, referenceExcerptMS * rate / 1000
	})
	if err != nil {
		return media.Window{}, err
	}
	if window.Digest != digest || window.Frames == 0 {
		return media.Window{}, errors.New("reference sample does not match its recorded audio identity")
	}
	return window, nil
}
