package scripthost

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const authoringSceneExample = sourceExample + `
voice = project.add_voice("keeper", "Keeper", direction="Quiet")
scene = project.add_scene("01", "The pier", story)
scene.say(voice, "The lantern went out.", id="opening")`

func parameter(name, kind string, optional bool) script.Parameter {
	return script.Parameter{Name: name, Types: []string{kind}, Optional: optional}
}

func authoringMethod(parameters []script.Parameter, effect bool, invoke func(*script.Call) (any, error)) script.Operation {
	return script.Operation{Parameters: parameters, Effect: effect, Invoke: invoke}
}

func authoringProperty(signature, description, result, units, example string, invoke func(*script.Call) (any, error)) script.Operation {
	return document(memberProperty(invoke), signature, description, result, units, authoringSceneExample+"\n"+example)
}

func (h *host) bindAuthoring(members map[string]script.Operation) {
	members["add_scene"] = document(authoringMethod([]script.Parameter{
		parameter("id", "string", false), parameter("title", "string", false), parameter("source", "source", false), parameter("after", "scene", true),
	}, true, h.addScene), "project.add_scene(id, title, source, after=None)", "Add a draft scene in playback order.", "scene", unitless, authoringSceneExample, "SCENE_EXISTS", "SCENE_RETIRED", "INVALID_SCENE")
	members["scene"] = document(stringMethod("id", false, h.scene), "project.scene(id)", "Look up an active or retired scene.", "scene", unitless,
		authoringSceneExample+"\nreport(project.scene(\"01\"))", "SCENE_NOT_FOUND")
	members["scenes"] = document(memberProperty(h.scenes), "project.scenes", "List active scenes in playback order.", "collection of scene", unitless,
		"report(project.scenes)")
	members["add_voice"] = document(authoringMethod([]script.Parameter{
		parameter("id", "string", false), parameter("name", "string", false), parameter("direction", "string", false), parameter("character", "string", true),
	}, true, h.addVoice), "project.add_voice(id, name, direction, character=\"\")", "Add a voice card with name and delivery direction.", "voice", unitless,
		authoringSceneExample, "INVALID_VOICE", "VOICE_EXISTS")
	members["voice"] = document(stringMethod("id", false, h.voice), "project.voice(id)", "Look up a voice card.", "voice", unitless,
		authoringSceneExample+"\nreport(project.voice(\"keeper\"))", "VOICE_NOT_FOUND")
	members["voices"] = document(memberProperty(h.voices), "project.voices", "List the project's voice cards.", "collection of voice", unitless,
		"report(project.voices)")
	members["set_script"] = document(stringMethod("text", true, h.setScreenplay(true)), "project.set_script(text)", "Write the named scenes from one screenplay.", "None", unitless,
		authoringSceneExample+` 
project.set_script("[scene 01] The quay\n@keeper #opening\nThe tide is high.")`, "INVALID_SCRIPT")
}

func (h *host) authoringTypes(types map[string]script.ObjectType) {
	types["scene"] = withSummary(h.sceneMembers(), "scene", authoringSceneExample+"\nreport(scene.summary())")
	types["voice"] = withSummary(h.voiceMembers(), "voice", authoringSceneExample+"\nreport(voice.summary())")
	types["script"] = withSummary(map[string]script.Operation{
		"text": authoringProperty("script.text", "Read a scene's complete screenplay text.", "string", "Times in milliseconds", "report(scene.script.text)", h.sceneScriptText),
	}, "script", authoringSceneExample+"\nreport(scene.script.summary())")
	types["location"] = withSummary(map[string]script.Operation{
		"name": authoringProperty("location.name", "Read the location name.", "string", unitless,
			`scene.set_location("Pier", exterior=True)
report(scene.location.name)`, locationProperty("name")),
		"exterior": authoringProperty("location.exterior", "Read whether the scene is set outside.", "boolean or None", unitless,
			`scene.set_location("Pier", exterior=True)
report(scene.location.exterior)`, locationProperty("exterior")),
	}, "location", authoringSceneExample+"\nreport(scene.location.summary())")
	types["cue"] = withSummary(h.cueMembers(), "cue", authoringSceneExample+"\nreport(scene.cue(\"opening\").summary())")
}

func optionalText(call *script.Call, name string) string {
	text, _ := call.Arguments[name].(string)
	return text
}

var errReadOnlyView = errors.New("project.base is read-only")

type sceneView struct {
	run  *project.ChangeRun
	id   string
	base bool
}

func (s sceneView) read(observe bool) (project.InspectionScene, error) {
	return s.run.Scene(s.id, s.base, observe)
}

func (s sceneView) result() (any, error) {
	scene, err := s.read(true)
	if err != nil {
		return nil, err
	}
	status, err := s.status(scene)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ref": scene.Ref, "revision": scene.Revision, "id": s.id, "title": scene.Title, "status": status}, nil
}

func (s sceneView) status(scene project.InspectionScene) (string, error) {
	if scene.Retired {
		return "retired", nil
	}
	blockers, err := s.run.SceneBlockers(scene.Scene, s.base)
	if err != nil {
		return "", err
	}
	if len(blockers) != 0 {
		return "draft", nil
	}
	return "ready", nil
}

func (h *host) sceneObject(id string, base bool) *script.Object {
	id = strings.TrimPrefix(id, project.ScenePrefix)
	key := project.ScenePrefix + id
	if base {
		key += ":base"
	}
	return &script.Object{Type: "scene", Key: key, Data: sceneView{h.changeRun, id, base}}
}

