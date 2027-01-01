package evals_test

import (
	"bytes"
	"encoding/json"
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
	if len(next.NextArgs) == 0 {
		t.Fatal("next must provide runnable next_args")
	}

	// Bind named inputs on the command line. Marked literal placeholders can
	// also be replaced directly in the supplied script or command.
	bindings := regexp.MustCompile(`\b(args|files)\[["']([^"']+)["']\]`)
	options := regexp.MustCompile(`^--(arg|file)$`)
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
		if answer != nil && regexp.MustCompile(`[<>{}]`).MatchString(value) {
			value = answer(name)
		}
		if file != "" && argv[i] == "--file" {
			value = file
		}
		argv[i+1] = name + "=" + value
		extra = append(extra, name)
	}
	var inputs []string
	for _, match := range bindings.FindAllStringSubmatch(script, -1) {
		if slices.Contains(extra, match[2]) {
			continue
		}
		extra = append(extra, match[2])
		if match[1] == "files" && file != "" {
			inputs = append(inputs, "--file", match[2]+"="+file)
		} else if match[1] == "args" && answer != nil {
			inputs = append(inputs, "--arg", match[2]+"="+answer(match[2]))
		}
	}
	var marks []string
	_ = json.Unmarshal(next.Fill, &marks)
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
	if slices.Contains(argv, "--project") {
		return callScript(t, "", input, previewTime, "", argv...)
	}
	return callScript(t, root, input, previewTime, "", argv...)
}

func applyNextScript(t *testing.T, root string, next nextGuidance, answer func(string) string, file string) {
	t.Helper()
	if next.Script == "" {
		t.Fatalf("task %q must include the script that saves the answer", next.Task)
	}
	result := runNextStep(t, root, next, answer, file)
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
		applyNextScript(t, root, next, nextSceneAnswer, "")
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
		applyNextScript(t, root, next, nextSceneAnswer, "")
		assertAuthoringReadiness(t, root, "ready")
	})

	t.Run("cast a voice", func(t *testing.T) {
		root := recordingProject(t, "layered-scene@2", "")
		commitIntake(t, root, nextBrief, "Finish intake before casting")
		before := evalAt[json.RawMessage](t, root, previewTime, `production.compile(project.scene("07"))`)
		_, next := readNext(t, root)
		requireNextTask(t, next, "cast|voice")
		result := runNextStep(t, root, next, func(name string) string {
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
		result := runNextStep(t, root, next, func(name string) string {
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
