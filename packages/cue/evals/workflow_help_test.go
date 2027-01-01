package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var usageCommand = regexp.MustCompile(`^cue\s+(?:\[--project [^\]]+\]\s+)?(\S+)`)

func supportedCommands(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	initProject(t, root)
	commands := []string{"init", "next", "help", "--version"}
	// Check the command routes independently of the help listings under test.
	if result := runCommand(t, "--project", root, "eval", "1"); result.status == 0 {
		commands = append(commands, "eval")
	}
	if result := runCommand(t, "--project", root, "run", "-e", "report(1)"); result.status == 0 {
		commands = append(commands, "run")
	}
	result := runCommand(t, "--project", root, "apply", "no-such-change", "--reason", "Probe command availability")
	if result.status != 0 && result.Error.Code == "CHANGE_NOT_FOUND" {
		commands = append(commands, "apply")
	}
	if result := runCommand(t, "--project", root, "check", "scene:missing"); result.status != 0 && result.Error.Code == "SCENE_NOT_FOUND" {
		commands = append(commands, "check")
	}
	if result := runCommand(t, "--project", root, "render", "scene:missing"); result.status != 0 && result.Error.Code == "SCENE_NOT_FOUND" {
		commands = append(commands, "render")
	}
	if result := runCommand(t, "--project", root, "export", "brief", filepath.Join(t.TempDir(), "brief.md")); result.status == 0 {
		commands = append(commands, "export")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	sample, _ := recordingWAV(t, t.TempDir(), "command-probe.wav", 1, 480, 1000)
	if result := callScript(t, root, "", previewTime, "", "listen", sample); result.status == 0 {
		commands = append(commands, "listen")
	}
	result = runCommand(t, "--project", root, "attest", "heard", "no-such-report", "--withdraw", "--reason", "Probe command availability")
	if result.status != 0 && result.Error.Code == "OBSERVATION_NOT_FOUND" {
		commands = append(commands, "attest")
	}
	if result := callScript(t, root, "", previewTime, "", "budget"); result.status == 0 {
		commands = append(commands, "budget")
	}
	if result := callScript(t, root, "", previewTime, "", "grant", "order_missing", "--reserve", "1", "--reason", "Probe command availability"); result.status != 0 && result.Error.Code == "ORDER_NOT_FOUND" {
		commands = append(commands, "grant")
	}
	if result := callScript(t, root, "", previewTime, "", "submit", "order_missing"); result.status != 0 && result.Error.Code == "ORDER_NOT_FOUND" {
		commands = append(commands, "submit")
	}
	if result := callScript(t, t.TempDir(), "", previewTime, "", "sync"); result.status != 0 && result.Error.Code == "NO_PROJECT" {
		commands = append(commands, "sync")
	}
	if result := storageAt(t, root, previewTime); result.status == 0 {
		commands = append(commands, "storage")
	}
	if probeMCP(t, root) {
		commands = append(commands, "mcp")
	}
	return commands
}

func Test_CUE_018_HelpListsOnlySupportedCommands(t *testing.T) {
	commands := supportedCommands(t)
	outside := t.TempDir()
	t.Chdir(outside)
	before := snapshotTree(t, outside)
	rootHelp := runCommand(t, "help")
	assertRootUsage(t, rootHelp, commands)
	assertTree(t, outside, before)

	broken := t.TempDir()
	initProject(t, broken)
	requireOK(t, os.WriteFile(filepath.Join(broken, projectMarker), []byte("{broken"), 0o600))
	t.Chdir(broken)
	assertFailure(t, "INVALID_PROJECT", "next")
	before = snapshotTree(t, broken)
	brokenHelp := runCommand(t, "help")
	assertRootUsage(t, brokenHelp, commands)
	for _, topic := range commands {
		t.Run(topic, func(t *testing.T) {
			page := runCommand(t, "help", topic)
			assertSameResult(t, page, runCommand(t, topic, "--help"))
			if page.status != 0 {
				t.Errorf("help for %q failed: %s", topic, page.body)
			}
		})
	}
	assertTree(t, broken, before)
}

func Test_CUE_018_UnknownHelpTopicSuggestsClosestCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, test := range []struct{ typo, want string }{{"inti", "init"}, {"nex", "next"}} {
		result := assertFailure(t, "USAGE", "help", test.typo)
		if !hasGuidance(result.body, commandMention(test.want)) {
			t.Errorf("help for %q should suggest %q, got %s", test.typo, test.want, result.body)
		}
	}
}

func Test_CUE_383_UnknownAndRemovedCommandsListSupportedCommands(t *testing.T) {
	const unknownName = "quux"
	commands := supportedCommands(t)
	unknownNames := []string{unknownName, "status", "version", "cache", "api"}
	if !slices.Contains(commands, "mcp") {
		unknownNames = append(unknownNames, "mcp")
	}
	if !slices.Contains(commands, "run") {
		unknownNames = append(unknownNames, "run")
	}
	outside := t.TempDir()
	root := filepath.Join(outside, "project")
	initProject(t, root)
	for _, caller := range []string{outside, root} {
		t.Chdir(caller)
		before := snapshotTree(t, outside)
		unknown := runCommand(t, unknownName)
		for _, name := range unknownNames {
			t.Run(filepath.Base(caller)+"/"+name, func(t *testing.T) {
				result := assertFailure(t, "USAGE", name)
				for _, command := range commands {
					if !hasGuidance(result.body, commandMention(command)) {
						t.Errorf("cue %q must list %q as a supported command, got %s", name, command, result.body)
					}
				}
				want := unknown
				// The generic diagnostic may echo the name that was passed in.
				want.body = bytes.ReplaceAll(unknown.body, []byte(unknownName), []byte(name))
				assertSameResult(t, want, result)
			})
		}
		assertTree(t, outside, before)
	}
}

func assertRootUsage(t *testing.T, result commandResult, commands []string) {
	t.Helper()
	if result.status != 0 {
		t.Fatalf("cue help failed: %s", result.body)
	}
	var help struct{ Usage []string }
	requireOK(t, json.Unmarshal(result.body, &help))
	if len(help.Usage) != len(commands) {
		t.Fatalf("usage must list %d commands, one per line, got %d lines", len(commands), len(help.Usage))
	}
	var got []string
	for _, line := range help.Usage {
		fields := usageCommand.FindStringSubmatch(line)
		if len(fields) == 0 || strings.ContainsAny(line, "\r\n") {
			t.Errorf("usage must list one command per line, got %q", line)
			continue
		}
		got = append(got, fields[1])
	}
	want := slices.Clone(commands)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("usage must list exactly %v, got %q", want, help.Usage)
	}
	if !slices.Contains(help.Usage, "cue init PATH") {
		t.Errorf("usage lacks the init line required by release packaging: %q", help.Usage)
	}
}

func commandMention(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^-\w])` + regexp.QuoteMeta(name) + `($|[^-\w])`)
}

func assertSameResult(t *testing.T, first, second commandResult) {
	t.Helper()
	var a, b any
	requireOK(t, json.Unmarshal(first.body, &a))
	requireOK(t, json.Unmarshal(second.body, &b))
	if first.status != second.status || !reflect.DeepEqual(a, b) {
		t.Errorf("expected matching results, got status %d and %s, then status %d and %s", first.status, first.body, second.status, second.body)
	}
}
