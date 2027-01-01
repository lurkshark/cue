package evals_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	mcpProcessFlag = "--cue-mcp-process"
	mcpProtocol    = "2025-06-18"
	mcpAudioLimit  = 10_000_000
)

type mcpParams map[string]any

type mcpMessage struct {
	JSONRPC string
	ID      int
	Method  string
	Result  json.RawMessage
	Error   json.RawMessage
}

type mcpSession struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	send   *json.Encoder
	output *bufio.Scanner
	stderr bytes.Buffer
	nextID int
	waited bool
}

func mcpEnvironment(name string) string {
	switch name {
	case "XDG_CACHE_HOME", "TMPDIR":
		return os.Getenv(name)
	default:
		return ""
	}
}

func runMCPProcess() int {
	limit, err := strconv.ParseInt(os.Args[2], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		fmt.Fprintln(os.Stderr, "unexpected provider request:", req.URL.Redacted())
		return nil, errors.New("offline MCP eval")
	})
	if limit > 0 {
		return cue.RunWithMCPAudioLimit([]string{"mcp"}, os.Stdin, os.Stdout, os.Stderr, mcpEnvironment,
			func() time.Time { return previewTime }, transport, limit)
	}
	return cue.RunWith([]string{"mcp"}, os.Stdin, os.Stdout, os.Stderr, mcpEnvironment,
		func() time.Time { return previewTime }, transport)
}

func startMCP(t *testing.T, cwd string, limit int64) *mcpSession {
	t.Helper()
	exe, err := os.Executable()
	requireOK(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	t.Cleanup(cancel)
	s := &mcpSession{cmd: exec.CommandContext(ctx, exe, mcpProcessFlag, strconv.FormatInt(limit, 10))}
	s.cmd.Dir = cwd
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if name != "OPENROUTER_API_KEY" && name != "FAL_KEY" {
			s.cmd.Env = append(s.cmd.Env, item)
		}
	}
	s.input, err = s.cmd.StdinPipe()
	requireOK(t, err)
	s.send = json.NewEncoder(s.input)
	stdout, err := s.cmd.StdoutPipe()
	requireOK(t, err)
	s.output = bufio.NewScanner(stdout)
	s.output.Buffer(make([]byte, 64*1024), 24*1024*1024)
	s.cmd.Stderr = &s.stderr
	requireOK(t, s.cmd.Start())
	t.Cleanup(func() {
		if !s.waited {
			cancel()
			_ = s.cmd.Wait()
		}
	})
	return s
}

func (s *mcpSession) read() (mcpMessage, error) {
	var message mcpMessage
	if !s.output.Scan() {
		if err := s.output.Err(); err != nil {
			return message, err
		}
		return message, io.EOF
	}
	line := s.output.Bytes()
	err := json.Unmarshal(line, &message)
	if err != nil || message.JSONRPC != "2.0" || (message.ID == 0 && message.Method == "") {
		return message, fmt.Errorf("stdout is not an MCP message: %q", line[:min(len(line), 500)])
	}
	return message, nil
}

func (s *mcpSession) request(method string, params mcpParams) (mcpMessage, error) {
	s.nextID++
	request := mcpParams{"jsonrpc": "2.0", "id": s.nextID, "method": method}
	if params != nil {
		request["params"] = params
	}
	if err := s.send.Encode(request); err != nil {
		return mcpMessage{}, err
	}
	for {
		message, err := s.read()
		if err != nil {
			return message, err
		}
		if message.ID == 0 && message.Method != "" {
			continue
		}
		if message.ID != s.nextID || (len(message.Result) == 0) == (len(message.Error) == 0) {
			return message, fmt.Errorf("invalid MCP response to %s with ID %d: %+v", method, s.nextID, message)
		}
		return message, nil
	}
}

func (s *mcpSession) initialize() error {
	params := mcpParams{"protocolVersion": mcpProtocol, "clientInfo": mcpParams{"name": "cue-evals", "version": "1"}, "capabilities": mcpParams{}}
	message, err := s.request("initialize", params)
	if err != nil {
		return err
	}
	var initialized struct {
		ProtocolVersion string
		ServerInfo      struct{ Name, Version string }
		Capabilities    struct{ Tools *struct{} }
	}
	if err := json.Unmarshal(message.Result, &initialized); err != nil || initialized.ProtocolVersion != mcpProtocol || initialized.ServerInfo.Name == "" || initialized.ServerInfo.Version == "" || initialized.Capabilities.Tools == nil {
		return fmt.Errorf("invalid MCP initialization result %s (error %s)", message.Result, message.Error)
	}
	return s.send.Encode(mcpParams{"jsonrpc": "2.0", "method": "notifications/initialized"})
}

