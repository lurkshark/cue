package project

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrRecordingQuoteMissing = errors.New("recording quote was not found in this project")
var ErrQuotePermission = errors.New("generation permission no longer matches the recording quote")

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
	summary     RecordingQuoteSummary
	sceneID     string
	request     CompiledRequest
	permissions []string
	script      *recordedScript
}

type recordingQuoteInputs struct {
	compiledRequestInputs
	PermissionRevisions []string        `json:",omitempty"`
	Script              *recordedScript `json:",omitempty"`
}

func (q RecordingQuote) SceneRef() string {
	if q.sceneID == "" {
		return ""
	}
	return ScenePrefix + q.sceneID
}

func (q RecordingQuote) submissionSceneRevision(tx *catalogTx) (string, error) {
	if q.sceneID == "" {
		return "", nil
	}
	scene, err := tx.scene(q.sceneID)
	return scene.revision, err
}

func (q RecordingQuote) matchesDeliveryScene(tx *catalogTx, revision string) bool {
	if q.sceneID == "" {
		return revision == ""
	}
	if revision == "" {
		return false
	}
	scene, err := tx.sceneAt(q.sceneID, revision)
	return err == nil && scene.revision == revision
}

func (q RecordingQuote) AuditionRequest() *CompiledRequest {
	if q.request.audition == nil {
		return nil
	}
	return &q.request
}

func (q RecordingQuote) AuditionSource() AuditionSource { return *q.request.audition }

func (q RecordingQuote) IsLineTest() bool { return q.request.route.Adapter == seedLineTest }

// A receipt needs the exact bytes pinned at quote time, even if the active
// reference was later replaced or its permission withdrawn.
func (p *Project) QuoteReceiptRequest(quote RecordingQuote) (*CompiledRequest, error) {
	frozen := quote.AuditionRequest()
	if frozen == nil || !quote.IsLineTest() {
		return frozen, nil
	}
	request := *frozen
	request.References = slices.Clone(frozen.References)
	for i := range request.References {
		ref := &request.References[i]
		filename := (GenerationReference{Digest: ref.Digest}).filename()
		file, err := p.openStoredMedia(filename)
		if err != nil {
			return nil, sceneProblem(ErrInvalidGenerationReference, ref.Voice, err.Error())
		}
		ref.Data, err = io.ReadAll(file)
		file.Close()
		if err != nil {
			return nil, sceneProblem(ErrInvalidGenerationReference, ref.Voice, err.Error())
		}
		digest, err := media.Digest(bytes.NewReader(ref.Data))
		if err != nil || digest != ref.Digest {
			return nil, sceneProblem(ErrInvalidGenerationReference, ref.Voice, "the recorded reference WAV does not match its frozen digest")
		}
	}
	return &request, nil
}

func (q RecordingQuote) Summary() RecordingQuoteSummary { return q.summary }

func (q RecordingQuote) RetainedBytes() int {
	if q.summary.Quote == "" {
		return 0
	}
	// Include per-record and per-reference metadata alongside the model text.
	size := 1024 + len(q.request.References)*256 + len(q.request.Prompt) + len(q.request.route.Template)
	if source := q.request.audition; source != nil {
		size += len(source.Cue) + len(source.Direction) + len(source.Voice) + len(source.Canonical) + len(source.Term)
		if source.Role != nil {
			size += len(source.Role.Direction) + len(source.Role.SpokenLine)
		}
	}
	for _, turn := range q.request.Turns {
		size += 32 + len(turn.Voice) + len(turn.Text)
	}
	return size
}

