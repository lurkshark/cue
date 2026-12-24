package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func projectSound(o *object, id string) (starlark.Value, error) {
	sound, err := o.view().Sound(id)
	if err != nil {
		return nil, err
	}
	return soundObject(o, id, sound), nil
}

func soundObject(o *object, id string, sound project.Sound) *object {
	obj := relatedObject(o, "Sound", id)
	obj.data = sound
	return obj
}

func projectAddSound(o *object) (starlark.Value, error) {
	return bindMutation(o, "add_sound", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id string
		var value starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "audio", &value); err != nil {
			return nil, err
		}
		audio, err := audioValue(value)
		if err != nil {
			return nil, err
		}
		// Samples are shared with the immutable input. Reserve space for the
		// catalog metadata and the staged entry.
		if err := o.host.debitScratch(int64(512 + 3*len(id))); err != nil {
			return nil, err
		}
		sound, err := o.host.working.AddSound(id, audio, o.host.checkTime)
		if err != nil {
			return nil, err
		}
		return soundObject(o, id, sound), nil
	})
}

func soundAudio(o *object) (starlark.Value, error) {
	audio, err := readSound(o, o.data.(project.Sound))
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(audio), nil
}

func readSound(o *object, sound project.Sound) (media.Audio, error) {
	if audio, ok := o.view().StagedSoundAudio(sound.Ref); ok {
		return audio, nil
	}
	return o.host.loadAudio(sound.Ref, sound.Probe(), func() (media.Audio, error) {
		return o.view().ReadSoundAudio(sound, o.host.checkTime)
	})
}