func openMCP(t *testing.T, cwd string, limit int64) *mcpSession {
	t.Helper()
	s := startMCP(t, cwd, limit)
	if err := s.initialize(); err != nil {
		t.Fatalf("MCP initialization failed: %v", err)
	}
	return s
}

func (s *mcpSession) close(t *testing.T) {
	t.Helper()
	requireOK(t, s.input.Close())
	for {
		message, err := s.read()
		if err == io.EOF {
			break
		}
		requireOK(t, err)
		if message.ID != 0 {
			t.Fatalf("unexpected MCP response after input closed: %+v", message)
		}
	}
	s.waited = true
	if err := s.cmd.Wait(); err != nil || strings.Contains(s.stderr.String(), "unexpected provider request") {
		t.Fatalf("MCP process did not exit cleanly after input closed: %v, stderr %q", err, &s.stderr)
	}
}

func probeMCP(t *testing.T, cwd string) bool {
	t.Helper()
	s := startMCP(t, cwd, 0)
	if s.initialize() != nil {
		return false
	}
	s.close(t)
	return true
}

type mcpContent struct {
	Type, Text, MIMEType, Data string
}

type mcpToolResult struct {
	Content []mcpContent
	IsError bool
}

func (s *mcpSession) invoke(t *testing.T, tool string, args mcpParams) mcpMessage {
	t.Helper()
	message, err := s.request("tools/call", mcpParams{"name": tool, "arguments": args})
	requireOK(t, err)
	return message
}

func (s *mcpSession) call(t *testing.T, tool string, args mcpParams, wantError bool) mcpToolResult {
	t.Helper()
	message := s.invoke(t, tool, args)
	if len(message.Error) != 0 {
		t.Fatalf("%s returned a protocol error instead of a tool result: %s", tool, message.Error)
	}
	var result mcpToolResult
	requireOK(t, json.Unmarshal(message.Result, &result))
	if result.IsError != wantError || len(result.Content) == 0 || result.Content[0].Type != "text" {
		t.Fatalf("%s result must start with command text and have isError=%v, got %.*s", tool, wantError, 1000, message.Result)
	}
	return result
}

func mcpCLI(t *testing.T, args ...string) (commandResult, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(""), &stdout, &stderr, mcpEnvironment,
		func() time.Time { return previewTime }, offlineTransport(func(req *http.Request) (*http.Response, error) {
			t.Errorf("CLI comparison contacted a provider at %s", req.URL.Redacted())
			return nil, errors.New("offline MCP comparison")
		}))
	return decodeCommand(t, status, stdout.Bytes(), stderr.Bytes()), stdout.String()
}

func assertMCPText(t *testing.T, got mcpToolResult, want string) {
	t.Helper()
	if len(got.Content) != 1 {
		t.Fatalf("expected only CLI text, got %d content items", len(got.Content))
	}
	if got.Content[0].Text != want {
		t.Fatalf("expected exact CLI text %q, got %q", want, got.Content[0].Text)
	}
}

