package evals_test

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	audioTimeLimit   = `{"time_ms":50}`
	audioStopGrace   = time.Second
	longAudioAnalyze = `report(review.analyze(audio.silence(120000000)))`
)

func stagedAudioScript(work string) string {
	return titleEdit("Discard this audio preview") + `
project.candidate("Before processing")
listen(audio.silence(10), label="Already prepared")
` + work
}

func assertAudioRunFailed(t *testing.T, root string, before json.RawMessage, result commandResult, limit string) scriptDiagnostic {
	t.Helper()
	diagnostic := scriptFailure(t, result, "LIMIT_EXCEEDED")
	if diagnostic.Limit != limit {
		t.Errorf("expected the %s limit, got %s", limit, result.body)
	}
	assertResultOmits(t, result.body, []string{"audio", "changes", "reports"})
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
	return diagnostic
}

func Test_CUE_395_AudioMeasurementCountsTowardScriptTime(t *testing.T) {
	t.Run("generated silence", func(t *testing.T) {
		listeningCache(t)
		root := t.TempDir()
		initProject(t, root)
		before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
		result := callScript(t, root, "", previewTime, audioTimeLimit, "run", "-e",
			stagedAudioScript(`report(review.analyze(audio.silence(3600000)))`))
		assertAudioRunFailed(t, root, before, result, "time_ms")
	})

	t.Run("retained scene recording", func(t *testing.T) {
		listeningCache(t)
		root := recordingProject(t, "integrated-scene@2", "")
		const rate, seconds = 8000, 300
		path := sparseValidationWAV(t, rate, 1, rate*seconds)
		commitRecording(t, root, "07", "performance", "long", path)
		before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
		result := callScript(t, root, "", previewTime, audioTimeLimit, "run", "-e",
			stagedAudioScript(`report(review.analyze(project.take("long").audio))`))
		diagnostic := assertAudioRunFailed(t, root, before, result, "time_ms")
		help := diagnostic.Message + " " + diagnostic.Hint
		if !strings.Contains(help, "cue check") && !strings.Contains(help, "cue render") {
			t.Errorf("audio timeout should suggest how to check or render the retained recording, got %s", result.body)
		}
	})
}

func Test_CUE_669_RepeatedPlaybackStopsAtTheDeadline(t *testing.T) {
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	code := stagedAudioScript(`listen(audio.silence(frames(1)).repeat(2000000), label="Long repeat")`)
	start := time.Now()
	result := callScript(t, root, "", previewTime, audioTimeLimit, "run", "-e", code)
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond+audioStopGrace {
		t.Errorf("repeated audio took %v to stop after a 50 ms limit", elapsed)
	}
	assertAudioRunFailed(t, root, before, result, "time_ms")
}

func Test_CUE_387_ComplexPlaybackNamesTheMemoryLimit(t *testing.T) {
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	code := stagedAudioScript(`a = audio.silence(20)
for i in range(20):
    a = a.mix(a)
listen(a, label="Deep mix")`)
	result := callScript(t, root, "", previewTime, "", "run", "-e", code)
	assertAudioRunFailed(t, root, before, result, "memory_bytes")
}

func Test_CUE_669_InterruptStopsScriptAudio(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Process.Signal does not support os.Interrupt on Windows")
	}
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	process := newScriptProcess(t, root, previewTime, "run", "-e", stagedAudioScript(longAudioAnalyze))
	requireOK(t, process.command.Start())
	t.Cleanup(func() { _ = process.command.Process.Kill() })
	time.Sleep(150 * time.Millisecond)
	start := time.Now()
	requireOK(t, process.command.Process.Signal(os.Interrupt))
	watchdog := time.AfterFunc(audioStopGrace, func() { _ = process.command.Process.Kill() })
	defer watchdog.Stop()
	if err := process.command.Wait(); err == nil || !watchdog.Stop() {
		t.Errorf("interrupted audio did not exit unsuccessfully within %v, got %v after %v", audioStopGrace, err, time.Since(start))
	}
	if process.stdout.Len() != 0 {
		assertResultOmits(t, process.stdout.Bytes(), []string{"audio", "changes"})
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
}

func Test_CUE_669_MCPClientCancellationStopsScriptAudio(t *testing.T) {
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	before := evalAt[json.RawMessage](t, root, previewTime, "project.changes")
	session := openMCP(t, root, 0)
	session.nextID++
	runID := session.nextID
	start := time.Now()
	requireOK(t, session.send.Encode(mcpParams{"jsonrpc": "2.0", "id": runID, "method": "tools/call", "params": mcpParams{
		"name": "run", "arguments": mcpParams{"script": stagedAudioScript(longAudioAnalyze)},
	}}))
	time.Sleep(150 * time.Millisecond)
	cancelled := time.Now()
	requireOK(t, session.send.Encode(mcpParams{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": mcpParams{
		"requestId": runID,
	}}))
	session.nextID++
	evalID := session.nextID
	requireOK(t, session.send.Encode(mcpParams{"jsonrpc": "2.0", "id": evalID, "method": "tools/call", "params": mcpParams{
		"name": "eval", "arguments": mcpParams{"expr": "project.changes"},
	}}))
	watchdog := time.AfterFunc(audioStopGrace, func() { _ = session.cmd.Process.Kill() })
	defer watchdog.Stop()
	responses := make(map[int]mcpToolResult)
	for len(responses) < 2 {
		message, err := session.read()
		requireOK(t, err)
		if message.ID == 0 {
			continue
		}
		if message.ID != runID && message.ID != evalID {
			t.Fatalf("unexpected MCP response ID %d", message.ID)
		}
		var result mcpToolResult
		requireOK(t, json.Unmarshal(message.Result, &result))
		if result.IsError != (message.ID == runID) || len(result.Content) != 1 || result.Content[0].Type != "text" {
			t.Fatalf("MCP response %d must contain only text and have isError=%v, got %.1000s", message.ID, message.ID == runID, message.Result)
		}
		responses[message.ID] = result
	}
	if !watchdog.Stop() {
		t.Errorf("the canceled MCP call or the next call took more than %v after cancellation", audioStopGrace)
	}
	assertResultOmits(t, []byte(responses[runID].Content[0].Text), []string{"audio", "changes"})
	var followup struct{ Value json.RawMessage }
	requireOK(t, json.Unmarshal([]byte(responses[evalID].Content[0].Text), &followup))
	assertEqualJSON(t, followup.Value, before)

	// Keep the server idle long enough to detect an audio worker that outlives
	// its request. The server can reply before its audio worker is finished.
	time.Sleep(time.Until(cancelled.Add(2200 * time.Millisecond)))
	session.close(t)
	budget := cancelled.Sub(start) + audioStopGrace + 150*time.Millisecond
	if cpu := session.cmd.ProcessState.UserTime(); cpu > budget {
		t.Errorf("cancelled audio used %v of server CPU, exceeding %v including startup and the stop allowance", cpu, budget)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, "project.changes"), before)
}
