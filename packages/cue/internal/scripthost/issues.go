package scripthost

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const issueSetup = "Use a scene 01 with a selected performance at least 40 ms long."
const issueExample = editExample + "\n" + `issue = scene.add_issue(id="entrance", audio=scene.take("performance").audio, start_ms=10, end_ms=40, expected="A quiet entrance", observed="A sharp attack")`
const savedIssueSetup = issueSetup + " Apply the change staged by the scene.add_issue example."
const issueLookup = `project.issue("entrance")`

type issueView struct {
	run  *project.ChangeRun
	id   string
	base bool
}

func (v issueView) result() (any, error) {
	guidance, err := v.guidance()
	if err != nil {
		return nil, err
	}
	value, err := jsonScriptValue(guidance)
	if err != nil {
		return nil, err
	}
	summary := value.(map[string]any)
	summary["ref"] = project.IssuePrefix + guidance.ID
	summary["revision"] = guidance.IssueVersion
	summary["source_ref"] = guidance.Ref
	omitResultDigests(summary)
	return summary, nil
}

func (v issueView) guidance() (project.IssueGuidance, error) {
	issue, err := v.run.Issue(v.id, v.base)
	if err != nil {
		return project.IssueGuidance{}, err
	}
	return v.run.IssueGuidance(issue)
}

func issueObject(run *project.ChangeRun, issue project.Issue, base bool) *script.Object {
	return &script.Object{Type: "issue", Key: project.IssuePrefix + issue.ID + fmt.Sprint(base), Data: issueView{run, issue.ID, base}}
}

func (h *host) bindIssues(members map[string]script.Operation) {
	members["issue"] = document(stringMethod("id", false, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		id := strings.TrimPrefix(call.Arguments["id"].(string), project.IssuePrefix)
		issue, err := view.run.Issue(id, view.base)
		if err != nil {
			return nil, err
		}
		return issueObject(view.run, issue, view.base), nil
	}), "project.issue(id)", "Look up a saved issue by ID.", "issue", unitless, requiring("report("+issueLookup+")", savedIssueSetup), "ISSUE_NOT_FOUND")
	members["issues"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		items, err := view.run.Issues(view.base)
		if err != nil {
			return nil, err
		}
		if _, err := call.ReserveMemory(128 * int64(len(items))); err != nil {
			return nil, err
		}
		result := make([]any, 0, len(items))
		for _, item := range items {
			result = append(result, issueObject(view.run, item, view.base))
		}
		return result, nil
	}), "project.issues", "List reported issues in filing order.", "collection of issues", unitless, "report(project.issues)")
}

func (h *host) bindSceneIssues(members map[string]script.Operation) {
	members["add_issue"] = document(authoringMethod([]script.Parameter{
		parameter("id", "string", false), parameter("audio", "Audio", false), timeParameter("start_ms", false), timeParameter("end_ms", false),
		parameter("expected", "string", false), parameter("observed", "string", false), {Name: "remedies", Optional: true, Types: []string{"list", "dict"}},
		parameter("recommend", "string", true), {Name: "significant", Optional: true, Types: []string{"list"}}, parameter("supersedes", "string", true),
	}, true, h.addIssue), "scene.add_issue(id, audio, start_ms, end_ms, expected, observed, remedies=None, recommend=None, significant=None, supersedes=None)",
		"Stage a report with exact retained audio, an interval, and possible remedies.", "issue", audioUnits, requiring(issueExample, issueSetup),
		"INVALID_ISSUE", "ISSUE_RANGE", "ISSUE_REMEDY", "ISSUE_CONFLICT", "ISSUE_SUPERSESSION")
	members["candidate"] = document(authoringMethod([]script.Parameter{
		parameter("label", "string", false), parameter("edit", "Audio", false), {Name: "issue", Optional: true, Types: []string{"string", "issue"}},
	}, true, h.sceneCandidate), "scene.candidate(label, edit, issue=None)", "Save an independent scene edit with a frozen mix for audition.", "candidate",
		audioUnits, requiring(editExample+"\n"+`candidate = scene.candidate("Softer", edit=scene.edit.audio.gain(-3), issue="entrance")
candidate.listen(10, 40)`, savedIssueSetup+" Choose edit and apply the choice first."), "ISSUE_REMEDY_REQUIRED", "INVALID_PERFORMANCE_EDIT")
}

