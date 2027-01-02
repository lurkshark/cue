package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const nextBrief = `project.brief.update(title="The Signal", audience="Adults", treatment="A short radio adaptation", narrator="The keeper", sound="A single bell")`

type nextGuidance struct {
	Task, Reason, Actor, Policy string
	NextArgs                    []string `json:"next_args"`
	Script                      string
	Fill, Delivery, Review      json.RawMessage
	Editorial, Approvals, Learn json.RawMessage
	Open                        json.RawMessage
}

func readNext(t *testing.T, root string, refs ...string) (commandResult, nextGuidance) {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", append([]string{"next"}, refs...)...)
	return result, successJSON[nextGuidance](t, result)
}

func requireNextTask(t *testing.T, next nextGuidance, pattern string) {
	t.Helper()
	target := regexp.MustCompile("(?i)" + pattern)
	detail := strings.Join(append([]string{next.Task, next.Reason, next.Script}, next.NextArgs...), " ")
	if !target.MatchString(detail) {
		t.Errorf("task %q and next_args %q do not identify %s", next.Task, next.NextArgs, pattern)
	}
}

func runNextStep(t *testing.T, root string, next nextGuidance, answer func(string) string, file string) commandResult {
	t.Helper()
	return runNextStepWithInputs(t, root, next, answer, file, false)
}

func runFilledNextStep(t *testing.T, root string, next nextGuidance, answer func(string) string, file string) commandResult {
	t.Helper()
	return runNextStepWithInputs(t, root, next, answer, file, true)
}

func runNextStepWithInputs(t *testing.T, root string, next nextGuidance, answer func(string) string, file string, fillOnly bool) commandResult {
	t.Helper()
	argv, input := nextStepInputs(t, next, answer, file, fillOnly)
	if slices.Contains(argv, "--project") {
		root = ""
	}
	return callScript(t, root, input, previewTime, "", argv...)
}

func nextStepInputs(t *testing.T, next nextGuidance, answer func(string) string, file string, fillOnly bool) ([]string, string) {
	t.Helper()
	if len(next.NextArgs) == 0 {
		t.Fatal("next must provide runnable next_args")
	}

	// Bind named inputs on the command line. Marked literal placeholders can
	// also be replaced directly in the supplied script or command.
	bindings := regexp.MustCompile(`\b(args|files)\[["']([^"']+)["']\]`)
	options := regexp.MustCompile(`^--(arg|file)$`)
	var marks []string
	if len(next.Fill) > 0 {
		if err := json.Unmarshal(next.Fill, &marks); fillOnly {
			requireOK(t, err)
		}
	}
	mayFill := func(name string) bool { return !fillOnly || slices.Contains(marks, name) }
	argv := slices.Clone(next.NextArgs)
	script := next.Script
	var extra []string
	for i := 0; i+1 < len(argv); i++ {
		if !options.MatchString(argv[i]) {
			continue
		}
		name, value, hasEquals := strings.Cut(argv[i+1], "=")
		if !hasEquals {
			continue
		}
		if mayFill(name) && file != "" && argv[i] == "--file" {
			value = file
		} else if mayFill(name) && answer != nil && strings.ContainsAny(value, "<>{}") {
			value = answer(name)
		}
		argv[i+1] = name + "=" + value
		extra = append(extra, name)
	}
	var inputs []string
	for _, match := range bindings.FindAllStringSubmatch(script, -1) {
		if slices.Contains(extra, match[2]) || !mayFill(match[2]) {
			continue
		}
		extra = append(extra, match[2])
		if match[1] == "files" && file != "" {
			inputs = append(inputs, "--file", match[2]+"="+file)
		} else if match[1] == "args" && answer != nil {
			inputs = append(inputs, "--arg", match[2]+"="+answer(match[2]))
		}
	}
	for _, mark := range marks {
		if answer == nil || slices.Contains(extra, mark) {
			continue
		}
		for _, token := range []string{"<" + mark + ">", "{{" + mark + "}}", mark} {
			if !strings.ContainsAny(token, "<>{}") {
				continue
			}
			script = strings.ReplaceAll(script, token, answer(mark))
			for i, arg := range argv {
				if arg != next.Script {
					argv[i] = strings.ReplaceAll(arg, token, answer(mark))
				}
			}
		}
	}
	input := ""
	if next.Script != "" {
		if index := slices.Index(argv, next.Script); index >= 0 {
			argv[index] = script
		} else if slices.Contains(argv, "-") {
			input = script
		} else {
			t.Fatalf("next_args %q do not run the script supplied by next", argv)
		}
	}
	if len(inputs) != 0 {
		index := slices.Index(argv, "run")
		if index < 0 {
			t.Fatalf("script inputs require a run command, got %q", argv)
		}
		argv = slices.Insert(argv, index+1, inputs...)
	}
	if fillOnly {
		unfilled := regexp.MustCompile(`<[a-zA-Z_][\w-]*>|\{\{[a-zA-Z_][\w-]*\}\}`)
		for _, text := range append(slices.Clone(argv), input) {
			if match := unfilled.FindString(text); match != "" {
				t.Errorf("filling %v left the required placeholder %s unfilled", marks, match)
			}
		}
	}
	return argv, input
}

