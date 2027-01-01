package evals_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const briefMissing = "project.brief.missing"
const briefText = "project.brief.text"
const briefHistory = "project.brief.history()"

func commitIntake(t *testing.T, root, code, reason string) commandResult {
	t.Helper()
	_, output := preview(t, root, previewTime, code)
	result := applyAt(t, root, previewTime, onlyChange(t, output).ID, reason)
	receiptOf(t, result)
	return result
}

func assertBriefMissing(t *testing.T, root string, want []string) {
	t.Helper()
	got := evalAt[[]string](t, root, previewTime, briefMissing)
	if !slices.Equal(got, want) {
		t.Fatalf("got missing brief fields %q, want %q", got, want)
	}
}

func assertBriefIncludes(t *testing.T, text string, answers ...string) {
	t.Helper()
	for _, answer := range answers {
		if !strings.Contains(text, answer) {
			t.Errorf("brief is missing answer %q in %q", answer, text)
		}
	}
}

func assertIntakeNamesField(t *testing.T, result commandResult, field string) {
	t.Helper()
	diagnostic := scriptFailure(t, result, "")
	word := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(field) + `\b`)
	if !word.MatchString(diagnostic.Subject) && !word.MatchString(diagnostic.Message) {
		t.Errorf("the failure must identify %q, got %s", field, result.body)
	}
}

func assertNextBriefField(t *testing.T, root, field, questionWords string) {
	t.Helper()
	result := callScript(t, root, "", previewTime, "", "next")
	next := successJSON[struct {
		Field, Stage   string
		Task, Question json.RawMessage
	}](t, result)
	question := regexp.MustCompile(`(?i)\b(?:` + questionWords + `)\b`)
	if next.Field != "" {
		if next.Field == field {
			return
		}
	} else if next.Stage == field || hasGuidance(next.Task, question) || hasGuidance(next.Question, question) {
		return
	}
	t.Errorf("cue next should ask for the first missing brief field %q, got %s", field, result.body)
}

func Test_CUE_417_BriefStepsFollowNextAndSavePartialAnswers(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	commitIntake(t, root, `project.add_source("story", "A clockmaker hears a second chime.")`, "Save the story")
	fields := []string{"title", "audience", "treatment", "narrator", "sound"}
	assertBriefMissing(t, root, fields)
	before := evalAt[string](t, root, previewTime, briefText)

	// Answer two nonconsecutive questions in reverse order, leaving the first one open.
	const partial = `project.brief.update(sound="A single clock", treatment="Keep the unexpected ending")`
	_, output := preview(t, root, previewTime, partial+"\nreport("+briefMissing+")")
	if len(output.Reports) != 1 {
		t.Fatalf("expected one report of the staged missing fields, got %+v", output.Reports)
	}
	assertEqualJSON(t, output.Reports[0], []byte(`["title", "audience", "narrator"]`))
	assertBriefMissing(t, root, fields)
	if got := evalAt[string](t, root, previewTime, briefText); got != before {
		t.Errorf("preview changed the committed brief from %q to %q", before, got)
	}
	onlyChange(t, output)

	for index, answer := range []struct {
		value, questionWords string
	}{
		{"Second Chime", "title|name"},
		{"Late-night listeners", "audience|listen|listeners"},
		{"Preserve the ticking motif", "treatment|adapt|adaptation|preserve"},
		{"A matter-of-fact apprentice", "narrator|narrate|narration"},
		{"A single clock", "sound|music|ambience|effects"},
	} {
		field := fields[index]
		assertNextBriefField(t, root, field, answer.questionWords)
		update := "project.brief.update(" + field + "=" + strconv.Quote(answer.value) + ")"
		commitIntake(t, root, update, "Save the producer's answer")
		assertBriefMissing(t, root, fields[index+1:])
	}

	commitIntake(t, root, `project.brief.update(sound="Close-miked chimes", treatment="Keep the unexpected ending")`, "Revise sound and treatment")
	text := evalValue[string](t, callInNewProcess(t, root, previewTime, "eval", briefText))
	assertBriefIncludes(t, text, "Second Chime", "Late-night listeners", "Keep the unexpected ending",
		"A matter-of-fact apprentice", "Close-miked chimes")
	if strings.Contains(text, "A single clock") || strings.Contains(text, "Preserve the ticking motif") {
		t.Errorf("brief still has a replaced answer: %q", text)
	}
	assertBriefMissing(t, root, nil)
}

