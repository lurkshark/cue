package hosted

import (
	"slices"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func scenePlace(o *object) (starlark.Value, error) {
	return bindMutation(o, "place", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var p project.Placement
		var value, acoustics, atMS, anchor, after, at, offset starlark.Value
		settings := &p.Treatment
		err := starlark.UnpackArgs(b.Name(), args, kwargs, "audio", &value, "id", &p.ID, "at_ms?", &atMS, "anchor?", &anchor,
			"trim_start_ms?", &p.TrimStartMS, "trim_end_ms?", &p.TrimEndMS, "fade_in_ms?", &settings.FadeInMS, "fade_out_ms?", &settings.FadeOutMS,
			"gain_db?", treatmentNumber(&settings.GainDB), "pan?", treatmentNumber(&settings.Pan), "acoustics?", &acoustics, "after?", &after, "at?", &at, "offset_ms?", &offset, "replace_ms?", &p.ReplaceMS)
		if err != nil {
			return nil, project.InvalidPlacement(placementArgumentID(p.ID, args, kwargs), err.Error())
		}
		if err := configurePlacementAnchor(o, &p, atMS, anchor, after, at, offset); err != nil {
			return nil, err
		}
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
		if p.ReplaceMS > 0 {
			_, _, dry, err := placementPerformance(o)
			if err != nil {
				return nil, err
			}
			resolved, err := o.view().ResolvedPlacements(o.id, []project.Placement{p})
			if err != nil {
				return nil, err
			}
			if resolved[0].UnresolvedReason == "" {
				if err := resolved[0].CheckReplacement(dry.Frames()); err != nil {
					return nil, err
				}
			}
			p.ReplaceSHA256, err = dry.WAVDigest(o.host.checkTime)
			if err != nil {
				return nil, err
			}
		}
		if err := o.host.working.ChangePlacement(o.id, p.ID, &p, true); err != nil {
			return nil, err
		}
		return placementObject(o, p.ID), nil
	})
}

func configurePlacementAnchor(o *object, p *project.Placement, atMS, anchor, after, at, offset starlark.Value) error {
	invalid := func(detail string) error { return project.InvalidPlacement(p.ID, detail) }
	anchorName, _ := starlark.AsString(anchor)
	switch {
	case atMS != nil && after == nil && at == nil && offset == nil && anchorName == "timeline":
		p.Anchor = "timeline"
		var ms int64
		if err := starlark.AsInt(atMS, &ms); err != nil || ms < 0 {
			return invalid("at_ms must be a nonnegative whole millisecond")
		}
		p.StartFrame = media.FrameAtMS(ms, media.StereoRate)
		return nil
	case atMS != nil || (after == nil) == (at == nil) || anchor != nil:
		return invalid("choose one anchor: at_ms with anchor=timeline, after a line, or at a take marker")
	}

	var offsetMS int64
	const maxMS = media.MaxStereoWAVFrames / (media.StereoRate / 1000)
	if offset != nil {
		if err := starlark.AsInt(offset, &offsetMS); err != nil || offsetMS < -maxMS || offsetMS > maxMS {
			return invalid("offset_ms must be a whole millisecond within the stereo WAV timeline")
		}
	}
	var name string
	var take *project.Take
	if after != nil {
		line, ok := after.(*object)
		if !ok || line.family != "Line" || line.scope != o.id {
			return invalid("after requires a dialogue line from this scene")
		}
		name, p.Anchor = line.id, "after"
	} else {
		point, ok := at.(*object)
		if !ok || point.family != "Marker" {
			return invalid("at requires a named take marker")
		}
		recording := point.data.(project.Take)
		if recording.Scene != project.ScenePrefix+o.id || recording.Job != "performance" {
			return invalid("at requires a marker from this scene's performance")
		}
		name, p.Anchor, take = point.id, "marker", &recording
	}
	var err error
	p.Source, err = o.view().PlacementSource(o.id, name, take, offsetMS)
	return err
}

