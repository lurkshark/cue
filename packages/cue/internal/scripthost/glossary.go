package scripthost

import (
	"fmt"

	"github.com/lurkshark/cue/packages/script"
)

type glossaryView struct{ projectView }

func (v glossaryView) result() (any, error) {
	readings, err := v.run.GlossaryReadings(v.base)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(map[string]any{"ref": "glossary", "revision": v.id.Revision, "readings": readings})
}

func glossaryProperty(call *script.Call) (any, error) {
	view := call.Receiver.Data.(projectView)
	return &script.Object{Type: "glossary", Key: call.Receiver.Key, Data: glossaryView{view}}, nil
}

func glossaryType() script.ObjectType {
	members := map[string]script.Operation{
		"readings": document(memberProperty(glossaryReadings), "project.glossary.readings",
			"List the exact terms and their current readings.", "list of readings", unitless, "report(project.glossary.readings)"),
		"find": document(authoringMethod([]script.Parameter{
			parameter("term", "string", false), parameter("also", "list", true),
		}, false, glossaryFind), "project.glossary.find(term, also=[])", "Find each exact use of a phrase or alias in active dialogue.",
			"dictionary with matches, case variants and note history", unitless, `report(project.glossary.find("Lantern", also=["light"]))`, "INVALID_TERM"),
		"suggestions": document(script.Operation{Invoke: glossarySuggestions}, "project.glossary.suggestions()",
			"Suggest likely names and unusual words from active dialogue.", "list of suggestions", unitless, "report(project.glossary.suggestions())"),
		"set": document(authoringMethod([]script.Parameter{
			parameter("term", "string", false), parameter("reading", "string", false),
		}, true, glossaryEdit), "project.glossary.set(term, reading)", "Stage a case-sensitive reading for spoken output.",
			"None", unitless, `project.glossary.set("Port Élan", "Port ay-lahn")`, "INVALID_TERM", "INVALID_READING", "READING_BLOCKED", "RUN_AUTHORITY"),
		"remove": document(stringMethod("term", true, glossaryEdit), "project.glossary.remove(term)", "Stage the removal of an exact term's reading.",
			"None", unitless, `project.glossary.remove("Port Élan")`, "INVALID_TERM", "READING_BLOCKED", "RUN_AUTHORITY"),
		"add_note": document(authoringMethod([]script.Parameter{
			parameter("term", "string", false), parameter("voice", "voice", false),
			parameter("reading", "string", false), parameter("reason", "string", false),
		}, true, glossaryAddNote), "project.glossary.add_note(term, voice, reading, reason)",
			"Record a voice's intentional pronunciation and keep any previous notes.", "None", unitless,
			authoringSceneExample+`
project.glossary.add_note("lantern", voice, "lan-tern", "The keeper uses the quay dialect.")`, "INVALID_TERM", "INVALID_READING", "INVALID_PRONUNCIATION_NOTE", "VOICE_NOT_FOUND"),
	}
	return withSummary(members, "glossary", "report(project.glossary.summary())")
}

func glossaryReadings(call *script.Call) (any, error) {
	view := call.Receiver.Data.(glossaryView)
	readings, err := view.run.GlossaryReadings(view.base)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(readings)
}

func glossarySuggestions(call *script.Call) (any, error) {
	view := call.Receiver.Data.(glossaryView)
	suggestions, err := view.run.GlossarySuggestions(view.base)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(suggestions)
}

func glossaryFind(call *script.Call) (any, error) {
	view := call.Receiver.Data.(glossaryView)
	also, _ := call.Arguments["also"].([]any)
	aliases := make([]string, 0, len(also))
	for _, item := range also {
		alias, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("also must be a list of strings")
		}
		aliases = append(aliases, alias)
	}
	lookup, err := view.run.FindGlossaryTerm(view.base, call.Arguments["term"].(string), aliases)
	if err != nil {
		return nil, err
	}
	return jsonScriptValue(lookup)
}

func glossaryEdit(call *script.Call) (any, error) {
	view := call.Receiver.Data.(glossaryView)
	if view.base {
		return nil, errReadOnlyView
	}
	term := call.Arguments["term"].(string)
	var reading *string
	if value, ok := call.Arguments["reading"].(string); ok {
		reading = &value
	}
	bytes := len(term) + len(optionalText(call, "reading"))
	if _, err := call.ReserveMemory(int64(bytes) + 128); err != nil {
		return nil, err
	}
	return nil, view.run.SetGlossaryReading(term, reading)
}

func glossaryAddNote(call *script.Call) (any, error) {
	view := call.Receiver.Data.(glossaryView)
	if view.base {
		return nil, errReadOnlyView
	}
	voice := call.Arguments["voice"].(*script.Object).Data.(voiceView)
	term, reading, reason := call.Arguments["term"].(string), call.Arguments["reading"].(string), call.Arguments["reason"].(string)
	if _, err := call.ReserveMemory(int64(len(term)+len(reading)+len(reason)) + 256); err != nil {
		return nil, err
	}
	return nil, view.run.AddGlossaryNote(term, voice.id, reading, reason)
}
