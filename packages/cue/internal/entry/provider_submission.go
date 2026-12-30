package entry

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	submitUsage  = "cue [--project DIR] submit QUOTE --grant ID"
	recoverUsage = "cue [--project DIR] recover JOB"
)

var errProviderPreflight = errors.New("provider transport preflight failed")

func submitCommand(override string, args []string, getenv func(string) string, now func() time.Time, transport http.RoundTripper) (any, *commandError) {
	operand := func(value string) bool {
		return strings.TrimSpace(value) != "" && !strings.HasPrefix(value, "--")
	}
	if len(args) != 3 || args[1] != "--grant" || !operand(args[0]) || !operand(args[2]) {
		return nil, &commandError{Code: "USAGE", Message: "Submit requires a quote and its spending grant.", Hint: submitUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	var key string
	sub, err := p.PrepareSubmission(args[0], args[2], now, func(provider string) error {
		key, diagnostic = providerAccess(provider, getenv, transport)
		if diagnostic != nil {
			return errProviderPreflight
		}
		return nil
	})
	switch {
	case diagnostic != nil:
		return nil, diagnostic
	case err != nil:
		return nil, projectCommandError(err)
	case len(sub.Body) == 0:
		return providerSubmissionResult(override, sub.Identity, sub.SpendAttempt), nil
	case sub.Provider == "fal":
		return submitFal(p, override, sub, key, transport)
	default:
		return submitOpenRouter(p, override, sub, key, transport)
	}
}

func providerAccess(provider string, getenv func(string) string, transport http.RoundTripper) (string, *commandError) {
	label, env := "OpenRouter", "OPENROUTER_API_KEY"
	if provider == "fal" {
		label, env = "fal", "FAL_KEY"
	}
	code := strings.ToUpper(provider)
	key := providerKey(getenv, env)
	if key == "" {
		return "", &commandError{Code: code + "_AUTH_REQUIRED", Message: label + " requires a valid API key.",
			Hint: "Set " + env + " in the environment and retry the command.", Subject: provider}
	}
	if transport == nil {
		return "", &commandError{Code: code + "_UNAVAILABLE", Message: label + " needs an HTTP transport.",
			Hint: "Supply an HTTP transport and retry the command.", Subject: provider}
	}
	return key, nil
}

func providerKey(getenv func(string) string, env string) string {
	if getenv == nil {
		return ""
	}
	key := strings.TrimSpace(getenv(env))
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r >= 127 }) {
		return ""
	}
	return key
}

func submissionFailure(p *project.Project, override string, diagnostic *commandError, httpStatus *int, generationID *string, rejected bool) (any, *commandError) {
	ref := diagnostic.Subject
	if err := p.FailSubmission(ref, diagnostic.Code, diagnostic.FailureReason, httpStatus, generationID, rejected); err != nil {
		diagnostic.Message += " Cue could not update the reserved attempt."
	}
	next := scopedArgs(override, "recover", ref)
	if rejected {
		diagnostic.Hint = "There is no recording to recover. The hold stays until the charge is settled. Verify the cost with the provider."
		job := project.SpendAttempt{Ref: ref, GenerationID: generationID}
		if generationID != nil {
			job.Provider = "openrouter"
		}
		next = cliargs.BillingNextArgs(override, job)
	}
	return struct {
		Error    *commandError `json:"error"`
		NextArgs []string      `json:"next_args"`
	}{diagnostic, next}, diagnostic
}

func providerSubmissionResult(override string, identity project.Identity, attempt project.SpendAttempt) any {
	action := "show"
	switch attempt.Status {
	case "queued":
		action = "poll"
	case "uncertain", "reserved":
		action = "recover"
	}
	return providerJobResult(identity, attempt, scopedArgs(override, action, attempt.Ref))
}

func providerJobResult(identity project.Identity, attempt project.SpendAttempt, next []string) any {
	return struct {
		projectResult
		project.SpendAttempt
	}{projectResult{identity, next}, attempt}
}

func providerJobDetail(root string, identity project.Identity, attempt project.SpendAttempt, next []string) any {
	switch {
	case attempt.Archived && attempt.Take != "":
		next = scopedArgs(root, "listen", attempt.Take)
	case attempt.Archived:
		next = scopedArgs(root, "jobs")
	case attempt.ChargeMicros == nil && attempt.BillingGenerationID() != "" && (attempt.Status == "ready" || attempt.NoUsableCost):
		next = cliargs.BillingNextArgs(root, attempt)
	case attempt.Take != "":
		next = scopedArgs(root, "listen", attempt.Take)
	case attempt.Status == "queued":
		next = scopedArgs(root, "poll", attempt.Ref)
	case attempt.Status == "uncertain" || attempt.Status == "reserved":
		next = scopedArgs(root, "recover", attempt.Ref)
	case attempt.Status == "failed" && attempt.ChargeMicros == nil:
		next = cliargs.BillingNextArgs(root, attempt)
	}
	return providerJobResult(identity, attempt, next)
}

func optionalValue[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}
