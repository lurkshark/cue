package project

import (
	"database/sql"
	"errors"
	"time"
)

var ErrPartChargeMissing = errors.New("the part has no submitted charge in this project")

type OrderChargePart struct {
	Historical    bool    `json:"-"`
	ID            string  `json:"id"`
	Attempt       string  `json:"attempt"`
	Provider      string  `json:"provider"`
	Take          string  `json:"take,omitempty"`
	GenerationID  *string `json:"generation_id,omitempty"`
	RequestID     string  `json:"request_id,omitempty"`
	State         string  `json:"state"`
	HoldMicros    *int64  `json:"hold_micros,omitempty"`
	ChargeMicros  *int64  `json:"charge_micros,omitempty"`
	OverrunMicros *int64  `json:"overrun_micros,omitempty"`
}

func (part OrderChargePart) BillingGenerationID() string {
	return SpendAttempt{Provider: part.Provider, GenerationID: part.GenerationID}.BillingGenerationID()
}

func orderChargePart(id string, attempt SpendAttempt, state string) OrderChargePart {
	part := OrderChargePart{ID: id, Attempt: attempt.Ref, Provider: attempt.Provider,
		Take: attempt.Take, GenerationID: attempt.GenerationID, RequestID: attempt.RequestID, State: state,
		ChargeMicros: attempt.ChargeMicros, OverrunMicros: attempt.OverrunMicros}
	if attempt.ChargeMicros == nil {
		part.HoldMicros = attempt.HoldMicros
	}
	return part
}

// OrderCharges returns the billing report and ledger totals from one snapshot.
func (p *Project) OrderCharges(at time.Time) (Identity, []OrderChargePart, SpendBudget, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, SpendBudget{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	id, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, SpendBudget{}, err
	}
	parts, err := tx.orderChargeParts(at.UnixMilli())
	if err != nil {
		return id, nil, SpendBudget{}, err
	}
	budget, err := tx.spendBudget()
	return id, parts, budget, err
}

func (tx *catalogTx) orderChargeParts(now int64) ([]OrderChargePart, error) {
	parts := []OrderChargePart{}
	if tx == nil || !tx.hasSpendSubmissions {
		return parts, nil
	}
	exists, err := tx.hasTable("recording_order_parts")
	if err != nil || !exists {
		return parts, err
	}
	rows, err := tx.Query(`SELECT p.attempt_ref, p.id, o.id FROM recording_order_parts p
		JOIN recording_orders o ON o.id = p.order_id
		WHERE o.project_id = ? AND p.attempt_ref IS NOT NULL`, tx.projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]string{}
	orders := map[string]string{}
	for rows.Next() {
		var ref, id, order string
		if err := rows.Scan(&ref, &id, &order); err != nil {
			return nil, err
		}
		ids[ref] = id
		orders[ref] = order
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	attempts, err := tx.spendAttempts()
	if err != nil {
		return nil, err
	}
	for _, attempt := range attempts {
		id := ids[attempt.Ref]
		if id == "" || attempt.Archived {
			continue
		}
		part, err := tx.chargePartState(id, attempt, now)
		if err != nil {
			return nil, err
		}
		part.Historical, err = tx.inheritedOrder(orders[attempt.Ref])
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func (tx *catalogTx) chargePartState(id string, attempt SpendAttempt, now int64) (OrderChargePart, error) {
	state := attempt.Status
	switch state {
	case "ready":
		state = "recorded"
	case "queued":
		state = "pending"
	case "reserved":
		var err error
		state, err = tx.orderReservationState(id, now)
		if err != nil {
			return OrderChargePart{}, err
		}
	}
	return orderChargePart(id, attempt, state), nil
}

func (tx *catalogTx) chargePartAttempt(id string) (SpendAttempt, error) {
	missing := sceneProblem(ErrPartChargeMissing, id, "use the ID of a part already submitted by this project")
	if tx == nil || !tx.hasSpendLedger {
		return SpendAttempt{}, missing
	}
	exists, err := tx.hasTable("recording_order_parts")
	if err != nil {
		return SpendAttempt{}, err
	}
	if !exists {
		return SpendAttempt{}, missing
	}
	var ref string
	err = tx.QueryRow(`SELECT p.attempt_ref FROM recording_order_parts p JOIN recording_orders o ON o.id = p.order_id
		WHERE o.project_id = ? AND p.id = ? AND p.attempt_ref IS NOT NULL`, tx.projectID, id).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return SpendAttempt{}, missing
	}
	if err != nil {
		return SpendAttempt{}, err
	}
	return tx.spendAttempt(ref)
}
