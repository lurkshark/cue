package project

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	ListeningPurpose  = "listening"
	GenerationPurpose = "generation"
)

func (p *Project) AttachAuditionReference(id, source, purpose string, permit bool) (Identity, ImpactSummary, error) {
	if purpose == GenerationPurpose && !permit {
		return Identity{}, ImpactSummary{}, generationPermissionRequired(id, source)
	}
	tx, identity, err := p.beginVoiceSampleWrite(id)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	defer tx.close()

	var take Take
	if strings.HasPrefix(source, JobPrefix) {
		take, err = tx.auditionTake(source)
	} else {
		take, err = tx.requireTake(source)
	}
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if err := tx.verifyAuditionReceipt(take); err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if purpose == GenerationPurpose {
		stage, ref, err := p.stageAuditionGeneration(take, tx.ctx.Err)
		if err != nil {
			return Identity{}, ImpactSummary{}, err
		}
		defer p.metadata.Remove(stage)
		return p.commitGenerationReference(tx, identity, id, stage, ref)
	}
	if err := tx.ensureVoiceSamples(); err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	exists, err := tx.hasListeningSample(id, take.Digest)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if !exists {
		if err := tx.recordRevision(&identity, nil); err != nil {
			return Identity{}, ImpactSummary{}, err
		}
	}
	var published []string
	if err := p.writeAuditionListening(tx, id, identity.Revision, take, &published); err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		for _, name := range published {
			p.metadata.Remove(name)
		}
		return Identity{}, ImpactSummary{}, err
	}
	return identity, EmptyImpact(), nil
}

func generationPermissionRequired(voice, source string) error {
	return sceneProblem(ErrGenerationPermission, voice, "explicit permission is required to attach "+source+" for generation")
}

func checkReferenceDuration(take string, frames, rate int64) error {
	if rate <= 0 || frames < 2*rate || frames > 30*rate {
		return sceneProblem(ErrReferenceDuration, take, "choose a whole audition between 2 and 30 seconds")
	}
	return nil
}

