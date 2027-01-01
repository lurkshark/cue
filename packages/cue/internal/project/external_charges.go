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
func (tx *catalogTx) externalOwnerQuery(partJoin string) (string, string) {
	joins := ` FROM spend_attempts a JOIN spend_submissions s ON s.ref = a.ref` + partJoin
	identity := `s.generation_id`
	if tx.hasFalQueue {
		joins += ` LEFT JOIN spend_fal_queue q ON q.ref = s.ref`
		identity = `COALESCE(q.request_id, s.generation_id)`
	}
	return joins, identity
}

var (
	ErrExternalOrder      = errors.New("supply openrouter or fal and a nonempty generation or request ID")
	ErrChargeBelongsToJob = errors.New("provider request belongs to a Cue order part")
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
	owner, err := tx.externalChargeOwner(c.Provider, c.GenerationID)
	if err != nil {
		return Identity{}, ChargeReport{}, err
	}
	if owner != "" {
		return Identity{}, ChargeReport{}, sceneProblem(ErrChargeBelongsToJob, owner, "settle the part directly")
	}
	if _, err := tx.Exec(externalChargeSchema); err != nil {
		return Identity{}, ChargeReport{}, err
	}
	if !tx.hasSpendLedger {
		if _, err := tx.Exec(spendLedgerSchema); err != nil {
			return Identity{}, ChargeReport{}, err
		}
		tx.hasSpendLedger = true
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

func (tx *catalogTx) externalChargeOwner(provider, generationID string) (string, error) {
	if !tx.hasSpendSubmissions {
		return "", nil
	}
	hasParts, err := tx.hasTable("recording_order_parts")
	if err != nil {
		return "", err
	}
	partJoin, ref := "", "s.ref"
	if hasParts {
		partJoin = ` LEFT JOIN recording_order_parts p ON p.attempt_ref = s.ref`
		ref = `COALESCE(p.id, s.ref)`
	}
	joins, remoteID := tx.externalOwnerQuery(partJoin)
	var owner string
	err = tx.QueryRow(`SELECT `+ref+joins+` WHERE a.project_id = ? AND s.provider = ? AND `+remoteID+` = ? ORDER BY a.position LIMIT 1`,
		tx.projectID, provider, generationID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return owner, err
}

func (tx *catalogTx) externalCharges() ([]ExternalCharge, error) {
	charges := []ExternalCharge{}
	if tx == nil {
		return charges, nil
	}
	exists, err := tx.hasTable("spend_external_charges")
	if err != nil || !exists {
		return charges, err
	}
	query := `SELECT provider, generation_id, charge_micros, reason FROM spend_external_charges e WHERE e.project_id = ?`
	if tx.hasSpendSubmissions {
		joins, remoteID := tx.externalOwnerQuery("")
		query += ` AND NOT EXISTS (SELECT 1` + joins + ` WHERE a.project_id = e.project_id AND s.provider = e.provider AND ` + remoteID + ` = e.generation_id)`
	}
	rows, err := tx.Query(query+` ORDER BY position`, tx.projectID)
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
