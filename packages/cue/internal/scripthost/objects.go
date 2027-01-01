package scripthost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

// Script objects expose only their declared members and their chosen summary.
type scriptObject interface {
	result() (any, error)
}

type projectView struct {
	run  *project.ChangeRun
	id   project.Identity
	base bool
	ref  string
}

func (v projectView) title() (string, error) {
	if v.run == nil {
		return "", ErrNoProject
	}
	return v.run.Title(v.base)
}

func (v projectView) result() (any, error) {
	title, err := v.title()
	return map[string]any{"ref": v.ref, "revision": v.id.Revision, "title": title}, err
}

func (h *host) projectObject(base bool) *script.Object {
	ref := h.id.Project
	key := ref
	if base {
		key += ":base"
	}
	return &script.Object{Type: "project", Key: key, Data: projectView{run: h.changeRun, id: h.id, base: base, ref: ref}}
}

func memberProperty(invoke func(*script.Call) (any, error)) script.Operation {
	return script.Operation{Property: true, Invoke: invoke}
}

func stringMethod(name string, effect bool, invoke func(*script.Call) (any, error)) script.Operation {
	return script.Operation{Effect: effect, Parameters: []script.Parameter{{Name: name, Types: []string{"string"}}}, Invoke: invoke}
}

func (h *host) types() map[string]script.ObjectType {
	projectMembers := map[string]script.Operation{
		"title": document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(projectView).title()
		}), "project.title", "Read the working title.", "string", unitless, "report(project.title)"),
		"revision": document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(projectView).id.Revision, nil
		}), "project.revision", "Read the current content revision.", "string", unitless, "report(project.revision)"),
		"base": document(memberProperty(func(*script.Call) (any, error) {
			return h.projectObject(true), nil
		}), "project.base", "Inspect the committed project at the start of this script.", "project", unitless, "report(project.base.title)"),
		"brief": document(memberProperty(func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(projectView)
			return &script.Object{Type: "brief", Key: call.Receiver.Key, Data: briefView{view}}, nil
		}), "project.brief", "Access the production brief.", "brief", unitless, "report(project.brief)"),
		"glossary": document(memberProperty(glossaryProperty), "project.glossary", "Access pronunciation readings and intentional variants.", "glossary", unitless, "report(project.glossary)"),
		"impact":   document(script.Operation{Invoke: h.impact}, "project.impact()", "Describe the impact of the edits staged so far.", "impact", unitless, "report(project.impact())"),
		"candidate": document(stringMethod("label", true, h.candidate), "project.candidate(label)", "Stage a separate change for the current working copy.", "change", "Expiry in Unix milliseconds", `project.brief.update(title="An alternate title")
report(project.candidate("Alternate"))`, "INVALID_TITLE"),
		"change":  document(stringMethod("id", false, h.change), "project.change(id)", "Look up a saved change by its ID.", "change", "Expiry in Unix milliseconds", requiring("report("+changeLookup+")", savedChangeRequired), "CHANGE_NOT_FOUND"),
		"changes": document(memberProperty(h.changes), "project.changes", "List saved changes in the order they were created.", "collection of change", "Expiry in Unix milliseconds", "report(project.changes)"),
	}
	h.bindAssets(projectMembers)
	h.bindStrategies(projectMembers)
	h.bindAuthoring(projectMembers)
	h.bindRecordingProject(projectMembers)
	h.bindListeningProject(projectMembers)
	h.bindIssues(projectMembers)
	h.bindDecisions(projectMembers)
	changeMembers := map[string]script.Operation{
		"id":         changeProperty("id", "Read the saved change ID.", "string", unitless),
		"label":      changeProperty("label", "Read the label attached to the change.", "string", unitless),
		"impact":     changeProperty("impact", "Read the previewed impact of the change.", "impact", unitless),
		"needs":      changeProperty("needs", "List the prerequisites of this change.", "list of strings", unitless),
		"decisions":  changeProperty("decisions", "List the editorial decisions staged in this change.", "list of decisions", unitless),
		"previews":   changeProperty("previews", "List the available previews of this change.", "list of strings", unitless),
		"expires_at": changeProperty("expires_at", "Read when a pending change expires.", "integer", "Unix milliseconds"),
		"state":      changeProperty("state", "Read whether the change is pending, applied, retired or expired.", "string", unitless),
		"receipt":    changeProperty("receipt", "Read the first apply receipt, if the change was applied.", "dictionary or None", unitless),
	}
	types := map[string]script.ObjectType{
		"project":    withSummary(projectMembers, "project", "report(project.summary())"),
		"brief":      withSummary(h.briefMembers(), "brief", "report(project.brief.summary())"),
		"glossary":   glossaryType(),
		"strategy":   strategyType(),
		"change":     withSummary(changeMembers, "change", requiring("report("+changeLookup+".summary())", savedChangeRequired)),
		"collection": withSummary(map[string]script.Operation{}, "collection", `report(project.changes.summary(fields=["label", "state"]))`),
		"impact":     withSummary(map[string]script.Operation{}, "impact", "report(project.impact().summary())"),
		"page":       {},
		"source":     withSummary(h.sourceMembers(), "source", sourceExample+"\nreport(story.summary())"),
		"recipe": withSummary(map[string]script.Operation{
			"description": document(memberProperty(func(call *script.Call) (any, error) {
				return call.Receiver.Data.(recipeView).description()
			}), "recipe.description", "Read the description declared in the recipe header.", "string", unitless,
				recipeExample+"\nreport(recipe.description)"),
		}, "recipe", recipeExample+"\nreport(recipe.summary())"),
		"file": withSummary(h.fileMembers(), "file", requiring(`report(files["story"].summary())`,
			"Pass a file with --file story=PATH, replacing PATH with its path.")),
	}
	h.authoringTypes(types)
	h.audioTypes(types)
	h.voiceAudioTypes(types)
	h.mixTypes(types)
	types["review"] = h.reviewType()
	types["transcript"] = h.transcriptType()
	types["scene.edit"] = sceneEditType()
	types["scene.track"] = sceneTrackType()
	types["gap"] = gapType()
	h.decisionHistoryTypes(types)
	types["issue"] = h.issueType()
	types["candidate"] = h.candidateType()
	types["change"].Members["listen"] = h.programCandidateListen()
	h.bindProgram(projectMembers, types)
	h.bindProduction(types)
	h.bindOrders(projectMembers, types)
	h.bindRenders(projectMembers, types)
	h.bindDeliveries(projectMembers, types)
	bindSoundIssueMembers(types)
	return types
}

