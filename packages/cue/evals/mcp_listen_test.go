package evals_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

type listenSession struct {
	input *json.Encoder
	lines chan []byte
	id    int
}
type toolPlayback struct {
	IsError bool
	Content []struct {
		Type, Text, MIMEType string
		Data                 []byte
	}
}

func openListenSession(t *testing.T, f playbackFixture) *listenSession {
	t.Helper()
	in, send := io.Pipe()
	receive, out := io.Pipe()
	s := &listenSession{input: json.NewEncoder(send), lines: make(chan []byte, 5)}
	exited := make(chan int, 1)
	go func() {
		defer in.Close()
		defer out.Close()
		exited <- cue.RunWith([]string{"mcp"}, in, out, io.Discard, playbackEnv(f.cache), func() time.Time { return f.now }, playbackOfflineTransport{})
	}()
	go func() {
		defer close(s.lines)
		scanner := bufio.NewScanner(receive)
		scanner.Buffer(nil, 8<<20)
		for scanner.Scan() {
			s.lines <- slices.Clone(scanner.Bytes())
		}
	}()
	t.Cleanup(func() {
		send.Close()
		defer receive.Close()
		select {
		case status := <-exited:
			if status != 0 {
				t.Errorf("MCP exited with %d", status)
			}
		case <-time.After(5 * time.Second):
			t.Error("MCP did not exit on EOF")
			return
		}
		for extra := range s.lines {
			t.Errorf("unexpected stdout %.100s", extra)
		}
	})
	var init struct {
		ProtocolVersion string
		Capabilities    struct{ Tools *struct{} }
	}
	s.request(t, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "cue-eval", "version": "1"}}, &init)
	if init.ProtocolVersion == "" || init.Capabilities.Tools == nil {
		t.Fatal("missing protocol version or tools capability")
	}
	requireOK(t, s.input.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}))
	return s
}

func (s *listenSession) request(t *testing.T, method string, params any, target any) {
	t.Helper()
	s.id++
	requireOK(t, s.input.Encode(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params}))
	select {
	case line := <-s.lines:
		var rpc struct {
			JSONRPC string
			ID      int
			Result  json.RawMessage
		}
		requireOK(t, json.Unmarshal(line, &rpc))
		if rpc.JSONRPC != "2.0" || rpc.ID != s.id || len(rpc.Result) == 0 {
			t.Fatalf("bad %s reply %.300s", method, line)
		}
		requireOK(t, json.Unmarshal(rpc.Result, target))
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout for %s", method)
	}
}

func (s *listenSession) call(t *testing.T, stdin string, args ...string) toolPlayback {
	t.Helper()
	input := map[string]any{"args": args}
	if stdin != "" {
		input["stdin"] = stdin
	}
	var result toolPlayback
	s.request(t, "tools/call", map[string]any{"name": "listen", "arguments": input}, &result)
	if len(result.Content) == 0 || result.Content[0].Type != "text" || !json.Valid([]byte(result.Content[0].Text)) {
		t.Fatal("missing Cue JSON as first content item")
	}
	return result
}

func Test_CUE_256_MCPInitializeListAndRecover(t *testing.T) {
	f := newPlaybackFixture(t, 48000)
	s := openListenSession(t, f)
	var list struct {
		Tools []struct {
			Name, Description string
			InputSchema       struct {
				Type       string
				Required   []string
				Properties map[string]struct {
					Type  string
					Items struct{ Type string }
				}
			}
			Annotations struct{ ReadOnlyHint bool }
		}
	}
	s.request(t, "tools/list", map[string]any{}, &list)
	if len(list.Tools) != 1 {
		t.Fatal("expected only listen")
	}
	tool := list.Tools[0]
	schema := tool.InputSchema
	if tool.Name != "listen" || tool.Description == "" || !tool.Annotations.ReadOnlyHint || schema.Type != "object" || !slices.Contains(schema.Required, "args") || slices.Contains(schema.Required, "stdin") || schema.Properties["args"].Type != "array" || schema.Properties["args"].Items.Type != "string" || schema.Properties["stdin"].Type != "string" {
		t.Fatalf("invalid tool %+v", tool)
	}
	if !s.call(t, "", "listen", "missing.wav").IsError || s.call(t, "", "listen", f.source).IsError {
		t.Fatal("failed call must leave server available")
	}
	help := runCommand(t, "help", "mcp")
	if help.status != 0 || !bytes.Contains(help.body, []byte("cue mcp")) || !bytes.Contains(help.body, []byte("audio")) {
		t.Error("missing server help")
	}
}

func checkToolAudio(t *testing.T, r toolPlayback, urls ...string) {
	t.Helper()
	if r.IsError || len(r.Content) != len(urls)+1 {
		t.Fatalf("unexpected playback %.250s", r.Content[0].Text)
	}
	for i, raw := range urls {
		c := r.Content[i+1]
		if c.Type != "audio" || c.MIMEType != "audio/wav" || !bytes.Equal(c.Data, listenAudioURL(t, raw)) {
			t.Errorf("wrong attachment %d", i)
		}
	}
}

