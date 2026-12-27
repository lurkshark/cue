package entry

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type playbackCall struct {
	Args  []string `json:"args"`
	Stdin string   `json:"stdin,omitempty"`
}

type protocolOutput struct{ io.Writer }

func (protocolOutput) Close() error { return nil }

func serveMCP(in io.Reader, out io.Writer, handles audioHandles, transport http.RoundTripper) int {
	server := mcp.NewServer(&mcp.Implementation{Name: "cue", Version: "1"}, nil)
	tool := &mcp.Tool{Name: "listen", Description: "Run Cue listen, review, compare, reel or audition and return JSON followed by WAV audio. Omit --out, --max-bytes and --heard.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	// An args array is required. Go slices otherwise admit JSON null.
	tool.InputSchema = map[string]any{
		"type": "object", "required": []string{"args"}, "additionalProperties": false,
		"properties": map[string]any{
			"args":  map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Cue arguments without the executable name"},
			"stdin": map[string]string{"type": "string", "description": "Text for a command that reads from -"},
		},
	}
	mcp.AddTool(server, tool, func(_ context.Context, _ *mcp.CallToolRequest, input playbackCall) (*mcp.CallToolResult, any, error) {
		return handles.callPlayback(input, transport), nil, nil
	})
	stream := &mcp.IOTransport{Reader: io.NopCloser(in), Writer: protocolOutput{out}}
	if err := server.Run(context.Background(), stream); err != nil {
		return 1
	}
	return 0
}

func (h audioHandles) callPlayback(input playbackCall, transport http.RoundTripper) *mcp.CallToolResult {
	// Collect just the WAVs published by this invocation, in playback order.
	// Never open paths derived from arbitrary JSON fields in a project.
	var attachments []mcp.Content
	h.attach = func(wav []byte) {
		attachments = append(attachments, &mcp.AudioContent{MIMEType: "audio/wav", Data: wav})
	}
	args, problem := playbackArgs(input.Args)
	var result any
	if problem == nil {
		result, problem = dispatch(args, strings.NewReader(input.Stdin), h, transport)
	}
	var text bytes.Buffer
	status := writeResult(&text, result, problem)
	reply := &mcp.CallToolResult{IsError: status != 0, Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimSuffix(text.String(), "\n")}}}
	if !reply.IsError {
		reply.Content = append(reply.Content, attachments...)
	}
	return reply
}

func playbackArgs(args []string) ([]string, *commandError) {
	first := 0
	if len(args) >= 2 && args[0] == "--project" {
		first = 2
	}
	command := ""
	if first < len(args) {
		command = args[first]
	}
	denied := func() ([]string, *commandError) {
		return nil, &commandError{Code: "MCP_PLAYBACK_ONLY", Message: "The listen tool accepts playback only.", Hint: "Run cue " + command + " directly in the command line with the requested arguments."}
	}
	switch command {
	case "listen", "review", "compare", "reel", "audition":
	default:
		return denied()
	}
	clean := append([]string(nil), args[:first+1]...)
	for i := first + 1; i < len(args); i++ {
		switch args[i] {
		case "--out":
			if i+1 == len(args) || args[i+1] != "<path>" {
				return denied()
			}
			i++
		case "--max-bytes", "--heard":
			return denied()
		default:
			clean = append(clean, args[i])
		}
	}
	return clean, nil
}
