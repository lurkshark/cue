package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func writeScriptInput(t *testing.T, dir, name string, contents []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	requireOK(t, os.WriteFile(path, contents, 0o600))
	return path
}

func assertScriptReports(t *testing.T, output runPreview, want ...string) {
	t.Helper()
	if len(output.Reports) != len(want) {
		t.Fatalf("expected %d reports, got %s", len(want), output.Reports)
	}
	for i, report := range output.Reports {
		assertEqualJSON(t, report, []byte(want[i]))
	}
}

func Test_CUE_406_SourcePersistsVerbatimAsData(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	initialTitle := evalAt[string](t, root, previewTime, "project.title")
	const story = "project.brief.update(title=\"This is story text\")\r\nreport(\"café, 月\")\r\n# combining e\u0301\n# final line"
	file := writeScriptInput(t, t.TempDir(), "story.txt", []byte(story))
	result := callScript(t, root, "", previewTime, "", "run", "--file", "story="+file, "-e", `
source = project.add_source("story", files["story"].text)
report(source.text)
report(project.source("story").text)
`)
	staged := decodePreview(t, result)
	assertScriptReports(t, staged, strconv.Quote(story), strconv.Quote(story))
	if committed := evalAt[[]json.RawMessage](t, root, previewTime, "project.sources"); len(committed) != 0 {
		t.Errorf("the source became visible before apply: %s", committed)
	}
	applied := applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Preserve the original story")
	receiptOf(t, applied)
	requireOK(t, os.Remove(file))
	_, read := preview(t, root, previewTime, `report(project.source("story").text)`)
	assertScriptReports(t, read, strconv.Quote(story))
	if len(read.Changes) != 0 || len(read.Audio) != 0 {
		t.Errorf("reading story text had effects: %+v", read)
	}
	if got := evalAt[string](t, root, previewTime, `project.source("story").text`); got != story {
		t.Errorf("the committed source should equal %q, got %q", story, got)
	}
	evalTitle(t, root, previewTime, initialTitle, applied.projectIdentity)
	expressions := []string{`project.source("story")`, "project.sources"}
	assertDefaultResultsOmit(t, root, expressions, []string{"digest"}, story)
	for _, expr := range expressions {
		assertSummaryMatchesReport(t, root, expr, "ref", `"source:story"`)
	}
}

func Test_CUE_407_SourceOrderAndIdenticalRetry(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	_, first := preview(t, root, previewTime, `project.add_source("z-last", "First source")`)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, first).ID, "Store the first source"))
	_, second := preview(t, root, previewTime, `
project.add_source("z-last", "First source")
project.add_source("a-first", "Second source")
report([source.text for source in project.sources])
`)
	want := []string{"First source", "Second source"}
	assertScriptReports(t, second, `["First source", "Second source"]`)
	applied := applyAt(t, root, previewTime, onlyChange(t, second).ID, "Store the second source")
	receiptOf(t, applied)
	result, retry := preview(t, root, previewTime, `project.add_source("z-last", "First source")`)
	if len(retry.Changes) != 0 || result.projectIdentity != applied.projectIdentity {
		t.Errorf("identical source retry changed the project: %s", result.body)
	}
	if got := evalAt[[]string](t, root, previewTime, `[source.text for source in project.sources]`); !slices.Equal(got, want) {
		t.Errorf("expected insertion order %q, got %q", want, got)
	}
}

func Test_CUE_407_SourceRejectsConflictsAndInvalidInputs(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	_, initial := preview(t, root, previewTime, `project.add_source("story", "Original text\r\n")`)
	applied := applyAt(t, root, previewTime, onlyChange(t, initial).ID, "Store the source")
	receiptOf(t, applied)
	for _, test := range []struct{ name, source, code string }{
		{"different-line-ending", `project.add_source("story", "Original text\n")`, "SOURCE_EXISTS"},
		{"empty-text", `project.add_source("another-story", "")`, ""},
		{"invalid-id", `project.add_source("../another-story", "Some text")`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := callScript(t, root, "", previewTime, "", "run", "-e", test.source)
			scriptFailure(t, result, test.code)
		})
	}
	read := callScript(t, root, "", previewTime, "", "eval", `[source.text for source in project.sources]`)
	if got := evalValue[[]string](t, read); !slices.Equal(got, []string{"Original text\r\n"}) || read.projectIdentity != applied.projectIdentity {
		t.Errorf("invalid source edits changed the catalog: %s", read.body)
	}
	if got := evalAt[[]savedChange](t, root, previewTime, "project.changes"); len(got) != 1 {
		t.Errorf("invalid source edits saved changes: %+v", got)
	}
}