func Test_CUE_661_MCPStdioAndSchemas(t *testing.T) {
	outside := t.TempDir()
	t.Chdir(outside)
	s := openMCP(t, outside, 0)
	message, err := s.request("tools/list", nil)
	requireOK(t, err)
	var listed struct {
		Tools []struct {
			Name        string
			InputSchema struct {
				Type       string
				Required   []string
				Properties map[string]struct{ Type string }
			}
		}
	}
	if len(message.Error) != 0 {
		t.Fatalf("tools/list returned %s", message.Error)
	}
	requireOK(t, json.Unmarshal(message.Result, &listed))
	want := map[string]struct {
		required string
		fields   map[string]string
	}{
		"eval":   {"expr", map[string]string{"expr": "string", "project": "string", "args": "object", "files": "object"}},
		"run":    {"script", map[string]string{"script": "string", "project": "string", "args": "object", "files": "object"}},
		"listen": {"ref", map[string]string{"ref": "string", "project": "string", "start": "integer", "end": "integer", "page": "integer", "stereo": "boolean", "scene": "string", "stem": "string"}},
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		contract, known := want[tool.Name]
		if !known {
			continue
		}
		schema := tool.InputSchema
		if schema.Type != "object" || !slices.Equal(schema.Required, []string{contract.required}) || len(schema.Properties) != len(contract.fields) {
			t.Errorf("%s has unexpected input schema %+v", tool.Name, schema)
		}
		for field, fieldType := range contract.fields {
			if schema.Properties[field].Type != fieldType {
				t.Errorf("%s.%s should declare type %s, got %+v", tool.Name, field, fieldType, schema.Properties[field])
			}
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"eval", "listen", "run"}) {
		t.Errorf("expected exactly eval, listen and run, got %v", names)
	}
	for _, expr := range []string{"6 * 7", `{"message": "second request"}`} {
		_, cli := mcpCLI(t, "eval", expr)
		assertMCPText(t, s.call(t, "eval", mcpParams{"expr": expr}, false), cli)
	}
	s.close(t)

	help := successJSON[struct{ Usage []string }](t, runCommand(t, "help"))
	var commands []string
	for _, line := range help.Usage {
		if fields := usageCommand.FindStringSubmatch(line); len(fields) > 0 && fields[1] != "--version" {
			commands = append(commands, fields[1])
		}
	}
	if len(commands) != 17 || !slices.Contains(commands, "mcp") {
		t.Errorf("expected 17 commands including mcp alongside --version, got %v", commands)
	}
}

func mcpAudioEntries(t *testing.T, result commandResult) []listeningAudio {
	t.Helper()
	preview := decodePreview(t, result)
	entries := make([]listeningAudio, len(preview.Audio))
	for i, raw := range preview.Audio {
		requireOK(t, json.Unmarshal(raw, &entries[i]))
	}
	return entries
}

func assertMCPAudio(t *testing.T, got mcpToolResult, text string, actual, expected []listeningAudio, attached int, limit int64) {
	t.Helper()
	if len(got.Content) < 1+attached || len(actual) != len(expected) {
		t.Fatalf("expected CLI text, %d WAV attachments and %d audio IDs, got %d content items and %d audio entries", attached, len(expected), len(got.Content), len(actual))
	}
	seen := make(map[string]bool)
	var total int64
	for i, want := range expected {
		entry := actual[i]
		if want.ID == "" || entry.ID == "" || seen[entry.ID] {
			t.Fatalf("audio entry %d must keep its own ID, got %q", i, entry.ID)
		}
		seen[entry.ID] = true
		// The same command issues a fresh handle on every invocation.
		text = strings.ReplaceAll(text, want.ID, entry.ID)
		if i >= attached {
			continue
		}
		item := got.Content[i+1]
		if item.Type != "audio" || item.MIMEType != "audio/wav" {
			t.Fatalf("audio item %d has type %q and MIME type %q", i, item.Type, item.MIMEType)
		}
		data, err := base64.StdEncoding.DecodeString(item.Data)
		requireOK(t, err)
		expectedWAV, err := os.ReadFile(playbackPath(t, want))
		requireOK(t, err)
		if !bytes.Equal(data, expectedWAV) {
			t.Errorf("audio item %d (%q) differs from its CLI WAV: got %d bytes, want %d", i, want.Label, len(data), len(expectedWAV))
		}
		total += int64(len(data))
	}
	if got.Content[0].Text != text {
		t.Errorf("expected exact CLI text with the current audio IDs, got %s, want %s", got.Content[0].Text, text)
	}
	if total > limit {
		t.Errorf("attached %d WAV bytes above the %d-byte result limit", total, limit)
	}
	notices := got.Content[1+attached:]
	if attached == len(expected) && len(notices) > 0 {
		t.Fatalf("expected only CLI text and %d WAV attachments, got %d extra items", attached, len(notices))
	}
	var omitted strings.Builder
	for _, item := range notices {
		if item.Type != "text" {
			t.Fatalf("omission notice must be text, got %q", item.Type)
		}
		omitted.WriteString(item.Text)
		omitted.WriteByte('\n')
	}
	if attached < len(expected) {
		message := strings.ToLower(omitted.String())
		if !strings.Contains(message, "omit") && !strings.Contains(message, "limit") && !strings.Contains(message, "skip") && !strings.Contains(message, "not attach") {
			t.Errorf("expected a notice that audio was omitted, got %q", omitted.String())
		}
		for _, entry := range actual[attached:] {
			if !strings.Contains(omitted.String(), entry.ID) {
				t.Errorf("omission notice %q must identify audio %q", omitted.String(), entry.ID)
			}
		}
	}
}

