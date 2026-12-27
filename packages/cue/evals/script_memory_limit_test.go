package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	scriptMemoryCap = 8 << 20
	memoryChunk     = `"abcdefghijklmnopqrstuvwxyz"[i] * (2 << 20)`
)

func Test_CUE_225_APIReportsDefaultAndLoweredMemoryLimit(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		overrides map[string]int
		want      int
	}{
		{nil, 536870912},
		{map[string]int{"memory_bytes": scriptMemoryCap}, scriptMemoryCap},
	} {
		call, now := newHostedBoundary(t, tc.overrides)
		result, _ := call(t, now, "", "api", "limits")
		if got := readHostedLimits(t, result)["memory_bytes"]; got != tc.want {
			t.Errorf("memory_bytes with overrides %v = %d, want %d", tc.overrides, got, tc.want)
		}
	}
}

func Test_CUE_225_EvalAndRecipesLimitRetainedValues(t *testing.T) {
	_, base := newRecipeProject(t)
	// Each chunk fits on its own. The result is only an integer.
	const expr = "len([" + memoryChunk + " for i in range(8)])"
	const script = "report(" + expr + ")\n"
	writeStory(t, roomPath, recipeSource("Count retained text chunks", "[]", "{}", script))
	registerRoomRecipe(t, base.Project)
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": scriptMemoryCap})

	for _, tc := range []struct {
		name, stdin string
		args        []string
	}{
		{"eval", "", []string{"eval", expr}},
		{"stdin", script, []string{"run", "-"}},
		{"file", "", []string{"run", roomPath}},
		{"registered recipe", "", []string{"run", roomRecipe}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "registered recipe" {
				writeStory(t, roomPath, recipeSource("Current file fits in memory", "[]", "{}", "report(1)\n"))
			}
			result, _ := call(t, now, tc.stdin, tc.args...)
			assertScriptMemoryLimit(t, result)
		})
	}
	assertLedgerSuccess(t, runRecordingCommand(t, "status"), base)
}

func Test_CUE_225_TextAndWorkingAudioShareOneMemoryLimit(t *testing.T) {
	_, base := newRecipeProject(t)
	const text = `text = "x" * (4 << 20)
report(len(text))
`
	const workingAudio = `clip = audio.silence(30000)
report(clip)
`
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": scriptMemoryCap})
	t.Run("text alone", func(t *testing.T) {
		result, _ := call(t, now, text, "run", "-")
		assertLedgerSuccess(t, result, base)
		assertHostedValue(t, workingPreviewReports(t, result, 1)[0], 4<<20)
	})
	t.Run("audio alone", func(t *testing.T) {
		result, _ := call(t, now, workingAudio, "run", "-")
		assertLedgerSuccess(t, result, base)
		var audio struct{ Frames int }
		requireOK(t, json.Unmarshal(workingPreviewReports(t, result, 1)[0], &audio))
		if audio.Frames != 30*reelRate {
			t.Errorf("expected 30 seconds of working audio, got %d frames", audio.Frames)
		}
	})
	t.Run("audio and text held together", func(t *testing.T) {
		result, _ := call(t, now, text+workingAudio+"report(len(text))\n", "run", "-")
		assertScriptMemoryLimit(t, result)
	})
}

func Test_CUE_225_BuiltinCountsWorkingAudio(t *testing.T) {
	f := newImmutableClipFixture(t, reelRate, 2, listenStereoSamples(26000*reelFramesPerMS))
	edit := `scene = project.scene("01")
a = scene.take("performance").audio
scene.set_edit(audio.join([a.clip(0, 12000), a.clip(13000, 25000)]))
`
	args := workingApplyArgs("memory-join", "Keep both sides of the cut.", "-")
	current := assertSceneWrite(t, f.current, hostedCommand(t, edit, args...))
	builtinArgs := []string{"run", "@builtin/review-joins", "--arg", "scene=01"}
	defaults, now := newHostedBoundary(t, nil)
	result, _ := defaults(t, now, "", builtinArgs...)
	baseline := readJoinReview(t, result, current)
	if len(baseline.joins(t)) != 1 || len(baseline.Audio) != 1 {
		t.Fatalf("need one real join and its audition, got %+v", baseline)
	}

	before := snapshotTree(t, f.root)
	// The 24-second stereo PCM16 edit alone takes 4,608,000 bytes.
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": 4 << 20})
	result, _ = call(t, now, "", builtinArgs...)
	assertScriptMemoryLimit(t, result)
	assertNoHostedReports(t, result)
	assertTree(t, f.root, before)
}

func Test_CUE_225_MemoryFailureDiscardsStagedChanges(t *testing.T) {
	const key = "memory-rollback"
	const staged = workingLineEdit + "report(\"" + discardedReport + "\")\n"
	const script = staged + "report(len([" + memoryChunk + " for i in range(8)]))\n"
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": scriptMemoryCap})
	apply := workingApplyArgs(key, workingReason, "-")

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"apply", apply},
		{"save", []string{"run", "--save", "failed-copy", "-"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, base, scene := workingProject(t)
			before := snapshotTree(t, root)
			result, _ := call(t, now, script, tc.args...)
			assertScriptMemoryLimit(t, result)
			assertNoHostedReports(t, result)
			assertTree(t, root, before)
			assertBookDocument(t, base, "scene:01", scene)
			if tc.name == "apply" {
				retry, _ := call(t, now, staged, apply...)
				readWorkingCommit(t, retry, base, workingReason, true)
				scene.Cues[1].Text = workingLine
				assertBookDocument(t, retry.projectIdentity, "scene:01", scene)
			}
		})
	}
}

