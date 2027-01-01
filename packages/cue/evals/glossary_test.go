package evals_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

const glossarySetup = `story = project.add_source("story", "Two travelers cross a harbor.")
keeper = project.add_voice("keeper", name="Keeper", direction="Measured")
caller = project.add_voice("caller", name="Caller", direction="Clear")
scene = project.add_scene("10", title="The crossing", source=story)
scene.set_beat("The keeper explains the route.")
`

const glossaryReadings = "project.glossary.readings"

type glossaryLine struct {
	Scene, Cue string
}

type glossaryReading struct {
	Term, Reading string
}

type glossarySpelling struct {
	Term    string
	Count   int
	Reading *string
}

type glossaryNote struct {
	Term, Voice, Reading, Reason string
}

type glossaryMatch struct {
	glossaryLine
	Voice, Form, Text, Before, After string
	Note                             *glossaryNote
}

type glossaryLookup struct {
	Matches      []glossaryMatch
	CaseVariants []glossarySpelling `json:"case_variants"`
	NoteHistory  []glossaryNote     `json:"note_history"`
}

type glossarySpokenChange struct {
	glossaryLine
	Before, After string
}

type glossaryImpact struct {
	ChangedFields  []string                      `json:"changed_fields"`
	AffectedScenes []string                      `json:"affected_scenes"`
	SpokenChanges  []glossarySpokenChange        `json:"spoken_changes"`
	CaseVariants   map[string][]glossarySpelling `json:"case_variants"`
	Recordings     []json.RawMessage
	Listening      []json.RawMessage
}

func Test_CUE_439_SuggestsNamesAndUnusualWordsFromActiveDialogue(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "Ask Ézaro de Vey about the hydrochronometer.", id="names")
scene.effect("bells", description="Clamorstone sounds twice", id="noise")
draft = project.add_scene("02", title="The draft", source=story)
draft.say(caller, "Try some açaí.", id="draft-word")
old = project.add_scene("03", title="The unused island", source=story)
old.say(keeper, "Go to Ravelshore.", id="retired-word")`, "Write dialogue in ready, draft, and soon-to-retire scenes")
	commitIntake(t, root, `project.scene("03").retire("Cut the island scene")`, "Retire the island scene")

	suggestions := evalAt[[]struct{ Term string }](t, root, previewTime, "project.glossary.suggestions()")
	terms := map[string]bool{}
	for _, suggestion := range suggestions {
		terms[suggestion.Term] = true
	}
	for _, want := range []string{"Ézaro de Vey", "hydrochronometer", "açaí"} {
		if !terms[want] {
			t.Errorf("suggestions omitted %q: %+v", want, suggestions)
		}
	}
	for _, unwanted := range []string{"Clamorstone", "Ravelshore"} {
		if terms[unwanted] {
			t.Errorf("suggestions included %q outside active dialogue: %+v", unwanted, suggestions)
		}
	}
}

func Test_CUE_439_FindsEachWholePhraseAndAliasInScriptOrder(t *testing.T) {
	root := authoringProject(t)
	const before = "Wait beside the bridge."
	const repeated = "Rook, Port Élan! Port Élan. Then the Harbor."
	const nearMatches = "AirPort Élan; Port Élans; Port Élanβ; Port Élan2; Port Élan_2; Port Élań; Port Élan’s; Port Élan's; port Élan; Rooks; Harbors."
	const later = "At (Port Élan), turn back."
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "`+before+`", id="before")
scene.pause(500, id="pause")
scene.say(caller, "`+repeated+`", id="z-use")
scene.effect("bell", description="Port Élan", id="noise")
scene.say(keeper, "`+nearMatches+`", id="near-matches")
draft = project.add_scene("02", title="The second crossing", source=story)
draft.say(keeper, "`+later+`", id="a-use")
old = project.add_scene("03", title="The unused island", source=story)
old.say(keeper, "Port Élan, Rook, Harbor.", id="retired-use")`, "Write direct, aliased, and partial matches")
	commitIntake(t, root, `project.scene("03").retire("Cut the unused island")`, "Retire one scene containing the search forms")

	main := glossaryMatch{glossaryLine: glossaryLine{"scene:10", "z-use"}, Voice: "caller", Form: "Port Élan", Text: repeated, Before: before, After: nearMatches}
	end := glossaryMatch{glossaryLine: glossaryLine{"scene:02", "a-use"}, Voice: "keeper", Form: "Port Élan", Text: later}
	exact := evalAt[glossaryLookup](t, root, previewTime, `project.glossary.find("Port Élan")`)
	if want := []glossaryMatch{main, main, end}; !slices.Equal(exact.Matches, want) {
		t.Errorf("exact matches = %+v, want %+v", exact.Matches, want)
	}

	first, last := main, main
	first.Form, last.Form = "Rook", "Harbor"
	withAliases := evalAt[glossaryLookup](t, root, previewTime, `project.glossary.find("Port Élan", also=["Harbor", "Rook"])`)
	if want := []glossaryMatch{first, main, main, last, end}; !slices.Equal(withAliases.Matches, want) {
		t.Errorf("matches with aliases = %+v, want %+v", withAliases.Matches, want)
	}
}