func applyNextScript(t *testing.T, root string, next nextGuidance, answer func(string) string, file string) {
	t.Helper()
	saveNextScript(t, root, next, runNextStep(t, root, next, answer, file))
}

func saveNextScript(t *testing.T, root string, next nextGuidance, result commandResult) {
	t.Helper()
	if next.Script == "" {
		t.Fatalf("task %q must include the script that saves the answer", next.Task)
	}
	change := onlyChange(t, decodePreview(t, result))
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Save the answer from the suggested step"))
}

func Test_CUE_634_NextScriptsSaveStoryThenBriefAnswersThenStrategy(t *testing.T) {
	root := authoringProject(t)
	const story = "A lookout signals the ferry with a lantern."
	storyPath := writeScriptInput(t, t.TempDir(), "story.txt", []byte(story))
	_, next := readNext(t, root)
	requireNextTask(t, next, "story")
	if len(next.Fill) == 0 || bytes.Equal(next.Fill, []byte("null")) || bytes.Equal(next.Fill, []byte("[]")) {
		t.Errorf("the story task must mark the required input: %+v", next)
	}
	if next.Reason == "" || next.Actor == "" || next.Policy != "delegated" || len(next.Learn) == 0 {
		t.Errorf("the intake guidance must explain the expected actor and the reason and include policy and learning resources: %+v", next)
	}
	applyNextScript(t, root, next, func(name string) string {
		if name == "id" || name == "source_id" {
			return "story"
		}
		return story
	}, storyPath)
	sources := evalAt[[]string](t, root, previewTime, "[s.text for s in project.sources]")
	if !slices.Contains(sources, story) {
		t.Fatalf("following next did not save the story: %q", sources)
	}

	for _, answer := range []struct{ field, words, value string }{
		{"title", "title|name", "Ferry Watch"},
		{"audience", "audience|listen", "Night workers"},
		{"treatment", "treatment|adapt", "Keep the last signal"},
		{"narrator", "narrator|narration", "The lookout"},
		{"sound", "sound|effects|ambience", "One lantern latch"},
	} {
		_, next = readNext(t, root)
		requireNextTask(t, next, answer.words)
		applyNextScript(t, root, next, func(string) string { return answer.value }, "")
		if missing := evalAt[[]string](t, root, previewTime, briefMissing); slices.Contains(missing, answer.field) {
			t.Fatalf("following next left %s unanswered: %v", answer.field, missing)
		}
		assertBriefIncludes(t, evalAt[string](t, root, previewTime, briefText), answer.value)
	}

	result, next := readNext(t, root)
	requireNextTask(t, next, "strategy")
	for _, strategy := range evalAt[[]intakeStrategy](t, root, previewTime, "project.strategies") {
		if !bytes.Contains(result.body, []byte(strategy.versionedID())) {
			t.Errorf("strategy guidance omits %s: %s", strategy.versionedID(), result.body)
		}
	}
	if !hasGuidance(result.body, regexp.MustCompile(`(?i)\b(speech|dialogue|performance|scene)\b.*\b(effect|ambience|tracks?|layered)\b`)) {
		t.Errorf("strategy guidance should describe production tradeoffs for the available routes: %s", result.body)
	}
	applyNextScript(t, root, next, func(string) string { return "layered-scene@2" }, "")
	assertSelectedStrategy(t, root, "layered-scene@2")
}

