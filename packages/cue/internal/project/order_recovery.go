package project

type OrderRecordingRecovery struct {
	Part      string
	Attempt   string
	RequestID string
	Take      string
	Err       error
}

// RecoverOrderRecordings publishes complete local responses even if other
// parts cannot be recovered. Each part has its own catalog transaction.
func (p *Project) RecoverOrderRecordings() ([]OrderRecordingRecovery, error) {
	recoveries, err := p.pendingOrderRecordings()
	if err != nil {
		return nil, err
	}
	for i := range recoveries {
		recovery := &recoveries[i]
		if recovery.Err == nil {
			_, attempt, err := p.RecoverProviderDelivery(recovery.Attempt)
			recovery.Take, recovery.Err = attempt.Take, err
			recovery.RequestID = attempt.RequestID
		}
	}
	return recoveries, nil
}

func (p *Project) pendingOrderRecordings() ([]OrderRecordingRecovery, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil || tx == nil {
		return nil, err
	}
	defer tx.close()
	if !tx.hasSpendDelivery {
		return nil, nil
	}
	if exists, err := tx.hasTable("recording_order_parts"); err != nil || !exists {
		return nil, err
	}
	requestID := `''`
	if tx.hasFalQueue {
		requestID = `COALESCE((SELECT request_id FROM spend_fal_queue WHERE ref = s.ref), '')`
	}
	rows, err := tx.Query(`SELECT part.id, s.ref, s.provider, `+requestID+`, r.ref IS NOT NULL
		FROM recording_order_parts part
		JOIN recording_orders o ON o.id = part.order_id
		JOIN spend_submissions s ON s.ref = part.attempt_ref
		LEFT JOIN spend_delivery_receipts r ON r.ref = s.ref
		WHERE o.project_id = ? AND s.status = 'reserved'
		ORDER BY o.position, part.position`, tx.projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recoveries []OrderRecordingRecovery
	for rows.Next() {
		var recovery OrderRecordingRecovery
		var attempt SpendAttempt
		var hasReceipt bool
		if err := rows.Scan(&recovery.Part, &attempt.Ref, &attempt.Provider, &attempt.RequestID, &hasReceipt); err != nil {
			return nil, err
		}
		recovery.Attempt, recovery.RequestID = attempt.Ref, attempt.RequestID
		if hasReceipt {
			recoveries = append(recoveries, recovery)
			continue
		}
		kept, err := p.hasKeptDelivery(attempt)
		if kept || err != nil {
			recovery.Err = err
			recoveries = append(recoveries, recovery)
		}
	}
	return recoveries, rows.Err()
}
