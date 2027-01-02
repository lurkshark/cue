package project

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrStaleReference              = errors.New("reference base does not match the current project revision")
	ErrReferenceReason             = errors.New("withdrawing generation permission requires a nonblank UTF-8 reason")
	ErrNoGenerationBinding         = errors.New("this voice has no active generation reference")
	ErrGenerationReferenceRequired = errors.New("generation reference required")
	ErrInvalidGenerationReference  = errors.New("invalid generation reference")
)

// Copied events carry their source project. A local renewal carries the prior
// recording revision so approval can follow the recording across permissions.
const generationScopeSchema = `
CREATE TABLE IF NOT EXISTS voice_generation_scope (
	event INTEGER PRIMARY KEY REFERENCES voice_generation_events(position),
	origin_project TEXT NOT NULL DEFAULT '',
	reference_revision TEXT REFERENCES content_revisions(revision)
) STRICT;`

type GenerationReference struct {
	SourcePath   string `json:"source_path"`
	SourceDigest string `json:"source_digest"`
	Digest       string `json:"digest"`
	DurationMS   int64  `json:"duration_ms"`
	SourceTake   string `json:"source_take,omitempty"`
	SourceJob    string `json:"source_job,omitempty"`
	SourceFormat string `json:"source_format,omitempty"`
	Permitted    bool   `json:"permitted"`
}

func (r GenerationReference) filename() string { return "voice-generation-" + r.Digest + ".wav" }

type GenerationWithdrawal struct {
	Revision  string              `json:"revision"`
	Reason    string              `json:"reason"`
	Reference GenerationReference `json:"reference"`
}

// A generation change supplies one proposed binding in the same catalog
// snapshot used to compute its editorial and request impact.
type generationChange struct {
	voice, revision, filename string
	reference                 *GenerationReference
	requestChanged            bool
}

func (c *catalogTx) generationBinding(voice string, change *generationChange) (*GenerationReference, string, error) {
	if change != nil && change.voice == voice {
		return change.reference, change.filename, nil
	}
	ref, err := c.activeGenerationReference(voice)
	if ref == nil || err != nil {
		return ref, "", err
	}
	return ref, ref.filename(), nil
}

func (v *Inspection) VoiceGenerationDigest(voice string) (string, error) {
	ref, _, err := v.tx.generationBinding(voice, v.generation)
	if err != nil || ref == nil {
		return "", err
	}
	return ref.Digest, nil
}

type ReferenceSummary struct {
	Slot   string `json:"slot"`
	Voice  string `json:"voice"`
	Digest string `json:"digest"`
}

type CompiledReference struct {
	ReferenceSummary
	Data   []byte `json:"data,omitempty"`
	frames int64
}

func (v *Inspection) compileReference(voice, slot string, options CompileOptions) (CompiledReference, error) {
	return v.referenceForRequest(voice, slot, options, false)
}

func (v *Inspection) referenceForRequest(voice, slot string, options CompileOptions, matchExisting bool) (CompiledReference, error) {
	binding, filename, err := v.tx.generationBinding(voice, v.generation)
	if err != nil {
		return CompiledReference{}, err
	}
	if binding == nil {
		return CompiledReference{}, sceneProblem(ErrGenerationReferenceRequired, voice, "the voice needs an explicitly permitted generation reference")
	}
	summary := ReferenceSummary{Slot: slot, Voice: voice, Digest: binding.Digest}
	if !binding.Permitted {
		var ref CompiledReference
		if matchExisting {
			// A copy can match the retained digest without loading an attachment.
			ref = CompiledReference{ReferenceSummary: summary, frames: binding.DurationMS * media.StereoRate / 1000}
		}
		return ref, copiedGenerationPermissionRequired(voice)
	}
	if !validMediaDigest(binding.Digest) {
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "the active binding has an invalid WAV digest")
	}
	if binding.SourceFormat != "" {
		original := voiceSampleAsset(voice, binding.SourceDigest, binding.SourceFormat)
		if err := original.verify(v.project); err != nil {
			return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "restore the exact original generation recording")
		}
	}
	key := filename + ":" + binding.Digest
	if !options.IncludeAudio && options.references[key] {
		observeGenerationAssets(options, voice, *binding)
		return CompiledReference{ReferenceSummary: summary, frames: binding.DurationMS * media.StereoRate / 1000}, nil
	}
	file, err := v.project.openStoredMedia(filename)
	if err != nil {
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, err.Error())
	}
	defer file.Close()

	var data bytes.Buffer
	var input io.Reader = file
	if options.IncludeAudio {
		input = io.TeeReader(file, &data)
	}
	info, err := media.InspectChecked(input, binding.filename(), options.Check)
	if err != nil {
		if options.Check != nil {
			if limitErr := options.Check(); limitErr != nil {
				return CompiledReference{}, limitErr
			}
		}
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, err.Error())
	}
	if options.DebitFrames != nil {
		if err := options.DebitFrames(info.Frames); err != nil {
			return CompiledReference{}, err
		}
	}
	switch {
	case info.Digest != binding.Digest:
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "the retained WAV does not match the permitted digest")
	case info.Format != "wav" || info.SampleRate != media.StereoRate || info.Channels != 2:
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "the retained reference must be a 48 kHz stereo PCM16 WAV")
	case info.Peak == 0:
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "the retained WAV has no nonzero samples")
	}
	observeGenerationAssets(options, voice, *binding)
	if options.IncludeAudio {
		return CompiledReference{ReferenceSummary: summary, Data: data.Bytes(), frames: info.Frames}, nil
	}
	if options.references != nil {
		options.references[key] = true
	}
	return CompiledReference{ReferenceSummary: summary, frames: info.Frames}, nil
}

