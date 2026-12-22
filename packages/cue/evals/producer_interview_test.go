package evals_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_007_ResumeAndRevisePartialInterview(t *testing.T) {
	root, source := interviewProject(t)
	caller := filepath.Join(root, "work", "notes")
	requireOK(t, os.MkdirAll(caller, 0o755))
	t.Chdir(caller)

	first, state := answerInterview(t, source.projectIdentity, "sound", "Sparse buoy bells", "audience", "Night-shift workers")
	assertAnswers(t, state, map[string]string{"sound": "Sparse buoy bells", "audience": "Night-shift workers"})
	assertRemaining(t, state, "title", "treatment", "narrator", "strategy")
	assertInterviewQuestion(t, first, "title", source.Ref)

	t.Chdir(root)
	second, state := answerInterview(t, first, "title", "The Far Buoy")
	assertAnswers(t, state, map[string]string{"sound": "Sparse buoy bells", "audience": "Night-shift workers", "title": "The Far Buoy"})
	assertRemaining(t, state, "treatment", "narrator", "strategy")
	assertInterviewQuestion(t, second, `treat\w*|fidel\w*|faithful\w*|preserve|keep|approach|change`, "")

	third, state := answerInterview(t, second, "audience", "Families on road trips", "treatment", "Keep the ending and move the opening to dusk")
	assertAnswers(t, state, map[string]string{
		"sound": "Sparse buoy bells", "audience": "Families on road trips", "title": "The Far Buoy",
		"treatment": "Keep the ending and move the opening to dusk",
	})
	assertRemaining(t, state, "narrator", "strategy")
	assertInterviewQuestion(t, third, `narrat\w*|tell\w*|speaker|voice`, "")

	fourth, state := answerInterview(t, third, "narrator", "Measured first-person delivery")
	assertRemaining(t, state, "strategy")
	next := assertInterviewQuestion(t, fourth, `strateg\w*|approach\w*|integrated|layered`, "")
	for _, pattern := range []string{
		`integrated-scene@1`, `layered-scene@1`,
		`(?i)\b(whole|full|complete|single)\b[^.!?]*\b(scene|performance|recording|track)\b|\b(scene|performance|recording|track)\b[^.!?]*\b(at once|as a whole|together)\b`,
		`(?i)\b(separat\w*|independent\w*|individual\w*)\b[^.!?]*\b(dialogue|effects?|ambience|sound|mix\w*|replace\w*|edit\w*|layers?|tracks?)\b|\b(dialogue|effects?|ambience|sound|mix\w*|replace\w*|edit\w*|layers?|tracks?)\b[^.!?]*\b(separat\w*|independent\w*|individual\w*)\b`,
	} {
		if !hasGuidance(next.body, regexp.MustCompile(pattern)) {
			t.Errorf("strategy guidance must explain the consequences of both choices, missing %q in %s", pattern, next.body)
		}
	}
	_, state = answerInterview(t, fourth, "strategy", "layered-scene@1")
	assertRemaining(t, state)
	if state.Answers["strategy"] != "layered-scene@1" || state.Answers["audience"] != "Families on road trips" {
		t.Errorf("strategy answer lost a settled choice: %+v", state.Answers)
	}
}

func Test_CUE_007_RejectInvalidBatchesAtomically(t *testing.T) {
	root, source := interviewProject(t)
	id, _ := answerInterview(t, source.projectIdentity, "title", "Original title", "sound", "Only practical sounds")
	before := snapshotTree(t, root)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"unknown field", []string{"title", "Uncommitted title", "unknown_choice", "Unknown"}},
		{"duplicate field", []string{"audience", "Adults", "audience", "Families", "title", "Uncommitted title"}},
		{"blank answer", []string{"title", "Uncommitted title", "narrator", " \t\n"}},
		{"combined errors", []string{"title", "Uncommitted title", "unknown_choice", "Unknown", "audience", "Adults", "audience", "Families", "narrator", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runCommand(t, append([]string{"answer"}, tc.args...)...)
			assertInterviewRejection(t, result)
			if tc.name == "combined errors" {
				for _, field := range []string{"unknown_choice", "audience", "narrator"} {
					if !hasGuidance(result.body, regexp.MustCompile(regexp.QuoteMeta(field))) {
						t.Errorf("batch rejection must identify %s, got %s", field, result.body)
					}
				}
			}
			assertTree(t, root, before)
			assertInterviewQuestion(t, id, `audience|listen\w*|for whom`, "")
		})
	}

	_, state := answerInterview(t, id, "audience", "Late-night listeners")
	assertAnswers(t, state, map[string]string{
		"title": "Original title", "sound": "Only practical sounds", "audience": "Late-night listeners",
	})
}

