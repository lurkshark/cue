package scripthost

import (
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const mixSetup = "Use scene 01 with a selected performance at least 200 milliseconds long and a project sound named bell."
const placementExample = editExample + "\np = scene.placement(\"bell\")\n"
const envelopeExample = editExample + "\ne = scene.envelope(\"dip\")\n"
const placementSetup = mixSetup + " Apply the placement in the scene.place example first."
const envelopeSetup = mixSetup + " Apply the envelope in the scene.add_envelope example first."
const mixTimes = "Whole milliseconds on the scene clock and decibels for gain"

var mixPositionParams = []script.Parameter{
	{Name: "at_ms", Optional: true}, {Name: "after", Optional: true}, {Name: "before", Optional: true},
	{Name: "at", Optional: true}, {Name: "offset_ms", Optional: true},
}

const mixPositionSignature = "at_ms=None, after=None, before=None, at=None, offset_ms=0"

type sceneMixView struct{ sceneView }

func (v sceneMixView) result() (any, error) {
	revision, err := v.run.SceneMixRevision(v.id, v.base)
	return map[string]any{"ref": "scene:" + v.id + ":mix", "revision": revision, "scene": v.id}, err
}

type timedMixView struct {
	sceneView
	id       string
	envelope bool
}

func (v timedMixView) result() (any, error) {
	revision, err := v.run.SceneMixRevision(v.sceneView.id, v.base)
	if err != nil {
		return nil, err
	}
	if v.envelope {
		e, err := v.run.MixEnvelope(v.sceneView.id, v.id, v.base)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"ref": "envelope:" + v.sceneView.id + ":" + v.id, "revision": revision, "id": v.id,
			"start_ms": e.StartMS, "end_ms": e.EndMS, "gain_db": e.GainDB, "fade_ms": e.FadeInMS}
		if e.UnresolvedReason != "" {
			result["unresolved_reason"] = e.UnresolvedReason
		}
		return result, nil
	}
	p, err := v.run.MixPlacement(v.sceneView.id, v.id, v.base)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"ref": "placement:" + v.sceneView.id + ":" + v.id, "revision": revision, "id": v.id,
		"sound": project.SoundPrefix + p.SoundID, "start_ms": p.StartFrame / framesPerMS, "end_ms": durationMS(p.EndFrame),
		"start_frame": p.StartFrame, "end_frame": p.EndFrame, "gain_db": p.GainDB, "pan": p.Pan,
		"fade_in_ms": p.Treatment.FadeInMS, "fade_out_ms": p.Treatment.FadeOutMS, "replace_ms": p.ReplaceMS,
		"anchor": p.Anchor, "offset_ms": p.OffsetMS}
	if p.Layer.AudioRef != "" {
		result["sound"] = p.Layer.AudioRef
	}
	if p.Layer.Track != "" {
		result["track"] = "track:" + v.sceneView.id + ":" + p.Layer.Track
	}
	if p.Layer.Gap != "" {
		result["gap"] = p.Layer.Gap
	}
	if p.Layer.Stem != "" {
		result["stem"] = p.Layer.Stem
		result["duck_db"] = p.Layer.DuckDB
		result["direct_end_frame"] = p.DirectEndFrame
		result["direct_end_ms"] = durationMS(p.DirectEndFrame)
		result["crossfade_ms"] = p.Layer.CrossfadeMS
		result["normalize_peak"] = nil
		if p.Layer.NormalizePeak != nil {
			result["normalize_peak"] = *p.Layer.NormalizePeak
		}
		if p.Layer.Until.Kind != "" {
			result["until"] = p.Layer.Until.Name
			if p.Layer.Until.Kind == "end" {
				result["until"] = "end"
			}
		}
	}
	if p.UnresolvedReason != "" {
		result["unresolved_reason"] = p.UnresolvedReason
	}
	if !p.HasTiming {
		result["direct_end_frame"], result["direct_end_ms"] = nil, nil
		result["start_ms"], result["end_ms"], result["start_frame"], result["end_frame"] = nil, nil, nil, nil
	}
	return result, nil
}

func mixItem(view sceneView, id string, envelope bool) *script.Object {
	kind := "placement"
	if envelope {
		kind = "envelope"
	}
	return &script.Object{Type: kind, Key: kind + ":" + view.id + ":" + id + fmt.Sprint(view.base), Data: timedMixView{view, id, envelope}}
}

