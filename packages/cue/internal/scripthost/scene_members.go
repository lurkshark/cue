package scripthost

import (
	"errors"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

func (h *host) sceneMembers() map[string]script.Operation {
	members := map[string]script.Operation{}
	h.bindRecordingScene(members)
	bindSceneEdit(members)
	bindSceneTrack(members)
	h.bindSceneGaps(members)
	h.bindSceneMix(members)
	members["listening"] = h.sceneListening()
	h.bindSceneIssues(members)
	for _, field := range []struct {
		name, description, example string
		read                       func(project.InspectionScene) string
	}{
		{"title", "title", "The quay", func(s project.InspectionScene) string { return s.Title }},
		{"beat", "dramatic beat", "Notice the signal", func(s project.InspectionScene) string { return s.Beat }},
		{"notes", "production notes", "Keep the bell low", func(s project.InspectionScene) string { return s.Notes }},
	} {
		members[field.name] = authoringProperty("scene."+field.name, "Read the scene's "+field.description+".", "string", unitless,
			"report(scene."+field.name+")", func(call *script.Call) (any, error) {
				scene, err := call.Receiver.Data.(sceneView).read(true)
				return field.read(scene), err
			})
		setter := "set_" + field.name
		members[setter] = document(stringMethod(field.name, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			if view.base {
				return nil, errReadOnlyView
			}
			value := call.Arguments[field.name].(string)
			if _, err := call.ReserveMemory(int64(len(value)) + 256); err != nil {
				return nil, err
			}
			return nil, view.run.SetSceneField(view.id, field.name, value)
		}), "scene."+setter+"("+field.name+")", "Change the scene's "+field.description+".", "None", unitless,
			authoringSceneExample+"\nscene."+setter+"("+fmt.Sprintf("%q", field.example)+")", "INVALID_SCENE", "SCENE_RETIRED")
	}
	members["id"] = authoringProperty("scene.id", "Read the scene ID.", "string", unitless, "report(scene.id)",
		func(call *script.Call) (any, error) { return call.Receiver.Data.(sceneView).id, nil })
	members["source"] = authoringProperty("scene.source", "Read the scene's cited source revision.", "source or None", unitless,
		"report(scene.source)", h.sceneSource)
	members["set_source"] = document(authoringMethod([]script.Parameter{parameter("source", "source", false)}, true, h.setSceneSource),
		"scene.set_source(source)", "Cite the given source revision without changing cues.", "None", unitless,
		authoringSceneExample+"\nscene.set_source(story)", "SCENE_RETIRED")
	members["status"] = authoringProperty("scene.status", "Read readiness and any unfinished recording or placement work.", "string or dictionary", unitless,
		"report(scene.status)", func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			scene, err := view.read(true)
			if err != nil {
				return nil, err
			}
			status, err := view.status(scene)
			if err != nil || status == "retired" {
				return status, err
			}
			findings, err := view.run.SceneUnfinished(view.id, view.base)
			if err != nil || len(findings) == 0 {
				return status, err
			}
			return jsonScriptValue(map[string]any{"status": status, "unfinished": findings})
		})
	members["blockers"] = authoringProperty("scene.blockers", "Read what is missing for a ready scene.", "list of strings", unitless,
		"report(scene.blockers)", func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			scene, err := view.read(true)
			if err != nil {
				return nil, err
			}
			blockers, err := view.run.SceneBlockers(scene.Scene, view.base)
			return scriptStrings(blockers), err
		})
	members["location"] = authoringProperty("scene.location", "Read location and exterior setting.", "location", unitless, "report(scene.location)",
		func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			return &script.Object{Type: "location", Key: call.Receiver.Key, Data: locationView{view}}, nil
		})
	members["set_location"] = document(authoringMethod([]script.Parameter{parameter("name", "string", false), parameter("exterior", "bool", false)}, true,
		func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			if view.base {
				return nil, errReadOnlyView
			}
			name := call.Arguments["name"].(string)
			if _, err := call.ReserveMemory(int64(len(name)) + 256); err != nil {
				return nil, err
			}
			return nil, view.run.SetSceneLocation(view.id, name, call.Arguments["exterior"].(bool))
		}), "scene.set_location(name, exterior)", "Set the scene's location and exterior setting.", "None", unitless,
		authoringSceneExample+` 
scene.set_location("The pier", exterior=True)`, "INVALID_SCENE", "SCENE_RETIRED")
	for _, action := range []string{"retire", "restore"} {
		example := authoringSceneExample + "\nscene.retire(\"Hold the scene\")"
		if action == "restore" {
			example += "\nscene.restore(\"Return to the pier\")"
		}
		members[action] = document(stringMethod("reason", true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			if view.base {
				return nil, errReadOnlyView
			}
			reason := call.Arguments["reason"].(string)
			if _, err := call.ReserveMemory(int64(len(reason)) + 256); err != nil {
				return nil, err
			}
			return nil, view.run.SetSceneRetired(view.id, reason, action == "retire")
		}), "scene."+action+"(reason)", "Change whether the scene is active in playback order.", "None", unitless, example,
			"SCENE_RETIRED", "SCENE_ACTIVE", "SCENE_REASON")
	}
	members["script"] = authoringProperty("scene.script", "Read a summary of the scene script.", "script", unitless, "report(scene.script)",
		func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			return &script.Object{Type: "script", Key: call.Receiver.Key, Data: sceneScriptView{view}}, nil
		})
	members["set_script"] = document(stringMethod("text", true, h.setScreenplay(false)), "scene.set_script(text)", "Replace the scene's cues from screenplay text. A dialogue heading can include at Nms after the ID and before the direction. Omit it to clear the start.", "None", unitless,
		authoringSceneExample+`
scene.set_script("@keeper #opening at 500ms (Quietly)\nThe tide is high.")`, "INVALID_SCRIPT", "SCENE_RETIRED")
	for _, lookup := range []string{"cue", "line"} {
		members[lookup] = document(stringMethod("id", false, h.cueLookup(lookup == "line")), "scene."+lookup+"(id)", "Look up a "+lookup+" by ID.", "cue", unitless,
			authoringSceneExample+"\nreport(scene."+lookup+"(\"opening\"))", "CUE_NOT_FOUND")
	}
	h.bindCueAuthoring(members)
	return members
}

