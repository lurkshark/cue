package scripthost

import (
	"context"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const editExample = `scene = project.scene("01")`
const editRequired = "Select a performance take at least 100 milliseconds long for scene 01."
const historicalEditRequired = editRequired + " Apply an edit to the scene and replace REVISION with a revision from scene.edit.history()."

type editView struct {
	sceneView
	revision string
	key      string
}

func (e editView) audio(ctx context.Context) (project.ScriptAudio, error) {
	return e.run.SceneEditAudio(ctx, e.key, e.revision, e.base)
}

func (e editView) result() (any, error) {
	return e.run.SceneEditSummary(e.key, e.revision, e.base)
}

func editObject(s sceneView, key, revision string) *script.Object {
	return &script.Object{Type: "scene.edit", Key: project.EditPrefix + key + ":" + revision + fmt.Sprint(s.base), Data: editView{s, revision, key}}
}

func bindSceneEdit(members map[string]script.Operation) {
	members["edit"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		return editObject(view, view.id, ""), nil
	}), "scene.edit", "Read the current performance edit.", "scene edit", unitless,
		requiring(editExample+"\nreport(scene.edit)", editRequired))
	members["set_edit"] = document(authoringMethod([]script.Parameter{parameter("audio", "Audio", false)}, true, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		if view.base {
			return nil, errReadOnlyView
		}
		audio := call.Arguments["audio"].(*script.Object).Data.(audioValue).ScriptAudio
		return nil, view.run.SetSceneEdit(view.id, audio)
	}), "scene.set_edit(audio)", "Stage an immutable edit from the selected performance take, project sounds and silence.", "None", audioUnits,
		requiring(editExample+"\nscene.set_edit(scene.edit.audio.clip(0, 100))", editRequired), "INVALID_PERFORMANCE_EDIT", "TAKE_NOT_FOUND", "SCENE_RETIRED")
	members["remove_edit"] = document(authoringMethod(nil, true, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(sceneView)
		if view.base {
			return nil, errReadOnlyView
		}
		return nil, view.run.RemoveSceneEdit(view.id)
	}), "scene.remove_edit()", "Stage removal of the dialogue or performance edit.", "None", unitless,
		requiring(editExample+"\nscene.remove_edit()", editRequired))
}

func sceneEditType() script.ObjectType {
	members := map[string]script.Operation{
		"audio": document(memberProperty(func(call *script.Call) (any, error) {
			audio, err := call.Receiver.Data.(editView).audio(call.Context)
			if err != nil {
				return nil, err
			}
			return audioObject(audio), nil
		}), "scene.edit.audio", "Read the edit's dry audio, using the selected take if there is no edit.", "Audio", audioUnits,
			requiring(editExample+"\nreport(scene.edit.audio.frames)", editRequired), "TAKE_NOT_FOUND", "STALE_AUDIO_SOURCE"),
		"history": document(authoringMethod(nil, false, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(editView)
			history, err := view.run.SceneEditHistory(view.key, view.base)
			if err != nil {
				return nil, err
			}
			return jsonScriptValue(history)
		}), "scene.edit.history()", "List committed edit revisions and reasons in order, marking the current edit.", "list of dictionaries", unitless,
			requiring(editExample+"\nreport(scene.edit.history())", editRequired)),
		"at": document(stringMethod("revision", false, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(editView)
			revision := call.Arguments["revision"].(string)
			if revision == "" {
				return nil, fmt.Errorf("%w: supply a revision from scene.edit.history()", project.ErrEditMissing)
			}
			if _, err := view.run.SceneEditSummary(view.key, revision, view.base); err != nil {
				return nil, err
			}
			return editObject(view.sceneView, view.key, revision), nil
		}), "scene.edit.at(revision)", "Recall an immutable historical performance edit.", "scene edit", unitless,
			requiring(editExample+"\n"+`report(scene.edit.at("REVISION").audio.frames)`, historicalEditRequired), "EDIT_NOT_FOUND"),
		"remove": document(authoringMethod(nil, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(editView)
			if view.base {
				return nil, errReadOnlyView
			}
			if view.revision != "" {
				return nil, fmt.Errorf("remove the current edit through scene.edit.remove()")
			}
			return nil, view.run.RemoveSceneEdit(view.key)
		}), "scene.edit.remove()", "Stage removal of the current edit and return to the selected take.", "None", unitless,
			requiring(editExample+"\nscene.edit.remove()", editRequired), "SCENE_RETIRED"),
	}
	return withSummary(members, "scene.edit", requiring(editExample+"\nreport(scene.edit.summary())", editRequired))
}

func editTimeMapOperation() script.Operation {
	return document(memberProperty(func(call *script.Call) (any, error) {
		audio := call.Receiver.Data.(audioValue)
		result, err := audio.Recipe.TimeMap()
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(int64(len(result.Spans)) * 384); err != nil {
			return nil, err
		}
		return jsonScriptValue(result)
	}), "Audio.time_map", "Map result spans to their native take or sound spans and mark inserted gaps.", "dictionary of spans",
		"Half-open working and source frame ranges", "report(audio.silence(20).time_map)", "EDIT_MAP_TOO_LARGE")
}

func reviewJoinsOperation() script.Operation {
	return document(authoringMethod([]script.Parameter{parameter("audio", "Audio", false)}, false, func(call *script.Call) (any, error) {
		audio := call.Arguments["audio"].(*script.Object).Data.(audioValue).ScriptAudio
		joins, err := audio.EditJoins()
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(int64(len(joins)) * 300); err != nil {
			return nil, err
		}
		items := make([]any, 0, len(joins))
		for i, join := range joins {
			const margin = 250 * framesPerMS
			from, to := max(0, join.Start-margin), min(audio.Value.Frames(), join.End+margin)
			clip, err := audio.Value.Clip(from, to)
			if err != nil {
				return nil, err
			}
			label := fmt.Sprintf("Join %d at frame %d", i+1, join.Start)
			items = append(items, map[string]any{"label": label, "audio": audioObject(audio.ClipForPlayback(clip, from, to))})
		}
		return items, nil
	}), "review.joins(audio)", "Find a labeled playback excerpt spanning each join in order.", "list of excerpt dictionaries", audioUnits,
		`report(review.joins(audio.concat([audio.silence(50), audio.silence(50)])))`, "EDIT_MAP_TOO_LARGE")
}
