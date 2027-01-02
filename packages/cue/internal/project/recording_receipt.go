package project

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const recordingReceiptSchema = `
CREATE TABLE IF NOT EXISTS recording_receipts (
	position INTEGER PRIMARY KEY,
	take_id TEXT NOT NULL REFERENCES recording_takes(id),
	request_digest TEXT NOT NULL,
	provider TEXT NOT NULL,
	audio_sha256 TEXT NOT NULL,
	inputs TEXT NOT NULL,
	UNIQUE (take_id, request_digest)
) STRICT;
CREATE INDEX IF NOT EXISTS recording_receipts_by_request ON recording_receipts(request_digest);`

var ErrRecordingReceipt = errors.New("invalid recording receipt")

const takeReceiptPrefix = "take-receipt:"

type RecordingReceipt struct {
	RequestDigest string `json:"request_digest"`
	Provider      string `json:"provider"`
	AudioSHA256   string `json:"audio_sha256"`
}

// Retain the effective inputs and route needed to reproduce the fingerprint.
// The reference digests pin the already verified attachments without copying
// WAV bytes into the catalog.
type compiledRequestInputs struct {
	Request   CompiledRequest
	Route     strategyRoute
	Audition  *AuditionSource `json:",omitempty"`
	ReusedFor string          `json:",omitempty"`
}

func (request CompiledRequest) receiptInputs() compiledRequestInputs {
	return compiledRequestInputs{Request: request, Route: request.route, Audition: request.audition}
}

func (p *Project) ImportRecordingReceipt(path, takeID string) (Identity, RecordingReceipt, error) {
	ref := TakePrefix + strings.TrimPrefix(takeID, TakePrefix)
	invalid := func(reason string) (Identity, RecordingReceipt, error) {
		return Identity{}, RecordingReceipt{}, sceneProblem(ErrRecordingReceipt, ref, reason)
	}
	request, receipt, err := readRecordingReceipt(path, ref, false)
	if err != nil {
		return Identity{}, RecordingReceipt{}, err
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, RecordingReceipt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return Identity{}, RecordingReceipt{}, err
	}
	if request.Job != take.Job || receipt.AudioSHA256 != take.Digest || p.checkOriginal(take) != RecordingUsable {
		return invalid("the receipt must identify the take's job and intact, decodable original recording")
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecordingReceipt{}, err
	}
	view := Inspection{Identity: identity, tx: tx, project: p}
	requests, err := view.CompileScene(strings.TrimPrefix(take.Scene, ScenePrefix), CompileOptions{matchExisting: true})
	if err != nil && !isCompileBlocker(err) && !errors.Is(err, ErrSceneDraft) && !errors.Is(err, ErrSceneRetired) {
		return Identity{}, RecordingReceipt{}, err
	}
	i := slices.IndexFunc(requests, func(candidate CompiledRequest) bool { return candidate.Job == take.Job })
	if i < 0 {
		return invalid("compile the take's current scene and job before binding its receipt")
	}
	current := requests[i]
	receipt, err = tx.bindRecordingReceipt(take, request, receipt, current)
	if err != nil {
		return Identity{}, RecordingReceipt{}, err
	}
	return identity, receipt, tx.Commit()
}