func Test_CUE_634_NextExplainsEveryStrategyChoice(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, nextBrief+`
project.add_source("story", "A lookout signals the ferry with a lantern.")`, "Prepare the story and brief")
	if missing := evalAt[[]string](t, root, previewTime, briefMissing); len(missing) != 0 {
		t.Fatalf("the strategy fixture still needs brief answers: %v", missing)
	}
	strategies := evalAt[[]intakeStrategy](t, root, previewTime, "project.strategies")
	if len(strategies) < 2 {
		t.Fatalf("the strategy fixture needs competing choices: %+v", strategies)
	}
	result, next := readNext(t, root)
	requireNextTask(t, next, "strategy")
	for _, strategy := range strategies {
		requireStrategyExplanation(t, result.body, strategy)
	}
}

func requireStrategyExplanation(t *testing.T, body []byte, strategy intakeStrategy) {
	t.Helper()
	id := strategy.versionedID()
	// Examine only a record that identifies this choice. Guidance for a
	// different choice, or a single paragraph outside the choices, cannot
	// supply its explanation.
	explained := containsDeliveryRecord(body, func(choice map[string]any) bool {
		identified := false
		var descriptions []string
		for _, value := range choice {
			if text, ok := value.(string); ok {
				switch text {
				case id, "strategy:" + id:
					identified = true
				default:
					descriptions = append(descriptions, text)
				}
			}
		}
		if !identified {
			return false
		}
		detail := strings.Join(descriptions, " ")
		switch strategy.Layout {
		case "integrated":
			return regexp.MustCompile(`(?i)\b(whole|complete|single|one) (?:\w+ ){0,2}(scene|performance|generation|take)\b`).MatchString(detail) ||
				regexp.MustCompile(`(?i)\b(generat\w*|record\w*)\b.*\btogether\b`).MatchString(detail)
		case "layered":
			return regexp.MustCompile(`(?i)\b(separat\w*|independent\w*|layer\w*|isolat\w*)\b`).MatchString(detail) &&
				regexp.MustCompile(`(?i)\b(dialogue|speech|voices?|effects?|ambience|tracks?)\b`).MatchString(detail)
		}
		return false
	})
	if !explained {
		t.Errorf("strategy %s must have its own explanation of %s production: %s", id, strategy.Layout, body)
	}
}

func nextSceneAnswer(name string) string {
	switch {
	case strings.Contains(name, "voice"), strings.Contains(name, "speaker"):
		return "keeper"
	case strings.Contains(name, "source"):
		return "story"
	case strings.Contains(name, "scene"), name == "id":
		return "07"
	case strings.Contains(name, "line") && strings.Contains(name, "id"):
		return "opening"
	case strings.Contains(name, "take") && strings.Contains(name, "id"):
		return "local-signal"
	case strings.Contains(name, "job"):
		return "performance"
	default:
		return "The keeper sees the signal."
	}
}

