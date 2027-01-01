package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/requests"
)

const orderSchema = `
CREATE TABLE IF NOT EXISTS recording_orders (
	position INTEGER PRIMARY KEY,
	project_id TEXT NOT NULL,
	run_id TEXT NOT NULL,
	id TEXT NOT NULL UNIQUE,
	label TEXT NOT NULL,
	revision TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	estimate_micros INTEGER NOT NULL,
	reserve_micros INTEGER NOT NULL,
	unpriced_parts INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS recording_orders_project ON recording_orders(project_id, position);
CREATE TABLE IF NOT EXISTS recording_order_parts (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	order_id TEXT NOT NULL REFERENCES recording_orders(id),
	request_digest TEXT NOT NULL,
	summary BLOB NOT NULL,
	inputs BLOB NOT NULL,
	attempt_ref TEXT UNIQUE,
	UNIQUE(order_id, request_digest)
) STRICT;
CREATE INDEX IF NOT EXISTS recording_order_parts_order ON recording_order_parts(order_id, position);
CREATE INDEX IF NOT EXISTS recording_order_parts_request ON recording_order_parts(request_digest);
CREATE TABLE IF NOT EXISTS recording_order_grants (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	order_id TEXT NOT NULL REFERENCES recording_orders(id),
	reserve_micros INTEGER NOT NULL CHECK (reserve_micros >= 0),
	reason TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	ended INTEGER NOT NULL DEFAULT 0 CHECK (ended IN (0,1))
) STRICT;
CREATE UNIQUE INDEX IF NOT EXISTS recording_order_grants_current ON recording_order_grants(order_id) WHERE NOT ended;
CREATE TABLE IF NOT EXISTS recording_order_allocations (
	grant_id TEXT NOT NULL REFERENCES recording_order_grants(id),
	part_id TEXT NOT NULL REFERENCES recording_order_parts(id),
	hold_micros INTEGER NOT NULL CHECK (hold_micros >= 0),
	PRIMARY KEY(grant_id, part_id)
) STRICT;`

