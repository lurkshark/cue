package project

import (
	"crypto/rand"
	"errors"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type stagedSound struct {
	Sound
	audio media.Audio
}

func (v *Inspection) Sound(id string) (Sound, error) {
	ref, err := soundRef(id)
	if err != nil {
		return Sound{}, err
	}
	if v.edits != nil {
		if s, ok := v.edits.sounds[ref]; ok {
			return s.Sound, nil
		}
	}
	return v.tx.requireSound(ref)
}

func (v *Inspection) StagedSoundAudio(ref string) (media.Audio, bool) {
	if v.edits == nil {
		return media.Audio{}, false
	}
	s, ok := v.edits.sounds[ref]
	return s.audio, ok
}

func (v *Inspection) ReadSoundAudio(s Sound, check func() error) (media.Audio, error) {
	file, err := v.project.openSoundWAV(s)
	if err != nil {
		return media.Audio{}, err
	}
	defer file.Close()
	facts := s.Probe()
	audio, err := media.ReadWorkingAudio(file, s.Ref, facts, check)
	if err != nil {
		return media.Audio{}, sceneProblem(errors.Join(ErrReviewSource, err), s.Ref, "restore the retained sound WAV")
	}
	return audio.WithStoredIdentity(s.Ref, SoundStage, facts), nil
}

func (w *WorkingCopy) AddSound(id string, audio media.Audio, check func() error) (Sound, error) {
	ref, err := soundRef(id)
	if err != nil {
		return Sound{}, err
	}
	if _, ok := w.edits.sounds[ref]; ok {
		return Sound{}, soundConflict(ref)
	}
	if err := w.tx.requireNewSound(ref); err != nil {
		return Sound{}, err
	}
	if audio.Frames() == 0 {
		return Sound{}, sceneProblem(ErrSoundRange, ref, "supply audio with at least one frame")
	}
	facts, err := audio.Probe(check)
	if err != nil {
		return Sound{}, err
	}
	if facts.Peak == 0 {
		return Sound{}, sceneProblem(media.ErrSilentAudio, ref, "supply audio containing a signal")
	}
	meta := audio.Metadata()
	s := Sound{
		Ref: ref, Digest: facts.Digest, Frames: facts.Frames,
		SourceDigest: meta.Digest, SourceSampleRate: media.StereoRate,
		SourceStartFrame: meta.TimeMap.StartFrame, SourceEndFrame: meta.TimeMap.EndFrame,
	}
	s.setFormat()
	w.edits.sounds[ref] = stagedSound{s, audio.WithStoredIdentity(ref, SoundStage, facts)}
	w.edits.newSounds = append(w.edits.newSounds, ref)
	return s, nil
}

func (w *WorkingCopy) HasSoundChanges() bool { return len(w.edits.newSounds) != 0 }

func (w *WorkingCopy) writeSounds(tx *catalogTx, published *[]string) error {
	p := w.project
	for _, ref := range w.edits.newSounds {
		s := w.edits.sounds[ref]
		if err := tx.requireNewSound(ref); err != nil {
			return err
		}
		stage := "sound-stage-" + rand.Text()
		if err := p.stageMedia(stage, func(file *os.File) error { return s.audio.WriteWAV(file) }); err != nil {
			return err
		}
		created, err := p.publishSound(tx, stage, s.Sound)
		p.metadata.Remove(stage)
		if err != nil {
			return err
		}
		if created {
			*published = append(*published, s.wavName())
		}
	}
	return nil
}