func Test_CUE_008_RecordPolicyChoiceBeforeCreativeAnswers(t *testing.T) {
	_, source := interviewProject(t)
	const reason = "The producer delegates choices within the brief and existing grants."
	result := runCommand(t, "answer", "editorial_policy", "autonomous", "--reason", reason)
	assertInterviewSuccess(t, result, source.Project)
	next := assertInterviewQuestion(t, result.projectIdentity, "title", source.Ref)
	assertPolicy(t, next, "autonomous", "delegated", reason,
		`(?i)\bbrief\b`, `(?i)\b(grant\w*|authoriz\w*)\b`, `(?i)\b(existing|independent|separat\w*|already)\b`)
}

func Test_CUE_008_PolicyChoiceSurvivesReopenAndPreservesSetup(t *testing.T) {
	root, source := interviewProject(t)
	id, _ := completeInterview(t, source.projectIdentity, "layered-scene@1")

	offered := runCommand(t, "next")
	assertProjectResult(t, offered, id)
	assertPolicy(t, offered, "delegated", "", "",
		`(?i)\b(reversib\w*|local)\b`, `(?i)\b(consult\w*|producer|ask)\b`, `(?i)\b(spend\w*|cost\w*|budget)\b`)
	for _, mode := range []string{"consultative", "autonomous"} {
		if !hasGuidance(offered.body, regexp.MustCompile(`(?i)\b`+mode+`\b`)) {
			t.Errorf("next must explicitly offer %s, got %s", mode, offered.body)
		}
	}

	before := snapshotTree(t, root)
	for _, args := range [][]string{
		{"answer", "title", "Uncommitted title", "editorial_policy", "consultative"},
		{"answer", "editorial_policy", "autonomous", "--reason", "  \t"},
		{"answer", "editorial_policy", "unrestricted", "--reason", "The producer requested a change"},
	} {
		assertInterviewRejection(t, runCommand(t, args...))
		assertTree(t, root, before)
		assertProjectResult(t, runCommand(t, "next"), id)
	}

	const consultReason = "The producer wants to choose remedies during rehearsal."
	consulted := runCommand(t, "answer", "editorial_policy", "consultative", "--reason", consultReason)
	assertInterviewSuccess(t, consulted, source.Project)
	caller := filepath.Join(root, "work")
	requireOK(t, os.Mkdir(caller, 0o755))
	t.Chdir(caller)
	next := runCommand(t, "next")
	assertProjectResult(t, next, consulted.projectIdentity)
	assertPolicy(t, next, "consultative", "delegated", consultReason,
		`(?i)\bproducer\b`, `(?i)\b(choos\w*|choice\w*|decid\w*|decision\w*|select\w*)\b`)

	setup := runCommand(t, "setup")
	assertInterviewSuccess(t, setup, source.Project)
	scene := showOpening(t, setup.projectIdentity, source.Ref)

	before = snapshotTree(t, root)
	assertInterviewRejection(t, runCommand(t, "answer", "editorial_policy", "autonomous"))
	assertTree(t, root, before)

	const autonomousReason = "The producer wants the director to choose within the agreed brief."
	changed := runCommand(t, "answer", "editorial_policy", "autonomous", "--reason", autonomousReason)
	assertInterviewSuccess(t, changed, source.Project)
	t.Chdir(filepath.Dir(root))
	next = runCommand(t, "--project", root, "next")
	assertProjectResult(t, next, changed.projectIdentity)
	assertPolicy(t, next, "autonomous", "consultative", autonomousReason,
		`(?i)\bbrief\b`, `(?i)\b(spend\w*|budget|grant\w*|authoriz\w*)\b`)

	t.Chdir(root)
	brief := showInterviewBrief(t, changed.projectIdentity)
	for _, value := range interviewValues("layered-scene@1") {
		if !strings.Contains(brief.Text, value) {
			t.Errorf("changing authority lost brief content %q: %s", value, brief.Text)
		}
	}
	if got := showOpening(t, changed.projectIdentity, source.Ref); !reflect.DeepEqual(got, scene) {
		t.Errorf("changing authority changed the opening document: got %v, want %v", got, scene)
	}
	assertOpeningCount(t, changed.projectIdentity)
}

