package evals_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_018_RootHelpOutsideProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	before := snapshotTree(t, root)
	help := runCommand(t, "help")
	assertEquivalentWorkflowResults(t, help, runCommand(t, "--help"))
	for _, pattern := range []string{
		`(?i)\.cue/project\.json|\bnearest\b[^.]*\bproject\b`,
		`(?i)\b(upward|upwards|ancestors?|parents?|enclosing directories)\b|\bwalk\w*\b[^.]*\broot\b`,
		`--project\s+[<\[]?\S+`,
		`(?i)\b(creat\w*|initializ\w*|new project)\b`,
		`\binit\b`, `\bnext\b`, `\bstatus\b`, `\bimport\b`, `\bsetup\b`, `\bcontext\b`, `\bexport\b`,
		`\bhelp\s+[<\[]?(?:TOPIC|COMMAND)`,
	} {
		assertWorkflowGuidance(t, help.body, pattern)
	}
	assertTree(t, root, before)
}

func Test_CUE_018_CommandHelpAgreesAndBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	assertFailure(t, "INVALID_PROJECT", "next")
	before := snapshotTree(t, root)

	for _, tc := range []struct{ topic, shape string }{
		{"init", `\binit\s+<?(?:PATH|DIR)`},
		{"next", `\bnext\b`},
		{"status", `\bstatus\s+\[(?:<?(?:SCENE|TARGET|ID)|scene:ID)`},
		{"import", `\bimport\s+(?:<?KIND|\{[^}]+\}|source)`},
		{"import source", `\bimport source\s+<?(?:FILE|PATH)>?\s+--id\s+<?ID`},
		{"import voice", `\bimport voice\s+<?(?:FILE|PATH)>?\s+--id\s+<?ID.*--base`},
		{"import scene", `\bimport scene\s+<?(?:FILE|PATH)>?\s+--id\s+<?ID.*--base`},
		{"import document", `\bimport document\s+<?(?:FILE|PATH)>?\s+--id\s+brief\s+--base\s+<?REV`},
		{"show", `\bshow\s+brief\s+--at\s+<?REV`},
		{"answer", `\banswer\s+<?(?:KEY|FIELD)>?\s+<?(?:VALUE|TEXT|ANSWER)`},
		{"setup", `\bsetup\s+\[--preview\]`},
		{"add-scene", `\badd-scene\s+<?(?:SCENE_)?ID>?\s+<?(?:SOURCE|source:)`},
		{"context", `\bcontext\s+<?(?:SCENE|ID)`},
		{"export", `\bexport\s+(?:<?REF>?|\{[^}]+\})\s+<?(?:PATH|FILE)`},
		{"history", `\bhistory\s+brief\b`},
		{"retire", `\bretire\s+<?(?:scene:ID|SCENE)>?\s+--base\s+<?REV>?\s+--reason\s+<?TEXT`},
		{"restore", `\brestore\s+<?(?:scene:ID|SCENE)>?\s+--base\s+<?REV>?\s+--reason\s+<?TEXT`},
	} {
		t.Run(tc.topic, func(t *testing.T) {
			words := strings.Fields(tc.topic)
			topic := runCommand(t, append([]string{"help"}, words...)...)
			flag := runCommand(t, append(words, "--help")...)
			assertEquivalentWorkflowResults(t, topic, flag)
			assertWorkflowGuidance(t, topic.body, tc.shape)
		})
	}
	assertEquivalentWorkflowResults(t, runCommand(t, "help", "import", "source"),
		runCommand(t, "--project", root, "import", "source", "--help"))
	assertTree(t, root, before)
}

