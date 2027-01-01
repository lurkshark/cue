package scripthost

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

var placementParameters = []script.Parameter{parameter("before", "cue", true), parameter("after", "cue", true)}

func bindPosition(call *script.Call, sceneID, cueID string) (project.CuePosition, error) {
	var position project.CuePosition
	for _, key := range []string{"before", "after"} {
		item, ok := call.Arguments[key].(*script.Object)
		if !ok {
			continue
		}
		anchor := item.Data.(cueView)
		if anchor.sceneView.id != sceneID {
			return position, fmt.Errorf("cue %q: %s points to cue %q in a different scene", cueID, key, anchor.id)
		}
		if key == "before" {
			position.Before = anchor.id
		} else {
			position.After = anchor.id
		}
	}
	return position, nil
}

func (h *host) bindCueAuthoring(members map[string]script.Operation) {
	params := []script.Parameter{{Name: "voice", Types: []string{"voice", "string"}}, parameter("text", "string", false),
		parameter("id", "string", false), parameter("direction", "string", true)}
	params = append(params, placementParameters...)
	params = append(params, parameter("at_ms", "int", true))
	members["say"] = document(authoringMethod(params, true, h.addCue("dialogue")),
		"scene.say(voice, text, id, direction=\"\", before=None, after=None, at_ms=None)", "Add a spoken line with optional local direction and planned start.", "cue", "Milliseconds",
		authoringSceneExample+`
scene.say(voice, "I saw the signal.", id="reply", direction="Softly")`, "INVALID_SCENE", "VOICE_NOT_FOUND", "CUE_NOT_FOUND")
	for _, kind := range []string{"effect", "ambience", "music", "pause"} {
		var params []script.Parameter
		var signature, detail, example string
		switch kind {
		case "pause":
			params = []script.Parameter{script.Parameter{Name: "ms"}, parameter("id", "string", false)}
			signature, detail, example = "ms, id", "Add a timed pause.", `scene.pause(800, id="wait")`
		default:
			params = []script.Parameter{parameter("name", "string", false), parameter("description", "string", false),
				parameter("id", "string", false), script.Parameter{Name: "duration_ms", Optional: true}}
			signature, detail, example = "name, description, id, duration_ms", "Add a timed "+kind+" cue.",
				`scene.`+kind+`("bell", description="A distant bell", id="signal", duration_ms=1000)`
			if kind == "effect" {
				signature += "=1000"
			}
		}
		params = append(params, script.Parameter{Name: "at_ms", Optional: true})
		params = append(params, placementParameters...)
		members[kind] = document(authoringMethod(params, true, h.addCue(kind)),
			"scene."+kind+"("+signature+", at_ms=None, before=None, after=None)", detail, "cue", "Milliseconds",
			authoringSceneExample+"\n"+example, "INVALID_SCENE", "CUE_NOT_FOUND", "INVALID_RECORDING_JOB")
	}
}

func (h *host) addCue(kind string) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		if view.base {
			return nil, errReadOnlyView
		}
		id := call.Arguments["id"].(string)
		position, err := bindPosition(call, view.id, id)
		if err != nil {
			return nil, err
		}
		cue := project.Cue{ID: id, Kind: kind}
		var direction string
		switch kind {
		case "dialogue":
			switch voice := call.Arguments["voice"].(type) {
			case string:
				cue.Voice = strings.TrimPrefix(voice, project.VoicePrefix)
			case *script.Object:
				cue.Voice = voice.Data.(voiceView).id
			}
			cue.Text, direction = call.Arguments["text"].(string), optionalText(call, "direction")
		case "pause":
			cue.Description = "Pause"
			cue.DurationMS, err = integerArg(call, "ms", id, 0)
		default:
			cue.Sound, cue.Description = call.Arguments["name"].(string), call.Arguments["description"].(string)
			defaultMS := int64(0)
			if kind == "effect" {
				cue.Kind = "sfx"
				defaultMS = 1000
			}
			cue.DurationMS, err = integerArg(call, "duration_ms", id, defaultMS)
		}
		if err != nil {
			return nil, err
		}
		if call.Arguments["at_ms"] != nil {
			start, err := integerArg(call, "at_ms", id, 0)
			if err != nil {
				return nil, err
			}
			cue.StartMS = &start
		}
		if _, err := call.ReserveMemory(int64(len(cue.ID)+len(cue.Sound)+len(cue.Description)+len(cue.Text)+len(direction)) + 384); err != nil {
			return nil, err
		}
		if err := view.run.AddCue(view.id, cue, direction, position); err != nil {
			if errors.Is(err, project.ErrVoiceMissing) {
				ids, listErr := view.run.Voices(false, false)
				if listErr != nil {
					return nil, listErr
				}
				return nil, &unknownObject{cause: err, suggestions: names.Closest(cue.Voice, ids)}
			}
			return nil, err
		}
		return cueObject(view, id), nil
	}
}

