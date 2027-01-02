package scripthost

import (
	"errors"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const (
	readyRecordingRequired = "Use a project with a scene ID 01 and a selected strategy. " + namedAudioRequired
	savedTakeRequired      = "Apply a change that adds a take with ID first to scene 01."
	savedSoundRequired     = "Apply a change that adds a sound with ID bell."
)

type takeView struct {
	take     project.Take
	revision string
	base     bool
}

func (v takeView) result() (any, error) {
	take := v.take
	return map[string]any{
		"ref": take.Ref, "revision": v.revision, "id": strings.TrimPrefix(take.Ref, project.TakePrefix),
		"scene": take.Scene, "job": take.Job, "origin": take.Origin, "source_path": take.SourcePath,
		"format": take.Format, "duration_ms": take.DurationMS, "frames": take.Frames,
		"sample_rate": take.SampleRate, "channels": take.Channels,
	}, nil
}

type soundView struct {
	sound    project.Sound
	revision string
	base     bool
}

func (v soundView) result() (any, error) {
	sound := v.sound
	return map[string]any{
		"ref": sound.Ref, "revision": v.revision, "id": strings.TrimPrefix(sound.Ref, project.SoundPrefix),
		"origin": sound.Origin, "duration_ms": sound.DurationMS, "frames": sound.Frames,
		"sample_rate": sound.SampleRate, "channels": sound.Channels,
	}, nil
}

func (h *host) takeObject(take project.Take, base bool) *script.Object {
	revision := take.Revision()
	if revision == "" {
		revision = h.id.Revision
	}
	return &script.Object{Type: "take", Key: take.Ref, Data: takeView{take: take, revision: revision, base: base}}
}

func (h *host) soundObject(sound project.Sound, base bool) *script.Object {
	return &script.Object{Type: "sound", Key: sound.Ref, Data: soundView{sound: sound, revision: h.id.Revision, base: base}}
}

func assetProperty(kind, name, description, returns, units, example, setup string,
	read func(*script.Call) (any, error), codes ...string) script.Operation {
	return document(memberProperty(read), kind+"."+name, description, returns, units, requiring(example, setup), codes...)
}

func (h *host) takeMembers() map[string]script.Operation {
	members := map[string]script.Operation{
		"audio": assetProperty("take", "audio", "Access the take's retained audio.", "Audio", audioUnits,
			`report(project.take("first").audio.frames)`, savedTakeRequired, func(call *script.Call) (any, error) {
				view := call.Receiver.Data.(takeView)
				defer h.pauseAudioClock(call)()
				audio, err := h.changeRun.TakeAudio(view.take, view.base)
				if err != nil {
					return nil, err
				}
				return audioObject(audio), nil
			}, "STALE_AUDIO_SOURCE"),
		"script": assetProperty("take", "script", "Read the full screenplay used for this take.", "string", unitless,
			`report(project.take("first").script)`, savedTakeRequired, func(call *script.Call) (any, error) {
				return call.Receiver.Data.(takeView).take.Script, nil
			}),
		"digest": assetProperty("take", "digest", "Read the SHA-256 digest of the retained original.", "string", unitless,
			`report(project.take("first").digest)`, savedTakeRequired, func(call *script.Call) (any, error) {
				return call.Receiver.Data.(takeView).take.Digest, nil
			}),
		"request": assetProperty("take", "request", "Read the original frozen request when the take has a receipt.", "request or None", unitless,
			`report(project.take("first").request)`, savedTakeRequired, h.takeRequest, "INVALID_RECORDING_RECEIPT"),
	}
	h.bindTakeEvidence(members)
	for _, field := range []string{"ref", "id", "revision", "origin", "source_path", "format", "scene", "job"} {
		members[field] = assetProperty("take", field, "Read the take's "+strings.ReplaceAll(field, "_", " ")+".", "string", unitless,
			`report(project.take("first").`+field+`)`, savedTakeRequired, func(call *script.Call) (any, error) {
				value, _ := call.Receiver.Data.(takeView).result()
				return value.(map[string]any)[field], nil
			})
	}
	return members
}

func (h *host) soundMembers() map[string]script.Operation {
	return map[string]script.Operation{
		"audio": assetProperty("sound", "audio", "Access the stored stereo audio for a sound.", "Audio", audioUnits,
			`report(project.sound("bell").audio.frames)`, savedSoundRequired, func(call *script.Call) (any, error) {
				view := call.Receiver.Data.(soundView)
				defer h.pauseAudioClock(call)()
				audio, err := h.changeRun.SoundAudio(view.sound, view.base)
				if err != nil {
					return nil, err
				}
				return audioObject(audio), nil
			}, "STALE_AUDIO_SOURCE"),
		"ref": assetProperty("sound", "ref", "Read the sound reference.", "string", unitless,
			`report(project.sound("bell").ref)`, savedSoundRequired, func(call *script.Call) (any, error) {
				return call.Receiver.Data.(soundView).sound.Ref, nil
			}),
		"origin": assetProperty("sound", "origin", "Read the sound's file, take or edit provenance.", "dictionary", unitless,
			`report(project.sound("bell").origin)`, savedSoundRequired, func(call *script.Call) (any, error) {
				return jsonScriptValue(call.Receiver.Data.(soundView).sound.Origin)
			}),
	}
}

func (h *host) bindRecordingProject(members map[string]script.Operation) {
	members["take"] = document(stringMethod("id", false, h.lookupTake), "project.take(id)", "Look up a retained take.", "take", unitless,
		requiring(`report(project.take("first"))`, savedTakeRequired), "TAKE_NOT_FOUND")
	members["takes"] = document(memberProperty(h.listTakes), "project.takes", "List retained takes in the order they were added.", "collection of take", unitless, "report(project.takes)")
	members["sound"] = document(stringMethod("id", false, h.lookupSound), "project.sound(id)", "Look up a saved sound.", "sound", unitless,
		requiring(`report(project.sound("bell"))`, savedSoundRequired), "SOUND_NOT_FOUND")
	members["sounds"] = document(memberProperty(h.listSounds), "project.sounds", "List saved sounds in the order they were added.", "collection of sound", unitless, "report(project.sounds)")
	members["add_sound"] = document(authoringMethod([]script.Parameter{
		parameter("id", "string", false), parameter("audio", "Audio", false),
	}, true, h.addSound), "project.add_sound(id, audio)", "Validate audio and stage an independent stereo sound.", "sound", audioUnits,
		requiring(`project.add_sound("bell", files["recording"].audio)`, namedAudioRequired), "SOUND_ID", "SOUND_EXISTS", "SILENT_AUDIO", "STALE_AUDIO_SOURCE")
}

func (h *host) bindRecordingScene(members map[string]script.Operation) {
	members["add_take"] = document(authoringMethod([]script.Parameter{
		parameter("job", "string", false), parameter("audio", "Audio", false), parameter("id", "string", true),
	}, true, h.addTake), "scene.add_take(job, audio, id=None)", "Validate and stage an imported take, preserving a named file's original bytes.", "take", audioUnits,
		requiring(`project.scene("01").add_take("performance", files["recording"].audio, id="first")`, readyRecordingRequired),
		"INVALID_RECORDING_JOB", "SILENT_AUDIO", "TAKE_EXISTS", "TAKE_ID", "STALE_AUDIO_SOURCE", "SCENE_RETIRED")
	members["reuse_take"] = document(authoringMethod([]script.Parameter{
		parameter("job", "string", false), {Name: "take", Types: []string{"take", "string"}}, parameter("id", "string", false),
	}, true, h.reuseTake), "scene.reuse_take(job, take, id)", "Stage a local take from a matching verified recording, supplied as a take or its reference.", "take", audioUnits,
		requiring(`project.scene("02").reuse_take("performance", project.take("first"), id="second")`,
			"Retain a verified take with ID first and prepare scene 02 with a matching performance request."),
		"INVALID_RECORDING_JOB", "INVALID_RECORDING_RECEIPT", "TAKE_NOT_FOUND", "TAKE_EXISTS", "TAKE_ID", "STALE_AUDIO_SOURCE", "SCENE_RETIRED")
	members["select_take"] = document(authoringMethod([]script.Parameter{
		parameter("job", "string", false), parameter("take", "take", false),
	}, true, h.selectTake), "scene.select_take(job, take)", "Stage the selection of a take recorded for this job.", "None", unitless,
		requiring(`project.scene("01").select_take("performance", project.take("first"))`, savedTakeRequired), "INVALID_RECORDING_JOB", "STALE_AUDIO_SOURCE", "SCENE_RETIRED")
	members["take"] = document(stringMethod("job", false, h.selectedTake), "scene.take(job)", "Read the selected take for a recording job.", "take or None", unitless,
		requiring(`report(project.scene("01").take("performance"))`, savedTakeRequired), "INVALID_RECORDING_JOB")
	members["selected_takes"] = document(memberProperty(h.selectedTakes), "scene.selected_takes",
		"List the selected take for each recorded job in job order.", "list of takes", unitless,
		requiring(`report(project.scene("01").selected_takes)`, savedTakeRequired))
}

func (h *host) takeRequest(call *script.Call) (any, error) {
	view := call.Receiver.Data.(takeView)
	job, err := h.changeRun.TakeRequest(view.take, view.base)
	if err != nil || job == nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(job.Request.Prompt)) + 256); err != nil {
		return nil, err
	}
	ref := view.take.Ref + ":request"
	return &script.Object{Type: "request", Key: ref, Data: requestView{job: *job, ref: ref, revision: view.revision, historical: true}}, nil
}