func Test_CUE_440_ReadingsKeepTheScriptAndUseLongestExactMatch(t *testing.T) {
	root := authoringProject(t)
	const canonical = "Port Élan, Port Élan! Port? port élan; Élanier."
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "`+canonical+`", id="route", direction="[whispers] `+canonical+`")`, "Write a line with an adjacent acting tag")
	const script = `project.scene("10").script.text`
	before := evalAt[string](t, root, previewTime, script)
	_, stage := preview(t, root, previewTime, `project.glossary.set("Port", "Pore")
project.glossary.set("Port Élan", "Port ay-lahn")
report(project.impact())
report(`+script+`)`)
	requireAuthoringReports(t, stage, 2)
	assertGlossaryImpact(t, stage, []string{"scene:10"}, []glossarySpokenChange{
		{glossaryLine{"scene:10", "route"}, canonical, "Port ay-lahn, Port ay-lahn! Pore? port élan; Élanier."},
	})
	assertGlossaryScript(t, stage.Reports[1], before)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, stage).ID, "Save exact pronunciations"))
	assertGlossaryScript(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", script)), before)
}

func Test_CUE_440_ActingDirectionInsidePhraseBlocksTheRunAndNamesTheLine(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "Turn toward Port Élan.", id="split-route", direction="Turn toward Port [whispers] Élan.")
scene.say(caller, "Port Élan is ahead.", id="clear-route", direction="[whispers] Port Élan is ahead.")`, "Write a split and an intact occurrence")
	assertAuthoringFailure(t, root, `project.glossary.set("Élan", "ay-lahn")
project.glossary.set("Port Élan", "Port ay-lahn")`, "split-route")
}

func Test_CUE_441_NotesMarkOnlyOneVoiceAndTermAndRetainReplacedNote(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "Port Élan is ahead.", id="keeper-use")
scene.say(caller, "Port Élan, also known as the Harbor.", id="caller-use")
scene.say(caller, "We are nearing Port Élan.", id="repeat-use")`, "Write two voices and an alias")
	const find = `project.glossary.find("Port Élan", also=["Harbor"])`
	const firstReason = "The caller grew up across the strait."
	const newerReason = "The caller is adopting the quay dialect."
	commitIntake(t, root, `project.glossary.add_note("Port Élan", project.voice("caller"), "port ee-lan", "`+firstReason+`")`, "Record the caller's intentional pronunciation")
	first := glossaryNote{"Port Élan", "caller", "port ee-lan", firstReason}
	assertGlossaryNotes(t, evalAt[glossaryLookup](t, root, previewTime, find), first)

	commitIntake(t, root, `project.glossary.add_note("Port Élan", project.voice("caller"), "port eh-lan", "`+newerReason+`")`, "Replace the caller's pronunciation note")
	lookup := evalValue[glossaryLookup](t, callInNewProcess(t, root, previewTime, "eval", find))
	second := glossaryNote{"Port Élan", "caller", "port eh-lan", newerReason}
	assertGlossaryNotes(t, lookup, second)
	if want := []glossaryNote{first, second}; !slices.Equal(lookup.NoteHistory, want) {
		t.Errorf("note history = %+v, want %+v", lookup.NoteHistory, want)
	}
}

func Test_CUE_442_CaseVariantsCountOccurrencesAndKeepIndependentReadings(t *testing.T) {
	root := authoringProject(t)
	const canonical = "Élan Bay, ÉLAN BAY, élan bay; ÉLAN BAY."
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "`+canonical+`", id="spellings")
scene.say(keeper, "Préélan bay and ÉLAN BAYS.", id="partial")
scene.effect("bell", description="Élan BAY", id="noise")
draft = project.add_scene("02", title="The unsigned chart", source=story)
draft.say(caller, "ÉLAN BAY or Élan BAY.", id="draft-use")
old = project.add_scene("03", title="The discarded scene", source=story)
old.say(caller, "Élan Bay, ÉLAN BAY, ÉLAN bay.", id="retired-use")`, "Write distinct capitalization in active and retired dialogue")
	commitIntake(t, root, `project.scene("03").retire("Remove the discarded scene")
project.glossary.set("ÉLAN BAY", "EE-lan bay")`, "Keep an independent reading for one variant")
	const find = `project.glossary.find("Élan Bay")`
	lookup := evalAt[glossaryLookup](t, root, previewTime, find)
	if len(lookup.Matches) != 1 || lookup.Matches[0].Form != "Élan Bay" {
		t.Errorf("exact query should keep other case spellings separate: %+v", lookup.Matches)
	}
	assertGlossarySpellings(t, lookup.CaseVariants)
	assertGlossaryReadings(t, evalAt[[]glossaryReading](t, root, previewTime, glossaryReadings), map[string]string{"ÉLAN BAY": "EE-lan bay"})

	_, stage := preview(t, root, previewTime, `project.glossary.set("Élan Bay", "ay-lahn bay")
report(project.impact())`)
	requireAuthoringReports(t, stage, 1)
	impact := assertGlossaryImpact(t, stage, []string{"scene:10"}, []glossarySpokenChange{
		{glossaryLine{"scene:10", "spellings"}, "Élan Bay, EE-lan bay, élan bay; EE-lan bay.", "ay-lahn bay, EE-lan bay, élan bay; EE-lan bay."},
	})
	assertGlossarySpellings(t, impact.CaseVariants["Élan Bay"])
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, stage).ID, "Apply the exact spelling's new reading"))
	assertGlossaryReadings(t, evalAt[[]glossaryReading](t, root, previewTime, glossaryReadings),
		map[string]string{"ÉLAN BAY": "EE-lan bay", "Élan Bay": "ay-lahn bay"})
	assertGlossarySpellings(t, evalAt[glossaryLookup](t, root, previewTime, find).CaseVariants)
}