func (v *Inspection) freezeRecordingQuote(id string, request CompiledRequest, row RecordingQuoteSummary, now time.Time) (RecordingQuote, error) {
	permissions := make([]string, 0, len(row.References))
	for _, ref := range row.References {
		active, revision, err := v.tx.activeGenerationPermission(ref.Voice)
		if err != nil {
			return RecordingQuote{}, err
		}
		if active == nil || active.Digest != ref.Digest || revision == "" {
			return RecordingQuote{}, sceneProblem(ErrGenerationReferenceRequired, ref.Voice, "refresh the quote with the active generation permission")
		}
		permissions = append(permissions, revision)
	}
	row.Quote = RecordingQuotePrefix + rand.Text()
	expiresAt := now.Add(recordingQuoteLifetime).UnixMilli()
	row.ExpiresAt = &expiresAt
	row.Applicability = "applicable"
	var script *recordedScript
	if id != "" {
		scene, err := v.Scene(id)
		if err != nil {
			return RecordingQuote{}, err
		}
		script, err = v.captureTakeScript(scene.Scene, request.Job)
		if err != nil {
			return RecordingQuote{}, err
		}
	}
	return RecordingQuote{summary: row, sceneID: id, request: request, permissions: permissions, script: script}, nil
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
		inputs, err := json.Marshal(recordingQuoteInputs{
			compiledRequestInputs: compiledRequestInputs{Request: request, Route: request.route, Audition: request.audition},
			PermissionRevisions:   quote.permissions,
			Script:                quote.script,
		})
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

func (tx *catalogTx) recordingQuote(id, projectID string) (RecordingQuote, error) {
	missing := sceneProblem(ErrRecordingQuoteMissing, id, "use a quote issued by this project or prepare a new one")
	var quote RecordingQuote
	if tx == nil || !tx.hasRecordingQuotes {
		return quote, missing
	}
	var body, inputs string
	err := tx.QueryRow(`SELECT scene_id, summary, inputs FROM recording_quotes WHERE id = ? AND project_id = ?`, id, projectID).
		Scan(&quote.sceneID, &body, &inputs)
	if errors.Is(err, sql.ErrNoRows) {
		return quote, missing
	}
	if err != nil {
		return quote, err
	}
	row := &quote.summary
	if err := json.Unmarshal([]byte(body), row); err != nil {
		return quote, err
	}
	var frozen recordingQuoteInputs
	if err := json.Unmarshal([]byte(inputs), &frozen); err != nil {
		return quote, err
	}
	quote.request = frozen.Request
	quote.permissions = frozen.PermissionRevisions
	quote.script = frozen.Script
	request := &quote.request
	request.route, request.audition = frozen.Route, frozen.Audition
	if row.ExpiresAt == nil || row.Quote != id || row.Job != request.Job ||
		row.Model != request.Model || row.Provider != request.Via ||
		row.RequestDigest != request.RequestDigest || row.RequestDigest != request.digest(request.route) ||
		!slices.Equal(row.References, request.referenceSummaries()) {
		return quote, errors.New("stored recording quote does not match its frozen request")
	}
	sample := request.route.Adapter == seedAudition || request.route.Adapter == seedLineTest
	role := request.audition.roleText()
	if sample != (request.audition != nil) || sample && !request.validAuditionInputs(request.route.Adapter, request.audition) ||
		quote.IsLineTest() != (row.LineTestSummary != nil) || (quote.sceneID == "") != (role != nil) ||
		(role == nil) != (row.RoleAuditionText == nil) || role != nil && *role != *row.RoleAuditionText {
		return quote, errors.New("stored audition quote has inconsistent inputs")
	}
	return quote, nil
}

func (v *Inspection) InspectRecordingQuote(id string, now time.Time) (RecordingQuote, error) {
	quote, err := v.tx.recordingQuote(id, v.Project)
	if err != nil {
		return RecordingQuote{}, err
	}
	row := &quote.summary
	refresh := quote.refreshInstruction()
	if now.UnixMilli() >= *row.ExpiresAt {
		row.Applicability = "expired"
		row.Guidance = strings.TrimSpace(row.Guidance + " To refresh the expired quote, " + refresh + ".")
		return quote, nil
	}
	if err := v.tx.checkQuotePermissions(quote); err != nil {
		if !errors.Is(err, ErrQuotePermission) {
			return RecordingQuote{}, err
		}
		row.Applicability = "stale"
		row.Guidance = strings.TrimSpace(row.Guidance + " " + err.Error() + ".")
		return quote, nil
	}
	matches, err := v.matchesQuoteRequest(quote.sceneID, quote.request, *row, CompileOptions{})
	if err != nil {
		return RecordingQuote{}, err
	}
	if !matches {
		row.Applicability = "stale"
		row.Guidance = strings.TrimSpace(row.Guidance + " Review the current request inputs, then " + refresh + ".")
	}
	return quote, nil
}

func (q RecordingQuote) refreshInstruction() string {
	if q.IsLineTest() {
		return "prepare a new pronunciation test quote"
	}
	if q.summary.RoleAuditionText != nil {
		return "prepare a new audition quote for " + q.summary.Voice + " with the intended line"
	}
	if q.request.audition != nil {
		return "prepare a new casting audition quote"
	}
	return "run the scene estimate again"
}

func (tx *catalogTx) checkQuotePermissions(quote RecordingQuote) error {
	for i, ref := range quote.summary.References {
		active, revision, err := tx.activeGenerationPermission(ref.Voice)
		if err != nil {
			return err
		}
		if active == nil || i >= len(quote.permissions) || revision == "" || revision != quote.permissions[i] || active.Digest != ref.Digest {
			return sceneProblem(ErrQuotePermission, ref.Voice, "recast or confirm the current reference with fresh permission, then "+quote.refreshInstruction())
		}
	}
	return nil
}