func (h *host) addScene(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, errReadOnlyView
	}
	id, title := call.Arguments["id"].(string), call.Arguments["title"].(string)
	source := call.Arguments["source"].(*script.Object).Data.(sourceView)
	revision, err := source.revision()
	if err != nil {
		return nil, err
	}
	var after string
	if item, ok := call.Arguments["after"].(*script.Object); ok {
		after = item.Data.(sceneView).id
	}
	if _, err := call.ReserveMemory(int64(len(id)+len(title)) + 512); err != nil {
		return nil, err
	}
	if err := h.changeRun.AddScene(id, title, source.ref, revision, after); err != nil {
		return nil, err
	}
	return h.sceneObject(id, false), nil
}

func (h *host) scene(call *script.Call) (any, error) {
	id := strings.TrimPrefix(call.Arguments["id"].(string), project.ScenePrefix)
	base := call.Receiver.Data.(projectView).base
	_, err := h.changeRun.Scene(id, base, false)
	if errors.Is(err, project.ErrSceneMissing) {
		ids, listErr := h.changeRun.SceneIDs(base)
		if listErr != nil {
			return nil, listErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(id, ids)}
	}
	if err != nil {
		return nil, err
	}
	return h.sceneObject(id, base), nil
}

func (h *host) scenes(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	scenes, err := h.changeRun.Scenes(base, true)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(scenes))
	for _, scene := range scenes {
		if _, err := call.ReserveMemory(int64(len(scene.Ref)) + 160); err != nil {
			return nil, err
		}
		if err := call.Check(); err != nil {
			return nil, err
		}
		items = append(items, h.sceneObject(scene.Ref, base))
	}
	return items, nil
}

type voiceView struct {
	run  *project.ChangeRun
	id   string
	base bool
}

func (v voiceView) result() (any, error) {
	voice, err := v.run.Voice(v.id, v.base, true)
	return map[string]any{"ref": voice.Ref, "revision": voice.VoiceRevision, "id": v.id, "name": voice.Name}, err
}

func (h *host) voiceObject(id string, base bool) *script.Object {
	key := project.VoicePrefix + id
	if base {
		key += ":base"
	}
	return &script.Object{Type: "voice", Key: key, Data: voiceView{h.changeRun, id, base}}
}

func (h *host) addVoice(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, errReadOnlyView
	}
	id, name := call.Arguments["id"].(string), call.Arguments["name"].(string)
	direction, character := call.Arguments["direction"].(string), optionalText(call, "character")
	if _, err := call.ReserveMemory(int64(len(id)+len(name)+len(direction)+len(character)) + 384); err != nil {
		return nil, err
	}
	_, err := h.changeRun.AddVoice(id, name, direction, character)
	if err != nil {
		return nil, err
	}
	return h.voiceObject(id, false), nil
}

func (h *host) voice(call *script.Call) (any, error) {
	id := strings.TrimPrefix(call.Arguments["id"].(string), project.VoicePrefix)
	base := call.Receiver.Data.(projectView).base
	_, err := h.changeRun.Voice(id, base, false)
	if errors.Is(err, project.ErrVoiceMissing) {
		ids, listErr := h.changeRun.Voices(base, false)
		if listErr != nil {
			return nil, listErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(id, ids)}
	}
	if err != nil {
		return nil, err
	}
	return h.voiceObject(id, base), nil
}

func (h *host) voices(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	ids, err := h.changeRun.Voices(base, true)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(ids))
	for _, id := range ids {
		if _, err := call.ReserveMemory(int64(len(id)) + 160); err != nil {
			return nil, err
		}
		if err := call.Check(); err != nil {
			return nil, err
		}
		items = append(items, h.voiceObject(id, base))
	}
	return items, nil
}

func (h *host) voiceMembers() map[string]script.Operation {
	members := map[string]script.Operation{}
	for _, field := range []struct {
		name, description, example string
		read                       func(project.Voice) string
	}{
		{"name", "display name", "Watchkeeper", func(v project.Voice) string { return v.Name }},
		{"direction", "delivery direction", "Clear and dry", func(v project.Voice) string { return v.Direction }},
		{"character", "character notes", "Knows every tide", func(v project.Voice) string { return v.Character }},
		{"provider_voice", "provider voice ID", "synthetic-keeper", func(v project.Voice) string { return v.FishID }},
	} {
		members[field.name] = authoringProperty("voice."+field.name, "Read the voice's "+field.description+".", "string", unitless,
			"report(voice."+field.name+")", func(call *script.Call) (any, error) {
				v := call.Receiver.Data.(voiceView)
				voice, err := v.run.Voice(v.id, v.base, true)
				return field.read(voice), err
			})
		setter := "set_" + field.name
		members[setter] = document(stringMethod(field.name, true, func(call *script.Call) (any, error) {
			v := call.Receiver.Data.(voiceView)
			if v.base {
				return nil, errReadOnlyView
			}
			value := call.Arguments[field.name].(string)
			if _, err := call.ReserveMemory(int64(len(value)) + 256); err != nil {
				return nil, err
			}
			return nil, v.run.SetVoiceField(v.id, field.name, value)
		}), "voice."+setter+"("+field.name+")", "Change the voice's "+field.description+".", "None", unitless,
			authoringSceneExample+"\nvoice."+setter+"("+fmt.Sprintf("%q", field.example)+")", "INVALID_VOICE")
	}
	h.bindVoiceAudio(members)
	members["auditions"] = document(memberProperty(h.voiceAuditions), "voice.auditions",
		"List the ordered audition readings for the voice from oldest to newest.", "list of voice auditions", unitless,
		requiring(`report(`+sampleVoice+`.auditions)`, sampleSetup))
	members["id"] = authoringProperty("voice.id", "Read the voice ID.", "string", unitless, "report(voice.id)",
		func(call *script.Call) (any, error) { return call.Receiver.Data.(voiceView).id, nil })
	return members
}
