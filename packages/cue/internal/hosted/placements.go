package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func scenePlace(o *object) (starlark.Value, error) {
	return bindMutation(o, "place", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var p project.Placement
		var atMS int64
		var value, acoustics starlark.Value
		settings := &p.Treatment
		err := starlark.UnpackArgs(b.Name(), args, kwargs, "audio", &value, "id", &p.ID, "at_ms", &atMS, "anchor", &p.Anchor,
			"trim_start_ms?", &p.TrimStartMS, "trim_end_ms?", &p.TrimEndMS, "fade_in_ms?", &settings.FadeInMS, "fade_out_ms?", &settings.FadeOutMS,
			"gain_db?", treatmentNumber(&settings.GainDB), "pan?", treatmentNumber(&settings.Pan), "acoustics?", &acoustics)
		if err != nil {
			return nil, project.InvalidPlacement(placementArgumentID(p.ID, args, kwargs), err.Error())
		}
		if atMS < 0 {
			return nil, project.InvalidPlacement(p.ID, "at_ms must be nonnegative")
		}
		p.StartFrame = media.FrameAtMS(atMS, media.StereoRate)
		if acoustics != nil {
			settings.Acoustics, err = unpackAcoustics(acoustics)
			if err != nil {
				return nil, project.InvalidPlacement(p.ID, err.Error())
			}
		}
		if err := o.host.debitScratch(int64(512 + len(p.ID) + 128*len(settings.Acoustics.Reflections))); err != nil {
			return nil, err
		}
		p, err = o.resolvePlacementAudio(p, value)
		if err != nil {
			return nil, err
		}
		if err := o.host.working.ChangePlacement(o.id, p.ID, &p, true); err != nil {
			return nil, err
		}
		return placementObject(o, p.ID), nil
	})
}

func placementArgumentID(id string, args starlark.Tuple, kwargs []starlark.Tuple) string {
	if id != "" {
		return id
	}
	for _, item := range kwargs {
		if item[0] == starlark.String("id") {
			id, _ = starlark.AsString(item[1])
			return id
		}
	}
	if len(args) > 1 {
		id, _ = starlark.AsString(args[1])
	}
	return id
}

func (o *object) resolvePlacementAudio(p project.Placement, value starlark.Value) (project.Placement, error) {
	dry, err := audioValue(value)
	if err != nil {
		return project.Placement{}, project.InvalidPlacement(p.ID, err.Error())
	}
	return o.view().ResolvePlacement(p, dry)
}

func placementObject(o *object, id string) *object {
	p := relatedObject(o, "Placement", id)
	p.scope = o.id
	return p
}

func scenePlacement(o *object, id string) (starlark.Value, error) {
	if _, err := o.view().Placement(o.id, id); err != nil {
		return nil, err
	}
	return placementObject(o, id), nil
}

func scenePlacements(o *object, soundID string) (starlark.Value, error) {
	items, err := o.view().Placements(o.id)
	if err != nil {
		return nil, err
	}
	values := make([]starlark.Value, 0, len(items))
	for _, p := range items {
		if p.SoundID == soundID {
			values = append(values, placementObject(o, p.ID))
		}
	}
	return frozenList(values), nil
}

func placementField(get func(project.PlacementInfo) starlark.Value) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		p, err := o.view().Placement(o.scope, o.id)
		if err != nil {
			return nil, err
		}
		return get(p.PlacementInfo), nil
	}
}

func placementGain(name string, adjust bool) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		return bindMutation(o, name, func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var db float64
			if err := starlark.UnpackArgs(b.Name(), args, kwargs, "db", treatmentNumber(&db)); err != nil {
				return nil, project.InvalidPlacement(o.id, err.Error())
			}
			p, err := o.view().Placement(o.scope, o.id)
			if err != nil {
				return nil, err
			}
			if adjust {
				db += p.Treatment.GainDB
			}
			p.Treatment.GainDB = db
			dry, err := loadPlacementSound(o, p.SoundID)
			if err != nil {
				return nil, err
			}
			p, err = o.view().ResolvePlacement(p, dry)
			if err != nil {
				return nil, err
			}
			return starlark.None, o.host.working.ChangePlacement(o.scope, o.id, &p, false)
		})
	}
}

func placementReplace(o *object) (starlark.Value, error) {
	return bindMutation(o, "replace", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var value starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "audio", &value); err != nil {
			return nil, project.InvalidPlacement(o.id, err.Error())
		}
		p, err := o.view().Placement(o.scope, o.id)
		if err != nil {
			return nil, err
		}
		p, err = o.resolvePlacementAudio(p, value)
		if err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.ChangePlacement(o.scope, o.id, &p, false)
	})
}

func placementRemove(o *object) (starlark.Value, error) {
	return bindMutation(o, "remove", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, project.InvalidPlacement(o.id, err.Error())
		}
		return starlark.None, o.host.working.ChangePlacement(o.scope, o.id, nil, false)
	})
}

func loadPlacementSound(o *object, id string) (media.Audio, error) {
	sound, err := o.view().Sound(id)
	if err != nil {
		return media.Audio{}, err
	}
	return readSound(o, sound)
}

type placementRender struct {
	items            []project.Placement
	performance, mix media.Audio
}

func (r placementRender) matches(items []project.Placement, base media.Audio) bool {
	return len(r.items) == len(items) && (len(items) == 0 || &r.items[0] == &items[0]) &&
		(r.performance.SameSelection(base) || r.performance.Frames() == 0 && base.Frames() == 0)
}

func placementMixAudio(o *object, stage bool) (media.Audio, error) {
	items, err := o.view().Placements(o.id)
	if err != nil {
		return media.Audio{}, err
	}
	take, edit, err := o.view().PlacementPerformance(o.id)
	if err != nil {
		return media.Audio{}, err
	}
	performance, staged := o.view().StagedPerformance(o.id)
	if !staged && take.Ref != "" {
		performance, err = loadPerformance(o, take, edit)
		if err != nil {
			return media.Audio{}, err
		}
	}
	cached, ok := o.host.placementRenders[o.id]
	if !ok || !cached.matches(items, performance) {
		mix, err := project.RenderPlacements(o.id, performance, items, func(id string) (media.Audio, error) {
			return loadPlacementSound(o, id)
		}, o.host.debitScratch, o.host.checkTime)
		if err != nil {
			return media.Audio{}, err
		}
		cached = placementRender{items, performance, mix}
		if o.host.placementRenders == nil {
			o.host.placementRenders = make(map[string]placementRender)
		}
		o.host.placementRenders[o.id] = cached
	}
	mix := cached.mix
	if stage {
		o.host.working.StagePlacementMix(o.id, mix, performance, take, edit)
	}
	return mix, nil
}

func (e *execution) stagePlacementMixes() error {
	ids, err := e.working.PlacementMixScenes()
	if err != nil {
		return err
	}
	for _, id := range ids {
		scene := &object{host: e, family: "SceneMix", id: id}
		if _, err := placementMixAudio(scene, true); err != nil {
			return err
		}
	}
	return nil
}
