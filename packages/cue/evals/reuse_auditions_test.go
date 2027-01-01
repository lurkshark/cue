package evals_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	auditionVoice     = `project.voice("visitor")`
	auditionLine      = `The early ferry reaches Élan before our shift.`
	auditionSpoken    = `The early ferry reaches Ay-lahn before our shift.`
	auditionDirection = `Warm and quietly amused`
)

func auditionFixture(t *testing.T) string {
	t.Helper()
	root := recordingProject(t, "integrated-scene@2", `
visitor = project.add_voice("visitor", name="Visitor", direction="Warm and quietly amused")
visitor.set_provider_voice("unrelated-provider-voice")
scene.line("opening").set_text("The keeper speaks from the station.")
scene.effect("bell", description="An unrelated copper bell", id="signal", duration_ms=400)
project.glossary.set("Élan", "Ay-lahn")
`)
	setOrderBudget(t, root, previewTime, 100000)
	return root
}

func auditionExpression(voice, line, direction string) string {
	extra := ""
	if direction != "" {
		extra = fmt.Sprintf(", direction=%q", direction)
	}
	return fmt.Sprintf("production.audition(%s, %s%s)", voice, line, extra)
}

func auditionForText(line, direction string) string {
	return auditionExpression(auditionVoice, fmt.Sprintf("%q", line), direction)
}

func sampleRequest(t *testing.T, root, expression string) explicitRequest {
	t.Helper()
	requests := evalAt[[]explicitRequest](t, root, previewTime, requestFields("["+expression+"]"))
	if len(requests) != 1 {
		t.Fatalf("expected a single sample request, got %+v", requests)
	}
	return requests[0]
}

func submitAuditionInput(t *testing.T, root, expression string) planningSeedInput {
	t.Helper()
	order := createOrder(t, root, previewTime, "["+expression+"]", "Record the sample via the simulated provider")
	authorizeSubmit(t, root, order, *order.Estimate)
	audio := fixtureSpeech(t)
	var sent planningSeedInput
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		body, err := speechRequest(req)
		if err == nil {
			err = json.Unmarshal(body, &sent)
		}
		return speechResponse(http.StatusOK, "audio/mpeg", audio), err
	})
	orderSubmittedParts(t, result, true)
	assertSubmitState(t, result, order.Parts[0], "recorded")
	return sent
}

func Test_CUE_602_AuditionReadsOnlyOneDirectedLineWithGlossaryAndNoAttachments(t *testing.T) {
	root := auditionFixture(t)
	reference, _ := recordingWAV(t, t.TempDir(), "visitor.wav", 2, 48*2200, 1600)
	change := saveRecordingScript(t, root, "", auditionVoice+`.set_reference(files["visitor"].audio)`, "visitor="+reference)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the visitor's synthetic reference for ordinary generation", "visitor"))
	_, output := preview(t, root, previewTime, "report("+auditionForText(auditionLine, "")+".summary())")
	if len(output.Changes) != 0 {
		t.Errorf("building a request staged changes: %+v", output.Changes)
	}
	for _, tc := range []struct{ name, expression, spoken, direction string }{
		{"voice outside the scene", auditionForText(auditionLine, ""), auditionSpoken, auditionDirection},
		{"scene line with a different voice", auditionExpression(auditionVoice, authoringScene+`.line("opening")`, "Direct and alert"), "The keeper speaks from the station.", "Direct and alert"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := sampleRequest(t, root, tc.expression)
			if request.Digest == "" || strings.Count(request.Prompt, tc.spoken) != 1 || !strings.Contains(request.Prompt, tc.direction) || len(request.References) != 0 {
				t.Errorf("audition should send one directed dry line and no reference: %+v", request)
			}
			for _, forbidden := range []string{"Élan", "An unrelated copper bell", "Quiet and deliberate", "unrelated-provider-voice", "The keeper notices a signal."} {
				if strings.Contains(request.Prompt, forbidden) {
					t.Errorf("audition prompt included unrelated input %q: %s", forbidden, request.Prompt)
				}
			}
			sent := submitAuditionInput(t, root, tc.expression)
			if sent.Input != request.Prompt || len(sent.References) != 0 {
				t.Errorf("provider did not receive the same single dry reading: %.350s with %d references", sent.Input, len(sent.References))
			}
		})
	}
}