func (h *host) sceneSource(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	scene, err := view.read(true)
	if err != nil || scene.Source == "" {
		return nil, err
	}
	revision, err := view.run.SceneCitation(scene)
	if err != nil {
		return nil, err
	}
	return h.citedSourceObject(scene.Source, revision), nil
}

func (h *host) setSceneSource(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	source := call.Arguments["source"].(*script.Object).Data.(sourceView)
	revision, err := source.revision()
	if err != nil {
		return nil, err
	}
	return nil, view.run.SetSceneSource(view.id, source.ref, revision)
}

type locationView struct{ sceneView }

func (l locationView) result() (any, error) {
	scene, err := l.read(true)
	var exterior any
	if scene.Exterior != nil {
		exterior = *scene.Exterior
	}
	return map[string]any{"ref": scene.Ref + ":location", "revision": scene.Revision, "name": scene.Location, "exterior": exterior}, err
}

func locationProperty(field string) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		result, err := call.Receiver.Data.(locationView).result()
		return result.(map[string]any)[field], err
	}
}

type sceneScriptView struct{ sceneView }

func (s sceneScriptView) result() (any, error) {
	scene, err := s.read(true)
	if err != nil {
		return nil, err
	}
	blockers, err := s.run.SceneBlockers(scene.Scene, s.base)
	if err != nil {
		return nil, err
	}
	summary := scene.ScriptSummary()
	summary.Blockers = blockers
	return jsonScriptValue(struct {
		Ref      string `json:"ref"`
		Revision string `json:"revision"`
		project.ScriptSummary
	}{scene.Ref + ":script", scene.Revision, summary})
}

func (h *host) sceneScriptText(call *script.Call) (any, error) {
	scene, err := call.Receiver.Data.(sceneScriptView).read(true)
	if err != nil {
		return nil, err
	}
	var size int64
	for _, cue := range scene.Cues {
		if err := call.Check(); err != nil {
			return nil, err
		}
		size += int64(len(cue.ID)+len(cue.Voice)+len(cue.Sound)+len(cue.Text)+len(cue.Description))*4 + 128
	}
	for _, turn := range scene.Turns {
		size += int64(len(turn.Delivery)) * 4
	}
	if _, err := call.ReserveMemory(size); err != nil {
		return nil, err
	}
	return scene.ScriptText(), nil
}

func (h *host) setScreenplay(projectScope bool) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		var id string
		if projectScope {
			if call.Receiver.Data.(projectView).base {
				return nil, errReadOnlyView
			}
		} else {
			view := call.Receiver.Data.(sceneView)
			if view.base {
				return nil, errReadOnlyView
			}
			id = view.id
		}
		text := call.Arguments["text"].(string)
		if _, err := call.ReserveMemory(int64(len(text))*2 + int64(countLines(text))*384); err != nil {
			return nil, err
		}
		return nil, h.changeRun.SetScreenplay(id, text, projectScope, call.Check, call.ReserveMemory)
	}
}

func countLines(text string) int {
	count := 1
	for _, ch := range text {
		if ch == '\n' {
			count++
		}
	}
	return count
}

func (h *host) cueLookup(line bool) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		id := call.Arguments["id"].(string)
		scene, err := view.read(false)
		if err != nil {
			return nil, err
		}
		if _, err := project.CueIndex(scene.Scene, id, line); errors.Is(err, project.ErrCueMissing) {
			ids := make([]string, 0, len(scene.Cues))
			for _, cue := range scene.Cues {
				if !line || cue.Kind == "dialogue" {
					ids = append(ids, cue.ID)
				}
			}
			return nil, &unknownObject{cause: err, suggestions: names.Closest(id, ids)}
		} else if err != nil {
			return nil, err
		}
		return cueObject(view, id), nil
	}
}