func (h *host) bindSceneMix(members map[string]script.Operation) {
	placeParams := append([]script.Parameter{{Name: "audio"}, parameter("id", "string", false)}, mixPositionParams...)
	for _, name := range []string{"gain_db", "pan", "fade_in_ms", "fade_out_ms", "replace_ms", "until", "crossfade_ms", "duck_db", "normalize_peak"} {
		placeParams = append(placeParams, script.Parameter{Name: name, Optional: true})
	}
	members["place"] = document(authoringMethod(placeParams, true, h.placeSound),
		"scene.place(audio, id, "+mixPositionSignature+", gain_db=0, pan=0, fade_in_ms=0, fade_out_ms=0, replace_ms=0, until=None, crossfade_ms=0, duck_db=0, normalize_peak=None)",
		"Place audio or a live scene track. In a layered scene, place it in a gap, repeat it to an endpoint, or duck it under dialogue.", "placement", mixTimes,
		requiring(editExample+"\n"+`report(scene.place(project.sound("bell").audio, id="bell", at_ms=40))`, mixSetup),
		"INVALID_PLACEMENT", "SCENE_RETIRED", "SOUND_NOT_FOUND")
	members["placement"] = document(stringMethod("id", false, func(call *script.Call) (any, error) {
		view, id := call.Receiver.Data.(sceneView), call.Arguments["id"].(string)
		_, err := view.run.MixPlacement(view.id, id, view.base)
		if err != nil {
			return nil, err
		}
		return mixItem(view, id, false), nil
	}), "scene.placement(id)", "Look up a placement by its scene-scoped ID.", "placement", unitless,
		requiring(placementExample+"report(p)", placementSetup), "INVALID_PLACEMENT")
	members["placements"] = document(memberProperty(h.scenePlacements), "scene.placements or scene.placements(sound_id)",
		"List scene placements in insertion order, optionally filtered by a sound ID.", "collection of placements", unitless,
		requiring(editExample+"\n"+`report(scene.placements("bell"))`, mixSetup))
	members["placements_for_sound"] = authoringMethod([]script.Parameter{parameter("sound_id", "string", false)}, false, h.scenePlacements)
	members["add_envelope"] = document(authoringMethod(append([]script.Parameter{parameter("id", "string", false)}, envelopeParams(false)...), true, h.addEnvelope),
		"scene.add_envelope(id, start_ms, end_ms, gain_db, fade_ms=0)", "Change the dry performance gain over an interval.", "envelope", mixTimes,
		requiring(editExample+"\n"+`report(scene.add_envelope(id="dip", start_ms=40, end_ms=100, gain_db=-6))`, mixSetup),
		"INVALID_ENVELOPE", "SCENE_RETIRED")
	members["envelope"] = document(stringMethod("id", false, func(call *script.Call) (any, error) {
		view, id := call.Receiver.Data.(sceneView), call.Arguments["id"].(string)
		_, err := view.run.MixEnvelope(view.id, id, view.base)
		if err != nil {
			return nil, err
		}
		return mixItem(view, id, true), nil
	}), "scene.envelope(id)", "Look up a gain envelope by its scene-scoped ID.", "envelope", unitless,
		requiring(envelopeExample+"report(e)", envelopeSetup), "INVALID_ENVELOPE")
	members["envelopes"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		settings, err := view.run.SceneMixSettings(view.id, view.base)
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(int64(len(settings.Envelopes)) * 128); err != nil {
			return nil, err
		}
		items := make([]any, 0, len(settings.Envelopes))
		for _, e := range settings.Envelopes {
			items = append(items, mixItem(view, e.ID, true))
		}
		return items, nil
	}), "scene.envelopes", "List scene envelopes in insertion order.", "collection of envelopes", unitless,
		requiring(editExample+"\nreport(scene.envelopes)", mixSetup))
	members["mix"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		return &script.Object{Type: "scene.mix", Key: "scene:" + view.id + ":mix", Data: sceneMixView{view}}, nil
	}), "scene.mix", "Access the scene mix.", "scene mix", unitless, requiring(editExample+"\nreport(scene.mix)", mixSetup))
}

func (h *host) scenePlacements(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	settings, err := view.run.SceneMixSettings(view.id, view.base)
	if err != nil {
		return nil, err
	}
	filter, filtered := call.Arguments["sound_id"].(string)
	if _, err := call.ReserveMemory(int64(len(settings.Placements)) * 128); err != nil {
		return nil, err
	}
	items := make([]any, 0, len(settings.Placements))
	for _, p := range settings.Placements {
		if !filtered || filter == p.SoundID || filter == project.SoundPrefix+p.SoundID || filter == p.Layer.AudioRef {
			items = append(items, mixItem(view, p.ID, false))
		}
	}
	return items, nil
}

