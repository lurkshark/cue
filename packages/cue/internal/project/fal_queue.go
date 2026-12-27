package project

import (
	"errors"
	"net/http"
	"regexp"
)

var (
	ErrFalJobNotPollable = errors.New("this job has no pollable fal request")
	falRequestID         = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

// The queue stores fal-specific state alongside existing spend attempts.
const spendFalQueueSchema = `
CREATE TABLE IF NOT EXISTS spend_fal_queue (
	ref TEXT PRIMARY KEY REFERENCES spend_submissions(ref),
	request_id TEXT NOT NULL UNIQUE,
	scene_revision TEXT NOT NULL
) STRICT;`

func ValidFalRequestID(id string) bool {
	return falRequestID.MatchString(id)
}

func (p *Project) KeepFalAcknowledgment(sub ProviderSubmission) error {
	if sub.Provider != fal || !ValidFalRequestID(sub.RequestID) {
		return ErrFalJobNotPollable
	}
	return p.keepProviderResponse(sub, nil, "", nil)
}

func (v *Inspection) recoverFalEnqueue(attempt SpendAttempt) (Identity, SpendAttempt, error) {
	if attempt.Status == "queued" && ValidFalRequestID(attempt.RequestID) {
		return v.Identity, attempt, nil
	}
	invalid := sceneProblem(ErrSubmissionRecovery, attempt.Ref, "restore the original fal queue acknowledgment for this job")
	if (attempt.Status != "reserved" && attempt.Status != "uncertain") || attempt.Take != "" || attempt.GenerationID != nil {
		return Identity{}, SpendAttempt{}, invalid
	}
	name := keptDeliveryDir(attempt.Ref)
	root, err := openStorageDirectory(v.project.metadata, name)
	if err != nil {
		return Identity{}, SpendAttempt{}, invalid
	}
	kept, _, err := readKeptResponse(root, v.Project, attempt)
	root.Close()
	if err != nil || !ValidFalRequestID(kept.RequestID) || kept.Digest != "" || kept.GenerationID != nil {
		return Identity{}, SpendAttempt{}, invalid
	}
	tx := v.tx
	quote, err := tx.recordingQuote(attempt.Quote, v.Project)
	if err != nil || quote.summary.Provider != fal || quote.request.RequestSummary != kept.Request || quote.sceneID != kept.Scene {
		return Identity{}, SpendAttempt{}, invalid
	}
	scene, err := tx.sceneAt(kept.Scene, kept.SceneRevision)
	if err != nil || kept.SceneRevision == "" || scene.revision != kept.SceneRevision {
		return Identity{}, SpendAttempt{}, invalid
	}
	if !tx.hasFalQueue {
		if _, err := tx.Exec(spendFalQueueSchema); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO spend_fal_queue (ref, request_id, scene_revision) VALUES (?, ?, ?)`,
		attempt.Ref, kept.RequestID, kept.SceneRevision); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if attempt.Status == "uncertain" {
		if _, err := tx.Exec(`DELETE FROM spend_submission_failures WHERE ref = ?`, attempt.Ref); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
		attempt.FailureCode, attempt.HTTPStatus = "", nil
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	v.project.metadata.RemoveAll(name)
	attempt.Status, attempt.RequestID = "queued", kept.RequestID
	return v.Identity, attempt, nil
}

// PrepareFalPoll resolves a retained queue request or verifies its local result.
func (p *Project) PrepareFalPoll(ref string) (ProviderSubmission, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.spendAttempt(ref)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if attempt.Provider != fal || !ValidFalRequestID(attempt.RequestID) ||
		(attempt.Status != "queued" && attempt.Status != "ready" && attempt.Status != "failed") {
		return ProviderSubmission{}, sceneProblem(ErrFalJobNotPollable, ref, "inspect the retained attempt with cue show "+ref)
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return ProviderSubmission{}, err
	}
	sub := ProviderSubmission{Identity: identity, SpendAttempt: attempt}
	if attempt.Status == "ready" {
		view := Inspection{Identity: identity, project: p, tx: tx}
		sub.Identity, sub.SpendAttempt, err = view.finalizeProviderDelivery(attempt)
		return sub, err
	}
	if attempt.Status == "failed" {
		if attempt.FailureCode == "" || attempt.HTTPStatus == nil {
			return ProviderSubmission{}, sceneProblem(ErrFalJobNotPollable, ref, "inspect the retained attempt with cue show "+ref)
		}
		return sub, nil
	}
	sub.quote, err = tx.recordingQuote(attempt.Quote, identity.Project)
	if err != nil {
		return ProviderSubmission{}, err
	}
	err = tx.QueryRow(`SELECT scene_revision FROM spend_fal_queue WHERE ref = ?`, ref).Scan(&sub.sceneRevision)
	return sub, err
}

func (p *Project) RecordFalResultFailure(sub ProviderSubmission, code string, status int) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.spendAttempt(sub.Ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if attempt.Provider != fal || attempt.RequestID != sub.RequestID {
		return Identity{}, SpendAttempt{}, sceneProblem(ErrFalJobNotPollable, sub.Ref, "inspect the retained attempt with cue show "+sub.Ref)
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if attempt.Status == "ready" {
		view := Inspection{Identity: identity, project: p, tx: tx}
		return view.finalizeProviderDelivery(attempt)
	}
	if attempt.Status != "queued" {
		return identity, attempt, nil
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		if _, err := tx.Exec(`UPDATE spend_submissions SET status = 'failed' WHERE ref = ?`, sub.Ref); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
		attempt.Status = "failed"
	}
	if _, err := tx.Exec(`INSERT INTO spend_submission_failures (ref, failure_code, http_status) VALUES (?, ?, ?)
		ON CONFLICT(ref) DO UPDATE SET failure_code = excluded.failure_code, http_status = excluded.http_status`,
		sub.Ref, code, status); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt.FailureCode, attempt.HTTPStatus = code, &status
	return identity, attempt, tx.Commit()
}
