package project

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrSubmissionRoute    = errors.New("live submission requires an OpenRouter quote")
	ErrSubmissionReuse    = errors.New("a verified recording already matches this request")
	ErrSubmissionRecovery = errors.New("the retained delivery for this request needs recovery")
	ErrSubmissionAudio    = errors.New("OpenRouter did not deliver a complete, nonsilent MP3")
	ErrSubmissionDelivery = errors.New("could not retain the OpenRouter recording")
)

const spendSubmissionSchema = `
CREATE TABLE IF NOT EXISTS spend_grant_policies (
	grant_id TEXT PRIMARY KEY REFERENCES spend_grants(id),
	policy TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS spend_submissions (
	ref TEXT PRIMARY KEY REFERENCES spend_attempts(ref),
	job TEXT NOT NULL,
	provider TEXT NOT NULL,
	request_digest TEXT NOT NULL,
	estimate_micros INTEGER,
	status TEXT NOT NULL CHECK (status IN ('reserved', 'failed', 'ready')),
	take TEXT,
	generation_id TEXT
) STRICT;
CREATE INDEX IF NOT EXISTS spend_submissions_by_request ON spend_submissions(request_digest);`

const providerRecordingSchema = `
CREATE TABLE provider_recording_takes (
	take_id TEXT PRIMARY KEY REFERENCES recording_takes(id),
	scene_revision TEXT NOT NULL,
	provider TEXT NOT NULL,
	job_ref TEXT NOT NULL UNIQUE
) STRICT;`

// OpenRouterSubmission returns a retained attempt or a new durable reservation.
// Only a new reservation carries a body to send.
type OpenRouterSubmission struct {
	Identity
	SpendAttempt
	Body          []byte
	quote         RecordingQuote
	sceneRevision string
}

func (tx *catalogTx) ensureSpendSubmissionSchema() error {
	if tx.hasSpendSubmissions {
		return nil
	}
	if _, err := tx.Exec(spendSubmissionSchema); err != nil {
		return err
	}
	tx.hasSpendSubmissions = true
	return nil
}

