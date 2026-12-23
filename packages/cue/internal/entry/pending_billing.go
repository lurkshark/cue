package entry

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const billingRetryInterval = 250 * time.Millisecond

type outstandingBillingJob struct {
	cliargs.BillingJob
	Error *commandError `json:"error,omitempty"`
}

type pendingBillingResult struct {
	projectResult
	Settled     []cliargs.BillingJob    `json:"settled"`
	Skipped     []cliargs.BillingJob    `json:"skipped"`
	Outstanding []outstandingBillingJob `json:"outstanding"`
}

type billingOutcome struct {
	settled bool
	failure *commandError
}

func syncPendingCommand(override string, args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	wait, ok := parseBillingWait(args)
	if !ok {
		return nil, &commandError{Code: "USAGE", Message: "Supply --wait with nonnegative whole seconds within the supported duration range.", Hint: syncPendingUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	identity, jobs, err := p.SpendAttempts()
	if err != nil {
		return nil, projectCommandError(err)
	}
	var pending []string
	for _, job := range jobs {
		if job.ChargeMicros == nil && job.BillingGenerationID() != "" {
			pending = append(pending, job.Ref)
		}
	}
	var outcomes map[string]billingOutcome
	if len(pending) != 0 {
		outcomes = reconcilePendingCosts(p, pending, wait, transport, openRouterKey(getenv))
		// Reopen the ledger after the exchanges to report every remaining hold.
		identity, jobs, err = p.SpendAttempts()
		if err != nil {
			return nil, projectCommandError(err)
		}
	}
	result := pendingBillingResult{
		projectResult: projectResult{identity, scopedArgs(p.RootPath(), "budget")},
		Settled:       []cliargs.BillingJob{},
		Skipped:       []cliargs.BillingJob{}, Outstanding: []outstandingBillingJob{},
	}
	for _, job := range cliargs.BillingJobs(p.RootPath(), jobs) {
		outcome := outcomes[job.Ref]
		switch {
		case outcome.settled:
			result.Settled = append(result.Settled, job)
		case job.ChargeMicros != nil || job.BillingGenerationID() == "":
			result.Skipped = append(result.Skipped, job)
		}
		if job.ChargeMicros == nil {
			result.Outstanding = append(result.Outstanding, outstandingBillingJob{job, outcome.failure})
		}
	}
	return result, nil
}

func parseBillingWait(args []string) (time.Duration, bool) {
	if len(args) == 0 {
		return 0, true
	}
	if len(args) != 2 || args[0] != "--wait" {
		return 0, false
	}
	seconds, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil || seconds > uint64(math.MaxInt64/int64(time.Second)) {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}

func reconcilePendingCosts(p *project.Project, pending []string, wait time.Duration, transport http.RoundTripper, key string) map[string]billingOutcome {
	outcomes := make(map[string]billingOutcome, len(pending))
	ctx := context.Background()
	if wait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	for len(pending) != 0 && ctx.Err() == nil {
		var retry []string
		for _, ref := range pending {
			if ctx.Err() != nil {
				return outcomes
			}
			_, job, err := p.ShowSpendAttempt(ref)
			if err != nil {
				outcomes[ref] = billingOutcome{failure: projectCommandError(err)}
				continue
			}
			generationID := job.BillingGenerationID()
			if job.ChargeMicros != nil || generationID == "" {
				continue
			}
			lookupCtx, cancel := context.WithTimeout(ctx, billingDeadline)
			micros, failure := fetchOpenRouterCost(lookupCtx, transport, key, ref, generationID)
			cancel()
			if failure != nil {
				outcomes[ref] = billingOutcome{failure: failure.commandError}
				if failure.retryable {
					retry = append(retry, ref)
				}
				continue
			}
			_, _, recorded, err := p.ConfirmOpenRouterCost(ref, generationID, micros)
			if err != nil {
				outcomes[ref] = billingOutcome{failure: projectCommandError(err)}
				continue
			}
			outcomes[ref] = billingOutcome{settled: recorded}
		}
		if wait == 0 || len(retry) == 0 {
			return outcomes
		}
		// Give every eligible job its first lookup before polling delayed results.
		timer := time.NewTimer(billingRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return outcomes
		case <-timer.C:
			pending = retry
		}
	}
	return outcomes
}
