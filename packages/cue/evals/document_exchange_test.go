package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func Test_CUE_016_ExportBriefAsCallerWorkingCopy(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	const name = "working bible.md"
	writeStory(t, name, "A different file in the explicit project root.")
	current = assertSceneWrite(t, current, runCommand(t, "add-scene", "outro", source))
	committed := showInterviewBrief(t, current)
	caller := t.TempDir()
	t.Chdir(caller)
	scope := []string{"--project", root}
	before := snapshotTree(t, root)
	exportDocument(t, current, append(scope, "export", "brief", name)...)
	assertExchangeFile(t, filepath.Join(caller, name), committed.Text)
	writeStory(t, name, "# Edited working copy\n\nOpen on the ferry.\n")
	assertTree(t, root, before)

	t.Chdir(root)
	if got := showInterviewBrief(t, current); got.Text != committed.Text || got.BriefRevision != committed.BriefRevision {
		t.Errorf("editing the exported file changed the committed brief from revision %q: %+v", committed.BriefRevision, got)
	}
}

func Test_CUE_016_CardAndSceneExportsRoundTrip(t *testing.T) {
	_, current, source := sceneBookProject(t, "integrated-scene@1")
	const voiceID = "ferry-captain"
	card := voiceCard{
		Name: "María Chen", Direction: "Speak calmly.\nPause after each number.",
		Character: "An experienced ferry captain", FishID: "synthetic-captain",
	}
	cardPath := filepath.Join(t.TempDir(), "captain.json")
	writeVoiceCard(t, cardPath, card)
	current, voice := importVoice(t, current, cardPath, voiceID, card)
	requireOK(t, os.Remove(cardPath))

	scene := readyScene(source)
	scene.Cues[1].Voice = voiceID
	scene.Cues[1].Text = "María, can you see the light?\r\nWe’re still here."
	start := 0
	scene.Cues[0].StartMS = &start
	scene.Cues = append(scene.Cues, sceneCue{ID: "hold", Kind: "pause", Description: "Leave a breath", DurationMS: 200})
	current = writeBookScene(t, current, "01", scene)

	t.Run("voice card", func(t *testing.T) {
		base := exportDocument(t, current, "export", voice.Ref, cardPath)
		retry := runCommand(t, "import", "voice", cardPath, "--id", voiceID, "--base", base)
		assertProjectResult(t, retry, current)
		if got := readVoiceSummary(t, retry, voice.Ref); got != voice.voiceSummary {
			t.Errorf("round-tripping the exported voice changed its revision or reference: got %+v, want %+v", got, voice.voiceSummary)
		}
		assertVoice(t, current, voice)
	})

	t.Run("scene", func(t *testing.T) {
		const scenePath = "opening.json"
		base := exportDocument(t, current, "export", "scene:01", scenePath)
		assertProjectResult(t, runCommand(t, "import", "scene", scenePath, "--id", "01", "--base", base), current)
		assertBookDocument(t, current, "scene:01", scene)
	})
}

func Test_CUE_016_RejectOverwriteProtectedPathsAndLinkEscapes(t *testing.T) {
	root, current, _ := sceneBookProject(t, "integrated-scene@1")
	sandbox := t.TempDir()
	outside := filepath.Join(sandbox, "outside")
	requireOK(t, os.Mkdir(outside, 0o755))
	writeStory(t, "existing.md", "Keep this working copy.\n")
	requireOK(t, os.Symlink(outside, "linked-out"))
	requireOK(t, os.Symlink(filepath.Join(root, ".cue"), filepath.Join(sandbox, "linked-in")))
	requireOK(t, os.Symlink(filepath.Join(outside, "dangling-target.md"), "dangling.md"))
	beforeProject := snapshotTree(t, root)
	beforeOutside := snapshotTree(t, sandbox)

	for _, tc := range []struct{ name, path string }{
		{"existing file", "existing.md"},
		{"existing project marker", projectMarker},
		{"fresh path in protected directory", filepath.Join(root, ".cue", "new.md")},
		{"directory link out of the project", filepath.Join("linked-out", "new.md")},
		{"directory link into protected metadata", filepath.Join(sandbox, "linked-in", "new.md")},
		{"dangling destination link", "dangling.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertExchangeRejection(t, runCommand(t, "export", "brief", tc.path))
			assertTree(t, root, beforeProject)
			assertTree(t, sandbox, beforeOutside)
			assertProjectResult(t, runCommand(t, "status"), current)
		})
	}
}

