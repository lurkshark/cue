package evals_test

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type caseVariant struct {
	term    string
	reading string
	lines   []glossaryLine
}

func Test_CUE_321_CaseVariantsFollowActiveScriptOrder(t *testing.T) {
	_, current, source := glossaryProject(t)
	opening := dialogueScene(source,
		spokenCue("z-first", "pilot", "Zuvembies, zuvembies! The lantern is out."),
		spokenCue("a-second", "dispatcher", "ZUVEMBIES, then Zuvembies."),
	)
	opening.Notes = "Flag ZuVembies in notes."
	opening.Cues = append(opening.Cues,
		sceneCue{ID: "effect", Kind: "sfx", Description: "ZUvemBies on a sign.", DurationMS: 600})
	draft := dialogueScene(source, spokenCue("unfinished", "pilot", "ZuvEmbies."))
	draft.Draft = true
	current = writeBookScene(t, current, "z-opening", opening)
	current = writeBookScene(t, current, "middle-draft", draft)
	current = writeBookScene(t, current, "a-ending", dialogueScene(source,
		spokenCue("last", "dispatcher", "ZUVEMBIES. ZUVEMBIES.")))
	current = writeBookScene(t, current, "outtake", dialogueScene(source,
		spokenCue("retired", "pilot", "ZuVeMbIeS, Zuvembies.")))
	current = assertSceneWrite(t, current, runRecordingCommand(t, "retire", "scene:outtake", "--base", current.Revision,
		"--reason", "Set this alternate ending aside."))

	want := []caseVariant{
		{term: "Zuvembies", lines: []glossaryLine{
			{"scene:z-opening", "z-first", "pilot"},
			{"scene:z-opening", "a-second", "dispatcher"},
		}},
		{term: "ZUVEMBIES", lines: []glossaryLine{
			{"scene:z-opening", "a-second", "dispatcher"},
			{"scene:a-ending", "last", "dispatcher"},
		}},
		{term: "ZuvEmbies", lines: []glossaryLine{{"scene:middle-draft", "unfinished", "pilot"}}},
	}
	for _, example := range []struct {
		term string
		want []caseVariant
	}{
		{"zuvembies", want},
		{"lantern", nil},
	} {
		t.Run(example.term, func(t *testing.T) {
			found := runRecordingCommand(t, "terms", "--find", example.term)
			assertProjectResult(t, found, current)
			assertCaseVariants(t, found, example.want...)
			for _, args := range [][]string{
				{"terms", "--set", example.term, "zoo-VEM-beez"},
				{"terms", "--remove", example.term},
			} {
				preview := runRecordingCommand(t, args...)
				assertProjectResult(t, preview, current)
				assertCaseVariants(t, preview, example.want...)
				applied := runRecordingCommand(t, append(args, "--apply", "--base", current.Revision)...)
				current = assertSceneWrite(t, current, applied)
				assertCaseVariants(t, applied, example.want...)
			}
		})
	}
	noEdit := runRecordingCommand(t, "terms", "--remove", "zuvembies")
	assertProjectResult(t, noEdit, current)
	assertCaseVariants(t, noEdit, want...)
	noEdit = runRecordingCommand(t, "terms", "--remove", "zuvembies", "--apply", "--base", current.Revision)
	assertProjectResult(t, noEdit, current)
	assertCaseVariants(t, noEdit, want...)
}