func Test_CUE_443_BatchReadingsSaveOneChangeAndCompareEachSpokenLineOnce(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, glossarySetup+`scene.say(keeper, "Port Élan and Oriel; Oriel again.", id="route")
other = project.add_scene("02", title="The lookout", source=story)
other.say(caller, "Oriel is waved through.", id="crossing")
quiet = project.add_scene("03", title="The signal", source=story)
quiet.say(keeper, "Keep quiet.", id="signal")
old = project.add_scene("04", title="The unused route", source=story)
old.say(keeper, "Port Élan and Oriel.", id="retired-route")`, "Write affected, unaffected, and soon-to-retire scenes")
	before := commitIntake(t, root, `project.scene("04").retire("Remove the unused route")
project.glossary.set("Port", "Pore")`, "Save the original short reading")
	const longer = `project.glossary.set("Port Élan", "Port ay-lahn")`
	const other = `project.glossary.set("Oriel", "or-ee-el")`
	const reports = `
report(project.impact())
report(project.glossary.readings)
report(project.base.glossary.readings)`
	oldReadings := map[string]string{"Port": "Pore"}
	newReadings := map[string]string{"Port": "Pore", "Port Élan": "Port ay-lahn", "Oriel": "or-ee-el"}
	var batch savedChange
	for _, code := range []string{longer + "\n" + other, other + "\n" + longer} {
		_, stage := preview(t, root, previewTime, code+reports)
		requireAuthoringReports(t, stage, 3)
		batch = onlyChange(t, stage)
		assertGlossaryImpact(t, stage, []string{"scene:10", "scene:02"}, []glossarySpokenChange{
			{glossaryLine{"scene:10", "route"}, "Pore Élan and Oriel; Oriel again.", "Port ay-lahn and or-ee-el; or-ee-el again."},
			{glossaryLine{"scene:02", "crossing"}, "Oriel is waved through.", "or-ee-el is waved through."},
		})
		assertGlossaryReadings(t, decodeGlossaryReadings(t, stage.Reports[1]), newReadings)
		assertGlossaryReadings(t, decodeGlossaryReadings(t, stage.Reports[2]), oldReadings)
		committed := callScript(t, root, "", previewTime, "", "eval", glossaryReadings)
		if committed.projectIdentity != before.projectIdentity {
			t.Errorf("preview changed the project revision from %+v to %+v", before.projectIdentity, committed.projectIdentity)
		}
		assertGlossaryReadings(t, evalValue[[]glossaryReading](t, committed), oldReadings)
	}
	receiptOf(t, applyAt(t, root, previewTime, batch.ID, "Save both readings together"))
	assertGlossaryReadings(t, evalValue[[]glossaryReading](t, callInNewProcess(t, root, previewTime, "eval", glossaryReadings)), newReadings)

	_, unchanged := preview(t, root, previewTime, `project.glossary.set("quiet", "quiet")
report(project.impact())`)
	requireAuthoringReports(t, unchanged, 1)
	impact := assertGlossaryImpact(t, unchanged, nil, nil)
	if len(impact.Recordings) != 0 || len(impact.Listening) != 0 {
		t.Errorf("speech-equivalent reading requires recording or review: %+v", impact)
	}

	_, removal := preview(t, root, previewTime, `project.glossary.remove("Port Élan")
report(project.impact())`)
	requireAuthoringReports(t, removal, 1)
	assertGlossaryImpact(t, removal, []string{"scene:10"}, []glossarySpokenChange{
		{glossaryLine{"scene:10", "route"}, "Port ay-lahn and or-ee-el; or-ee-el again.", "Pore Élan and or-ee-el; or-ee-el again."},
	})
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, removal).ID, "Remove the longer reading"))
	assertGlossaryReadings(t, evalAt[[]glossaryReading](t, root, previewTime, glossaryReadings), map[string]string{"Port": "Pore", "Oriel": "or-ee-el"})
}

