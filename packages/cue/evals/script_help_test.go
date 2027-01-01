package evals_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

type operationHelp struct {
	Signature  string
	Returns    json.RawMessage
	Units      json.RawMessage
	Effects    json.RawMessage
	ErrorCodes []string `json:"error_codes"`
	Example    string
	Requires   json.RawMessage
}

func Test_CUE_399_OperationHelpExplainsAndDemonstratesScriptAPI(t *testing.T) {
	t.Chdir(t.TempDir())
	root := t.TempDir()
	initProject(t, root)
	// Include properties and inherited summaries as well as callable globals.
	operations := []string{
		"report", "page",
		"project.title", "project.revision", "project.base", "project.brief",
		"project.candidate", "project.change", "project.changes", "project.impact", "project.summary",
		"brief.update", "brief.summary",
		"change.id", "change.label", "change.impact", "change.needs", "change.previews",
		"change.expires_at", "change.state", "change.receipt", "change.summary",
		"collection.summary", "impact.summary",
	}
	parameters := map[string][]string{
		"report": {"value", "fields"}, "page": {"id"}, "project.change": {"id"},
		"project.candidate": {"label"}, "brief.update": {"title"},
		"project.summary": {"fields"}, "collection.summary": {"fields"}, "impact.summary": {"fields"},
	}
	for _, name := range operations {
		t.Run(name, func(t *testing.T) {
			result := runCommand(t, "help", name)
			help := successJSON[operationHelp](t, result)
			_, member, qualified := strings.Cut(name, ".")
			if !qualified {
				member = name
			}
			if !commandMention(member).MatchString(help.Signature) ||
				!hasHelpValue(help.Returns) || !hasHelpValue(help.Units) ||
				len(help.Effects) == 0 || string(help.Effects) == "null" || help.ErrorCodes == nil ||
				strings.TrimSpace(help.Example) == "" {
				t.Fatalf("operation help lacks signature, return type, units, effects, error codes, or example: %s", result.body)
			}
			for _, parameter := range parameters[name] {
				if !commandMention(parameter).MatchString(help.Signature) {
					t.Errorf("signature for %s omits argument %q: %s", name, parameter, help.Signature)
				}
			}
			if name == "project.change" && !slices.Contains(help.ErrorCodes, "CHANGE_NOT_FOUND") {
				t.Errorf("change lookup help omits its missing-ID error: %s", result.body)
			}
			if !hasHelpValue(help.Requires) {
				preview(t, root, previewTime, help.Example)
				return
			}
			// Some examples need an actual saved change or a continuation from
			// an earlier query. The help must identify the required input.
			requirements := string(help.Requires)
			switch {
			case name == "page":
				if !strings.Contains(strings.ToLower(requirements), "page") &&
					!strings.Contains(strings.ToLower(requirements), "continuation") {
					t.Errorf("page example must identify the required continuation: %s", result.body)
				}
			case name == "project.change" || strings.HasPrefix(name, "change."):
				if !strings.Contains(strings.ToLower(requirements), "change") {
					t.Errorf("change example must identify the required saved change: %s", result.body)
				}
			default:
				preview(t, root, previewTime, help.Example)
			}
		})
	}
}

func hasHelpValue(value json.RawMessage) bool {
	switch string(bytes.TrimSpace(value)) {
	case "", "null", `""`, "[]", "{}":
		return false
	default:
		return true
	}
}