func integerArg(call *script.Call, arg, id string, defaultValue int64) (int64, error) {
	value := call.Arguments[arg]
	if value == nil {
		return defaultValue, nil
	}
	if number, ok := value.(int64); ok {
		return number, nil
	}
	return 0, fmt.Errorf("cue %q: %s must be an integer in the signed 64-bit range", id, arg)
}

type cueView struct {
	sceneView
	id string
}

func cueObject(scene sceneView, id string) *script.Object {
	key := project.ScenePrefix + scene.id + ":cue:" + id
	if scene.base {
		key += ":base"
	}
	return &script.Object{Type: "cue", Key: key, Data: cueView{sceneView: scene, id: id}}
}

func (c cueView) readCue() (project.InspectionScene, project.Cue, error) {
	scene, err := c.read(true)
	if err != nil {
		return scene, project.Cue{}, err
	}
	i, err := project.CueIndex(scene.Scene, c.id, false)
	if err != nil {
		return scene, project.Cue{}, err
	}
	return scene, scene.Cues[i], nil
}

func (c cueView) result() (any, error) {
	scene, cue, err := c.readCue()
	return map[string]any{"ref": scene.Ref + ":cue:" + c.id, "revision": scene.Revision, "id": c.id, "kind": cueKind(cue)}, err
}

func cueKind(cue project.Cue) string {
	if cue.Kind == "sfx" {
		return "effect"
	}
	return cue.Kind
}

func (h *host) cueMembers() map[string]script.Operation {
	members := map[string]script.Operation{}
	for _, field := range []struct{ name, kind, units string }{
		{"id", "string", unitless}, {"kind", "string", unitless}, {"text", "string", unitless},
		{"description", "string", unitless}, {"direction", "string", unitless}, {"voice", "voice or None", unitless},
		{"name", "string", unitless}, {"duration_ms", "integer or None", "Milliseconds"}, {"at_ms", "integer or None", "Milliseconds"},
	} {
		example := "report(scene.cue(\"opening\")." + field.name + ")"
		members[field.name] = authoringProperty("cue."+field.name, "Read the cue's "+field.name+" value.", field.kind, field.units,
			example, h.cueProperty(field.name))
	}
	for _, field := range []string{"text", "direction"} {
		members["set_"+field] = document(stringMethod(field, true, h.changeCue(field)), "cue.set_"+field+"("+field+")",
			"Change the cue's "+field+".", "None", unitless, authoringSceneExample+"\nscene.line(\"opening\").set_"+field+"(\"Steady\")",
			"INVALID_SCENE", "SCENE_RETIRED")
	}
	members["move"] = document(authoringMethod(placementParameters, true, h.changeCue("move")), "cue.move(before=None, after=None)",
		"Move this cue to another position in its scene.", "None", unitless, authoringSceneExample+`
wait = scene.pause(500, id="wait")
wait.move(before=scene.line("opening"))`, "CUE_NOT_FOUND", "INVALID_SCENE")
	members["remove"] = document(authoringMethod(nil, true, h.changeCue("remove")), "cue.remove()",
		"Remove this cue from the scene script.", "None", unitless, authoringSceneExample+`
scene.cue("opening").remove()`, "CUE_NOT_FOUND", "SCENE_RETIRED")
	return members
}

func (h *host) cueProperty(field string) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(cueView)
		scene, cue, err := view.readCue()
		if err != nil {
			return nil, err
		}
		switch field {
		case "id":
			return cue.ID, nil
		case "kind":
			return cueKind(cue), nil
		case "text":
			if cue.Kind != "dialogue" {
				return cue.Description, nil
			}
			return cue.Text, nil
		case "description":
			return cue.Description, nil
		case "direction":
			for _, turn := range scene.Turns {
				if turn.Cue == cue.ID {
					return turn.Delivery, nil
				}
			}
			return "", nil
		case "voice":
			if cue.Voice != "" {
				return h.voiceObject(cue.Voice, view.base), nil
			}
		case "name":
			return cue.Sound, nil
		case "duration_ms":
			if cue.DurationMS != 0 {
				return cue.DurationMS, nil
			}
		case "at_ms":
			if cue.StartMS != nil {
				return *cue.StartMS, nil
			}
		}
		return nil, nil
	}
}

func (h *host) changeCue(field string) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		cue := call.Receiver.Data.(cueView)
		if cue.base {
			return nil, errReadOnlyView
		}
		position, err := bindPosition(call, cue.sceneView.id, cue.id)
		if err != nil {
			return nil, err
		}
		value := optionalText(call, field)
		if _, err := call.ReserveMemory(int64(len(value)) + 320); err != nil {
			return nil, err
		}
		return nil, cue.run.ChangeCue(cue.sceneView.id, cue.id, field, value, position)
	}
}