func Test_CUE_635_NextMovesAStoryTowardASceneAndRecording(t *testing.T) {
	t.Run("write a scene", func(t *testing.T) {
		root := authoringProject(t)
		commitIntake(t, root, nextBrief+`
project.add_source("story", "A keeper signals the ferry.")
project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
project.set_strategy("integrated-scene@2")`, "Prepare the story and one voice")
		_, next := readNext(t, root)
		requireNextTask(t, next, "scene")
		saveNextScript(t, root, next, runFilledNextStep(t, root, next, nextSceneAnswer, ""))
		if count := evalAt[int](t, root, previewTime, "len(project.scenes)"); count != 1 {
			t.Errorf("the guidance should save the first scene, got %d", count)
		}
	})

	t.Run("complete a draft", func(t *testing.T) {
		root := authoringProject(t)
		commitIntake(t, root, nextBrief+`
story = project.add_source("story", "A keeper signals the ferry.")
voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
scene = project.add_scene("07", title="The pier", source=story)
scene.say(voice, "The lantern is moving.", id="opening")
project.set_strategy("integrated-scene@2")`, "Save a draft without a beat")
		assertAuthoringReadiness(t, root, "draft", "beat")
		_, next := readNext(t, root)
		requireNextTask(t, next, "beat")
		saveNextScript(t, root, next, runFilledNextStep(t, root, next, nextSceneAnswer, ""))
		assertAuthoringReadiness(t, root, "ready")
	})

	t.Run("cast a voice", func(t *testing.T) {
		root := recordingProject(t, "layered-scene@2", "")
		commitIntake(t, root, nextBrief, "Finish intake before casting")
		before := evalAt[json.RawMessage](t, root, previewTime, `production.compile(project.scene("07"))`)
		_, next := readNext(t, root)
		requireNextTask(t, next, "cast|voice")
		result := runFilledNextStep(t, root, next, func(name string) string {
			if name == "voice_id" {
				return "keeper"
			}
			return "synthetic-keeper-voice"
		}, "")
		successJSON[json.RawMessage](t, result)
		if slices.Contains(next.NextArgs, "run") {
			output := decodePreview(t, result)
			if len(output.Changes) != 0 {
				receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, output).ID, "Commit the proposed casting choice"))
			}
		}
		after := evalAt[json.RawMessage](t, root, previewTime, `production.compile(project.scene("07"))`)
		if bytes.Equal(before, after) && evalAt[int](t, root, previewTime, "len(project.orders)") == 0 {
			t.Errorf("following the casting guidance changed neither the recording requests nor any audition orders: %s", result.body)
		}
	})

	t.Run("record a ready scene", func(t *testing.T) {
		root := recordingProject(t, "layered-scene@2", `voice.set_provider_voice("synthetic-keeper-voice")`)
		commitIntake(t, root, nextBrief, "Finish intake before recording")
		path, _ := recordingWAV(t, t.TempDir(), "local.wav", 2, 48*160, 1300)
		_, next := readNext(t, root)
		requireNextTask(t, next, "record|order|take")
		if before := evalAt[[]int](t, root, previewTime, "[len(project.takes), len(project.orders)]"); !slices.Equal(before, []int{0, 0}) {
			t.Fatalf("fixture must have neither a recording nor an order, got %v", before)
		}
		result := runFilledNextStep(t, root, next, func(name string) string {
			if name == "id" {
				return "local-signal"
			}
			return nextSceneAnswer(name)
		}, path)
		successJSON[json.RawMessage](t, result)
		if slices.Contains(next.NextArgs, "run") {
			output := decodePreview(t, result)
			if len(output.Changes) != 0 {
				receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, output).ID, "Install the suggested recording"))
			}
		}
		takes := evalAt[[]json.RawMessage](t, root, previewTime, "project.takes")
		orders := evalAt[[]json.RawMessage](t, root, previewTime, "project.orders")
		if len(takes)+len(orders) == 0 {
			t.Errorf("the suggested recording step saved neither a recording nor an order: %s", result.body)
		}
	})
}