func Test_CUE_257_MultipleAudioItemsInOrderAndTextOnly(t *testing.T) {
	root, _, _ := voiceSampleProject(t)
	for _, v := range []int16{2300, -2100} {
		path := filepath.Join(t.TempDir(), "reading.wav")
		requireOK(t, os.WriteFile(path, pcm16WAV(16000, 1, slices.Repeat([]int16{v}, 1600)), 0600))
		if r := runRecordingCommand(t, voiceReferenceArgs(path, "listening")...); r.status != 0 {
			t.Fatal(string(r.body))
		}
	}
	s := openListenSession(t, newClipPlayback(t))
	r := s.call(t, "", "--project", root, "compare", "reader")
	var comparison voiceComparison
	requireOK(t, json.Unmarshal([]byte(r.Content[0].Text), &comparison))
	if len(comparison.Clips) != 2 || comparison.Clips[0].AudioURL == comparison.Clips[1].AudioURL {
		t.Fatal("missing distinct clips")
	}
	checkToolAudio(t, r, comparison.Clips[0].AudioURL, comparison.Clips[1].AudioURL)
	checkToolAudio(t, s.call(t, "", "compare", "--help"))
}

func Test_CUE_258_CommandParityFailuresAndContinuation(t *testing.T) {
	f := newReviewFixture(t, 24*reviewRate)
	s := openListenSession(t, f.offline)
	args := []string{"--project", f.root, "listen", f.take.Ref, "--stereo"}
	for _, query := range [][]string{args, {"listen", "unknown.wav"}, {"listen", "--batch", "-"}} {
		stdin := ""
		if query[1] == "--batch" {
			stdin = `[{"ref":"` + f.take.Ref + `","label":"intro","start_ms":0,"end_ms":100}]`
		}
		var out bytes.Buffer
		status := cue.RunWith(query, strings.NewReader(stdin), &out, io.Discard, playbackEnv(f.offline.cache), func() time.Time { return f.offline.now }, playbackOfflineTransport{})
		reply := s.call(t, stdin, query...)
		if reply.IsError != (status != 0) || reply.IsError != (query[1] == "unknown.wav") || !bytes.Equal(bytes.TrimSpace(out.Bytes()), bytes.TrimSpace([]byte(reply.Content[0].Text))) {
			t.Fatalf("command mismatch %v: %.220s", query, reply.Content[0].Text)
		}
	}
	page := s.call(t, "", "review", f.take.Ref)
	checkToolAudio(t, page)
	var view reviewPage
	requireOK(t, json.Unmarshal([]byte(page.Content[0].Text), &view))
	if len(view.NextArgs) == 0 || !slices.Contains(view.ListenArgs, "<path>") {
		t.Fatal("missing review continuations")
	}
	checkToolAudio(t, s.call(t, "", view.NextArgs...))
	played := s.call(t, "", view.ListenArgs...)
	checkToolAudio(t, played, editorialField[string](t, []byte(played.Content[0].Text), "audio_url"))
	assertPlaybackFileAbsent(t, "<path>")
}

func Test_CUE_259_PlaybackOnlyPreservesProjectAndReview(t *testing.T) {
	f := newReviewFixture(t, 3*reviewRate)
	s := openListenSession(t, f.offline)
	path := filepath.Join(t.TempDir(), "no.wav")
	before := snapshotTree(t, f.root)
	for _, args := range [][]string{{"answer", "title", "changed"}, {"review", f.take.Ref, "--heard", "0", "300", "--sha", f.take.Digest, "--note", "listen"}, {"listen", f.take.Ref, "--max-bytes", "4000"}, {"listen", f.take.Ref, "--out", path}, {"reel", "a.wav", "--out", path}, {"submit", "q", "--grant", "g"}} {
		r := s.call(t, "", append([]string{"--project", f.root}, args...)...)
		var failure struct{ Error struct{ Code, Hint string } }
		requireOK(t, json.Unmarshal([]byte(r.Content[0].Text), &failure))
		if !r.IsError || failure.Error.Code != "MCP_PLAYBACK_ONLY" || !strings.Contains(failure.Error.Hint, "cue "+args[0]) {
			t.Errorf("wrong refusal for %q: %s", args, r.Content[0].Text)
		}
	}
	assertTree(t, f.root, before)
	assertPlaybackFileAbsent(t, path)
	status := f.run(t, "status", "01")
	history := f.run(t, "history", f.take.Ref)
	if s.call(t, "", "review", f.take.Ref).IsError || s.call(t, "", "listen", f.take.Ref).IsError {
		t.Fatal("read-only commands failed")
	}
	assertEquivalentWorkflowResults(t, status, f.run(t, "status", "01"))
	assertEquivalentWorkflowResults(t, history, f.run(t, "history", f.take.Ref))
}