func Test_CUE_018_HelpExamplesAndRelatedTopics(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	before := snapshotTree(t, root)
	for _, tc := range []struct {
		unknown []string
		want    string
	}{
		{[]string{"statsu"}, `\bstatus\b`},
		{[]string{"import", "scnee"}, `\bimport scene\b`},
	} {
		result := runCommand(t, append([]string{"help"}, tc.unknown...)...)
		assertInterviewRejection(t, result)
		var diagnostic struct {
			Error struct{ Message, Hint string }
		}
		requireOK(t, json.Unmarshal(result.body, &diagnostic))
		if !regexp.MustCompile(tc.want).MatchString(diagnostic.Error.Message + " " + diagnostic.Error.Hint) {
			t.Errorf("unknown topic %q needs a related help entry, got %s", tc.unknown, result.body)
		}
	}
	for _, tc := range []struct {
		topic   []string
		example string
	}{
		{[]string{"init"}, `\binit\s+(?:"[^"<>]+"|'[^'<>]+'|[./]*[a-z0-9][a-z0-9_/-]*\b)`},
		{[]string{"import", "source"}, `\bimport source\s+(?:"[^"]+"|'[^']+'|[^\s<>]+\.[A-Za-z0-9]+)\s+--id\s+["']?[a-z0-9][A-Za-z0-9_-]*\b`},
		{[]string{"context"}, `\bcontext\s+["']?[a-z0-9][a-z0-9_-]*\b`},
	} {
		result := runCommand(t, append([]string{"help"}, tc.topic...)...)
		assertWorkflowGuidance(t, result.body, tc.example)
	}
	assertTree(t, root, before)
}

func Test_CUE_019_FollowNextFromSourceThroughCasting(t *testing.T) {
	caller := t.TempDir()
	t.Chdir(caller)
	root := filepath.Join(caller, "harbor production")
	current := initProject(t, root)
	scope := []string{"--project", root}
	writeStory(t, "story.txt", "The dispatcher recognized the signal from the quay.")

	args := workflowNext(t, current, scope, `\b(import|story|source)\b`, `\b(director|agent|producer|you)\b`)
	args = fillWorkflowArgs(t, args, "story.txt", "quay")
	if !slices.Equal(args, append(scope, "import", "source", "story.txt", "--id", "quay")) {
		t.Fatalf("source guidance must identify the source import and keep the explicit scope, got %q", args)
	}
	source := readStoryResult(t, runCommand(t, args...))
	if source.Project != current.Project || source.Ref != "source:quay" || source.Revision == current.Revision {
		t.Fatalf("following source guidance did not import the story, got %+v", source)
	}
	current = source.projectIdentity

	values := interviewValues("integrated-scene@1")
	for _, field := range []string{"title", "audience", "treatment", "narrator", "sound", "strategy"} {
		args := workflowNext(t, current, scope, `\?`, `\bproducer\b`)
		args = fillWorkflowArgs(t, args, values[field])
		if !slices.Equal(args, append(scope, "answer", field, values[field])) {
			t.Fatalf("interview should prompt for %s, got %q", field, args)
		}
		answer := runCommand(t, args...)
		assertInterviewSuccess(t, answer, current.Project)
		if got := readInterview(t, answer).Answers[field]; got != values[field] {
			t.Errorf("following interview guidance recorded %q for %s, want %q", got, field, values[field])
		}
		current = answer.projectIdentity
	}
	args = workflowNext(t, current, scope, `\b(bible|brief|setup)\b`, `\b(director|producer|agent|you)\b`)
	if !slices.Equal(args, append(scope, "setup")) {
		t.Fatalf("completed interview should lead to setup, got %q", args)
	}
	setup := runCommand(t, args...)
	assertInterviewSuccess(t, setup, current.Project)
	current = setup.projectIdentity

	args = workflowNext(t, current, scope, `\b(adapt\w*|draft|script)\b`, `\b(director|agent|producer|you)\b`)
	// Model a director's authored lines before a voice is chosen. The document is still a draft.
	draft := readyScene(source.Ref)
	draft.Draft, draft.Cues[1].Voice = true, ""
	file := sceneInput(t, draft)
	if len(args) <= len(scope) || !slices.Equal(args[:len(scope)], scope) ||
		(!slices.Contains(args, "01") && !slices.Contains(args, "scene:01")) {
		t.Fatalf("adaptation action should identify the opening scene, got %q", args)
	}
	switch args[len(scope)] {
	case "context", "show":
		assertProjectResult(t, runCommand(t, args...), current)
	case "export":
		assertProjectResult(t, runCommand(t, fillWorkflowArgs(t, args, "opening.json")...), current)
	case "import":
		current = assertSceneWrite(t, current, runCommand(t, fillWorkflowArgs(t, args, file)...))
	default:
		t.Fatalf("adaptation guidance needs a supported action on the opening draft, got %q", args)
	}
	if args[len(scope)] != "import" {
		current = assertSceneWrite(t, current, runCommand(t, append(scope,
			"import", "scene", file, "--id", "01")...))
	}

	args = workflowNext(t, current, scope, `\b(cast\w*|voice|speaker)\b`, `\b(director|agent|producer|you)\b`)
	if len(args) < 4 || !slices.Equal(args[:4], append(scope, "import", "voice")) {
		t.Fatalf("an uncast line should lead to voice card import, got %q", args)
	}
	writeVoiceCard(t, "dispatcher.json", dispatcherCard)
	args = fillWorkflowArgs(t, args, "dispatcher.json", "dispatcher")
	card := runCommand(t, args...)
	assertInterviewSuccess(t, card, current.Project)
	voice := readVoiceSummary(t, card, "voice:dispatcher")
	if card.Revision == current.Revision {
		t.Fatalf("following casting guidance did not import the voice card, got %s", card.body)
	}
	draft.Draft, draft.Cues[1].Voice = false, strings.TrimPrefix(voice.Ref, "voice:")
	assertSceneWrite(t, card.projectIdentity, runCommand(t, append(scope,
		"import", "scene", sceneInput(t, draft), "--id", "01", "--base", card.Revision)...))
}

