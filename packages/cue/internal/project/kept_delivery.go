package project

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/store"
)

const keptDeliveryReceipt = "response.json"

// Committing this row with the catalog receipt consumes the kept response,
// even if the process stops before it can remove the files.
const recordedDeliverySchema = `CREATE TABLE IF NOT EXISTS spend_recorded_deliveries (
	ref TEXT PRIMARY KEY REFERENCES spend_submissions(ref)
) STRICT;`

type keptDelivery struct {
	Project       string
	Ref           string
	Quote         string
	Grant         string
	Request       RequestSummary
	Scene         string
	SceneRevision string
	Digest        string
	Format        string `json:",omitempty"`
	GenerationID  *string
	RequestID     string `json:",omitempty"`
}

func keptDeliveryDir(ref string) string {
	id, ok := strings.CutPrefix(ref, JobPrefix)
	if !ok || !catalogID.MatchString(id) {
		return ""
	}
	return "kept-delivery-" + id
}

func keptDeliveryAudioName(receipt []byte, format string) string {
	return fmt.Sprintf("%x.%s", sha256.Sum256(receipt), format)
}

func keptResponseDir(attempt SpendAttempt) string {
	name := keptDeliveryDir(attempt.Ref)
	if name != "" && attempt.Provider == fal && attempt.RequestID != "" {
		return "fal-result-" + name
	}
	return name
}