func mixPosition(call *script.Call, view sceneView, id string) (*project.MixPosition, error) {
	position := &project.MixPosition{}
	for _, key := range []string{"at_ms", "before", "after", "at"} {
		value, provided := call.Arguments[key]
		if !provided || value == nil && key != "at" {
			continue
		}
		if position.Kind != "" {
			return nil, project.InvalidPlacement(id, "supply exactly one of at_ms, before, after or at")
		}
		position.Kind = key
		switch key {
		case "at_ms":
			at, ok := value.(int64)
			if !ok {
				return nil, project.InvalidPlacement(id, "at_ms must be a whole number of milliseconds")
			}
			position.Kind, position.AtMS = "fixed", at
		case "before", "after":
			obj, ok := value.(*script.Object)
			if !ok || obj.Type != "cue" {
				return nil, project.InvalidPlacement(id, key+" must be a scene line")
			}
			line := obj.Data.(cueView)
			if line.sceneView.id != view.id || line.base != view.base {
				return nil, project.InvalidPlacement(id, key+" must be a line in this scene")
			}
			position.Name = line.id
		case "at":
			position.Kind = "marker"
			if value == nil {
				continue
			}
			if obj, ok := value.(*script.Object); ok && obj.Type == "gap" {
				gap := obj.Data.(gapView)
				if gap.sceneView.id != view.id || gap.base != view.base {
					return nil, project.InvalidPlacement(id, "at must be a gap in this scene")
				}
				position.Kind, position.Name = "gap", gap.id
				continue
			}
			mark, ok := value.(map[string]any)
			if !ok {
				return nil, project.InvalidPlacement(id, "at must be a scene gap or confirmed take marker")
			}
			position.Name, _ = mark["name"].(string)
			position.Take, _ = mark["take"].(string)
			if position.Name == "" || position.Take == "" {
				return nil, project.InvalidPlacement(id, "at must be a scene gap or confirmed take marker")
			}
		}
	}
	offset, err := integerArg(call, "offset_ms", id, 0)
	if err != nil {
		return nil, project.InvalidPlacement(id, err.Error())
	}
	position.OffsetMS = offset
	return position, nil
}

func (h *host) placeSound(call *script.Call) (any, error) {
	view, id := call.Receiver.Data.(sceneView), call.Arguments["id"].(string)
	if view.base {
		return nil, errReadOnlyView
	}
	pos, err := mixPosition(call, view, id)
	if err != nil {
		return nil, err
	}
	var gain, pan float64
	for _, field := range []struct {
		name string
		dest *float64
	}{{"gain_db", &gain}, {"pan", &pan}} {
		if value := call.Arguments[field.name]; value != nil {
			*field.dest, err = argumentNumber(field.name, value)
			if err != nil {
				return nil, project.InvalidPlacement(id, err.Error())
			}
		}
	}
	var in, out, replace int64
	for _, field := range []struct {
		name string
		dest *int64
	}{{"fade_in_ms", &in}, {"fade_out_ms", &out}, {"replace_ms", &replace}} {
		*field.dest, err = integerArg(call, field.name, id, 0)
		if err != nil {
			return nil, project.InvalidPlacement(id, err.Error())
		}
	}
	audio, track, err := scenePlacementInput(view, id, call.Arguments["audio"])
	if err != nil {
		return nil, err
	}
	layer, err := layerOptions(call, view, id)
	if err != nil {
		return nil, err
	}
	layer.Track = track
	if _, err := call.ReserveMemory(512); err != nil {
		return nil, err
	}
	if err := view.run.ChangeMixPlacement(view.id, id, "add", audio, pos, gain, pan, in, out, replace, layer); err != nil {
		return nil, err
	}
	return mixItem(view, id, false), nil
}

func envelopeParams(optional bool) []script.Parameter {
	return []script.Parameter{{Name: "start_ms", Optional: optional}, {Name: "end_ms", Optional: optional}, {Name: "gain_db", Optional: optional}, {Name: "fade_ms", Optional: true}}
}

