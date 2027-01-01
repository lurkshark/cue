package project

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/store"
)

var (
	ErrChargeReason    = errors.New("manual settlement requires a reason")
	ErrChargeConflict  = errors.New("the part already has a different settlement")
	ErrChargeRange     = errors.New("the settlement would exceed the project ledger's integer USD micros range")
	ErrChargeLookup    = errors.New("the part's OpenRouter generation ID changed during lookup")
	ErrChargeUseLookup = errors.New("this part has an OpenRouter generation ID for billing lookup")
	ErrChargePending   = errors.New("this part is still awaiting a provider response")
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
	if attempt.Provider == openRouter && attempt.GenerationID != nil && strings.TrimSpace(*attempt.GenerationID) != "" {
		return *attempt.GenerationID
	}
	return ""
}

type PartChargeReport struct {
	Identity
	Part   OrderChargePart `json:"part"`
	Budget SpendBudget     `json:"budget"`
}

// AttestOrderCharge records an amount independently verified by the operator.
func (p *Project) AttestOrderCharge(id string, micros int64, reason string, at time.Time) (PartChargeReport, error) {
	if strings.TrimSpace(reason) == "" {
		return PartChargeReport{}, ErrChargeReason
	}
	report, _, err := p.settleOrderCharge(id, micros, "", reason, at)
	return report, err
}

// ConfirmOpenRouterCost applies a verified lookup and reports whether it recorded a new charge.
func (p *Project) ConfirmOpenRouterCost(id, generationID string, micros int64, at time.Time) (bool, error) {
	_, changed, err := p.settleOrderCharge(id, micros, generationID, "", at)
	return changed, err
}

// RecordOpenRouterNoCost records completed evidence for manual settlement.
// Later transport failures cannot invalidate evidence for the same generation.
func (p *Project) RecordOpenRouterNoCost(id, generationID string) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.chargePartAttempt(id)
	if err != nil {
		return err
	}
	if attempt.BillingGenerationID() != generationID {
		return sceneProblem(ErrChargeLookup, id, "retry the billing lookup with the current part")
	}
	if attempt.ChargeMicros != nil || attempt.NoUsableCost {
		return nil
	}
	if !tx.hasUnusableCosts {
		if _, err := tx.Exec(unusableCostSchema); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO spend_unusable_costs (ref, generation_id) VALUES (?, ?)
		ON CONFLICT(ref) DO UPDATE SET generation_id = excluded.generation_id`, attempt.Ref, generationID); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Project) settleOrderCharge(id string, micros int64, generationID, reason string, at time.Time) (PartChargeReport, bool, error) {
	if micros < 0 {
		return PartChargeReport{}, false, ErrSpendAmount
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return PartChargeReport{}, false, err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.chargePartAttempt(id)
	if err != nil {
		return PartChargeReport{}, false, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return PartChargeReport{}, false, err
	}
	part, err := tx.chargePartState(id, attempt, at.UnixMilli())
	if err != nil {
		return PartChargeReport{}, false, err
	}
	manual := reason != ""
	if !manual && (generationID == "" || generationID != attempt.BillingGenerationID()) {
		return PartChargeReport{}, false, sceneProblem(ErrChargeLookup, id, "retry the billing lookup with the current part")
	}
	if attempt.ChargeMicros != nil {
		if *attempt.ChargeMicros != micros {
			return PartChargeReport{}, false, sceneProblem(ErrChargeConflict, id, "inspect the confirmed charge")
		}
		budget, err := tx.spendBudget()
		return PartChargeReport{identity, part, budget}, false, err
	}
	if err := attempt.ArchivedJobError(); err != nil {
		return PartChargeReport{}, false, err
	}
	if manual {
		if err := p.manualChargeAllowed(tx, part, attempt); err != nil {
			return PartChargeReport{}, false, err
		}
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return PartChargeReport{}, false, err
	}
	if micros > math.MaxInt64-budget.ConfirmedMicros {
		return PartChargeReport{}, false, sceneProblem(ErrChargeRange, id, "check the total confirmed amount in the project budget")
	}
	if _, err := tx.Exec(`UPDATE spend_attempts SET charge_micros = ? WHERE project_id = ? AND ref = ?`,
		micros, identity.Project, attempt.Ref); err != nil {
		return PartChargeReport{}, false, err
	}
	if manual {
		if _, err := tx.Exec(manualChargeSchema); err != nil {
			return PartChargeReport{}, false, err
		}
		if _, err := tx.Exec(`INSERT INTO spend_manual_charges (ref, reason) VALUES (?, ?)`, attempt.Ref, reason); err != nil {
			return PartChargeReport{}, false, err
		}
	}
	budget, err = tx.spendBudget()
	if err != nil {
		return PartChargeReport{}, false, err
	}
	part.HoldMicros, part.ChargeMicros = nil, &micros
	overrun := micros
	if attempt.HoldMicros != nil {
		overrun = max(0, micros-*attempt.HoldMicros)
	}
	part.OverrunMicros = &overrun
	err = tx.Commit()
	return PartChargeReport{identity, part, budget}, err == nil, err
}

func (p *Project) manualChargeAllowed(tx *catalogTx, part OrderChargePart, attempt SpendAttempt) error {
	useLookup := sceneProblem(ErrChargeUseLookup, part.ID, "run cue sync to reconcile the provider charge")
	if attempt.BillingGenerationID() != "" && !attempt.NoUsableCost {
		return useLookup
	}
	if attempt.Provider == fal && attempt.RequestID != "" {
		return nil
	}
	if part.State != "pending" && part.State != "uncertain" {
		return nil
	}
	// A complete kept response may exist before its ID is in the catalog.
	kept, err := p.hasKeptDelivery(attempt)
	if err != nil {
		return err
	}
	if kept {
		root, err := store.OpenDirectory(p.metadata, keptDeliveryDir(attempt.Ref))
		if err != nil {
			return err
		}
		defer root.Close()
		response, _, err := readKeptResponse(root, tx.projectID, attempt)
		if err != nil {
			return err
		}
		if attempt.Provider == openRouter && response.GenerationID != nil && !attempt.NoUsableCost {
			return useLookup
		}
		return nil
	}
	if part.State == "pending" && attempt.BillingGenerationID() == "" {
		var receipt bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_delivery_receipts WHERE ref = ?)`, attempt.Ref).Scan(&receipt); err != nil {
			return err
		}
		if !receipt {
			return sceneProblem(ErrChargePending, part.ID, "check cue submit for its outcome or wait for the response deadline")
		}
	}
	return nil
}
