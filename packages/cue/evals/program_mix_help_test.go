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

func Test_CUE_347_ProgramEditHelpListsFieldsAndRunsItsLeadIn(t *testing.T) {
	doc := programMixAPISymbol(t, "Program.set_edit")
	guidance := strings.Join([]string{doc.Signature, doc.Description, doc.Units}, " ")
	for _, field := range []string{
		"id", "sound_id", "at_ms", "chapter", "anchor", "offset_ms", "trim_start_ms", "trim_end_ms",
		"fade_in_ms", "fade_out_ms", "gain_db", "pan", "acoustics", "from", "to", "overlap_ms",
	} {
		assertProgramMixText(t, guidance, `\b`+field+`\b`)
	}
	for _, field := range []string{"id", "sound_id", "from", "to", "overlap_ms"} {
		const required = `\b(?:requir\w*|must|mandatory|needs?|supply|provide)\b`
		name := `\b` + field + `\b`
		assertProgramMixText(t, guidance, `(?is)`+required+`.{0,130}`+name+`|`+name+`.{0,130}`+required)
	}
	assertProgramMixText(t, guidance,
		`(?i)\b(?:ms|milliseconds?)\b`, `(?i)\b(?:dB|decibels?)\b`,
		`(?is)\bpan\b.{0,90}(?:[-−]1.{0,40}\b1\b|left.{0,40}right|unitless|dimensionless)`,
		`(?i)\b(?:optional|default\w*)\b`,
		`(?i)\bat_ms\b.{0,100}\b(?:absolute|program start)\b|\b(?:absolute|program start)\b.{0,100}\bat_ms\b`,
		`(?is)\bat_ms\b.{0,100}\bor\b.{0,45}\bchapter\b|\bchapter\b.{0,100}\bor\b.{0,45}\bat_ms\b`,
		`(?i)\b(?:signed|negative)\b.{0,55}\boffset_ms\b|\boffset_ms\b.{0,55}\b(?:signed|negative)\b`,
		`(?i)\b(?:chapter(?:'s)? start|start of (?:the |that )?chapter|anchors? (?:to )?(?:"|\x60)?start|anchor\b.{0,45}\bdefault\w*\b.{0,20}\bstart)\b`,
	)

	// Use the same two selected performances and the bell from the assembly
	// walkthrough. Execute the advertised example, then check its real placement.
	f, _ := newMixHelpProgram(t)
	f.write(t, "sound", "bell", programWAV(t, recurringSignal(19, 320)))
	for i, example := range doc.Examples {
		if len(example.Args) == 0 || example.Args[0] != "run" || example.Stdin == "" {
			continue
		}
		status, body := invokeHosted(t, example.Stdin, append([]string{"--project", f.root}, example.Args...)...)
		if status != 0 {
			t.Logf("documented example did not run with the selected performances and bell: %s", body)
			continue
		}
		applied := f.apply(t, fmt.Sprintf("check-documented-lead-in-%d", i), example.Stdin)
		if applied.status != 0 {
			t.Logf("documented example could not be applied: %s", applied.body)
			continue
		}
		f.current = applied.projectIdentity
		checked := f.read(t, "program", "--check")
		var manifest assemblyManifest
		requireOK(t, json.Unmarshal(checked.body, &manifest))
		if len(manifest.Chapters) == 2 && len(manifest.Placements) == 1 &&
			manifest.Placements[0].StartFrame < manifest.Chapters[1].StartFrame &&
			(manifest.Placements[0].Anchor == "chapter" || manifest.Placements[0].EndFrame >= manifest.Chapters[1].StartFrame) {
			return
		}
		t.Logf("documented example should place one sound leading into the second chapter, got placements %+v and chapters %+v", manifest.Placements, manifest.Chapters)
	}
	t.Error("Program.set_edit needs a runnable lead-in example")
}

