package entry

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	initUsage = "cue init PATH"
	nextUsage = "cue [--project DIR] next"
)

type commandError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

func Run(args []string, _ io.Reader, out, _ io.Writer, _ func(string) string, _ func() time.Time, _ http.RoundTripper) int {
	result, err := dispatch(args)
	status := 0
	if err != nil {
		result = struct {
			Error *commandError `json:"error"`
		}{err}
		status = 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return 1
	}
	return status
}

func dispatch(args []string) (any, *commandError) {
	var override string
	if len(args) > 0 && args[0] == "--project" {
		if len(args) < 2 || args[1] == "" {
			return nil, usageError()
		}
		override, args = args[1], args[2:]
	}
	if len(args) == 0 || args[0] == "help" || isHelp(args[0]) {
		return help(args)
	}
	if len(args) == 2 && isHelp(args[1]) {
		return help(args[:1])
	}

	switch args[0] {
	case "init":
		if override != "" || len(args) != 2 || args[1] == "" {
			return nil, usageError()
		}
		path := args[1]
		id, err := project.Init(path)
		switch {
		case errors.Is(err, project.ErrExists):
			return nil, &commandError{"PROJECT_EXISTS", err.Error(), "Choose a new or empty directory."}
		case err != nil:
			return nil, &commandError{"PROJECT_INIT_FAILED", err.Error(), "Check the destination path and write permissions, then retry cue init PATH."}
		}
		return struct {
			project.Identity
			NextArgs []string `json:"next_args"`
		}{id, []string{"--project", path, "next"}}, nil
	case "next":
		if len(args) != 1 {
			return nil, usageError()
		}
		id, err := project.Resolve(override)
		switch {
		case errors.Is(err, project.ErrMissing):
			return nil, &commandError{"NO_PROJECT", "No Cue project marker was found.", "Try cue --project ./production next, replacing ./production with the project root."}
		case err != nil:
			return nil, &commandError{"INVALID_PROJECT", err.Error(), "Check marker permissions and remove symbolic links from the metadata path. Restore damaged metadata from a backup."}
		}
		return struct {
			project.Identity
			Stage string `json:"stage"`
			Task  string `json:"task"`
		}{id, "source", "Import a story to begin intake."}, nil
	default:
		return nil, usageError()
	}
}

func isHelp(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func help(args []string) (any, *commandError) {
	if len(args) > 0 && args[0] == "help" {
		args = args[1:]
	}
	usage := []string{initUsage, nextUsage}
	switch {
	case len(args) == 0:
	case len(args) == 1 && isHelp(args[0]):
	case len(args) == 1 && args[0] == "init":
		usage = []string{initUsage}
	case len(args) == 1 && args[0] == "next":
		usage = []string{nextUsage}
	default:
		return nil, usageError()
	}
	return struct {
		Usage []string `json:"usage"`
	}{Usage: usage}, nil
}

func usageError() *commandError {
	return &commandError{"USAGE", "Invalid Cue arguments.", "Run cue help for command usage."}
}