func (tx *catalogTx) writeOrders(orders []Order, runID string) error {
	if len(orders) == 0 {
		return nil
	}
	if _, err := tx.Exec(orderSchema); err != nil {
		return err
	}
	for _, order := range orders {
		if _, err := tx.Exec(`INSERT INTO recording_orders
			(project_id, run_id, id, label, revision, expires_at, estimate_micros, reserve_micros, unpriced_parts)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, tx.projectID, runID, order.ID, order.Label, order.Revision,
			order.ExpiresAt, order.EstimateMicros, order.ReserveMicros, order.UnpricedParts); err != nil {
			return err
		}
		for _, part := range order.Parts {
			if part.needsGrant() {
				version, err := tx.orderSpendingVersion()
				if err != nil {
					return err
				}
				if version == "blocked" {
					return ErrUnreservedSpend
				}
			}
			summary, err := json.Marshal(part)
			if err != nil {
				return err
			}
			frozen := part.request.receiptInputs()
			frozen.Request.References = make([]CompiledReference, 0, len(part.References))
			for _, ref := range part.References {
				frozen.Request.References = append(frozen.Request.References, CompiledReference{ReferenceSummary: ref})
			}
			inputs, err := json.Marshal(orderPartInputs{
				recordingQuoteInputs: recordingQuoteInputs{compiledRequestInputs: frozen, PermissionRevisions: part.permission},
				HistoricalEstimate:   part.request.estimate,
				Replaces:             part.replaces,
			})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO recording_order_parts (id, order_id, request_digest, summary, inputs)
				VALUES (?, ?, ?, ?, ?)`, part.ID, order.ID, part.RequestDigest, summary, inputs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tx *catalogTx) readOrder(id string) (Order, error) {
	exists, err := tx.hasTable("recording_orders")
	if err != nil {
		return Order{}, err
	}
	if !exists {
		return Order{}, orderNotFound(id)
	}
	order := Order{State: "prepared"}
	err = tx.QueryRow(`SELECT id, label, revision, expires_at, estimate_micros, reserve_micros, unpriced_parts
		FROM recording_orders WHERE project_id = ? AND id = ?`, tx.projectID, id).Scan(&order.ID, &order.Label, &order.Revision,
		&order.ExpiresAt, &order.EstimateMicros, &order.ReserveMicros, &order.UnpricedParts)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, orderNotFound(id)
	}
	if err != nil {
		return Order{}, err
	}
	rows, err := tx.Query(`SELECT id, request_digest, summary, inputs, COALESCE(attempt_ref, '')
		FROM recording_order_parts WHERE order_id = ? ORDER BY position`, order.ID)
	if err != nil {
		return Order{}, err
	}
	defer rows.Close()
	for rows.Next() {
		part, err := scanOrderPart(rows)
		if err != nil {
			return Order{}, err
		}
		order.Parts = append(order.Parts, part)
	}
	return order, rows.Err()
}

type orderPartInputs struct {
	recordingQuoteInputs
	HistoricalEstimate *requests.Estimate
	Replaces           string `json:",omitempty"`
}

func scanOrderPart(row *sql.Rows) (OrderPart, error) {
	var id, digest string
	var summary, inputs []byte
	var part OrderPart
	if err := row.Scan(&id, &digest, &summary, &inputs, &part.attemptRef); err != nil {
		return part, err
	}
	if err := json.Unmarshal(summary, &part); err != nil {
		return part, err
	}
	var frozen orderPartInputs
	if err := json.Unmarshal(inputs, &frozen); err != nil {
		return part, err
	}
	part.request, part.permission = frozen.Request, frozen.PermissionRevisions
	part.replaces = frozen.Replaces
	part.request.estimate = frozen.HistoricalEstimate
	part.request.route, part.request.audition = frozen.Route, frozen.Audition
	request := part.request
	if part.ID != id || part.RequestDigest != digest || digest != request.RequestDigest || digest != request.digest(request.route) ||
		request.Via != part.Provider || request.Model != part.Model || request.Job != part.Job ||
		!slices.Equal(request.referenceSummaries(), part.References) || len(part.permission) != len(part.References) ||
		(part.EstimateMicros == nil) != (part.ReserveMicros == nil) {
		return part, errors.New("stored recording order part does not match its frozen request")
	}
	return part, nil
}

func (tx *catalogTx) orderIDs() ([]string, error) {
	exists, err := tx.hasTable("recording_orders")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT id FROM recording_orders WHERE project_id = ? ORDER BY position`, tx.projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (tx *catalogTx) orderCollectionVersion(ownRun string) (string, error) {
	version := "0"
	exists, err := tx.hasTable("recording_orders")
	if err != nil || !exists {
		return version, err
	}
	err = tx.QueryRow(`SELECT CAST(COALESCE(MAX(position), 0) AS TEXT)
		FROM recording_orders WHERE project_id = ? AND run_id != ?`, tx.projectID, ownRun).Scan(&version)
	return version, err
}

func (tx *catalogTx) orderVersion(id string, now int64) (string, error) {
	order, err := tx.readOrder(id)
	if errors.Is(err, ErrOrderMissing) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := order.inspect(tx, now); err != nil {
		return "", err
	}
	return fingerprint(order), nil
}

func (tx *catalogTx) orderSpendingVersion() (string, error) {
	if tx == nil || !tx.hasSpendLedger {
		return "", nil
	}
	var unsettled bool
	err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM spend_attempts a WHERE a.project_id = ? AND a.charge_micros IS NULL AND a.hold_micros IS NULL
		AND NOT EXISTS (SELECT 1 FROM role_auditions r WHERE r.job_ref = a.ref AND r.archived)
	)`, tx.projectID).Scan(&unsettled)
	if unsettled {
		return "blocked", err
	}
	return "", err
}

func (tx *catalogTx) orderReuseVersion(digest string) (string, error) {
	var receiptVersion, spendVersion string
	var err error
	if tx != nil && tx.hasRecordingReceipts {
		receiptVersion, err = tx.receiptVersion("r.request_digest = ?", digest)
		if err != nil {
			return "", err
		}
	}
	if tx != nil && tx.hasSpendSubmissions {
		attempts, err := tx.readSpendAttempts(` AND s.request_digest = ?`, []any{digest})
		if err != nil {
			return "", err
		}
		spendVersion = fingerprint(attempts)
	}
	return fingerprint(receiptVersion, spendVersion), nil
}

const localReceiptPrefix = "local-receipt:"

func (tx *catalogTx) receiptVersion(filter string, args ...any) (string, error) {
	if tx == nil || !tx.hasRecordingReceipts {
		return "", nil
	}
	rows, err := tx.Query(`SELECT r.take_id, r.request_digest, r.provider, r.audio_sha256, r.inputs
		FROM recording_receipts r JOIN recording_takes t ON r.take_id = t.id WHERE `+filter+` ORDER BY r.position`, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var entries [][5]string
	for rows.Next() {
		var entry [5]string
		if err := rows.Scan(&entry[0], &entry[1], &entry[2], &entry[3], &entry[4]); err != nil {
			return "", err
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return "", rows.Err()
	}
	return fingerprint(entries), rows.Err()
}

func (tx *catalogTx) localReceiptVersion(subject string) (string, error) {
	scene, job, _ := strings.Cut(subject, ":")
	return tx.receiptVersion("t.scene_id = ? AND t.job = ?", scene, job)
}