func copiedGenerationPermissionRequired(voice string) error {
	return sceneProblem(ErrGenerationPermission, VoicePrefix+voice,
		"set the retained recording again and apply with --permit-generation "+voice+" to permit it in this project")
}

func observeGenerationAssets(options CompileOptions, voice string, binding GenerationReference) {
	if options.observeAudio == nil {
		return
	}
	options.observeAudio(generationAsset(voice, binding))
	if binding.SourceFormat != "" {
		options.observeAudio(voiceSampleAsset(voice, binding.SourceDigest, binding.SourceFormat))
	}
}

func (p *Project) PermitGenerationReference(id, path string) (Identity, ImpactSummary, error) {
	sourcePath, err := absoluteAudioPath(path)
	if err != nil {
		return Identity{}, ImpactSummary{}, &AudioInputError{err}
	}
	take, err := media.ReadWholeTake(sourcePath)
	if err != nil {
		return Identity{}, ImpactSummary{}, &AudioInputError{err}
	}
	stage, reference, err := p.stageGenerationWAV(take, GenerationReference{SourcePath: sourcePath})
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	defer p.metadata.Remove(stage)
	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	defer tx.close()
	return p.commitGenerationReference(tx, identity, id, stage, reference)
}

func (p *Project) stageGenerationWAV(take media.Window, reference GenerationReference) (string, GenerationReference, error) {
	stage := "voice-generation-stage-" + rand.Text()
	digest := sha256.New()
	if err := p.stageMedia(stage, func(file *os.File) error {
		return take.WriteStereoTake(io.MultiWriter(file, digest))
	}); err != nil {
		return "", GenerationReference{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	reference.SourceDigest, reference.DurationMS = take.Digest, take.DurationMS
	reference.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	reference.Permitted = true
	return stage, reference, nil
}

func (p *Project) commitGenerationReference(tx *catalogTx, identity Identity, id, stage string, reference GenerationReference) (Identity, ImpactSummary, error) {
	if err := tx.ensureVoiceSamples(); err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	current, err := tx.activeGenerationReference(id)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	impact := EmptyImpact()
	if current == nil || *current != reference {
		change := generationChange{
			voice: id, revision: newContentRevision(), filename: stage, reference: &reference,
			requestChanged: current == nil || current.Digest != reference.Digest,
		}
		impact, err = p.generationImpact(tx, change)
		if err != nil {
			return Identity{}, ImpactSummary{}, err
		}
		identity.Revision = change.revision
		if err := tx.recordGenerationEvent(identity, id, reference, ""); err != nil {
			return Identity{}, ImpactSummary{}, err
		}
	}
	created, err := p.linkMedia(stage, reference.filename(), reference.Digest)
	if err != nil {
		return Identity{}, ImpactSummary{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	if err := tx.Commit(); err != nil {
		if created {
			p.metadata.Remove(reference.filename())
		}
		return Identity{}, ImpactSummary{}, err
	}
	return identity, impact, nil
}

func (p *Project) WithdrawGenerationReference(id, base, reason string) (Identity, ImpactSummary, error) {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, ImpactSummary{}, ErrReferenceReason
	}
	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	defer tx.close()
	if base != identity.Revision {
		return Identity{}, ImpactSummary{}, fmt.Errorf("%w %s", ErrStaleReference, identity.Revision)
	}
	reference, err := tx.activeGenerationReference(id)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if reference == nil {
		return Identity{}, ImpactSummary{}, ErrNoGenerationBinding
	}
	change := generationChange{voice: id, revision: newContentRevision(), requestChanged: true}
	impact, err := p.generationImpact(tx, change)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	identity.Revision = change.revision
	if err := tx.recordGenerationEvent(identity, id, *reference, reason); err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	return identity, impact, tx.Commit()
}

func (p *Project) generationImpact(tx *catalogTx, change generationChange) (ImpactSummary, error) {
	proposal := impactProposal{fields: []string{"generation_reference"}, generation: &change}
	ids, err := proposal.sceneIDs(tx)
	if err != nil {
		return ImpactSummary{}, err
	}
	return p.compareImpact(tx, proposal, ids)
}

func (c *catalogTx) recordGenerationEvent(identity Identity, id string, ref GenerationReference, reason string) error {
	if err := c.insertRevision(identity.Revision, nil); err != nil {
		return err
	}
	return c.insertGenerationEvent(id, identity.Revision, ref, reason)
}

func (c *catalogTx) insertGenerationEvent(id, revision string, ref GenerationReference, reason string) error {
	if err := c.ensureVoiceSamples(); err != nil {
		return err
	}
	_, err := c.Exec(`INSERT INTO voice_generation_events
		(voice_id, revision, source_path, source_digest, digest, duration_ms, withdrawal_reason, source_take, source_job)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, revision, []byte(ref.SourcePath), ref.SourceDigest, ref.Digest, ref.DurationMS, reason, ref.SourceTake, ref.SourceJob)
	return err
}

func (c *catalogTx) activeGenerationReference(id string) (*GenerationReference, error) {
	ref, _, err := c.generationReference(id)
	return ref, err
}

func (c *catalogTx) activeGenerationPermission(id string) (*GenerationReference, string, error) {
	ref, revision, err := c.generationReference(id)
	if ref != nil && !ref.Permitted {
		return nil, "", nil
	}
	return ref, revision, err
}

func (c *catalogTx) generationReference(id string) (*GenerationReference, string, error) {
	if c == nil || !c.hasVoiceSamples {
		return nil, "", nil
	}
	var ref GenerationReference
	var path []byte
	var revision, reason string
	var position int64
	// A withdrawal is the latest event until the producer explicitly grants permission again.
	err := c.QueryRow(`SELECT position, revision, source_path, source_digest, digest, duration_ms, withdrawal_reason, source_take, source_job
		FROM voice_generation_events WHERE voice_id = ? ORDER BY position DESC LIMIT 1`, id).
		Scan(&position, &revision, &path, &ref.SourceDigest, &ref.Digest, &ref.DurationMS, &reason, &ref.SourceTake, &ref.SourceJob)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil || reason != "" {
		return nil, "", err
	}
	ref.SourcePath = string(path)
	if exists, err := c.hasTable("voice_generation_details"); err != nil {
		return nil, "", err
	} else if exists {
		err = c.QueryRow(`SELECT source_format FROM voice_generation_details WHERE event = ?`, position).Scan(&ref.SourceFormat)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, "", err
		}
	}
	ref.Permitted = true
	if exists, err := c.hasTable("voice_generation_scope"); err != nil {
		return nil, "", err
	} else if exists {
		err = c.QueryRow(`SELECT NOT EXISTS (
			SELECT 1 FROM voice_generation_scope WHERE event = ? AND origin_project <> ''
		)`, position).
			Scan(&ref.Permitted)
		if err != nil {
			return nil, "", err
		}
	}
	return &ref, revision, nil
}

func (c *catalogTx) generationWithdrawals(id string) ([]GenerationWithdrawal, error) {
	history := []GenerationWithdrawal{}
	if !c.hasVoiceSamples {
		return history, nil
	}
	rows, err := c.Query(`SELECT revision, withdrawal_reason, source_path, source_digest, digest, duration_ms, source_take, source_job
		FROM voice_generation_events WHERE voice_id = ? AND withdrawal_reason <> '' ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var event GenerationWithdrawal
		var path []byte
		ref := &event.Reference
		if err := rows.Scan(&event.Revision, &event.Reason, &path, &ref.SourceDigest, &ref.Digest, &ref.DurationMS, &ref.SourceTake, &ref.SourceJob); err != nil {
			return nil, err
		}
		ref.SourcePath = string(path)
		history = append(history, event)
	}
	return history, rows.Err()
}