func Test_CUE_662_MCPAttachesOnlyCurrentWAVsInOrder(t *testing.T) {
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	other := t.TempDir()
	initProject(t, other)
	t.Chdir(root)

	decoy, _ := recordingWAV(t, root, "decoy.wav", 1, 4800, 2300)
	prior := listenAt(t, root, previewTime, decoy).Audio
	_, saved := preview(t, root, previewTime, `project.add_source("address", `+strconv.Quote(prior.playbackURL())+`)`)
	receiptOf(t, applyAt(t, root, previewTime, onlyChange(t, saved).ID, "Store a file address as story text"))
	decoyValue := `{"audio": [{"id": ` + strconv.Quote(prior.ID) + `, "url": project.source("address").text}]}`
	decoyResult, decoyText := mcpCLI(t, "eval", decoyValue)
	if !containsExactValue(decoyResult.body, prior.playbackURL()) || prior.ID == "" {
		t.Fatalf("decoy address did not survive as project text: %s", decoyResult.body)
	}

	// Sixty seconds uses the full public run audio allowance. The stereo source
	// bytes exceed the MCP limit, while the CLI's compact WAVs fit within it.
	files := make(map[string]string)
	var flags []string
	var sourceBytes int
	for i, name := range []string{"first", "second", "third"} {
		path, pcm := recordingWAV(t, root, name+".wav", 2, 20*48000, (i+1)*1800)
		files[name] = filepath.Base(path)
		flags = append(flags, "--file", name+"="+files[name])
		sourceBytes += len(pcm)
	}
	if sourceBytes <= mcpAudioLimit {
		t.Fatalf("fixture must exceed the attachment limit in source bytes, got %d", sourceBytes)
	}
	code := `listen(files["third"].audio, label="Third file first")
report(` + decoyValue + `)
listen(files["first"].audio, label="First file second")
listen(files["second"].audio, label="Second file third")`
	run, runText := mcpCLI(t, append([]string{"run", "-e", code}, flags...)...)
	runAudio := mcpAudioEntries(t, run)
	if len(runAudio) != len(files) {
		t.Fatalf("CLI fixture returned %d audio entries for %d requested clips", len(runAudio), len(files))
	}
	const start, end, page = 100, 4300, 2
	listen, listenText := mcpCLI(t, "--project", other, "listen", files["first"], "--start", strconv.Itoa(start), "--end", strconv.Itoa(end), "--page", strconv.Itoa(page), "--stereo")
	listenAudio := decodeListeningPage(t, listen).Audio
	assertWAVShape(t, playbackWAV(t, listenAudio), 48000, 2, 48*(end-start-1500))

	s := openMCP(t, root, 0)
	assertMCPText(t, s.call(t, "eval", mcpParams{"expr": decoyValue}, false), decoyText)
	got := s.call(t, "run", mcpParams{"script": code, "files": files}, false)
	var result commandResult
	result.body = []byte(got.Content[0].Text)
	assertMCPAudio(t, got, runText, mcpAudioEntries(t, result), runAudio, len(runAudio), mcpAudioLimit)
	got = s.call(t, "listen", mcpParams{"ref": files["first"], "start": start, "end": end, "page": page, "stereo": true, "project": other}, false)
	result.body = []byte(got.Content[0].Text)
	assertMCPAudio(t, got, listenText, []listeningAudio{decodeListeningPage(t, result).Audio}, []listeningAudio{listenAudio}, 1, mcpAudioLimit)
	assertMCPText(t, s.call(t, "eval", mcpParams{"expr": decoyValue}, false), decoyText)
	s.close(t)
}

