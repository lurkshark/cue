package evals_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type intakeStrategyRoute struct {
	Via      string
	Provider string
	Supplier string
}

func (r intakeStrategyRoute) providerName() string {
	if r.Via != "" {
		return r.Via
	}
	return r.Provider
}

type intakeStrategy struct {
	ID                    string
	Ref                   string
	Layout                string
	CostBasis             string `json:"cost_basis"`
	ReferenceRequirements string `json:"reference_requirements"`
	Limitations           string
	Guidance              string
	Performance           intakeStrategyRoute
	SFX                   intakeStrategyRoute
	Ambience              intakeStrategyRoute
}

func (s intakeStrategy) versionedID() string {
	if s.ID != "" {
		return s.ID
	}
	return strings.TrimPrefix(s.Ref, "strategy:")
}

func strategySelection(id string) string {
	return "project.set_strategy(" + strconv.Quote(id) + ")"
}

func assertSelectedStrategy(t *testing.T, root, id string) intakeStrategy {
	t.Helper()
	selected := evalValue[intakeStrategy](t, callInNewProcess(t, root, previewTime, "eval", "project.strategy"))
	if selected.versionedID() != id {
		t.Fatalf("selected strategy is %q, want %q", selected.versionedID(), id)
	}
	return selected
}

func Test_CUE_420_BuiltInStrategiesDescribeTheAvailableRoutes(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	catalog := evalAt[[]intakeStrategy](t, root, previewTime, "project.strategies")
	byID := make(map[string]intakeStrategy, len(catalog))
	for _, entry := range catalog {
		byID[entry.versionedID()] = entry
	}
	if len(catalog) != 4 || len(byID) != 4 {
		t.Errorf("expected four distinct available presets, got %+v", catalog)
	}

	for _, tc := range []struct {
		id, layout, provider, supplier string
		voiceLimit                     string
	}{
		{"integrated-scene@2", "integrated", "openrouter", "seed", "3|three"},
		{"layered-scene@2", "layered", "openrouter", "seed", ""},
		{"integrated-fal@1", "integrated", "fal", "bytedance", "6|six"},
		{"layered-fal@1", "layered", "fal", "bytedance", ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			entry, found := byID[tc.id]
			if !found || entry.Layout != tc.layout {
				t.Fatalf("missing %s preset for %q in %+v", tc.layout, tc.id, catalog)
			}
			for name, text := range map[string]string{
				"cost_basis": entry.CostBasis, "reference_requirements": entry.ReferenceRequirements,
				"limitations": entry.Limitations, "guidance": entry.Guidance,
			} {
				if strings.TrimSpace(text) == "" {
					t.Errorf("%s must describe its %s", tc.id, name)
				}
			}
			if tc.voiceLimit != "" {
				count := regexp.MustCompile(`(?i)\b(` + tc.voiceLimit + `)\s+(?:speaking\s+)?voices?\b`)
				if !count.MatchString(entry.ReferenceRequirements) {
					t.Errorf("integrated reference requirements must give the scene voice limit, got %q", entry.ReferenceRequirements)
				}
			}

			_, selection := preview(t, root, previewTime, strategySelection(tc.id))
			if len(selection.Changes) > 0 {
				receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, selection).ID, "Select this preset"))
			}
			selected := assertSelectedStrategy(t, root, tc.id)
			routes := []intakeStrategyRoute{selected.Performance}
			if tc.layout == "layered" {
				routes = []intakeStrategyRoute{selected.SFX, selected.Ambience}
			}
			for _, route := range routes {
				if !strings.EqualFold(route.providerName(), tc.provider) || route.Supplier != tc.supplier {
					t.Errorf("Seed route for %s is %+v, want provider %q and supplier %q", tc.id, route, tc.provider, tc.supplier)
				}
			}
			if tc.layout == "layered" {
				provider := selected.Performance.providerName()
				if !strings.EqualFold(provider, "openrouter") {
					t.Errorf("layered dialogue provider is %q, want OpenRouter", provider)
				}
			}
		})
	}
	for _, id := range []string{"integrated-scene@1", "layered-scene@1"} {
		t.Run(id, func(t *testing.T) {
			scriptFailure(t, callScript(t, root, "", previewTime, "", "run", "-e", strategySelection(id)), "")
		})
	}
}