func (h *host) selectedTakes(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	takes, err := view.run.SelectedTakes(view.id, view.base)
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(takes)) * 256); err != nil {
		return nil, err
	}
	items := make([]any, 0, len(takes))
	for _, take := range takes {
		items = append(items, h.takeObject(take, view.base))
	}
	return items, nil
}

func (h *host) selectedTake(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	take, err := view.run.SceneTake(view.id, call.Arguments["job"].(string), view.base)
	if err != nil || take.Ref == "" {
		return nil, err
	}
	return h.takeObject(take, view.base), nil
}

func (h *host) addTake(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	job, id := call.Arguments["job"].(string), optionalText(call, "id")
	audio := call.Arguments["audio"].(*script.Object).Data.(audioValue)
	defer h.pauseAudioClock(call)()
	take, err := view.run.AddTake(call.Context, view.id, job, id, audio.ScriptAudio, &h.audioWork)
	if err != nil {
		return nil, err
	}
	return h.takeObject(take, false), nil
}

func (h *host) selectTake(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	take := call.Arguments["take"].(*script.Object).Data.(takeView).take
	return nil, view.run.SelectTake(view.id, call.Arguments["job"].(string), take)
}

func (h *host) reuseTake(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	source, ok := call.Arguments["take"].(string)
	if !ok {
		source = call.Arguments["take"].(*script.Object).Data.(takeView).take.Ref
	}
	defer h.pauseAudioClock(call)()
	take, err := view.run.ReuseTake(view.id, call.Arguments["job"].(string), source, call.Arguments["id"].(string), h.requestCompileOptions(call))
	if err != nil {
		return nil, err
	}
	return h.takeObject(take, false), nil
}

