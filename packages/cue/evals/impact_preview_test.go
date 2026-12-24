package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	impactTerm    = "harbor light"
	impactReading = "HAR-ber lite"
	impactLine    = "Can you see the harbor light?"
	impactRewrite = "Wait until the second beacon flashes."
)

type impactJob struct {
	Scene string `json:"scene"`
	Job   string `json:"job"`
}

type impactRecording struct {
	impactJob
	Take            string `json:"take"`
	Dependency      string `json:"dependency"`
	RequestIdentity string `json:"request_identity"`
}

type impactView struct {
	ChangedFields     []string          `json:"changed_fields"`
	AffectedScenes    []string          `json:"affected_scenes"`
	Recordings        []impactRecording `json:"recordings"`
	StaleDecisions    []string          `json:"stale_decisions"`
	RetainedApprovals []string          `json:"retained_approvals"`
	Listening         []impactJob       `json:"listening"`
}

func Test_CUE_057_LineImpactMatchesCommittedEditInACopy(t *testing.T) {
	f := newImpactFixture(t, "layered-scene@1")
	copyRoot := f.copy(t)
	before := f.call("status")
	history := f.call("history")
	heard := f.call("history", "take:opening-read")
	selected := f.call("check", "01")
	doc := showBookScene(t, f.current, "scene:01", "--project", f.root).sceneDocument
	if doc.Cues[1].Text != impactLine {
		t.Fatal("fixture must start with the original line")
	}
	doc.Cues[1].Text = impactRewrite
	committed := assertSceneWrite(t, f.current, runRecordingCommand(t, "--project", copyRoot, "import", "scene",
		sceneInput(t, doc), "--id", "01", "--base", f.current.Revision))
	assertBookDocument(t, committed, "scene:01", doc, "--project", copyRoot)
	after := runRecordingCommand(t, "--project", copyRoot, "status")
	stale, retained := f.approvalImpactFromCommit(t, before, after, "scene:01")
	assertImpactSet(t, "fixture's actual stale decisions", stale, "script:01", "take:opening-read", "scene:01")
	assertImpactSet(t, "fixture's actual retained approvals", retained, "voice:dispatcher", "take:opening-chime")

	t.Run("line revision", func(t *testing.T) {
		result := f.call("impact", "line", "01", "answer", impactRewrite)
		view := readImpact(t, f.current, result)
		assertImpactSet(t, "changed fields", view.ChangedFields, "text")
		assertImpactSet(t, "affected scenes", view.AffectedScenes, "scene:01")
		assertImpactSet(t, "stale decisions", view.StaleDecisions, stale...)
		assertImpactSet(t, "retained approvals", view.RetainedApprovals, retained...)
		assertImpactSet(t, "listening jobs", view.Listening, impactJob{"scene:01", "performance"})
		assertImpactSet(t, "recording dependencies", view.Recordings,
			importedImpact("scene:01", "performance", "take:opening-read", "changed"),
			importedImpact("scene:01", "chime", "take:opening-chime", "unchanged"))
	})
	t.Run("identical proposals", func(t *testing.T) {
		shown := f.call("show", "brief")
		assertLedgerSuccess(t, shown, f.current)
		brief := readInterview(t, shown)
		for _, args := range [][]string{
			{"impact", "line", "01", "answer", impactLine},
			{"impact", "voice", "dispatcher", dispatcherCard.Direction},
			{"impact", "bible", brief.Text},
			{"impact", "strategy", "layered-scene@1"},
		} {
			t.Run(args[1], func(t *testing.T) {
				view := readImpact(t, f.current, f.call(args...))
				assertEmptyImpact(t, view)
			})
		}
	})
	t.Run("staged script produces the same view", func(t *testing.T) {
		help := f.call("help", "run")
		if help.status != 0 && help.Error.Code == "USAGE" ||
			help.status == 0 && !hasGuidance(help.body, regexp.MustCompile(`--apply\b`)) {
			t.Skip("the script host does not yet advertise staging edits")
		}
		if help.status != 0 {
			t.Fatalf("script help failed: %s", help.body)
		}
		script := fmt.Sprintf("project.scene(\"01\").line(\"answer\").set_text(%q)\nreport(project.impact().summary())\n", impactRewrite)
		cli := f.call("impact", "line", "01", "answer", impactRewrite)
		assertLedgerSuccess(t, cli, f.current)
		staged := runReelCommand(t, script, "--project", f.root, "run", "-")
		assertLedgerSuccess(t, staged, f.current)
		var command struct{ Impact map[string]any }
		var receipt struct {
			Impact  map[string]any
			Reports []map[string]any
		}
		requireOK(t, json.Unmarshal(cli.body, &command))
		requireOK(t, json.Unmarshal(staged.body, &receipt))
		if command.Impact == nil || !reflect.DeepEqual(receipt.Impact, command.Impact) ||
			len(receipt.Reports) != 1 || !reflect.DeepEqual(receipt.Reports[0], command.Impact) {
			t.Errorf("staged impact and its explicit report must equal the CLI dependency view, got %s and %s", staged.body, cli.body)
		}
	})
	assertEquivalentWorkflowResults(t, before, f.call("status"))
	assertEquivalentWorkflowResults(t, history, f.call("history"))
	assertEquivalentWorkflowResults(t, heard, f.call("history", "take:opening-read"))
	assertEquivalentWorkflowResults(t, selected, f.call("check", "01"))
}

