package project

import (
	"database/sql"
	"errors"
)

var (
	ErrSpendAmount = errors.New("amount must be a nonnegative integer in USD micros")
	ErrJobMissing  = errors.New("provider job was not found in this project")
)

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
	LimitMicros        int64 `json:"limit_micros"`
	ConfirmedMicros    int64 `json:"confirmed_micros"`
	HeldMicros         int64 `json:"held_micros"`
	UnreservedUnknowns int64 `json:"unreserved_unknowns"`
	AvailableMicros    int64 `json:"available_micros"`
	Pending            int64 `json:"pending"`
	OverrunMicros      int64 `json:"overrun_micros"`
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
	var budget SpendBudget
	if tx == nil || !tx.hasSpendLedger {
		return budget, nil
	}
	err := tx.QueryRow(`SELECT
		COALESCE((SELECT limit_micros FROM spend_budget WHERE project_id = ?), 0),
		COALESCE(SUM(charge_micros), 0),
		COALESCE(SUM(hold_micros) FILTER (WHERE charge_micros IS NULL), 0),
		COUNT(*) FILTER (WHERE charge_micros IS NULL AND hold_micros IS NULL),
		COUNT(*) FILTER (WHERE charge_micros IS NULL),
		COALESCE(SUM(MAX(0, charge_micros - COALESCE(hold_micros, 0))), 0)
		FROM spend_attempts WHERE project_id = ?`, tx.projectID, tx.projectID).
		Scan(&budget.LimitMicros, &budget.ConfirmedMicros, &budget.HeldMicros, &budget.UnreservedUnknowns, &budget.Pending, &budget.OverrunMicros)
	if err != nil {
		return SpendBudget{}, err
	}
	// Floor after each deduction so the sum of charges and holds cannot overflow.
	budget.AvailableMicros = max(0, max(0, budget.LimitMicros-budget.ConfirmedMicros)-budget.HeldMicros)
	return budget, nil
}

type SpendAttempt struct {
	Ref          string `json:"ref"`
	Quote        string `json:"quote"`
	Grant        string `json:"grant"`
	HoldMicros   *int64 `json:"hold_micros"`
	ChargeMicros *int64 `json:"charge_micros"`
}

const spendAttemptFields = `ref, quote_id, grant_id, hold_micros, charge_micros`

func (p *Project) SpendAttempts() (Identity, []SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	attempts := []SpendAttempt{}
	if tx == nil || !tx.hasSpendLedger {
		return identity, attempts, nil
	}
	rows, err := tx.Query(`SELECT `+spendAttemptFields+` FROM spend_attempts WHERE project_id = ? ORDER BY position`, identity.Project)
	if err != nil {
		return Identity{}, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		attempt, err := scanSpendAttempt(rows)
		if err != nil {
			return Identity{}, nil, err
		}
		attempts = append(attempts, attempt)
	}
	return identity, attempts, rows.Err()
}

func (p *Project) ShowSpendAttempt(ref string) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	missing := sceneProblem(ErrJobMissing, ref, "use a job reference from cue jobs")
	if tx == nil || !tx.hasSpendLedger {
		return Identity{}, SpendAttempt{}, missing
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt, err := scanSpendAttempt(tx.QueryRow(`SELECT `+spendAttemptFields+` FROM spend_attempts WHERE project_id = ? AND ref = ?`, identity.Project, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, SpendAttempt{}, missing
	}
	return identity, attempt, err
}

func scanSpendAttempt(row interface{ Scan(...any) error }) (SpendAttempt, error) {
	var attempt SpendAttempt
	err := row.Scan(&attempt.Ref, &attempt.Quote, &attempt.Grant, &attempt.HoldMicros, &attempt.ChargeMicros)
	return attempt, err
}