func (h *host) addIssue(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	id := call.Arguments["id"].(string)
	start, err := integerArg(call, "start_ms", id, 0)
	if err != nil {
		return nil, err
	}
	end, err := integerArg(call, "end_ms", id, 0)
	if err != nil {
		return nil, err
	}
	report := project.ScriptIssueReport{
		ID: id, Expected: call.Arguments["expected"].(string), Observed: call.Arguments["observed"].(string),
		Recommendation: optionalText(call, "recommend"), Supersedes: optionalText(call, "supersedes"), StartMS: start, EndMS: end,
	}
	switch remedies := call.Arguments["remedies"].(type) {
	case []any:
		report.Remedies = make([]project.IssueRemedy, 0, len(remedies))
		for _, item := range remedies {
			name, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("remedies must be names")
			}
			report.Remedies = append(report.Remedies, project.IssueRemedy{Action: name})
		}
	case map[string]any:
		report.Remedies = make([]project.IssueRemedy, 0, len(remedies))
		for _, name := range []string{"edit", "regenerate", "accept"} {
			if item, found := remedies[name]; found {
				reason, ok := item.(string)
				if !ok || strings.TrimSpace(reason) == "" {
					return nil, fmt.Errorf("give remedy %q a nonblank reason", name)
				}
				report.Remedies = append(report.Remedies, project.IssueRemedy{Action: name, Rationale: reason})
			}
		}
		if len(report.Remedies) != len(remedies) {
			return nil, fmt.Errorf("use edit, regenerate, or accept as remedy names")
		}
	}
	significant, _ := call.Arguments["significant"].([]any)
	for _, item := range significant {
		name, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("significant must be remedy names")
		}
		report.Significant = append(report.Significant, name)
	}
	issue, err := view.run.FileScriptIssue(view.id, passageAudio(call.Arguments["audio"]), report)
	if err != nil {
		return nil, err
	}
	return issueObject(view.run, issue, false), nil
}

func (h *host) issueType() script.ObjectType {
	members := map[string]script.Operation{
		"audio": document(memberProperty(func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(issueView)
			issue, err := view.run.Issue(view.id, view.base)
			if err != nil {
				return nil, err
			}
			defer h.pauseAudioClock(call)()
			audio, err := view.run.IssueAudio(issue, view.base, h.audioReadOptions(call, project.ScriptAudio{}))
			if err != nil {
				return nil, err
			}
			return audioObject(audio), nil
		}), "issue.audio", "Read the exact reported audio range.", "Audio", audioUnits, requiring("listen("+issueLookup+".audio)", savedIssueSetup), "STALE_AUDIO_SOURCE"),
		"choose": document(authoringMethod([]script.Parameter{parameter("remedy", "string", false), parameter("reason", "string", false)}, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(issueView)
			if view.base {
				return nil, errReadOnlyView
			}
			_, err := view.run.ChooseIssue(view.id, call.Arguments["remedy"].(string), call.Arguments["reason"].(string))
			return nil, err
		}), "issue.choose(remedy, reason)", "Stage the agent's remedy choice under the current policy.", "None", unitless,
			requiring(issueLookup+`.choose("edit", reason="Keep the surrounding performance")`, savedIssueSetup+" Use delegated policy."), "ISSUE_AUTHORITY", "ISSUE_REMEDY", "REASON_REQUIRED"),
		"verify": document(authoringMethod([]script.Parameter{parameter("outcome", "string", false), timeParameter("start_ms", false), timeParameter("end_ms", false),
			parameter("evidence", "string", false), parameter("audio", "Audio", true)}, true, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(issueView)
			if view.base {
				return nil, errReadOnlyView
			}
			start, err := integerArg(call, "start_ms", view.id, 0)
			if err != nil {
				return nil, err
			}
			end, err := integerArg(call, "end_ms", view.id, 0)
			if err != nil {
				return nil, err
			}
			check := project.IssueVerification{Outcome: call.Arguments["outcome"].(string), StartMS: start, EndMS: end, Evidence: call.Arguments["evidence"].(string)}
			if arg := call.Arguments["audio"]; arg != nil {
				check.Ref, check.AudioSHA256 = passageAudio(arg).VerificationSource()
			}
			_, err = view.run.CheckIssue(view.id, check)
			return nil, err
		}), "issue.verify(outcome, start_ms, end_ms, evidence, audio=None)", "Stage a passing or failing check on the committed result's clock.", "None", audioUnits,
			requiring(issueLookup+`.verify("pass", start_ms=10, end_ms=40, evidence="The entrance sounds natural.")`, savedIssueSetup+" Choose accept and apply that choice first."), "ISSUE_VERIFICATION", "ISSUE_CLOSED"),
	}
	for _, name := range []string{"id", "ref", "revision", "source_ref", "state", "remedies", "recommendation", "check_range"} {
		members[name] = document(memberProperty(func(call *script.Call) (any, error) {
			value, err := call.Receiver.Data.(issueView).result()
			if err != nil {
				return nil, err
			}
			return value.(map[string]any)[name], nil
		}), "issue."+name, "Read the issue's "+name+".", "value", unitless, requiring("report("+issueLookup+"."+name+")", savedIssueSetup))
	}
	for _, field := range []struct {
		name string
		read func(project.IssueGuidance) any
	}{
		{"resolution", func(g project.IssueGuidance) any { return g.Resolution }},
		{"verification", func(g project.IssueGuidance) any { return g.Verification }},
		{"history", func(g project.IssueGuidance) any { return g.History }},
	} {
		members[field.name] = document(memberProperty(func(call *script.Call) (any, error) {
			guidance, err := call.Receiver.Data.(issueView).guidance()
			if err != nil {
				return nil, err
			}
			return jsonScriptValue(field.read(guidance))
		}), "issue."+field.name, "Read the issue's "+field.name+".", "value", unitless, requiring("report("+issueLookup+"."+field.name+")", savedIssueSetup))
	}
	return withSummary(members, "issue", requiring("report("+issueLookup+".summary())", savedIssueSetup))
}

