package scripthost

import (
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type renderView struct {
	run *project.ChangeRun
	project.ScriptRender
}

func (v renderView) result() (any, error) {
	return map[string]any{
		"ref": v.Ref, "target": v.Target, "revision": v.Revision,
		"frames": v.Frames, "duration_ms": durationMS(v.Frames), "stale": v.Stale,
	}, nil
}

const renderSetup = "Keep a render with cue render program first."
const renderExample = "r = project.renders[0]\n"

func (h *host) bindRenders(members map[string]script.Operation, types map[string]script.ObjectType) {
	members["renders"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(projectView)
		rows, err := v.run.Renders(v.base)
		if err != nil {
			return nil, err
		}
		results := make([]any, 0, len(rows))
		for _, row := range rows {
			results = append(results, &script.Object{Type: "render", Key: row.Ref, Data: renderView{v.run, row}})
		}
		return results, nil
	}), "project.renders", "List the saved program and scene renders.", "list of render", unitless, "report(project.renders)")
	renderMembers := recordMembers("render", []string{"ref", "stale", "target", "revision", "frames", "duration_ms"})
	renderMembers["ref"] = document(renderMembers["ref"], "render.ref", "Read the saved render reference.", "string", unitless,
		requiring(renderExample+"report(r.ref)", renderSetup))
	renderMembers["stale"] = document(renderMembers["stale"], "render.stale", "Check whether the program or scene inputs have changed since this render.", "bool", unitless,
		requiring(renderExample+"report(r.stale)", renderSetup))
	renderMembers["scenes"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(renderView)
		rows := make([]any, 0, len(v.Scenes))
		for _, s := range v.Scenes {
			levels, err := jsonScriptValue(s.Loudness)
			if err != nil {
				return nil, err
			}
			row := passageRange(s.StartFrame, s.EndFrame)
			row["scene"], row["takes"], row["peak"], row["loudness"] = s.Scene, scriptStrings(s.Takes), s.Peak, levels
			rows = append(rows, row)
		}
		return rows, nil
	}), "render.scenes", "Read the exact retained chapter ranges, levels and takes used.", "list of dictionaries", audioUnits,
		requiring(renderExample+"report(r.scenes)", renderSetup))
	renderMembers["stems"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(renderView)
		return jsonScriptValue(v.Stems)
	}), "render.stems", "Read the stem references for a layered scene render.", "dictionary", audioUnits,
		requiring(renderExample+"report(r.stems)", renderSetup))
	renderMembers["audio"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(renderView)
		defer h.pauseAudioClock(call)()
		audio, err := v.run.RenderAudio(v.ScriptRender)
		if err != nil {
			return nil, err
		}
		return audioObject(audio), nil
	}), "render.audio", "Open the exact retained audio for listening and review.", "Audio", audioUnits,
		requiring(renderExample+"report(r.audio.frames)", renderSetup))
	types["render"] = withSummary(renderMembers, "render", requiring(renderExample+"report(r.summary())", renderSetup))
}
