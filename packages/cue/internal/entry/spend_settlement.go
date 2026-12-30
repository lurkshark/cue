package entry

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const (
	syncCostUsage       = "cue [--project DIR] sync-cost JOB"
	syncPendingUsage    = "cue [--project DIR] sync-cost --pending [--wait SECONDS]"
	externalChargeUsage = "cue [--project DIR] charge --external PROVIDER GENERATION_ID MICROS --reason TEXT"
	chargeUsage         = "cue [--project DIR] charge JOB MICROS --reason TEXT"
)

func chargeCommand(p *project.Project, override string, args []string) (any, *commandError) {
	micros, err := strconv.ParseUint(args[len(args)-3], 10, 63)
	if err != nil {
		return nil, projectCommandError(project.ErrSpendAmount)
	}
	if args[0] == "--external" {
		identity, report, err := p.RecordExternalCharge(project.ExternalCharge{Provider: args[1], GenerationID: args[2], ChargeMicros: int64(micros), Reason: args[5]})
		if err != nil {
			return nil, projectCommandError(err)
		}
		return struct {
			projectResult
			project.ChargeReport
		}{projectResult{identity, scopedArgs(override, "jobs")}, report}, nil
	}
	identity, attempt, err := p.ChargeSpendAttempt(args[0], int64(micros), args[3])
	if err != nil {
		return nil, projectCommandError(err)
	}
	return providerJobResult(identity, attempt, scopedArgs(override, "budget")), nil
}

func syncCostCommand(override string, args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	if len(args) != 0 && args[0] == "--pending" {
		return syncPendingCommand(override, args[1:], getenv, transport)
	}
	if len(args) != 1 || !strings.HasPrefix(args[0], project.JobPrefix) {
		return nil, &commandError{Code: "USAGE", Message: "Supply one provider job reference or --pending.", Hint: syncCostUsage + " or " + syncPendingUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	ref := args[0]
	identity, attempt, err := p.ShowSpendAttempt(ref)
	if err != nil {
		return nil, projectCommandError(err)
	}
	next := scopedArgs(override, "budget")
	if attempt.ChargeMicros != nil {
		return providerJobResult(identity, attempt, next), nil
	}
	if err := attempt.ArchivedJobError(); err != nil {
		return nil, projectCommandError(err)
	}
	generationID := attempt.BillingGenerationID()
	if generationID == "" {
		diagnostic := &commandError{
			Code: "MANUAL_CHARGE_REQUIRED", Subject: ref,
			Message: "This job has no OpenRouter generation ID for billing lookup.",
			Hint:    "Verify the provider's actual charge in whole USD micros, then run cue charge " + ref + " MICROS --reason TEXT.",
		}
		return struct {
			Error    *commandError `json:"error"`
			NextArgs []string      `json:"next_args"`
		}{diagnostic, cliargs.BillingNextArgs(override, attempt)}, diagnostic
	}
	identity, settled, _, failure := reconcileOpenRouterCost(context.Background(), p, transport, openRouterKey(getenv), ref, generationID)
	if failure != nil {
		attempt.NoUsableCost = failure.noUsableCost
		return struct {
			Error    *commandError `json:"error"`
			NextArgs []string      `json:"next_args"`
		}{failure.commandError, cliargs.BillingNextArgs(override, attempt)}, failure.commandError
	}
	return providerJobResult(identity, settled, next), nil
}

type billingLookupError struct {
	*commandError
	retryable    bool
	noUsableCost bool
}

func reconcileOpenRouterCost(ctx context.Context, p *project.Project, transport http.RoundTripper, key, ref, generationID string) (project.Identity, project.SpendAttempt, bool, *billingLookupError) {
	micros, failure := fetchOpenRouterCost(ctx, transport, key, ref, generationID)
	if failure != nil {
		if err := p.RecordOpenRouterLookupFailure(ref, generationID, failure.noUsableCost); err != nil {
			return project.Identity{}, project.SpendAttempt{}, false, &billingLookupError{commandError: projectCommandError(err)}
		}
		return project.Identity{}, project.SpendAttempt{}, false, failure
	}
	identity, attempt, recorded, err := p.ConfirmOpenRouterCost(ref, generationID, micros)
	if err != nil {
		return project.Identity{}, project.SpendAttempt{}, false, &billingLookupError{commandError: projectCommandError(err)}
	}
	return identity, attempt, recorded, nil
}

func fetchOpenRouterCost(ctx context.Context, transport http.RoundTripper, key, ref, generationID string) (int64, *billingLookupError) {
	client := providers.NewClient("openrouter", key, transport)
	micros, failure := client.LookupCharge(ctx, generationID)
	if failure == nil {
		return micros, nil
	}

	retry := "retry cue sync-cost " + ref + "."
	hint := "Check the OpenRouter billing record and " + retry
	retryable, noUsableCost := failure.Retryable, failure.NoUsableCost
	switch failure.Code {
	case "OPENROUTER_AUTH_REQUIRED":
		hint = "Set OPENROUTER_API_KEY in the environment and " + retry
	case "OPENROUTER_AUTH_REJECTED":
		hint = "Check OPENROUTER_API_KEY and " + retry
	case "OPENROUTER_BILLING_TIMEOUT":
		retryable, noUsableCost = false, false
	}
	if noUsableCost {
		hint += " If you can independently verify the actual charge, run cue charge " + ref + " MICROS --reason TEXT."
	}
	return 0, &billingLookupError{
		commandError: &commandError{Code: failure.Code, Message: failure.Message, Subject: ref, Hint: hint},
		retryable:    retryable,
		noUsableCost: noUsableCost,
	}
}