func Test_CUE_635_NextCastsWhenADraftNeedsItsFirstLine(t *testing.T) {
	const line = "I can see the ferry now."
	for _, scope := range []struct {
		name string
		refs []string
	}{
		{name: "project"},
		{name: "scene", refs: []string{"scene:07"}},
	} {
		t.Run(scope.name, func(t *testing.T) {
			for _, cast := range []struct{ name, setup, voiceID string }{
				{name: "empty cast", voiceID: "iris"},
				{name: "existing cast", setup: `project.add_voice("lookout", name="Lookout", direction="Quiet and deliberate")`, voiceID: "lookout"},
			} {
				t.Run(cast.name, func(t *testing.T) {
					root := authoringProject(t)
					commitIntake(t, root, nextBrief+`
story = project.add_source("story", "A lookout signals the ferry with a lantern.")
project.set_strategy("integrated-scene@2")
scene = project.add_scene("07", title="The pier", source=story)
scene.set_beat("The lookout sees the ferry.")
`+cast.setup, "Save a draft with no dialogue")
					assertAuthoringReadiness(t, root, "draft", "spoken line")

					answer := func(name string) string {
						switch name {
						case "voice_id", "speaker_id", "id":
							return cast.voiceID
						case "name", "voice_name", "speaker_name":
							return "Lookout"
						case "cue_id", "line_id":
							return "arrival"
						case "line", "text", "dialogue":
							return line
						default:
							return "Clear and steady"
						}
					}
					var lastTask string
					var voiceIDs []string
					for step := 0; step < 2; step++ {
						_, next := readNext(t, root, scope.refs...)
						lastTask = next.Task
						saveNextScript(t, root, next, runFilledNextStep(t, root, next, answer, ""))
						voiceIDs = evalAt[[]string](t, root, previewTime, "[voice.id for voice in project.voices]")
						if len(voiceIDs) != 1 || (cast.setup != "" && voiceIDs[0] != cast.voiceID) {
							t.Fatalf("applying %q saved cast %v, want one voice and reuse of the existing voice when present", lastTask, voiceIDs)
						}
						if evalAt[string](t, root, previewTime, authoringScene+".status") == "ready" {
							break
						}
					}

					assertAuthoringReadiness(t, root, "ready")
					script := evalAt[struct{ Roles []string }](t, root, previewTime, authoringScene+".script")
					if !slices.Equal(script.Roles, voiceIDs) {
						t.Errorf("the scene uses roles %v, want the saved voice %v", script.Roles, voiceIDs)
					}
					assertScriptIncludes(t, evalAt[string](t, root, previewTime, authoringScene+".script.text"), line)
					_, next := readNext(t, root, scope.refs...)
					if next.Task == lastTask {
						t.Errorf("next still asks for %q after the scene has dialogue", lastTask)
					}
					requireNextTask(t, next, "record|order|take|provider")
				})
			}
		})
	}
}

type nextStatus struct {
	Production, Listening, Editorial, Approvals json.RawMessage
}

func decodeNextStatus(t *testing.T, status json.RawMessage) nextStatus {
	t.Helper()
	var parts nextStatus
	requireOK(t, json.Unmarshal(status, &parts))
	for name, part := range map[string]json.RawMessage{
		"production": parts.Production, "listening": parts.Listening,
		"editorial": parts.Editorial, "approvals": parts.Approvals,
	} {
		if len(part) == 0 || bytes.Equal(part, []byte("null")) {
			t.Errorf("status must expose %s independently: %s", name, status)
		}
	}
	return parts
}

type nextReviewFields struct {
	Heard, Remaining json.RawMessage
}

type nextApprovalFields struct {
	Pending  *int
	Blocking json.RawMessage
}

func requireSharedNextFacts(t *testing.T, next nextGuidance, status nextStatus, ref string, from, to int, expectedPending int) {
	t.Helper()
	for _, view := range []struct {
		name      string
		listening json.RawMessage
		approvals json.RawMessage
	}{
		{"next", next.Review, next.Approvals},
		{"status", status.Listening, status.Approvals},
	} {
		var listening nextReviewFields
		var approvals nextApprovalFields
		if err := json.Unmarshal(view.listening, &listening); err != nil {
			t.Errorf("%s must show heard and remaining listening facts: %s", view.name, view.listening)
		}
		if err := json.Unmarshal(view.approvals, &approvals); err != nil {
			t.Errorf("%s must show pending and blocking approval facts: %s", view.name, view.approvals)
		}
		if !containsListeningRangeFor(listening.Heard, ref, from, to) {
			t.Errorf("%s must report %s heard from %d to %d ms: %s", view.name, ref, from, to, listening.Heard)
		}
		if to < 400 && !containsListeningRangeFor(listening.Remaining, ref, to, 400) {
			t.Errorf("%s must report %s unheard from %d to 400 ms: %s", view.name, ref, to, listening.Remaining)
		}
		if to == 400 && containsExactValue(listening.Remaining, ref) {
			t.Errorf("%s must remove %s from remaining work after hearing it all: %s", view.name, ref, listening.Remaining)
		}
		if approvals.Pending == nil || expectedPending >= 0 && *approvals.Pending != expectedPending ||
			expectedPending < 0 && *approvals.Pending < 1 {
			t.Errorf("%s has the wrong pending approvals for %s: %s", view.name, ref, view.approvals)
		}
		blocking := string(bytes.TrimSpace(approvals.Blocking))
		hasBlocker := !slices.Contains([]string{"", "null", `""`, "[]", "{}", "false", "0"}, blocking)
		if hasBlocker != (expectedPending != 0) {
			t.Errorf("%s has the wrong approval blocker for %s: %s", view.name, ref, view.approvals)
		}
	}
	for _, dimension := range []struct {
		next, status json.RawMessage
		fields       []string
	}{
		{next.Review, status.Listening, []string{"heard", "remaining"}},
		{next.Approvals, status.Approvals, []string{"pending", "blocking"}},
	} {
		var nextFacts, statusFacts map[string]json.RawMessage
		if json.Unmarshal(dimension.next, &nextFacts) != nil || json.Unmarshal(dimension.status, &statusFacts) != nil {
			continue
		}
		for _, name := range dimension.fields {
			if len(nextFacts[name]) == 0 || len(statusFacts[name]) == 0 {
				t.Errorf("next and status must both show %s: next %s, status %s", name, dimension.next, dimension.status)
				continue
			}
			assertEqualJSON(t, nextFacts[name], statusFacts[name])
		}
	}
}