func Test_CUE_322_CaseVariantsReportTheirOwnReadingsAndMissingCount(t *testing.T) {
	_, current, source := glossaryProject(t)
	current = writeBookScene(t, current, "01", dialogueScene(source,
		spokenCue("known", "dispatcher", "Read Kestrel twice."),
		spokenCue("one", "pilot", "KESTREL at the gate."),
		spokenCue("two", "dispatcher", "KesTrel answered."),
		spokenCue("again", "dispatcher", "Is that KESTREL?"),
		spokenCue("target", "pilot", "Read kestrel.")))
	set := func(term, reading string) commandResult {
		t.Helper()
		result := runRecordingCommand(t, "terms", "--set", term, reading, "--apply", "--base", current.Revision)
		current = assertSceneWrite(t, current, result)
		return result
	}
	set("Kestrel", "KES-trul")
	want := []caseVariant{
		{term: "Kestrel", reading: "KES-trul", lines: []glossaryLine{{"scene:01", "known", "dispatcher"}}},
		{term: "KESTREL", lines: []glossaryLine{{"scene:01", "one", "pilot"}, {"scene:01", "again", "dispatcher"}}},
		{term: "KesTrel", lines: []glossaryLine{{"scene:01", "two", "dispatcher"}}},
	}
	assertCaseVariants(t, runRecordingCommand(t, "terms", "--find", "kestrel"), want...)
	preview := runRecordingCommand(t, "terms", "--set", "kestrel", "keh-STREL")
	assertCaseVariants(t, preview, want...)
	assertMissingCaseReadingsGuidance(t, preview, `\b(2|two)\b`)
	assertCaseVariants(t, set("kestrel", "keh-STREL"), want...)
	assertCaseVariants(t, runRecordingCommand(t, "terms", "--remove", "kestrel"), want...)
	removed := runRecordingCommand(t, "terms", "--remove", "kestrel", "--apply", "--base", current.Revision)
	current = assertSceneWrite(t, current, removed)
	assertCaseVariants(t, removed, want...)

	set("KESTREL", "KESS-trill")
	want[1].reading = "KESS-trill"
	preview = runRecordingCommand(t, "terms", "--set", "kestrel", "keh-STREL")
	assertCaseVariants(t, preview, want...)
	assertMissingCaseReadingsGuidance(t, preview, `\b(1|one)\b`)
}