func Test_CUE_057_StrategyImpactIdentifiesChangedAndAddedJobs(t *testing.T) {
	f := newImpactFixture(t, "integrated-scene@1")
	result := f.call("impact", "strategy", "layered-scene@1")
	view := readImpact(t, f.current, result)
	assertImpactSet(t, "changed fields", view.ChangedFields, "strategy")
	assertImpactSet(t, "affected scenes", view.AffectedScenes, "scene:01", "scene:closing", "scene:pilot")
	assertImpactSet(t, "recording dependencies", view.Recordings,
		importedImpact("scene:01", "performance", "take:opening-read", "changed"),
		importedImpact("scene:closing", "performance", "take:closing-read", "changed"),
		importedImpact("scene:pilot", "performance", "take:pilot-read", "changed"),
		impactRecording{impactJob: impactJob{"scene:01", "chime"}, Dependency: "added"})
	assertImpactSet(t, "stale decisions", view.StaleDecisions,
		"take:opening-read", "scene:01", "take:closing-read", "scene:closing", "take:pilot-read", "scene:pilot")
	assertImpactSet(t, "listening jobs", view.Listening,
		impactJob{"scene:01", "performance"}, impactJob{"scene:01", "chime"},
		impactJob{"scene:closing", "performance"}, impactJob{"scene:pilot", "performance"})
}

func Test_CUE_058_SharedVoiceAndBibleImpactKeepRequestIdentitySeparate(t *testing.T) {
	f := newImpactFixture(t, "layered-scene@1")
	const newDirection = "Leave a long pause before the final word."
	const newBible = "# Production bible\n\nReview how much silence follows the final beat.\n"
	copyRoot := f.copy(t)
	before := f.call("status")
	card := dispatcherCard
	card.Direction = newDirection
	path := filepath.Join(t.TempDir(), "dispatcher.json")
	writeVoiceCard(t, path, card)
	copyRevision := assertSceneWrite(t, f.current, runRecordingCommand(t, "--project", copyRoot, "import", "voice",
		path, "--id", "dispatcher", "--base", f.current.Revision))
	after := runRecordingCommand(t, "--project", copyRoot, "status")
	stale, retained := f.approvalImpactFromCommit(t, before, after, "scene:01", "scene:closing")
	assertImpactSet(t, "fixture's actual stale decisions", stale, "voice:dispatcher", "scene:01", "scene:closing")
	t.Run("shared voice direction", func(t *testing.T) {
		view := readImpact(t, f.current, f.call("impact", "voice", "dispatcher", newDirection))
		assertImpactSet(t, "changed fields", view.ChangedFields, "direction")
		assertImpactSet(t, "affected scenes", view.AffectedScenes, "scene:01", "scene:closing")
		assertImpactSet(t, "stale decisions", view.StaleDecisions, stale...)
		assertImpactSet(t, "retained approvals", view.RetainedApprovals, retained...)
		assertImpactSet(t, "listening jobs", view.Listening,
			impactJob{"scene:01", "performance"}, impactJob{"scene:closing", "performance"})
		assertImpactSet(t, "recording dependencies", view.Recordings,
			importedImpact("scene:01", "performance", "take:opening-read", "changed"),
			importedImpact("scene:01", "chime", "take:opening-chime", "unchanged"),
			importedImpact("scene:closing", "performance", "take:closing-read", "changed"))
	})
	t.Run("bible guidance without request changes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bible.md")
		writeStory(t, path, newBible)
		updated := assertSceneWrite(t, copyRevision, runRecordingCommand(t, "--project", copyRoot, "import", "document",
			path, "--id", "brief", "--base", copyRevision.Revision))
		assertExchangeBrief(t, updated, "", newBible, "--project", copyRoot)

		view := readImpact(t, f.current, f.call("impact", "bible", newBible))
		assertImpactSet(t, "changed fields", view.ChangedFields, "bible")
		assertImpactSet(t, "affected scenes", view.AffectedScenes, "scene:01", "scene:closing", "scene:pilot")
		assertImpactSet(t, "recording dependencies", view.Recordings,
			importedImpact("scene:01", "performance", "take:opening-read", "unchanged"),
			importedImpact("scene:01", "chime", "take:opening-chime", "unchanged"),
			importedImpact("scene:closing", "performance", "take:closing-read", "unchanged"),
			importedImpact("scene:pilot", "performance", "take:pilot-read", "unchanged"))
		for _, scene := range view.AffectedScenes {
			if !slices.ContainsFunc(view.Listening, func(job impactJob) bool { return job.Scene == scene }) {
				t.Errorf("bible guidance needs a review task for %s even though its recording inputs are unchanged", scene)
			}
		}
	})
}

