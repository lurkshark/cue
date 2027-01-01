package scripthost

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

// Script objects expose a declared set of members and a public result
// projection. Their Go data is never encoded directly by the result writer.
type scriptObject interface {
	result() any
}

type projectView struct {
	id   project.Identity
	base bool
}

func (v projectView) result() any {
	return map[string]any{"ref": v.id.Project, "revision": v.id.Revision}
}

func (h *host) projectObject(base bool) *script.Object {
	view := projectView{id: h.id, base: base}
	key := h.id.Project
	if base {
		key += ":base"
	}
	return &script.Object{Type: "project", Key: key, Data: view}
}

func memberProperty(invoke func(*script.Call) (any, error)) script.Operation {
	return script.Operation{Property: true, Invoke: invoke}
}

func stringMethod(name string, effect bool, invoke func(*script.Call) (any, error)) script.Operation {
	return script.Operation{Effect: effect, Parameters: []script.Parameter{{Name: name, Types: []string{"string"}}}, Invoke: invoke}
}

func (h *host) types() map[string]script.ObjectType {
	return map[string]script.ObjectType{
		"project": {Members: map[string]script.Operation{
			"title": memberProperty(func(call *script.Call) (any, error) {
				return h.changeRun.Title(call.Receiver.Data.(projectView).base)
			}),
			"revision": memberProperty(func(call *script.Call) (any, error) {
				return call.Receiver.Data.(projectView).id.Revision, nil
			}),
			"base": memberProperty(func(*script.Call) (any, error) {
				return h.projectObject(true), nil
			}),
			"brief": memberProperty(func(call *script.Call) (any, error) {
				return &script.Object{Type: "brief", Key: call.Receiver.Key, Data: call.Receiver.Data}, nil
			}),
			"impact":    {Invoke: h.impact},
			"candidate": stringMethod("label", true, h.candidate),
			"change":    stringMethod("id", false, h.change),
			"changes":   memberProperty(h.changes),
		}},
		"brief": {Members: map[string]script.Operation{
			"update": stringMethod("title", true, h.updateTitle),
		}},
		"change": {Members: recordMembers("id", "label", "impact", "needs", "previews", "expires_at", "state", "receipt")},
	}
}

func (h *host) updateTitle(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	return nil, h.changeRun.UpdateTitle(call.Arguments["title"].(string))
}

func (h *host) impact(call *script.Call) (any, error) {
	impact, err := h.changeRun.Impact(call.Receiver.Data.(projectView).base)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(impact)
}

func (h *host) candidate(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	label := call.Arguments["label"].(string)
	if _, err := call.ReserveMemory(int64(len(label)) + 1024); err != nil {
		return nil, err
	}
	details, err := h.changeRun.Candidate(label)
	if err != nil {
		return nil, err
	}
	return changeObject(details)
}

func (h *host) change(call *script.Call) (any, error) {
	id := call.Arguments["id"].(string)
	details, err := h.changeRun.Change(id, call.Receiver.Data.(projectView).base)
	if err != nil {
		return nil, err
	}
	return changeObject(details)
}

func (h *host) changes(call *script.Call) (any, error) {
	items := []any{}
	err := h.changeRun.Changes(call.Receiver.Data.(projectView).base, func(summary project.ChangeSummary) error {
		if _, err := call.ReserveMemory(int64(len(summary.Label)) + 512); err != nil {
			return err
		}
		items = append(items, &script.Object{
			Type: "change", Key: summary.ID, Data: record{
				"id": summary.ID, "label": summary.Label, "expires_at": summary.ExpiresAt,
				"state": summary.State, "needs": scriptStrings(summary.Needs),
			},
		})
		return call.Check()
	})
	return items, err
}

type record map[string]any

func (r record) result() any { return map[string]any(r) }

func recordMembers(names ...string) map[string]script.Operation {
	members := make(map[string]script.Operation, len(names))
	for _, name := range names {
		members[name] = memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(record)[name], nil
		})
	}
	return members
}

func changeObject(details project.ChangeDetails) (*script.Object, error) {
	impact, err := jsonScriptValue(details.Impact)
	if err != nil {
		return nil, err
	}
	var receipt any
	if details.Receipt != nil {
		r := details.Receipt
		receipt = map[string]any{
			"actor": r.Actor, "reason": r.Reason, "prior_revision": r.PriorRevision, "revision": r.Revision,
		}
	}
	return &script.Object{Type: "change", Key: details.ID, Data: record{
		"id": details.ID, "label": details.Label, "impact": impact,
		"needs": scriptStrings(details.Needs), "previews": scriptStrings(details.Previews),
		"expires_at": details.ExpiresAt, "state": details.State, "receipt": receipt,
	}}, nil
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
