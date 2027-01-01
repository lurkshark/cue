package project

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/providers"
)

const spendDeliverySchema = `
CREATE TABLE IF NOT EXISTS spend_delivery_receipts (
	ref TEXT PRIMARY KEY REFERENCES spend_submissions(ref),
	scene_revision TEXT NOT NULL,
	provider TEXT NOT NULL,
	generation_id TEXT,
	audio_sha256 TEXT NOT NULL,
	inputs TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS spend_submission_failures (
	ref TEXT PRIMARY KEY REFERENCES spend_submissions(ref),
	failure_code TEXT NOT NULL,
	http_status INTEGER,
 failure_reason TEXT
) STRICT;`

// Older receipts imply MP3. Store an explicit format only when the bytes are WAV.
const spendDeliveryFormatSchema = `CREATE TABLE IF NOT EXISTS spend_delivery_formats (
	ref TEXT PRIMARY KEY REFERENCES spend_delivery_receipts(ref),
	format TEXT NOT NULL CHECK (format = 'wav')
) STRICT;`

const providerRecordingSchema = `
CREATE TABLE IF NOT EXISTS provider_recording_takes (
	take_id TEXT PRIMARY KEY REFERENCES recording_takes(id),
	scene_revision TEXT NOT NULL,
	provider TEXT NOT NULL,
	job_ref TEXT NOT NULL UNIQUE
) STRICT;`

func (p *Project) AcceptProviderDelivery(sub ProviderSubmission, data []byte, generationID *string) (Identity, SpendAttempt, error) {
	facts, err := media.Inspect(bytes.NewReader(data), "provider recording.mp3")
	if err != nil || facts.Peak == 0 || sub.Provider != openRouter && facts.Format != "mp3" {
		return Identity{}, SpendAttempt{}, ErrSubmissionAudio
	}
	if sub.Provider == openRouter {
		if err := p.keepProviderResponse(sub, data, facts.Digest, facts.Format, generationID); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
		return p.recoverProviderDelivery(sub.Ref, true)
	}
	stage := "recording-stage-" + rand.Text()
	if err := p.stageMedia(stage, func(file *os.File) error {
		_, err := file.Write(data)
		return err
	}); err != nil {
		return Identity{}, SpendAttempt{}, ErrSubmissionDelivery
	}
	defer p.metadata.Remove(stage)
	return p.saveFalDelivery(sub, stage, facts.Digest)
}

func (p *Project) saveFalDelivery(sub ProviderSubmission, stage, digest string) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.spendAttempt(sub.Ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	changed := sceneProblem(ErrSubmissionRecovery, sub.Ref, "the job is no longer awaiting this delivery")
	if attempt.Provider != fal || sub.RequestID != attempt.RequestID || !providers.ValidFalRequestID(attempt.RequestID) {
		return Identity{}, SpendAttempt{}, changed
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	if attempt.Status == "ready" {
		// A concurrent poll already retained the original result.
		return view.finalizeProviderDelivery(attempt)
	}
	if attempt.Status != "queued" {
		return Identity{}, SpendAttempt{}, changed
	}
	if err := tx.insertDeliveryReceipt(sub.Ref, sub.sceneRevision, fal, digest, "mp3", nil, sub.quote); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if err := p.publishMedia(stage, recordingMediaName(digest, "mp3"), digest); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	// A completed poll installs the receipt and take in the same catalog transaction.
	identity, attempt, err = view.finalizeProviderDelivery(attempt)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	return identity, attempt, tx.Commit()
}

func (tx *catalogTx) insertDeliveryReceipt(ref, sceneRevision, provider, digest, format string, generationID *string, quote RecordingQuote) error {
	inputs, err := json.Marshal(quote.request.receiptInputs())
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO spend_delivery_receipts (ref, scene_revision, provider, generation_id, audio_sha256, inputs)
		VALUES (?, ?, ?, ?, ?, ?)`, ref, sceneRevision, provider, generationID, digest, string(inputs))
	if err != nil || format == "mp3" {
		return err
	}
	if _, err := tx.Exec(spendDeliveryFormatSchema); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO spend_delivery_formats (ref, format) VALUES (?, ?)`, ref, format)
	return err
}

func (tx *catalogTx) deliveryFormat(ref string) (string, error) {
	format := "mp3"
	if exists, err := tx.hasTable("spend_delivery_formats"); err != nil || !exists {
		return format, err
	}
	err := tx.QueryRow(`SELECT COALESCE((SELECT format FROM spend_delivery_formats WHERE ref = ?), 'mp3')`, ref).Scan(&format)
	return format, err
}

func (p *Project) RecoverProviderDelivery(ref string) (Identity, SpendAttempt, error) {
	return p.recoverProviderDelivery(ref, false)
}

