package scripthost

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const productionSceneExample = `production.compile(project.scene("07"))`
const productionRequired = "Set a recording strategy and replace 07 with an active scene ID."

type requestView struct {
	job        project.ProductionJob
	ref        string
	revision   string
	scene      string
	historical bool
}

func (v requestView) result() (any, error) {
	out := map[string]any{
		"ref": v.ref, "revision": v.revision, "job": v.job.Job, "action": v.job.Action,
		"provider": v.job.Request.Via, "model": v.job.Request.Model,
	}
	if v.job.Reason != "" {
		out["reason"] = v.job.Reason
	}
	if v.job.EstimateMicros != nil {
		out["estimate_micros"] = *v.job.EstimateMicros
	}
	if guidance := v.job.Request.Guidance(); guidance != "" {
		out["guidance"] = guidance
	}
	if v.job.RequestStatus != "" {
		out["request_status"] = v.job.RequestStatus
	}
	if v.job.RequestTake != "" {
		out["request_take"] = v.job.RequestTake
	}
	if v.job.Attempt != "" {
		out["attempt"] = v.job.Attempt
	}
	return out, nil
}

func (v requestView) productionPrompt() string {
	if v.job.Request.Prompt != "" {
		return v.job.Request.Prompt
	}
	lines := make([]string, 0, len(v.job.Request.Turns))
	for _, turn := range v.job.Request.Turns {
		lines = append(lines, turn.Text)
	}
	return strings.Join(lines, "\n")
}

var requestFields = []struct {
	name, description, returns, units string
	value                             func(requestView) (any, error)
}{
	{"job", "Read the recording job ID.", "string", unitless, func(v requestView) (any, error) { return v.job.Job, nil }},
	{"action", "Read the planned action.", "string", unitless, func(v requestView) (any, error) { return v.job.Action, nil }},
	{"prompt", "Read the model-facing prompt or the directed turns in order.", "string", unitless, func(v requestView) (any, error) { return v.productionPrompt(), nil }},
	{"turns", "Read the directed turns and their provider voice IDs.", "list of turns", unitless, func(v requestView) (any, error) { return jsonScriptValue(v.job.Request.Turns) }},
	{"digest", "Read the request digest used to export the exact model input.", "string", unitless, func(v requestView) (any, error) { return v.job.Digest, nil }},
	{"reason", "Read why a job is blocked or unpriced.", "string", unitless, func(v requestView) (any, error) { return v.job.Reason, nil }},
	{"estimate_micros", "Read the historical estimate when available.", "integer or None", "USD micros", func(v requestView) (any, error) {
		if v.job.EstimateMicros == nil {
			return nil, nil
		}
		return *v.job.EstimateMicros, nil
	}},
	{"references", "Read generation reference slots, voices, and digests.", "list of reference summaries", unitless, func(v requestView) (any, error) {
		return jsonScriptValue(v.job.Request.PromptView().References)
	}},
	{"voice_refs", "Read the digest of each generation reference by voice ID.", "dictionary", unitless, func(v requestView) (any, error) {
		refs := make(map[string]any)
		for _, ref := range v.job.Request.References {
			refs[ref.Voice] = ref.Digest
		}
		return refs, nil
	}},
	{"request_status", "Read the recording match status.", "string", unitless, func(v requestView) (any, error) { return v.job.RequestStatus, nil }},
	{"request_take", "Read the matching take reference.", "string or None", unitless, func(v requestView) (any, error) {
		if v.job.RequestTake == "" {
			return nil, nil
		}
		return v.job.RequestTake, nil
	}},
}

func (v requestView) selectResultField(name string) (any, bool, error) {
	for _, field := range requestFields {
		if field.name == name {
			value, err := field.value(v)
			return value, true, err
		}
	}
	return nil, false, nil
}

func (h *host) bindProduction(types map[string]script.ObjectType) {
	const compileExample = "report(" + productionSceneExample + ")"
	operations := map[string]script.Operation{
		"compile": document(script.Operation{
			Parameters: []script.Parameter{{Name: "scene", Types: []string{"scene"}}},
			Invoke:     h.compileProduction,
		}, "production.compile(scene)", "Inspect the recording requests for a committed or staged scene.", "list of requests", "Estimates in USD micros",
			requiring(compileExample, productionRequired), "SCENE_NOT_FOUND", "SCENE_RETIRED"),
		"plan": document(script.Operation{
			Parameters: []script.Parameter{{Name: "scenes", Optional: true}},
			Invoke:     h.planProduction,
		}, "production.plan(scenes=None)", "Forecast purchases and program length, check reusable recordings, and find pronunciation evidence.", "recording plan", "USD micros and milliseconds",
			requiring("report(production.plan())", "Set a recording strategy and add scenes to the project."), "SCENE_NOT_FOUND"),
	}
	h.bindProductionSamples(operations, types)
	types["production"] = script.ObjectType{Members: operations}
	requestMembers := make(map[string]script.Operation)
	for _, field := range requestFields {
		requestMembers[field.name] = document(memberProperty(func(call *script.Call) (any, error) {
			return field.value(call.Receiver.Data.(requestView))
		}), "request."+field.name, field.description, field.returns, field.units,
			requiring("report("+productionSceneExample+"[0]."+field.name+")", productionRequired))
	}
	types["request"] = withSummary(requestMembers, "request", requiring("report("+productionSceneExample+"[0].summary())", productionRequired))
}

func (h *host) compileProduction(call *script.Call) (any, error) {
	scene := call.Arguments["scene"].(*script.Object).Data.(sceneView)
	jobs, err := scene.run.CompileProduction(scene.id, scene.base, h.requestCompileOptions(call))
	if err != nil {
		return nil, err
	}
	result := make([]any, 0, len(jobs))
	for _, job := range jobs {
		if _, err := call.ReserveMemory(int64(len(job.Request.Prompt)) + 256); err != nil {
			return nil, err
		}
		ref := "job:" + scene.id + ":" + job.Job
		result = append(result, &script.Object{
			Type: "request", Key: ref, Data: requestView{job: job, ref: ref, revision: h.id.Revision, scene: scene.id},
		})
	}
	return result, nil
}

func (h *host) planProduction(call *script.Call) (any, error) {
	var refs []string
	var base bool
	if value := call.Arguments["scenes"]; value != nil {
		items, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("scenes must be a list of scene objects or None")
		}
		refs = make([]string, 0, len(items))
		for i, item := range items {
			object, ok := item.(*script.Object)
			if !ok || object.Type != "scene" {
				return nil, fmt.Errorf("scenes must be a list of scene objects")
			}
			scene := object.Data.(sceneView)
			if i == 0 {
				base = scene.base
			} else if scene.base != base {
				return nil, fmt.Errorf("choose scenes from the same project view")
			}
			refs = append(refs, scene.id)
		}
	}
	plan, err := h.changeRun.PlanProduction(refs, base, h.requestCompileOptions(call))
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(plan)
}

func (h *host) requestCompileOptions(call *script.Call) project.CompileOptions {
	return project.CompileOptions{
		Check:       call.Check,
		DebitFrames: h.audioReadOptions(call, project.ScriptAudio{}).BeforeDecode,
	}
}