func Test_CUE_348_DryPinHelpExplainsWhenToReadTheChapterDigest(t *testing.T) {
	doc := programMixAPISymbol(t, "Program.set_edit")
	assertProgramMixText(t, doc.Description,
		`(?is)\bdry(?:_| )pins?\b.{0,110}\bdry_digest\b|\bdry_digest\b.{0,110}\bdry(?:_| )pins?\b`,
		`\bcue program --check\b`,
		`(?is)\b(?:apply\w*|applie\w*|commit\w*)\b.{0,65}\bscene\b|\bscene\b.{0,65}\b(?:apply\w*|applie\w*|commit\w*)\b`,
		`(?i)\b(?:before|then|first|after|once|until)\b`,
	)
	f, takes := newMixHelpProgram(t)
	before := editorialField[[]programChapter](t, f.read(t, "program", "--check").body, "chapters")
	if len(before) != 2 || before[1].DryDigest != takes[1].Digest {
		t.Fatalf("expected scene 02's unedited dry recording, got %+v", before)
	}
	const edit = `s = project.scene("02")
s.set_edit(s.take("performance").audio.gain(-3))`
	status, body := invokeHosted(t, edit, "--project", f.root, "run", "-")
	if status != 0 {
		t.Fatalf("previewing the scene edit failed: %s", body)
	}
	preview := editorialField[[]programChapter](t, f.read(t, "program", "--check").body, "chapters")
	if !reflect.DeepEqual(preview, before) {
		t.Fatalf("preview should leave the chapter and its pin unchanged, got %+v", preview)
	}
	f.commit(t, "revise-before-repinning", edit)
	after := editorialField[[]programChapter](t, f.read(t, "program", "--check").body, "chapters")
	if len(after) != 2 || after[0].DryDigest != before[0].DryDigest || after[1].DryDigest == before[1].DryDigest {
		t.Fatalf("expected only the applied chapter's dry pin to change, got %+v before and %+v after", before, after)
	}
}

func Test_CUE_349_ProgramHelpRoutesMixEditsFromGapPlansToScripts(t *testing.T) {
	guidance := programMixHelp(t, "program")
	assertProgramMixText(t, guidance,
		`(?i)\bJSON plan\b.{0,100}(?:\bonly\b.{0,40}\bgaps?\b|\bgap[- ]only\b|\blimited to\b.{0,40}\bgaps?\b)|\bgap[- ]only\b.{0,55}\b(?:JSON )?plan\b`,
		`(?i)\bscene\b.{0,35}\b(?:levels?|gain|volume)\b`, `(?i)\bfades?\b`, `(?i)\bmusic\b`,
		`(?i)\b(?:closing|ending|final)\b.{0,30}\b(?:sound|bell|effect|audio)\b`,
		`(?is)\b(?:music|fades?)\b.{0,125}\bscripts?\b|\bscripts?\b.{0,125}\b(?:music|fades?)\b`,
		`(?is)\bscripts?\b.{0,130}\bcue help assemble\b|\bcue help assemble\b.{0,130}\bscripts?\b`,
	)
}

func Test_CUE_350_PlanAndPlacementHintsPointToTheRightInterface(t *testing.T) {
	f, _ := newMixHelpProgram(t)
	f.write(t, "sound", "bell", programWAV(t, recurringSignal(19, 320)))
	for _, extra := range []string{`"placements": []`, `"unrecognized": true`} {
		path := filepath.Join(t.TempDir(), "plan.json")
		requireOK(t, os.WriteFile(path, []byte(`{"gap_ms": 0, `+extra+`}`), 0o600))
		result := f.reopen(t, "program", "--check", path)
		assertPlaybackFailure(t, result, "INVALID_PROGRAM_PLAN", `\bgap_ms\b`, `\bgap_before_ms\b`, `\bcue help assemble\b`)
		diagnostic := editorialField[json.RawMessage](t, result.body, "error")
		if subject := editorialField[string](t, diagnostic, "subject"); subject != path {
			t.Errorf("invalid plan should identify %q, got %q", path, subject)
		}
	}

	program := f.apply(t, "invalid-program-placement", assemblyDraft+`
edit["placements"] = [{"id": "bad", "sound_id": "bell", "at_ms": -1}]
p.set_edit(edit)`)
	assertPlaybackFailure(t, program, "INVALID_PLACEMENT", `\bcue api Program\.set_edit\b`)
	assertSceneErrorSubject(t, program, "bad")
	late := f.apply(t, "invalid-program-placement-trim", assemblyDraft+`
edit["placements"] = [{"id": "bad-trim", "sound_id": "bell", "at_ms": 0, "trim_start_ms": 400}]
p.set_edit(edit)
report(p.render())`)
	assertPlaybackFailure(t, late, "INVALID_PLACEMENT", `\bcue api Program\.set_edit\b`)
	assertSceneErrorSubject(t, late, "bad-trim")

	scene := f.apply(t, "invalid-scene-placement", `
project.scene("01").place(project.sound("bell").audio, id="bad", at_ms=-1, anchor="timeline")`)
	assertPlaybackFailure(t, scene, "INVALID_PLACEMENT", `\bcue api Scene\.place\b`)
	assertSceneErrorSubject(t, scene, "bad")
	f.read(t, "status")
}

