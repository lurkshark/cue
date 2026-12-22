package entry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	initUsage   = "cue init PATH"
	nextUsage   = "cue [--project DIR] next"
	importUsage = "cue [--project DIR] import source PATH --id ID"
	showUsage   = "cue [--project DIR] show source:ID"
	statusUsage = "cue [--project DIR] status"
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
	if len(args) == 3 && args[0] == "import" && args[1] == "source" && isHelp(args[2]) {
		return help(args[:1])
	}

	if args[0] == "init" {
		if override != "" || len(args) != 2 || args[1] == "" {
			return nil, usageError()
		}
		return initProject(args[1])
	}
	if !validProjectArgs(args) {
		return nil, usageError()
	}
	p, err := project.Resolve(override)
	switch {
	case errors.Is(err, project.ErrMissing):
		return nil, &commandError{"NO_PROJECT", "No Cue project marker was found.", "Try cue --project ./production next, replacing ./production with the project root."}
	case err != nil:
		return nil, &commandError{"INVALID_PROJECT", err.Error(), "Check marker permissions and remove symbolic links from the metadata path. Restore damaged metadata from a backup."}
	}
	defer p.Close()
	return runProjectCommand(p, override, args)
}

type projectResult struct {
	project.Identity
	NextArgs []string `json:"next_args"`
}

func initProject(path string) (any, *commandError) {
	id, err := project.Init(path)
	switch {
	case errors.Is(err, project.ErrExists):
		return nil, &commandError{"PROJECT_EXISTS", err.Error(), "Choose a new or empty directory."}
	case err != nil:
		return nil, &commandError{"PROJECT_INIT_FAILED", err.Error(), "Check the destination path and write permissions, then retry cue init PATH."}
	}
	return projectResult{id, scopedArgs(path, "next")}, nil
}

func validProjectArgs(args []string) bool {
	switch args[0] {
	case "next", "status":
		return len(args) == 1
	case "import":
		return len(args) == 5 && args[1] == "source" && args[3] == "--id"
	case "show":
		return len(args) == 2
	default:
		return false
	}
}

func runProjectCommand(p *project.Project, override string, args []string) (any, *commandError) {
	var result any
	var err error
	switch args[0] {
	case "next":
		identity, sources, readErr := p.Sources()
		result, err = nextIntake(override, identity, sources), readErr
	case "status":
		identity, sources, readErr := p.Sources()
		result, err = struct {
			projectResult
			Sources []project.SourceSummary `json:"sources"`
		}{projectResult{identity, scopedArgs(override, "next")}, sources}, readErr
	case "import":
		identity, source, importErr := p.ImportSource(args[2], args[4])
		result, err = struct {
			projectResult
			project.SourceSummary
		}{projectResult{identity, scopedArgs(override, "next")}, source}, importErr
	case "show":
		identity, source, readErr := p.ShowSource(args[1])
		result, err = struct {
			projectResult
			project.Source
		}{projectResult{identity, scopedArgs(override, "next")}, source}, readErr
	}
	if err != nil {
		return nil, sourceError(err)
	}
	return result, nil
}

type intakeResult struct {
	projectResult
	Stage    string `json:"stage"`
	Question string `json:"question,omitempty"`
	Task     string `json:"task"`
}

func nextIntake(override string, identity project.Identity, sources []project.SourceSummary) intakeResult {
	if len(sources) == 0 {
		return intakeResult{
			projectResult: projectResult{identity, scopedArgs(override, "import", "source", "<path>", "--id", "<id>")},
			Stage:         "source",
			Task:          "Import a story to begin intake. Replace <path> with the story file path and <id> with a source ID.",
		}
	}
	ref := sources[0].Ref
	return intakeResult{
		projectResult: projectResult{identity, scopedArgs(override, "show", ref)},
		Stage:         "brief",
		Question:      fmt.Sprintf("What working title should the audio adaptation of %s have?", ref),
		Task:          "Share a working title in the producer conversation and describe what the adaptation should preserve or change before choosing a model.",
	}
}

func scopedArgs(override string, args ...string) []string {
	if override == "" {
		return args
	}
	return append([]string{"--project", override}, args...)
}

func sourceError(err error) *commandError {
	message := err.Error()
	switch {
	case errors.Is(err, project.ErrSourceID):
		return &commandError{"INVALID_SOURCE_ID", message, "Use an ID starting with an ASCII letter or digit, followed by letters, digits, underscores or hyphens. Use source:ID with cue show."}
	case errors.Is(err, project.ErrSourceConflict):
		return &commandError{"SOURCE_ID_CONFLICT", message, "Choose another ID for the changed file or retry this ID with the original bytes."}
	case errors.Is(err, project.ErrSourceMissing):
		return &commandError{"SOURCE_NOT_FOUND", message, "Run cue status to find an imported source reference."}
	case errors.Is(err, project.ErrSourceFileAbsent):
		return &commandError{"SOURCE_FILE_NOT_FOUND", message, "Check the file path from your working directory or supply an absolute path."}
	case errors.Is(err, project.ErrSourceFile):
		return &commandError{"SOURCE_READ_FAILED", message, "Choose a readable, regular source file and retry the import."}
	case errors.Is(err, project.ErrSourceEncoding):
		return &commandError{"INVALID_SOURCE_UTF8", message, "Resave the source file in UTF-8 and retry the import."}
	case errors.Is(err, project.ErrSourceEmpty):
		return &commandError{"EMPTY_SOURCE", message, "Supply a file with nonempty story text."}
	default:
		return &commandError{"SOURCE_CATALOG_FAILED", message, "Check access to the project metadata and retry. If the catalog is damaged, restore it from a backup."}
	}
}

func isHelp(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func help(args []string) (any, *commandError) {
	if len(args) > 0 && args[0] == "help" {
		args = args[1:]
	}
	usage := []string{initUsage, nextUsage, importUsage, showUsage, statusUsage}
	switch {
	case len(args) == 0:
	case len(args) == 1 && isHelp(args[0]):
	case len(args) == 1 && args[0] == "init":
		usage = []string{initUsage}
	case len(args) == 1 && args[0] == "next":
		usage = []string{nextUsage}
	case len(args) == 1 && args[0] == "import":
		usage = []string{importUsage}
	case len(args) == 1 && args[0] == "show":
		usage = []string{showUsage}
	case len(args) == 1 && args[0] == "status":
		usage = []string{statusUsage}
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
