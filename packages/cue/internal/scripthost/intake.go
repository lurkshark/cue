package scripthost

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type briefView struct{ projectView }

func (v briefView) result() (any, error) {
	title, err := v.title()
	if err != nil {
		return nil, err
	}
	missing, err := v.run.BriefMissing(v.base)
	return map[string]any{"ref": "brief", "revision": v.id.Revision, "title": title, "missing": scriptStrings(missing)}, err
}

func (h *host) briefMembers() map[string]script.Operation {
	update := script.Operation{Effect: true, Invoke: h.updateBrief}
	for _, name := range []string{"title", "audience", "treatment", "narrator", "sound"} {
		update.Parameters = append(update.Parameters, script.Parameter{Name: name, Types: []string{"string"}, Optional: true})
	}
	return map[string]script.Operation{
		"update": document(update, "project.brief.update(title=…, audience=…, treatment=…, narrator=…, sound=…)",
			"Stage any supplied brief answers. Omitted answers keep their values.", "None", unitless,
			`project.brief.update(title="A new working title", audience="Adults")`, "INVALID_TITLE", "INVALID_BRIEF_ANSWER"),
		"replace": document(stringMethod("text", true, h.replaceBrief), "project.brief.replace(text)",
			"Stage exact UTF-8 Markdown as the brief text and keep the structured answers.", "None", unitless,
			`project.brief.replace("# The Lantern Room\n\nKeep the ending quiet.")`, "INVALID_BRIEF"),
		"text": document(memberProperty(h.briefText), "project.brief.text",
			"Read the brief as Markdown from its answers or the supplied replacement.", "string", unitless,
			"report(project.brief.text)"),
		"missing": document(memberProperty(func(call *script.Call) (any, error) {
			fields, err := h.changeRun.BriefMissing(call.Receiver.Data.(briefView).base)
			return scriptStrings(fields), err
		}), "project.brief.missing", "List unanswered brief fields in intake order.", "list of strings", unitless,
			"report(project.brief.missing)"),
		"history": document(script.Operation{Invoke: h.briefHistory}, "project.brief.history()",
			"List committed brief versions with their revision and exact text, oldest first.", "list of dictionaries", unitless,
			"report(project.brief.history())"),
	}
}

func (h *host) updateBrief(call *script.Call) (any, error) {
	if call.Receiver.Data.(briefView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	answers := make(map[string]string, len(call.Arguments))
	var size int64
	for field, value := range call.Arguments {
		text := value.(string)
		answers[field] = text
		size += int64(len(text))
	}
	if _, err := call.ReserveMemory(size); err != nil {
		return nil, err
	}
	return nil, h.changeRun.UpdateBrief(answers)
}

func (h *host) replaceBrief(call *script.Call) (any, error) {
	if call.Receiver.Data.(briefView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	text := call.Arguments["text"].(string)
	if _, err := call.ReserveMemory(int64(len(text))); err != nil {
		return nil, err
	}
	return nil, h.changeRun.ReplaceBrief(text)
}

func (h *host) briefText(call *script.Call) (any, error) {
	text, err := h.changeRun.BriefText(call.Receiver.Data.(briefView).base)
	if err != nil {
		return nil, err
	}
	_, err = call.ReserveMemory(int64(len(text)))
	return text, err
}

func (h *host) briefHistory(call *script.Call) (any, error) {
	items := []any{}
	err := h.changeRun.BriefVersions(func(version project.BriefVersion) error {
		if _, err := call.ReserveMemory(int64(len(version.Revision)+len(version.Text)) + 128); err != nil {
			return err
		}
		items = append(items, map[string]any{"revision": version.Revision, "text": version.Text})
		return call.Check()
	})
	return items, err
}

const strategyExample = `project.set_strategy("integrated-scene@2")`
const customStrategyExample = `project.add_strategy("quiet-scene@1", {
    "version": 1,
    "layout": "integrated",
    "guidance": "Keep effects beneath dialogue.",
    "performance": {
        "adapter": "seed-scene",
        "via": "openrouter",
        "model": "bytedance-seed/seed-audio-1-5",
        "supplier": "seed",
        "template": "Cast: {{cast}}\nSounds: {{sounds}}\nDirection: {{notes}}",
    },
})`

func (h *host) bindStrategies(members map[string]script.Operation) {
	members["strategies"] = document(memberProperty(h.strategies), "project.strategies",
		"List the bundled and registered recording strategies.", "collection of strategy", unitless, "report(project.strategies)")
	members["strategy"] = document(memberProperty(h.strategy), "project.strategy",
		"Read the selected recording strategy.", "strategy or None", unitless, strategyExample+"\nreport(project.strategy)")
	members["set_strategy"] = document(stringMethod("id", true, h.setStrategy), "project.set_strategy(id)",
		"Stage a recording strategy and check it against every active scene script.", "None", unitless, strategyExample,
		"INVALID_STRATEGY", "INVALID_RECORDING_JOB")
	add := stringMethod("id", true, h.addStrategy)
	add.Parameters = append(add.Parameters, script.Parameter{Name: "definition", Types: []string{"dict"}})
	members["add_strategy"] = document(add, "project.add_strategy(id, definition)",
		"Stage an immutable strategy definition. Guidance is plain text. Each route template must use its required placeholders once.",
		"strategy", unitless, customStrategyExample, "INVALID_STRATEGY", "STRATEGY_EXISTS")
}

func strategyType() script.ObjectType {
	members := map[string]script.Operation{}
	for _, field := range []struct{ name, description, returns string }{
		{"id", "Read the versioned strategy ID.", "string"},
		{"version", "Read the strategy definition format version.", "integer"},
		{"layout", "Read the integrated or layered recording layout.", "string"},
		{"provider", "Read the dialogue provider.", "string"},
		{"cost_basis", "Read what the providers use to calculate cost.", "string"},
		{"reference_requirements", "Read the requirements for voice references.", "string"},
		{"limitations", "Read the strategy's recording limitations.", "string"},
		{"guidance", "Read the strategy's production guidance.", "string"},
		{"performance", "Read the dialogue or integrated performance route.", "dictionary"},
		{"sfx", "Read the separate effects route, if present.", "dictionary or None"},
		{"ambience", "Read the separate ambience route, if present.", "dictionary or None"},
	} {
		members[field.name] = document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(record)[field.name], nil
		}), "strategy."+field.name, field.description, field.returns, unitless,
			strategyExample+"\nreport(project.strategy."+field.name+")")
	}
	return withSummary(members, "strategy", strategyExample+"\nreport(project.strategy.summary())")
}