func Test_CUE_412_RunAndEvalUseExplicitCallerRelativeInputs(t *testing.T) {
	root, caller := t.TempDir(), t.TempDir()
	identity := initProject(t, root)
	writeScriptInput(t, root, "story.txt", []byte("wrong project-relative story"))
	writeScriptInput(t, root, "notes.json", []byte(`{"lines":["wrong project file"]}`))
	const story = "Caller story\r\nCafé"
	writeScriptInput(t, caller, "story.txt", []byte(story))
	writeScriptInput(t, caller, "notes.json", []byte(`{"lines":[2,true,null,"moth"]}`))
	writeScriptInput(t, caller, "private.txt", []byte("unannounced private contents"))
	const expression = `[files["story"].text, files["notes"].json["lines"], args["tag"], args["count"], type(args["count"])]`
	operands := []string{"--file", "story=story.txt", "--file", "notes=notes.json", "--arg", "tag=a=b", "--arg", "count=0017"}
	const expected = `["Caller story\r\nCafé", [2,true,null,"moth"], "a=b", "0017", "string"]`
	t.Chdir(caller)
	queryArgs := append([]string{"eval"}, operands...)
	query := callScript(t, root, "", previewTime, "", append(queryArgs, expression)...)
	assertEqualJSON(t, evalValue[json.RawMessage](t, query), []byte(expected))
	runArgs := append([]string{"run"}, operands...)
	run := callScript(t, root, "", previewTime, "", append(runArgs, "-e", "report("+expression+")")...)
	output := decodePreview(t, run)
	assertScriptReports(t, output, expected)
	if query.projectIdentity != identity || run.projectIdentity != identity || len(output.Changes) != 0 {
		t.Errorf("read-only inputs changed the selected project: %s, %s", query.body, run.body)
	}
	for _, forbidden := range []string{`files["private"].text`, `files["private.txt"].text`, `files[` + strconv.Quote(filepath.Join(caller, "private.txt")) + `].text`} {
		result := callScript(t, root, "", previewTime, "", "eval", "--file", "story=story.txt", forbidden)
		scriptFailure(t, result, "")
		if strings.Contains(string(result.body), "unannounced private contents") {
			t.Errorf("a file that was not supplied became visible: %s", result.body)
		}
	}
}

func Test_CUE_413_ApplyUsesPreviewedFileBytesAfterChangesToFiles(t *testing.T) {
	root, inputs := t.TempDir(), t.TempDir()
	initProject(t, root)
	const deleted = "Removed after preview\r\nCafé"
	const changed = "Rewritten after preview\n月"
	removed := writeScriptInput(t, inputs, "deleted.txt", []byte(deleted))
	rewritten := writeScriptInput(t, inputs, "changed.txt", []byte(changed))
	staged := decodePreview(t, callScript(t, root, "", previewTime, "", "run", "--file", "deleted="+removed,
		"--file", "changed="+rewritten, "-e", `
project.add_source("deleted", files["deleted"].text)
project.add_source("changed", files["changed"].text)
report([source.text for source in project.sources])
`))
	expected, err := json.Marshal([]string{deleted, changed})
	requireOK(t, err)
	assertScriptReports(t, staged, string(expected))
	change := onlyChange(t, staged)
	requireOK(t, os.Remove(removed))
	requireOK(t, os.WriteFile(rewritten, []byte("A different version"), 0o600))
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Apply the previewed source bytes"))
	got := evalAt[json.RawMessage](t, root, previewTime, `[project.source("deleted").text, project.source("changed").text]`)
	assertEqualJSON(t, got, expected)
}