func (p *Project) PrepareOpenRouter(quoteID, grantID string, now func() time.Time, checkTransport func() error) (OpenRouterSubmission, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	quote, err := tx.recordingQuote(quoteID, identity.Project)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	terms, err := tx.submissionGrant(grantID, quote)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	if quote.summary.Provider != openRouter {
		return OpenRouterSubmission{}, sceneProblem(ErrSubmissionRoute, quoteID, "use an OpenRouter quote")
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	existing, err := view.replaySubmission(quote, grantID)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	if existing.Ref != "" {
		return OpenRouterSubmission{Identity: identity, SpendAttempt: existing}, nil
	}
	if err := view.checkSubmissionReuse(quote); err != nil {
		return OpenRouterSubmission{}, err
	}
	at := now()
	if at.UnixMilli() >= *quote.summary.ExpiresAt {
		return OpenRouterSubmission{}, sceneProblem(ErrQuoteExpired, quoteID, quote.refreshInstruction())
	}
	if err := tx.checkQuotePermissions(quote); err != nil {
		return OpenRouterSubmission{}, err
	}
	if !at.Before(terms.ExpiresAt) {
		return OpenRouterSubmission{}, sceneProblem(ErrGrantExpired, grantID, "obtain a new grant with a future deadline")
	}
	if err := tx.checkSubmissionPolicy(grantID); err != nil {
		return OpenRouterSubmission{}, err
	}
	if err := checkTransport(); err != nil {
		return OpenRouterSubmission{}, err
	}
	request, err := view.currentQuoteRequest(quote.sceneID, quote.request, CompileOptions{IncludeAudio: true})
	switch {
	case isQuoteInputBlocker(err):
		return OpenRouterSubmission{}, sceneProblem(ErrQuoteStale, quoteID, err.Error()+". To refresh, "+quote.refreshInstruction())
	case err != nil:
		return OpenRouterSubmission{}, err
	case !matchesQuotedInputs(request, quote.summary):
		return OpenRouterSubmission{}, sceneProblem(ErrQuoteStale, quoteID, quote.refreshInstruction())
	}
	wire, err := encodeWireJob(request)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	body, err := json.Marshal(wire.Body)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	scene, err := tx.scene(quote.sceneID)
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return OpenRouterSubmission{}, err
	}
	at = now()
	if !at.Before(terms.ExpiresAt) {
		return OpenRouterSubmission{}, sceneProblem(ErrGrantExpired, grantID, "obtain a new grant with a future deadline")
	}
	if err := quote.checkGrantTerms(terms, at); err != nil {
		return OpenRouterSubmission{}, err
	}
	if budget.UnreservedUnknowns != 0 {
		return OpenRouterSubmission{}, sceneProblem(ErrUnreservedSpend, grantID,
			fmt.Sprintf("reconcile %d unsettled attempts without holds before placing a new order", budget.UnreservedUnknowns))
	}
	if budget.LimitMicros == 0 || terms.ReserveMicros > budget.AvailableMicros {
		return OpenRouterSubmission{}, sceneProblem(ErrBudgetUnavailable, grantID,
			fmt.Sprintf("the grant requires %d micros and the project has %d available", terms.ReserveMicros, budget.AvailableMicros))
	}
	attempt := SpendAttempt{
		Ref: JobPrefix + "j_" + rand.Text(), Quote: quoteID, Grant: grantID,
		HoldMicros: &terms.ReserveMicros, Status: "reserved", RequestSummary: request.RequestSummary,
		Provider: request.Via, EstimateMicros: quote.summary.EstimateMicros,
	}
	if err := tx.ensureSpendSubmissionSchema(); err != nil {
		return OpenRouterSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_attempts (ref, project_id, quote_id, grant_id, hold_micros)
		VALUES (?, ?, ?, ?, ?)`, attempt.Ref, identity.Project, quoteID, grantID, terms.ReserveMicros); err != nil {
		return OpenRouterSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_submissions (ref, job, provider, request_digest, estimate_micros, status)
		VALUES (?, ?, ?, ?, ?, ?)`, attempt.Ref, attempt.Job, attempt.Provider, attempt.RequestDigest, attempt.EstimateMicros, attempt.Status); err != nil {
		return OpenRouterSubmission{}, err
	}
	if err := tx.Commit(); err != nil {
		return OpenRouterSubmission{}, err
	}
	return OpenRouterSubmission{
		Identity: identity, SpendAttempt: attempt, Body: body, quote: quote,
		sceneRevision: scene.revision,
	}, nil
}

func (v *Inspection) replaySubmission(quote RecordingQuote, grantID string) (SpendAttempt, error) {
	tx := v.tx
	query := tx.spendAttemptQuery() + ` WHERE a.project_id = ? AND (a.quote_id = ? OR a.grant_id = ?`
	args := []any{tx.projectID, quote.summary.Quote, grantID}
	order := `a.position`
	if tx.hasSpendSubmissions {
		query += ` OR (s.provider = ? AND s.request_digest = ?)`
		args = append(args, quote.summary.Provider, quote.summary.RequestDigest)
		order = `(s.status = 'ready') DESC, a.position`
	}
	attempt, err := scanSpendAttempt(tx.QueryRow(query+`) ORDER BY `+order+` LIMIT 1`, args...))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return SpendAttempt{}, nil
	case err != nil:
		return SpendAttempt{}, err
	case attempt.Status != "ready":
		return attempt, nil
	}
	take, err := tx.take(strings.TrimPrefix(attempt.Take, TakePrefix))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SpendAttempt{}, err
	}
	if err != nil || take.ProviderJob != attempt.Ref || take.Provider != attempt.Provider || v.project.verifyOriginal(take) != nil {
		return SpendAttempt{}, sceneProblem(ErrSubmissionRecovery, attempt.Ref, "inspect the retained job and restore the original bytes for "+attempt.Take)
	}
	return attempt, nil
}