func Test_CUE_019_ReadySceneWithoutRecordingHasSupportedNextAction(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "opening", readyScene(source))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:01", "--base", current.Revision,
		"--reason", "Use the new opening for the rehearsal."))
	before := snapshotTree(t, root)
	args := workflowNext(t, current, nil, `\b(record\w*|audio|take)\b`, `\b(director|agent|producer|you)\b`,
		`\b(await\w*|missing|need\w*|without|requires?|no|waiting|unrecorded)\b`)
	if takeHelp := runCommand(t, "help", "import", "take"); takeHelp.status == 0 {
		if len(args) < 2 || !slices.Equal(args[:2], []string{"import", "take"}) || !slices.Contains(args, "opening") {
			t.Errorf("a missing recording should lead to the supported take import, got %q", args)
		}
	} else {
		if !slices.Equal(args, []string{"context", "opening"}) {
			t.Fatalf("without recording import, next should lead to the active scene's context, got %q", args)
		}
		context := runCommand(t, args...)
		assertProjectResult(t, context, current)
		assertWorkflowGuidance(t, context.body, `^scene:opening$`)
	}
	assertTree(t, root, before)
}

func Test_CUE_019_StatusShowsOrderedBlockersWithoutMutation(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	current = writeBookScene(t, current, "z-ready", readyScene(source))
	uncast := readyScene(source)
	uncast.Draft, uncast.Cues[1].Voice = true, ""
	current = writeBookScene(t, current, "a-uncast", uncast)

	broken := t.TempDir()
	t.Chdir(broken)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	assertFailure(t, "INVALID_PROJECT", "status")
	scope := []string{"--project", root}
	before := snapshotTree(t, root)
	beforeBroken := snapshotTree(t, broken)
	next := runCommand(t, append(scope, "next")...)
	assertProjectResult(t, next, current)
	status := runCommand(t, append(scope, "status")...)
	assertProjectResult(t, status, current)
	type summary struct {
		Ref   string
		Draft bool
	}
	var catalog struct{ Scenes []json.RawMessage }
	requireOK(t, json.Unmarshal(status.body, &catalog))
	want := []struct {
		summary
		blocker string
	}{
		{summary{"scene:01", true}, `(?i)(?:\b|_)(title|beat|dialogue|adapt\w*|script)(?:\b|_)`},
		{summary{"scene:z-ready", false}, `(?i)(?:\b|_)(record\w*|audio|take|performance)(?:\b|_)`},
		{summary{"scene:a-uncast", true}, `(?i)(?:\b|_)(cast\w*|uncast|voice|speaker)(?:\b|_)`},
	}
	if len(catalog.Scenes) != len(want) {
		t.Fatalf("expected three scene summaries in playback order, got %s", status.body)
	}
	for i, want := range want {
		var got summary
		requireOK(t, json.Unmarshal(catalog.Scenes[i], &got))
		if got != want.summary {
			t.Errorf("scene summary %d = %+v, want %+v", i, got, want.summary)
		}
		assertWorkflowGuidance(t, catalog.Scenes[i], want.blocker)
		if hasGuidance(catalog.Scenes[i], regexp.MustCompile(regexp.QuoteMeta(uncast.Cues[1].Text))) {
			t.Errorf("scene summary disclosed dialogue, got %s", catalog.Scenes[i])
		}
	}
	filtered := runCommand(t, append(scope, "status", "z-ready")...)
	assertProjectResult(t, filtered, current)
	assertWorkflowGuidance(t, filtered.body, `^scene:z-ready$`)
	assertWorkflowGuidance(t, filtered.body, want[1].blocker)
	if hasGuidance(filtered.body, regexp.MustCompile(`^scene:(?:01|a-uncast)$`)) {
		t.Errorf("scene status should focus on z-ready, got %s", filtered.body)
	}
	assertEquivalentWorkflowResults(t, next, runCommand(t, append(scope, "next")...))
	assertTree(t, root, before)
	assertTree(t, broken, beforeBroken)
}