func (p *Project) hasKeptDelivery(attempt SpendAttempt) (bool, error) {
	name := keptResponseDir(attempt)
	if name == "" {
		return false, nil
	}
	_, err := p.metadata.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (p *Project) keepProviderResponse(sub ProviderSubmission, data []byte, digest, format string, generationID *string) error {
	name := keptResponseDir(sub.SpendAttempt)
	if data == nil {
		name = keptDeliveryDir(sub.Ref)
	}
	if name == "" {
		return ErrSubmissionDelivery
	}
	storedFormat := format
	if storedFormat == "mp3" {
		storedFormat = "" // Keep the existing MP3 receipt format.
	}
	receipt, err := json.Marshal(keptDelivery{
		Project: p.initial.Project, Ref: sub.Ref, Quote: sub.Quote, Grant: sub.Grant,
		Request: sub.RequestSummary, Scene: sub.quote.sceneID, SceneRevision: sub.sceneRevision,
		Digest: digest, Format: storedFormat, GenerationID: generationID, RequestID: sub.RequestID,
	})
	if err != nil {
		return err
	}
	stage := "recording-stage-" + rand.Text()
	if err := p.metadata.Mkdir(stage, 0o700); err != nil {
		return err
	}
	defer p.metadata.RemoveAll(stage)
	root, err := store.OpenDirectory(p.metadata, stage)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := store.Stage(root, keptDeliveryReceipt, func(file *os.File) error {
		_, err := file.Write(receipt)
		return err
	}); err != nil {
		return err
	}
	if data != nil {
		if err := store.Stage(root, keptDeliveryAudioName(receipt, format), func(file *os.File) error {
			if err := file.Chmod(0o600); err != nil {
				return err
			}
			_, err := file.Write(data)
			return err
		}); err != nil {
			return err
		}
	} else if err := store.Stage(root, keptDeliveryAudioName(receipt, "ack"), func(*os.File) error { return nil }); err != nil {
		return err
	}
	return store.PublishDirectory(p.metadata, stage, name)
}

func readKeptResponse(root *os.Root, projectID string, attempt SpendAttempt) (keptDelivery, []byte, error) {
	invalid := sceneProblem(ErrSubmissionRecovery, attempt.Ref, "the kept response must match the original project, job and request")
	receipt, err := store.OpenFile(root, keptDeliveryReceipt)
	if err != nil {
		return keptDelivery{}, nil, invalid
	}
	defer receipt.Close()
	body, err := io.ReadAll(receipt)
	var kept keptDelivery
	if err != nil || json.Unmarshal(body, &kept) != nil || kept.Project != projectID || kept.Ref != attempt.Ref ||
		kept.Quote != attempt.Quote || kept.Grant != attempt.Grant || kept.Request != attempt.RequestSummary {
		return keptDelivery{}, nil, invalid
	}
	return kept, body, nil
}

func (v *Inspection) recordKeptDelivery(attempt *SpendAttempt) (bool, string, error) {
	p, tx := v.project, v.tx
	if kept, err := p.hasKeptDelivery(*attempt); !kept || err != nil {
		return false, "", err
	}
	name := keptResponseDir(*attempt)
	var hasReceipt, hasRecordedTable bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_delivery_receipts WHERE ref = ?),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_recorded_deliveries')`, attempt.Ref).
		Scan(&hasReceipt, &hasRecordedTable); err != nil {
		return false, "", err
	}
	if hasRecordedTable {
		var recorded bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM spend_recorded_deliveries WHERE ref = ?)`, attempt.Ref).Scan(&recorded); err != nil {
			return false, "", err
		}
		if recorded {
			p.metadata.RemoveAll(name)
			return false, "", nil
		}
	}
	canRecord := attempt.Status == "reserved" || attempt.Status == "uncertain" || attempt.Provider == fal && attempt.Status == "queued"
	if hasReceipt || attempt.Take != "" || !canRecord {
		return false, "", nil
	}
	invalid := sceneProblem(ErrSubmissionRecovery, attempt.Ref, "the kept response needs its original bytes, job and generation ID")
	root, err := store.OpenDirectory(p.metadata, name)
	if err != nil {
		return false, "", invalid
	}
	defer root.Close()
	kept, body, err := readKeptResponse(root, v.Project, *attempt)
	if err != nil || kept.RequestID != attempt.RequestID || !validMediaDigest(kept.Digest) {
		return false, "", invalid
	}
	// If the catalog recorded the failure, it also recorded the observed ID.
	// With a locked catalog the kept response is the only source of that ID.
	if attempt.Provider == fal || attempt.FailureCode != "" || attempt.GenerationID != nil {
		if (kept.GenerationID == nil) != (attempt.GenerationID == nil) ||
			kept.GenerationID != nil && *kept.GenerationID != *attempt.GenerationID {
			return false, "", invalid
		}
	}
	quote, err := tx.recordingQuote(attempt.Quote, v.Project)
	if err != nil || quote.summary.Provider != attempt.Provider || quote.request.RequestSummary != kept.Request || quote.sceneID != kept.Scene {
		return false, "", invalid
	}
	if !quote.matchesDeliveryScene(tx, kept.SceneRevision) {
		return false, "", invalid
	}
	format := kept.Format
	if format == "" {
		format = "mp3"
	}
	if format != "mp3" && format != "wav" {
		return false, "", invalid
	}
	audio, err := store.OpenFile(root, keptDeliveryAudioName(body, format))
	if err != nil {
		return false, "", invalid
	}
	defer audio.Close()
	stage := "recording-stage-" + rand.Text()
	if err := p.stageMedia(stage, func(file *os.File) error {
		if err := file.Chmod(0o600); err != nil {
			return err
		}
		digest, err := media.Digest(io.TeeReader(audio, file))
		if err != nil {
			return err
		}
		if digest != kept.Digest {
			return invalid
		}
		return nil
	}); err != nil {
		return false, "", err
	}
	defer p.metadata.Remove(stage)
	if _, err := tx.Exec(`UPDATE spend_submissions SET generation_id = ? WHERE ref = ?`, kept.GenerationID, attempt.Ref); err != nil {
		return false, "", err
	}
	if err := tx.insertDeliveryReceipt(attempt.Ref, kept.SceneRevision, attempt.Provider, kept.Digest, format, kept.GenerationID, quote); err != nil {
		return false, "", err
	}
	if _, err := tx.Exec(recordedDeliverySchema); err != nil {
		return false, "", err
	}
	if _, err := tx.Exec(`INSERT INTO spend_recorded_deliveries (ref) VALUES (?)`, attempt.Ref); err != nil {
		return false, "", err
	}
	original := recordingMediaName(kept.Digest, format)
	created, err := p.linkMedia(stage, original, kept.Digest)
	if err != nil {
		restored, restoreErr := v.restoreOrderedOriginal(attempt.Ref, stage, original)
		if restoreErr != nil {
			return false, "", restoreErr
		}
		if !restored {
			return false, "", err
		}
	}
	attempt.GenerationID = kept.GenerationID
	if !created {
		original = ""
	}
	return true, original, nil
}

// A provider may return the same bytes for an explicitly ordered replacement.
// The existing content-addressed name may then be the damaged original.
func (v *Inspection) restoreOrderedOriginal(attempt, stage, original string) (bool, error) {
	exists, err := v.tx.hasTable("recording_order_parts")
	if err != nil || !exists {
		return false, err
	}
	var prior string
	err = v.tx.QueryRow(`SELECT s.take FROM recording_order_parts p JOIN spend_submissions s
		ON s.ref = json_extract(CAST(p.inputs AS TEXT), '$.Replaces') WHERE p.attempt_ref = ?`, attempt).Scan(&prior)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	take, err := v.tx.requireTake(prior)
	if err != nil || take.originalName() != original {
		return false, err
	}
	source, err := v.project.openStoredMedia(stage)
	if err != nil {
		return false, err
	}
	defer source.Close()
	err = store.Replace(v.project.metadata, original, func(file *os.File) error {
		_, err := io.Copy(file, source)
		return err
	})
	return err == nil, err
}