func Test_CUE_351_AssemblyHelpExplainsMusicClosingSoundAndSilentTail(t *testing.T) {
	guidance := programMixHelp(t, "assemble")
	assertProgramMixText(t, guidance,
		`(?is)\bmusic\b.{0,145}\b(?:change|transition|boundary|carry into|into (?:the )?(?:next )?(?:scene|chapter))\b|\b(?:change|transition|boundary)\b.{0,145}\bmusic\b`,
		`(?is)\bmusic\b.{0,160}\b(?:place\w*|offset|offset_ms|cue api examples\.assembly)\b|\b(?:place\w*|offset|offset_ms|cue api examples\.assembly)\b.{0,160}\bmusic\b`,
		`(?is)\b(?:offset_ms|negative offset|before (?:the )?(?:next )?(?:scene|chapter))\b`,
		`(?is)\b(?:closing|ending|final)\b.{0,45}\b(?:sound|bell|effect|audio)\b.{0,90}\b(?:after|past|beyond|extend\w*)\b.{0,65}\b(?:last|final)\b.{0,30}\b(?:scene|chapter)\b|\b(?:after|past|beyond)\b.{0,65}\b(?:last|final)\b.{0,30}\b(?:scene|chapter)\b.{0,90}\b(?:closing|ending)\b`,
		`(?is)\b(?:placements?|set_edit|place)\b`,
		`(?i)\bsilent tail\b|\btail of silence\b|\bsilence at the end\b`,
		`(?is)\b(?:closing|ending|final)\b.{0,80}\b(?:file|wav|audio)\b.{0,90}\b(?:end\w*|trail\w*)\b.{0,45}\bsilen\w*\b|\b(?:end\w*|trail\w*|append)\b.{0,45}\bsilen\w*\b.{0,90}\b(?:closing|ending|final)\b.{0,80}\b(?:file|wav|audio)\b`,
	)
}

func Test_CUE_352_FirstRenderHandoffPromptsMixBeforeRendering(t *testing.T) {
	f, takes := newMixHelpProgram(t)
	for _, take := range takes {
		f.read(t, heardReviewArgs(take.Ref, take.Digest, "The selected performance is clear through its ending.", 0, 3000)...)
	}
	result := f.read(t, "next")
	step := readOperationalNext(t, f.current, result)
	wantArgs := []string{"--project", f.root, "render", "program"}
	if !slices.Equal(step.NextArgs, wantArgs) || step.Delivery.Ref != "" {
		t.Fatalf("expected the first program render action %q, got %s", wantArgs, result.body)
	}
	task := editorialField[string](t, result.body, "task")
	assertProgramMixText(t, task,
		`(?i)\bscene\b.{0,35}\b(?:levels?|gain|volume)\b`, `(?i)\bfades?\b`, `(?i)\bmusic\b`,
		`(?i)\b(?:before|first|then|once|start by|after)\b`,
	)
	if !slices.Contains(step.Learn, "assemble") {
		t.Errorf("first-render learn topics should include assemble, got %q", step.Learn)
	}
	f.read(t, step.NextArgs...)
}

func Test_CUE_353_StatusExamplesReturnOnlyUnrecordedScenesBudgetAndUnsettledJobs(t *testing.T) {
	t.Run("status-help", func(t *testing.T) {
		help := runRecordingCommand(t, "help", "status")
		if help.status != 0 {
			t.Fatalf("cue help status failed: %s", help.body)
		}
		var queries [][]string
		for _, example := range editorialField[[]string](t, help.body, "examples") {
			if strings.HasPrefix(example, "cue eval ") {
				queries = append(queries, discoveryExampleArgs(t, example))
			}
		}
		checkCompactStatusExamples(t, queries)
	})
	t.Run("status-api", func(t *testing.T) {
		doc := programMixAPISymbol(t, "project.status")
		var queries [][]string
		for _, example := range doc.Examples {
			if len(example.Args) != 0 && example.Args[0] == "eval" && example.Stdin == "" {
				queries = append(queries, example.Args)
			}
		}
		checkCompactStatusExamples(t, queries)
	})
}

func newMixHelpProgram(t *testing.T) (*auditProduction, []recordingView) {
	t.Helper()
	f := newAuditProduction(t, "integrated-scene@2")
	var takes []recordingView
	for i, id := range []string{"01", "02"} {
		f.addScene(t, id, "Harbor "+id, "Pier", "I can hear it.", false)
		takes = append(takes, f.takeIn(t, id, "performance-"+id, pcm16WAV(48000, 2, recurringSignal(int64(i+3), 3000))))
	}
	return f, takes
}

type programMixSymbol struct {
	Name, Signature, Description, Units string
	Examples                            []discoveryExample
}

func programMixAPISymbol(t *testing.T, name string) programMixSymbol {
	t.Helper()
	result := runRecordingCommand(t, "api", name)
	if result.status != 0 {
		t.Fatalf("cue api %s failed: %s", name, result.body)
	}
	for _, symbol := range editorialField[[]programMixSymbol](t, result.body, "symbols") {
		if symbol.Name == name {
			return symbol
		}
	}
	t.Fatalf("cue api %s omitted its symbol: %s", name, result.body)
	return programMixSymbol{}
}

