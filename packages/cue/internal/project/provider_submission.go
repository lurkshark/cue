package project

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrSubmissionRoute    = errors.New("live submission requires a supported provider quote")
	ErrSubmissionReuse    = errors.New("a verified recording already matches this request")
	ErrSubmissionRecovery = errors.New("the retained delivery for this request needs recovery")
	ErrSubmissionAudio    = errors.New("the provider did not deliver complete, nonsilent audio")
	ErrSubmissionDelivery = errors.New("could not retain the provider recording")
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

// ProviderSubmission returns a retained attempt or a new durable reservation.
// Only a new reservation carries a body to send.
type ProviderSubmission struct {
	Identity
	SpendAttempt
	Body          []byte
	Endpoint      string
	quote         RecordingQuote
	sceneRevision string
}

func (tx *catalogTx) ensureSpendSubmissionSchema() error {
	if !tx.hasSpendSubmissions {
		if _, err := tx.Exec(spendSubmissionSchema); err != nil {
			return err
		}
		tx.hasSpendSubmissions = true
	}
	if !tx.hasSpendDelivery {
		if _, err := tx.Exec(spendDeliverySchema); err != nil {
			return err
		}
		tx.hasSpendDelivery = true
	}
	return nil
}

func (p *Project) PrepareSubmission(quoteID, grantID string, now func() time.Time, checkTransport func(string) error) (ProviderSubmission, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return ProviderSubmission{}, err
	}
	quote, err := tx.recordingQuote(quoteID, identity.Project)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if inherited, err := tx.inheritedSpendingRef("inherited_spend_grants", grantID); err != nil {
		return ProviderSubmission{}, err
	} else if inherited {
		return ProviderSubmission{}, sceneProblem(ErrInheritedOrder, grantID, "prepare a new order in this project and obtain a new grant")
	}
	terms, err := tx.submissionGrant(grantID, quote)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if quote.summary.Provider != openRouter && quote.summary.Provider != fal {
		return ProviderSubmission{}, sceneProblem(ErrSubmissionRoute, quoteID, "use an OpenRouter or fal quote")
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	existing, err := view.replaySubmission(quote, grantID)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if existing.Ref != "" {
		return ProviderSubmission{Identity: identity, SpendAttempt: existing}, nil
	}
	if err := view.checkSubmissionReuse(quote); err != nil {
		return ProviderSubmission{}, err
	}
	at := now()
	if at.UnixMilli() >= *quote.summary.ExpiresAt {
		return ProviderSubmission{}, sceneProblem(ErrQuoteExpired, quoteID, quote.refreshInstruction())
	}
	if err := tx.checkQuotePermissions(quote); err != nil {
		return ProviderSubmission{}, err
	}
	if !at.Before(terms.ExpiresAt) {
		return ProviderSubmission{}, sceneProblem(ErrGrantExpired, grantID, "obtain a new grant with a future deadline")
	}
	if err := tx.checkSubmissionPolicy(grantID); err != nil {
		return ProviderSubmission{}, err
	}
	task, err := p.checkRegenerationOrder(tx, quote)
	if err != nil {
		return ProviderSubmission{}, err
	}
	grantVersion, err := tx.grantRegenerationVersion(grantID)
	if err != nil {
		return ProviderSubmission{}, err
	}
	var decisionVersion string
	if task != nil {
		decisionVersion = task.IssueVersion
	}
	if grantVersion != decisionVersion {
		return ProviderSubmission{}, sceneProblem(ErrGrantScope, grantID, "obtain a grant for the quote under the current regeneration choice")
	}
	if err := checkTransport(quote.summary.Provider); err != nil {
		return ProviderSubmission{}, err
	}
	request, err := view.currentQuoteRequest(quote.sceneID, quote.request, CompileOptions{IncludeAudio: true})
	switch {
	case isQuoteInputBlocker(err):
		return ProviderSubmission{}, sceneProblem(ErrQuoteStale, quoteID, err.Error()+". To refresh, "+quote.refreshInstruction())
	case err != nil:
		return ProviderSubmission{}, err
	case !matchesQuotedInputs(request, quote.summary):
		return ProviderSubmission{}, sceneProblem(ErrQuoteStale, quoteID, quote.refreshInstruction())
	}
	wire, err := encodeWireJob(request)
	if err != nil {
		return ProviderSubmission{}, err
	}
	sceneRevision, err := quote.submissionSceneRevision(tx)
	if err != nil {
		return ProviderSubmission{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return ProviderSubmission{}, err
	}
	at = now()
	if !at.Before(terms.ExpiresAt) {
		return ProviderSubmission{}, sceneProblem(ErrGrantExpired, grantID, "obtain a new grant with a future deadline")
	}
	if err := quote.checkGrantTerms(terms, at); err != nil {
		return ProviderSubmission{}, err
	}
	if budget.UnreservedUnknowns != 0 {
		return ProviderSubmission{}, sceneProblem(ErrUnreservedSpend, grantID,
			fmt.Sprintf("reconcile %d unsettled attempts without holds before placing a new order", budget.UnreservedUnknowns))
	}
	if budget.LimitMicros == 0 || terms.ReserveMicros > budget.AvailableMicros {
		return ProviderSubmission{}, sceneProblem(ErrBudgetUnavailable, grantID,
			fmt.Sprintf("the grant requires %d micros and the project has %d available", terms.ReserveMicros, budget.AvailableMicros))
	}
	attempt := SpendAttempt{
		Ref: JobPrefix + "j_" + rand.Text(), Quote: quoteID, Grant: grantID,
		HoldMicros: &terms.ReserveMicros, Status: "reserved", RequestSummary: request.RequestSummary,
		Provider: request.Via, EstimateMicros: quote.summary.EstimateMicros,
	}
	if err := tx.ensureSpendSubmissionSchema(); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_attempts (ref, project_id, quote_id, grant_id, hold_micros)
		VALUES (?, ?, ?, ?, ?)`, attempt.Ref, identity.Project, quoteID, grantID, terms.ReserveMicros); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_submissions (ref, job, provider, request_digest, estimate_micros, status)
		VALUES (?, ?, ?, ?, ?, ?)`, attempt.Ref, attempt.Job, attempt.Provider, attempt.RequestDigest, attempt.EstimateMicros, attempt.Status); err != nil {
		return ProviderSubmission{}, err
	}
	if err := tx.recordRoleAudition(quote, attempt.Ref, "pending", ""); err != nil {
		return ProviderSubmission{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProviderSubmission{}, err
	}
	return ProviderSubmission{
		Identity: identity, SpendAttempt: attempt, Body: wire.Body, Endpoint: wire.Endpoint, quote: quote,
		sceneRevision: sceneRevision,
	}, nil
}

func (v *Inspection) replaySubmission(quote RecordingQuote, grantID string) (SpendAttempt, error) {
	tx := v.tx
	attempt, err := scanSpendAttempt(tx.QueryRow(tx.spendAttemptQuery()+`
		WHERE a.project_id = ? AND (a.quote_id = ? OR a.grant_id = ?)
		ORDER BY a.position LIMIT 1`, tx.projectID, quote.summary.Quote, grantID))
	if errors.Is(err, sql.ErrNoRows) {
		attempt, err = v.blockingRequestAttempt(quote.summary.Provider, quote.summary.RequestDigest)
	}
	if err != nil {
		return SpendAttempt{}, err
	}
	if attempt.Status != "ready" {
		return attempt, nil
	}
	take, err := tx.take(strings.TrimPrefix(attempt.Take, TakePrefix))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SpendAttempt{}, err
	}
	if err != nil || take.ProviderJob != attempt.Ref || take.Provider != attempt.Provider || v.project.verifyOriginal(take) != nil {
		return SpendAttempt{}, sceneProblem(ErrSubmissionRecovery, attempt.Ref, "restore the original bytes for "+attempt.Take+" before continuing submission "+attempt.Ref)
	}
	return attempt, nil
}