func Test_CUE_009_PreviewFreezeAndRepeatSetup(t *testing.T) {
	root, first := interviewProject(t)
	before := snapshotTree(t, root)
	preview := runCommand(t, "setup", "--preview")
	assertInterviewSuccess(t, preview, first.Project)
	assertProjectResult(t, preview, first.projectIdentity)
	empty := readInterview(t, preview)
	assertMarkdownBible(t, empty.Text)
	assertRemaining(t, empty, "title", "audience", "treatment", "narrator", "sound", "strategy")
	assertTree(t, root, before)

	writeStory(t, "second.txt", "The dispatcher logged the second call.")
	second := importStory(t, first.projectIdentity, "second.txt", "alpha")
	values := interviewValues("integrated-scene@1")
	partial, _ := answerInterview(t, second.projectIdentity, "title", values["title"], "treatment", values["treatment"])

	before = snapshotTree(t, root)
	preview = runCommand(t, "setup", "--preview")
	assertProjectResult(t, preview, partial)
	draft := readInterview(t, preview)
	assertMarkdownBible(t, draft.Text, values["title"], values["treatment"])
	assertRemaining(t, draft, "audience", "narrator", "sound", "strategy")
	assertTree(t, root, before)
	assertInterviewRejection(t, runCommand(t, "setup"))
	assertNoInterviewDocuments(t, partial)
	assertTree(t, root, before)

	nearlyReady, _ := answerInterview(t, partial, "narrator", values["narrator"], "audience", values["audience"])
	assertInterviewQuestion(t, nearlyReady, `sound\w*|music|ambience|effects?`, "")
	complete, state := answerInterview(t, nearlyReady, "strategy", values["strategy"], "sound", values["sound"])
	assertRemaining(t, state)
	before = snapshotTree(t, root)
	preview = runCommand(t, "setup", "--preview")
	assertProjectResult(t, preview, complete)
	ready := readInterview(t, preview)
	assertRemaining(t, ready)
	assertMarkdownBible(t, ready.Text, slices.Collect(maps.Values(values))...)
	assertNoInterviewDocuments(t, complete)
	assertTree(t, root, before)

	setup := runCommand(t, "setup")
	assertInterviewSuccess(t, setup, first.Project)
	if setup.Revision == complete.Revision {
		t.Errorf("first setup must record a new content revision, got %s", setup.body)
	}
	frozen := showInterviewBrief(t, setup.projectIdentity)
	if frozen.Text != ready.Text {
		t.Errorf("setup must freeze the completed preview: got %q, want %q", frozen.Text, ready.Text)
	}
	opening := showOpening(t, setup.projectIdentity, first.Ref)
	assertOpeningCount(t, setup.projectIdentity)

	writeStory(t, "third.txt", "The relief crew arrived after sunrise.")
	third := importStory(t, setup.projectIdentity, "third.txt", "middle")
	t.Chdir(filepath.Dir(root))
	assertProjectResult(t, runCommand(t, "--project", root, "setup"), third.projectIdentity)
	t.Chdir(root)
	shown := showInterviewBrief(t, third.projectIdentity)
	if shown.Text != frozen.Text || shown.BriefRevision != frozen.BriefRevision {
		t.Errorf("repeat setup changed the frozen brief: got %+v, want %+v", shown, frozen)
	}
	if got := showOpening(t, third.projectIdentity, first.Ref); !reflect.DeepEqual(got, opening) {
		t.Errorf("repeat setup changed the opening document: got %v, want %v", got, opening)
	}
	assertOpeningCount(t, third.projectIdentity)
	next := runCommand(t, "next")
	assertProjectResult(t, next, third.projectIdentity)
	guidance := readInterview(t, next)
	if !regexp.MustCompile(`(?i)\b(adapt\w*|draft\w*|script\w*)\b`).MatchString(next.Stage + " " + guidance.Task + " " + guidance.Question) {
		t.Errorf("next must direct the producer to adaptation, got %s", next.body)
	}
	if len(guidance.NextArgs) == 0 {
		t.Fatalf("adaptation guidance lacks next_args: %s", next.body)
	}
	if !slices.ContainsFunc(guidance.NextArgs, regexp.MustCompile(`<[^>]+>`).MatchString) {
		assertProjectResult(t, runCommand(t, guidance.NextArgs...), third.projectIdentity)
	}
}

