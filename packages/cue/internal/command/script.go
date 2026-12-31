package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/cue/internal/scripthost"
	"github.com/lurkshark/cue/packages/script"
)

func executeScript(root string, args []string, in io.Reader, getenv func(string) string, now func() time.Time) (any, *diagnostic) {
	expression := args[0] == "eval"
	if expression && len(args) != 2 {
		return nil, usage("Use cue eval EXPR to evaluate one expression.")
	}
	inline := expression || len(args) == 3 && args[1] == "-e"
	if !inline && (len(args) != 2 || args[1] == "" || strings.HasPrefix(args[1], "-") && args[1] != "-") {
		return nil, usage("Use cue run FILE, cue run - or cue run -e CODE to preview a script.")
	}
	limits, issue := hostLimits(getenv)
	if issue != nil {
		return nil, issue
	}
	if !inline {
		if err := limits.CheckArguments(args[1:]...); err != nil {
			return nil, scriptDiagnostic(err)
		}
	}

	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()

	var src script.Source
	var err error
	switch {
	case inline:
		src.Text = args[len(args)-1]
		if int64(len(src.Text)) > limits.ProgramBytes {
			return nil, scriptDiagnostic(scripthost.ProgramLimit)
		}
	case args[1] == "-":
		src.Text, err = readProgram(in, limits.ProgramBytes)
	default:
		src.Name = args[1]
		src.Text, err = readProgramFile(src.Name, limits.ProgramBytes)
	}
	if err != nil {
		if errors.Is(err, scripthost.ProgramLimit) {
			return nil, scriptDiagnostic(err)
		}
		return nil, problem("SCRIPT_INPUT", err.Error(), "Supply a readable script file, standard input or -e CODE.")
	}

	run := scripthost.Run
	if expression {
		run = scripthost.Eval
	}
	result, err := run(context.Background(), p, src, now, limits)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return result, nil
}

func readProgram(in io.Reader, limit int64) (string, error) {
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if int64(len(data)) > limit {
		return "", scripthost.ProgramLimit
	}
	return string(data), err
}

func readProgramFile(path string, limit int64) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("script path %q must name a regular file", path)
	}
	if info.Size() > limit {
		return "", scripthost.ProgramLimit
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return "", fmt.Errorf("script file %q changed while opening it", path)
	}
	return readProgram(file, limit)
}

func apply(root string, args []string, now func() time.Time) (any, *diagnostic) {
	if len(args) != 1 && (len(args) != 3 || args[1] != "--reason") {
		return nil, usage("Use cue apply CHANGE --reason TEXT to commit a saved change.")
	}
	var reason string
	if len(args) == 3 {
		reason = args[2]
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	result, err := p.ApplySavedChange(context.Background(), args[0], reason, now)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return result, nil
}

func limitsHelp(getenv func(string) string) (any, *diagnostic) {
	limits, issue := hostLimits(getenv)
	if issue != nil {
		return nil, issue
	}
	return struct {
		Topic  string            `json:"topic"`
		Usage  []string          `json:"usage"`
		Limits scripthost.Limits `json:"limits"`
	}{"limits", []string{"cue help limits"}, limits}, nil
}

func hostLimits(getenv func(string) string) (scripthost.Limits, *diagnostic) {
	limits, err := scripthost.ReadLimits(getenv("CUE_HOST_LIMITS"))
	if err != nil {
		return limits, problem("USAGE", err.Error(), "Set positive integers for the ceilings listed by cue help limits when CUE_HOST_LIMITS is unset.")
	}
	return limits, nil
}

func scriptDiagnostic(err error) *diagnostic {
	var failure *script.Error
	var domain *project.SceneProblem
	var stale *project.StaleChange
	var limit scripthost.Limit
	var engineLimit script.Limit
	var suggestions interface{ Suggestions() []string }

	var result *diagnostic
	switch {
	case errors.As(err, &limit):
		result = limitDiagnostic(string(limit))
	case errors.As(err, &engineLimit):
		name := string(engineLimit)
		switch engineLimit {
		case script.SourceLimit:
			name = "program_bytes"
		case script.TimeLimit:
			name = "time_ms"
		}
		result = limitDiagnostic(name)
	case errors.As(err, &stale):
		result = problem("STALE_CHANGE", stale.Error(), "Run the script again and review the new preview before applying.")
		result.Changed = stale.Changed
	case errors.Is(err, project.ErrReasonRequired):
		result = problem("REASON_REQUIRED", err.Error(), "Supply a reason with --reason TEXT.")
	case errors.Is(err, project.ErrChangeNotFound):
		hint := "Use cue eval 'project.changes' to find saved changes for this project."
		if errors.As(err, &suggestions) && len(suggestions.Suggestions()) > 0 {
			hint = "Did you mean " + strings.Join(suggestions.Suggestions(), ", ") + "? " + hint
		}
		result = problem("CHANGE_NOT_FOUND", err.Error(), hint)
	case errors.Is(err, project.ErrPageUnavailable):
		result = problem("PAGE_UNAVAILABLE", err.Error(), "Run the original query again to get a new page ID.")
	case errors.Is(err, project.ErrChangeRetired):
		result = problem("CHANGE_RETIRED", err.Error(), "Run a new preview to stage another change.")
	case errors.Is(err, project.ErrChangeExpired):
		result = problem("CHANGE_EXPIRED", err.Error(), "Run a new preview before applying.")
	case errors.Is(err, project.ErrInvalidAnswers):
		result = problem("INVALID_TITLE", err.Error(), "Supply a nonblank UTF-8 working title.")
	case errors.Is(err, project.ErrFormat), project.IsCatalogBusy(err):
		result = catalogDiagnostic(err)
	case errors.As(err, &failure):
		result = problem("SCRIPT_ERROR", failure.Message, "Check the indicated Starlark operation and try again.")
	default:
		return catalogDiagnostic(err)
	}
	if errors.As(err, &domain) {
		result.Subject = domain.Subject
	}
	if errors.As(err, &failure) {
		result.Line, result.Operation = failure.Line, failure.Operation
	}
	return result
}

func limitDiagnostic(name string) *diagnostic {
	result := problem("LIMIT_EXCEEDED", fmt.Sprintf("The %s limit was exceeded.", name), "Use cue help limits to inspect the effective ceilings and reduce the input, work or output.")
	result.Limit = name
	return result
}