func assertGlossaryImpact(t *testing.T, stage runPreview, scenes []string, changes []glossarySpokenChange) glossaryImpact {
	t.Helper()
	encoded := stage.Reports[0]
	assertEqualJSON(t, onlyChange(t, stage).Impact, encoded)
	var impact glossaryImpact
	requireOK(t, json.Unmarshal(encoded, &impact))
	if !slices.Equal(impact.ChangedFields, []string{"reading"}) ||
		!slices.Equal(sortedGlossaryScenes(impact.AffectedScenes), sortedGlossaryScenes(scenes)) ||
		!slices.Equal(impact.SpokenChanges, changes) {
		t.Errorf("glossary impact = %s, want only reading changes for scenes %v with spoken changes %+v", encoded, scenes, changes)
	}
	return impact
}

func sortedGlossaryScenes(scenes []string) []string {
	sorted := slices.Clone(scenes)
	slices.Sort(sorted)
	return sorted
}

func assertGlossaryScript(t *testing.T, result json.RawMessage, want string) {
	t.Helper()
	var script string
	requireOK(t, json.Unmarshal(result, &script))
	if script != want {
		t.Errorf("reading changed the script from %q to %q", want, script)
	}
}

func assertGlossaryNotes(t *testing.T, lookup glossaryLookup, want glossaryNote) {
	t.Helper()
	var marked []string
	for _, match := range lookup.Matches {
		if match.Note == nil {
			continue
		}
		if match.Voice != "caller" || match.Form != "Port Élan" || *match.Note != want {
			t.Errorf("incorrect note on %s/%s/%s: %+v, want %+v only for the caller's exact terms", match.Scene, match.Cue, match.Form, *match.Note, want)
		}
		marked = append(marked, match.Cue)
	}
	if !slices.Equal(marked, []string{"caller-use", "repeat-use"}) {
		t.Errorf("matching lines marked with a note = %v, want both exact uses by the caller", marked)
	}
}

func assertGlossarySpellings(t *testing.T, variants []glossarySpelling) {
	t.Helper()
	type spelling struct {
		Count   int
		Reading string
	}
	got := map[string]spelling{}
	for _, variant := range variants {
		value := spelling{Count: variant.Count}
		if variant.Reading != nil {
			value.Reading = *variant.Reading
			if value.Reading == "" {
				t.Errorf("variant %q has an empty reading field", variant.Term)
			}
		}
		got[variant.Term] = value
	}
	want := map[string]spelling{"ÉLAN BAY": {3, "EE-lan bay"}, "élan bay": {1, ""}, "Élan BAY": {1, ""}}
	if len(variants) != len(got) || !maps.Equal(got, want) {
		t.Errorf("other spellings = %+v, want %+v", got, want)
	}
}

func decodeGlossaryReadings(t *testing.T, report json.RawMessage) []glossaryReading {
	t.Helper()
	var readings []glossaryReading
	requireOK(t, json.Unmarshal(report, &readings))
	return readings
}

func assertGlossaryReadings(t *testing.T, readings []glossaryReading, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, reading := range readings {
		got[reading.Term] = reading.Reading
	}
	if len(readings) != len(got) || !maps.Equal(got, want) {
		t.Errorf("readings = %+v, want %+v", readings, want)
	}
}