type interviewView struct {
	Answers   map[string]string
	Remaining []struct {
		Field, Question string
	}
	Question, Task, Text, Policy, Authority, Reason string
	PriorPolicy                                     string   `json:"prior_policy"`
	BriefRevision                                   string   `json:"brief_revision"`
	NextArgs                                        []string `json:"next_args"`
}

func interviewProject(t *testing.T) (string, storyResult) {
	t.Helper()
	parent := t.TempDir()
	t.Chdir(parent)
	root := filepath.Join(parent, "production")
	initial := initProject(t, root)
	t.Chdir(root)
	writeStory(t, "story.txt", "The first watch caught a strange signal.\r\n")
	return root, importStory(t, initial, "story.txt", "zulu")
}

func interviewValues(strategy string) map[string]string {
	return map[string]string{
		"title": "Signals at Dusk", "audience": "Teen listeners and their families",
		"treatment": "Preserve the ending and move the opening to the harbor",
		"narrator":  "One dry, observant narrator", "sound": "Distant foghorns between lines", "strategy": strategy,
	}
}

func completeInterview(t *testing.T, previous projectIdentity, strategy string) (projectIdentity, interviewView) {
	t.Helper()
	values := interviewValues(strategy)
	return answerInterview(t, previous, "title", values["title"], "audience", values["audience"],
		"treatment", values["treatment"], "narrator", values["narrator"], "sound", values["sound"], "strategy", strategy)
}

func answerInterview(t *testing.T, previous projectIdentity, args ...string) (projectIdentity, interviewView) {
	t.Helper()
	result := runCommand(t, append([]string{"answer"}, args...)...)
	assertInterviewSuccess(t, result, previous.Project)
	if result.Revision == previous.Revision {
		t.Errorf("changed answers must record a new content revision, got %s", result.body)
	}
	return result.projectIdentity, readInterview(t, result)
}

func assertInterviewSuccess(t *testing.T, result commandResult, project string) {
	t.Helper()
	if result.status != 0 || result.Project != project || strings.TrimSpace(result.Revision) == "" {
		t.Fatalf("expected success with project %q and a content revision, got status %d and %s", project, result.status, result.body)
	}
}

