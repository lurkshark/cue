package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

var ErrRecordingQuoteMissing = errors.New("recording quote was not found in this project")

const recordingQuoteSchema = `
CREATE TABLE IF NOT EXISTS recording_quotes (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	scene_id TEXT NOT NULL,
	summary TEXT NOT NULL,
	inputs TEXT NOT NULL
) STRICT;`

// RecordingQuote carries an immutable request until the command or run
// succeeds. A summary without an ID has no catalog entry.
type RecordingQuote struct {
	summary RecordingQuoteSummary
	sceneID string
	request CompiledRequest
}

func (q RecordingQuote) Summary() RecordingQuoteSummary { return q.summary }

func (q RecordingQuote) RetainedBytes() int {
	if q.summary.Quote == "" {
		return 0
	}
	// Include per-record and per-reference metadata alongside the model text.
	size := 1024 + len(q.request.References)*256 + len(q.request.Prompt) + len(q.request.route.Template)
	for _, turn := range q.request.Turns {
		size += 32 + len(turn.Voice) + len(turn.Text)
	}
	return size
}

func freezeRecordingQuote(id string, request CompiledRequest, row RecordingQuoteSummary, now time.Time) RecordingQuote {
	row.Quote = RecordingQuotePrefix + rand.Text()
	expiresAt := now.Add(recordingQuoteLifetime).UnixMilli()
	row.ExpiresAt = &expiresAt
	row.Applicability = "applicable"
	return RecordingQuote{summary: row, sceneID: id, request: request}
}

func (p *Project) SaveRecordingQuotes(ctx context.Context, quotes []RecordingQuote) error {
	if len(quotes) == 0 {
		return nil
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return ErrRecordingQuoteMissing
	}
	defer tx.close()
	if err := tx.writeRecordingQuotes(quotes); err != nil {
		return err
	}
	return tx.Commit()
}

func (tx *catalogTx) writeRecordingQuotes(quotes []RecordingQuote) error {
	if len(quotes) == 0 {
		return nil
	}
	if !tx.hasRecordingQuotes {
		if _, err := tx.ExecContext(tx.ctx, recordingQuoteSchema); err != nil {
			return err
		}
		tx.hasRecordingQuotes = true
	}
	for _, quote := range quotes {
		summary, err := json.Marshal(quote.summary)
		if err != nil {
			return err
		}
		// Keep immutable model inputs. Generation WAVs already live in the
		// media store and are pinned by their digests on the compiled request.
		request := quote.request
		request.References = make([]CompiledReference, 0, len(quote.request.References))
		for _, ref := range quote.request.References {
			request.References = append(request.References, CompiledReference{ReferenceSummary: ref.ReferenceSummary})
		}
		inputs, err := json.Marshal(compiledRequestInputs{Request: request, Route: request.route})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(tx.ctx, `INSERT INTO recording_quotes (id, project_id, scene_id, summary, inputs)
			VALUES (?, ?, ?, ?, ?)`, quote.summary.Quote, tx.projectID, quote.sceneID, string(summary), string(inputs)); err != nil {
			return err
		}
	}
	return nil
}

func (v *Inspection) InspectRecordingQuote(id string, now time.Time) (string, RecordingQuoteSummary, error) {
	missing := sceneProblem(ErrRecordingQuoteMissing, id, "use a quote issued in this project or run cue estimate SCENE")
	var row RecordingQuoteSummary
	if v.tx == nil || !v.tx.hasRecordingQuotes {
		return "", row, missing
	}
	var sceneID, body, inputs string
	err := v.tx.QueryRow(`SELECT scene_id, summary, inputs FROM recording_quotes WHERE id = ? AND project_id = ?`, id, v.Project).
		Scan(&sceneID, &body, &inputs)
	if errors.Is(err, sql.ErrNoRows) {
		return "", row, missing
	}
	if err != nil {
		return "", row, err
	}
	if err := json.Unmarshal([]byte(body), &row); err != nil {
		return "", row, err
	}
	var frozen compiledRequestInputs
	if err := json.Unmarshal([]byte(inputs), &frozen); err != nil {
		return "", row, err
	}
	request := frozen.Request
	if row.ExpiresAt == nil || row.Quote != id || row.Job != request.Job ||
		row.Model != request.Model || row.Provider != request.Via ||
		row.RequestDigest != request.RequestDigest || row.RequestDigest != request.digest(frozen.Route) ||
		!slices.Equal(row.References, request.referenceSummaries()) {
		return "", row, errors.New("stored recording quote does not match its frozen request")
	}
	if now.UnixMilli() >= *row.ExpiresAt {
		row.Applicability = "expired"
		row.Guidance = "Run the scene estimate again to refresh the expired quote."
		return sceneID, row, nil
	}
	matches, err := v.matchesQuoteRequest(sceneID, row, CompileOptions{})
	if err != nil {
		return "", row, err
	}
	if !matches {
		row.Applicability = "stale"
		row.Guidance = "Review the current request and permitted references, then run the scene estimate again."
	}
	return sceneID, row, nil
}