func (p *Project) recoverProviderDelivery(ref string, commitReceiptFirst bool) (Identity, SpendAttempt, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	attempt, err := tx.spendAttempt(ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if err := attempt.ArchivedJobError(); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	view := Inspection{Identity: identity, project: p, tx: tx}
	stored, committed := false, false
	if attempt.Provider == fal && attempt.Status != "ready" && attempt.Status != "failed" {
		return view.recoverFalEnqueue(attempt)
	}
	if attempt.Provider == openRouter && tx.hasSpendDelivery {
		var original string
		stored, original, err = view.recordKeptDelivery(&attempt)
		if err != nil {
			return Identity{}, SpendAttempt{}, err
		}
		if original != "" {
			defer func() {
				if !committed {
					p.metadata.Remove(original)
				}
			}()
		}
	}
	if !stored || !commitReceiptFirst {
		identity, attempt, err = view.finalizeProviderDelivery(attempt)
		if err != nil {
			return Identity{}, SpendAttempt{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	committed = true
	if stored {
		p.metadata.RemoveAll(keptDeliveryDir(ref))
		if commitReceiptFirst {
			// Submit's receipt must survive interruption at the ready update.
			return p.RecoverProviderDelivery(ref)
		}
	}
	return identity, attempt, nil
}

func (v *Inspection) finalizeProviderDelivery(attempt SpendAttempt) (Identity, SpendAttempt, error) {
	ref := attempt.Ref
	missing := func(detail string) (Identity, SpendAttempt, error) {
		return Identity{}, SpendAttempt{}, sceneProblem(ErrSubmissionRecovery, ref, detail)
	}
	tx := v.tx
	if !tx.hasSpendDelivery || attempt.Status == "failed" || attempt.Provider != openRouter &&
		(attempt.Provider != fal || !providers.ValidFalRequestID(attempt.RequestID) || attempt.GenerationID != nil) {
		return missing("the attempt has no complete local delivery receipt")
	}
	var provider, digest, sceneRevision, inputs string
	var generationID sql.NullString
	err := tx.QueryRow(`SELECT provider, generation_id, audio_sha256, scene_revision, inputs FROM spend_delivery_receipts WHERE ref = ?`, ref).
		Scan(&provider, &generationID, &digest, &sceneRevision, &inputs)
	if errors.Is(err, sql.ErrNoRows) {
		return missing("the attempt has no complete local delivery receipt")
	}
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if provider != attempt.Provider || generationID.Valid != (attempt.GenerationID != nil) ||
		generationID.Valid && generationID.String != *attempt.GenerationID {
		return missing("the receipt's provider or generation ID disagrees with the attempt")
	}
	quote, err := tx.recordingQuote(attempt.Quote, v.Project)
	if err != nil || quote.summary.Provider != provider || quote.request.RequestSummary != attempt.RequestSummary {
		return missing("the attempt and receipt need the original frozen quote and request")
	}
	expectedInputs, err := json.Marshal(quote.request.receiptInputs())
	if err != nil || inputs != string(expectedInputs) {
		return missing("the receipt's compiled inputs disagree with the frozen request")
	}
	// Reading the quote recomputes its request digest. Its canonical inputs
	// must also match the independent delivery receipt, including provenance.
	if !quote.matchesDeliveryScene(tx, sceneRevision) {
		return missing("the receipt's scene revision is unavailable")
	}
	format, err := tx.deliveryFormat(ref)
	if err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	facts, err := v.project.verifyProviderAudio(digest, format)
	if err != nil {
		return missing("the receipt needs the exact retained, decodable, nonsilent audio")
	}
	takeID := strings.TrimPrefix(ref, JobPrefix)
	take := Take{Ref: TakePrefix + takeID, Scene: quote.SceneRef(),
		Job: attempt.Job, Format: facts.Format, ProbeResult: facts}
	if quote.request.audition != nil {
		take.Job = ref
	}
	receipt := RecordingReceipt{Provider: provider, RequestDigest: attempt.RequestDigest, AudioSHA256: digest}
	if attempt.Status == "ready" {
		if err := tx.verifyFinalizedDelivery(attempt, take, sceneRevision, receipt, inputs); err != nil {
			return missing("the ready job's retained take or receipt disagrees with the delivery")
		}
		return v.Identity, attempt, nil
	}
	if attempt.Take != "" {
		return missing("the unfinished job already points to a take")
	}
	if err := v.finalizeDeliveryTake(&take, quote, sceneRevision, receipt, ref); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if err := tx.updateRoleAudition(ref, "playable", take.Ref); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	// Finalization publishes the take, any first selection and ready status together.
	if _, err := tx.Exec(`UPDATE spend_submissions SET status = 'ready', take = ? WHERE ref = ?`, take.Ref, ref); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	if attempt.Provider == fal {
		if _, err := tx.Exec(`DELETE FROM spend_submission_failures WHERE ref = ?`, ref); err != nil {
			return Identity{}, SpendAttempt{}, err
		}
		attempt.FailureCode, attempt.FailureReason, attempt.HTTPStatus = "", "", nil
	}
	if err := tx.retainRegenerationDelivery(attempt, take); err != nil {
		return Identity{}, SpendAttempt{}, err
	}
	attempt.Status, attempt.Take = "ready", take.Ref
	return v.Identity, attempt, nil
}

func (p *Project) verifyProviderAudio(digest, format string) (media.ProbeResult, error) {
	take := Take{Format: format}
	take.Digest = digest
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return media.ProbeResult{}, err
	}
	defer file.Close()
	facts, err := media.Inspect(file, take.originalName())
	if err != nil || facts.Format != take.Format || facts.Peak == 0 || facts.Digest != digest {
		return media.ProbeResult{}, ErrSubmissionAudio
	}
	return facts, nil
}

func (v *Inspection) finalizeDeliveryTake(take *Take, quote RecordingQuote, sceneRevision string, receipt RecordingReceipt, ref string) error {
	tx := v.tx
	// An intervening edit can change selection eligibility while the frozen
	// delivery remains usable as a historical take.
	selectTake := false
	if quote.request.audition == nil {
		var err error
		selectTake, err = v.matchesQuoteRequest(quote.sceneID, quote.request, quote.summary, CompileOptions{})
		if err != nil {
			return err
		}
	}
	if err := tx.insertTake(&v.Identity, take); err != nil {
		return err
	}
	if !tx.hasProviderRecordings {
		if _, err := tx.Exec(providerRecordingSchema); err != nil {
			return err
		}
	}
	takeID := strings.TrimPrefix(take.Ref, TakePrefix)
	if _, err := tx.Exec(`INSERT INTO provider_recording_takes (take_id, scene_revision, provider, job_ref)
		VALUES (?, ?, ?, ?)`, takeID, sceneRevision, receipt.Provider, ref); err != nil {
		return err
	}
	if _, err := tx.bindRecordingReceipt(*take, quote.request, receipt, quote.request); err != nil {
		return err
	}
	if selectTake {
		return tx.selectFirstRecording(quote.sceneID, take.Job, takeID)
	}
	return nil
}

func (tx *catalogTx) verifyFinalizedDelivery(attempt SpendAttempt, take Take, sceneRevision string, receipt RecordingReceipt, inputs string) error {
	if attempt.Take != take.Ref || !tx.hasProviderRecordings || !tx.hasRecordingReceipts {
		return ErrSubmissionRecovery
	}
	var valid bool
	err := tx.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM recording_takes t JOIN provider_recording_takes p ON p.take_id = t.id
		JOIN recording_receipts r ON r.take_id = t.id
		WHERE t.id = ? AND t.scene_id IS NULLIF(?, '') AND t.job = ? AND t.format = ? AND t.digest = ?
		AND p.scene_revision = ? AND p.provider = ? AND p.job_ref = ?
		AND r.request_digest = ? AND r.provider = ? AND r.audio_sha256 = ? AND r.inputs = ?)`,
		strings.TrimPrefix(take.Ref, TakePrefix), strings.TrimPrefix(take.Scene, ScenePrefix), take.Job, take.Format, take.Digest,
		sceneRevision, receipt.Provider, attempt.Ref, receipt.RequestDigest, receipt.Provider, receipt.AudioSHA256, inputs).Scan(&valid)
	if err == nil && !valid {
		return ErrSubmissionRecovery
	}
	return err
}

func (p *Project) resumeRecordingRecovery(tx *catalogTx, state *Production) error {
	if !tx.hasSpendSubmissions {
		return nil
	}
	for i := range state.Scenes {
		scene := &state.Scenes[i]
		if scene.MissingJob == "" {
			continue
		}
		view := Inspection{Identity: state.Identity, project: p, tx: tx}
		attempt, err := view.pendingProviderRecording(strings.TrimPrefix(scene.Ref, ScenePrefix), scene.MissingJob)
		if err != nil {
			return err
		}
		if attempt.Status == "queued" {
			scene.QueuedJob = attempt.Ref
		} else {
			scene.RecoveryJob = attempt.Ref
		}
	}
	return nil
}

func (v *Inspection) pendingProviderRecording(sceneID, job string) (SpendAttempt, error) {
	const pending = ` WHERE a.project_id = ? AND s.status = 'reserved'`
	var exists bool
	if err := v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_submissions s JOIN spend_attempts a ON a.ref = s.ref`+
		pending+`)`, v.Project).Scan(&exists); err != nil || !exists {
		return SpendAttempt{}, err
	}
	requests, err := v.CompileScene(sceneID, CompileOptions{})
	if isQuoteInputBlocker(err) {
		return SpendAttempt{}, nil
	}
	if err != nil {
		return SpendAttempt{}, err
	}
	for _, request := range requests {
		if request.Job != job {
			continue
		}
		attempts, err := v.tx.readSpendAttempts(
			` AND s.status = 'reserved' AND s.provider = ? AND s.request_digest = ? AND EXISTS (
				SELECT 1 FROM recording_quotes q JOIN current_scenes c ON c.id = q.scene_id
				WHERE q.id = a.quote_id AND q.project_id = a.project_id AND NOT c.retired)`,
			[]any{request.Via, request.RequestDigest})
		if err != nil {
			return SpendAttempt{}, err
		}
		for _, attempt := range attempts {
			if blocks, err := v.blocksNewSubmission(attempt); blocks || err != nil {
				return attempt, err
			}
		}
		break
	}
	return SpendAttempt{}, nil
}
