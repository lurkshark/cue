package command

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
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

func Run(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) int {
	return RunWithRates(args, in, out, errOut, getenv, now, transport, nil)
}

func RunWithRates(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool) int {
	result, problem := dispatch(args, in, errOut, getenv, now, transport, rateAvailable)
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

func dispatch(args []string, in io.Reader, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool) (any, *diagnostic) {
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
		if isRecipeTopic(args[0]) {
			return recipeHelp(root, args[0], getenv)
		}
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
	case "eval", "run":
		return executeScript(root, args, in, getenv, now, rateAvailable)
	case "budget":
		return budgetCommand(root, args[1:])
	case "grant":
		return grantCommand(root, args[1:], now)
	case "submit":
		return submitCommand(root, args[1:], errOut, getenv, now, transport)
	case "sync":
		return syncCommand(root, args[1:], getenv, now, transport, rateAvailable)
	case "apply":
		return apply(root, args[1:], getenv, now)
	case "export":
		return exportCommand(root, args[1:])
	case "listen":
		return listeningCommand(root, args[1:], getenv, now())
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

func next(root string) (any, *diagnostic) {
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	defer view.Close()
	question, err := view.Intake()
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	policy, err := view.EditorialPolicy()
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	if issue, found, err := view.NextIssue(); err != nil {
		return nil, catalogDiagnostic(err)
	} else if found {
		task := "Review issue " + issue.ID + " and choose a remedy."
		expression := "project.issue(" + quote(issue.ID) + ")"
		nextArgs := []string{"eval", expression}
		switch {
		case issue.UnavailableEvidence != "":
			task = "Restore the exact audio for issue " + issue.ID + " or file a new report."
		case issue.State == "verify":
			task = "Check the committed audio for issue " + issue.ID + " over the indicated range."
			audio := expression + ".audio"
			if issue.Result != nil {
				audio = "project.scene(" + quote(strings.TrimPrefix(issue.Scene, project.ScenePrefix)) + ").mix.render()"
				audio += ".clip(" + strconv.FormatInt(issue.CheckRange.StartMS, 10) + ", " + strconv.FormatInt(issue.CheckRange.EndMS, 10) + ")"
			}
			nextArgs = []string{"run", "-e", "listen(" + audio + ")"}
		case issue.State == "chosen":
			task = "Carry out the chosen remedy for issue " + issue.ID + " and check the committed result."
		}
		if root != "" {
			nextArgs = append([]string{"--project", root}, nextArgs...)
		}
		return struct {
			projectResult
			Stage  string                `json:"stage"`
			Task   string                `json:"task"`
			Policy string                `json:"policy"`
			Issue  project.IssueGuidance `json:"issue"`
		}{projectResult{view.Identity, nextArgs}, "issues", task, policy.Policy, issue}, nil
	}
	nextArgs := []string{"help", "brief.update"}
	switch question.Field {
	case "story":
		nextArgs = []string{"help", "next"}
	case "strategy":
		nextArgs = []string{"eval", "project.strategies"}
		if root != "" {
			nextArgs = append([]string{"--project", root}, nextArgs...)
		}
	case "ready":
		nextArgs = []string{"help", "workflow"}
	}
	return struct {
		projectResult
		Stage  string `json:"stage"`
		Task   string `json:"task"`
		Field  string `json:"field,omitempty"`
		Policy string `json:"policy"`
	}{projectResult{view.Identity, nextArgs}, question.Field, question.Question, question.Field, policy.Policy}, nil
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