func Test_CUE_058_ImpactRejectsInvalidTargetsWithoutStaging(t *testing.T) {
	f := newImpactFixture(t, "layered-scene@1")
	for _, tc := range []struct {
		name, code, subject string
		args                []string
	}{
		{"missing scene", "SCENE_NOT_FOUND", "missing-scene", []string{"line", "missing-scene", "answer", impactRewrite}},
		{"missing cue", "", "missing-cue", []string{"line", "01", "missing-cue", impactRewrite}},
		{"sound cue", "", "chime", []string{"line", "01", "chime", impactRewrite}},
		{"retired scene", "SCENE_RETIRED", "outtake", []string{"line", "outtake", "answer", impactRewrite}},
		{"missing voice", "VOICE_NOT_FOUND", "missing-voice", []string{"voice", "missing-voice", "Read calmly."}},
		{"unknown strategy", "", "missing-strategy@1", []string{"strategy", "missing-strategy@1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.call(append([]string{"impact"}, tc.args...)...)
			assertInterviewRejection(t, result)
			if result.Error.Code == "USAGE" || tc.code != "" && result.Error.Code != tc.code {
				t.Errorf("expected a target diagnostic, got %s", result.body)
			}
			assertSceneErrorSubject(t, result, tc.subject)
			var receipt struct{ Impact *impactView }
			requireOK(t, json.Unmarshal(result.body, &receipt))
			if receipt.Impact != nil {
				t.Errorf("rejected target returned staged impact: %s", result.body)
			}
			assertTree(t, f.root, f.tree)
		})
	}
}

