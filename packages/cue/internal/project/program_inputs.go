package project

import (
	"maps"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type programMediaInput struct {
	ref, name, digest string
}

func (o programAudioOptions) trackInput(input programMediaInput) {
	if o.track != nil {
		o.track(input)
	}
}

func (v *Inspection) programSoundAudio(sound Sound, options programAudioOptions) (media.Audio, error) {
	if staged, ok := v.StagedSoundAudio(sound.Ref); ok {
		return staged, nil
	}
	options.trackInput(programMediaInput{sound.Ref, sound.wavName(), sound.Digest})
	read := func() (media.Audio, error) { return v.ReadSoundAudio(sound, options.check) }
	if options.load == nil {
		return read()
	}
	return options.load(sound.Ref, sound.Probe(), read)
}

func (v *Inspection) trackLayeredProgramInputs(id string, settings *layeredMixSettings, options programAudioOptions) error {
	for _, cue := range slices.Sorted(maps.Keys(settings.Manifest.Layers)) {
		layer := settings.Manifest.Layers[cue]
		take, err := v.tx.requireTake(layer.Take)
		if err != nil {
			return err
		}
		options.trackInput(programMediaInput{take.Ref, take.originalName(), take.Digest})
	}
	if v.edits != nil {
		if _, staged := v.edits.placementMixes[id]; staged {
			return nil
		}
	}
	mix, err := v.tx.placementMix("scene_id", id)
	if err != nil {
		return err
	}
	if mix != nil {
		options.trackInput(programMediaInput{mix.ref, placementMixWAV(mix.digest), mix.digest})
	}
	return nil
}

func (w *WorkingCopy) recheckProgramMedia(tx *catalogTx) error {
	if w.edits.programRepair == nil {
		return nil
	}
	for _, input := range w.edits.programRepair.inputs {
		file, err := w.project.openStoredMedia(input.name)
		if err != nil {
			return sceneProblem(ErrReviewSource, input.ref, err.Error())
		}
		actual, err := func() (string, error) {
			defer file.Close()
			return media.DigestChecked(file, tx.ctx.Err)
		}()
		if err != nil {
			return err
		}
		if actual != input.digest {
			return sceneProblem(ErrReviewSource, input.ref, "restore the exact retained media used by the program edit")
		}
	}
	return nil
}