func envelopeUpdate(call *script.Call, id string) (project.MixEnvelopeUpdate, error) {
	var update project.MixEnvelopeUpdate
	for _, field := range []struct {
		name string
		dest **int64
	}{{"start_ms", &update.StartMS}, {"end_ms", &update.EndMS}, {"fade_ms", &update.FadeMS}} {
		if call.Arguments[field.name] == nil {
			continue
		}
		n, err := integerArg(call, field.name, id, 0)
		if err != nil {
			return update, fmt.Errorf("envelope %q: %s must be whole milliseconds", id, field.name)
		}
		*field.dest = &n
	}
	if value := call.Arguments["gain_db"]; value != nil {
		n, err := argumentNumber("gain_db", value)
		if err != nil {
			return update, fmt.Errorf("envelope %q: %w", id, err)
		}
		update.GainDB = &n
	}
	return update, nil
}

func (h *host) addEnvelope(call *script.Call) (any, error) {
	view, id := call.Receiver.Data.(sceneView), call.Arguments["id"].(string)
	if view.base {
		return nil, errReadOnlyView
	}
	update, err := envelopeUpdate(call, id)
	if err != nil {
		return nil, err
	}
	if update.StartMS == nil || update.EndMS == nil || update.GainDB == nil {
		return nil, fmt.Errorf("envelope %q requires start_ms, end_ms and gain_db", id)
	}
	if _, err := call.ReserveMemory(256); err != nil {
		return nil, err
	}
	if err := view.run.ChangeMixEnvelope(view.id, id, "add", update); err != nil {
		return nil, err
	}
	return mixItem(view, id, true), nil
}

func timedMixMembers(kind, receiver, example, setup string, names ...string) map[string]script.Operation {
	members := make(map[string]script.Operation)
	for _, name := range names {
		members[name] = document(memberProperty(func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(timedMixView)
			if name == "id" {
				return view.id, nil
			}
			value, err := view.result()
			if err != nil {
				return nil, err
			}
			return value.(map[string]any)[name], nil
		}), kind+"."+name, "Read "+name+" for this "+kind+".", "value", mixTimes, requiring(example+"report("+receiver+"."+name+")", setup))
	}
	return members
}