const integratedDefinition = `{
    "version": 1,
    "layout": "integrated",
    "guidance": "fail('guidance is never evaluated')\n{{not_a_template}}",
    "performance": {
        "adapter": "seed-scene",
        "via": "openrouter",
        "model": "bytedance-seed/seed-audio-1-5",
        "supplier": "seed",
        "template": "Voices: {{cast}}\nCues: {{sounds}}\nDirection: {{notes}}",
    },
}`

const layeredDefinition = `{
    "version": 1,
    "layout": "layered",
    "guidance": "Record conversation separately from effects.",
    "performance": {
        "adapter": "drama",
        "via": "openrouter",
        "model": "fish-audio/drama-3",
        "supplier": "fish-audio",
        "template": "{{direction}}\n{{delivery}}\n{{reading}}",
    },
    "sfx": {
        "adapter": "seed-sound",
        "via": "fal",
        "model": "bytedance/seed-audio-1.5/text-to-audio",
        "supplier": "bytedance",
        "template": "{{seconds}} seconds. {{description}}",
    },
    "ambience": {
        "adapter": "seed-sound",
        "via": "openrouter",
        "model": "bytedance-seed/seed-audio-1-5",
        "supplier": "seed",
        "template": "{{seconds}} seconds. {{description}}",
    },
}`

func addStrategy(id, definition string) string {
	return "project.add_strategy(" + strconv.Quote(id) + ", " + definition + ")"
}

func Test_CUE_421_StrategyRegistrationValidatesEveryRoute(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	for _, tc := range []struct{ name, setup, field string }{
		{"unknown provider", `d["performance"]["via"] = "unknown-provider"`, "via|provider"},
		{"wrong model for provider", `d["performance"]["model"] = "bytedance/seed-audio-1.5/text-to-audio"`, "model"},
		{"unknown supplier", `d["performance"]["supplier"] = "invented"`, "supplier"},
		{"withdrawn supplier", `d["performance"]["supplier"] = "bytedance"`, "supplier"},
		{"missing placeholder", `d["performance"]["template"] = "{{cast}} {{sounds}}"`, "template|notes"},
		{"repeated placeholder", `d["performance"]["template"] += " {{cast}}"`, "template|cast"},
		{"unsupported placeholder", `d["performance"]["template"] += " {{alien}}"`, "template|alien"},
		{"mixed layout", "copy = " + layeredDefinition + "\n" + `d["sfx"] = copy["sfx"]`, "layout|sfx"},
		{"missing drama placeholder", "d = " + layeredDefinition + "\n" + `d["performance"]["template"] = "{{delivery}} {{reading}}"`, "template|direction"},
		{"wrong sound supplier", "d = " + layeredDefinition + "\n" + `d["sfx"]["supplier"] = "seed"`, "supplier"},
		{"repeated sound placeholder", "d = " + layeredDefinition + "\n" + `d["sfx"]["template"] += " {{seconds}}"`, "template|seconds"},
		{"unsupported ambience placeholder", "d = " + layeredDefinition + "\n" + `d["ambience"]["template"] += " {{cast}}"`, "template|cast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := "d = " + integratedDefinition + "\n" + tc.setup + "\n" + addStrategy("custom@1", "d")
			result := callScript(t, root, "", previewTime, "", "run", "-e", code)
			diagnostic := scriptFailure(t, result, "")
			field := regexp.MustCompile(`(?i)\b(?:` + tc.field + `)\b`)
			if !field.MatchString(diagnostic.Subject) && !field.MatchString(diagnostic.Message) {
				t.Errorf("registration should name the field at fault (%s), got %s", tc.field, result.body)
			}
		})
	}
	result := callScript(t, root, "", previewTime, "", "eval", "project.changes")
	if changes := evalValue[[]savedChange](t, result); len(changes) != 0 || result.projectIdentity != initial {
		t.Errorf("invalid registrations changed the project: %s", result.body)
	}

	commitIntake(t, root, addStrategy("custom@1", integratedDefinition), "Accept the valid integrated definition")
	commitIntake(t, root, addStrategy("custom-layered@1", layeredDefinition), "Accept the valid layered definition")
}

