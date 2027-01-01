package project

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"time"
	"unicode/utf8"
)

type OrderGrant struct {
	ID                string            `json:"id"`
	Order             string            `json:"order"`
	Reason            string            `json:"reason"`
	ReserveMicros     int64             `json:"reserve_micros"`
	ExpiresAt         int64             `json:"expires_at"`
	AttributionSource string            `json:"attribution_source"`
	Parts             []OrderAllocation `json:"parts"`
}

type OrderAllocation struct {
	ID            string           `json:"id"`
	RequestDigest string           `json:"request_digest"`
	Provider      string           `json:"provider"`
	References    []SpendReference `json:"references"`
	HoldMicros    int64            `json:"hold_micros"`
}

type OrderGrantTerms struct {
	ReserveMicros  int64
	UnpricedMicros int64
	Reason         string
	ExpiresAt      time.Time
}

func (p *Project) IssueOrderGrant(id string, terms OrderGrantTerms, now func() time.Time) (Identity, OrderGrant, error) {
	if strings.TrimSpace(terms.Reason) == "" || !utf8.ValidString(terms.Reason) || strings.ContainsRune(terms.Reason, 0) {
		return Identity{}, OrderGrant{}, ErrGrantReason
	}
	if terms.ReserveMicros < 0 || terms.UnpricedMicros < 0 {
		return Identity{}, OrderGrant{}, ErrSpendAmount
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	order, err := tx.readOrder(id)
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	if err := tx.requireLocalOrder(id); err != nil {
		return Identity{}, OrderGrant{}, err
	}
	clock := now().UnixMilli()
	if clock >= order.ExpiresAt {
		return Identity{}, OrderGrant{}, sceneProblem(ErrOrderExpired, id, "prepare a new order")
	}
	deadline := order.ExpiresAt
	if !terms.ExpiresAt.IsZero() {
		deadline = terms.ExpiresAt.UnixMilli()
	}
	if clock >= deadline {
		return Identity{}, OrderGrant{}, sceneProblem(ErrGrantExpired, id, "supply a future deadline")
	}
	if err := order.checkPermissions(tx); err != nil {
		return Identity{}, OrderGrant{}, err
	}
	view, err := p.inspectCatalog(tx)
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	eligible, err := order.hasCurrentUnsentPart(view)
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	if !eligible {
		return Identity{}, OrderGrant{}, sceneProblem(ErrOrderStale, id, "prepare an order for the current recording requests")
	}
	allocations, err := order.allocate(terms)
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return Identity{}, OrderGrant{}, err
	}
	if budget.LimitMicros == 0 || terms.ReserveMicros > budget.AvailableMicros {
		return Identity{}, OrderGrant{}, sceneProblem(ErrBudgetUnavailable, id,
			fmt.Sprintf("the requested reservation is %d micros and the project has %d available", terms.ReserveMicros, budget.AvailableMicros))
	}
	grant := OrderGrant{ID: "g_" + rand.Text(), Order: id, Reason: terms.Reason, ReserveMicros: terms.ReserveMicros,
		ExpiresAt: deadline, AttributionSource: "agent_reported", Parts: allocations}
	if err := tx.saveOrderGrant(grant); err != nil {
		return Identity{}, OrderGrant{}, err
	}
	if err := tx.bindOrderRetakes(order, grant); err != nil {
		return Identity{}, OrderGrant{}, err
	}
	return view.Identity, grant, tx.Commit()
}

func (part OrderPart) needsGrant() bool {
	return part.attemptRef == "" && part.State == "ready"
}

func (order Order) hasCurrentUnsentPart(view *Inspection) (bool, error) {
	cache := orderRequestCache{view: view, opts: CompileOptions{references: make(map[string]bool)}}
	for _, part := range order.Parts {
		if part.needsGrant() {
			matches, err := cache.matches(part)
			if err != nil || matches {
				return matches, err
			}
		}
	}
	return false, nil
}

