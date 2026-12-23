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

type GenerationReference struct {
	SourcePath   string `json:"source_path"`
	SourceDigest string `json:"source_digest"`
	Digest       string `json:"digest"`
	DurationMS   int64  `json:"duration_ms"`
}

func (r GenerationReference) filename() string { return "voice-generation-" + r.Digest + ".wav" }

type GenerationWithdrawal struct {
	Revision  string              `json:"revision"`
	Reason    string              `json:"reason"`
	Reference GenerationReference `json:"reference"`
}

type ReferenceSummary struct {
	Slot   string `json:"slot"`
	Voice  string `json:"voice"`
	Digest string `json:"digest"`
}

type CompiledReference struct {
	ReferenceSummary
	Data []byte `json:"data,omitempty"`
}

func (v *Inspection) compileReference(voice, slot string, options CompileOptions) (CompiledReference, error) {
	binding, err := v.tx.activeGenerationReference(voice)
	if err != nil {
		return CompiledReference{}, err
	}
	if binding == nil {
		return CompiledReference{}, sceneProblem(ErrGenerationReferenceRequired, voice, "the voice needs an explicitly permitted generation reference")
	}
	if !validMediaDigest(binding.Digest) {
		return CompiledReference{}, sceneProblem(ErrInvalidGenerationReference, voice, "the active binding has an invalid WAV digest")
	}
	file, err := v.project.openStoredMedia(binding.filename())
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
	return CompiledReference{ReferenceSummary{Slot: slot, Voice: voice, Digest: info.Digest}, data.Bytes()}, nil
}

func (p *Project) PermitGenerationReference(id, path string) (Identity, error) {
	sourcePath, err := absoluteAudioPath(path)
	if err != nil {
		return Identity{}, &AudioInputError{err}
	}
	take, err := media.ReadWholeTake(sourcePath)
	if err != nil {
		return Identity{}, &AudioInputError{err}
	}
	stage := "voice-generation-stage-" + rand.Text()
	digest := sha256.New()
	if err := p.stageMedia(stage, func(file *os.File) error {
		return take.WriteStereoTake(io.MultiWriter(file, digest))
	}); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	defer p.metadata.Remove(stage)
	reference := GenerationReference{
		SourcePath: sourcePath, SourceDigest: take.Digest,
		Digest: fmt.Sprintf("%x", digest.Sum(nil)), DurationMS: take.DurationMS,
	}

	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, err
	}
	defer tx.close()
	if err := tx.ensureVoiceSamples(); err != nil {
		return Identity{}, err
	}
	current, err := tx.activeGenerationReference(id)
	if err != nil {
		return Identity{}, err
	}
	if current == nil || *current != reference {
		if err := tx.recordGenerationEvent(&identity, id, reference, ""); err != nil {
			return Identity{}, err
		}
	}
	if err := p.publishMedia(stage, reference.filename(), reference.Digest); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	return identity, tx.Commit()
}

func (p *Project) WithdrawGenerationReference(id, base, reason string) (Identity, error) {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, ErrReferenceReason
	}
	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, err
	}
	defer tx.close()
	if base != identity.Revision {
		return Identity{}, fmt.Errorf("%w %s", ErrStaleReference, identity.Revision)
	}
	reference, err := tx.activeGenerationReference(id)
	if err != nil {
		return Identity{}, err
	}
	if reference == nil {
		return Identity{}, ErrNoGenerationBinding
	}
	if err := tx.recordGenerationEvent(&identity, id, *reference, reason); err != nil {
		return Identity{}, err
	}
	return identity, tx.Commit()
}

func (c *catalogTx) recordGenerationEvent(identity *Identity, id string, ref GenerationReference, reason string) error {
	if err := c.recordRevision(identity, nil); err != nil {
		return err
	}
	_, err := c.Exec(`INSERT INTO voice_generation_events
		(voice_id, revision, source_path, source_digest, digest, duration_ms, withdrawal_reason) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, identity.Revision, []byte(ref.SourcePath), ref.SourceDigest, ref.Digest, ref.DurationMS, reason)
	return err
}

func (c *catalogTx) activeGenerationReference(id string) (*GenerationReference, error) {
	if !c.hasVoiceSamples {
		return nil, nil
	}
	var ref GenerationReference
	var path []byte
	var reason string
	// A withdrawal is the latest event until the producer explicitly grants permission again.
	err := c.QueryRow(`SELECT source_path, source_digest, digest, duration_ms, withdrawal_reason
		FROM voice_generation_events WHERE voice_id = ? ORDER BY position DESC LIMIT 1`, id).
		Scan(&path, &ref.SourceDigest, &ref.Digest, &ref.DurationMS, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || reason != "" {
		return nil, err
	}
	ref.SourcePath = string(path)
	return &ref, nil
}

func (c *catalogTx) generationWithdrawals(id string) ([]GenerationWithdrawal, error) {
	history := []GenerationWithdrawal{}
	if !c.hasVoiceSamples {
		return history, nil
	}
	rows, err := c.Query(`SELECT revision, withdrawal_reason, source_path, source_digest, digest, duration_ms
		FROM voice_generation_events WHERE voice_id = ? AND withdrawal_reason <> '' ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var event GenerationWithdrawal
		var path []byte
		ref := &event.Reference
		if err := rows.Scan(&event.Revision, &event.Reason, &path, &ref.SourceDigest, &ref.Digest, &ref.DurationMS); err != nil {
			return nil, err
		}
		ref.SourcePath = string(path)
		history = append(history, event)
	}
	return history, rows.Err()
}