func (h *host) mixTypes(types map[string]script.ObjectType) {
	types["scene.mix"] = withSummary(map[string]script.Operation{"render": document(authoringMethod(nil, false, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneMixView)
		scope := sceneMixAudioScope(view.sceneView)
		audio, err := view.run.RenderSceneMix(view.id, view.base, h.audioReadOptions(call, scope))
		if err != nil {
			return nil, audioReadError(call, scope, err)
		}
		return audioObject(audio), nil
	}), "scene.mix.render()", "Describe the scene with its placements and envelopes for listening.", "Audio", audioUnits,
		requiring(editExample+"\nlisten(scene.mix.render())", mixSetup), "TAKE_NOT_FOUND", "STALE_AUDIO_SOURCE")},
		"scene.mix", requiring(editExample+"\nreport(scene.mix.summary())", mixSetup))
	placements := timedMixMembers("placement", "p", placementExample, placementSetup, "ref", "revision", "id", "sound", "start_ms", "end_ms", "start_frame", "end_frame", "gain_db", "pan", "fade_in_ms", "fade_out_ms", "replace_ms", "anchor", "offset_ms", "unresolved_reason")
	for _, op := range []struct {
		name, action, arguments, description, example string
		params                                        []script.Parameter
	}{
		{"set_gain", "gain", "gain_db", "Replace the placement gain in decibels.", "p.set_gain(-6)", []script.Parameter{{Name: "gain_db"}}},
		{"adjust_gain", "adjust", "delta_db", "Add decibels to the placement gain.", "p.adjust_gain(-3)", []script.Parameter{{Name: "delta_db"}}},
		{"set_audio", "audio", "audio", "Replace the stored sound used by this placement.", `p.set_audio(project.sound("bell").audio)`, []script.Parameter{{Name: "audio"}}},
		{"set_position", "position", mixPositionSignature, "Move the placement and confirm its new timing.", "p.set_position(at_ms=60)", mixPositionParams},
		{"confirm_timing", "confirm", "", "Confirm this placement against the current performance.", "p.confirm_timing()", nil},
		{"remove", "remove", "", "Remove this placement.", "p.remove()", nil},
	} {
		placements[op.name] = document(authoringMethod(op.params, true, func(call *script.Call) (any, error) {
			v := call.Receiver.Data.(timedMixView)
			if v.base {
				return nil, errReadOnlyView
			}
			var audio *project.ScriptAudio
			var position *project.MixPosition
			var gain float64
			var layer project.SceneLayerOptions
			var err error
			switch op.action {
			case "gain", "adjust":
				gain, err = argumentNumber(op.arguments, call.Arguments[op.arguments])
				if err != nil {
					return nil, project.InvalidPlacement(v.id, err.Error())
				}
			case "audio":
				audio, layer.Track, err = scenePlacementInput(v.sceneView, v.id, call.Arguments["audio"])
				if err != nil {
					return nil, err
				}
			case "position":
				position, err = mixPosition(call, v.sceneView, v.id)
				if err != nil {
					return nil, err
				}
			}
			return nil, v.run.ChangeMixPlacement(v.sceneView.id, v.id, op.action, audio, position, gain, 0, 0, 0, 0, layer)
		}), "placement."+op.name+"("+op.arguments+")", op.description, "None", mixTimes,
			requiring(placementExample+op.example, placementSetup), "INVALID_PLACEMENT", "SCENE_RETIRED")
	}
	placements["duck_intervals"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(timedMixView)
		p, err := view.run.MixPlacement(view.sceneView.id, view.id, view.base)
		if err != nil {
			return nil, err
		}
		if p.Layer.DuckDB == 0 || !p.HasTiming {
			return []any{}, nil
		}
		return h.placementSpeech(call, view)
	}), "placement.duck_intervals", "Measure the active dialogue intervals affecting this placement.", "list of intervals", mixTimes,
		requiring(placementExample+"report(p.duck_intervals)", placementSetup))
	placementType := withSummary(placements, "placement", requiring(placementExample+"report(p.summary())", placementSetup))
	summary := placements["summary"]
	summary.Invoke = func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(timedMixView)
		value, err := view.result()
		if err != nil {
			return nil, err
		}
		fields := value.(map[string]any)
		if db, ok := fields["duck_db"].(float64); ok && db != 0 && fields["start_frame"] != nil {
			ranges, err := h.placementSpeech(call, view)
			if err != nil {
				return nil, err
			}
			fields["duck_intervals"] = ranges
		}
		return projectFields(fields, call.Arguments["fields"], call.ReserveMemory, call.Check)
	}
	placements["summary"] = summary
	types["placement"] = placementType

	envelopes := timedMixMembers("envelope", "e", envelopeExample, envelopeSetup, "ref", "revision", "id", "start_ms", "end_ms", "gain_db", "fade_ms", "unresolved_reason")
	for _, op := range []struct {
		name, action, signature, description, example string
		params                                        []script.Parameter
	}{
		{"set", "set", "start_ms=None, end_ms=None, gain_db=None, fade_ms=None", "Change the supplied envelope settings.", "e.set(gain_db=-3)", envelopeParams(true)},
		{"confirm_timing", "confirm", "", "Confirm this envelope against the current performance.", "e.confirm_timing()", nil},
		{"remove", "remove", "", "Remove this envelope.", "e.remove()", nil},
	} {
		envelopes[op.name] = document(authoringMethod(op.params, true, func(call *script.Call) (any, error) {
			v := call.Receiver.Data.(timedMixView)
			if v.base {
				return nil, errReadOnlyView
			}
			update, err := envelopeUpdate(call, v.id)
			if err != nil {
				return nil, err
			}
			return nil, v.run.ChangeMixEnvelope(v.sceneView.id, v.id, op.action, update)
		}), "envelope."+op.name+"("+op.signature+")", op.description, "None", mixTimes,
			requiring(envelopeExample+op.example, envelopeSetup), "INVALID_ENVELOPE", "SCENE_RETIRED")
	}
	types["envelope"] = withSummary(envelopes, "envelope", requiring(envelopeExample+"report(e.summary())", envelopeSetup))
}

func sceneMixAudioScope(view sceneView) project.ScriptAudio {
	return project.ScriptAudio{Playback: project.PlaybackSource{Scene: project.ScenePrefix + view.id}}
}

func (h *host) placementSpeech(call *script.Call, view timedMixView) ([]any, error) {
	scope := sceneMixAudioScope(view.sceneView)
	spans, err := view.run.MixDuckingIntervals(view.sceneView.id, view.id, view.base, h.audioReadOptions(call, scope))
	if err != nil {
		return nil, audioReadError(call, scope, err)
	}
	if _, err := call.ReserveMemory(int64(len(spans)) * 220); err != nil {
		return nil, err
	}
	ranges := make([]any, 0, len(spans))
	for _, span := range spans {
		ranges = append(ranges, passageRange(span.StartFrame, span.EndFrame))
	}
	return ranges, nil
}
