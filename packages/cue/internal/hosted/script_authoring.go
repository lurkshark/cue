package hosted

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func projectSource(o *object, id string) (starlark.Value, error) {
	ref, err := o.view().SourceRef(id)
	if err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	source := relatedObject(o, "Source", id)
	source.data = ref
	return source, nil
}

func projectSetStrategy(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_strategy", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var strategy string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "strategy", &strategy); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetStrategy(strategy)
	})
}

func projectAddVoice(o *object) (starlark.Value, error) {
	return bindMutation(o, "add_voice", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id, name, direction, character string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "name", &name, "direction", &direction, "character?", &character); err != nil {
			return nil, err
		}
		voice, err := o.host.working.AddVoice(id, name, direction, character)
		if err != nil {
			return nil, err
		}
		return &object{host: o.host, family: "Voice", id: id, revision: voice.VoiceRevision}, nil
	})
}

func projectAddScene(o *object) (starlark.Value, error) {
	return bindMutation(o, "add_scene", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id, title string
		var value starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "title", &title, "source", &value); err != nil {
			return nil, err
		}
		source, ok := value.(*object)
		if !ok || source.family != "Source" {
			return nil, fmt.Errorf("source must be a Source from project.source(id)")
		}
		scene, err := o.host.working.AddScene(id, title, source.data.(string))
		if err != nil {
			return nil, err
		}
		return o.sceneObject(scene), nil
	})
}

func projectRetireScene(o *object) (starlark.Value, error) {
	return sceneMembership(o, "retire_scene", true)
}

func projectRestoreScene(o *object) (starlark.Value, error) {
	return sceneMembership(o, "restore_scene", false)
}

func sceneMembership(o *object, name string, retire bool) (starlark.Value, error) {
	return bindMutation(o, name, func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id, reason string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "reason", &reason); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetSceneRetired(id, reason, retire)
	})
}

func sceneSetLocation(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_location", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var name string
		var exterior bool
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "exterior?", &exterior); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetSceneLocation(o.id, name, exterior)
	})
}

func sceneSetDocument(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_document", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var document starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "document", &document); err != nil {
			return nil, err
		}
		body, err := o.host.encodeInput(document)
		if err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetSceneDocument(o.id, body)
	})
}

func sceneSay(o *object) (starlark.Value, error) {
	return bindMutation(o, "say", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var value starlark.Value
		var direction string
		cue := project.Cue{Kind: "dialogue"}
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "voice", &value, "text", &cue.Text, "id", &cue.ID, "direction?", &direction); err != nil {
			return nil, err
		}
		voice, ok := value.(*object)
		if !ok || voice.family != "Voice" {
			return nil, fmt.Errorf("voice must be a Voice from project.voice(id) or project.add_voice")
		}
		cue.Voice = voice.id
		return starlark.None, o.host.working.AppendCue(o.id, cue, direction)
	})
}

func sceneEffect(o *object) (starlark.Value, error) {
	return bindMutation(o, "effect", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		cue := project.Cue{Kind: "sfx", DurationMS: 1000}
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "sound", &cue.Sound, "description", &cue.Description,
			"id", &cue.ID, "duration_ms?", &cue.DurationMS); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.AppendCue(o.id, cue, "")
	})
}

func scenePause(o *object) (starlark.Value, error) {
	return bindMutation(o, "pause", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		cue := project.Cue{Kind: "pause", Description: "Pause."}
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "duration_ms", &cue.DurationMS, "id", &cue.ID); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.AppendCue(o.id, cue, "")
	})
}

func sceneScript(o *object) (starlark.Value, error) {
	return relatedObject(o, "Script", o.id), nil
}

func scriptDocument(o *object) (starlark.Value, error) {
	return bind(o, "document", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		scene, err := o.view().Scene(o.id)
		if err != nil {
			return nil, err
		}
		value, err := summaryValue(thread, scene.Document())
		if err != nil {
			return nil, err
		}
		// Empty lists are omitted on disk. Let a script append to either in a new draft.
		doc := value.(*starlark.Dict)
		for _, key := range []starlark.String{"cues", "turns"} {
			if _, found, _ := doc.Get(key); !found {
				if err := doc.SetKey(key, starlark.NewList(nil)); err != nil {
					return nil, err
				}
			}
		}
		return doc, nil
	})
}

func scriptSummary(o *object) (starlark.Value, error) {
	return bind(o, "summary", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		scene, err := o.view().Scene(o.id)
		if err != nil {
			return nil, err
		}
		return summaryValue(thread, scene.ScriptSummary())
	})
}

func bindMutation(o *object, name string, fn func(*starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) (starlark.Value, error) {
	return bind(o, name, func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		return fn(b, args, kwargs)
	})
}
