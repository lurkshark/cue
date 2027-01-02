package scripthost

import (
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const gapSetup = "Use a layered scene 01 with a confirmed opening dialogue line ending at a quiet point."
const gapExample = editExample + "\ng = scene.gap(\"pause\")\n"

type gapView struct {
	sceneView
	id string
}

func (g gapView) result() (any, error) {
	gap, err := g.run.MixGap(g.sceneView.id, g.id, g.base)
	if err != nil {
		return nil, err
	}
	revision, err := g.run.SceneMixRevision(g.sceneView.id, g.base)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"id": g.id, "ref": "gap:" + g.sceneView.id + ":" + g.id, "revision": revision,
		"at_ms": gap.CutFrame / framesPerMS, "start_ms": gap.StartFrame / framesPerMS, "end_ms": durationMS(gap.EndFrame),
		"start_frame": gap.StartFrame, "end_frame": gap.EndFrame, "ms": nil, "hold_ms": gap.HoldMS}
	if gap.MS != nil {
		result["ms"] = *gap.MS
	}
	if gap.UnresolvedReason != "" {
		result["unresolved_reason"] = gap.UnresolvedReason
		for _, key := range []string{"at_ms", "start_ms", "end_ms", "start_frame", "end_frame"} {
			result[key] = nil
		}
	}
	return result, nil
}

func gapObject(view sceneView, id string) *script.Object {
	return &script.Object{Type: "gap", Key: "gap:" + view.id + ":" + id + fmt.Sprint(view.base), Data: gapView{view, id}}
}

var gapPositionParams = []script.Parameter{{Name: "at_ms", Optional: true}, {Name: "after", Optional: true}}

func (h *host) bindSceneGaps(members map[string]script.Operation) {
	params := append([]script.Parameter{parameter("id", "string", false)}, gapPositionParams...)
	params = append(params, script.Parameter{Name: "ms", Optional: true}, script.Parameter{Name: "hold_ms", Optional: true})
	members["add_gap"] = document(authoringMethod(params, true, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		if view.base {
			return nil, errReadOnlyView
		}
		id := call.Arguments["id"].(string)
		pos, err := mixPosition(call, view, id)
		if err != nil {
			return nil, err
		}
		hold, err := integerArg(call, "hold_ms", id, 0)
		if err != nil || hold < 0 || hold > project.MaxSceneMixMS {
			return nil, fmt.Errorf("gap %q requires a nonnegative hold_ms within the scene timeline", id)
		}
		pos.OffsetMS = hold
		length, err := gapLength(call, "ms", id)
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(256); err != nil {
			return nil, err
		}
		if err := view.run.ChangeMixGap(view.id, id, "add", pos, length); err != nil {
			return nil, err
		}
		return gapObject(view, id), nil
	}), "scene.add_gap(id, at_ms=None, after=None, ms=None, hold_ms=0)", "Insert silence in layered dialogue at a quiet cut. With no fixed length, fit the direct sounds and final hold.", "gap", mixTimes,
		requiring(editExample+"\n"+`scene.add_gap("pause", after=scene.line("opening"), ms=100)`, gapSetup))
	members["gap"] = document(stringMethod("id", false, func(call *script.Call) (any, error) {
		view, id := call.Receiver.Data.(sceneView), call.Arguments["id"].(string)
		if _, err := view.run.MixGap(view.id, id, view.base); err != nil {
			return nil, err
		}
		return gapObject(view, id), nil
	}), "scene.gap(id)", "Look up a layered gap by ID.", "gap", unitless,
		requiring(gapExample+"report(g)", gapSetup+" Add the gap named pause first."))
	members["gaps"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		settings, err := view.run.SceneMixSettings(view.id, view.base)
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(128 * int64(len(settings.Gaps))); err != nil {
			return nil, err
		}
		items := make([]any, 0, len(settings.Gaps))
		for _, gap := range settings.Gaps {
			items = append(items, gapObject(view, gap.ID))
		}
		return items, nil
	}), "scene.gaps", "List the scene's layered dialogue gaps.", "collection of gaps", unitless, requiring(editExample+"\nreport(scene.gaps)", gapSetup))
	members["suggest_mix"] = document(authoringMethod(nil, true, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		if view.base {
			return nil, errReadOnlyView
		}
		scope := sceneMixAudioScope(view)
		suggestion, err := view.run.SuggestSceneMix(view.id, h.audioReadOptions(call, scope))
		if err != nil {
			return nil, audioReadError(call, scope, err)
		}
		return jsonScriptValue(suggestion)
	}), "scene.suggest_mix()", "Stage a first layered mix based on selected recordings, marks and transcript timing. List uncertain placements.", "dictionary", mixTimes,
		requiring(editExample+"\nreport(scene.suggest_mix())", gapSetup))
}