func (p *Project) stageAuditionGeneration(take Take, check func() error) (string, GenerationReference, error) {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return "", GenerationReference{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	defer file.Close()
	// ReadWindowFrom measures and hashes the entire input while retaining at
	// most the PCM that could qualify as a generation reference.
	window, err := media.ReadWindowFromChecked(file, take.Ref, func(rate int64) (int64, int64) {
		return 0, min(take.Frames, 30*rate)
	}, check)
	if limitErr := check(); limitErr != nil {
		return "", GenerationReference{}, limitErr
	}
	if err != nil || window.Digest != take.Digest || window.Frames != take.Frames || window.SampleRate != take.SampleRate {
		return "", GenerationReference{}, sceneProblem(ErrReviewSource, take.Ref, "restore the intact, decodable original audition")
	}
	if err := checkReferenceDuration(take.Ref, window.Frames, window.SampleRate); err != nil {
		return "", GenerationReference{}, err
	}
	return p.stageGenerationWAV(window, GenerationReference{
		SourcePath: take.SourcePath, SourceTake: take.Ref, SourceJob: take.Job,
	})
}

func (p *Project) writeAuditionListening(tx *catalogTx, voice, revision string, take Take, published *[]string) error {
	input, err := p.OpenTakeOriginal(take)
	if err != nil {
		return sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	defer input.Close()
	stage := "voice-listening-stage-" + rand.Text()
	if err := p.stageMedia(stage, func(file *os.File) error {
		digest, err := media.DigestChecked(io.TeeReader(input, file), tx.ctx.Err)
		if err == nil && digest != take.Digest {
			return sceneProblem(ErrReviewSource, take.Ref, "restore the intact original audition")
		}
		return err
	}); err != nil {
		return fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	defer p.metadata.Remove(stage)
	sample := ListeningSample{SourcePath: take.SourcePath, SourceDigest: take.Digest, format: take.Format}
	if err := tx.insertListeningSample(voice, revision, sample); err != nil {
		return err
	}
	created, err := p.linkMedia(stage, sample.filename(), sample.SourceDigest)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	if created {
		*published = append(*published, sample.filename())
	}
	return nil
}

type stagedVoiceReference struct {
	voice, purpose string
	take           Take
	changed        bool
}

func (w *WorkingCopy) HasReferenceAssignments() bool { return len(w.edits.references) != 0 }

func (w *WorkingCopy) referenceChanges() bool {
	return slices.ContainsFunc(w.edits.references, func(ref stagedVoiceReference) bool { return ref.changed })
}

func (w *WorkingCopy) SetReference(voice string, take Take, purpose string, options CompileOptions) error {
	if purpose != ListeningPurpose && purpose != GenerationPurpose {
		return sceneProblem(ErrReferencePurpose, voice, "choose generation or listening")
	}
	if _, err := w.Voice(voice); err != nil {
		return err
	}
	if err := w.tx.verifyAuditionReceipt(take); err != nil {
		return err
	}
	status, err := w.project.inspectOriginal(take, options)
	if err != nil {
		return err
	}
	if status != RecordingUsable {
		return sceneProblem(ErrReviewSource, take.Ref, "restore the intact, decodable original audition")
	}
	var unchanged bool
	if purpose == GenerationPurpose {
		if err := checkReferenceDuration(take.Ref, take.Frames, take.SampleRate); err != nil {
			return err
		}
		current, err := w.tx.activeGenerationReference(voice)
		if err != nil {
			return err
		}
		unchanged = current != nil && current.Permitted && current.SourceTake == take.Ref && current.SourceDigest == take.Digest
	} else {
		unchanged, err = w.tx.hasListeningSample(voice, take.Digest)
		if err != nil {
			return err
		}
	}
	pending := stagedVoiceReference{voice: voice, purpose: purpose, take: take, changed: !unchanged}
	for i, previous := range w.edits.references {
		if previous.voice == voice && previous.purpose == purpose &&
			(purpose == GenerationPurpose || previous.take.Digest == take.Digest) {
			w.edits.references[i] = pending
			return nil
		}
	}
	w.edits.references = append(w.edits.references, pending)
	return nil
}

func (c RunCommit) writeReferences(tx *catalogTx, published *[]string) error {
	if !c.work.HasReferenceAssignments() {
		return nil
	}
	if err := tx.ensureVoiceSamples(); err != nil {
		return err
	}
	p := c.work.project
	for _, pending := range c.work.edits.references {
		take, err := tx.requireTake(pending.take.Ref)
		if err != nil {
			return err
		}
		// The catalog decodes optional trim counts into fresh pointers on each read.
		if !reflect.DeepEqual(take, pending.take) {
			return sceneProblem(ErrReviewSource, take.Ref, "the retained audition changed. Restage the reference")
		}
		if err := tx.verifyAuditionReceipt(take); err != nil {
			return err
		}
		if pending.purpose == ListeningPurpose {
			if err := p.writeAuditionListening(tx, pending.voice, c.identity.Revision, take, published); err != nil {
				return err
			}
			continue
		}
		if err := p.writeAuditionGeneration(tx, pending.voice, c.identity.Revision, take, pending.changed, published); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) writeAuditionGeneration(tx *catalogTx, voice, revision string, take Take, changed bool, published *[]string) error {
	stage, ref, err := p.stageAuditionGeneration(take, tx.ctx.Err)
	if err != nil {
		return err
	}
	defer p.metadata.Remove(stage)
	if changed {
		if err := tx.insertGenerationEvent(voice, revision, ref, ""); err != nil {
			return err
		}
	} else {
		current, err := tx.activeGenerationReference(voice)
		if err != nil {
			return err
		}
		if current == nil || *current != ref {
			return errors.New("the active generation reference differs from its retained audition")
		}
	}
	created, err := p.linkMedia(stage, ref.filename(), ref.Digest)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
	}
	if created {
		*published = append(*published, ref.filename())
	}
	return nil
}