func containsListeningRangeFor(raw json.RawMessage, ref string, start, end int) bool {
	return containsDeliveryRecord(raw, func(row map[string]any) bool {
		if !containsValue(row["ref"], ref) && !containsValue(row["scene"], ref) && !containsValue(row["source"], ref) {
			return false
		}
		encoded, err := json.Marshal(row)
		return err == nil && containsIssueRange(encoded, float64(start), float64(end))
	})
}

func Test_CUE_640_StatusAndNextAgreeOnListeningAndApprovalsAtBothScopes(t *testing.T) {
	root := nextPriorityProject(t, 2)
	approveDeliveryScenes(t, root, "08")
	approveDecisionTargets(t, root, "script:07", "take:chapter-07")
	requireApprovalState(t, root, "scene:08", "approved")
	render := programRenderRef(t, renderProgram(t, root))
	requirePublicationRejection(t, runRecordingScript(t, root, "", publishCode(render)), "07")

	half := listenAt(t, root, previewTime, "take:chapter-07", "--start", "0", "--end", "125")
	attestHeard(t, root, previewTime, half.Audio.ID, "Heard the first 125 ms of the first take")
	attestNextScene(t, root, "take:chapter-08")
	unheard := clipRange(125, 400)
	assertCoverage(t, root, "07", "take:chapter-07", "raw", "partial", 125*48, 400*48, &unheard)
	assertCoverage(t, root, "08", "take:chapter-08", "raw", "complete", 400*48, 400*48, nil)

	t.Run("whole project", func(t *testing.T) {
		_, next := readNext(t, root)
		status := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, "project.status()"))
		requireSharedNextFacts(t, next, status, "take:chapter-07", 0, 125, -1)
		if !containsListeningRangeFor(next.Review, "take:chapter-08", 0, 400) ||
			!containsListeningRangeFor(status.Listening, "take:chapter-08", 0, 400) {
			t.Errorf("project-wide views must include the second take's listening too: next %s, status %s", next.Review, status.Listening)
		}
	})
	for _, check := range []struct {
		scene, take, otherTake string
		end, pending           int
	}{
		{"scene:07", "take:chapter-07", "take:chapter-08", 125, 1},
		{"scene:08", "take:chapter-08", "take:chapter-07", 400, 0},
	} {
		t.Run(check.scene, func(t *testing.T) {
			status := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, fmt.Sprintf("project.status(ref=%q)", check.scene)))
			_, next := readNext(t, root, check.scene)
			requireSharedNextFacts(t, next, status, check.take, 0, check.end, check.pending)
			if containsExactValue(next.Review, check.otherTake) || containsExactValue(status.Listening, check.otherTake) {
				t.Errorf("scoped listening for %s includes %s: next %s, status %s", check.scene, check.otherTake, next.Review, status.Listening)
			}
		})
	}
}