func Test_CUE_662_MCPNamesWAVsOmittedByTheResultBudget(t *testing.T) {
	listeningCache(t)
	root := t.TempDir()
	initProject(t, root)
	t.Chdir(root)
	const code = `listen(audio.silence(10), label="Opening")
listen(audio.silence(20), label="Beat")
listen(audio.silence(30), label="Pause")
listen(audio.silence(40), label="End")`
	cli, text := mcpCLI(t, "run", "-e", code)
	expected := mcpAudioEntries(t, cli)
	if len(expected) != 4 {
		t.Fatalf("budget fixture needs four ordered audio entries, got %d", len(expected))
	}
	const attached = 2
	var limit int64
	for _, entry := range expected[:attached] {
		facts, err := os.Stat(playbackPath(t, entry))
		requireOK(t, err)
		limit += facts.Size()
	}
	s := openMCP(t, root, limit)
	for range 2 {
		// Both calls must fit the first two exact WAVs in their own budget.
		got := s.call(t, "run", mcpParams{"script": code}, false)
		result := decodeCommand(t, 0, []byte(got.Content[0].Text), nil)
		assertMCPAudio(t, got, text, mcpAudioEntries(t, result), expected, attached, limit)
	}
	s.close(t)
}

func Test_CUE_663_MCPPersistsPreviewWithoutCommittingOrExposingEffects(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	defaultRoot := t.TempDir()
	defaultID := initProject(t, defaultRoot)
	originalTitle := evalAt[string](t, root, previewTime, "project.title")
	listeningCache(t)
	wav, _ := recordingWAV(t, root, "review.wav", 1, 4800, 1900)
	listened := listenAt(t, root, previewTime, wav).Audio
	const title = "Draft from an MCP client"
	const code = `project.brief.update(title=args["title"])
report(project.title)`
	cliRun, _ := mcpCLI(t, "--project", defaultRoot, "run", "-e", code, "--arg", "title="+title)
	cliPreview := decodePreview(t, cliRun)
	baselineChange := onlyChange(t, cliPreview)
	if len(cliPreview.Reports) != 1 {
		t.Fatalf("CLI fixture did not report its edited title: %s", cliRun.body)
	}
	assertEqualJSON(t, cliPreview.Reports[0], []byte(strconv.Quote(title)))
	_, budgetBefore := mcpCLI(t, "--project", root, "budget")
	s := openMCP(t, defaultRoot, 0)
	got := s.call(t, "run", mcpParams{"script": code, "args": map[string]string{"title": title}, "project": root}, false)
	if len(got.Content) != 1 {
		t.Fatalf("a run with no listening should only return text, got %d items", len(got.Content))
	}
	result := decodeCommand(t, 0, []byte(got.Content[0].Text), nil)
	output := decodePreview(t, result)
	id := onlyChange(t, output).ID
	if result.projectIdentity != initial || len(output.Reports) != 1 || len(output.Audio) != 0 {
		t.Fatalf("run did not report its preview from the original revision: %s", result.body)
	}
	assertEqualJSON(t, output.Reports[0], []byte(strconv.Quote(title)))
	if saved := evalAt[savedChange](t, root, previewTime, changeExpr(id)); saved.ID != id || saved.State != "pending" {
		t.Errorf("CLI could not find the pending MCP change %q: %+v", id, saved)
	}

	for _, effect := range []struct {
		name string
		args mcpParams
	}{
		{"apply", mcpParams{"change": id, "reason": "Attempt to commit over MCP"}},
		{"attest", mcpParams{"kind": "heard", "id": listened.ID, "note": "Attempt to record hearing over MCP"}},
		{"budget", mcpParams{"limit": 17}},
		{"grant", mcpParams{"order": "order_missing", "reserve": 1, "reason": "Attempt to approve spending over MCP"}},
		{"submit", mcpParams{"order": "order_missing"}},
		{"sync", mcpParams{}},
	} {
		effect.args["project"] = root
		message := s.invoke(t, effect.name, effect.args)
		if len(message.Error) == 0 {
			var result mcpToolResult
			requireOK(t, json.Unmarshal(message.Result, &result))
			if !result.IsError {
				t.Errorf("MCP accepted an unavailable %s call: %s", effect.name, message.Result)
			}
		}
	}
	s.close(t)
	evalTitle(t, defaultRoot, previewTime, originalTitle, defaultID)
	if changes := evalAt[[]savedChange](t, defaultRoot, previewTime, "project.changes"); len(changes) != 1 || changes[0].ID != baselineChange.ID {
		t.Errorf("overridden run changed the default project's saved previews: %+v", changes)
	}
	evalTitle(t, root, previewTime, originalTitle, initial)
	if _, budgetAfter := mcpCLI(t, "--project", root, "budget"); budgetAfter != budgetBefore {
		t.Errorf("MCP changed the spending budget: before %s, after %s", budgetBefore, budgetAfter)
	}
	if reports := evalAt[[]json.RawMessage](t, root, previewTime, "project.reports"); len(reports) != 0 {
		t.Errorf("MCP recorded reported hearing: %s", reports)
	}
	receipt, _ := receiptOf(t, applyAt(t, root, previewTime, id, "Approve the MCP preview from the CLI"))
	if receipt.PriorRevision != initial.Revision || receipt.Revision == initial.Revision {
		t.Errorf("cli apply should commit the MCP preview on the original revision, got %+v", receipt)
	}
	evalTitle(t, root, previewTime, title, projectIdentity{Project: initial.Project, Revision: receipt.Revision})
}