func programMixHelp(t *testing.T, topic string) string {
	t.Helper()
	result := runRecordingCommand(t, "help", topic)
	if result.status != 0 {
		t.Fatalf("cue help %s failed: %s", topic, result.body)
	}
	return editorialField[string](t, result.body, "description")
}

func assertProgramMixText(t *testing.T, text string, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		if !regexp.MustCompile(pattern).MatchString(text) {
			t.Errorf("guidance missing %q in %q", pattern, text)
		}
	}
}

func checkCompactStatusExamples(t *testing.T, queries [][]string) {
	t.Helper()
	if len(queries) == 0 {
		t.Fatal("status help needs a runnable cue eval example")
	}
	emptyRoot := filepath.Join(t.TempDir(), "empty")
	initProject(t, emptyRoot)
	f, jobs := newPendingBillingProject(t, reservationGeneration, "")
	f.addVoice(t)
	ready := sceneDocument{
		Source: f.doc.Source, Beat: "Name the signal", Title: "Awaiting a take",
		Cues:  []sceneCue{{ID: "opening", Kind: "dialogue", Voice: "reader", Text: "The signal is clear."}},
		Turns: []sceneTurn{{Cue: "opening", Delivery: "Level and steady"}},
	}
	f.current = writeBookScene(t, f.current, "unfinished", ready)
	assertQuery := func(root string, sceneIDs, jobRefs []string) {
		t.Helper()
		status, budget := invokeHosted(t, "", "--project", root, "eval", "project.budget()")
		if status != 0 {
			t.Fatalf("budget fixture query failed: %s", budget)
		}
		var wantBudget any
		requireOK(t, json.Unmarshal(budget, &wantBudget))
		var matching [][]string
		var results []string
		for _, query := range queries {
			status, body := invokeHosted(t, "", append([]string{"--project", root}, query...)...)
			results = append(results, string(body))
			if status == 0 {
				var value any
				requireOK(t, json.Unmarshal(body, &value))
				if compactStatusValueMatches(value, wantBudget, sceneIDs, jobRefs) {
					matching = append(matching, query)
				}
			}
		}
		if len(matching) == 0 {
			t.Fatalf("need one advertised query returning budget %s, scene list %q and unsettled job list %q, got %s", budget, sceneIDs, jobRefs, results)
		}
		queries = matching
	}
	assertQuery(emptyRoot, nil, nil)
	assertQuery(f.root, []string{"01", "unfinished"}, []string{jobs[0].Ref, jobs[1].Ref})

	// Grow the roster with a fully recorded scene and the ledger with a settled
	// charge. The previously unsettled work is still the only reported work.
	f.update(t, syncFixtureCharge(t, f.quoteHost, jobs[0].Ref, lookupCostJSON("0")))
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("finished-%d", i)
		ready.Title = id
		f.current = writeBookScene(t, f.current, id, ready)
		f.current, _ = importRecording(t, f.current, programWAV(t, recurringSignal(int64(i+3), 1000)), id, "performance", id)
	}
	assertQuery(f.root, []string{"01", "unfinished"}, []string{jobs[1].Ref})
	f.update(t, f.call(t, "", manualChargeArgs(jobs[1].Ref, 71)...))
	assertQuery(f.root, []string{"01", "unfinished"}, nil)
}

func compactStatusValueMatches(value, budget any, scenes, jobs []string) bool {
	var parts []any
	switch value := value.(type) {
	case map[string]any:
		for _, part := range value {
			parts = append(parts, part)
		}
	case []any:
		parts = value
	}
	var lists [][]any
	var hasBudget bool
	for _, part := range parts {
		if rows, ok := part.([]any); ok {
			lists = append(lists, rows)
		}
		hasBudget = hasBudget || reflect.DeepEqual(part, budget)
	}
	return hasBudget && len(parts) == 3 && len(lists) == 2 &&
		(compactStatusRowsMatch(lists[0], "scene:", scenes) && compactStatusRowsMatch(lists[1], "job:", jobs) ||
			compactStatusRowsMatch(lists[1], "scene:", scenes) && compactStatusRowsMatch(lists[0], "job:", jobs))
}

func compactStatusRowsMatch(rows []any, prefix string, ids []string) bool {
	if len(rows) != len(ids) {
		return false
	}
	for _, id := range ids {
		matches := func(value any) bool {
			s, ok := value.(string)
			return ok && strings.TrimPrefix(s, prefix) == strings.TrimPrefix(id, prefix)
		}
		if !slices.ContainsFunc(rows, func(row any) bool {
			if fields, ok := row.(map[string]any); ok {
				for _, value := range fields {
					if matches(value) {
						return true
					}
				}
			}
			return matches(row)
		}) {
			return false
		}
	}
	return true
}
