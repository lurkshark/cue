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
		return Identity{}, Take{}, sceneProblem(ErrAuditionJob, quoteID, "use a quote from cue cast, production.audition, or cue test-line")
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
		Ref: ref, Scene: quote.SceneRef(), Job: JobPrefix + quoteID,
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
		if err := tx.recordRoleAudition(quote, take.Job, "playable", take.Ref); err != nil {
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
	if c != nil && c.hasProviderRecordings {
		var id string
		err := c.QueryRow(`SELECT take_id FROM provider_recording_takes WHERE job_ref = ?`, job).Scan(&id)
		if err == nil {
			return c.take(id)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Take{}, err
		}
	}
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
	inputs, err := c.auditionReceiptInputs(take)
	if err == nil && inputs.Route.Adapter != seedAudition {
		return sceneProblem(ErrAuditionJob, take.Ref, "use an original voice audition as a generation reference")
	}
	return err
}

func (c *catalogTx) auditionReceiptInputs(take Take) (compiledRequestInputs, error) {
	invalid := sceneProblem(ErrAuditionJob, take.Ref, "use a verified audition retained with its exact recording receipt")
	var inputs compiledRequestInputs
	if !take.isAudition() || c == nil || !c.hasRecordingReceipts {
		return inputs, invalid
	}
	var receipt RecordingReceipt
	var body string
	err := c.QueryRow(`SELECT request_digest, provider, audio_sha256, inputs FROM recording_receipts
		WHERE take_id = ? ORDER BY position LIMIT 1`, strings.TrimPrefix(take.Ref, TakePrefix)).
		Scan(&receipt.RequestDigest, &receipt.Provider, &receipt.AudioSHA256, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return inputs, invalid
	}
	if err != nil {
		return inputs, err
	}
	if json.Unmarshal([]byte(body), &inputs) != nil ||
		(inputs.Route.Adapter != seedAudition && inputs.Route.Adapter != seedLineTest) || !inputs.verifies(receipt, take) {
		return inputs, invalid
	}
	return inputs, nil
}

func (v *Inspection) auditionSpeech(take Take, inputs compiledRequestInputs) (string, []string, error) {
	source := *inputs.Audition
	if source.Canonical == "" {
		// Before canonical words were retained, the request digest is needed
		// to establish that the current cue still describes the original audio.
		request, err := v.CompileAudition(strings.TrimPrefix(take.Scene, ScenePrefix), source)
		if isCompileBlocker(err) || errors.Is(err, ErrAuditionLine) || errors.Is(err, ErrSceneMissing) || errors.Is(err, ErrSceneRetired) {
			return "", nil, nil
		}
		if err != nil {
			return "", nil, err
		}
		if request.RequestDigest != inputs.Request.RequestDigest {
			return "", nil, nil
		}
		source.Canonical = request.audition.Canonical
	}
	if source.Voice != "" {
		return source.Canonical, []string{source.Voice}, nil
	}
	// A casting quote may predate a role assignment. An explicit reference
	// assignment ties that original audition to a role for local comparison.
	if !v.tx.hasReferenceProvenance {
		return source.Canonical, nil, nil
	}
	rows, err := v.tx.Query(`SELECT voice_id FROM voice_generation_events
		WHERE source_take = ? AND source_digest = ? GROUP BY voice_id ORDER BY MIN(position)`, take.Ref, take.Digest)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var voices []string
	for rows.Next() {
		var voice string
		if err := rows.Scan(&voice); err != nil {
			return "", nil, err
		}
		voices = append(voices, voice)
	}
	return source.Canonical, voices, rows.Err()
}
