package project

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrInvalidMark = errors.New("invalid source mark")

const takeMarkSchema = `
CREATE TABLE IF NOT EXISTS take_marks (
	take_id TEXT NOT NULL REFERENCES recording_takes(id),
	name TEXT NOT NULL,
	digest TEXT NOT NULL,
	start_ms INTEGER NOT NULL,
	end_ms INTEGER NOT NULL,
	PRIMARY KEY (take_id, name)
) STRICT;`

type TakeMark struct {
	Take    string `json:"take"`
	Name    string `json:"name"`
	Digest  string `json:"digest"`
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
}

func (p *Project) MarkTake(mark TakeMark) (Identity, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(mark.Take)
	if err != nil {
		return Identity{}, sceneProblem(err, mark.Take, "choose a retained recording")
	}
	if mark.Digest != take.Digest {
		return Identity{}, sceneProblem(ErrReviewSource, take.Ref, "use the digest of the audio you heard")
	}
	if err := p.verifyOriginal(take); err != nil {
		return Identity{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	invalid := func(detail string) (Identity, error) {
		return Identity{}, sceneProblem(ErrInvalidMark, mark.Name, detail)
	}
	if !catalogID.MatchString(mark.Name) || mark.StartMS < 0 || mark.EndMS < mark.StartMS || mark.EndMS > take.DurationMS {
		return invalid("supply a bare name and ordered whole-millisecond bounds in the original take")
	}

	stored, err := tx.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
	if err != nil {
		return Identity{}, err
	}
	scene, err := stored.document()
	if err != nil {
		return Identity{}, err
	}
	cue := timingCue(scene.Cues, mark.Name)
	start := media.FrameAtMS(mark.StartMS, take.SampleRate)
	end := min(take.Frames, media.FrameAtMS(mark.EndMS, take.SampleRate))
	if mark.StartMS == mark.EndMS {
		if cue.ID != "" || start >= take.Frames {
			return invalid("use a distinct marker name and a point before the end of the take")
		}
	} else if take.Job != performanceJob || cue.Kind != "dialogue" || start >= end {
		return invalid("use a dialogue cue ID and a nonempty span on its performance take")
	}

	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, err
	}
	prior, err := tx.takeMark(take, mark.Name)
	if err != nil {
		return Identity{}, err
	}
	if prior != nil && *prior == mark {
		return identity, nil
	}
	if err := tx.saveTakeMark(mark); err != nil {
		return Identity{}, err
	}
	// A hosted apply must reject a concurrent change to confirmation evidence.
	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, err
	}
	return identity, tx.Commit()
}

func (tx *catalogTx) saveTakeMark(mark TakeMark) error {
	if !tx.hasTakeMarks {
		if _, err := tx.Exec(takeMarkSchema); err != nil {
			return err
		}
		tx.hasTakeMarks = true
	}
	_, err := tx.Exec(`INSERT INTO take_marks (take_id, name, digest, start_ms, end_ms)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(take_id, name) DO UPDATE
		SET digest = excluded.digest, start_ms = excluded.start_ms, end_ms = excluded.end_ms`,
		strings.TrimPrefix(mark.Take, TakePrefix), mark.Name, mark.Digest, mark.StartMS, mark.EndMS)
	return err
}

func (c *catalogTx) takeMark(take Take, name string) (*TakeMark, error) {
	if c == nil || !c.hasTakeMarks || take.Ref == "" {
		return nil, nil
	}
	mark := TakeMark{Take: take.Ref, Name: name}
	err := c.QueryRow(`SELECT digest, start_ms, end_ms FROM take_marks WHERE take_id = ? AND name = ?`,
		strings.TrimPrefix(take.Ref, TakePrefix), name).Scan(&mark.Digest, &mark.StartMS, &mark.EndMS)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &mark, err
}

func (c *catalogTx) confirmedDialogueMark(take Take, cue Cue) (*TakeMark, error) {
	if cue.Kind != "dialogue" {
		return nil, nil
	}
	mark, err := c.takeMark(take, cue.ID)
	if err != nil {
		return nil, err
	}
	if mark == nil || mark.Digest != take.Digest || mark.StartMS >= mark.EndMS {
		return nil, nil
	}
	return mark, nil
}