func Test_CUE_414_FileFailuresBeforeScriptAndDuringDecoding(t *testing.T) {
	root, inputs := t.TempDir(), t.TempDir()
	initProject(t, root)
	valid := writeScriptInput(t, inputs, "valid.txt", []byte("plain text"))
	badUTF8 := writeScriptInput(t, inputs, "binary.txt", []byte{0xff, 0x80})
	badJSON := writeScriptInput(t, inputs, "malformed.json", []byte(`{"unfinished":`))
	for _, test := range []struct{ name, path string }{
		{"missing", filepath.Join(inputs, "missing.txt")},
		{"unreadable", t.TempDir()},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The script would fail on its own if execution reached the first operation.
			result := callScript(t, root, "", previewTime, "", "run", "--file", "unavailable="+test.path, "-e", `fail("script reached its first operation")`)
			diagnostic := scriptFailure(t, result, "")
			detail := diagnostic.Message + " " + diagnostic.Subject
			if strings.Contains(diagnostic.Message, "script reached its first operation") ||
				(!strings.Contains(detail, "unavailable") && !strings.Contains(detail, test.path)) {
				t.Errorf("expected the file failure to precede execution, got %s", result.body)
			}
		})
	}
	utf8 := callScript(t, root, "", previewTime, "", "eval", "--file", "binary-input="+badUTF8, `files["binary-input"].text`)
	badEncoding := scriptFailure(t, utf8, "")
	malformed := callScript(t, root, "", previewTime, "", "eval", "--file", "json-input="+badJSON, `files["json-input"].json`)
	badSyntax := scriptFailure(t, malformed, "")
	if badEncoding.Code == badSyntax.Code {
		t.Errorf("text encoding and JSON errors shared code %q: %s, %s", badEncoding.Code, utf8.body, malformed.body)
	}
	for _, test := range []struct{ subject, filename, detail string }{
		{"binary-input", filepath.Base(badUTF8), badEncoding.Subject + " " + badEncoding.Message},
		{"json-input", filepath.Base(badJSON), badSyntax.Subject + " " + badSyntax.Message},
	} {
		if !strings.Contains(test.detail, test.subject) && !strings.Contains(test.detail, test.filename) {
			t.Errorf("the decoding error must name %q, got %s", test.subject, test.detail)
		}
	}
	t.Run("malformed-JSON-is-still-text", func(t *testing.T) {
		if got := evalValue[string](t, callScript(t, root, "", previewTime, "", "eval", "--file", "plain="+badJSON, `files["plain"].text`)); got != `{"unfinished":` {
			t.Errorf("text access returned %q", got)
		}
	})
	t.Run("repeated-file", func(t *testing.T) {
		result := callScript(t, root, "", previewTime, "", "run", "--file", "again="+valid,
			"--file", "again="+valid, "-e", `report(files["again"].text)`)
		scriptFailure(t, result, "USAGE")
	})
	t.Run("repeated-arg", func(t *testing.T) {
		result := callScript(t, root, "", previewTime, "", "eval", "--arg", "again=1", "--arg", "again=2", `args["again"]`)
		scriptFailure(t, result, "USAGE")
	})
}

func Test_CUE_415_NamedFilesWithoutAProject(t *testing.T) {
	caller := t.TempDir()
	writeScriptInput(t, caller, "notes.json", []byte(`{"note":"Loose café"}`))
	t.Chdir(caller)
	const expression = `files["notes"].json["note"]`
	query := runCommand(t, "eval", "--file", "notes=notes.json", expression)
	if got := evalValue[string](t, query); got != "Loose café" || query.projectIdentity != (projectIdentity{}) {
		t.Errorf("standalone eval should return the named file value without a project: %s", query.body)
	}
	run := runCommand(t, "run", "--file", "notes=notes.json", "-e", "report("+expression+")")
	output := decodePreview(t, run)
	assertScriptReports(t, output, `"Loose café"`)
	if run.projectIdentity != (projectIdentity{}) || len(output.Changes) != 0 {
		t.Errorf("standalone run unexpectedly used a project: %s", run.body)
	}
	scriptFailure(t, runCommand(t, "eval", "--file", "notes=notes.json", `[files["notes"].text, project.title]`), "NO_PROJECT")
	scriptFailure(t, runCommand(t, "run", "--file", "notes=notes.json", "-e", `project.add_source("notes", files["notes"].text)`), "NO_PROJECT")
}
