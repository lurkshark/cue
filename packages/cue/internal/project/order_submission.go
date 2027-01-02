package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Keep the restart deadline aligned with the providers speech exchange deadline.
const orderProviderDeadline = 2 * time.Minute

const orderSendSchema = `CREATE TABLE IF NOT EXISTS recording_order_sends (
	part_id TEXT PRIMARY KEY REFERENCES recording_order_parts(id),
	deadline INTEGER NOT NULL
) STRICT;`

var ErrOrderRequestBlocked = errors.New("another part already ordered this recording")

// OrderPartSubmission describes a retained part, or a newly committed hold
// with the only copy of the request body that this invocation may send.
type OrderPartSubmission struct {
	Part    OrderPart
	Send    ProviderSubmission
	Recover bool
}

func (p *Project) SubmissionOrder(id string) (Identity, Order, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Order{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	order, err := tx.readOrder(id)
	if err != nil {
		return Identity{}, Order{}, err
	}
	if err := tx.requireLocalOrder(order.ID); err != nil {
		return Identity{}, Order{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, order, err
}

func (p *Project) PrepareOrderPart(ctx context.Context, order Order, part OrderPart, now func() time.Time, checkTransport func(string) error) (OrderPartSubmission, error) {
	result := OrderPartSubmission{Part: part}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return result, err
	}
	if tx == nil {
		return result, orderNotFound(order.ID)
	}
	defer tx.close()
	if err := tx.requireLocalOrder(order.ID); err != nil {
		return result, err
	}
	var ref string
	if err := tx.QueryRow(`SELECT COALESCE(attempt_ref, '') FROM recording_order_parts WHERE order_id = ? AND id = ?`,
		order.ID, part.ID).Scan(&ref); err != nil {
		return result, err
	}
	view, err := p.inspectCatalog(tx)
	if err != nil {
		return result, err
	}
	if ref != "" {
		return view.replayOrderPart(part, ref, now().UnixMilli())
	}

	// Reuse requires no spending authority and works for an expired order as
	// well. Check immutable receipts for all matching takes before any hold.
	scene := strings.TrimPrefix(part.Scene, ScenePrefix)
	selected, err := tx.scriptTakeSelection(scene, part.Job)
	if err != nil {
		return result, err
	}
	state, err := view.recordingAvailability(scene, selected, part.request, make(map[string]string), true, CompileOptions{})
	if err != nil {
		return result, err
	}
	if state.RequestStatus == requestMatched {
		result.Part.State, result.Part.Take = "reused", state.RequestTake
		result.Part.Guidance = "Listen to the verified recording."
		if part.State == "reused" && part.Take == state.RequestTake {
			return result, nil
		}
		summary, err := json.Marshal(result.Part)
		if err != nil {
			return result, err
		}
		if _, err := tx.Exec(`UPDATE recording_order_parts SET summary = ? WHERE id = ?`, summary, part.ID); err != nil {
			return result, err
		}
		return result, tx.Commit()
	}
	if err := view.checkOrderRequestBlocker(part, state); err != nil {
		if state.pending.Ref != "" {
			result.Part.State = "pending"
		}
		return result, err
	}
	if state.damagedTake.Ref != "" && (part.replaces == "" || part.replaces != state.paid.Ref) {
		return result, sceneProblem(ErrSubmissionRecovery, part.ID, state.damageReason())
	}
	if part.State == "reused" || part.State == "pending" {
		return result, sceneProblem(ErrSubmissionRecovery, part.ID, "restore the matching recording and its receipt")
	}

	grant, hold, err := view.checkOrderPurchase(order, part, now().UnixMilli())
	if err != nil {
		return result, err
	}
	if err := view.checkOrderRetake(part, grant.ID); err != nil {
		return result, err
	}
	if err := checkTransport(part.Provider); err != nil {
		return result, err
	}
	request, err := view.currentQuoteRequest(strings.TrimPrefix(part.Scene, ScenePrefix), part.request, CompileOptions{IncludeAudio: true})
	if err != nil && !isQuoteInputBlocker(err) {
		return result, err
	}
	if err != nil || request.Job != part.Job || request.RequestDigest != part.RequestDigest || !slices.Equal(request.referenceSummaries(), part.References) {
		return result, sceneProblem(ErrOrderStale, part.ID, "this part no longer matches the current project inputs")
	}
	// Use the frozen text and route. The live compilation supplies only the
	// verified attachments whose digests and permissions matched the order.
	frozen := part.request
	frozen.References = request.References
	wire, err := encodeWireJob(frozen)
	if err != nil {
		return result, err
	}
	at := now()
	if err := checkOrderDeadlines(order, grant, at.UnixMilli()); err != nil {
		return result, err
	}
	send, err := view.reserveOrderPart(order, part, grant, hold, wire, at)
	if err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	result.Part.SetOrderAttempt(send.SpendAttempt, "pending")
	result.Send = send
	return result, nil
}

func (v *Inspection) checkOrderRequestBlocker(part OrderPart, state requestAvailability) error {
	tx := v.tx
	if !tx.hasSpendSubmissions {
		return nil
	}
	attempts, err := tx.readSpendAttempts(` AND s.provider = ? AND s.request_digest = ?`, []any{part.Provider, part.RequestDigest})
	if err != nil {
		return err
	}
	for _, attempt := range attempts {
		if attempt.Take != "" && part.replaces != "" && part.replaces == state.paid.Ref {
			continue
		}
		var partID string
		err := tx.QueryRow(`SELECT id FROM recording_order_parts WHERE attempt_ref = ?`, attempt.Ref).Scan(&partID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		blocks, err := v.blocksNewSubmission(attempt)
		if err != nil {
			return err
		}
		if blocks {
			other := attempt.Ref
			if partID != "" {
				other = partID
			}
			detail := "check its pending request, settlement or retained recording before buying it again"
			if attempt.Take != "" && state.damagedTake.Ref != "" {
				detail = state.damageReason()
			}
			return sceneProblem(ErrOrderRequestBlocked, other, detail)
		}
	}
	return nil
}

func checkOrderDeadlines(order Order, grant *OrderGrant, now int64) error {
	if now >= order.ExpiresAt {
		return sceneProblem(ErrOrderExpired, order.ID, "prepare a new order")
	}
	if grant != nil && now >= grant.ExpiresAt {
		return sceneProblem(ErrGrantExpired, grant.ID, "obtain a new grant with a future deadline")
	}
	return nil
}

func (v *Inspection) checkOrderPurchase(order Order, part OrderPart, now int64) (*OrderGrant, int64, error) {
	tx := v.tx
	grant, err := tx.currentOrderGrant(order)
	if err != nil {
		return nil, 0, err
	}
	if err := checkOrderDeadlines(order, grant, now); err != nil {
		return nil, 0, err
	}
	if err := order.checkPermissions(tx); err != nil {
		return nil, 0, err
	}
	if grant == nil {
		return nil, 0, sceneProblem(ErrGrantScope, order.ID, "obtain a current grant for this order")
	}
	allocation := slices.IndexFunc(grant.Parts, func(allocation OrderAllocation) bool { return allocation.ID == part.ID })
	if allocation < 0 {
		return nil, 0, sceneProblem(ErrGrantScope, part.ID, "the current grant does not cover this part")
	}
	hold := grant.Parts[allocation].HoldMicros
	budget, err := tx.spendBudget()
	if err != nil {
		return nil, 0, err
	}
	if budget.UnreservedUnknowns != 0 {
		return nil, 0, ErrUnreservedSpend
	}
	if budget.LimitMicros == 0 || hold > budget.AvailableMicros {
		return nil, 0, sceneProblem(ErrBudgetUnavailable, part.ID,
			fmt.Sprintf("this part needs %d micros and the project has %d available", hold, budget.AvailableMicros))
	}
	var charged, held int64
	if err := tx.QueryRow(`SELECT COALESCE(SUM(charge_micros), 0),
		COALESCE(SUM(hold_micros) FILTER (WHERE charge_micros IS NULL), 0)
		FROM spend_attempts WHERE project_id = ? AND grant_id = ?`, tx.projectID, grant.ID).Scan(&charged, &held); err != nil {
		return nil, 0, err
	}
	if charged > grant.ReserveMicros || held > grant.ReserveMicros-charged || hold > grant.ReserveMicros-charged-held {
		return nil, 0, sceneProblem(ErrGrantReservation, part.ID, "the current grant cannot cover this hold alongside its confirmed charges and open holds")
	}
	return grant, hold, nil
}

func (v *Inspection) reserveOrderPart(order Order, part OrderPart, grant *OrderGrant, hold int64, wire wireJob, at time.Time) (ProviderSubmission, error) {
	tx := v.tx
	// The delivery and settlement paths already use immutable quote inputs to
	// verify receipts. Record the part's frozen request in that same form.
	quote := RecordingQuote{sceneID: strings.TrimPrefix(part.Scene, ScenePrefix), request: part.request, permissions: part.permission,
		summary: RecordingQuoteSummary{Quote: RecordingQuotePrefix + rand.Text(), Job: part.Job, Model: part.Model,
			Provider: part.Provider, References: part.References, RequestDigest: part.RequestDigest, EstimateMicros: part.EstimateMicros,
			ReserveMicros: part.ReserveMicros, UnknownRate: part.EstimateMicros == nil, ExpiresAt: &order.ExpiresAt, Action: "record", Applicability: "applicable"}}
	if sample := part.request.audition; sample != nil {
		quote.summary.RoleAuditionText = sample.roleText()
		quote.summary.LineTestSummary = sample.LineTest
	}
	sceneRevision, err := quote.submissionSceneRevision(tx)
	if err != nil {
		return ProviderSubmission{}, err
	}
	if err := tx.writeRecordingQuotes([]RecordingQuote{quote}); err != nil {
		return ProviderSubmission{}, err
	}
	attempt := SpendAttempt{Ref: JobPrefix + "j_" + rand.Text(), Quote: quote.summary.Quote, Grant: grant.ID, HoldMicros: &hold,
		Status: "reserved", RequestSummary: part.request.RequestSummary, Provider: part.Provider, EstimateMicros: part.EstimateMicros}
	if err := tx.ensureSpendSubmissionSchema(); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_attempts (ref, project_id, quote_id, grant_id, hold_micros)
		VALUES (?, ?, ?, ?, ?)`, attempt.Ref, v.Project, attempt.Quote, grant.ID, hold); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO spend_submissions (ref, job, provider, request_digest, estimate_micros, status)
		VALUES (?, ?, ?, ?, ?, ?)`, attempt.Ref, attempt.Job, attempt.Provider, attempt.RequestDigest, attempt.EstimateMicros, attempt.Status); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`UPDATE recording_order_parts SET attempt_ref = ? WHERE id = ?`, attempt.Ref, part.ID); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(orderSendSchema); err != nil {
		return ProviderSubmission{}, err
	}
	if _, err := tx.Exec(`INSERT INTO recording_order_sends (part_id, deadline) VALUES (?, ?)`, part.ID, at.Add(orderProviderDeadline).UnixMilli()); err != nil {
		return ProviderSubmission{}, err
	}
	return ProviderSubmission{Identity: v.Identity, SpendAttempt: attempt, Body: wire.Body, Endpoint: wire.Endpoint,
		quote: quote, sceneRevision: sceneRevision}, nil
}

func (v *Inspection) replayOrderPart(part OrderPart, ref string, now int64) (OrderPartSubmission, error) {
	result := OrderPartSubmission{Part: part}
	attempt, err := v.tx.spendAttempt(ref)
	if err != nil {
		return result, err
	}
	if err := v.tx.applyOrderAttempt(&result.Part, attempt, now); err != nil {
		return result, err
	}
	switch attempt.Status {
	case "ready":
		if _, _, err := v.finalizeProviderDelivery(attempt); err != nil {
			result.Part.State, result.Part.Take = "uncertain", ""
			result.Part.GenerationID = nil
			return result, err
		}
	case "reserved", "uncertain", "queued":
		recoverable, err := v.hasOrderDelivery(attempt)
		if err != nil {
			return result, err
		}
		result.Recover = recoverable
	}
	return result, nil
}

func (v *Inspection) hasOrderDelivery(attempt SpendAttempt) (bool, error) {
	kept, err := v.project.hasKeptDelivery(attempt)
	if err != nil || kept || !v.tx.hasSpendDelivery {
		return kept, err
	}
	var receipt bool
	err = v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_delivery_receipts WHERE ref = ?)`, attempt.Ref).Scan(&receipt)
	return receipt, err
}

func (tx *catalogTx) applyOrderAttempt(part *OrderPart, attempt SpendAttempt, now int64) error {
	state := attempt.Status
	switch state {
	case "reserved":
		var err error
		state, err = tx.orderReservationState(part.ID, now)
		if err != nil {
			return err
		}
	}
	part.SetOrderAttempt(attempt, state)
	return nil
}

func (tx *catalogTx) orderReservationState(partID string, now int64) (string, error) {
	var deadline int64
	if err := tx.QueryRow(`SELECT deadline FROM recording_order_sends WHERE part_id = ?`, partID).Scan(&deadline); err != nil {
		return "", err
	}
	if now >= deadline {
		return "uncertain", nil
	}
	return "pending", nil
}

func (part *OrderPart) SetOrderAttempt(attempt SpendAttempt, state string) {
	switch state {
	case "ready":
		state = "recorded"
	case "queued":
		state = "pending"
	}
	part.State, part.Take = state, attempt.Take
	part.HoldMicros, part.ChargeMicros = attempt.HoldMicros, attempt.ChargeMicros
	part.Attempt, part.FailureCode, part.FailureReason, part.HTTPStatus = attempt.Ref, attempt.FailureCode, attempt.FailureReason, attempt.HTTPStatus
	part.attemptRef = attempt.Ref
	part.GenerationID = attempt.GenerationID
	part.RequestID = attempt.RequestID
	switch state {
	case "recorded":
		part.Guidance = "Listen to the retained recording."
	case "pending":
		part.Guidance = "Run submit again to check this part."
		if part.RequestID != "" {
			part.Guidance = "Run cue sync to collect this queued recording."
		}
	case "uncertain":
		part.Guidance = "Check the provider for the outcome of this request before making another purchase."
	case "failed":
		part.Guidance = "Check the provider's rejection and verify any charge for this request."
	}
}