func (v *Inspection) checkSubmissionReuse(quote RecordingQuote) error {
	reuse, err := v.inspectRequestReuse(quote.sceneID, "", quote.request, make(map[string]string), true, CompileOptions{})
	if err != nil {
		return err
	}
	if reuse.RequestStatus == requestMatched {
		return sceneProblem(ErrSubmissionReuse, reuse.RequestTake, "play the matching recording with cue listen "+reuse.RequestTake)
	}
	if reuse.RequestStatus == requestInvalid {
		return sceneProblem(ErrSubmissionRecovery, quote.summary.Quote, "restore the original bytes and receipt for the matching recording")
	}
	return nil
}

func (p *Project) FailOpenRouter(ref string, generationID *string) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return ErrJobMissing
	}
	defer tx.close()
	if err := tx.finishSubmission(ref, "failed", "", generationID); err != nil {
		return err
	}
	return tx.Commit()
}

func (tx *catalogTx) finishSubmission(ref, status, take string, generationID *string) error {
	if !tx.hasSpendSubmissions {
		return ErrJobMissing
	}
	result, err := tx.Exec(`UPDATE spend_submissions SET status = ?, take = NULLIF(?, ''), generation_id = ?
		WHERE ref = ? AND status = 'reserved' AND ref IN (SELECT ref FROM spend_attempts WHERE project_id = ?)`,
		status, take, generationID, ref, tx.projectID)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated != 1 {
		return sceneProblem(ErrJobMissing, ref, "use a reserved provider attempt from this project")
	}
	return nil
}

func (p *Project) AcceptOpenRouter(sub OpenRouterSubmission, data []byte, generationID *string) (Identity, SpendAttempt, error) {
	facts, err := media.Inspect(bytes.NewReader(data), "OpenRouter speech.mp3")
	if err != nil || facts.Format != "mp3" || facts.Peak == 0 {
		return Identity{}, SpendAttempt{}, sceneProblem(ErrSubmissionAudio, sub.Ref, "inspect the attempt and reconcile its hold")
	}
	stage := "recording-stage-" + rand.Text()
	if err := p.stageMedia(stage, func(file *os.File) error {
		_, err := io.Copy(file, bytes.NewReader(data))
		return err
	}); err != nil {
		return Identity{}, SpendAttempt{}, ErrSubmissionDelivery
	}
	defer p.metadata.Remove(stage)
	return p.retainOpenRouter(sub, stage, facts, generationID)
}

func (p *Project) retainOpenRouter(sub OpenRouterSubmission, stage string, facts media.ProbeResult, generationID *string) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx == nil {
		return Identity{}, SpendAttempt{}, ErrJobMissing
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	quote, attempt := sub.quote, sub.SpendAttempt
	takeID := strings.TrimPrefix(sub.Ref, JobPrefix)
	take := Take{Ref: TakePrefix + takeID, Scene: ScenePrefix + quote.sceneID,
		Job: sub.Job, Format: facts.Format, ProbeResult: facts}
	selectTake := quote.request.audition == nil
	if !selectTake {
		take.Job = sub.Ref
	} else if sub.Revision != identity.Revision {
		// The POST authorized a frozen request. A later edit can affect
		// selection eligibility without affecting the historical delivery.
		view := Inspection{Identity: identity, project: p, tx: tx}
		selectTake, err = view.matchesQuoteRequest(quote.sceneID, quote.request, quote.summary, CompileOptions{})
		if err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if err := tx.insertTake(&identity, &take); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if !tx.hasProviderRecordings {
		if _, err := tx.Exec(providerRecordingSchema); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO provider_recording_takes (take_id, scene_revision, provider, job_ref)
		VALUES (?, ?, ?, ?)`, takeID, sub.sceneRevision, sub.Provider, sub.Ref); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	receipt := RecordingReceipt{Provider: sub.Provider, AudioSHA256: facts.Digest}
	if _, err := tx.bindRecordingReceipt(take, quote.request, receipt, quote.request); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if selectTake {
		if err := tx.selectFirstRecording(quote.sceneID, sub.Job, takeID); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if err := tx.finishSubmission(sub.Ref, "ready", take.Ref, generationID); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if err := p.publishMedia(stage, take.originalName(), take.Digest); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt.Status, attempt.Take, attempt.GenerationID = "ready", take.Ref, generationID
	return identity, attempt, nil
}