func (order Order) allocate(terms OrderGrantTerms) ([]OrderAllocation, error) {
	var minimum int64
	var margin uint64
	var parts []OrderPart
	for _, part := range order.Parts {
		if !part.needsGrant() {
			continue
		}
		parts = append(parts, part)
		base := terms.UnpricedMicros
		if part.EstimateMicros != nil {
			base = *part.EstimateMicros
			margin += uint64(*part.ReserveMicros - base)
		} else if base <= 0 {
			return nil, sceneProblem(ErrUnknownRate, part.ID, "supply --unpriced with a positive amount in whole micros for each part without a price")
		}
		if !addProductionAmount(&minimum, base) {
			return nil, sceneProblem(ErrGrantReservation, order.ID, "the minimum reserve for unsent parts exceeds the supported USD micros range")
		}
	}
	if terms.ReserveMicros < minimum {
		return nil, sceneProblem(ErrGrantReservation, order.ID, fmt.Sprintf("reserve at least %d micros for the unsent parts", minimum))
	}
	spare := min(uint64(terms.ReserveMicros-minimum), margin)
	allocations := make([]OrderAllocation, 0, len(parts))
	for _, part := range parts {
		hold := terms.UnpricedMicros
		if part.EstimateMicros != nil {
			hold = *part.EstimateMicros
			if spare != 0 {
				// Floor each part's share in whole micros. Use a double-width
				// product so even large, representable reservations stay exact.
				hi, lo := bits.Mul64(uint64(*part.ReserveMicros-hold), spare)
				share, _ := bits.Div64(hi, lo, margin)
				hold += int64(share)
			}
		}
		allocations = append(allocations, part.allocation(hold))
	}
	return allocations, nil
}

func (part OrderPart) allocation(hold int64) OrderAllocation {
	refs := make([]SpendReference, 0, len(part.References))
	for i, ref := range part.References {
		refs = append(refs, SpendReference{ref, part.permission[i]})
	}
	return OrderAllocation{ID: part.ID, RequestDigest: part.RequestDigest, Provider: part.Provider, References: refs, HoldMicros: hold}
}

func (tx *catalogTx) saveOrderGrant(grant OrderGrant) error {
	if _, err := tx.Exec(`UPDATE recording_order_grants SET ended = 1 WHERE order_id = ? AND NOT ended`, grant.Order); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO recording_order_grants (id, order_id, reserve_micros, reason, expires_at)
		VALUES (?, ?, ?, ?, ?)`, grant.ID, grant.Order, grant.ReserveMicros, grant.Reason, grant.ExpiresAt); err != nil {
		return err
	}
	for _, part := range grant.Parts {
		if _, err := tx.Exec(`INSERT INTO recording_order_allocations (grant_id, part_id, hold_micros)
			VALUES (?, ?, ?)`, grant.ID, part.ID, part.HoldMicros); err != nil {
			return err
		}
	}
	return nil
}

func (tx *catalogTx) currentOrderGrant(order Order) (*OrderGrant, error) {
	grant := OrderGrant{Order: order.ID, AttributionSource: "agent_reported"}
	err := tx.QueryRow(`SELECT id, reserve_micros, reason, expires_at FROM recording_order_grants WHERE order_id = ? AND NOT ended`, order.ID).
		Scan(&grant.ID, &grant.ReserveMicros, &grant.Reason, &grant.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT p.id, a.hold_micros FROM recording_order_allocations a
		JOIN recording_order_parts p ON p.id = a.part_id
		WHERE a.grant_id = ? AND p.order_id = ? ORDER BY p.position`, grant.ID, order.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holds := make(map[string]int64)
	for rows.Next() {
		var id string
		var hold int64
		if err := rows.Scan(&id, &hold); err != nil {
			return nil, err
		}
		holds[id] = hold
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, part := range order.Parts {
		if hold, ok := holds[part.ID]; ok {
			grant.Parts = append(grant.Parts, part.allocation(hold))
		}
	}
	return &grant, nil
}

func (tx *catalogTx) endOrderGrants() error {
	exists, err := tx.hasTable("recording_order_grants")
	if err != nil || !exists {
		return err
	}
	_, err = tx.Exec(`UPDATE recording_order_grants SET ended = 1 WHERE NOT ended AND order_id IN
		(SELECT id FROM recording_orders WHERE project_id = ?)`, tx.projectID)
	return err
}
