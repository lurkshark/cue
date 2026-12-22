package entry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func inspectScript(override string, args []string, in io.Reader) (any, *commandError) {
	mode := args[0]
	if len(args) != 2 || args[1] == "" {
		return nil, &commandError{Code: "USAGE", Message: "Expected one argument for cue " + mode + ".", Hint: "Run cue help " + mode + " for usage."}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()

	input := args[1]
	var source []byte
	if mode == "run" {
		var err error
		source, err = readScript(input, in)
		if err != nil {
			return nil, &commandError{Code: "SCRIPT_READ_FAILED", Message: err.Error(), Subject: input,
				Hint: "Supply a readable caller-relative or absolute script file, or use - to read stdin."}
		}
	} else if len(input) > hosted.MaxSourceBytes {
		return nil, &commandError{Code: "USAGE", Message: "The expression exceeds 1 MiB.", Hint: "Use a smaller Starlark expression."}
	}

	view, err := p.Inspect()
	if err != nil {
		return nil, projectError(err)
	}
	defer view.Close()

	if mode == "eval" {
		value, err := hosted.Eval(view, input)
		if err != nil {
			return nil, scriptError(err)
		}
		return value, nil
	}

	filename := input
	if input == "-" {
		filename = "<stdin>"
	}
	reports, err := hosted.Run(view, filename, source)
	if err != nil {
		return nil, scriptError(err)
	}
	return struct {
		project.Identity
		Mode    string            `json:"mode"`
		Reports []json.RawMessage `json:"reports"`
	}{view.Identity, "preview", reports}, nil
}

func readScript(path string, in io.Reader) ([]byte, error) {
	if path != "-" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("expected a regular script file")
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		in = file
	}
	if in == nil {
		return []byte{}, nil
	}
	source, err := io.ReadAll(io.LimitReader(in, hosted.MaxSourceBytes+1))
	if err != nil {
		return nil, err
	}
	if len(source) > hosted.MaxSourceBytes {
		return nil, errors.New("the script exceeds 1 MiB")
	}
	return source, nil
}

func scriptError(err error) *commandError {
	diagnostic := &commandError{Code: "SCRIPT_FAILED", Message: err.Error(),
		Hint: "Correct the indicated Starlark operation and retry. Run cue api to see the available operations."}
	switch {
	case errors.Is(err, project.ErrSceneMissing):
		diagnostic = projectError(err)
		diagnostic.Hint = "Run cue status for scene references, then pass the bare ID to project.scene."
	case errors.Is(err, project.ErrVoiceMissing):
		diagnostic = projectError(err)
		diagnostic.Hint = "Run cue status for voice references, then pass the bare ID to project.voice."
	case errors.Is(err, project.ErrRecordingJob):
		diagnostic = projectError(err)
	}
	var failure *hosted.Error
	if errors.As(err, &failure) {
		if failure.Subject != nil {
			diagnostic.Subject = *failure.Subject
			diagnostic.includeSubject = true
		}
		diagnostic.Line = failure.Line
		diagnostic.Operation = failure.Operation
	}
	return diagnostic
}

func scriptAPI(args []string) (any, *commandError) {
	switch len(args) {
	case 0:
		return struct {
			Families []string `json:"families"`
		}{hosted.FamilyNames()}, nil
	case 1:
		topic := args[0]
		if symbols := hosted.Symbols(topic); topic != "" && len(symbols) > 0 {
			return struct {
				Topic   string          `json:"topic"`
				Symbols []hosted.Symbol `json:"symbols"`
			}{topic, symbols}, nil
		}
		return nil, &commandError{Code: "API_SYMBOL_NOT_FOUND", Subject: topic, includeSubject: true,
			Message: fmt.Sprintf("Unknown Starlark API topic %q.", topic),
			Hint:    "Try cue api " + closestAPITopic(topic) + " or list families with cue api."}
	default:
		return nil, &commandError{Code: "USAGE", Message: "Expected at most one API topic.", Hint: "Run cue help api for usage."}
	}
}

func closestAPITopic(topic string) string {
	names := hosted.FamilyNames()
	for _, symbol := range hosted.Symbols("") {
		names = append(names, symbol.Name)
	}
	best, distance := names[0], editDistance(topic, names[0])
	for _, name := range names[1:] {
		if candidate := editDistance(topic, name); candidate < distance {
			best, distance = name, candidate
		}
	}
	return best
}