func Test_CUE_017_ReplaceBriefAndRecoverEachRevision(t *testing.T) {
	const frozenStrategy, liveStrategy = "layered-scene@1", "integrated-scene@1"
	root, current, source := sceneBookProject(t, frozenStrategy)
	original := showInterviewBrief(t, current)
	scene := readyScene(source)
	current = writeBookScene(t, current, "01", scene)
	voiceResult := runCommand(t, "show", "voice:dispatcher")
	assertProjectResult(t, voiceResult, current)
	voice := voiceView{readVoiceSummary(t, voiceResult, "voice:dispatcher"), dispatcherCard}
	const policyReason = "The producer wants to choose the remedies while rehearsing."
	current, intake := answerInterview(t, current, "strategy", liveStrategy, "editorial_policy", "consultative", "--reason", policyReason)
	policy := readInterview(t, runCommand(t, "next"))

	const name = "revised bible.md"
	const firstText = "# First revision — crépuscule\r\n\r\n## Direction\r\n\r\nLet the silence linger.\r\n"
	const secondText = "# Second revision\n\nRémi waits for the ferry.\n"
	writeStory(t, name, "Invalid competing project-relative file: \xff")
	caller := t.TempDir()
	t.Chdir(caller)
	writeStory(t, name, firstText)
	first := runCommand(t, "--project", root, "import", "document", name, "--id", "brief", "--base", current.Revision)
	assertInterviewSuccess(t, first, current.Project)
	if first.Revision == current.Revision {
		t.Fatalf("replacing the brief did not advance the project revision: %s", first.body)
	}
	firstBrief := assertExchangeBrief(t, first.projectIdentity, "", firstText, "--project", root)

	input := filepath.Join(caller, name)
	writeStory(t, input, secondText)
	second := runCommand(t, "--project", root, "import", "document", input, "--id", "brief", "--base", first.Revision)
	assertInterviewSuccess(t, second, current.Project)
	if second.Revision == first.Revision {
		t.Fatalf("a second replacement did not advance the project revision: %s", second.body)
	}
	requireOK(t, os.Remove(input))

	t.Chdir(root)
	current = second.projectIdentity
	secondBrief := assertExchangeBrief(t, current, "", secondText)
	if firstBrief.BriefRevision == original.BriefRevision || secondBrief.BriefRevision == firstBrief.BriefRevision {
		t.Errorf("each distinct brief must have a new document revision, got %q, %q, %q", original.BriefRevision, firstBrief.BriefRevision, secondBrief.BriefRevision)
	}
	assertExchangeBrief(t, current, original.BriefRevision, original.Text)
	assertExchangeBrief(t, current, firstBrief.BriefRevision, firstText)

	historyResult := runCommand(t, "history", "brief")
	assertProjectResult(t, historyResult, current)
	type revisionChange struct {
		Old string `json:"old_revision"`
		New string `json:"new_revision"`
	}
	var log struct{ History []revisionChange }
	requireOK(t, json.Unmarshal(historyResult.body, &log))
	var edits []revisionChange
	for _, change := range log.History {
		if change.Old != "" {
			edits = append(edits, change)
		}
	}
	want := []revisionChange{{original.BriefRevision, firstBrief.BriefRevision}, {firstBrief.BriefRevision, secondBrief.BriefRevision}}
	if !reflect.DeepEqual(edits, want) {
		t.Errorf("brief history must link the old and new revisions in order: got %+v, want %+v", edits, want)
	}

	answers := runCommand(t, "answer", "title", intake.Answers["title"])
	assertProjectResult(t, answers, current)
	if got := readInterview(t, answers); !reflect.DeepEqual(got.Answers, intake.Answers) {
		t.Errorf("brief import changed structured intake answers: got %+v, want %+v", got.Answers, intake.Answers)
	}
	next := runCommand(t, "next")
	assertProjectResult(t, next, current)
	assertPolicy(t, next, "consultative", "delegated", policyReason)
	if got := readInterview(t, next).Authority; got != policy.Authority {
		t.Errorf("brief import changed editorial authority: got %q, want %q", got, policy.Authority)
	}
	contextResult := runCommand(t, "context", "01")
	assertProjectResult(t, contextResult, current)
	var context struct {
		Brief    interviewView
		Strategy string
	}
	requireOK(t, json.Unmarshal(contextResult.body, &context))
	if context.Strategy != frozenStrategy || context.Brief.Text != secondText || context.Brief.BriefRevision != secondBrief.BriefRevision {
		t.Errorf("scene context must combine the updated brief with frozen strategy %q: %s", frozenStrategy, contextResult.body)
	}
	assertStory(t, current, source, firstSourceText)
	assertVoice(t, current, voice)
	assertBookDocument(t, current, "scene:01", scene)
	assertSceneOrder(t, current, []string{"scene:01"}, nil)
	assertProjectResult(t, runCommand(t, "setup"), current)
	assertExchangeBrief(t, current, "", secondText)
}