func (h *host) addSound(call *script.Call) (any, error) {
	view := call.Receiver.Data.(projectView)
	if view.base {
		return nil, errReadOnlyView
	}
	audio := call.Arguments["audio"].(*script.Object).Data.(audioValue)
	defer h.pauseAudioClock(call)()
	sound, err := view.run.AddSound(call.Context, call.Arguments["id"].(string), audio.ScriptAudio, &h.audioWork)
	if err != nil {
		return nil, err
	}
	return h.soundObject(sound, false), nil
}

func (h *host) lookupTake(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	id := call.Arguments["id"].(string)
	take, err := h.changeRun.Take(id, base)
	if errors.Is(err, project.ErrTakeMissing) {
		var available []string
		if scanErr := h.changeRun.VisitTakes(base, false, func(take project.Take) error {
			available = append(available, strings.TrimPrefix(take.Ref, project.TakePrefix))
			return call.Check()
		}); scanErr != nil {
			return nil, scanErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(id, available)}
	}
	if err != nil {
		return nil, err
	}
	return h.takeObject(take, base), nil
}

func (h *host) lookupSound(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	id := call.Arguments["id"].(string)
	sound, err := h.changeRun.Sound(id, base)
	if errors.Is(err, project.ErrSoundMissing) {
		var available []string
		if scanErr := h.changeRun.VisitSounds(base, false, func(sound project.Sound) error {
			available = append(available, strings.TrimPrefix(sound.Ref, project.SoundPrefix))
			return call.Check()
		}); scanErr != nil {
			return nil, scanErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(id, available)}
	}
	if err != nil {
		return nil, err
	}
	return h.soundObject(sound, base), nil
}

func (h *host) listTakes(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	values := []any{}
	err := h.changeRun.VisitTakes(base, true, func(take project.Take) error {
		if _, err := call.ReserveMemory(int64(len(take.Ref)+len(take.Script)+len(take.SourcePath)) + 256); err != nil {
			return err
		}
		values = append(values, h.takeObject(take, base))
		return call.Check()
	})
	return values, err
}

func (h *host) listSounds(call *script.Call) (any, error) {
	base := call.Receiver.Data.(projectView).base
	values := []any{}
	err := h.changeRun.VisitSounds(base, true, func(sound project.Sound) error {
		if _, err := call.ReserveMemory(int64(len(sound.Ref)+len(sound.Origin.Path)) + 192); err != nil {
			return err
		}
		values = append(values, h.soundObject(sound, base))
		return call.Check()
	})
	return values, err
}