func Test_CUE_421_EquivalentRegistrationIsANoopAndVersionsAreImmutable(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	const id = "custom@1"
	code := addStrategy(id, integratedDefinition) + "\n" + strategySelection(id)
	first := commitIntake(t, root, code, "Register and select the custom strategy")
	selected := assertSelectedStrategy(t, root, id)
	const guidance = "fail('guidance is never evaluated')\n{{not_a_template}}"
	if selected.Guidance != guidance {
		t.Errorf("strategy guidance changed: got %q, want %q", selected.Guidance, guidance)
	}

	equivalent := "d = " + integratedDefinition + "\n" +
		`d["performance"] = dict([(key, d["performance"][key]) for key in reversed(d["performance"].keys())])
d = dict([(key, d[key]) for key in reversed(d.keys())])
` + addStrategy(id, "d")
	_, output := preview(t, root, previewTime, equivalent)
	if len(output.Changes) != 0 {
		t.Errorf("repeating the definition with rearranged keys staged changes: %+v", output.Changes)
	}

	different := strings.Replace(integratedDefinition, "guidance is never evaluated", "guidance remains text", 1)
	conflict := callScript(t, root, "", previewTime, "", "run", "-e", addStrategy(id, different))
	assertIntakeNamesField(t, conflict, id)
	result := callScript(t, root, "", previewTime, "", "eval", "project.strategy")
	if still := evalValue[intakeStrategy](t, result); still.versionedID() != id || still.Guidance != guidance ||
		result.projectIdentity != first.projectIdentity {
		t.Errorf("conflicting registration changed the selected strategy or revision: %s", result.body)
	}

	second := commitIntake(t, root, addStrategy("custom@2", different), "Register the amended definition as a new version")
	assertSelectedStrategy(t, root, id)
	catalog := evalAt[[]intakeStrategy](t, root, previewTime, "project.strategies")
	for _, version := range []string{"custom@1", "custom@2"} {
		if !slices.ContainsFunc(catalog, func(s intakeStrategy) bool { return s.versionedID() == version }) {
			t.Errorf("strategy catalog at %q is missing %q", second.Revision, version)
		}
	}
	commitIntake(t, root, strategySelection("custom@2"), "Select the amended definition")
	if got := assertSelectedStrategy(t, root, "custom@2").Guidance; got != strings.Replace(guidance, "guidance is never evaluated", "guidance remains text", 1) {
		t.Errorf("amended strategy has wrong guidance: %q", got)
	}
}

func Test_CUE_420_StrategyChangeRevalidatesAllActiveSceneScripts(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	requireScriptHelp(t, root, "project.add_scene", "write-scenes")
	const setup = `project.set_strategy("integrated-scene@2")
story = project.add_source("story", "A warning bell rings on the quay.")
voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
scene = project.add_scene("01", title="Quay", source=story)
scene.say(voice, "The water is rising.", id="warning")
scene = project.add_scene("02", title="Bell tower", source=story)
scene.say(voice, "Sound the bell.", id="signal")
scene.effect("bell", description="Single heavy bell", id="performance")
`
	first := commitIntake(t, root, setup, "Save both scene scripts")
	const scripts = `[project.scene("01").script.text, project.scene("02").script.text]`
	before := evalAt[[]string](t, root, previewTime, scripts)
	incompatible := callScript(t, root, "", previewTime, "", "run", "-e", strategySelection("layered-scene@2"))
	assertIntakeNamesField(t, incompatible, "performance")
	result := callInNewProcess(t, root, previewTime, "eval", scripts)
	if after := evalValue[[]string](t, result); !slices.Equal(after, before) || result.projectIdentity != first.projectIdentity {
		t.Errorf("the rejected switch changed scripts or revision: %s", result.body)
	}
	assertSelectedStrategy(t, root, "integrated-scene@2")

	commitIntake(t, root, strategySelection("integrated-fal@1"), "Select a strategy compatible with both scripts")
	assertSelectedStrategy(t, root, "integrated-fal@1")
	if after := evalAt[[]string](t, root, previewTime, scripts); !slices.Equal(after, before) {
		t.Errorf("a compatible strategy change rewrote scripts: before %q, after %q", before, after)
	}
}
