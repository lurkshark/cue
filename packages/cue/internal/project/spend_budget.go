package project

import (
	"database/sql"
	"errors"
)

var (
	ErrSpendAmount     = errors.New("amount must be a nonnegative integer in USD micros")
	ErrJobMissing      = errors.New("provider job was not found in this project")
	ErrUnreservedSpend = errors.New("the project has unsettled provider costs without holds")
	ErrArchivedJob     = errors.New("a saved role audition job is historical")
)

func (attempt SpendAttempt) ArchivedJobError() error {
	if !attempt.Archived {
		return nil
	}
	return sceneProblem(ErrArchivedJob, attempt.Ref, "manage the live job in the project that ordered it")
}

const spendLedgerSchema = `
CREATE TABLE IF NOT EXISTS spend_budget (
	project_id TEXT PRIMARY KEY,
	limit_micros INTEGER NOT NULL CHECK (limit_micros >= 0)
) STRICT;
CREATE TABLE IF NOT EXISTS spend_grants (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	quote_id TEXT NOT NULL,
	request_digest TEXT NOT NULL,
	provider TEXT NOT NULL,
	attachments TEXT NOT NULL,
	reserve_micros INTEGER NOT NULL CHECK (reserve_micros >= 0),
	reason TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	ack_unknown_rate INTEGER NOT NULL CHECK (ack_unknown_rate IN (0, 1))
) STRICT;
CREATE TABLE IF NOT EXISTS spend_attempts (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE,
	project_id TEXT NOT NULL,
	quote_id TEXT NOT NULL,
	grant_id TEXT NOT NULL,
	hold_micros INTEGER CHECK (hold_micros >= 0),
	charge_micros INTEGER CHECK (charge_micros >= 0)
) STRICT;`

type SpendBudget struct {
	ExternalMicros     int64            `json:"external_micros"`
	ExternalCharges    []ExternalCharge `json:"external_charges"`
	LimitMicros        int64            `json:"limit_micros"`
	ConfirmedMicros    int64            `json:"confirmed_micros"`
	HeldMicros         int64            `json:"held_micros"`
	UnreservedUnknowns int64            `json:"unreserved_unknowns"`
	AvailableMicros    int64            `json:"available_micros"`
	Pending            int64            `json:"pending"`
	OverrunMicros      int64            `json:"overrun_micros"`
}

func (p *Project) Budget() (Identity, SpendBudget, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, SpendBudget{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendBudget{}, err
	}
	budget, err := tx.spendBudget()
	return identity, budget, err
}