func Test_CUE_640_StatusSharesNextFactsAndSeesStagedState(t *testing.T) {
	root := recordedProgram(t, 2)
	commitIntake(t, root, nextBrief, "Finish the intake")
	fileIssue(t, root, "chapter-break", `project.scene("07").take("performance").audio`, 20, 55, "")
	commitIntake(t, root, addProgramScene("09", ""), "Write an unrecorded third scene")
	_, next := readNext(t, root)
	for _, name := range []string{"heard", "remaining"} {
		var review map[string]json.RawMessage
		if json.Unmarshal(next.Review, &review) != nil || len(review[name]) == 0 {
			t.Errorf("next review must describe %s independently: %s", name, next.Review)
		}
	}
	for _, name := range []string{"pending", "blocking"} {
		var approvals map[string]json.RawMessage
		if json.Unmarshal(next.Approvals, &approvals) != nil || len(approvals[name]) == 0 {
			t.Errorf("next approvals must describe %s independently: %s", name, next.Approvals)
		}
	}
	status := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, "project.status()"))
	for _, summary := range []struct {
		name, ref string
		raw       json.RawMessage
	}{
		{"next editorial", "chapter-break", next.Editorial},
		{"status editorial", "chapter-break", status.Editorial},
		{"status production", "scene:09", status.Production},
	} {
		if !bytes.Contains(summary.raw, []byte(summary.ref)) {
			t.Errorf("%s must expose %s: %s", summary.name, summary.ref, summary.raw)
		}
	}
	if len(coverageEntries(status.Listening)) == 0 {
		t.Errorf("status listening must preserve range coverage: %s", status.Listening)
	}
	scoped := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, `project.status(ref="scene:07")`))
	if bytes.Contains(scoped.Production, []byte("scene:09")) || !bytes.Contains(scoped.Editorial, []byte("chapter-break")) {
		t.Errorf("scoped status must include the scene's issue and exclude unrelated production work: %+v", scoped)
	}

	const scopedNew = `project.status(ref="scene:working-signal")`
	_, staged := preview(t, root, previewTime, addProgramScene("working-signal", "")+
		"report(project.status())\nreport("+scopedNew+")")
	requireAuthoringReports(t, staged, 2)
	for _, report := range staged.Reports {
		if !containsExactValue(decodeNextStatus(t, report).Production, "scene:working-signal") {
			t.Errorf("working status must include the newly staged scene: %s", report)
		}
	}
	onlyChange(t, staged)
	if committed := evalAt[json.RawMessage](t, root, previewTime, "project.status()"); bytes.Contains(committed, []byte("working-signal")) {
		t.Errorf("running staged status published its working scene: %s", committed)
	}
}

func Test_CUE_641_StatusIsCompactAfterFinishing(t *testing.T) {
	root := recordedProgram(t, 1)
	commitIntake(t, root, nextBrief, "Finish the intake")
	approveDeliveryScenes(t, root, "07")
	render := programRenderRef(t, renderProgram(t, root))
	delivery := applyPublication(t, root, render)
	recordProducerDeliveryDecision(t, root, previewTime, delivery, "approve", "The producer approves this delivery")
	page := listenAt(t, root, previewTime, "scene:07")
	attestHeard(t, root, previewTime, page.Audio.ID, "Listened to the complete scene")
	page = listenAt(t, root, previewTime, delivery)
	attestHeard(t, root, previewTime, page.Audio.ID, "Listened to the final delivery")
	status := evalAt[json.RawMessage](t, root, previewTime, "project.status()")
	parts := decodeNextStatus(t, status)
	if len(status) >= 8000 || !bytes.Contains(parts.Production, []byte(delivery)) {
		t.Errorf("completed status should concisely identify the delivery, got %d bytes: %s", len(status), status)
	}
}

func nextAt(t *testing.T, root string, now time.Time) (commandResult, nextGuidance) {
	t.Helper()
	result := callScript(t, root, "", now, "", "next")
	return result, successJSON[nextGuidance](t, result)
}