func takeMarker(o *object, name string) (starlark.Value, error) {
	point := relatedObject(o, "Marker", name)
	point.scope, point.data = o.id, o.data
	return point, nil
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
		p, err := o.view().PlacementPosition(o.scope, o.id)
		if err != nil {
			return nil, err
		}
		return get(p), nil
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
	items, resolved  []project.Placement
	performance, mix media.Audio
	envelopes        project.GainEnvelopes
}

func (r placementRender) matches(items, resolved []project.Placement, base media.Audio, envelopes project.GainEnvelopes) bool {
	return len(r.items) == len(items) && (len(items) == 0 || &r.items[0] == &items[0]) &&
		(r.performance.SameSelection(base) || r.performance.Frames() == 0 && base.Frames() == 0) &&
		r.envelopes.MasterSHA256 == envelopes.MasterSHA256 && slices.Equal(r.envelopes.Intervals, envelopes.Intervals) &&
		slices.EqualFunc(r.resolved, resolved, func(a, b project.Placement) bool { return a.StartFrame == b.StartFrame })
}

func placementMixAudio(o *object, stage bool) (media.Audio, error) {
	items, err := o.view().Placements(o.id)
	if err != nil {
		return media.Audio{}, err
	}
	resolved, err := o.view().ResolvedPlacements(o.id, items)
	if err != nil {
		return media.Audio{}, err
	}
	if err := project.RequireResolvedPlacements(resolved); err != nil {
		return media.Audio{}, err
	}
	envelopes, err := o.view().Envelopes(o.id)
	if err != nil {
		return media.Audio{}, err
	}
	take, edit, performance, err := placementPerformance(o)
	if err != nil {
		return media.Audio{}, err
	}
	cached, ok := o.host.placementRenders[o.id]
	if !ok || !cached.matches(items, resolved, performance, envelopes) {
		mix, _, err := project.RenderPlacements(o.id, performance, resolved, envelopes, func(id string) (media.Audio, error) {
			return loadPlacementSound(o, id)
		}, o.host.debitScratch, o.host.checkTime, true)
		if err != nil {
			return media.Audio{}, err
		}
		if len(resolved) != 0 {
			layout, err := project.PlacementReelLayout(o.id, mix.Frames(), resolved, o.host.debitScratch)
			if err != nil {
				return media.Audio{}, err
			}
			mix = mix.WithReelLayout(layout)
		}
		cached = placementRender{items, resolved, performance, mix, envelopes}
		if o.host.placementRenders == nil {
			o.host.placementRenders = make(map[string]placementRender)
		}
		o.host.placementRenders[o.id] = cached
	}
	mix := cached.mix
	if stage {
		if err := o.host.working.StagePlacementMix(o.id, mix, performance, take, edit, resolved, envelopes); err != nil {
			return media.Audio{}, err
		}
	}
	return mix, nil
}

func placementPerformance(o *object) (project.Take, *project.PerformanceEdit, media.Audio, error) {
	take, edit, err := o.view().PlacementPerformance(o.id)
	if err != nil {
		return take, edit, media.Audio{}, err
	}
	performance, staged := o.view().StagedPerformance(o.id)
	if !staged && take.Ref != "" {
		performance, err = loadPerformance(o, take, edit)
		if err != nil {
			return take, edit, media.Audio{}, err
		}
	}
	return take, edit, performance, nil
}

func (e *execution) stagePlacementMixes() error {
	ids, err := e.working.PlacementMixScenes()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if layered, err := e.working.StageLayeredRepair(id, e.loadAudio, e.debitScratch, e.checkTime); err != nil {
			return err
		} else if layered {
			continue
		}
		scene := &object{host: e, family: "SceneMix", id: id}
		if _, err := placementMixAudio(scene, true); err != nil {
			return err
		}
	}
	return nil
}
