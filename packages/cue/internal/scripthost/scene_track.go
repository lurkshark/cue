package scripthost

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const trackSetup = "Use a layered scene 01 with a recorded sound cue named bell."
const trackExample = editExample + "\n" + `track = scene.track("bell")` + "\n"

type trackView struct {
	sceneView
	cue, editKey string
}

func (t trackView) result() (any, error) {
	edit, err := t.run.SceneEditSummary(t.editKey, "", t.base)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ref": "track:" + t.id + ":" + t.cue, "cue": t.cue, "revision": edit["revision"], "frames": edit["frames"]}, nil
}

func bindSceneTrack(members map[string]script.Operation) {
	members["track"] = document(authoringMethod([]script.Parameter{{Name: "cue"}}, false, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		var id string
		switch cue := call.Arguments["cue"].(type) {
		case string:
			id = strings.TrimPrefix(cue, project.ScenePrefix+view.id+":cue:")
		case *script.Object:
			if cue.Type == "cue" {
				line := cue.Data.(cueView)
				if line.sceneView.id == view.id && line.base == view.base {
					id = line.id
				}
			}
		}
		key, err := view.run.SceneTrack(view.id, id, view.base)
		if err != nil {
			return nil, err
		}
		return &script.Object{Type: "scene.track", Key: "track:" + key + fmt.Sprint(view.base), Data: trackView{view, id, key}}, nil
	}), "scene.track(cue)", "Access the selected recording and edit of a sound cue by object or ID.", "scene track", unitless,
		requiring(trackExample+"report(track)", trackSetup), "INVALID_RECORDING_JOB")
}

func sceneTrackType() script.ObjectType {
	members := map[string]script.Operation{
		"edit": document(memberProperty(func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(trackView)
			return editObject(view.sceneView, view.editKey, ""), nil
		}), "scene.track.edit", "Read the current edit of this sound recording.", "scene edit", audioUnits,
			requiring(trackExample+"report(track.edit.audio.frames)", trackSetup)),
		"set_edit": document(authoringMethod([]script.Parameter{parameter("audio", "Audio", false)}, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(trackView)
			if view.base {
				return nil, errReadOnlyView
			}
			return nil, view.run.SetSceneEdit(view.editKey, passageAudio(call.Arguments["audio"]))
		}), "scene.track.set_edit(audio)", "Stage an edit of this sound recording.", "None", audioUnits,
			requiring(trackExample+"track.set_edit(track.edit.audio.gain(-3))", trackSetup)),
		"remove_edit": document(authoringMethod(nil, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(trackView)
			if view.base {
				return nil, errReadOnlyView
			}
			return nil, view.run.RemoveSceneEdit(view.editKey)
		}), "scene.track.remove_edit()", "Return this track to its selected recording.", "None", unitless,
			requiring(trackExample+"track.remove_edit()", trackSetup)),
	}
	return withSummary(members, "scene.track", requiring(trackExample+"report(track.summary())", trackSetup))
}

func scenePlacementInput(view sceneView, id string, value any) (*project.ScriptAudio, string, error) {
	if audio, ok := value.(*script.Object); ok {
		switch audio.Type {
		case "Audio":
			return new(passageAudio(audio)), "", nil
		case "scene.track":
			track := audio.Data.(trackView)
			if track.id == view.id && track.base == view.base {
				return nil, track.cue, nil
			}
		}
	}
	return nil, "", project.InvalidPlacement(id, "supply Audio or a track from this scene")
}