func Test_CUE_664_MCPProjectSelectionDiagnosticsAndRecovery(t *testing.T) {
	listeningCache(t)
	defaultRoot, overrideRoot := t.TempDir(), t.TempDir()
	initProject(t, defaultRoot)
	initProject(t, overrideRoot)
	for root, title := range map[string]string{defaultRoot: "Default project", overrideRoot: "Override project"} {
		pending := previewTitle(t, root, previewTime, title)
		receiptOf(t, applyAt(t, root, previewTime, pending.ID, "Set the fixture's title"))
	}
	t.Chdir(defaultRoot)
	path := writeScriptInput(t, defaultRoot, "named.txt", []byte("Text resolved from the server directory.\n"))
	const expr = `[project.title, files["input"].text, args["name"]]`
	defaultCLI, defaultText := mcpCLI(t, "eval", expr, "--file", "input="+filepath.Base(path), "--arg", "name=reader")
	overrideCLI, overrideText := mcpCLI(t, "--project", overrideRoot, "eval", expr, "--file", "input="+filepath.Base(path), "--arg", "name=reader")
	if a, b := evalValue[[]string](t, defaultCLI), evalValue[[]string](t, overrideCLI); slices.Equal(a, b) {
		t.Fatalf("project selection fixture must return different project data, got %v and %v", a, b)
	}
	baseArgs := mcpParams{"expr": expr, "files": map[string]string{"input": filepath.Base(path)}, "args": map[string]string{"name": "reader"}}
	overrideArgs := mcpParams{"expr": expr, "files": baseArgs["files"], "args": baseArgs["args"], "project": overrideRoot}

	missingRoot := filepath.Join(defaultRoot, "no-project-here")
	requireOK(t, os.Mkdir(missingRoot, 0o700))
	wav, _ := recordingWAV(t, defaultRoot, "range.wav", 1, 4800, 2100)
	const badRun = `project.brief.update(title="Never save a failing run")
fail("Stop this preview after staging an edit")`
	failures := []struct {
		tool string
		args mcpParams
		argv []string
		code string
	}{
		{"eval", mcpParams{"expr": "project.title", "project": missingRoot}, []string{"--project", missingRoot, "eval", "project.title"}, "NO_PROJECT"},
		{"run", mcpParams{"script": badRun, "project": overrideRoot}, []string{"--project", overrideRoot, "run", "-e", badRun}, ""},
		{"listen", mcpParams{"ref": filepath.Base(wav), "start": 200, "end": 300, "project": overrideRoot}, []string{"--project", overrideRoot, "listen", filepath.Base(wav), "--start", "200", "--end", "300"}, "PLAYBACK_RANGE"},
		{"listen", mcpParams{"ref": "render:missing", "scene": "01", "stem": "dialogue"}, []string{"listen", "render:missing", "--scene", "01", "--stem", "dialogue"}, "USAGE"},
	}
	for _, fixture := range failures {
		result, _ := mcpCLI(t, fixture.argv...)
		scriptFailure(t, result, fixture.code)
	}
	changesExpr := "project.changes"
	_, before := mcpCLI(t, "--project", overrideRoot, "eval", changesExpr)

	s := openMCP(t, defaultRoot, 0)
	assertMCPText(t, s.call(t, "eval", baseArgs, false), defaultText)
	assertMCPText(t, s.call(t, "eval", overrideArgs, false), overrideText)
	for _, fixture := range failures {
		_, cli := mcpCLI(t, fixture.argv...)
		assertMCPText(t, s.call(t, fixture.tool, fixture.args, true), cli)
		assertMCPText(t, s.call(t, "eval", baseArgs, false), defaultText)
	}
	assertMCPText(t, s.call(t, "eval", mcpParams{"expr": changesExpr, "project": overrideRoot}, false), before)
	s.close(t)
}
