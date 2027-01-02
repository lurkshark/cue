package command

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type diagnostic struct {
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	Hint      string   `json:"hint"`
	Line      int      `json:"line,omitempty"`
	Operation string   `json:"operation,omitempty"`
	Subject   string   `json:"subject,omitempty"`
	Limit     string   `json:"limit,omitempty"`
	Changed   []string `json:"changed,omitempty"`
}

const projectFlagUsage = "Use --project PATH before a command."

func Run(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) int {
	return RunWithRates(args, in, out, errOut, getenv, now, transport, nil)
}

func RunWithRates(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool) int {
	return runCommand(args, in, out, errOut, getenv, now, transport, rateAvailable, defaultMCPAudioLimit)
}

func RunWithMCPAudioLimit(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, audioByteLimit int64) int {
	return runCommand(args, in, out, errOut, getenv, now, transport, nil, audioByteLimit)
}

func runCommand(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool, audioByteLimit int64) int {
	if len(args) == 1 && args[0] == "mcp" {
		return serveMCP(in, out, errOut, getenv, now, rateAvailable, audioByteLimit)
	}
	var root string
	if len(args) > 0 && args[0] == "--project" {
		if len(args) < 3 || args[1] == "" {
			return writeCommandResult(out, nil, usage(projectFlagUsage))
		}
		root, args = args[1], args[2:]
	}
	var verb string
	if len(args) > 0 {
		verb = args[0]
	}
	if verb == "submit" || verb == "sync" {
		// On standard streams Go otherwise terminates the process on EPIPE.
		brokenPipe := make(chan os.Signal, 1)
		signal.Notify(brokenPipe, syscall.SIGPIPE)
		defer signal.Stop(brokenPipe)
	}
	ctx := context.Background()
	if verb == "submit" {
		var stop func()
		ctx, stop = submitInterrupts()
		defer stop()
	}
	result, problem := dispatch(ctx, root, args, in, errOut, getenv, now, transport, rateAvailable)
	status := writeCommandResult(out, result, problem)
	if ctx.Err() != nil {
		return 1
	}
	return status
}

func writeCommandResult(out io.Writer, result any, problem *diagnostic) int {
	status := 0
	if problem != nil {
		switch report := result.(type) {
		case project.RecordingVerification:
			result = struct {
				project.RecordingVerification
				Error *diagnostic `json:"error"`
			}{report, problem}
		case coldDeliveryCommandResult:
			result = report
		case deliveryCommandResult:
			report.Error = problem
			result = report
		case submitCommandResult:
			report.Error = problem
			result = report
		case storageFailureResult:
			result = report
		case syncCommandResult:
			report.Error = problem
			result = report
		default:
			result = struct {
				Error *diagnostic `json:"error"`
			}{problem}
		}
		status = 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return 1
	}
	return status
}

func dispatch(ctx context.Context, root string, args []string, in io.Reader, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool) (any, *diagnostic) {
	if len(args) == 0 || len(args) == 1 && helpFlag(args[0]) {
		return help(), nil
	}
	if len(args) == 2 && helpFlag(args[1]) {
		if isRecipeTopic(args[0]) {
			return recipeHelp(root, args[0], getenv)
		}
		if page, ok := findHelp(args[0]); ok {
			return page, nil
		}
	}
	switch args[0] {
	case "init":
		if root == "" && len(args) >= 2 && args[1] != "" {
			if len(args) == 2 {
				return initProject(args[1])
			}
			if len(args) == 4 && args[2] == "--from" && args[3] != "" {
				return copyProject(args[1], args[3])
			}
		}
		return nil, usage("Use " + initUsage + ".")
	case "storage":
		return storageCommand(root, args[1:], getenv, now)
	case "next":
		if len(args) > 2 || len(args) == 2 && (args[1] == "" || args[1][0] == '-') {
			return nil, usage("Use cue [--project PATH] next [REF].")
		}
		ref := ""
		if len(args) == 2 {
			ref = args[1]
		}
		return next(root, ref, now, rateAvailable)
	case "eval", "run":
		return executeScript(context.Background(), root, args, in, getenv, now, rateAvailable, nil)
	case "budget":
		return budgetCommand(root, args[1:])
	case "grant":
		return grantCommand(root, args[1:], now)
	case "submit":
		return submitCommand(ctx, root, args[1:], errOut, getenv, now, transport)
	case "sync":
		return syncCommand(root, args[1:], getenv, now, transport, rateAvailable)
	case "apply":
		return apply(root, args[1:], getenv, now)
	case "export":
		return exportCommand(root, args[1:])
	case "listen":
		return listeningCommand(context.Background(), root, args[1:], getenv, now(), nil)
	case "mcp":
		return nil, usage("Use cue mcp.")
	case "attest":
		return attestCommand(root, args[1:], getenv, now())
	case "check", "render":
		return deliveryCommand(root, args[0], args[1:], errOut, getenv("CUE_AUDIO_STATS") == "1")
	case "help":
		switch len(args) {
		case 1:
			return help(), nil
		default:
			return topicHelp(root, args[1:], getenv)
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
		return nil, problem("PROJECT_EXISTS", err.Error(), "Choose a new or empty directory.")
	case err != nil:
		return nil, problem("PROJECT_INIT_FAILED", err.Error(), "Check the destination path and write permissions, then retry cue init PATH.")
	}
	return projectResult{id, []string{"--project", path, "next"}}, nil
}

func resolveProject(root string) (*project.Project, *diagnostic) {
	p, err := project.Resolve(root)
	switch {
	case errors.Is(err, project.ErrMissing):
		return nil, problem("NO_PROJECT", "No Cue project marker was found.", "Try cue --project ./production next, replacing ./production with the project root.")
	case errors.Is(err, project.ErrFormat):
		return nil, formatDiagnostic(err)
	case err != nil:
		return nil, problem("INVALID_PROJECT", err.Error(), "Check the marker and its permissions. Restore damaged metadata from a backup.")
	}
	return p, nil
}

func catalogDiagnostic(err error) *diagnostic {
	switch {
	case errors.Is(err, project.ErrFormat):
		return formatDiagnostic(err)
	case project.IsCatalogBusy(err):
		return problem("CATALOG_BUSY", "Another operation is holding the project catalog.", "Retry the command once the catalog is available.")
	default:
		return problem("INVALID_CATALOG", err.Error(), "Check catalog permissions or restore the catalog from a backup.")
	}
}

func formatDiagnostic(err error) *diagnostic {
	return problem("PROJECT_FORMAT", err.Error(), "Open the project with a Cue version that supports its format.")
}

func problem(code, message, hint string) *diagnostic {
	return &diagnostic{Code: code, Message: message, Hint: hint}
}

func recordingCheckIssue(report *project.RecordingVerification) *diagnostic {
	for i := range report.Jobs {
		job := &report.Jobs[i]
		if pause := job.FinalPause; pause != nil {
			pause.ListenArgs = []string{"listen", job.Take, "--start", strconv.FormatInt(pause.ListenStartMS, 10), "--end", strconv.FormatInt(pause.ListenEndMS, 10)}
		}
	}
	if !report.HasMix && report.Edit != nil && report.Edit.Overloads != 0 {
		return problem("MIX_OVERLOAD", "The performance edit overloads.", "Reduce the edit's level and check it again.")
	}
	for _, job := range report.Jobs {
		if job.Status != project.RecordingUsable {
			return problem("RECORDING_CHECK_FAILED", "Some selected recordings are missing or damaged.", "Review the jobs and add or select a usable take for each.")
		}
	}
	return nil
}