func strategyObject(s project.Strategy, revision string) *script.Object {
	summary := record{
		"id": strings.TrimPrefix(s.Ref, project.StrategyPrefix), "version": s.Version, "layout": s.Layout,
		"provider": s.Performance.Via, "cost_basis": s.CostBasis, "reference_requirements": s.ReferenceRequirements,
		"limitations": s.Limitations, "guidance": s.Guidance, "performance": s.Performance.Summary(),
	}
	if s.SFX != nil {
		summary["sfx"] = s.SFX.Summary()
	}
	if s.Ambience != nil {
		summary["ambience"] = s.Ambience.Summary()
	}
	return recordObject("strategy", s.Ref, revision, summary)
}

func (h *host) strategy(call *script.Call) (any, error) {
	s, err := h.changeRun.Strategy(call.Receiver.Data.(projectView).base)
	if err != nil || s.Ref == "" {
		return nil, err
	}
	return strategyObject(s, h.id.Revision), nil
}

func (h *host) strategies(call *script.Call) (any, error) {
	items := []any{}
	err := h.changeRun.Strategies(call.Receiver.Data.(projectView).base, true, func(s project.Strategy) error {
		size := int64(len(s.Ref)+len(s.Guidance)+len(s.CostBasis)+len(s.ReferenceRequirements)+len(s.Limitations)) + 768
		if _, err := call.ReserveMemory(size); err != nil {
			return err
		}
		items = append(items, strategyObject(s, h.id.Revision))
		return call.Check()
	})
	return items, err
}

func (h *host) setStrategy(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	id := call.Arguments["id"].(string)
	err := h.changeRun.SetStrategy(id)
	if errors.Is(err, project.ErrInvalidStrategy) {
		var subject *project.SceneProblem
		if errors.As(err, &subject) && subject.Subject != id {
			return nil, err
		}
		var valid []string
		if listErr := h.changeRun.Strategies(false, false, func(s project.Strategy) error {
			if _, err := call.ReserveMemory(int64(len(s.Ref)) + 64); err != nil {
				return err
			}
			valid = append(valid, strings.TrimPrefix(s.Ref, project.StrategyPrefix))
			return call.Check()
		}); listErr != nil {
			return nil, listErr
		}
		err = &unknownObject{cause: err, suggestions: names.Closest(id, valid)}
	}
	return nil, err
}

func (h *host) addStrategy(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	id := call.Arguments["id"].(string)
	definition, ok := call.Arguments["definition"].(map[string]any)
	if !ok {
		return nil, &InputError{Subject: "definition", Kind: project.ErrInvalidStrategy, Detail: "use string field names"}
	}
	if err := checkStrategyText(definition, "", call.Check); err != nil {
		return nil, err
	}
	body, err := encodeValue(definition, h.limits.MemoryBytes, call.Check)
	if errors.Is(err, ResultLimit) {
		return nil, script.MemoryLimit
	}
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(id)+len(body)) + 768); err != nil {
		return nil, err
	}
	s, err := h.changeRun.AddStrategy(id, body)
	if err != nil {
		return nil, err
	}
	return strategyObject(s, h.id.Revision), nil
}

// JSON replaces invalid UTF-8 in strings, so check the definition before encoding it.
func checkStrategyText(definition map[string]any, prefix string, check func() error) error {
	for key, value := range definition {
		if err := check(); err != nil {
			return err
		}
		field := prefix + key
		if !utf8.ValidString(key) {
			return &InputError{Subject: prefix + "definition", Kind: project.ErrInvalidStrategy, Detail: "field names must be UTF-8"}
		}
		switch value := value.(type) {
		case string:
			if !utf8.ValidString(value) {
				return &InputError{Subject: field, Kind: project.ErrInvalidStrategy, Detail: "use UTF-8 text"}
			}
		case map[string]any:
			if err := checkStrategyText(value, field+".", check); err != nil {
				return err
			}
		case script.Dict:
			return &InputError{Subject: field, Kind: project.ErrInvalidStrategy, Detail: "use string field names"}
		}
	}
	return nil
}
