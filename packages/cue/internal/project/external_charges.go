package project

import (
	"database/sql"
	"errors"
	"math"
	"strings"
)

const externalChargeSchema = `
CREATE TABLE IF NOT EXISTS spend_external_charges (
 position INTEGER PRIMARY KEY,
 project_id TEXT NOT NULL,
 provider TEXT NOT NULL CHECK (provider IN ('openrouter', 'fal')),
 generation_id TEXT NOT NULL,
 charge_micros INTEGER NOT NULL CHECK (charge_micros >= 0),
 reason TEXT NOT NULL,
 UNIQUE(project_id, provider, generation_id)
) STRICT;`

// An order can become identifiable after it was reported, including on
// recovery. Keep the report but count and list it only until a job owns it.
const unmatchedExternalCharges = `
	FROM spend_external_charges e
	WHERE e.project_id = ? AND NOT EXISTS (
		SELECT 1 FROM spend_attempts a
		JOIN spend_submissions s ON s.ref = a.ref
		LEFT JOIN spend_fal_queue q ON q.ref = s.ref
		WHERE a.project_id = e.project_id AND s.provider = e.provider
			AND (s.generation_id = e.generation_id OR q.request_id = e.generation_id)
	)`

var (
	ErrExternalOrder      = errors.New("supply openrouter or fal and a nonempty generation or request ID")
	ErrChargeBelongsToJob = errors.New("provider order belongs to a Cue job")
	ErrExternalConflict   = errors.New("this outside order already has a different confirmed charge")
)

type ExternalCharge struct {
	Provider     string `json:"provider"`
	GenerationID string `json:"generation_id"`
	ChargeMicros int64  `json:"charge_micros"`
	Reason       string `json:"reason"`
}

type ChargeReport struct {
	Charge ExternalCharge `json:"charge"`
	Budget SpendBudget    `json:"budget"`
}

func (p *Project) RecordExternalCharge(c ExternalCharge) (Identity, ChargeReport, error) {
	if (c.Provider != openRouter && c.Provider != fal) || strings.TrimSpace(c.GenerationID) == "" || strings.TrimSpace(c.GenerationID) != c.GenerationID || strings.ContainsRune(c.GenerationID, 0) {
		return Identity{}, ChargeReport{}, ErrExternalOrder
	}
	if c.ChargeMicros < 0 {
		return Identity{}, ChargeReport{}, ErrSpendAmount
	}
	if strings.TrimSpace(c.Reason) == "" {
		return Identity{}, ChargeReport{}, ErrChargeReason
	}
	// Serialize the ownership check, idempotent insert and resulting budget.
	tx, err := p.beginCatalog(catalogCreate)
	if err != nil {
		return Identity{}, ChargeReport{}, err
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, ChargeReport{}, err
	}
	var job string
	err = tx.QueryRow(`SELECT s.ref FROM spend_attempts a JOIN spend_submissions s ON s.ref=a.ref
 LEFT JOIN spend_fal_queue q ON q.ref=s.ref
 WHERE a.project_id=? AND s.provider=? AND (s.generation_id=? OR q.request_id=?) LIMIT 1`, identity.Project, c.Provider, c.GenerationID, c.GenerationID).Scan(&job)
	if err == nil {
		return Identity{}, ChargeReport{}, sceneProblem(ErrChargeBelongsToJob, job, "settle the job directly")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Identity{}, ChargeReport{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return Identity{}, ChargeReport{}, err
	}
	var previous int64
	err = tx.QueryRow(`SELECT charge_micros,reason FROM spend_external_charges WHERE project_id=? AND provider=? AND generation_id=?`, identity.Project, c.Provider, c.GenerationID).Scan(&previous, &c.Reason)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if c.ChargeMicros > math.MaxInt64-budget.ConfirmedMicros {
			return Identity{}, ChargeReport{}, ErrChargeRange
		}
		_, err = tx.Exec(`INSERT INTO spend_external_charges (project_id,provider,generation_id,charge_micros,reason) VALUES (?,?,?,?,?)`, identity.Project, c.Provider, c.GenerationID, c.ChargeMicros, c.Reason)
		if err != nil {
			return Identity{}, ChargeReport{}, err
		}
		budget, err = tx.spendBudget()
		if err != nil {
			return Identity{}, ChargeReport{}, err
		}
	case err != nil:
		return Identity{}, ChargeReport{}, err
	case previous != c.ChargeMicros:
		return Identity{}, ChargeReport{}, ErrExternalConflict
	}
	return identity, ChargeReport{c, budget}, tx.Commit()
}

func (tx *catalogTx) externalCharges() ([]ExternalCharge, error) {
	charges := []ExternalCharge{}
	if tx == nil {
		return charges, nil
	}
	rows, err := tx.Query(`SELECT provider, generation_id, charge_micros, reason`+unmatchedExternalCharges+` ORDER BY position`, tx.projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c ExternalCharge
		if err := rows.Scan(&c.Provider, &c.GenerationID, &c.ChargeMicros, &c.Reason); err != nil {
			return nil, err
		}
		charges = append(charges, c)
	}
	return charges, rows.Err()
}