func (h *host) impact(call *script.Call) (any, error) {
	impact, err := h.changeRun.Impact(call.Receiver.Data.(projectView).base)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(impact)
}

func impactResult(impact project.ImpactSummary) project.ImpactSummary {
	recordings := append([]project.ImpactRecording{}, impact.Recordings...)
	for i := range recordings {
		recordings[i].BeforeRequestDigest = ""
		recordings[i].AfterRequestDigest = ""
	}
	impact.Recordings = recordings
	return impact
}

func (h *host) candidate(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	label := call.Arguments["label"].(string)
	if _, err := call.ReserveMemory(int64(len(label)) + 1024); err != nil {
		return nil, err
	}
	program, err := h.changeRun.Program(false)
	if err != nil {
		return nil, err
	}
	details, err := h.changeRun.Candidate(label)
	if err != nil {
		return nil, err
	}
	obj, err := changeObject(details, h.id.Revision)
	if err != nil {
		return nil, err
	}
	view := obj.Data.(changeView)
	view.program = &program
	obj.Data = view
	return obj, nil
}

func (h *host) change(call *script.Call) (any, error) {
	id := call.Arguments["id"].(string)
	base := call.Receiver.Data.(projectView).base
	details, err := h.changeRun.Change(id, base)
	if errors.Is(err, project.ErrChangeNotFound) {
		var valid []string
		listErr := h.changeRun.ChangeIDs(base, func(id string) error {
			if _, err := call.ReserveMemory(int64(len(id)) + 64); err != nil {
				return err
			}
			valid = append(valid, id)
			return call.Check()
		})
		if listErr != nil {
			return nil, listErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(id, valid)}
	}
	if err != nil {
		return nil, err
	}
	return changeObject(details, h.id.Revision)
}

