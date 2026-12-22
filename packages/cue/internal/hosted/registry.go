package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type Example struct {
	Args     []string `json:"args"`
	Stdin    string   `json:"stdin,omitempty"`
	Requires string   `json:"requires,omitempty"`
}

type Symbol struct {
	Name        string    `json:"name"`
	Signature   string    `json:"signature"`
	Returns     string    `json:"returns"`
	Description string    `json:"description"`
	Modes       []string  `json:"modes"`
	Units       string    `json:"units,omitempty"`
	Examples    []Example `json:"examples"`
}

type member struct {
	Symbol
	runOnly bool
	get     func(*object) (starlark.Value, error)
}

type family struct {
	name    string
	members []member
}

var families = []family{
	{"project", []member{
		property("title", "string", "The current title answer, or an empty string before it is supplied.", "project.title", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.view().Title), nil
		}),
		revision("project.revision"),
		property("scenes", "list[Scene]", "Active scenes in playback order, including drafts.", "project.scenes", "", projectScenes),
		lookup("scene", "id", "Scene", "Find a scene by bare catalog ID, including a retired scene.",
			"project.scene(project.scenes[0].id) if project.scenes else None", "", projectScene),
		lookup("voice", "id", "Voice", "Find a voice card by bare catalog ID.",
			`project.voice("narrator")`, "Import a voice card with ID narrator.", projectVoice),
		runMember("base", "base", "project", "The immutable starting snapshot.",
			"report(project.base.revision)", "", projectBase),
		property("brief", "Brief", "The working production brief.", "project.brief.title", "", projectBrief),
		runMember("impact", "impact()", "Impact", "Inspect the cumulative effect of staged edits.",
			"report(project.impact().summary())", "", projectImpact),
	}},
	{"Scene", []member{
		identity("[s.id for s in project.scenes]"),
		revision("[s.revision for s in project.scenes]"),
		property("title", "string", "The scene's authored title.", "[s.title for s in project.scenes]", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.data.(project.InspectionScene).Title), nil
		}),
		property("cues", "list[Cue]", "Cues in authored order.", "[s.cues for s in project.scenes]", "", sceneCues),
		property("stale", "bool", "Whether the scene's recorded verdict has lost coverage for its current inputs.",
			"[s.id for s in project.scenes if s.stale]", "", sceneStale),
		lookup("take", "job", "Take | None", "Read the current raw selection. Use performance, or a sound cue ID for a layered sound job.",
			`[s.take("performance") for s in project.scenes]`, "", sceneTake),
		lookup("line", "id", "Line", "Find a dialogue cue by bare ID.",
			`project.scene("01").line("opening")`, "Create scene 01 with a dialogue cue named opening.", sceneLine),
	}},
	{"Cue", []member{
		identity("[c.id for s in project.scenes for c in s.cues]"),
		revision("[c.revision for s in project.scenes for c in s.cues]"),
		property("kind", "string", "The authored cue kind.", "[c.kind for s in project.scenes for c in s.cues]", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.data.(project.Cue).Kind), nil
		}),
		property("start_ms", "int | None", "Authored start on the scene clock, when supplied.",
			"[c.start_ms for s in project.scenes for c in s.cues]", "milliseconds", cueStart),
		property("duration_ms", "int | None", "Authored cue duration, when supplied.",
			"[c.duration_ms for s in project.scenes for c in s.cues]", "milliseconds", cueDuration),
	}},
	{"Voice", []member{
		withPrerequisite(identity(`project.voice("narrator").id`), "Import a voice card with ID narrator."),
		withPrerequisite(revision(`project.voice("narrator").revision`), "Import a voice card with ID narrator."),
		withPrerequisite(property("direction", "string", "Voice direction. Assign a nonblank value to stage a change in cue run.",
			`project.voice("narrator").direction`, "", voiceDirection), "Import a voice card with ID narrator."),
	}},
	{"Brief", []member{
		property("title", "string", "The current working title.", "project.brief.title", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.view().Title), nil
		}),
		withPrerequisite(property("bible", "string", "The frozen or staged long-form Markdown brief.",
			"project.brief.bible", "", func(o *object) (starlark.Value, error) {
				bible, err := o.view().Bible()
				return starlark.String(bible), err
			}), "Freeze the production brief with cue setup."),
		runMember("update", "update(*, title: string = omitted, bible: string = omitted)", "None",
			"Stage a working title or replace the frozen Markdown brief.",
			`project.brief.update(title="Harbor at Night")`, "", briefUpdate),
	}},
	{"Line", []member{
		withPrerequisite(property("text", "string", "The canonical dialogue text.", `project.scene("01").line("opening").text`,
			"", lineText), "Create scene 01 with a dialogue cue named opening."),
		runMember("set_text", "set_text(text: string)", "None", "Stage a change to the line's canonical text.",
			`project.scene("01").line("opening").set_text("The harbor light is on.")`,
			"Create scene 01 with a dialogue cue named opening.", lineSetText),
	}},
	{"Impact", []member{
		runMember("summary", "summary()", "dict", "Return affected scenes, recording dependencies, decisions, and listening work.",
			"report(project.impact().summary())", "", impactSummary),
	}},
	{"Take", []member{
		identity(`[t.id for t in [s.take("performance") for s in project.scenes] if t != None]`),
		revision(`[t.revision for t in [s.take("performance") for s in project.scenes] if t != None]`),
	}},
}

