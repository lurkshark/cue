package evals_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

type transcriptWord struct {
	Text string
	passageRange
}

type passageLineTiming struct {
	Scene, Cue, Voice, Timing string
	passageRange
	ScriptText string `json:"script_text"`
}

type transcriptDifference struct {
	Kind, Cue, Voice string
	passageRange
	ScriptText     string `json:"script_text"`
	TranscriptText string `json:"transcript_text"`
}

type passageTranscript struct {
	Take        string
	Words       []transcriptWord
	Matches     []passageLineTiming
	Differences []transcriptDifference
}

func transcriptFor(t *testing.T, root, take string) passageTranscript {
	t.Helper()
	expr := fmt.Sprintf(`project.take(%q).transcript`, take)
	return evalValue[passageTranscript](t, callInNewProcess(t, root, previewTime, "eval", expr))
}

func Test_CUE_476_TranscriptKeepsRepeatedLinePositionsAndTakeHistory(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
scene.line("opening").set_text("Stay here.")
scene.say(voice, "Take a breath.", id="bridge")
scene.say(voice, "Stay here.", id="reply")
`)
	first, _ := recordingWAV(t, t.TempDir(), "first.wav", 2, 48*1600, 11000)
	second, _ := recordingWAV(t, t.TempDir(), "alternate.wav", 2, 48*1600, 8000)
	commitRecording(t, root, "07", "performance", "first", first)
	commitRecording(t, root, "07", "performance", "alternate", second)
	const expression = `project.take("first").transcript`
	const original = `{"segments": [
	{"start_ms": 100, "end_ms": 130, "text": "Stay"},
	{"start_ms": 138, "end_ms": 195, "text": "here."},
	{"start_ms": 350, "end_ms": 510, "text": "Take a breath."},
	{"start_ms": 940, "end_ms": 1150, "text": "Stay here."}
]}`
	commitIntake(t, root, `project.take("first").set_transcript(`+original+`)`, "Attach word and phrase timings to the original performance")
	want := []struct {
		cue     string
		rangeMS passageRange
	}{{"opening", passageRange{100, 195}}, {"bridge", passageRange{350, 510}}, {"reply", passageRange{940, 1150}}}
	initial := transcriptFor(t, root, "first")
	if initial.Take != "take:first" || len(initial.Matches) != len(want) || len(initial.Words) != 7 {
		t.Fatalf("expected seven words matched in three ordered lines on the original take, got %+v", initial)
	}
	for i, match := range initial.Matches {
		if match.Cue != want[i].cue || match.Timing != "estimated" || match.passageRange != want[i].rangeMS {
			t.Errorf("line %d = %+v, want estimated %s at %+v", i, match, want[i].cue, want[i].rangeMS)
		}
	}
	for i, wantWord := range []transcriptWord{{"Stay", passageRange{100, 130}}, {"here", passageRange{138, 195}}} {
		word := initial.Words[i]
		if !strings.EqualFold(strings.Trim(word.Text, ". "), wantWord.Text) || word.passageRange != wantWord.passageRange {
			t.Errorf("single-word segment %d lost its supplied timing: %+v", i, word)
		}
	}
	raw := evalAt[json.RawMessage](t, root, previewTime, expression)
	if before := evalAt[json.RawMessage](t, root, previewTime, `project.take("alternate").transcript`); string(before) != "null" {
		t.Errorf("the alternate inherited transcript data: %s", before)
	}
	selectPassageTake(t, root, "07", "alternate")
	commitIntake(t, root, selectedPerformance+`.set_transcript({"segments": [{"start_ms": 600, "end_ms": 700, "text": "Stay here."}]})`, "Attach different timing to the alternative performance")
	alternate := transcriptFor(t, root, "alternate")
	if alternate.Take != "take:alternate" || len(alternate.Words) != 2 || alternate.Words[0].StartMS != 600 {
		t.Errorf("the alternate did not retain its own transcript and timing: %+v", alternate)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, expression), raw)

	commitIntake(t, root, authoringScene+`.line("opening").set_text("Leave quickly.")`, "Revise the opening dialogue after transcription")
	stillOriginal := transcriptFor(t, root, "first")
	if len(stillOriginal.Matches) != len(want) || stillOriginal.Matches[0].ScriptText != "Stay here." {
		t.Errorf("the saved alignment must remain tied to the script it was attached against: %+v", stillOriginal)
	}
	commitIntake(t, root, `project.take("first").set_transcript({"segments": [{"start_ms": 100, "end_ms": 195, "text": "Leave quickly."}]})`, "Transcribe against the revised wording without discarding the earlier transcript")
	newer := transcriptFor(t, root, "first")
	if len(newer.Words) != 2 || !strings.EqualFold(newer.Words[0].Text, "Leave") || len(newer.Matches) == 0 || newer.Matches[0].ScriptText != "Leave quickly." {
		t.Errorf("the current transcript must reflect the new comparison: %+v", newer)
	}
	history := evalValue[[]passageTranscript](t, callInNewProcess(t, root, previewTime, "eval", expression+".history"))
	if !slices.ContainsFunc(history, func(old passageTranscript) bool {
		return old.Take == initial.Take && slices.Equal(old.Words, initial.Words) && slices.Equal(old.Matches, initial.Matches)
	}) {
		t.Errorf("the earlier words and timing are missing from the exact take's history: %+v", history)
	}
}

func Test_CUE_476_TranscriptRejectsContradictoryAndOutsideTimesAtomically(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	path, _ := recordingWAV(t, t.TempDir(), "reading.wav", 2, 48*900, 10000)
	commitRecording(t, root, "07", "performance", "reading", path)
	const expression = selectedPerformance + ".transcript"
	commitIntake(t, root, selectedPerformance+`.set_transcript({"segments": [{"start_ms": 100, "end_ms": 200, "text": "The lantern is moving."}]})`, "Save valid timing before testing bad replacements")
	before := evalAt[json.RawMessage](t, root, previewTime, expression)
	changesBefore := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	for _, test := range []struct{ name, segments string }{
		{"overlap", `[{"start_ms":100,"end_ms":250,"text":"first"},{"start_ms":200,"end_ms":400,"text":"later"}]`},
		{"out of order", `[{"start_ms":400,"end_ms":500,"text":"later"},{"start_ms":100,"end_ms":200,"text":"first"}]`},
		{"end before start", `[{"start_ms":300,"end_ms":200,"text":"inverted"}]`},
		{"starts before take", `[{"start_ms":-1,"end_ms":10,"text":"too early"}]`},
		{"extends past take", `[{"start_ms":800,"end_ms":901,"text":"too long"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runRecordingScript(t, root, "", titleEdit("Title that must be discarded")+"\n"+selectedPerformance+`.set_transcript({"segments":`+test.segments+`})`)
			scriptFailure(t, result, "")
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, expression), before)
			assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), changesBefore)
		})
	}
}

