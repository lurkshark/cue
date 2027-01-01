package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultMCPAudioLimit = 10_000_000

type mcpScriptOptions struct {
	Project *string           `json:"project,omitempty" jsonschema:"Cue project root. Defaults to discovery from the server directory."`
	Args    map[string]string `json:"args,omitempty" jsonschema:"Named string arguments available to the script."`
	Files   map[string]string `json:"files,omitempty" jsonschema:"Named input file paths relative to the server directory or absolute."`
}

type mcpEvalInput struct {
	Expr string `json:"expr" jsonschema:"A Starlark expression."`
	mcpScriptOptions
}

type mcpRunInput struct {
	Script string `json:"script" jsonschema:"Starlark script text to preview."`
	mcpScriptOptions
}

type mcpListenInput struct {
	Ref     string  `json:"ref" jsonschema:"A reference, audio ID or local WAV or MP3 path."`
	Project *string `json:"project,omitempty" jsonschema:"Cue project root. Defaults to discovery from the server directory."`
	Page    *int64  `json:"page,omitempty" jsonschema:"One-based playback page number."`
	Start   *int64  `json:"start,omitempty" jsonschema:"Inclusive start in milliseconds."`
	End     *int64  `json:"end,omitempty" jsonschema:"Exclusive end in milliseconds."`
	Stereo  bool    `json:"stereo,omitempty" jsonschema:"Request a stereo playback page."`
	Scene   *string `json:"scene,omitempty" jsonschema:"Chapter to listen to in a render."`
	Stem    *string `json:"stem,omitempty" jsonschema:"Stem to listen to in a render."`
}

type mcpCommands struct {
	getenv        func(string) string
	now           func() time.Time
	rateAvailable func(string, string) bool
	audioLimit    int64
}

func serveMCP(in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, rateAvailable func(string, string) bool, audioLimit int64) int {
	if audioLimit <= 0 {
		audioLimit = defaultMCPAudioLimit
	}
	commands := mcpCommands{getenv, now, rateAvailable, min(audioLimit, defaultMCPAudioLimit)}
	server := mcp.NewServer(&mcp.Implementation{Name: "cue", Version: executableVersion().Version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{},
	})
	addMCPTool(server, "eval", "Return the JSON value of one expression.",
		func(ctx context.Context, input mcpEvalInput) *mcp.CallToolResult {
			return commands.script(ctx, "eval", input.Expr, input.mcpScriptOptions)
		})
	addMCPTool(server, "run", "Preview a Starlark script and save any proposed changes for cue apply.",
		func(ctx context.Context, input mcpRunInput) *mcp.CallToolResult {
			return commands.script(ctx, "run", input.Script, input.mcpScriptOptions)
		})
	addMCPTool(server, "listen", "Return one WAV page with its audio ID, range and source.", commands.listen)

	transport := &mcp.IOTransport{Reader: io.NopCloser(in), Writer: mcpWriter{out}}
	if err := server.Run(context.Background(), transport); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

func addMCPTool[Input any](server *mcp.Server, name, description string, handler func(context.Context, Input) *mcp.CallToolResult) {
	schema, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	// Optional pointers and maps track omitted arguments. If supplied, each
	// property must have the type of its corresponding CLI operand.
	for _, property := range schema.Properties {
		if len(property.Types) == 2 && property.Types[0] == "null" {
			property.Type = property.Types[1]
			property.Types = nil
		}
	}
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description, InputSchema: schema},
		func(ctx context.Context, _ *mcp.CallToolRequest, input Input) (*mcp.CallToolResult, any, error) {
			return handler(ctx, input), nil, nil
		})
}

// The embedding caller owns the streams.
type mcpWriter struct{ io.Writer }

func (mcpWriter) Close() error { return nil }

func mcpProject(path *string) (string, *diagnostic) {
	if path == nil {
		return "", nil
	}
	if *path == "" {
		return "", usage(projectFlagUsage)
	}
	return *path, nil
}

func (c mcpCommands) script(ctx context.Context, command, source string, options mcpScriptOptions) *mcp.CallToolResult {
	output := mcpOutput{remaining: c.audioLimit}
	root, issue := mcpProject(options.Project)
	if issue != nil {
		return output.result(nil, issue)
	}
	args := []string{command}
	for _, option := range []struct {
		flag   string
		values map[string]string
	}{{"--arg", options.Args}, {"--file", options.Files}} {
		for _, name := range slices.Sorted(maps.Keys(option.values)) {
			if strings.Contains(name, "=") {
				return output.result(nil, usage("Supply a name and value as "+option.flag+" NAME=VALUE."))
			}
			args = append(args, option.flag, name+"="+option.values[name])
		}
	}
	// Pass expressions as operands, even if their text starts with a flag.
	if command == "eval" {
		args = append(args, "--", source)
	} else {
		args = append(args, "-e", source)
	}
	value, issue := executeScript(ctx, root, args, nil, c.getenv, c.now, c.rateAvailable, output.capture)
	return output.result(value, issue)
}

func (c mcpCommands) listen(ctx context.Context, input mcpListenInput) *mcp.CallToolResult {
	output := mcpOutput{remaining: c.audioLimit}
	root, issue := mcpProject(input.Project)
	if issue != nil {
		return output.result(nil, issue)
	}
	args := []string{input.Ref}
	for _, option := range []struct {
		flag  string
		value *int64
	}{{"--page", input.Page}, {"--start", input.Start}, {"--end", input.End}} {
		if option.value != nil {
			args = append(args, option.flag, strconv.FormatInt(*option.value, 10))
		}
	}
	if input.Stereo {
		args = append(args, "--stereo")
	}
	for _, option := range []struct {
		flag  string
		value *string
	}{{"--scene", input.Scene}, {"--stem", input.Stem}} {
		if option.value != nil {
			args = append(args, option.flag, *option.value)
		}
	}
	value, issue := listeningCommand(ctx, root, args, c.getenv, c.now(), output.capture)
	return output.result(value, issue)
}

type mcpOutput struct {
	remaining int64
	audio     []mcp.Content
	omitted   []string
}

func (o *mcpOutput) capture(id string, wav []byte) {
	size := int64(len(wav))
	if len(o.omitted) > 0 || size > o.remaining {
		o.omitted = append(o.omitted, id)
		return
	}
	o.remaining -= size
	o.audio = append(o.audio, &mcp.AudioContent{MIMEType: "audio/wav", Data: wav})
}

func (o *mcpOutput) result(value any, issue *diagnostic) *mcp.CallToolResult {
	var text bytes.Buffer
	status := writeCommandResult(&text, value, issue)
	result := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text.String()}},
		IsError: status != 0,
	}
	if !result.IsError {
		result.Content = append(result.Content, o.audio...)
		if len(o.omitted) > 0 {
			result.Content = append(result.Content, &mcp.TextContent{Text: "Audio omitted by the attachment limit: " + strings.Join(o.omitted, ", ")})
		}
	}
	return result
}