var reportSymbol = Symbol{
	Name: "report", Signature: "report(value, fields: list[string] | tuple[string] | None = None)",
	Returns: "None", Description: "Append a JSON result. Supply fields to project a collection of objects or dictionaries into table rows.",
	Modes: []string{"run"}, Examples: []Example{
		{Args: []string{"run", "-"}, Stdin: "report(project.title)\n"},
		{Args: []string{"run", "-"}, Stdin: "report(project.scenes, fields=[\"id\", \"title\"])\n"},
	},
}

func property(name, returns, description, expression, units string, get func(*object) (starlark.Value, error)) member {
	return member{Symbol: Symbol{
		Name: name, Signature: name, Returns: returns, Description: description, Units: units,
		Modes: []string{"eval", "run"}, Examples: []Example{{Args: []string{"eval", expression}}},
	}, get: get}
}

func runMember(name, signature, returns, description, script, prerequisite string, get func(*object) (starlark.Value, error)) member {
	return member{Symbol: Symbol{
		Name: name, Signature: signature, Returns: returns, Description: description,
		Modes: []string{"run"}, Examples: []Example{{Args: []string{"run", "-"}, Stdin: script + "\n", Requires: prerequisite}},
	}, runOnly: true, get: get}
}

func identity(expression string) member {
	return property("id", "string", "The stable bare catalog ID.", expression, "", func(o *object) (starlark.Value, error) {
		return starlark.String(o.id), nil
	})
}

func revision(expression string) member {
	return property("revision", "string", "The content revision of this value.", expression, "", func(o *object) (starlark.Value, error) {
		return starlark.String(o.revision), nil
	})
}

func lookup(name, parameter, returns, description, expression, prerequisite string, call func(*object, string) (starlark.Value, error)) member {
	m := property(name, returns, description, expression, "", func(o *object) (starlark.Value, error) {
		builtin := starlark.NewBuiltin(o.family+"."+name, func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var selector string
			if err := starlark.UnpackArgs(b.Name(), args, kwargs, parameter, &selector); err != nil {
				return nil, err
			}
			return call(o, selector)
		})
		return builtin, nil
	})
	m.Signature += "(" + parameter + ": string)"
	return withPrerequisite(m, prerequisite)
}

func withPrerequisite(m member, prerequisite string) member {
	m.Examples[0].Requires = prerequisite
	return m
}

func FamilyNames() []string {
	names := make([]string, 0, len(families)+2)
	for _, f := range families {
		names = append(names, f.name)
	}
	return append(names, reportSymbol.Name, "limits")
}

// Symbols returns the whole registry for an empty topic.
func Symbols(topic string) []Symbol {
	var symbols []Symbol
	for _, f := range families {
		for _, m := range f.members {
			symbol := m.Symbol
			symbol.Name = f.name + "." + symbol.Name
			if topic == "" || topic == f.name || topic == symbol.Name {
				symbol.Signature = f.name + "." + symbol.Signature
				symbols = append(symbols, symbol)
			}
		}
	}
	if topic == "" || topic == reportSymbol.Name {
		symbols = append(symbols, reportSymbol)
	}
	return symbols
}
