package project

import (
	"database/sql"
	"errors"
	"math"
	"strings"
)

var (
	ErrChargeReason    = errors.New("manual settlement requires a reason")
	ErrChargeConflict  = errors.New("the job already has a different settlement")
	ErrChargeRange     = errors.New("the settlement would exceed the project ledger's integer USD micros range")
	ErrChargeLookup    = errors.New("the job's OpenRouter generation ID changed during lookup")
	ErrChargeUseLookup = errors.New("this job has an OpenRouter generation ID for billing lookup")
)

const manualChargeSchema = `
CREATE TABLE IF NOT EXISTS spend_manual_charges (
	ref TEXT PRIMARY KEY REFERENCES spend_attempts(ref),
	reason TEXT NOT NULL
) STRICT;`

const unusableCostSchema = `
CREATE TABLE IF NOT EXISTS spend_unusable_costs (
	ref TEXT PRIMARY KEY REFERENCES spend_attempts(ref),
	generation_id TEXT NOT NULL
) STRICT;`

// BillingGenerationID is the retained ID eligible for an OpenRouter lookup.
func (attempt SpendAttempt) BillingGenerationID() string {
	if attempt.Provider == "openrouter" && attempt.GenerationID != nil && strings.TrimSpace(*attempt.GenerationID) != "" {
		return *attempt.GenerationID
	}
	return ""
}

// ChargeSpendAttempt records an amount independently verified by the operator.
func (p *Project) ChargeSpendAttempt(ref string, micros int64, reason string) (Identity, SpendAttempt, error) {
	if strings.TrimSpace(reason) == "" {
		return Identity{}, SpendAttempt{}, ErrChargeReason
	}
	identity, attempt, _, err := p.settleSpendAttempt(ref, micros, "", reason)
	return identity, attempt, err
}

// ConfirmOpenRouterCost applies a verified lookup and reports whether it recorded a new charge.
func (p *Project) ConfirmOpenRouterCost(ref, generationID string, micros int64) (Identity, SpendAttempt, bool, error) {
	return p.settleSpendAttempt(ref, micros, generationID, "")
}

// RecordOpenRouterLookupFailure keeps manual settlement eligibility separate from the ledger.
func (p *Project) RecordOpenRouterLookupFailure(ref, generationID string, noUsableCost bool) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.spendAttempt(ref)
	if err != nil {
		return err
	}
	if attempt.BillingGenerationID() != generationID {
		return sceneProblem(ErrChargeLookup, ref, "retry the billing lookup with the current job")
	}
	if attempt.ChargeMicros != nil {
		return nil
	}
	if noUsableCost {
		if !tx.hasUnusableCosts {
			if _, err := tx.Exec(unusableCostSchema); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO spend_unusable_costs (ref, generation_id) VALUES (?, ?)
			ON CONFLICT(ref) DO UPDATE SET generation_id = excluded.generation_id`, ref, generationID)
	} else if tx.hasUnusableCosts {
		_, err = tx.Exec(`DELETE FROM spend_unusable_costs WHERE ref = ?`, ref)
	} else {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Project) settleSpendAttempt(ref string, micros int64, generationID, reason string) (Identity, SpendAttempt, bool, error) {
	if micros < 0 {
		return Identity{}, SpendAttempt{}, false, ErrSpendAmount
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	attempt, err := tx.spendAttempt(ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	manual := reason != ""
	if !manual && (generationID == "" || generationID != attempt.BillingGenerationID()) {
		return Identity{}, SpendAttempt{}, false, sceneProblem(ErrChargeLookup, ref, "retry the billing lookup with the current job")
	}
	if manual {
		if _, err := tx.Exec(manualChargeSchema); err != nil {
			return Identity{}, SpendAttempt{}, false, err
		}
	}
	if attempt.ChargeMicros != nil {
		var savedReason string
		if manual {
			err := tx.QueryRow(`SELECT reason FROM spend_manual_charges WHERE ref = ?`, ref).Scan(&savedReason)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return Identity{}, SpendAttempt{}, false, err
			}
		}
		if *attempt.ChargeMicros != micros || manual && savedReason != reason {
			return Identity{}, SpendAttempt{}, false, sceneProblem(ErrChargeConflict, ref, "inspect the confirmed charge with cue show "+ref)
		}
		return identity, attempt, false, nil
	}
	if id := attempt.BillingGenerationID(); manual && id != "" {
		var allowed bool
		if tx.hasUnusableCosts {
			err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_unusable_costs WHERE ref = ? AND generation_id = ?)`, ref, id).Scan(&allowed)
			if err != nil {
				return Identity{}, SpendAttempt{}, false, err
			}
		}
		if !allowed {
			return Identity{}, SpendAttempt{}, false, sceneProblem(ErrChargeUseLookup, ref, "use cue sync-cost "+ref)
		}
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	if micros > math.MaxInt64-budget.ConfirmedMicros {
		return Identity{}, SpendAttempt{}, false, sceneProblem(ErrChargeRange, ref, "check the total confirmed amount with cue budget")
	}
	if _, err := tx.Exec(`UPDATE spend_attempts SET charge_micros = ? WHERE project_id = ? AND ref = ?`,
		micros, identity.Project, ref); err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	if manual {
		if _, err := tx.Exec(`INSERT INTO spend_manual_charges (ref, reason) VALUES (?, ?)`, ref, reason); err != nil {
			return Identity{}, SpendAttempt{}, false, err
		}
	}
	attempt, err = tx.spendAttempt(ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, false, err
	}
	err = tx.Commit()
	return identity, attempt, err == nil, err
}
