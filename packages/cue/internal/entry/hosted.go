package entry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func inspectScript(override string, args []string, in io.Reader, pages reportPages) (any, *commandError) {
	mode := args[0]
	if len(args) != 2 || args[1] == "" {
		return nil, &commandError{Code: "USAGE", Message: "Expected one argument for cue " + mode + ".", Hint: "Run cue help " + mode + " for usage."}
	}
	limits := hosted.EffectiveLimits(pages.getenv("CUE_HOST_LIMITS"))
	input := args[1]
	argumentBytes := len(override)
	if mode == "run" {
		argumentBytes += len(input)
	} else if len(input) > limits.ProgramBytes {
		return nil, scriptError(hosted.LimitError("program_bytes"))
	}
	if argumentBytes > limits.ArgumentBytes {
		return nil, scriptError(hosted.LimitError("argument_bytes"))
	}

	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()

	var source []byte
	if mode == "run" {
		var err error
		source, err = readScript(input, in, limits.ProgramBytes)
		if err != nil {
			var limit hosted.LimitError
			if errors.As(err, &limit) {
				return nil, scriptError(err)
			}
			return nil, &commandError{Code: "SCRIPT_READ_FAILED", Message: err.Error(), Subject: input,
				Hint: "Supply a readable caller-relative or absolute script file, or use - to read stdin."}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(limits.TimeMS)*time.Millisecond)
	defer cancel()
	deadline, _ := ctx.Deadline()

	view, err := p.Inspect(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || hosted.CheckDeadline(deadline) != nil {
			return nil, scriptError(hosted.TimeLimit)
		}
		return nil, projectError(err)
	}
	defer view.Close()

	if mode == "eval" {
		value, err := hosted.Eval(view, input, limits, deadline)
		if err != nil {
			return nil, scriptError(err)
		}
		return pages.receipt(p, view.Identity, mode, []hosted.Report{value}, limits, deadline)
	}

	filename := input
	if input == "-" {
		filename = "<stdin>"
	}
	reports, err := hosted.Run(view, filename, source, limits, deadline)
	if err != nil {
		return nil, scriptError(err)
	}
	return pages.receipt(p, view.Identity, mode, reports, limits, deadline)
}

func readScript(path string, in io.Reader, maxBytes int) ([]byte, error) {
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
	source, err := io.ReadAll(io.LimitReader(in, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(source) > maxBytes {
		return nil, hosted.LimitError("program_bytes")
	}
	return source, nil
}

func scriptError(err error) *commandError {
	diagnostic := &commandError{Code: "SCRIPT_FAILED", Message: err.Error(),
		Hint: "Correct the indicated Starlark operation and retry. Run cue api to see the available operations."}
	var limit hosted.LimitError
	switch {
	case errors.As(err, &limit):
		diagnostic = &commandError{Code: "LIMIT_EXCEEDED", Message: limit.Error(),
			Hint: "Narrow the query or split the script into smaller runs. See cue api limits."}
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

func scriptAPI(args []string, getenv func(string) string) (any, *commandError) {
	switch len(args) {
	case 0:
		return struct {
			Families []string `json:"families"`
		}{hosted.FamilyNames()}, nil
	case 1:
		topic := args[0]
		if topic == "limits" {
			return struct {
				Topic         string        `json:"topic"`
				Limits        hosted.Limits `json:"limits"`
				SnapshotBytes int           `json:"snapshot_bytes"`
				ResultNesting int           `json:"result_nesting"`
				Guidance      string        `json:"guidance"`
			}{topic, hosted.EffectiveLimits(getenv("CUE_HOST_LIMITS")), hosted.SnapshotBytes, hosted.ResultNesting,
				"Set CUE_HOST_LIMITS to a JSON object to lower individual limits with positive integers. Program bytes cover the explicit source. Argument bytes cover separate run or eval operands, including a script path and any project override. Result bytes cover the complete run, eval, or report page receipt. Time limits measure computation after the program is read."}, nil
		}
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