func gapLength(call *script.Call, name, id string) (*int64, error) {
	if call.Arguments[name] == nil {
		return nil, nil
	}
	value, err := integerArg(call, name, id, 0)
	return &value, err
}

func gapType() script.ObjectType {
	setup := gapSetup + " Add the gap named pause first."
	members := make(map[string]script.Operation)
	for _, name := range []string{"id", "ref", "revision", "at_ms", "ms", "hold_ms", "start_ms", "end_ms", "start_frame", "end_frame", "unresolved_reason"} {
		members[name] = document(memberProperty(func(call *script.Call) (any, error) {
			value, err := call.Receiver.Data.(gapView).result()
			if err != nil {
				return nil, err
			}
			return value.(map[string]any)[name], nil
		}), "gap."+name, "Read "+name+" for this dialogue gap.", "value", mixTimes, requiring(gapExample+"report(g."+name+")", setup))
	}
	for _, op := range []struct {
		name, action, args, help, example string
		params                            []script.Parameter
	}{
		{"set_ms", "length", "ms", "Set the exact gap length or use None to fit its inserted sounds.", "g.set_ms(120)", []script.Parameter{{Name: "ms"}}},
		{"set_hold", "hold", "hold_ms", "Set the hold after the last sound in an automatic gap.", "g.set_hold(15)", []script.Parameter{{Name: "hold_ms"}}},
		{"move", "move", "at_ms=None, after=None", "Move the gap to a quiet point on the dry dialogue clock.", "g.move(after=scene.line(\"opening\"))", gapPositionParams},
		{"remove", "remove", "", "Remove the pause from the dialogue.", "g.remove()", nil},
	} {
		members[op.name] = document(authoringMethod(op.params, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(gapView)
			if view.base {
				return nil, errReadOnlyView
			}
			var pos *project.MixPosition
			var length *int64
			var err error
			switch op.action {
			case "length", "hold":
				length, err = gapLength(call, op.args, view.id)
				if op.action == "hold" && length == nil {
					return nil, fmt.Errorf("supply a nonnegative hold_ms")
				}
			case "move":
				pos, err = mixPosition(call, view.sceneView, view.id)
			}
			if err != nil {
				return nil, err
			}
			return nil, view.run.ChangeMixGap(view.sceneView.id, view.id, op.action, pos, length)
		}), "gap."+op.name+"("+op.args+")", op.help, "None", mixTimes, requiring(gapExample+op.example, setup))
	}
	return withSummary(members, "gap", requiring(gapExample+"report(g.summary())", setup))
}

func layerOptions(call *script.Call, view sceneView, id string) (project.SceneLayerOptions, error) {
	var options project.SceneLayerOptions
	var err error
	options.CrossfadeMS, err = integerArg(call, "crossfade_ms", id, 0)
	if err != nil {
		return options, err
	}
	if val := call.Arguments["duck_db"]; val != nil {
		options.DuckDB, err = argumentNumber("duck_db", val)
		if err != nil {
			return options, err
		}
	}
	if val := call.Arguments["normalize_peak"]; val != nil {
		number, err := argumentNumber("normalize_peak", val)
		if err != nil {
			return options, err
		}
		options.NormalizePeak = &number
	}
	if until := call.Arguments["until"]; until != nil {
		switch value := until.(type) {
		case string:
			if value == "end" {
				options.Until = &project.MixPosition{Kind: "end"}
			}
		case *script.Object:
			switch value.Type {
			case "cue":
				line := value.Data.(cueView)
				if line.sceneView.id == view.id && line.base == view.base {
					options.Until = &project.MixPosition{Kind: "before", Name: line.id}
				}
			case "gap":
				gap := value.Data.(gapView)
				if gap.sceneView.id == view.id && gap.base == view.base {
					options.Until = &project.MixPosition{Kind: "gap", Name: gap.id}
				}
			}
		}
		if options.Until == nil {
			return options, project.InvalidPlacement(id, "until must be a line or gap from this scene or the string end")
		}
	}
	return options, nil
}
