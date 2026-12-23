package project

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrGrantReason       = errors.New("the grant requires a nonblank UTF-8 reason")
	ErrGrantExpired      = errors.New("the grant deadline has been reached")
	ErrQuoteExpired      = errors.New("the recording quote has expired")
	ErrQuoteStale        = errors.New("the recording quote no longer matches committed inputs")
	ErrGrantReservation  = errors.New("the proposed reservation is insufficient")
	ErrUnknownRate       = errors.New("the quote has no usable rate")
	ErrBudgetUnavailable = errors.New("the project budget cannot cover this reservation")
)

type SpendReference struct {
	ReferenceSummary
	PermissionRevision string `json:"permission_revision"`
}

type SpendGrant struct {
	ID            string           `json:"id"`
	RequestDigest string           `json:"request_digest"`
	Provider      string           `json:"provider"`
	References    []SpendReference `json:"references"`
	ReserveMicros int64            `json:"reserve_micros"`
	Reason        string           `json:"reason"`
	ExpiresAt     int64            `json:"expires_at"`
}

type GrantTerms struct {
	ReserveMicros  int64
	ExpiresAt      time.Time
	Reason         string
	AckUnknownRate bool
}

// IssueSpendGrant is called by the trusted command path. It authorizes a later
// submission. The transaction records only the grant.
func (p *Project) IssueSpendGrant(quoteID string, terms GrantTerms, now func() time.Time) (Identity, SpendGrant, error) {
	if strings.TrimSpace(terms.Reason) == "" || !utf8.ValidString(terms.Reason) || strings.ContainsRune(terms.Reason, 0) {
		return Identity{}, SpendGrant{}, ErrGrantReason
	}
	if terms.ReserveMicros < 0 {
		return Identity{}, SpendGrant{}, ErrSpendAmount
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	quote, err := view.InspectRecordingQuote(quoteID, now())
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	if err := quote.checkGrantTerms(terms, now()); err != nil {
		return Identity{}, SpendGrant{}, err
	}
	budget, err := tx.spendBudget()
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	if budget.LimitMicros == 0 || terms.ReserveMicros > budget.AvailableMicros {
		return Identity{}, SpendGrant{}, sceneProblem(ErrBudgetUnavailable, quoteID,
			fmt.Sprintf("the requested reservation is %d micros and the project has %d available", terms.ReserveMicros, budget.AvailableMicros))
	}
	row := quote.Summary()
	grant := SpendGrant{
		ID: "g_" + rand.Text(), RequestDigest: row.RequestDigest, Provider: row.Provider,
		References:    make([]SpendReference, 0, len(row.References)),
		ReserveMicros: terms.ReserveMicros, Reason: terms.Reason, ExpiresAt: terms.ExpiresAt.UnixMilli(),
	}
	for i, ref := range row.References {
		grant.References = append(grant.References, SpendReference{ref, quote.permissions[i]})
	}
	references, err := json.Marshal(grant.References)
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	_, err = tx.Exec(`INSERT INTO spend_grants (id, project_id, quote_id, request_digest, provider, attachments, reserve_micros, reason, expires_at, ack_unknown_rate)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, grant.ID, identity.Project, quoteID, grant.RequestDigest, grant.Provider,
		string(references), grant.ReserveMicros, grant.Reason, grant.ExpiresAt, terms.AckUnknownRate)
	if err != nil {
		return Identity{}, SpendGrant{}, err
	}
	return identity, grant, tx.Commit()
}

func (q RecordingQuote) checkGrantTerms(terms GrantTerms, now time.Time) error {
	row := q.Summary()
	switch {
	case now.UnixMilli() >= *row.ExpiresAt:
		return sceneProblem(ErrQuoteExpired, row.Quote, "refresh the quote before issuing a grant")
	case row.Applicability != "applicable" || row.Action != "record":
		return sceneProblem(ErrQuoteStale, row.Quote, row.Guidance)
	case now.UnixMilli() >= terms.ExpiresAt.UnixMilli():
		return sceneProblem(ErrGrantExpired, row.Quote, "supply a future UTC deadline")
	case row.UnknownRate && !terms.AckUnknownRate:
		return sceneProblem(ErrUnknownRate, row.Quote, "acknowledge the unknown rate before authorizing a reservation")
	case row.UnknownRate && terms.ReserveMicros == 0:
		return sceneProblem(ErrGrantReservation, row.Quote, "an unknown rate requires a positive reservation")
	case !row.UnknownRate && row.EstimateMicros == nil:
		return sceneProblem(ErrQuoteStale, row.Quote, "the quote has no eligible price")
	case row.EstimateMicros != nil && terms.ReserveMicros < *row.EstimateMicros:
		return sceneProblem(ErrGrantReservation, row.Quote, fmt.Sprintf("reserve at least the quoted estimate of %d micros", *row.EstimateMicros))
	}
	return nil
}