func Test_CUE_477_TranscriptDifferencesCarryScriptVoiceAndTimingWithoutVerification(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", `
scene.line("opening").set_text("Bring the brass signal.")
pilot = project.add_voice("pilot", name="Pilot", direction="Calm")
scene.say(pilot, "Pass the narrow channel now.", id="warning")
scene.say(voice, "Return before dark.", id="return")
`)
	path, _ := recordingWAV(t, t.TempDir(), "reading.wav", 2, 48*1600, 10000)
	commitRecording(t, root, "07", "performance", "reading", path)
	coverage := evalAt[json.RawMessage](t, root, previewTime, authoringScene+".listening")
	commitIntake(t, root, selectedPerformance+`.set_transcript({"segments": [
	{"start_ms":100,"end_ms":180,"text":"Bring the"},
	{"start_ms":190,"end_ms":220,"text":"steel"},
	{"start_ms":230,"end_ms":310,"text":"signal."},
	{"start_ms":500,"end_ms":810,"text":"Pass the channel now."},
	{"start_ms":1000,"end_ms":1080,"text":"Return"},
	{"start_ms":1090,"end_ms":1140,"text":"well"},
	{"start_ms":1150,"end_ms":1280,"text":"before dark."}
]})`, "Attach transcript differences without claiming the audio was heard")
	got := transcriptFor(t, root, "reading")
	if len(got.Matches) != 3 || len(got.Differences) != 3 {
		t.Fatalf("expected a match for each line and three different corrections, got %+v", got)
	}
	for _, match := range got.Matches {
		if match.Timing != "estimated" || match.StartMS >= match.EndMS || match.Voice == "" || match.Cue == "" {
			t.Errorf("matched line lacks an estimated position: %+v", match)
		}
	}
	for _, want := range []struct {
		kind, cue, voice, scripted, heard string
		low, high                         int
	}{
		{"substitution", "opening", "keeper", "brass", "steel", 190, 220},
		{"omission", "warning", "pilot", "narrow", "", 500, 810},
		{"addition", "return", "keeper", "", "well", 1090, 1140},
	} {
		i := slices.IndexFunc(got.Differences, func(d transcriptDifference) bool { return d.Kind == want.kind })
		if i == -1 {
			t.Errorf("missing %s in %+v", want.kind, got.Differences)
			continue
		}
		d := got.Differences[i]
		if d.Cue != want.cue || strings.TrimPrefix(d.Voice, "voice:") != want.voice || d.ScriptText != want.scripted ||
			d.TranscriptText != want.heard || d.StartMS < want.low || d.EndMS > want.high || d.StartMS >= d.EndMS {
			t.Errorf("%s has incorrect line, speaker, words or range: %+v", want.kind, d)
		}
	}
	if got := reportsAt(t, root, previewTime); len(got) != 0 {
		t.Errorf("alignment marked some audio heard: %+v", got)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, authoringScene+".listening"), coverage)
	assertResultOmits(t, evalAt[json.RawMessage](t, root, previewTime, selectedPerformance+".transcript"), []string{"heard", "verified"})
}

func comparisonPassageProject(t *testing.T) string {
	t.Helper()
	root := recordingProject(t, "integrated-scene@2", `
pilot = project.add_voice("pilot", name="Pilot", direction="Calm")
scene.say(pilot, "Do you see the pier?", id="context", before=scene.line("opening"))
scene.say(voice, "Lantern, lantern calls.", id="twice")
next = project.add_scene("03", title="The steps", source=story)
next.say(voice, "Raise the Lantern.", id="call")
later = project.add_scene("12", title="The gate", source=story)
later.say(pilot, "Carry the lantern to the gate.", id="gate")
later.say(voice, "I will find it.", id="promise")
untimed = project.add_scene("11", title="The shore", source=story)
untimed.say(voice, "Follow the tide.", id="shore")
alone = project.add_scene("04", title="The boat", source=story)
alone.say(pilot, "I will steer.", id="steer")
`)
	for i, scene := range []string{"07", "03", "11"} {
		path := writeListeningSignal(t, t.TempDir(), "comparison.wav", 48000, 2, 48*1800, func(frame, channel int) int16 {
			return passageTone(frame, 520+i*70, 10000-2000*channel)
		})
		commitRecording(t, root, scene, "performance", "reading-"+scene, path)
	}
	return root
}

func attachComparisonTranscripts(t *testing.T, root string) {
	t.Helper()
	commitIntake(t, root, `a = project.take("reading-07")
a.set_transcript({"segments": [
	{"start_ms":45,"end_ms":150,"text":"Do you see the pier?"},
	{"start_ms":220,"end_ms":430,"text":"The lantern is moving."},
	{"start_ms":910,"end_ms":980,"text":"Lantern"},
	{"start_ms":1020,"end_ms":1080,"text":"lantern"},
	{"start_ms":1100,"end_ms":1340,"text":"calls."}
]})
b = project.take("reading-03")
b.set_transcript({"segments": [{"start_ms":600,"end_ms":840,"text":"Raise the beacon."}]})`, "Keep timing data for the two different performances")
}

type termPassage struct {
	passageLineTiming
	Text, Before, After string
}

type termPassageResult struct{ Matches []termPassage }

type voicePassageResult struct {
	Excerpts []passageLineTiming
	Skipped  []struct{ Scene, Reason string }
}

func Test_CUE_478_VoiceTakesOnePlayablePassagePerSceneAndListsUntimedScenes(t *testing.T) {
	listeningCache(t)
	root := comparisonPassageProject(t)
	const expression = `review.voice("keeper")`
	untimed := evalAt[voicePassageResult](t, root, previewTime, expression)
	if len(untimed.Excerpts) != 0 || len(untimed.Skipped) != 4 {
		t.Errorf("all four keeper scenes should be skipped when timing is entirely absent: %+v", untimed)
	}
	attachComparisonTranscripts(t, root)
	commitIntake(t, root, `project.take("reading-07").set_mark("opening", start_ms=460, end_ms=565)`, "Confirm the short opening even though the later transcript passage is longer")
	result := passageReports(t, root, `r = `+expression+`
report(r)
for item in r["excerpts"]:
    listen(item["audio"], label=item["cue"])`)
	got := passageReport[voicePassageResult](t, result, 0)
	want := []passageLineTiming{
		{Scene: "scene:07", Cue: "opening", Timing: "confirmed", passageRange: passageRange{460, 565}},
		{Scene: "scene:03", Cue: "call", Timing: "estimated", passageRange: passageRange{600, 840}},
	}
	if len(got.Excerpts) != len(want) || len(got.Skipped) != 2 || len(result.Audio) != len(want) || len(result.Changes) != 0 {
		t.Fatalf("expected two playable excerpts and two skipped scenes, got %+v", result)
	}
	for i, line := range got.Excerpts {
		if line.Scene != want[i].Scene || line.Cue != want[i].Cue || line.Timing != want[i].Timing || line.passageRange != want[i].passageRange {
			t.Errorf("excerpt %d = %+v, want %+v", i, line, want[i])
		}
		assertComparisonAudio(t, root, result.Audio[i], "take:reading-"+strings.TrimPrefix(line.Scene, "scene:"), want[i].passageRange)
	}
	for i, scene := range []string{"scene:12", "scene:11"} {
		if skip := got.Skipped[i]; skip.Scene != scene || strings.TrimSpace(skip.Reason) == "" {
			t.Errorf("expected a skipped-scene reason for %s, got %+v", scene, skip)
		}
	}

	recipe := decodePreview(t, callScript(t, root, "", previewTime, "", "run", "@builtin/compare-voice", "--arg", "voice=keeper"))
	assertComparisonRecipe(t, recipe, []passageRange{want[0].passageRange, want[1].passageRange})
}

func Test_CUE_479_TermFindsAllScriptUsesInOrderWithContextAndExplicitRange(t *testing.T) {
	listeningCache(t)
	root := comparisonPassageProject(t)
	const expression = `review.term("lantern")`
	const manual = `review.term("lantern", at=[["07", "opening", 650, 735], ["03", "call", 940, 1020]])`
	want := []struct{ scene, cue, voice, text string }{
		{"scene:07", "opening", "keeper", "The lantern is moving."},
		{"scene:07", "twice", "keeper", "Lantern, lantern calls."},
		{"scene:07", "twice", "keeper", "Lantern, lantern calls."},
		{"scene:03", "call", "keeper", "Raise the Lantern."},
		{"scene:12", "gate", "pilot", "Carry the lantern to the gate."},
	}
	checkUses := func(result termPassageResult) {
		t.Helper()
		if len(result.Matches) != len(want) {
			t.Fatalf("expected %d script occurrences, got %+v", len(want), result.Matches)
		}
		for i, match := range result.Matches {
			line := want[i]
			if match.Scene != line.scene || match.Cue != line.cue || strings.TrimPrefix(match.Voice, "voice:") != line.voice || match.Text != line.text {
				t.Errorf("occurrence %d = %+v, want %+v", i, match, line)
			}
		}
		if result.Matches[0].Before != "Do you see the pier?" || result.Matches[0].After != want[1].text ||
			result.Matches[4].After != "I will find it." {
			t.Errorf("uses must keep context from their own script scenes: %+v", result.Matches)
		}
	}
	checkUses(evalAt[termPassageResult](t, root, previewTime, expression))
	attachComparisonTranscripts(t, root)
	baseline := evalAt[termPassageResult](t, root, previewTime, expression)
	checkUses(baseline)
	if baseline.Matches[0].Timing != "estimated" || baseline.Matches[1].StartMS != 910 || baseline.Matches[2].StartMS != 1020 {
		t.Errorf("earlier estimates should distinguish the two adjacent uses: %+v", baseline.Matches)
	}
	result := passageReports(t, root, `r = `+manual+`
report(r)
for item in r["matches"]:
    if item["audio"] != None:
        listen(item["audio"], label=item["cue"])`)
	withRanges := passageReport[termPassageResult](t, result, 0)
	checkUses(withRanges)
	for _, w := range []struct {
		i    int
		span passageRange
	}{{0, passageRange{650, 735}}, {3, passageRange{940, 1020}}} {
		match := withRanges.Matches[w.i]
		if match.Timing != "explicit" || match.passageRange != w.span {
			t.Errorf("manual range must replace any transcript timing for %s: %+v", match.Cue, match)
		}
	}
	if len(result.Audio) != 4 || len(result.Changes) != 0 {
		t.Fatalf("expected four auditions plus the one untimed use, got %+v", result)
	}
	assertComparisonAudio(t, root, result.Audio[0], "take:reading-07", passageRange{650, 735})
	assertComparisonAudio(t, root, result.Audio[3], "take:reading-03", passageRange{940, 1020})

	recipe := decodePreview(t, callScript(t, root, "", previewTime, "", "run", "@builtin/compare-term", "--arg", "term=lantern",
		"--arg", `at=[["07","opening",650,735],["03","call",940,1020]]`))
	assertComparisonRecipe(t, recipe, []passageRange{{650, 735}, {910, 980}, {1020, 1080}, {940, 1020}})
}

func Test_CUE_480_TermKeepsUntimedUsesWhenNoneOrSomeCanBePlayed(t *testing.T) {
	listeningCache(t)
	root := comparisonPassageProject(t)
	const script = `r = review.term("lantern", at=%s)
report(r)
for item in r["matches"]:
    if item["audio"] != None:
        listen(item["audio"], label=item["cue"])`
	for _, tc := range []struct {
		at       string
		playable int
	}{{"[]", 0}, {`[["07", "opening", 120, 240]]`, 1}} {
		result := passageReports(t, root, fmt.Sprintf(script, tc.at))
		term := passageReport[termPassageResult](t, result, 0)
		if len(term.Matches) != 5 || len(result.Audio) != tc.playable || len(result.Changes) != 0 {
			t.Fatalf("expected five script occurrences and %d playable entries, got %+v", tc.playable, result)
		}
		for i, match := range term.Matches {
			if i >= tc.playable && (match.Timing != "untimed" || match.EndMS != match.StartMS) {
				t.Errorf("unknown position must remain untimed beside the playable results: %+v", match)
			}
		}
	}
}

func assertComparisonAudio(t *testing.T, root string, raw json.RawMessage, take string, want passageRange) {
	t.Helper()
	var entry listeningAudio
	requireOK(t, json.Unmarshal(raw, &entry))
	assertListeningEntry(t, entry, clipRange(want.StartMS, want.EndMS), take)
	direct := listenAt(t, root, previewTime, take, "--stereo", "--start", fmt.Sprint(want.StartMS), "--end", fmt.Sprint(want.EndMS))
	assertSamples(t, listenInStereo(t, root, entry).PCM, playbackWAV(t, direct.Audio).PCM)
}

func assertComparisonRecipe(t *testing.T, actual runPreview, want []passageRange) {
	t.Helper()
	var ranges []passageRange
	for _, audio := range actual.Audio {
		var entry listeningAudio
		requireOK(t, json.Unmarshal(audio, &entry))
		if entry.ID == "" || entry.playbackURL() == "" {
			t.Errorf("recipe audio lacks a playable handle: %s", audio)
		}
		if len(entry.Segments) == 0 {
			s := entry.span()
			ranges = append(ranges, passageRange{s.StartMS, s.EndMS})
			continue
		}
		for _, segment := range entry.Segments {
			ranges = append(ranges, passageRange{segment.Source.StartMS, segment.Source.EndMS})
		}
	}
	if !slices.Equal(ranges, want) || len(actual.Changes) != 0 {
		t.Errorf("recipe should play the selected ranges in order without staging changes. Got %+v, want %+v", actual, want)
	}
}
