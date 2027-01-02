package command

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const syncUsage = "cue sync [--wait SECONDS]"
const syncRetryInterval = 250 * time.Millisecond

type syncCommandResult struct {
	project.Identity
	Parts   []syncPartResult          `json:"parts"`
	Settled []project.OrderChargePart `json:"settled"`
	Open    []syncChargeResult        `json:"open"`
	Budget  project.SpendBudget       `json:"budget"`
	Prices  []syncProviderPrices      `json:"prices"`
	Error   *diagnostic               `json:"error,omitempty"`
}

type syncPartResult struct {
	ID         string      `json:"id"`
	Attempt    string      `json:"attempt"`
	RequestID  string      `json:"request_id,omitempty"`
	State      string      `json:"state,omitempty"`
	Take       string      `json:"take,omitempty"`
	HTTPStatus *int        `json:"http_status,omitempty"`
	Error      *diagnostic `json:"error,omitempty"`
}

type syncChargeResult struct {
	project.OrderChargePart
	Error *diagnostic `json:"error,omitempty"`
}

func syncCommand(root string, args []string, getenv func(string) string, now func() time.Time, transport http.RoundTripper, rateAvailable func(string, string) bool) (any, *diagnostic) {
	wait, issue := parseWait(args, syncUsage)
	if issue != nil {
		return nil, issue
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	recoveries, err := p.RecoverOrderRecordings()
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	result := syncCommandResult{
		Parts: make([]syncPartResult, 0, len(recoveries)), Settled: []project.OrderChargePart{},
		Open: []syncChargeResult{}, Prices: []syncProviderPrices{},
	}
	failedRecovery := map[string]bool{}
	recovered := make(map[string]int, len(recoveries))
	for _, recovery := range recoveries {
		part := syncPartResult{ID: recovery.Part, Attempt: recovery.Attempt, Take: recovery.Take, RequestID: recovery.RequestID}
		if part.Take != "" && part.RequestID != "" {
			part.State = "recorded"
		}
		if recovery.Err != nil {
			failedRecovery[part.ID] = true
			part.Error = recoveryDiagnostic(recovery.Err)
			if issue == nil {
				issue = part.Error
			}
		}
		recovered[part.ID] = len(result.Parts)
		result.Parts = append(result.Parts, part)
	}
	transport = interruptibleTransport(transport)
	router := providers.NewClient("openrouter", getenv("OPENROUTER_API_KEY"), transport)
	fal := providers.NewClient("fal", getenv("FAL_KEY"), transport)
	_, submitted, _, err := p.OrderCharges(now())
	if err != nil && issue == nil {
		issue = catalogDiagnostic(err)
	}
	var polls []falPoll
	for _, part := range submitted {
		if !part.Historical && part.Provider == "fal" && part.State == "pending" && part.RequestID != "" && !failedRecovery[part.ID] {
			polls = append(polls, falPoll{id: part.ID, ref: part.Attempt, requestID: part.RequestID})
		}
	}
	collections := make(chan []falCollection, 1)
	go func() { collections <- collectFalParts(context.Background(), p, fal, polls, wait) }()
	settled, lookupErrors, err := syncCharges(p, router, now, wait, failedRecovery)
	if err != nil && issue == nil {
		issue = catalogDiagnostic(err)
	}
	for _, collection := range <-collections {
		part := syncPartResult{ID: collection.id, Attempt: collection.ref, RequestID: collection.requestID,
			State: collection.state(), Take: collection.attempt.Take, HTTPStatus: collection.attempt.HTTPStatus, Error: collection.issue}
		if i, ok := recovered[part.ID]; ok {
			result.Parts[i] = part
		} else {
			result.Parts = append(result.Parts, part)
		}
		if issue == nil && part.Error != nil {
			issue = part.Error
		}
	}
	models, err := p.BillingModels()
	if err == nil {
		result.Prices = syncPrices(models, router, fal, rateAvailable)
	} else if issue == nil {
		issue = catalogDiagnostic(err)
	}
	var parts []project.OrderChargePart
	result.Identity, parts, result.Budget, err = p.OrderCharges(now())
	if err != nil && issue == nil {
		issue = catalogDiagnostic(err)
	}
	for _, part := range parts {
		if settled[part.ID] {
			result.Settled = append(result.Settled, part)
		}
		if part.ChargeMicros == nil {
			result.Open = append(result.Open, syncChargeResult{OrderChargePart: part, Error: lookupErrors[part.ID]})
		}
	}
	return result, issue
}

func parseWait(args []string, syntax string) (time.Duration, *diagnostic) {
	if len(args) == 0 {
		return 0, nil
	}
	if len(args) != 2 || args[0] != "--wait" {
		return 0, usage("Use " + syntax + ".")
	}
	seconds, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || seconds < 0 || seconds > math.MaxInt64/int64(time.Second) {
		return 0, usage("--wait requires a nonnegative whole number of seconds within the supported duration range.")
	}
	return time.Duration(seconds) * time.Second, nil
}

func syncCharges(p *project.Project, client *providers.Client, now func() time.Time, wait time.Duration, failedRecovery map[string]bool) (map[string]bool, map[string]*diagnostic, error) {
	settled := map[string]bool{}
	issues := map[string]*diagnostic{}
	ctx := context.Background()
	if wait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	var eligible map[string]bool
	for {
		_, parts, _, err := p.OrderCharges(now())
		if err != nil {
			return settled, issues, err
		}
		retry := map[string]bool{}
		for _, part := range parts {
			if ctx.Err() != nil {
				return settled, issues, nil
			}
			generationID := part.BillingGenerationID()
			if part.Historical || part.ChargeMicros != nil || generationID == "" || failedRecovery[part.ID] || eligible != nil && !eligible[part.ID] {
				continue
			}
			micros, failure := client.LookupCharge(ctx, generationID)
			if failure == nil {
				changed, err := p.ConfirmOpenRouterCost(part.ID, generationID, micros, now())
				if err != nil {
					issues[part.ID] = chargeDiagnostic(err)
					continue
				}
				settled[part.ID] = changed
				delete(issues, part.ID)
				continue
			}
			issues[part.ID] = providerReadDiagnostic(failure, "Check OpenRouter billing and run cue sync again.")
			if failure.NoUsableCost {
				if err := p.RecordOpenRouterNoCost(part.ID, generationID); err != nil {
					issues[part.ID] = chargeDiagnostic(err)
				}
			}
			if failure.Retryable {
				retry[part.ID] = true
			}
		}
		if wait == 0 || len(retry) == 0 {
			return settled, issues, nil
		}
		eligible = retry
		pause := time.NewTimer(syncRetryInterval)
		select {
		case <-ctx.Done():
			pause.Stop()
			return settled, issues, nil
		case <-pause.C:
		}
	}
}

type syncReadTransport struct{ http.RoundTripper }

func interruptibleTransport(transport http.RoundTripper) http.RoundTripper {
	if transport == nil {
		return nil
	}
	return syncReadTransport{transport}
}

func (t syncReadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.RoundTripper.RoundTrip(req)
	if response != nil && response.Body != nil {
		body := &syncResponseBody{ReadCloser: response.Body}
		body.stop = context.AfterFunc(req.Context(), func() { _ = body.close() })
		response.Body = body
	}
	return response, err
}

// Closing a response on cancellation also releases a body read that is
// already blocked when the provider client's deadline expires.
type syncResponseBody struct {
	io.ReadCloser
	closed sync.Once
	stop   func() bool
	err    error
}

func (body *syncResponseBody) Close() error {
	body.stop()
	return body.close()
}

func (body *syncResponseBody) close() error {
	body.closed.Do(func() { body.err = body.ReadCloser.Close() })
	return body.err
}

func providerReadDiagnostic(failure *providers.Failure, hint string) *diagnostic {
	if failure.Hint != "" {
		hint = failure.Hint
	}
	return problem(failure.Code, failure.Message, hint)
}

func recoveryDiagnostic(err error) *diagnostic {
	if errors.Is(err, project.ErrSubmissionRecovery) {
		return problem("RECORDING_RECOVERY_REQUIRED", err.Error(), "Restore the retained recording and retry cue sync.")
	}
	return catalogDiagnostic(err)
}