func Test_CUE_059_TermsSetAndRemovePreviewMatchActualDependencies(t *testing.T) {
	for _, remove := range []bool{false, true} {
		name := "set"
		if remove {
			name = "remove"
		}
		t.Run(name, func(t *testing.T) {
			f := buildImpactFixture(t, "layered-scene@1", remove, false)
			copyRoot := f.copy(t)
			before := f.call("status")
			history := f.call("history")
			affected := []string{"scene:01", "scene:closing"}
			args := []string{"terms", "--set", impactTerm, impactReading}
			first := glossaryChange{glossaryLine{"scene:01", "answer", "dispatcher"}, impactLine, "Can you see the HAR-ber lite?"}
			second := glossaryChange{glossaryLine{"scene:closing", "return", "dispatcher"}, "Follow the harbor light home.", "Follow the HAR-ber lite home."}
			if remove {
				args = []string{"terms", "--remove", impactTerm}
				first.Before, first.After = first.After, first.Before
				second.Before, second.After = second.After, second.Before
			}

			committed := assertSceneWrite(t, f.current, runRecordingCommand(t, append([]string{"--project", copyRoot},
				append(slices.Clone(args), "--apply", "--base", f.current.Revision)...)...))
			after := runRecordingCommand(t, "--project", copyRoot, "status")
			assertLedgerSuccess(t, after, committed)
			stale, retained := f.approvalImpactFromCommit(t, before, after, affected...)
			// The closing script has a revision request, but the take has no decision.
			assertImpactSet(t, "fixture's actual stale decisions", stale, "script:01", "take:opening-read", "scene:01", "script:closing")
			assertImpactSet(t, "fixture's actual retained approvals", retained, "voice:dispatcher", "take:opening-chime")

			result := f.call(args...)
			lines := readGlossaryPreview(t, result)
			if !slices.Equal(lines.Changes, []glossaryChange{first, second}) || len(lines.Blocked) != 0 {
				t.Errorf("want the two spoken substitutions in scene order, got %+v", lines)
			}
			assertEquivalentWorkflowResults(t, before, f.call("status"))
			assertEquivalentWorkflowResults(t, history, f.call("history"))
			view := readImpact(t, f.current, result)
			assertImpactSet(t, "changed fields", view.ChangedFields, "reading")
			assertImpactSet(t, "affected scenes", view.AffectedScenes, affected...)
			assertImpactSet(t, "stale decisions", view.StaleDecisions, stale...)
			assertImpactSet(t, "retained approvals", view.RetainedApprovals, retained...)
			assertImpactSet(t, "recording dependencies", view.Recordings,
				importedImpact(first.Scene, "performance", "take:opening-read", "changed"),
				importedImpact(first.Scene, "chime", "take:opening-chime", "unchanged"),
				importedImpact(second.Scene, "performance", "take:closing-read", "changed"))
			assertImpactSet(t, "listening jobs", view.Listening,
				impactJob{first.Scene, "performance"}, impactJob{second.Scene, "performance"})
			assertEmptyImpact(t, readImpact(t, committed, runRecordingCommand(t, append([]string{"--project", copyRoot}, args...)...)))
		})
	}
}

type impactFixture struct {
	root    string
	current projectIdentity
	call    func(...string) commandResult
	tree    map[string]treeEntry
}

func newImpactFixture(t *testing.T, strategy string) impactFixture {
	t.Helper()
	return buildImpactFixture(t, strategy, false, true)
}

func buildImpactFixture(t *testing.T, strategy string, withReading, approveClosing bool) impactFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, strategy)
	pilot := voiceCard{Name: "Ferry Pilot", Direction: "Read over the wind."}
	card := filepath.Join(t.TempDir(), "pilot.json")
	writeVoiceCard(t, card, pilot)
	current, _ = importVoice(t, current, card, "pilot", pilot)
	// The isolated chime also mentions the phrase, but it is never spoken.
	opening := readyScene(source)
	opening.Cues[0].Description = "A chime beside the harbor light."
	current = writeBookScene(t, current, "01", opening)
	current = writeBookScene(t, current, "closing", dialogueScene(source,
		spokenCue("return", "dispatcher", "Follow the harbor light home.")))
	current = writeBookScene(t, current, "pilot", dialogueScene(source,
		spokenCue("answer", "pilot", "The harbor lights are all on.")))
	current = writeBookScene(t, current, "outtake", readyScene(source))
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:outtake", "--base", current.Revision,
		"--reason", "Cut the outtake."))
	if withReading {
		current = assertSceneWrite(t, current, runRecordingCommand(t, "terms", "--set", impactTerm, impactReading, "--apply", "--base", current.Revision))
	}

	media := t.TempDir()
	var takes []recordingView
	for _, item := range []struct {
		scene, job, id string
		amplitude      int16
	}{
		{"01", "performance", "opening-read", 2200},
		{"01", "chime", "opening-chime", 3400},
		{"closing", "performance", "closing-read", 4900},
		{"pilot", "performance", "pilot-read", 6300},
	} {
		if item.job == "chime" && strategy != "layered-scene@1" {
			continue
		}
		path := writeRecordingWAV(t, media, item.id+".wav", item.amplitude)
		var take recordingView
		current, take = importRecording(t, current, path, item.scene, item.job, item.id)
		requireOK(t, os.Remove(path))
		takes = append(takes, take)
	}

	// Use an explicit project from a caller with a competing invalid marker.
	caller := t.TempDir()
	t.Chdir(caller)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	call := func(args ...string) commandResult {
		return runRecordingCommand(t, append([]string{"--project", root}, args...)...)
	}
	for _, take := range takes {
		if take.Scene != "scene:closing" {
			assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "Heard the full retained recording.", 0, take.DurationMS)...), current)
		}
	}
	targets := []string{"voice:dispatcher", "voice:pilot", "script:01", "take:opening-read"}
	if strategy == "layered-scene@1" {
		targets = append(targets, "take:opening-chime")
	}
	for _, target := range append(targets, "scene:01", "script:pilot", "take:pilot-read", "scene:pilot") {
		approveTarget(t, current, call, target)
	}
	if approveClosing {
		for _, target := range []string{"script:closing", "take:closing-read", "scene:closing"} {
			approveTarget(t, current, call, target)
		}
	} else {
		status := readApproval(t, current, call("status", "closing"), "script:closing", "pending")
		assertLedgerSuccess(t, call(decideArgs(status, "revise", "producer", "Review the closing wording.")...), current)
	}

	var budget *commandResult
	if help := call("help", "budget"); help.status == 0 {
		set := call("budget", "--set", "250000")
		assertInterviewSuccess(t, set, current.Project)
		current = set.projectIdentity
		baseline := call("budget")
		assertLedgerSuccess(t, baseline, current)
		budget = &baseline
	}
	tree, callerTree := snapshotTree(t, root), snapshotTree(t, caller)
	t.Cleanup(func() {
		if budget != nil {
			assertEquivalentWorkflowResults(t, *budget, call("budget"))
		}
		assertTree(t, root, tree)
		assertTree(t, caller, callerTree)
	})
	return impactFixture{root: root, current: current, call: call, tree: tree}
}

