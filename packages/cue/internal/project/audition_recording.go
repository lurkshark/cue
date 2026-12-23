package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const auditionTakePrefix = "audition:"

func (t Take) isAudition() bool { return strings.HasPrefix(t.Job, JobPrefix) }

func (p *Project) ImportAudition(path, quoteID, receiptPath string) (Identity, Take, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, Take{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	quote, err := tx.recordingQuote(quoteID, p.initial.Project)
	if err != nil {
		return Identity{}, Take{}, err
	}
	frozen := quote.AuditionRequest()
	if frozen == nil {
		return Identity{}, Take{}, sceneProblem(ErrAuditionJob, quoteID, "use a quote from cue cast or production.audition")
	}
	id := auditionTakePrefix + quoteID
	ref := TakePrefix + id
	request, receipt, err := readRecordingReceipt(receiptPath, ref, true)
	if err != nil {
		return Identity{}, Take{}, err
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
	// Keep audition originals private to the owner. As with other retained
	// audio, the catalog binds the bytes by digest and never rewrites them.
	if err := p.metadata.Chmod(stage, 0o600); err != nil {
		return Identity{}, Take{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}

	take := Take{
		Ref: ref, Scene: ScenePrefix + quote.sceneID, Job: JobPrefix + quoteID,
		Origin: "verified_audition", SourcePath: sourcePath, Format: facts.Format, ProbeResult: facts,
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Take{}, err
	}
	stored, err := tx.take(id)
	switch {
	case err == nil:
		if stored.Scene != take.Scene || stored.Job != take.Job || stored.Digest != take.Digest {
			return Identity{}, Take{}, fmt.Errorf("%w at %s", ErrTakeConflict, ref)
		}
		if err := p.verifyOriginal(stored); err != nil {
			return Identity{}, Take{}, sceneProblem(ErrReviewSource, ref, err.Error())
		}
		take = stored
	case errors.Is(err, sql.ErrNoRows):
		if err := tx.insertTake(&identity, &take); err != nil {
			return Identity{}, Take{}, err
		}
	default:
		return Identity{}, Take{}, err
	}
	if _, err := tx.bindRecordingReceipt(take, request, receipt, *frozen); err != nil {
		return Identity{}, Take{}, err
	}
	created, err := p.linkMedia(stage, take.originalName(), take.Digest)
	if err != nil {
		return Identity{}, Take{}, fmt.Errorf("%w: %w", ErrTakeStore, err)
	}
	if err := tx.Commit(); err != nil {
		if created {
			p.metadata.Remove(take.originalName())
		}
		return Identity{}, Take{}, err
	}
	return identity, take, nil
}

func (c *catalogTx) auditionTake(job string) (Take, error) {
	quoteID, ok := strings.CutPrefix(job, JobPrefix)
	if !ok || !strings.HasPrefix(quoteID, RecordingQuotePrefix) || !validTakeID(quoteID) {
		return Take{}, sceneProblem(ErrAuditionJob, job, "use the job reference from cue import audition")
	}
	ref := TakePrefix + auditionTakePrefix + quoteID
	take, err := c.requireTake(ref)
	if errors.Is(err, ErrTakeMissing) || err == nil && take.Job != job {
		return Take{}, sceneProblem(ErrAuditionJob, job, "use the job reference of a successfully imported audition")
	}
	return take, err
}

func (c *catalogTx) verifyAuditionReceipt(take Take) error {
	invalid := sceneProblem(ErrAuditionJob, take.Ref, "use a verified audition retained with its exact recording receipt")
	if !take.isAudition() || c == nil || !c.hasRecordingReceipts {
		return invalid
	}
	var receipt RecordingReceipt
	var body string
	err := c.QueryRow(`SELECT request_digest, provider, audio_sha256, inputs FROM recording_receipts
		WHERE take_id = ? ORDER BY position LIMIT 1`, strings.TrimPrefix(take.Ref, TakePrefix)).
		Scan(&receipt.RequestDigest, &receipt.Provider, &receipt.AudioSHA256, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return invalid
	}
	if err != nil {
		return err
	}
	var inputs compiledRequestInputs
	if json.Unmarshal([]byte(body), &inputs) != nil || inputs.Route.Adapter != seedAudition || !inputs.verifies(receipt, take) {
		return invalid
	}
	return nil
}