func readRecordingReceipt(path, ref string, audition bool) (CompiledRequest, RecordingReceipt, error) {
	invalid := func(reason string) (CompiledRequest, RecordingReceipt, error) {
		return CompiledRequest{}, RecordingReceipt{}, sceneProblem(ErrRecordingReceipt, ref, reason)
	}
	body, err := readRegularFile(path)
	if err != nil {
		return invalid(err.Error())
	}
	if !utf8.Valid(body) {
		return invalid("use a UTF-8 receipt JSON file")
	}
	var receipt RecordingReceipt
	var exported json.RawMessage
	if err := requiredJSONFields(body, map[string]any{
		"request": &exported, "provider": &receipt.Provider, "audio_sha256": &receipt.AudioSHA256,
	}); err != nil {
		return invalid(err.Error())
	}
	var request CompiledRequest
	if audition {
		if err := requiredJSONFields(exported, map[string]any{
			"job": &request.Job, "request_digest": &request.RequestDigest,
			"via": &request.Via, "model": &request.Model, "prompt": &request.Prompt,
			"references": &request.References,
		}); err != nil {
			return invalid(err.Error())
		}
	} else {
		decoder := json.NewDecoder(bytes.NewReader(exported))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			return invalid(err.Error())
		}
	}
	if request.Via != receipt.Provider || !validMediaDigest(request.RequestDigest) ||
		!validMediaDigest(receipt.AudioSHA256) {
		return invalid("use the route and request digest from the compile export and the take's original audio digest")
	}
	for i := range request.References {
		reference := &request.References[i]
		digest, err := media.Digest(bytes.NewReader(reference.Data))
		if err != nil || len(reference.Data) == 0 || digest != reference.Digest {
			return invalid("the exported reference WAV bytes must match their digest")
		}
		reference.Data = nil
	}
	return request, receipt, nil
}

func (tx *catalogTx) bindRecordingReceipt(take Take, request CompiledRequest, receipt RecordingReceipt, current CompiledRequest) (RecordingReceipt, error) {
	invalid := func(reason string) (RecordingReceipt, error) {
		return RecordingReceipt{}, sceneProblem(ErrRecordingReceipt, take.Ref, reason)
	}
	if receipt.AudioSHA256 != take.Digest || request.Job != current.Job ||
		request.Via != current.Via || request.Model != current.Model || request.Prompt != current.Prompt ||
		!slices.Equal(request.Turns, current.Turns) ||
		!slices.EqualFunc(request.References, current.References, func(a, b CompiledReference) bool {
			return a.ReferenceSummary == b.ReferenceSummary
		}) {
		return invalid("use the exact model inputs and original audio digest")
	}
	receipt.RequestDigest = request.digest(current.route)
	if receipt.RequestDigest != request.RequestDigest || receipt.RequestDigest != current.RequestDigest {
		return invalid("the request digest must match the canonical model inputs")
	}
	inputs := compiledRequestInputs{Request: request, Route: current.route, Audition: current.audition}
	if err := tx.writeRecordingReceipt(take, receipt, inputs); err != nil {
		return RecordingReceipt{}, err
	}
	return receipt, nil
}

func (tx *catalogTx) writeRecordingReceipt(take Take, receipt RecordingReceipt, inputs compiledRequestInputs) error {
	body, err := json.Marshal(inputs)
	if err != nil {
		return err
	}
	if !tx.hasRecordingReceipts {
		if _, err := tx.Exec(recordingReceiptSchema); err != nil {
			return err
		}
		tx.hasRecordingReceipts = true
	}
	_, err = tx.Exec(`INSERT INTO recording_receipts (take_id, request_digest, provider, audio_sha256, inputs)
	VALUES (?, ?, ?, ?, ?) ON CONFLICT (take_id, request_digest) DO NOTHING`,
		strings.TrimPrefix(take.Ref, TakePrefix), receipt.RequestDigest, receipt.Provider, receipt.AudioSHA256, string(body))
	return err
}