func (f impactFixture) copy(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	requireOK(t, os.CopyFS(root, os.DirFS(f.root)))
	status := func(result commandResult) map[string]any {
		assertLedgerSuccess(t, result, f.current)
		var state map[string]any
		requireOK(t, json.Unmarshal(result.body, &state))
		delete(state, "next_args") // The continuation must use its own project path.
		return state
	}
	if !reflect.DeepEqual(status(f.call("status")), status(runRecordingCommand(t, "--project", root, "status"))) {
		t.Fatal("the copy opened with different committed project state")
	}
	return root
}

func readImpact(t *testing.T, current projectIdentity, result commandResult) impactView {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var receipt struct{ Impact *impactView }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if receipt.Impact == nil {
		t.Fatalf("preview must return the dependency report in impact, got %s", result.body)
	}
	return *receipt.Impact
}

func assertEmptyImpact(t *testing.T, impact impactView) {
	t.Helper()
	if len(impact.ChangedFields)+len(impact.AffectedScenes)+len(impact.Recordings)+len(impact.StaleDecisions)+
		len(impact.RetainedApprovals)+len(impact.Listening) != 0 {
		t.Errorf("identical inputs must yield empty impact, got %+v", impact)
	}
}

func importedImpact(scene, job, take, dependency string) impactRecording {
	return impactRecording{impactJob{scene, job}, take, dependency, "unassessed"}
}

func assertImpactSet[T comparable](t *testing.T, field string, got []T, want ...T) {
	t.Helper()
	if len(got) != len(want) || slices.ContainsFunc(want, func(item T) bool { return !slices.Contains(got, item) }) {
		t.Errorf("%s = %v, want %v", field, got, want)
	}
}

// Compare public ledger states in the copy using the original target scope.
func (f impactFixture) approvalImpactFromCommit(t *testing.T, before, after commandResult, scenes ...string) (stale, retained []string) {
	t.Helper()
	read := func(result commandResult) []approvalStatus {
		t.Helper()
		assertLedgerSuccess(t, result, result.projectIdentity)
		var view struct{ Approvals []approvalStatus }
		requireOK(t, json.Unmarshal(result.body, &view))
		return view.Approvals
	}
	byTarget := make(map[string]approvalStatus)
	for _, approval := range read(after) {
		byTarget[approval.Target] = approval
	}
	targets := make(map[string]bool)
	for _, scene := range scenes {
		// Read the affected scenes' public decision scope at the original base.
		result := f.call("status", strings.TrimPrefix(scene, "scene:"))
		assertLedgerSuccess(t, result, f.current)
		for _, approval := range read(result) {
			targets[approval.Target] = true
		}
	}
	for _, approval := range read(before) {
		if approval.State != "approved" && approval.State != "revision_requested" {
			continue
		}
		switch got := byTarget[approval.Target]; {
		case got.State == "stale":
			stale = append(stale, approval.Target)
		case reflect.DeepEqual(approval, got):
			if approval.State == "approved" && targets[approval.Target] {
				retained = append(retained, approval.Target)
			}
		default:
			t.Errorf("committed edit changed %s from %s to %+v", approval.Target, approval.State, got)
		}
	}
	return stale, retained
}