func (v *Inspection) blockingRequestAttempt(provider, digest string) (SpendAttempt, error) {
	tx := v.tx
	if !tx.hasSpendSubmissions {
		return SpendAttempt{}, nil
	}
	attempts, err := tx.readSpendAttempts(` AND s.provider = ? AND s.request_digest = ?`, []any{provider, digest})
	if err != nil {
		return SpendAttempt{}, err
	}
	var blocking SpendAttempt
	for _, attempt := range attempts {
		if attempt.Status == "ready" {
			return attempt, nil
		}
		if blocking.Ref != "" {
			continue
		}
		blocks, err := v.blocksNewSubmission(attempt)
		if err != nil {
			return SpendAttempt{}, err
		}
		if blocks {
			blocking = attempt
		}
	}
	return blocking, nil
}

func (v *Inspection) blocksNewSubmission(attempt SpendAttempt) (bool, error) {
	if attempt.Archived {
		return false, nil
	}
	if attempt.ChargeMicros == nil || attempt.Take != "" {
		return true, nil
	}
	switch attempt.Status {
	case "failed", "uncertain", "reserved":
		// An order reservation can be settled once it has timed out or has
		// a complete response. The retained response checks below still apply.
	case "queued":
		// A settled fal result failure is still pollable, but no longer blocks a new order.
		if attempt.Provider != fal || attempt.FailureCode == "" {
			return true, nil
		}
	default:
		return true, nil
	}
	kept, err := v.project.hasKeptDelivery(attempt)
	if err != nil || kept {
		return kept, err
	}
	if !v.tx.hasSpendDelivery {
		return false, nil
	}
	var receipt bool
	err = v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_delivery_receipts WHERE ref = ?)`, attempt.Ref).Scan(&receipt)
	return receipt, err
}

func (v *Inspection) checkSubmissionReuse(quote RecordingQuote) error {
	reuse, err := v.inspectRequestReuse(quote.sceneID, "", quote.request, make(map[string]string), true, CompileOptions{})
	if err != nil {
		return err
	}
	if reuse.RequestStatus == requestMatched {
		return sceneProblem(ErrSubmissionReuse, reuse.RequestTake, "listen to the matching recording "+reuse.RequestTake)
	}
	if reuse.RequestStatus == requestInvalid {
		return sceneProblem(ErrSubmissionRecovery, quote.summary.Quote, "restore the original bytes and receipt for the matching recording")
	}
	return nil
}

func (p *Project) FailSubmission(ref, code, reason string, httpStatus *int, generationID *string, rejected bool) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return ErrJobMissing
	}
	defer tx.close()
	attempt, err := tx.spendAttempt(ref)
	if err != nil || attempt.Status != "reserved" {
		return err
	}
	// A rejection has an explicit HTTP outcome. For ambiguous exchanges,
	// the reservation and failure together describe an uncertain delivery.
	if rejected {
		if _, err := tx.Exec(`UPDATE spend_submissions SET status = 'failed' WHERE ref = ?`, ref); err != nil {
			return err
		}
		if err := tx.updateRoleAudition(ref, "failed", ""); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE spend_submissions SET generation_id = ? WHERE ref = ?`, generationID, ref); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO spend_submission_failures (ref, failure_code, http_status, failure_reason) VALUES (?, ?, ?, NULLIF(?, ''))`,
		ref, code, httpStatus, reason); err != nil {
		return err
	}
	return tx.Commit()
}
