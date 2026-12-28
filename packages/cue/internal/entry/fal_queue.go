package entry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const pollUsage = "cue [--project DIR] poll JOB"

func submitFal(p *project.Project, override string, sub project.ProviderSubmission, key string, transport http.RoundTripper) (any, *commandError) {
	client := providers.NewClient(sub.Provider, key, transport)
	id, failure := client.EnqueueFal(context.Background(), sub.Endpoint, sub.Body)
	if failure == nil {
		sub.RequestID = id
		return recordFalAcknowledgment(p, override, sub)
	}
	diagnostic := &commandError{Code: failure.Code, Message: failure.Message, Subject: sub.Ref,
		Hint: "Inspect the retained attempt with cue show " + sub.Ref + " and reconcile the hold with the provider."}
	return submissionFailure(p, override, diagnostic, optionalValue(failure.HTTPStatus), nil, failure.Rejected)
}

func recordFalAcknowledgment(p *project.Project, override string, sub project.ProviderSubmission) (any, *commandError) {
	if err := p.KeepFalAcknowledgment(sub); err != nil {
		diagnostic := falPollError(sub.Ref, "FAL_QUEUE_STORE_FAILED", "Cue could not save the fal queue acknowledgment locally.")
		diagnostic.Hint = "Check the project storage and reconcile the retained hold with fal using the reported request ID."
		return falJobFailure(sub.Identity, sub.SpendAttempt, diagnostic, scopedArgs(override, "show", sub.Ref)), diagnostic
	}
	identity, attempt, err := p.RecoverProviderDelivery(sub.Ref)
	if err == nil {
		return providerSubmissionResult(override, identity, attempt), nil
	}
	diagnostic := falPollError(sub.Ref, "FAL_QUEUE_STORE_FAILED", "Cue saved the fal request ID locally but could not record it in the catalog.")
	diagnostic.Hint = "Run cue recover " + sub.Ref + " when the catalog is available."
	return falJobFailure(sub.Identity, sub.SpendAttempt, diagnostic, scopedArgs(override, "recover", sub.Ref)), diagnostic
}

func pollCommand(override string, args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	if len(args) != 1 || !strings.HasPrefix(args[0], project.JobPrefix) {
		return nil, &commandError{Code: "USAGE", Message: "Poll requires one provider job reference.", Hint: pollUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	sub, err := p.PrepareFalPoll(args[0])
	if err != nil {
		return nil, projectCommandError(err)
	}
	if sub.Status == "ready" {
		return providerJobDetail(override, sub.Identity, sub.SpendAttempt, nil), nil
	}
	if sub.Status == "failed" {
		return terminalFalPoll(override, sub.Identity, sub.SpendAttempt)
	}
	key, diagnostic := providerAccess("fal", getenv, transport)
	if diagnostic != nil {
		return nil, diagnostic
	}
	client := providers.NewClient(sub.Provider, key, transport)
	data, waiting, failure := client.PollFal(context.Background(), sub.RequestID)
	if failure != nil {
		diagnostic := falPollError(sub.Ref, failure.Code, failure.Message)
		if failure.JobCompleted && failure.HTTPStatus != 0 {
			return failFalPoll(p, override, sub, failure.HTTPStatus, diagnostic)
		}
		return nil, diagnostic
	}
	if waiting {
		return providerSubmissionResult(override, sub.Identity, sub.SpendAttempt), nil
	}

	identity, attempt, err := p.AcceptProviderDelivery(sub, data, nil)
	switch {
	case errors.Is(err, project.ErrSubmissionAudio):
		return nil, falPollError(sub.Ref, "FAL_INVALID_AUDIO", "fal did not deliver a complete, nonsilent MP3.")
	case err != nil:
		return nil, falPollError(sub.Ref, "FAL_RECORDING_STORE_FAILED", "Cue could not retain the verified fal recording.")
	default:
		return providerJobDetail(override, identity, attempt, nil), nil
	}
}

func failFalPoll(p *project.Project, override string, sub project.ProviderSubmission, status int, diagnostic *commandError) (any, *commandError) {
	identity, attempt, err := p.RecordFalResultFailure(sub, diagnostic.Code, status)
	if err != nil {
		storeError := projectCommandError(err)
		storeError.Subject = sub.Ref
		return nil, storeError
	}
	switch attempt.Status {
	case "ready":
		return providerJobDetail(override, identity, attempt, nil), nil
	case "failed":
		return terminalFalPoll(override, identity, attempt)
	default:
		return falJobFailure(identity, attempt, diagnostic, scopedArgs(override, "poll", attempt.Ref)), diagnostic
	}
}

func terminalFalPoll(override string, identity project.Identity, attempt project.SpendAttempt) (any, *commandError) {
	diagnostic := &commandError{Code: attempt.FailureCode, Subject: attempt.Ref,
		Message: fmt.Sprintf("The completed fal request returned HTTP %d from its result endpoint.", *attempt.HTTPStatus),
		Hint:    "Inspect the failed attempt with cue show " + attempt.Ref + "."}
	next := scopedArgs(override, "show", attempt.Ref)
	if attempt.ChargeMicros == nil {
		diagnostic.Hint = "Confirm the charge with fal, then record it with cue charge " + attempt.Ref + "."
		next = cliargs.BillingNextArgs(override, attempt)
	}
	return falJobFailure(identity, attempt, diagnostic, next), diagnostic
}

func falJobFailure(identity project.Identity, attempt project.SpendAttempt, diagnostic *commandError, next []string) any {
	return struct {
		projectResult
		project.SpendAttempt
		Error *commandError `json:"error"`
	}{projectResult{identity, next}, attempt, diagnostic}
}

func falPollError(ref, code, message string) *commandError {
	return &commandError{Code: code, Message: message, Subject: ref,
		Hint: "Inspect the retained job with cue show " + ref + " and retry cue poll " + ref + " when the provider response is available."}
}