func assertInterviewRejection(t *testing.T, result commandResult) {
	t.Helper()
	var diagnostic struct{ Error struct{ Hint string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if result.status == 0 || strings.TrimSpace(result.Error.Code) == "" || strings.TrimSpace(diagnostic.Error.Hint) == "" {
		t.Errorf("expected rejection with an error code and a corrective hint, got status %d and %s", result.status, result.body)
	}
}

func readInterview(t *testing.T, result commandResult) interviewView {
	t.Helper()
	var view interviewView
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertAnswers(t *testing.T, view interviewView, want map[string]string) {
	t.Helper()
	for field, value := range want {
		if view.Answers[field] != value {
			t.Errorf("answer %s = %q, want %q", field, view.Answers[field], value)
		}
	}
	for _, field := range []string{"title", "audience", "treatment", "narrator", "sound", "strategy"} {
		if value, found := view.Answers[field]; found && want[field] == "" {
			t.Errorf("unanswered field %s reported as known with %q", field, value)
		}
	}
}

func assertRemaining(t *testing.T, view interviewView, want ...string) {
	t.Helper()
	var got []string
	for _, question := range view.Remaining {
		got = append(got, question.Field)
		if strings.TrimSpace(question.Question) == "" {
			t.Errorf("remaining field %s lacks a question", question.Field)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("remaining fields = %v, want %v", got, want)
	}
}

func assertInterviewQuestion(t *testing.T, id projectIdentity, topic, source string) commandResult {
	t.Helper()
	result := runCommand(t, "next")
	assertProjectResult(t, result, id)
	view := readInterview(t, result)
	lead := view.Question
	if lead == "" {
		lead = view.Task
	}
	if !strings.Contains(lead, "?") || !regexp.MustCompile(`(?i)\b(`+topic+`)\b`).MatchString(lead) || !strings.Contains(lead, source) {
		t.Errorf("next must lead with a question about %q for source %q, got %s", topic, source, result.body)
	}
	return result
}

func assertPolicy(t *testing.T, result commandResult, current, prior, reason string, scope ...string) {
	t.Helper()
	view := readInterview(t, result)
	if view.Policy != current || (prior != "" && (view.PriorPolicy != prior || !strings.Contains(view.Reason, reason))) {
		t.Errorf("expected current policy %q, prior policy %q and rationale %q, got %s", current, prior, reason, result.body)
	}
	for _, pattern := range scope {
		if !regexp.MustCompile(pattern).MatchString(view.Authority) {
			t.Errorf("%s authority must explain %q, got %q", current, pattern, view.Authority)
		}
	}
}

func assertMarkdownBible(t *testing.T, text string, values ...string) {
	t.Helper()
	heading := regexp.MustCompile(`(?m)^ {0,3}#{1,6}[ \t]+\S|^\S[^\n]*\n {0,3}(=+|-+)[ \t]*$`)
	if !heading.MatchString(text) {
		t.Errorf("production bible lacks a readable Markdown heading: %q", text)
	}
	for _, value := range values {
		if !strings.Contains(text, value) {
			t.Errorf("production bible lacks %q: %s", value, text)
		}
	}
}

func assertNoInterviewDocuments(t *testing.T, id projectIdentity) {
	t.Helper()
	assertInterviewRejection(t, runCommand(t, "show", "brief"))
	assertInterviewRejection(t, runCommand(t, "show", "scene:01"))
	assertProjectResult(t, runCommand(t, "status"), id)
}

func showInterviewBrief(t *testing.T, id projectIdentity) interviewView {
	t.Helper()
	result := runCommand(t, "show", "brief")
	assertProjectResult(t, result, id)
	view := readInterview(t, result)
	if strings.TrimSpace(view.BriefRevision) == "" {
		t.Errorf("brief has no version: %s", result.body)
	}
	return view
}

func showOpening(t *testing.T, id projectIdentity, source string) map[string]any {
	t.Helper()
	result := runCommand(t, "show", "scene:01")
	assertProjectResult(t, result, id)
	var scene struct {
		Ref, Source string
		Draft       bool
	}
	requireOK(t, json.Unmarshal(result.body, &scene))
	if scene.Ref != "scene:01" || scene.Source != source || !scene.Draft {
		t.Errorf("expected opening scene:01 to be a draft of %s, got %s", source, result.body)
	}
	var view map[string]any
	requireOK(t, json.Unmarshal(result.body, &view))
	document := make(map[string]any)
	for _, field := range []string{"ref", "source", "draft", "title", "beat", "notes", "location", "cues", "turns"} {
		if value, exists := view[field]; exists {
			document[field] = value
		}
	}
	return document
}

func assertOpeningCount(t *testing.T, id projectIdentity) {
	t.Helper()
	result := runCommand(t, "status")
	assertProjectResult(t, result, id)
	var catalog struct{ Scenes []struct{ Ref string } }
	requireOK(t, json.Unmarshal(result.body, &catalog))
	if len(catalog.Scenes) != 1 || catalog.Scenes[0].Ref != "scene:01" {
		t.Errorf("expected exactly one scene, scene:01, got %s", result.body)
	}
}