func Test_CUE_417_BriefUpdateRejectsInvalidFieldsWithoutSaving(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	current := commitIntake(t, root, `project.brief.update(title="The Unchanged Title")`, "Save the title")
	before := evalAt[[]savedChange](t, root, previewTime, "project.changes")
	for _, tc := range []struct{ field, literal string }{
		{"title", `""`},
		{"audience", `"  \t"`},
		{"treatment", `""`},
		{"narrator", `""`},
		{"sound", `""`},
		{"target_length", `"10 minutes"`},
	} {
		t.Run(tc.field, func(t *testing.T) {
			code := `project.brief.update(title="Would otherwise be saved")` + "\n" +
				`project.candidate("Unsaved alternative")` + "\n" +
				"project.brief.update(" + tc.field + "=" + tc.literal + ")"
			assertIntakeNamesField(t, callScript(t, root, "", previewTime, "", "run", "-e", code), tc.field)
		})
	}
	evalTitle(t, root, previewTime, "The Unchanged Title", current.projectIdentity)
	assertBriefMissing(t, root, []string{"audience", "treatment", "narrator", "sound"})
	if after := evalAt[[]savedChange](t, root, previewTime, "project.changes"); !slices.EqualFunc(before, after, sameSavedChange) {
		t.Errorf("invalid updates changed the saved candidates: before %+v, after %+v", before, after)
	}
}

func sameSavedChange(a, b savedChange) bool {
	return a.ID == b.ID && a.State == b.State
}

func Test_CUE_418_BriefRendersMarkdownAndKeepsVerbatimReplacement(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	commitIntake(t, root, `project.brief.update(title="Winter Market")`, "Save the title")
	assertBriefIncludes(t, evalAt[string](t, root, previewTime, briefText), "Winter Market")
	commitIntake(t, root, `project.brief.update(audience="Night-shift workers", narrator="An older sibling")`, "Save the other brief answers")
	rendered := evalAt[string](t, root, previewTime, briefText)
	assertBriefIncludes(t, rendered, "Winter Market", "Night-shift workers", "An older sibling")
	markdown := regexp.MustCompile("(?m)^(?:#{1,6} +|[-*+] +|\\*\\*.+\\*\\*|=+$|-+$|\\|.+\\|)")
	if !markdown.MatchString(rendered) {
		t.Errorf("the generated brief should use Markdown formatting, got %q", rendered)
	}

	const replacement = "# Réalisation\r\n\r\nAim for **twelve minutes**.  \r\n\nLast line without a terminator."
	code := "project.brief.replace(" + strconv.Quote(replacement) + ")\nreport(" + briefText + ")"
	_, output := preview(t, root, previewTime, code)
	if len(output.Reports) != 1 {
		t.Fatalf("expected one report of replacement text, got %+v", output.Reports)
	}
	assertEqualJSON(t, output.Reports[0], []byte(strconv.Quote(replacement)))
	if got := evalAt[string](t, root, previewTime, briefText); got != rendered {
		t.Errorf("preview replaced committed brief %q with %q", rendered, got)
	}
	applied := applyAt(t, root, previewTime, onlyChange(t, output).ID, "Adopt the producer's edited brief")
	receiptOf(t, applied)
	if got := evalValue[string](t, callInNewProcess(t, root, previewTime, "eval", briefText)); got != replacement {
		t.Errorf("replacement bytes changed: got %q, want %q", got, replacement)
	}
	evalTitle(t, root, previewTime, "Winter Market", applied.projectIdentity)
	assertBriefMissing(t, root, []string{"treatment", "sound"})

	for _, invalid := range []string{`""`, `" \t\r\n"`, `"before\x00after"`, `"before\xffafter"`} {
		scriptFailure(t, callScript(t, root, "", previewTime, "", "run", "-e", "project.brief.replace("+invalid+")"), "")
	}
	result := callScript(t, root, "", previewTime, "", "eval", briefText)
	if got := evalValue[string](t, result); got != replacement || result.projectIdentity != applied.projectIdentity {
		t.Errorf("invalid replacement changed the brief or revision: %s", result.body)
	}
}

type briefVersion struct {
	Revision string
	Text     string
}

func Test_CUE_419_BriefHistoryReturnsCommittedTextInRevisionOrder(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	expected := evalAt[[]briefVersion](t, root, previewTime, briefHistory)
	commitBrief := func(code string) {
		t.Helper()
		result := commitIntake(t, root, code, "Commit this version of the brief")
		expected = append(expected, briefVersion{result.Revision, evalAt[string](t, root, previewTime, briefText)})
	}

	commitBrief(`project.brief.update(title="After the Storm")`)
	commitIntake(t, root, `project.add_source("story", "A boat returns to the harbor.")`, "Save an unrelated story")
	commitBrief(`project.brief.update(sound="Water lapping against the hull")`)
	commitBrief(`project.brief.replace("# After the Storm\r\n\r\nNo music.  \r\n")`)

	_, noop := preview(t, root, previewTime, `project.brief.replace("# After the Storm\r\n\r\nNo music.  \r\n")`)
	if len(noop.Changes) != 0 {
		t.Errorf("replacing the brief with its current text staged a change: %+v", noop.Changes)
	}
	_, pending := preview(t, root, previewTime, `project.brief.replace("# A version that was only previewed")`)
	onlyChange(t, pending)
	got := evalValue[[]briefVersion](t, callInNewProcess(t, root, previewTime, "eval", briefHistory))
	if !slices.Equal(got, expected) {
		t.Errorf("brief history returned %+v, want committed versions %+v in order", got, expected)
	}
}
