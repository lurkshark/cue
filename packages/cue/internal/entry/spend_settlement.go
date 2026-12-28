package entry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const (
	syncCostUsage    = "cue [--project DIR] sync-cost JOB"
	syncPendingUsage = "cue [--project DIR] sync-cost --pending [--wait SECONDS]"
	chargeUsage      = "cue [--project DIR] charge JOB MICROS --reason TEXT"
)

func chargeCommand(p *project.Project, override string, args []string) (any, *commandError) {
	micros, err := strconv.ParseUint(args[1], 10, 63)
	if err != nil {
		return nil, projectCommandError(project.ErrSpendAmount)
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
	identity, attempt, _, failure := reconcileOpenRouterCost(context.Background(), p, transport, openRouterKey(getenv), ref, generationID)
	if failure != nil {
		return nil, failure.commandError
	}
	return providerJobResult(identity, attempt, next), nil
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
	var missingRecord *billingEvidenceTransport
	if transport != nil {
		missingRecord = &billingEvidenceTransport{RoundTripper: transport}
		transport = missingRecord
	}
	client := providers.NewClient("openrouter", key, transport)
	micros, failure := client.LookupCharge(ctx, generationID)
	if failure == nil {
		return micros, nil
	}
	if missingRecord != nil && missingRecord.failure != nil {
		failure = missingRecord.failure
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

// A 404 can authorize manual settlement only after the complete response has arrived.
// LookupCharge classifies 404 from the status alone, so retain the read outcome here.
type billingEvidenceTransport struct {
	http.RoundTripper
	failure *providers.Failure
}

func (t *billingEvidenceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, err
	}
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		t.failure = checkMissingBillingRecord(req.Context(), resp)
	}
	return resp, nil
}

func checkMissingBillingRecord(ctx context.Context, resp *http.Response) *providers.Failure {
	const evidenceLimit = 1 << 20
	if resp.Body == nil {
		return &providers.Failure{Code: "OPENROUTER_INVALID_COST", Message: "OpenRouter returned an empty billing response."}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, evidenceLimit+1))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	size := len(body)
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return &providers.Failure{Code: "OPENROUTER_BILLING_TIMEOUT", Message: "Reading the OpenRouter billing response timed out."}
	case size > evidenceLimit:
		return &providers.Failure{Code: "OPENROUTER_INVALID_COST", Message: "The OpenRouter billing response exceeds 1 MiB."}
	case err != nil || resp.ContentLength > 0 && int64(size) != resp.ContentLength:
		return &providers.Failure{Code: "OPENROUTER_BILLING_UNAVAILABLE", Message: "Cue could not read the complete OpenRouter billing response."}
	default:
		return nil
	}
}