func Test_CUE_225_MemoryFailureDiscardsNominatedComparison(t *testing.T) {
	f := newStagePerformance(t)
	f.choose(t, f.fileIssue(t, f.take, "signal", 220, 250), "edit", "agent", "delegated")
	const nominate = stagedScene + `
a = scene.edit.audio
first = scene.candidate(label="Short pause", edit=a.replace(200, 300, audio.silence(25)), issue="signal")
first.listen(180, 400)
first.propose()
`
	const script = nominate + "report(len([" + memoryChunk + " for i in range(8)]))\n"
	before := snapshotTree(t, f.root)
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": scriptMemoryCap})
	result, _ := call(t, now, script, "run", "--propose", "-")
	assertScriptMemoryLimit(t, result)
	assertNoHostedReports(t, result)
	assertProposalCount(t, f.call(t, "proposals"), f.current, 0)
	assertTree(t, f.root, before)
}

func Test_CUE_226_SingleOperationsReturnMemoryDiagnostic(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	for _, tc := range []struct{ name, expr string }{
		{"list repeat", `len([0] * (1 << 20))`},
		{"expand range", `len(list(range(1 << 20)))`},
		{"replace text", `len(("a" * 4096).replace("a", "b" * 4096))`},
		// The range fits in an int, but its materialized slice cannot fit
		// in the address space. This also exercises failure before any
		// multi-gigabyte allocation can put pressure on the test host.
		{"impossible allocation", fmt.Sprintf("len(list(range(1 << %d)))", strconv.IntSize-2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runScriptMemoryChild(t, "--project", root, "eval", `{"size": `+tc.expr+"}")
			assertScriptMemoryLimit(t, result)
		})
	}
	assertLedgerSuccess(t, runRecordingCommand(t, "--project", root, "status"), base)
}

func Test_CUE_227_OnlyLiveValuesCountAgainstMemoryLimit(t *testing.T) {
	_, base := newRecipeProject(t)
	call, now := newHostedBoundary(t, map[string]int{"memory_bytes": scriptMemoryCap})
	const loop = "for i in range(16):\n    chunk = " + memoryChunk + "\n"
	t.Run("discarded chunks fit", func(t *testing.T) {
		const script = "total = 0\n" + loop + "    total += len(chunk)\n    chunk = None\nreport(total)\n"
		result, _ := call(t, now, script, "run", "-")
		assertLedgerSuccess(t, result, base)
		assertHostedValue(t, workingPreviewReports(t, result, 1)[0], 16*(2<<20))
	})
	t.Run("retaining the same chunks exceeds the cap", func(t *testing.T) {
		const script = "held = []\n" + loop + "    held.append(chunk)\nreport(len(held))\n"
		result, _ := call(t, now, script, "run", "-")
		assertScriptMemoryLimit(t, result)
	})
	t.Run("discarded working audio fits", func(t *testing.T) {
		const script = `for i in range(12):
    clip = audio.silence(12000 + i)
    report(clip)
    clip = None
`
		result, _ := call(t, now, script, "run", "-")
		assertLedgerSuccess(t, result, base)
		for i, report := range workingPreviewReports(t, result, 12) {
			var audio struct{ Frames int }
			requireOK(t, json.Unmarshal(report, &audio))
			if want := (12000 + i) * reelFramesPerMS; audio.Frames != want {
				t.Errorf("clip %d has %d frames, want %d", i, audio.Frames, want)
			}
		}
	})
}

func assertScriptMemoryLimit(t *testing.T, result commandResult) {
	t.Helper()
	assertHostedLimit(t, result)
	var diagnostic struct{ Error json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if !bytes.Contains(diagnostic.Error, []byte("memory_bytes")) {
		t.Errorf("diagnostic must name memory_bytes, got %s", result.body)
	}
}

func runScriptMemoryChild(t *testing.T, args ...string) commandResult {
	t.Helper()
	executable, err := os.Executable()
	requireOK(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, append([]string{"--cue-memory-process"}, args...)...)
	cmd.Env = append(cmd.Environ(), "GOTRACEBACK=none", "XDG_CACHE_HOME="+t.TempDir(),
		fmt.Sprintf(`%s={"memory_bytes":%d}`, hostedLimitEnv, scriptMemoryCap))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("cue %q did not return a response within the child process timeout", args)
	}
	status := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("could not start the Cue child process: %v", err)
		}
		status = exit.ExitCode()
	}
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func runScriptMemoryProcess(args []string) {
	getenv := func(key string) string {
		switch key {
		case hostedLimitEnv, "XDG_CACHE_HOME":
			return os.Getenv(key)
		default:
			return ""
		}
	}
	os.Exit(cue.RunWith(args, strings.NewReader(""), os.Stdout, os.Stderr,
		getenv, func() time.Time { return time.UnixMilli(1900000000000) }, playbackOfflineTransport{}))
}