func Test_CUE_323_CaseVariantsLeaveExactMatchesEditsAndRequestsAlone(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.doc = dialogueScene(f.doc.Source, spokenCue("exact", "dispatcher", "Stay with us."))
	f.writeScene(t)
	const term, reading = "us", "uhss"
	setArgs := []string{"terms", "--set", term, reading}
	removeArgs := []string{"terms", "--remove", term}
	apply := func(args []string) commandResult {
		t.Helper()
		result := runRecordingCommand(t, append(slices.Clone(args), "--apply", "--base", f.current.Revision)...)
		f.current = assertSceneWrite(t, f.current, result)
		return result
	}
	compile := func(scene string) map[string]any {
		t.Helper()
		jobs := map[string]any{}
		for id, request := range exportReuseRequests(t, f.current, scene) {
			var job any
			requireOK(t, json.Unmarshal(request, &job))
			jobs[id] = job
		}
		return jobs
	}
	baselineFind := runRecordingCommand(t, "terms", "--find", term)
	setPreview := runRecordingCommand(t, setArgs...)
	setResult := apply(setArgs)
	setRequest := compile("01")
	removePreview := runRecordingCommand(t, removeArgs...)
	removeResult := apply(removeArgs)
	removeRequest := compile("01")

	alternate := dialogueScene(f.doc.Source, spokenCue("different", "pilot", "Contact the US office."))
	f.current = writeBookScene(t, f.current, "alternate", alternate)
	want := caseVariant{term: "US", lines: []glossaryLine{{"scene:alternate", "different", "pilot"}}}
	beforeAlternate := compile("alternate")

	tree := snapshotTree(t, f.root)
	found := runRecordingCommand(t, "terms", "--find", term)
	assertCaseVariants(t, found, want)
	assertCaseVariantFieldUnchanged(t, "matches", baselineFind, found)
	assertTree(t, f.root, tree)
	var lookup struct{ Matches []glossaryMatch }
	requireOK(t, json.Unmarshal(found.body, &lookup))
	exact := glossaryLine{"scene:01", "exact", "dispatcher"}
	if len(lookup.Matches) != 1 || lookup.Matches[0].glossaryLine != exact {
		t.Errorf("exact matches = %+v, want only %+v", lookup.Matches, exact)
	}

	for _, edit := range []struct {
		args            []string
		baselinePreview commandResult
		baselineResult  commandResult
		baselineRequest map[string]any
		change          glossaryChange
		glossary        []glossaryReading
	}{
		{setArgs, setPreview, setResult, setRequest, glossaryChange{exact, "Stay with us.", "Stay with uhss."}, []glossaryReading{{term, reading}}},
		{removeArgs, removePreview, removeResult, removeRequest, glossaryChange{exact, "Stay with uhss.", "Stay with us."}, nil},
	} {
		tree := snapshotTree(t, f.root)
		preview := runRecordingCommand(t, edit.args...)
		assertCaseVariants(t, preview, want)
		assertCaseVariantFieldUnchanged(t, "changes", edit.baselinePreview, preview)
		assertCaseVariantFieldUnchanged(t, "impact", edit.baselinePreview, preview)
		var baseline, actual struct{ Guidance string }
		requireOK(t, json.Unmarshal(edit.baselinePreview.body, &baseline))
		requireOK(t, json.Unmarshal(preview.body, &actual))
		// Compare guidance separately from the exact edit, which can include the supplied reading.
		if strings.Count(strings.ToLower(actual.Guidance), reading) > strings.Count(strings.ToLower(baseline.Guidance), reading) {
			t.Errorf("%s guidance introduced the reading %q when %s appeared: %q", edit.args[1], reading, want.term, actual.Guidance)
		}
		assertTree(t, f.root, tree)
		if got := readGlossaryPreview(t, preview).Changes; !slices.Equal(got, []glossaryChange{edit.change}) {
			t.Errorf("%s changes = %+v, want only %+v", edit.args[1], got, edit.change)
		}

		applied := apply(edit.args)
		assertCaseVariants(t, applied, want)
		assertCaseVariantFieldUnchanged(t, "changes", edit.baselineResult, applied)
		if after := compile("alternate"); !reflect.DeepEqual(after, beforeAlternate) {
			t.Errorf("%s changed the compiled request for US", edit.args[1])
		}
		if after := compile("01"); !reflect.DeepEqual(after, edit.baselineRequest) {
			t.Errorf("%s compiled a different request for us when US appeared elsewhere", edit.args[1])
		}
		assertBookDocument(t, f.current, "scene:alternate", alternate)
		assertGlossaryReadings(t, f.current, runRecordingCommand(t, "context", "alternate"), edit.glossary...)
		prompts := readLayeredJobs(t, runRecordingCommand(t, "prompts", "01"), f.current)
		turns := prompts["performance"].Turns
		if len(turns) != 1 || dramaSpokenText(turns[0].Text) != edit.change.After {
			t.Errorf("%s compiled exact turns = %+v, want one turn with %q", edit.args[1], turns, edit.change.After)
		}
	}
}