type sceneCandidateView struct{ project.SceneCandidate }

func (v sceneCandidateView) result() (any, error) {
	return map[string]any{"id": v.ID, "label": v.Label}, nil
}

func (h *host) sceneCandidate(call *script.Call) (any, error) {
	view := call.Receiver.Data.(sceneView)
	if view.base {
		return nil, errReadOnlyView
	}
	label := call.Arguments["label"].(string)
	if _, err := call.ReserveMemory(int64(len(label)) + 1024); err != nil {
		return nil, err
	}
	candidate, err := view.run.SceneCandidate(view.id, label, passageAudio(call.Arguments["edit"]), issueArgument(call))
	if err != nil {
		return nil, err
	}
	return &script.Object{Type: "candidate", Key: candidate.ID, Data: sceneCandidateView{candidate}}, nil
}

func (h *host) candidateType() script.ObjectType {
	return script.ObjectType{Members: map[string]script.Operation{
		"listen": document(authoringMethod([]script.Parameter{timeParameter("start_ms", false), timeParameter("end_ms", false)}, true, func(call *script.Call) (any, error) {
			candidate := call.Receiver.Data.(sceneCandidateView).SceneCandidate
			start, err := integerArg(call, "start_ms", candidate.ID, 0)
			if err != nil {
				return nil, err
			}
			end, err := integerArg(call, "end_ms", candidate.ID, 0)
			if err != nil {
				return nil, err
			}
			defer h.pauseAudioClock(call)()
			audio, err := candidate.Audio(start, end, h.audioReadOptions(call, project.ScriptAudio{}))
			if err != nil {
				return nil, err
			}
			return nil, h.listenAudio(call, audio, candidate.Label, candidate.ID)
		}), "candidate.listen(start_ms, end_ms)", "Listen to a range on this candidate's own mix clock.", "None", audioUnits,
			requiring(editExample+"\n"+`scene.candidate("Softer", edit=scene.edit.audio.gain(-3)).listen(10, 40)`, issueSetup), "PLAYBACK_RANGE", "PLAYBACK_STORE_FAILED"),
	}}
}

func issueArgument(call *script.Call) string {
	switch arg := call.Arguments["issue"].(type) {
	case string:
		return arg
	case *script.Object:
		return arg.Data.(issueView).id
	}
	return ""
}

func bindSoundIssueMembers(types map[string]script.ObjectType) {
	for kind, names := range map[string][]string{
		"scene":       {"set_edit", "remove_edit", "add_take", "select_take", "place", "add_envelope", "add_gap", "suggest_mix"},
		"scene.edit":  {"remove"},
		"scene.track": {"set_edit", "remove_edit"},
		"placement":   {"set_gain", "adjust_gain", "set_audio", "set_position", "confirm_timing", "remove"},
		"envelope":    {"set", "confirm_timing", "remove"},
		"gap":         {"set_ms", "set_hold", "move", "remove"},
	} {
		members := types[kind].Members
		for _, name := range names {
			operation, ok := members[name]
			if !ok {
				continue
			}
			invoke := operation.Invoke
			operation.Parameters = append(append([]script.Parameter{}, operation.Parameters...), script.Parameter{Name: "issue", Optional: true, Types: []string{"string", "issue"}})
			at := strings.LastIndex(operation.Signature, ")")
			if at >= 0 {
				separator := ", "
				if at > 0 && operation.Signature[at-1] == '(' {
					separator = ""
				}
				operation.Signature = operation.Signature[:at] + separator + "issue=None" + operation.Signature[at:]
			}
			operation.ErrorCodes = append(operation.ErrorCodes, "ISSUE_REMEDY_REQUIRED")
			operation.Invoke = func(call *script.Call) (any, error) {
				var view sceneView
				var job string
				switch receiver := call.Receiver.Data.(type) {
				case sceneView:
					view = receiver
				case editView:
					view = receiver.sceneView
				case trackView:
					view = receiver.sceneView
				case timedMixView:
					view = receiver.sceneView
				case gapView:
					view = receiver.sceneView
				}
				if view.base {
					return nil, errReadOnlyView
				}
				if name == "add_take" || name == "select_take" {
					job, _ = call.Arguments["job"].(string)
				}
				var value any
				err := view.run.SoundChange(view.id, issueArgument(call), name, job, func() (string, error) {
					var err error
					value, err = invoke(call)
					if err != nil {
						return "", err
					}
					if name == "add_take" {
						return value.(*script.Object).Data.(takeView).take.Ref, nil
					}
					if name == "select_take" {
						take, err := view.run.SceneTake(view.id, job, false)
						return take.Ref, err
					}
					return "", nil
				})
				return value, err
			}
			members[name] = operation
		}
	}
}