func (c *catalogTx) recordingReceiptHistory(takeID string) ([]RecordingReceipt, error) {
	receipts := []RecordingReceipt{}
	if c == nil || !c.hasRecordingReceipts {
		return receipts, nil
	}
	rows, err := c.Query(`SELECT request_digest, provider, audio_sha256 FROM recording_receipts
		WHERE take_id = ? ORDER BY position`, takeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var receipt RecordingReceipt
		if err := rows.Scan(&receipt.RequestDigest, &receipt.Provider, &receipt.AudioSHA256); err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, rows.Err()
}

// TakeRequestReferences returns metadata from the latest receipt bound to this
// take. A nil slice identifies a take with no receipt, while an empty nonnil
// slice identifies a request that used no attachments.
func (v *Inspection) TakeRequestReferences(take Take) ([]ReferenceSummary, error) {
	request, err := v.takeRecordedRequest(take)
	if err != nil || request == nil {
		return nil, err
	}
	return request.referenceSummaries(), nil
}

func (r *ChangeRun) TakeRequest(take Take, base bool) (*ProductionJob, error) {
	inputs, err := r.recordedInputs(take, "", base)
	if err != nil || inputs == nil {
		return nil, err
	}
	request := inputs.Request
	return &ProductionJob{Job: request.Job, Digest: request.RequestDigest, Request: request}, nil
}

func (v *Inspection) takeRecordedRequest(take Take) (*CompiledRequest, error) {
	inputs, err := v.takeRecordedInputs(take, "")
	if err != nil || inputs == nil {
		return nil, err
	}
	return &inputs.Request, nil
}

func (r *ChangeRun) recordedInputs(take Take, digest string, base bool) (*compiledRequestInputs, error) {
	if !base {
		if inputs, ok := r.work.edits.reusedRequests[take.Ref]; ok {
			if digest != "" && inputs.Request.RequestDigest != digest {
				return nil, nil
			}
			return &inputs, nil
		}
	}
	if err := r.observe(takeReceiptPrefix + strings.TrimPrefix(take.Ref, TakePrefix)); err != nil {
		return nil, err
	}
	return r.base.takeRecordedInputs(take, digest)
}

func (v *Inspection) takeRecordedInputs(take Take, digest string) (*compiledRequestInputs, error) {
	if v.tx == nil || !v.tx.hasRecordingReceipts {
		return nil, nil
	}
	var receipt RecordingReceipt
	var body string
	err := v.tx.QueryRow(`SELECT request_digest, provider, audio_sha256, inputs FROM recording_receipts
		WHERE take_id = ? AND (? = '' OR request_digest = ?) ORDER BY position DESC LIMIT 1`,
		strings.TrimPrefix(take.Ref, TakePrefix), digest, digest).
		Scan(&receipt.RequestDigest, &receipt.Provider, &receipt.AudioSHA256, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var inputs compiledRequestInputs
	if json.Unmarshal([]byte(body), &inputs) != nil || !inputs.verifies(receipt, take) {
		return nil, sceneProblem(ErrRecordingReceipt, take.Ref, "the retained request receipt disagrees with the take or request identity")
	}
	inputs.Request.route, inputs.Request.audition = inputs.Route, inputs.Audition
	return &inputs, nil
}

func (inputs compiledRequestInputs) verifies(receipt RecordingReceipt, take Take) bool {
	request, route := inputs.Request, inputs.Route
	jobMatches := request.Job == take.Job
	switch {
	case inputs.ReusedFor != "":
		jobMatches = !take.isAudition() && inputs.ReusedFor == take.Job && route.Adapter != seedAudition && route.Adapter != seedLineTest
	case route.Adapter == seedAudition || route.Adapter == seedLineTest:
		jobMatches = take.isAudition() && request.validAuditionInputs(route.Adapter, inputs.Audition)
	}
	return jobMatches && request.Via == route.Via && request.Model == route.Model &&
		request.Via == receipt.Provider && request.RequestDigest == receipt.RequestDigest &&
		request.digest(route) == receipt.RequestDigest && receipt.AudioSHA256 == take.Digest
}

func (request CompiledRequest) validAuditionInputs(adapter string, source *AuditionSource) bool {
	if source == nil || len(request.Turns) != 0 {
		return false
	}
	if adapter == seedAudition {
		if role := source.roleText(); role != nil {
			if source.Cue != "" || source.Term != "" || role.Voice == "" || role.Line == "" ||
				role.SpokenLine == "" || role.Direction == "" ||
				source.Direction != "" && source.Direction != role.Direction ||
				request.Prompt != auditionPrompt(role.Direction, role.SpokenLine) {
				return false
			}
		}
		return request.Job == auditionJob && len(request.References) == 0
	}
	if request.Job != lineTestJob || len(request.References) != 1 || source.Role != nil {
		return false
	}
	ref := request.References[0]
	return source.Voice != "" && ref.Voice == source.Voice && ref.Slot == seedSlot(1) && validMediaDigest(ref.Digest)
}
