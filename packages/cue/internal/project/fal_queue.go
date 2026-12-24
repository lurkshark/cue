package project

import (
	"errors"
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

func (p *Project) RecordFalEnqueue(sub ProviderSubmission, requestID string) (Identity, SpendAttempt, error) {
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
	if attempt.Provider != fal || attempt.Status != "reserved" || !ValidFalRequestID(requestID) {
		return Identity{}, SpendAttempt{}, ErrFalJobNotPollable
	}
	if !tx.hasFalQueue {
		if _, err := tx.Exec(spendFalQueueSchema); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO spend_fal_queue (ref, request_id, scene_revision) VALUES (?, ?, ?)`,
		sub.Ref, requestID, sub.sceneRevision); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt.Status, attempt.RequestID = "queued", requestID
	return identity, attempt, tx.Commit()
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
		(attempt.Status != "queued" && attempt.Status != "ready") {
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
	sub.quote, err = tx.recordingQuote(attempt.Quote, identity.Project)
	if err != nil {
		return ProviderSubmission{}, err
	}
	err = tx.QueryRow(`SELECT scene_revision FROM spend_fal_queue WHERE ref = ?`, ref).Scan(&sub.sceneRevision)
	return sub, err
}