func Test_CUE_602_AuditionValidatesSpokenWordCountAndWarnsOnShortLines(t *testing.T) {
	root := auditionFixture(t)
	for _, line := range []string{"   ", strings.TrimSpace(strings.Repeat("word ", 26))} {
		failed := callScript(t, root, "", previewTime, "", "eval", auditionForText(line, ""))
		scriptFailure(t, failed, "INVALID_AUDITION_LINE")
	}
	for _, count := range []int{5, 6, 25} {
		line := strings.TrimSpace(strings.Repeat("word ", count))
		result := callScript(t, root, "", previewTime, "", "eval", auditionForText(line, "")+".summary()")
		summary := evalValue[map[string]json.RawMessage](t, result)
		var messages []string
		for _, key := range []string{"warning", "warnings", "guidance"} {
			if data := summary[key]; data != nil {
				messages = append(messages, string(data))
			}
		}
		warned := strings.Contains(strings.ToLower(strings.Join(messages, " ")), "short") ||
			(count < 6 && len(summary["warnings"]) > 2 && !bytes.Equal(summary["warnings"], []byte("null")))
		if warned != (count < 6) {
			t.Errorf("%d spoken words gave short-line warning %t: %s", count, warned, result.body)
		}
	}
}

func Test_CUE_603_LineTestUsesOnlyPermittedReferenceAndBoundsLongExcerpt(t *testing.T) {
	root := auditionFixture(t)
	const line = authoringScene + `.line("opening")`
	const test = `production.test_line(` + auditionVoice + ", " + line
	const whole = "The early ferry reaches Élan before our shift."
	commitIntake(t, root, line+fmt.Sprintf(".set_text(%q)", whole), "Save the canonical short reading")
	blocked := callScript(t, root, "", previewTime, "", "eval", test+")")
	if blocked.status == 0 {
		view := evalValue[map[string]json.RawMessage](t, blocked)
		if string(view["action"]) != `"blocked"` {
			t.Errorf("line test without a permitted reference was available: %s", blocked.body)
		}
	} else {
		requireOrderRefusal(t, blocked, "reference|permission")
	}
	reference, original := recordingWAV(t, t.TempDir(), "test-reference.wav", 2, 48*2600, 1700)
	change := saveRecordingScript(t, root, "", auditionVoice+`.set_reference(files["visitor"].audio)`, "visitor="+reference)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the requested voice reference", "visitor"))
	_, prepared := preparedVoiceAudio(t, reference, original)
	request := sampleRequest(t, root, test+")")
	if !strings.Contains(request.Prompt, auditionSpoken) || len(request.References) != 1 || !containsExactValue(request.References[0], bytesDigest(prepared)) {
		t.Errorf("whole-line test did not use exact permitted reference and reading: %+v", request)
	}
	wire := submitAuditionInput(t, root, test+")")
	if wire.Input != request.Prompt || len(wire.References) != 1 || wire.References[0].Audio.Data != "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(prepared) {
		t.Errorf("provider did not receive the line test and exact prepared attachment: %.350s with %d references", wire.Input, len(wire.References))
	}
	long := strings.Repeat("before ", 28) + "the ferry reaches Élan before dawn " + strings.Repeat("after ", 28) + "the shift."
	commitIntake(t, root, line+fmt.Sprintf(".set_text(%q)", long), "Save a line too long for a whole-line test")
	canonical := evalAt[string](t, root, previewTime, line+".text")
	scriptFailure(t, callScript(t, root, "", previewTime, "", "eval", test+")"), "INVALID_AUDITION_LINE")
	excerpt := sampleRequest(t, root, test+`, term="Élan")`)
	_, dialogue, found := strings.Cut(excerpt.Prompt, "Dialogue: ")
	if !found {
		lines := strings.Split(strings.TrimSpace(excerpt.Prompt), "\n")
		dialogue = lines[len(lines)-1]
	}
	if words := len(strings.Fields(dialogue)); words < 3 || words > 25 || !strings.Contains(dialogue, "reaches Ay-lahn before") {
		t.Errorf("test excerpt should keep context around the pronounced term and fit 25 words: %q", dialogue)
	}
	if len(excerpt.References) != 1 || !containsExactValue(excerpt.References[0], bytesDigest(prepared)) {
		t.Errorf("excerpt lost the permitted voice reference: %+v", excerpt)
	}
	if after := evalAt[string](t, root, previewTime, line+".text"); after != canonical || canonical != long {
		t.Errorf("optional excerpt altered canonical line: %q -> %q", canonical, after)
	}
}

type planPronunciationCheck struct {
	Term           string
	Evidence       []struct{ Voice, Take, Kind string }
	SuggestedTests []struct{ Voice string } `json:"suggested_tests"`
}

func pronunciationPlan(t *testing.T, root string) ([]planPronunciationCheck, int64) {
	t.Helper()
	plan := evalAt[struct {
		Checks []planPronunciationCheck `json:"pronunciation_checks"`
		Total  *int64                   `json:"total_micros"`
	}](t, root, previewTime, planAll)
	if plan.Total == nil {
		t.Fatal("pronunciation fixture has no priced production total")
	}
	return plan.Checks, *plan.Total
}