func Test_CUE_324_CaseVariantBoundariesMatchWholeWordsAndPhrases(t *testing.T) {
	_, current, source := glossaryProject(t)
	current = writeBookScene(t, current, "01", dialogueScene(source,
		spokenCue("word-start", "dispatcher", "GOAT. Can you hear it?"),
		spokenCue("word-quote", "pilot", "Try “Goat,” then (GOAT)."),
		spokenCue("word-affixes", "pilot", "mountainGoat, GOATkeeper, GoatS, GOATS, goatling, GOAT_2, Goat's, GOAT’s, GOAT\u0301."),
		spokenCue("phrase-start", "pilot", "KELP LAMP! Turn it on."),
		spokenCue("phrase-unicode", "dispatcher", "À présent, “Kelp Lamp,” then (KELP LAMP)."),
		spokenCue("phrase-tagged", "pilot", "Try KELP [whisper] LAMP."),
		spokenCue("phrase-affixes", "pilot", "blueKELP LAMP, KELP LAMPS, Kelp Lamping, KELP LAMP’s, KELP LAMP2."),
		spokenCue("tag-only", "dispatcher", "[GoaT] [KElp Lamp] Keep whispering.")))
	for _, tc := range []struct {
		query string
		want  []caseVariant
	}{
		{"goat", []caseVariant{
			{term: "GOAT", lines: []glossaryLine{{"scene:01", "word-start", "dispatcher"}, {"scene:01", "word-quote", "pilot"}}},
			{term: "Goat", lines: []glossaryLine{{"scene:01", "word-quote", "pilot"}}},
		}},
		{"kelp lamp", []caseVariant{
			{term: "KELP LAMP", lines: []glossaryLine{
				{"scene:01", "phrase-start", "pilot"},
				{"scene:01", "phrase-unicode", "dispatcher"},
				{"scene:01", "phrase-tagged", "pilot"},
			}},
			{term: "Kelp Lamp", lines: []glossaryLine{{"scene:01", "phrase-unicode", "dispatcher"}}},
		}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			found := runRecordingCommand(t, "terms", "--find", tc.query)
			assertProjectResult(t, found, current)
			assertCaseVariants(t, found, tc.want...)
		})
	}
}

func assertCaseVariants(t *testing.T, result commandResult, want ...caseVariant) {
	t.Helper()
	if result.status != 0 {
		t.Fatalf("terms failed with status %d and %s", result.status, result.body)
	}
	var view struct {
		Variants []struct {
			Term    string          `json:"term"`
			Reading json.RawMessage `json:"reading"`
			Lines   []glossaryLine  `json:"lines"`
		} `json:"case_variants"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Variants == nil || len(view.Variants) != len(want) {
		t.Errorf("expected case_variants array with %d entries, got %s", len(want), result.body)
		return
	}
	for i, variant := range view.Variants {
		expected := want[i]
		if variant.Term != expected.term || !slices.Equal(variant.Lines, expected.lines) {
			t.Errorf("case_variants[%d] term and lines = %q, %+v, want %q, %+v",
				i, variant.Term, variant.Lines, expected.term, expected.lines)
		}
		if expected.reading == "" {
			if variant.Reading != nil {
				t.Errorf("spelling %q has no glossary reading, got field %s", variant.Term, variant.Reading)
			}
			continue
		}
		var reading string
		if variant.Reading == nil || json.Unmarshal(variant.Reading, &reading) != nil || reading != expected.reading {
			t.Errorf("spelling %q reading = %s, want %q", variant.Term, variant.Reading, expected.reading)
		}
	}
}

func assertMissingCaseReadingsGuidance(t *testing.T, result commandResult, count string) {
	t.Helper()
	var view struct{ Guidance string }
	requireOK(t, json.Unmarshal(result.body, &view))
	for _, pattern := range []string{
		count,
		`\b(missing|without|no|not|lack\w*|need\w*|unset|unassigned|require\w*)\b`,
		`\b(each|per|separat\w*|individually|one at a time|one by one|independent\w*|own)\b`,
		`\bterms\s+--set\b`,
	} {
		if !regexp.MustCompile("(?i)" + pattern).MatchString(view.Guidance) {
			t.Errorf("guidance must count spellings without a reading and direct a separate terms --set for each, got %q", view.Guidance)
			break
		}
	}
}

func assertCaseVariantFieldUnchanged(t *testing.T, field string, baseline, actual commandResult) {
	t.Helper()
	read := func(result commandResult) any {
		t.Helper()
		var fields map[string]any
		requireOK(t, json.Unmarshal(result.body, &fields))
		value, ok := fields[field]
		if !ok || value == nil {
			t.Fatalf("expected %s in %s", field, result.body)
		}
		return value
	}
	want, got := read(baseline), read(actual)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s with a case variant = %+v, want %+v", field, got, want)
	}
}
