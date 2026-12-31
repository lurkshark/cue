package command

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

func Run(args []string, _ io.Reader, out, _ io.Writer, _ func(string) string, _ func() time.Time, _ http.RoundTripper) int {
	result, problem := dispatch(args)
	status := 0
	if problem != nil {
		result = struct {
			Error *diagnostic `json:"error"`
		}{problem}
		status = 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return 1
	}
	return status
}

func dispatch(args []string) (any, *diagnostic) {
	var root string
	if len(args) > 0 && args[0] == "--project" {
		if len(args) < 3 || args[1] == "" {
			return nil, usage("Use --project PATH before a command.")
		}
		root, args = args[1], args[2:]
	}
	if len(args) == 0 || len(args) == 1 && helpFlag(args[0]) {
		return help(), nil
	}
	if len(args) == 2 && helpFlag(args[1]) {
		if page, ok := findHelp(args[0]); ok {
			return page, nil
		}
	}
	switch args[0] {
	case "init":
		if len(args) != 2 || args[1] == "" || root != "" {
			return nil, usage("Use cue init PATH to create a project.")
		}
		return initProject(args[1])
	case "next":
		if len(args) != 1 {
			return nil, usage("Use cue [--project PATH] next.")
		}
		return next(root)
	case "help":
		switch len(args) {
		case 1:
			return help(), nil
		case 2:
			return topicHelp(args[1])
		default:
			return nil, usage("Use cue help [TOPIC].")
		}
	case "--version":
		if len(args) != 1 || root != "" {
			return nil, usage("Use cue --version.")
		}
		return executableVersion(), nil
	default:
		return nil, usage("Unknown command " + quote(args[0]) + ".")
	}
}

type projectResult struct {
	project.Identity
	NextArgs []string `json:"next_args"`
}

func initProject(path string) (any, *diagnostic) {
	id, err := project.Init(path)
	switch {
	case errors.Is(err, project.ErrExists):
		return nil, &diagnostic{"PROJECT_EXISTS", err.Error(), "Choose a new or empty directory."}
	case err != nil:
		return nil, &diagnostic{"PROJECT_INIT_FAILED", err.Error(), "Check the destination path and write permissions, then retry cue init PATH."}
	}
	return projectResult{id, []string{"--project", path, "next"}}, nil
}

func next(root string) (any, *diagnostic) {
	p, err := project.Resolve(root)
	switch {
	case errors.Is(err, project.ErrMissing):
		return nil, &diagnostic{"NO_PROJECT", "No Cue project marker was found.", "Try cue --project ./production next, replacing ./production with the project root."}
	case errors.Is(err, project.ErrFormat):
		return nil, formatDiagnostic(err)
	case err != nil:
		return nil, &diagnostic{"INVALID_PROJECT", err.Error(), "Check the marker and its permissions. Restore damaged metadata from a backup."}
	}
	defer p.Close()
	id, err := p.ReadIdentity()
	switch {
	case errors.Is(err, project.ErrFormat):
		return nil, formatDiagnostic(err)
	case project.IsCatalogBusy(err):
		return nil, &diagnostic{"CATALOG_BUSY", "Another operation is holding the project catalog.", "Retry the command once the catalog is available."}
	case err != nil:
		return nil, &diagnostic{"INVALID_CATALOG", err.Error(), "Check catalog permissions or restore the catalog from a backup."}
	}
	return struct {
		projectResult
		Stage string `json:"stage"`
		Task  string `json:"task"`
	}{projectResult{id, []string{"help", "next"}}, "story", "This project needs a story."}, nil
}

func formatDiagnostic(err error) *diagnostic {
	return &diagnostic{"PROJECT_FORMAT", err.Error(), "Open the project with a Cue version that supports its format."}
}