func assertEquivalentWorkflowResults(t *testing.T, first, second commandResult) {
	t.Helper()
	var a, b any
	requireOK(t, json.Unmarshal(first.body, &a))
	requireOK(t, json.Unmarshal(second.body, &b))
	if first.status != 0 || second.status != 0 || !reflect.DeepEqual(a, b) {
		t.Errorf("expected equivalent successful results, got status %d %s and status %d %s", first.status, first.body, second.status, second.body)
	}
}

func assertWorkflowGuidance(t *testing.T, body []byte, pattern string) {
	t.Helper()
	if !hasGuidance(body, regexp.MustCompile(pattern)) {
		t.Errorf("expected guidance matching %q, got %s", pattern, body)
	}
}

func workflowNext(t *testing.T, current projectIdentity, scope []string, patterns ...string) []string {
	t.Helper()
	result := runCommand(t, append(scope, "next")...)
	assertProjectResult(t, result, current)
	var guidance map[string]any
	requireOK(t, json.Unmarshal(result.body, &guidance))
	var command struct {
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(result.body, &command))
	if len(command.NextArgs) == 0 || slices.Contains(command.NextArgs, "") || command.NextArgs[0] == "cue" {
		t.Fatalf("next must supply one actionable argv array without the executable, got %s", result.body)
	}
	for _, field := range []string{"next_args", "policy", "authority", "policy_options", "prior_policy", "stage"} {
		delete(guidance, field)
	}
	for _, pattern := range patterns {
		if !matchesGuidance(guidance, regexp.MustCompile("(?i)"+pattern)) {
			t.Errorf("next needs guidance matching %q, got %s", pattern, result.body)
		}
	}
	for _, arg := range command.NextArgs {
		if isWorkflowPlaceholder(arg) && !matchesGuidance(guidance, regexp.MustCompile(regexp.QuoteMeta(arg))) {
			t.Errorf("next must explain the input placeholder %q, got %s", arg, result.body)
		}
	}
	return command.NextArgs
}

func isWorkflowPlaceholder(arg string) bool {
	return strings.HasPrefix(arg, "<") && strings.HasSuffix(arg, ">")
}

func fillWorkflowArgs(t *testing.T, template []string, inputs ...string) []string {
	t.Helper()
	args := slices.Clone(template)
	for i, arg := range args {
		if !isWorkflowPlaceholder(arg) {
			continue
		}
		if len(inputs) == 0 {
			t.Fatalf("unexpected input placeholder %q in %q", arg, template)
		}
		args[i], inputs = inputs[0], inputs[1:]
	}
	if len(inputs) != 0 {
		t.Fatalf("command %q is missing placeholders for %q", template, inputs)
	}
	return args
}