func (p *Project) SetBudget(limit int64) (Identity, SpendBudget, error) {
	if limit < 0 {
		return Identity{}, SpendBudget{}, ErrSpendAmount
	}
	tx, err := p.beginCatalog(catalogCreate)
	if err != nil {
		return Identity{}, SpendBudget{}, err
	}
	defer tx.close()
	if !tx.hasSpendLedger {
		if _, err := tx.Exec(spendLedgerSchema); err != nil {
			return Identity{}, SpendBudget{}, err
		}
		tx.hasSpendLedger = true
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendBudget{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_budget (project_id, limit_micros) VALUES (?, ?)
		ON CONFLICT(project_id) DO UPDATE SET limit_micros = excluded.limit_micros`, identity.Project, limit); err != nil {
		return Identity{}, SpendBudget{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return Identity{}, SpendBudget{}, err
	}
	return identity, budget, tx.Commit()
}

func (tx *catalogTx) spendBudget() (SpendBudget, error) {
	budget := SpendBudget{ExternalCharges: []ExternalCharge{}}
	if tx == nil || !tx.hasSpendLedger {
		return budget, nil
	}
	err := tx.QueryRow(`WITH attempts AS (
		SELECT a.*, NOT EXISTS (
			SELECT 1 FROM role_auditions r WHERE r.job_ref = a.ref AND r.archived
		) AS live FROM spend_attempts a WHERE a.project_id = ?
	)
	SELECT
		COALESCE((SELECT limit_micros FROM spend_budget WHERE project_id = ?), 0),
		COALESCE(SUM(charge_micros), 0),
		COALESCE(SUM(hold_micros) FILTER (WHERE live AND charge_micros IS NULL), 0),
		COUNT(*) FILTER (WHERE live AND charge_micros IS NULL AND hold_micros IS NULL),
		COUNT(*) FILTER (WHERE live AND charge_micros IS NULL),
		COALESCE(SUM(MAX(0, charge_micros - COALESCE(hold_micros, 0))), 0)
		FROM attempts`, tx.projectID, tx.projectID).
		Scan(&budget.LimitMicros, &budget.ConfirmedMicros, &budget.HeldMicros, &budget.UnreservedUnknowns, &budget.Pending, &budget.OverrunMicros)
	if err != nil {
		return SpendBudget{}, err
	}
	budget.ExternalCharges, err = tx.externalCharges()
	if err != nil {
		return SpendBudget{}, err
	}
	for _, charge := range budget.ExternalCharges {
		if !addProductionAmount(&budget.ConfirmedMicros, charge.ChargeMicros) {
			return SpendBudget{}, ErrChargeRange
		}
		budget.ExternalMicros += charge.ChargeMicros
	}
	// Floor after each deduction so the sum of charges and holds cannot overflow.
	budget.AvailableMicros = max(0, max(0, budget.LimitMicros-budget.ConfirmedMicros)-budget.HeldMicros)
	return budget, nil
}

// Budget reads spending from the script's catalog snapshot. Spending changes
// do not participate in an editorial change's dependency checks.
func (r *ChangeRun) Budget() (SpendBudget, error) {
	return r.base.tx.spendBudget()
}

type SpendAttempt struct {
	NoUsableCost  bool   `json:"-"`
	Ref           string `json:"ref"`
	Quote         string `json:"quote"`
	Grant         string `json:"grant"`
	HoldMicros    *int64 `json:"hold_micros"`
	ChargeMicros  *int64 `json:"charge_micros"`
	OverrunMicros *int64 `json:"overrun_micros,omitempty"`
	Status        string `json:"status"`
	RequestSummary
	Provider       string  `json:"provider"`
	EstimateMicros *int64  `json:"estimate_micros"`
	Take           string  `json:"take,omitempty"`
	GenerationID   *string `json:"generation_id"`
	RequestID      string  `json:"request_id,omitempty"`
	FailureReason  string  `json:"failure_reason,omitempty"`
	FailureCode    string  `json:"failure_code,omitempty"`
	HTTPStatus     *int    `json:"http_status,omitempty"`
	Archived       bool    `json:"archived,omitempty"`
}

func (tx *catalogTx) spendAttemptQuery() string {
	const fields = `SELECT a.ref, a.quote_id, a.grant_id, a.hold_micros, a.charge_micros, `
	const archived = `EXISTS (SELECT 1 FROM role_auditions r WHERE r.job_ref = a.ref AND r.archived)`
	if !tx.hasSpendSubmissions {
		return fields + `'reserved', '', '', '', NULL, '', NULL, '', '', NULL, '', 0, ` + archived + ` FROM spend_attempts a`
	}
	const submission = `COALESCE(s.job, ''), COALESCE(s.request_digest, ''),
		COALESCE(s.provider, ''), s.estimate_micros, COALESCE(s.take, ''), s.generation_id, `
	attempts := ` FROM spend_attempts a LEFT JOIN spend_submissions s ON s.ref = a.ref`
	queueStatus, requestID := "", "''"
	if tx.hasFalQueue {
		attempts += ` LEFT JOIN spend_fal_queue q ON q.ref = s.ref`
		queueStatus = `WHEN s.status = 'reserved' AND q.ref IS NOT NULL THEN 'queued' `
		requestID = `COALESCE(q.request_id, '')`
	}
	if !tx.hasSpendDelivery {
		return fields + `COALESCE(s.status, 'reserved'), ` + submission + `'', '', NULL, '', 0, ` + archived + attempts
	}
	unusable := "0"
	if tx.hasUnusableCosts {
		unusable = `EXISTS (SELECT 1 FROM spend_unusable_costs u WHERE u.ref=a.ref AND u.generation_id=s.generation_id)`
	}
	return fields + `CASE ` + queueStatus + `WHEN s.status = 'reserved' AND f.ref IS NOT NULL THEN 'uncertain'
		ELSE COALESCE(s.status, 'reserved') END, ` + submission + `COALESCE(f.failure_code, ''), COALESCE(f.failure_reason, ''), f.http_status, ` + requestID + ", " + unusable + ", " + archived +
		attempts + ` LEFT JOIN spend_submission_failures f ON f.ref = s.ref`
}

func (p *Project) SpendLedger(includeExternal bool) (Identity, []SpendAttempt, []ExternalCharge, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, nil, err
	}
	attempts, err := tx.spendAttempts()
	if err != nil {
		return Identity{}, nil, nil, err
	}
	if !includeExternal {
		return identity, attempts, nil, nil
	}
	external, err := tx.externalCharges()
	return identity, attempts, external, err
}

func (tx *catalogTx) spendAttempts() ([]SpendAttempt, error) {
	return tx.readSpendAttempts("", nil)
}

func (tx *catalogTx) sceneSpendAttempts(id string) ([]SpendAttempt, error) {
	if !tx.hasRecordingQuotes {
		return nil, nil
	}
	return tx.readSpendAttempts(` AND a.quote_id IN (
		SELECT id FROM recording_quotes WHERE project_id = a.project_id AND scene_id = ?)`, []any{id})
}

func (tx *catalogTx) readSpendAttempts(filter string, args []any) ([]SpendAttempt, error) {
	attempts := []SpendAttempt{}
	if tx == nil || !tx.hasSpendLedger {
		return attempts, nil
	}
	rows, err := tx.Query(tx.spendAttemptQuery()+` WHERE a.project_id = ?`+filter+` ORDER BY a.position`, append([]any{tx.projectID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		attempt, err := scanSpendAttempt(rows)
		if err != nil {
			return nil, err
		}
		attempts = append(attempts, attempt)
	}
	return attempts, rows.Err()
}

func (p *Project) ShowSpendAttempt(ref string) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt, err := tx.spendAttempt(ref)
	return identity, attempt, err
}

func (tx *catalogTx) spendAttempt(ref string) (SpendAttempt, error) {
	missing := sceneProblem(ErrJobMissing, ref, "use a recording job reference from this project")
	if tx == nil || !tx.hasSpendLedger {
		return SpendAttempt{}, missing
	}
	attempt, err := scanSpendAttempt(tx.QueryRow(tx.spendAttemptQuery()+` WHERE a.project_id = ? AND a.ref = ?`, tx.projectID, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return SpendAttempt{}, missing
	}
	return attempt, err
}

func scanSpendAttempt(row interface{ Scan(...any) error }) (SpendAttempt, error) {
	var attempt SpendAttempt
	err := row.Scan(&attempt.Ref, &attempt.Quote, &attempt.Grant, &attempt.HoldMicros, &attempt.ChargeMicros,
		&attempt.Status, &attempt.Job, &attempt.RequestDigest, &attempt.Provider, &attempt.EstimateMicros, &attempt.Take, &attempt.GenerationID,
		&attempt.FailureCode, &attempt.FailureReason, &attempt.HTTPStatus, &attempt.RequestID, &attempt.NoUsableCost, &attempt.Archived)
	if err == nil && attempt.ChargeMicros != nil {
		overrun := *attempt.ChargeMicros
		if attempt.HoldMicros != nil {
			overrun = max(0, overrun-*attempt.HoldMicros)
		}
		attempt.OverrunMicros = &overrun
	}
	return attempt, err
}
