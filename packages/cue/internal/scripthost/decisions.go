package scripthost

import (
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

func (h *host) bindDecisions(members map[string]script.Operation) {
	members["decide"] = document(script.Operation{
		Effect: true,
		Parameters: []script.Parameter{
			{Name: "target", Types: []string{"string"}},
			{Name: "verdict", Types: []string{"string"}},
			{Name: "reason", Types: []string{"string"}},
		},
		Invoke: func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(projectView)
			if view.base {
				return nil, errReadOnlyView
			}
			target, verdict, reason := call.Arguments["target"].(string), call.Arguments["verdict"].(string), call.Arguments["reason"].(string)
			if _, err := call.ReserveMemory(int64(len(target)+len(verdict)+len(reason)) + 512); err != nil {
				return nil, err
			}
			return nil, view.run.StageDecision(target, verdict, reason)
		},
	}, "project.decide(target, verdict, reason)", "Stage the agent's approval, revision request, or note for one unchanged target.", "None", unitless,
		requiring(`project.decide("voice:keeper", "note", "Compare the two delivery styles.")`, "Use a project with voice:keeper."),
		"INVALID_DECISION_TARGET", "APPROVAL_BLOCKED", "RUN_AUTHORITY_REQUIRED")
	members["decisions"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		return decisionValue(view.run.DecisionEvents(view.base))
	}), "project.decisions", "Read the editorial decisions in recorded order.", "list of decisions", "Time in Unix milliseconds", "report(project.decisions)")
	members["approvals"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		return decisionValue(view.run.ApprovalStatuses(view.base))
	}), "project.approvals", "Read approval states for the current project targets.", "list of approval states", unitless, "report(project.approvals)")
}

func decisionValue[T any](value T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(value)
}

func (h *host) decisionHistoryTypes(types map[string]script.ObjectType) {
	for _, item := range []struct{ kind, example, setup string }{
		{"scene", "report(project.scene(\"01\").history())", "Use a project with scene:01."},
		{"script", "report(project.scene(\"01\").script.history())", "Use a project with scene:01."},
		{"take", "report(project.take(\"first\").history())", savedTakeRequired},
		{"voice", "report(project.voice(\"keeper\").history())", "Use a project with voice:keeper."},
	} {
		types[item.kind].Members["history"] = document(script.Operation{Invoke: h.targetHistory},
			item.kind+".history()", "Read this target's edits and editorial decisions in order.", "list of history events", "Time in Unix milliseconds",
			requiring(item.example, item.setup))
	}
	types["change"].Members["history"] = document(script.Operation{Invoke: func(call *script.Call) (any, error) {
		return decisionValue(h.changeRun.ChangeHistory(call.Receiver.Key))
	}}, "change.history()", "Read the saved preview's decisions and apply receipt in order.", "list of history events", unitless,
		requiring("report("+changeLookup+".history())", savedChangeRequired))
	types["scene"].Members["stale"] = document(memberProperty(func(call *script.Call) (any, error) {
		scene := call.Receiver.Data.(sceneView)
		return scene.run.SceneApprovalStale(scene.id, scene.base)
	}), "scene.stale", "Read whether an earlier approval no longer covers the scene, its script, voices, or takes.", "boolean", unitless,
		requiring("report(project.scene(\"01\").stale)", "Use a project with scene:01."))
}

func (h *host) targetHistory(call *script.Call) (any, error) {
	var target string
	var base bool
	switch v := call.Receiver.Data.(type) {
	case voiceView:
		target, base = project.VoicePrefix+v.id, v.base
	case sceneView:
		target, base = project.ScenePrefix+v.id, v.base
	case sceneScriptView:
		target, base = project.ScriptDecisionTarget(v.id), v.base
	case takeView:
		target, base = v.take.Ref, v.base
	}
	return decisionValue(h.changeRun.TargetHistory(target, base))
}