type unknownObject struct {
	cause       error
	suggestions []string
}

func (e *unknownObject) Error() string         { return e.cause.Error() }
func (e *unknownObject) Unwrap() error         { return e.cause }
func (e *unknownObject) Suggestions() []string { return e.suggestions }

func (h *host) changes(call *script.Call) (any, error) {
	items := []any{}
	err := h.changeRun.Changes(call.Receiver.Data.(projectView).base, func(summary project.ChangeSummary) error {
		if _, err := call.ReserveMemory(int64(len(summary.Label)) + 640); err != nil {
			return err
		}
		row := changeRecord(summary.ID, summary.Label, summary.State, summary.ExpiresAt, summary.Needs)
		row["expires_at"] = summary.ExpiresAt // CUE-398 retains this collection field.
		items = append(items, recordObject("change", summary.ID, h.id.Revision, row))
		return call.Check()
	})
	return items, err
}

type record map[string]any

func (r record) result() (any, error) { return map[string]any(r), nil }

// recordObject creates an object with an explicit summary and stable identity.
func recordObject(kind, ref, revision string, fields record) *script.Object {
	fields["ref"], fields["revision"] = ref, revision
	return &script.Object{Type: kind, Key: ref, Data: fields}
}

func changeProperty(name, description, returns, units string) script.Operation {
	return document(memberProperty(func(call *script.Call) (any, error) {
		var fields record
		switch view := call.Receiver.Data.(type) {
		case record:
			fields = view
		case changeView:
			if name == "receipt" {
				return view.receipt, nil
			}
			if name == "impact" {
				return view.impact, nil
			}
			fields = view.record
		}
		if name == "expires_at" {
			return fields["expires_at_ms"], nil
		}
		return fields[name], nil
	}), "change."+name, description, returns, units, requiring("report("+changeLookup+"."+name+")", savedChangeRequired))
}

func changeRecord(id, label, state string, expiresAt int64, needs []string) record {
	return record{"id": id, "label": label, "state": state, "expires_at_ms": expiresAt, "needs": scriptStrings(needs)}
}

type changeView struct {
	record
	receipt any
	impact  any
	program *project.ScriptProgram
}

func changeObject(details project.ChangeDetails, revision string) (*script.Object, error) {
	impact, err := jsonScriptValue(impactResult(details.Impact))
	if err != nil {
		return nil, err
	}
	fullImpact, err := jsonScriptValue(details.Impact)
	if err != nil {
		return nil, err
	}
	var receipt, summaryReceipt any
	if details.Receipt != nil {
		receipt, err = jsonScriptValue(details.Receipt)
		if err != nil {
			return nil, err
		}
		r := details.Receipt
		summaryReceipt = map[string]any{
			"actor": r.Actor, "reason": r.Reason, "prior_revision": r.PriorRevision, "revision": r.Revision,
		}
	}
	fields := changeRecord(details.ID, details.Label, details.State, details.ExpiresAt, details.Needs)
	decisions, err := jsonScriptValue(details.Decisions)
	if err != nil {
		return nil, err
	}
	fields["decisions"] = decisions
	fields["impact"], fields["previews"], fields["receipt"] = impact, scriptStrings(details.Previews), summaryReceipt
	fields["ref"], fields["revision"] = details.ID, revision
	return &script.Object{Type: "change", Key: details.ID, Data: changeView{record: fields, receipt: receipt, impact: fullImpact}}, nil
}

func scriptStrings(values []string) []any {
	items := make([]any, len(values))
	for i, value := range values {
		items[i] = value
	}
	return items
}

func jsonScriptValue(value any) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var result any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	return scriptNumbers(result)
}

func scriptNumbers(value any) (any, error) {
	switch item := value.(type) {
	case json.Number:
		if integer, err := item.Int64(); err == nil {
			return integer, nil
		}
		return item.Float64()
	case []any:
		for i, child := range item {
			converted, err := scriptNumbers(child)
			if err != nil {
				return nil, err
			}
			item[i] = converted
		}
	case map[string]any:
		for key, child := range item {
			converted, err := scriptNumbers(child)
			if err != nil {
				return nil, err
			}
			item[key] = converted
		}
	}
	return value, nil
}
