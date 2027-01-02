package scripthost

import (
	"crypto/sha256"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const sampleVoice = `project.voice("keeper")`
const sampleLine = `project.scene("07").line("opening")`
const sampleSetup = "Replace keeper with a voice ID and 07 and opening with a scene and dialogue line ID when used."

func (h *host) bindProductionSamples(members map[string]script.Operation, types map[string]script.ObjectType) {
	members["audition"] = document(script.Operation{
		Parameters: []script.Parameter{
			parameter("voice", "voice", false),
			{Name: "line_or_text", Types: []string{"cue", "string"}},
			parameter("direction", "string", true),
		},
		Invoke: h.productionAudition,
	}, "production.audition(voice, line_or_text, direction=None)", "Compile one directed reading without a generation reference.",
		"request", unitless, requiring(`report(production.audition(`+sampleVoice+`, "The ferry will reach us before dawn.").summary())`, sampleSetup),
		"INVALID_AUDITION_LINE")
	members["test_line"] = document(script.Operation{
		Parameters: []script.Parameter{
			parameter("voice", "voice", false), parameter("line", "cue", false), parameter("term", "string", true),
		},
		Invoke: h.productionLineTest,
	}, "production.test_line(voice, line, term=None)", "Compile an optional pronunciation reading using the voice's permitted reference.",
		"request", unitless, requiring(`report(production.test_line(`+sampleVoice+`, `+sampleLine+`).summary())`,
			sampleSetup+" Apply a permitted generation reference for the voice."),
		"INVALID_AUDITION_LINE", "GENERATION_REFERENCE_REQUIRED", "GENERATION_PERMISSION_REQUIRED", "TEST_TERM_MISSING", "TEST_TERM_AMBIGUOUS")
	types["voice_audition"] = withSummary(map[string]script.Operation{
		"text":      h.auditionTextMember("text", "Read the exact spoken text sent.", func(a project.RoleAudition) string { return a.SpokenLine }),
		"line":      h.auditionTextMember("line", "Read the original canonical line.", func(a project.RoleAudition) string { return a.Line }),
		"direction": h.auditionTextMember("direction", "Read the direction sent.", func(a project.RoleAudition) string { return a.Direction }),
		"state":     h.auditionTextMember("state", "Read the audition's current state.", func(a project.RoleAudition) string { return a.State }),
		"take": document(memberProperty(h.auditionTake), "voice_audition.take", "Access the retained take when one is available.",
			"take or None", unitless, requiring(`report(`+sampleVoice+`.auditions[0].take)`, sampleSetup+" Order an audition for the voice.")),
	}, "voice_audition", requiring(`report(`+sampleVoice+`.auditions[0].summary())`, sampleSetup+" Order an audition for the voice."))
}

func (h *host) auditionTextMember(name, description string, value func(project.RoleAudition) string) script.Operation {
	return document(memberProperty(func(call *script.Call) (any, error) {
		return value(call.Receiver.Data.(voiceAuditionView).RoleAudition), nil
	}), "voice_audition."+name, description, "string", unitless,
		requiring(`report(`+sampleVoice+`.auditions[0].`+name+`)`, sampleSetup+" Order an audition for the voice."))
}

func (h *host) productionAudition(call *script.Call) (any, error) {
	voice := call.Arguments["voice"].(*script.Object).Data.(voiceView)
	var text, scene, cue string
	switch item := call.Arguments["line_or_text"].(type) {
	case string:
		text = item
	case *script.Object:
		line := item.Data.(cueView)
		if line.base != voice.base {
			return nil, fmt.Errorf("choose a voice and line from the same project view")
		}
		scene, cue = line.sceneView.id, line.id
	}
	var direction *string
	if value, ok := call.Arguments["direction"].(string); ok {
		direction = &value
	}
	job, err := voice.run.ProductionAudition(voice.id, text, scene, cue, direction, voice.base, h.requestCompileOptions(call))
	return h.sampleRequest(call, voice.id, "", job, err)
}

func (h *host) productionLineTest(call *script.Call) (any, error) {
	voice := call.Arguments["voice"].(*script.Object).Data.(voiceView)
	line := call.Arguments["line"].(*script.Object).Data.(cueView)
	if line.base != voice.base {
		return nil, fmt.Errorf("choose a voice and line from the same project view")
	}
	scene := line.sceneView.id
	job, err := voice.run.ProductionLineTest(voice.id, scene, line.id, optionalText(call, "term"), voice.base, h.requestCompileOptions(call))
	return h.sampleRequest(call, voice.id, scene, job, err)
}

func (h *host) sampleRequest(call *script.Call, voice, scene string, job project.ProductionJob, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(job.Request.Prompt)) + 256); err != nil {
		return nil, err
	}
	refID := sha256.Sum256([]byte("sample request ref:" + job.Digest))
	ref := fmt.Sprintf("job:%s:%s:%x", job.Job, voice, refID[:16])
	return &script.Object{Type: "request", Key: ref, Data: requestView{job: job, ref: ref, revision: h.id.Revision, scene: scene}}, nil
}

type voiceAuditionView struct {
	project.RoleAudition
	voiceView
}

func (v voiceAuditionView) result() (any, error) { return jsonScriptValue(v.RoleAudition) }

func (h *host) voiceAuditions(call *script.Call) (any, error) {
	view := call.Receiver.Data.(voiceView)
	auditions, err := view.run.VoiceAuditions(view.id, view.base)
	if err != nil {
		return nil, err
	}
	result := make([]any, 0, len(auditions))
	for _, audition := range auditions {
		if _, err := call.ReserveMemory(int64(len(audition.Line)+len(audition.SpokenLine)+len(audition.Direction)) + 256); err != nil {
			return nil, err
		}
		result = append(result, &script.Object{Type: "voice_audition", Key: audition.Job, Data: voiceAuditionView{audition, view}})
	}
	return result, nil
}

func (h *host) auditionTake(call *script.Call) (any, error) {
	view := call.Receiver.Data.(voiceAuditionView)
	if view.Take == "" {
		return nil, nil
	}
	take, err := view.run.Take(view.Take, view.base)
	if err != nil {
		return nil, err
	}
	return h.takeObject(take, view.base), nil
}