func Test_CUE_604_PronunciationPlanOnlySuggestsTestsForUncoveredActiveVoices(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
caller = project.add_voice("caller", name="Caller", direction="Clear")
caller.set_provider_voice("offline-caller")
third = project.add_voice("retired", name="Retired", direction="Plain")
third.set_provider_voice("offline-retired")
scene.line("opening").set_text("The keeper can see Élan from Beacon Point.")
second = project.add_scene("08", title="The other side", source=story)
second.set_beat("The caller takes over.")
second.say(caller, "The ferry is still near Élan at sunrise.", id="reply")
second.say(caller, "Élan is clear now.", id="repeat")
retired = project.add_scene("09", title="Cutaway", source=story)
retired.set_beat("A sound beyond the harbor.")
retired.say(third, "Élan and Beacon Point are visible from here.", id="cut")
project.glossary.set("Élan", "Ay-lahn")
project.glossary.set("Beacon Point", "Bee-con Point")
`)
	commitIntake(t, root, `project.scene("09").retire("Cut the retired voice")`, "Keep only active speaking voices")
	setOrderBudget(t, root, previewTime, 100000)
	recorded := submitReusableRecording(t, root, performanceRequests, "Record the keeper's full performance")
	caller := `project.voice("caller")`
	path, _ := recordingWAV(t, t.TempDir(), "caller-reference.wav", 2, 48*2200, 1700)
	change := saveRecordingScript(t, root, "", caller+`.set_reference(files["caller"].audio)`, "caller="+path)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit a synthetic pronunciation reference", "caller"))
	checks, before := pronunciationPlan(t, root)
	remaining := evalAt[int64](t, root, previewTime, `production.compile(project.scene("08"))[0].estimate_micros`)
	if before != remaining {
		t.Errorf("production total = %d, want only the uncovered scene's %d-micro estimate", before, remaining)
	}
	if len(checks) != 1 || checks[0].Term != "Élan" {
		t.Fatalf("expected a single term spoken by two active voices, got %+v", checks)
	}
	check := checks[0]
	if len(check.Evidence) != 1 || check.Evidence[0].Voice != "keeper" || check.Evidence[0].Take != recorded.Take ||
		len(check.SuggestedTests) != 1 || check.SuggestedTests[0].Voice != "caller" {
		t.Errorf("expected keeper's recorded evidence and one caller suggestion: %+v", check)
	}
	test := `production.test_line(` + caller + `, project.scene("08").line("reply"), term="Élan")`
	optional := submitReusableRecording(t, root, "["+test+"]", "Record the optional pronunciation excerpt")
	checks, after := pronunciationPlan(t, root)
	if len(checks) != 1 || len(checks[0].SuggestedTests) != 0 || !slices.ContainsFunc(checks[0].Evidence, func(e struct{ Voice, Take, Kind string }) bool {
		return e.Voice == "caller" && e.Take == optional.Take
	}) {
		t.Errorf("the retained line test must cover caller without another suggestion: %+v", checks)
	}
	if before != after {
		t.Errorf("optional pronunciation recording changed the production total from %d to %d", before, after)
	}
}

type roleHistory struct {
	Line, Text, Direction, State, Take string
	SpokenLine                         string `json:"spoken_line"`
}

func auditionHistory(t *testing.T, root, voice string) []roleHistory {
	t.Helper()
	return evalAt[[]roleHistory](t, root, previewTime, voice+".auditions")
}

func Test_CUE_605_AuditionHistoryKeepsOrderedTextDirectionsStatesAndTake(t *testing.T) {
	root := auditionFixture(t)
	lines := []string{auditionLine, "The next ferry passes Élan in the evening.", "Lights at Élan mark the way across the water."}
	spoken := []string{auditionSpoken, "The next ferry passes Ay-lahn in the evening.", "Lights at Ay-lahn mark the way across the water."}
	directions := []string{auditionDirection, "Brisk but reassuring", "With a long pause before the final word"}
	orders := make([]orderEstimate, len(lines))
	for i, line := range lines {
		orders[i] = createOrder(t, root, previewTime.Add(time.Duration(i)*time.Minute), "["+auditionForText(line, directions[i])+"]", "Audition reading")
		if orders[i].Estimate == nil || *orders[i].Estimate <= 0 {
			t.Fatalf("audition %d must have a positive estimate: %+v", i, orders[i])
		}
		scriptFailure(t, authorOrderGrant(t, root, previewTime, orders[i].ID, 10000, "Try the previous reserve"), "INSUFFICIENT_RESERVE")
		authorizeSubmit(t, root, orders[i], *orders[i].Estimate)
	}
	audio := fixtureSpeech(t)
	accepted := submitAt(t, root, orders[0], previewTime.Add(3*time.Minute), checkedSpeech(t, http.StatusOK, "audio/mpeg", audio))
	orderSubmittedParts(t, accepted, true)
	part := assertSubmitState(t, accepted, orders[0].Parts[0], "recorded")
	pending := submitAt(t, root, orders[1], previewTime.Add(4*time.Minute), func(req *http.Request) (*http.Response, error) {
		_, err := speechRequest(req)
		if err != nil {
			return nil, err
		}
		return nil, io.ErrUnexpectedEOF
	})
	orderSubmittedParts(t, pending, false)
	rejected := submitAt(t, root, orders[2], previewTime.Add(5*time.Minute), checkedSpeech(t, http.StatusBadRequest, "application/json", []byte(`{"error":{"message":"Synthetic refusal"}}`)))
	orderSubmittedParts(t, rejected, false)
	history := auditionHistory(t, root, auditionVoice)
	if len(history) != len(lines) {
		t.Fatalf("expected all three ordered auditions, got %+v", history)
	}
	for i, item := range history {
		text := item.SpokenLine
		if text == "" {
			text = item.Text
		}
		if text != spoken[i] || item.Direction != directions[i] || item.Line != "" && item.Line != lines[i] {
			t.Errorf("history entry %d changed the sent reading: %+v", i, item)
		}
	}
	if history[0].State != "playable" && history[0].State != "recorded" || history[0].Take != part.Take ||
		history[1].State != "pending" && history[1].State != "uncertain" || history[1].Take != "" ||
		history[2].State != "failed" || history[2].Take != "" {
		t.Errorf("wrong recording states or take links in audition history: %+v", history)
	}
	checkProviderTake(t, root, part, audio)
	commitIntake(t, root, auditionVoice+`.set_direction("Recast the visitor")`+"\n"+`project.glossary.set("Élan", "Ee-lan")`, "Revise the live voice and glossary")
	if got := evalValue[[]roleHistory](t, callInNewProcess(t, root, previewTime, "eval", auditionVoice+".auditions")); !reflect.DeepEqual(got, history) {
		t.Errorf("recasting or changing readings rewrote the saved auditions: %+v -> %+v", history, got)
	}
	if other := auditionHistory(t, root, keeperVoice); len(other) != 0 {
		t.Errorf("auditions leaked into the keeper's history: %+v", other)
	}
}

func Test_CUE_606_AuditionHoldLeavesScenesReadinessAndProgramIdentical(t *testing.T) {
	root := recordedProgram(t, 1)
	commitIntake(t, root, `project.add_voice("visitor", name="Visitor", direction="Warm and quietly amused")`, "Cast a voice that has no scene")
	const snapshot = `{"scenes": project.scenes, "scene": ` + authoringScene + `.summary(), "status": ` + authoringScene + `.status, "blockers": ` + authoringScene + `.blockers, "program": project.program.summary(), "plan": production.plan()}`
	before := evalAt[json.RawMessage](t, root, previewTime, snapshot)
	program := readDeliverySummary(t, renderProgram(t, root))
	setOrderBudget(t, root, previewTime, 100000)
	order := createOrder(t, root, previewTime, "["+auditionForText(auditionLine, "")+"]", "Buy a private voice audition")
	if order.Estimate == nil || *order.Estimate <= 0 {
		t.Fatalf("audition must have a positive estimate: %+v", order)
	}
	scriptFailure(t, authorOrderGrant(t, root, previewTime, order.ID, 10000, "Try the previous reserve"), "INSUFFICIENT_RESERVE")
	authorizeSubmit(t, root, order, *order.Estimate)
	hold := viewOrder(t, root, previewTime, order.ID).Parts[0].Hold
	if hold == nil || *hold <= 0 {
		t.Fatalf("audition grant must allocate a positive hold: %+v", order)
	}
	result := submitAt(t, root, order, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", fixtureSpeech(t)))
	orderSubmittedParts(t, result, true)
	assertSubmitState(t, result, order.Parts[0], "recorded")
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 100000, 0, *hold, 100000-*hold, 0)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, snapshot), before)
	after := readDeliverySummary(t, renderProgram(t, root))
	if !reflect.DeepEqual(after, program) {
		t.Errorf("audition changed the program result: %+v -> %+v", program, after)
	}
}

func Test_CUE_606_AuditionSettlementMovesHoldToConfirmedCharge(t *testing.T) {
	requireSubmitSettlement(t)
	root := auditionFixture(t)
	part := submitReusableRecording(t, root, "["+auditionForText(auditionLine, "")+"]", "Record an audition with a bill")
	const paid = 1200
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "attest", "charge", part.reference(), "1200",
		"--reason", "Report the audition charge from the simulated provider"))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 100000, paid, 0, 100000-paid, 0)
}