func Test_CUE_017_RejectStaleEmptyAndMalformedBriefsAtomically(t *testing.T) {
	root, beforeEdit, source := sceneBookProject(t, "integrated-scene@1")
	current := assertSceneWrite(t, beforeEdit, runCommand(t, "add-scene", "outro", source))
	committed := showInterviewBrief(t, current)
	input := filepath.Join(t.TempDir(), "bible.md")
	before := snapshotTree(t, root)
	const valid = "# Valid edit\n\nWind at the ferry terminal.\n"
	for _, tc := range []struct{ name, text, base string }{
		{"stale after scene edit", valid, beforeEdit.Revision},
		{"empty", "", current.Revision},
		{"whitespace only", " \t\r\n", current.Revision},
		{"invalid UTF-8", "# Invalid encoding\n\nBroken byte: \xff\n", current.Revision},
		{"NUL in text", "# Embedded NUL\n\nBefore\x00after.\n", current.Revision},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeStory(t, input, tc.text)
			assertExchangeRejection(t, runCommand(t, "import", "document", input, "--id", "brief", "--base", tc.base))
			assertTree(t, root, before)
			if got := showInterviewBrief(t, current); got.Text != committed.Text || got.BriefRevision != committed.BriefRevision {
				t.Errorf("rejected import changed the brief: got %+v, want %+v", got, committed)
			}
			assertSceneOrder(t, current, []string{"scene:01", "scene:outro"}, nil)
		})
	}

	writeStory(t, input, valid)
	assertInterviewRejection(t, runCommand(t, "import", "document", input, "--id", "brief"))
	assertTree(t, root, before)
	accepted := runCommand(t, "import", "document", input, "--id", "brief", "--base", current.Revision)
	assertInterviewSuccess(t, accepted, current.Project)
	assertExchangeBrief(t, accepted.projectIdentity, "", valid)
}

func exportDocument(t *testing.T, current projectIdentity, args ...string) string {
	t.Helper()
	result := runCommand(t, args...)
	assertInterviewSuccess(t, result, current.Project)
	if result.Revision != current.Revision {
		t.Fatalf("export must return the current project revision %q as the import base, got %s", current.Revision, result.body)
	}
	return result.Revision
}

func assertExchangeFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	requireOK(t, err)
	if string(data) != want {
		t.Errorf("exported %q contains %q, want %q", path, data, want)
	}
}

func assertExchangeBrief(t *testing.T, current projectIdentity, revision, text string, scope ...string) interviewView {
	t.Helper()
	args := append(scope, "show", "brief")
	if revision != "" {
		args = append(args, "--at", revision)
	}
	result := runCommand(t, args...)
	assertInterviewSuccess(t, result, current.Project)
	if revision == "" {
		assertProjectResult(t, result, current)
	}
	brief := readInterview(t, result)
	if brief.Text != text || brief.BriefRevision == "" || revision != "" && brief.BriefRevision != revision {
		t.Errorf("show brief at %q must return the requested revision and Markdown %q: %s", revision, text, result.body)
	}
	return brief
}

func assertExchangeRejection(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("expected a diagnostic for the rejected operation, got %s", result.body)
	}
}
