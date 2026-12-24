package project

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const retainedAuditionSchema = `
CREATE TABLE IF NOT EXISTS retained_auditions (
	handle TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	source_digest TEXT NOT NULL,
	wav_digest TEXT NOT NULL,
	stage TEXT NOT NULL,
	start_frame INTEGER NOT NULL,
	end_frame INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
) STRICT;`

var ErrAuditionMissing = errors.New("audition is not retained in this project")

type RetainedAudition struct {
	Handle, Label, SourceDigest, Stage string
	StartFrame, EndFrame, ExpiresAt    int64
	WAVDigest                          string
}

type RunAudition struct {
	RetainedAudition
	Audio media.Audio
}

func auditionWAVName(digest string) string { return "audition-" + digest + ".wav" }

func (p *Project) writeRunAuditions(tx *catalogTx, auditions []RunAudition, published *[]string) error {
	if len(auditions) == 0 {
		return nil
	}
	if _, err := tx.Exec(retainedAuditionSchema); err != nil {
		return err
	}
	for _, audition := range auditions {
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		digest := sha256.New()
		temp := "audition-stage-" + rand.Text()
		if err := p.stageMedia(temp, func(file *os.File) error { return audition.Audio.WriteWAV(io.MultiWriter(file, digest)) }); err != nil {
			return err
		}
		audition.WAVDigest = fmt.Sprintf("%x", digest.Sum(nil))
		name := auditionWAVName(audition.WAVDigest)
		created, err := p.linkMedia(temp, name, audition.WAVDigest)
		p.metadata.Remove(temp)
		if err != nil {
			return err
		}
		if created {
			*published = append(*published, name)
		}
		if _, err := tx.Exec(`INSERT INTO retained_auditions
			(handle, label, source_digest, wav_digest, stage, start_frame, end_frame, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, audition.Handle, audition.Label, audition.SourceDigest,
			audition.WAVDigest, audition.Stage, audition.StartFrame, audition.EndFrame, audition.ExpiresAt); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) RetainedAudition(handle string) (Identity, RetainedAudition, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, RetainedAudition{}, err
	}
	if tx == nil {
		return Identity{}, RetainedAudition{}, ErrAuditionMissing
	}
	defer tx.close()
	if exists, err := tx.hasDeliveryTable("retained_auditions"); err != nil {
		return Identity{}, RetainedAudition{}, err
	} else if !exists {
		return Identity{}, RetainedAudition{}, ErrAuditionMissing
	}
	a := RetainedAudition{Handle: handle}
	err = tx.QueryRow(`SELECT label, source_digest, wav_digest, stage, start_frame, end_frame, expires_at
		FROM retained_auditions WHERE handle = ?`, handle).
		Scan(&a.Label, &a.SourceDigest, &a.WAVDigest, &a.Stage, &a.StartFrame, &a.EndFrame, &a.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrAuditionMissing
	}
	if err != nil {
		return Identity{}, RetainedAudition{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, a, err
}

func (p *Project) OpenRetainedAudition(digest string) (*os.File, error) {
	if !validMediaDigest(digest) || strings.ToLower(digest) != digest {
		return nil, ErrAuditionMissing
	}
	return p.openStoredMedia(auditionWAVName(digest))
}