func Test_CUE_402_HelpSearchRanksMatchesAndSuggestsNames(t *testing.T) {
	t.Chdir(t.TempDir())
	type match struct{ Name, Description, Summary string }
	type searchResults struct{ Matches []match }
	matches := successJSON[searchResults](t, runCommand(t, "help", "chang"))
	names := make([]string, len(matches.Matches))
	for index, match := range matches.Matches {
		names[index] = match.Name
		if !strings.Contains(strings.ToLower(match.Name+" "+match.Description+" "+match.Summary), "chang") {
			t.Errorf("help search returned a hit without the query in its name or description: %+v", match)
		}
	}
	apply := slices.Index(names, "apply")
	for _, name := range []string{"project.change", "project.changes"} {
		index := slices.Index(names, name)
		if index == -1 || apply == -1 || index >= apply {
			t.Errorf("expected %q to rank ahead of the description match %q, got %v", name, "apply", names)
		}
	}
	quoted := runCommand(t, "help", "saved change")
	split := runCommand(t, "help", "saved", "change")
	phrase := successJSON[searchResults](t, quoted)
	if !slices.ContainsFunc(phrase.Matches, func(hit match) bool { return hit.Name == "apply" }) {
		t.Errorf("phrase search must find the apply topic by its description: %s", quoted.body)
	}
	assertSameResult(t, quoted, split)

	workflow := successJSON[searchResults](t, runCommand(t, "help", "limit"))
	if !slices.ContainsFunc(workflow.Matches, func(hit match) bool { return hit.Name == "limits" }) {
		t.Errorf("search should include the limits workflow topic: %+v", workflow.Matches)
	}

	unknown := assertFailure(t, "USAGE", "help", "project.chagne")
	if !hasGuidance(unknown.body, commandMention("project.change")) {
		t.Errorf("misspelled operation help should suggest project.change: %s", unknown.body)
	}
}

func Test_CUE_403_ScriptDiagnosticsSuggestMembersArgumentsAndLocalIDs(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	initProject(t, root)
	initProject(t, other)
	local := previewTitle(t, root, previewTime, "Local change")
	foreign := previewTitle(t, other, previewTime, "Another project's change")
	last := "x"
	if strings.HasSuffix(local.ID, last) {
		last = "y"
	}
	misspelledID := local.ID[:len(local.ID)-1] + last
	for _, test := range []struct{ name, call, unknown, suggestion, code string }{
		{"method", `project.canddiate("Choice")`, "canddiate", "candidate", ""},
		{"argument", `project.brief.update(titel="Choice")`, "titel", "title", ""},
		{"object ID", changeExpr(misspelledID), misspelledID, local.ID, "CHANGE_NOT_FOUND"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code := "# A real script call site\ninitial_title = project.title\n\n" + test.call
			result := callScript(t, root, "", previewTime, "", "run", "-e", code)
			diagnostic := scriptFailure(t, result, test.code)
			if diagnostic.Line != 4 || !hasGuidance(result.body, commandMention(test.unknown)) ||
				!hasGuidance(result.body, commandMention(test.suggestion)) ||
				hasGuidance(result.body, commandMention(foreign.ID)) {
				t.Errorf("expected line 4, name %q, and same-kind suggestion %q: %s", test.unknown, test.suggestion, result.body)
			}
		})
	}
}

func Test_CUE_404_OverviewListsNamespacesAndWorkflowTopicsAndRunsExample(t *testing.T) {
	t.Chdir(t.TempDir())
	result := runCommand(t, "help")
	overview := successJSON[struct {
		Usage      []string
		Example    string
		Namespaces []string
		Topics     []string
	}](t, result)
	if len(result.body) >= 8_000 || len(overview.Usage) == 0 || strings.TrimSpace(overview.Example) == "" {
		t.Fatalf("overview must contain command usage, a working script, and use fewer than 8 KB: %s", result.body)
	}
	for _, namespace := range []string{"project", "brief", "change", "collection", "impact"} {
		if !slices.Contains(overview.Namespaces, namespace) {
			t.Errorf("overview omits namespace %q: %s", namespace, result.body)
			continue
		}
		successJSON[map[string]any](t, runCommand(t, "help", namespace))
	}
	for _, topic := range []string{"limits", "workflow"} {
		if !slices.Contains(overview.Topics, topic) {
			t.Errorf("overview omits workflow topic %q: %s", topic, result.body)
		}
	}
	for _, topic := range overview.Topics {
		successJSON[map[string]any](t, runCommand(t, "help", topic))
	}
	root := t.TempDir()
	initProject(t, root)
	_, output := preview(t, root, previewTime, overview.Example)
	if len(output.Reports)+len(output.Changes) == 0 {
		t.Errorf("overview example should return a report or preview a change: %+v", output)
	}
}
