package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const submitUsage = "cue submit ORDER [--wait SECONDS]"
const submitConcurrency = 4

type submitCommandResult struct {
	project.Identity
	Order string             `json:"order"`
	Parts []submitPartResult `json:"parts"`
	Error *diagnostic        `json:"error,omitempty"`
}

type submitPartResult struct {
	project.OrderPart
	NextArgs []string    `json:"next_args,omitempty"`
	Error    *diagnostic `json:"error,omitempty"`
}

func submitInterrupts() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	interrupts := make(chan os.Signal, 2)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		defer cancel()
		select {
		case <-done:
			return
		case <-interrupts:
			cancel()
		}
		select {
		case <-done:
		case <-interrupts:
			os.Exit(1)
		}
	}()
	return ctx, func() {
		signal.Stop(interrupts)
		close(done)
	}
}

func submitCommand(ctx context.Context, root string, args []string, stderr io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) (any, *diagnostic) {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return nil, usage("Use " + submitUsage + ".")
	}
	wait, issue := parseWait(args[1:], submitUsage)
	if issue != nil {
		return nil, issue
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	identity, order, err := p.SubmissionOrder(args[0])
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	type route struct{ key, env, name, prefix string }
	routes := map[string]route{
		"openrouter": {getenv("OPENROUTER_API_KEY"), "OPENROUTER_API_KEY", "OpenRouter", "OPENROUTER"},
		"fal":        {getenv("FAL_KEY"), "FAL_KEY", "fal", "FAL"},
	}
	checkTransport := func(provider string) error {
		route, ok := routes[provider]
		switch {
		case !ok:
			return project.ErrSubmissionRoute
		case route.key == "" || strings.ContainsFunc(route.key, func(r rune) bool { return r <= ' ' || r >= 127 }):
			return &providers.Failure{Code: route.prefix + "_AUTH_REQUIRED", Message: route.name + " requires a valid " + route.env + "."}
		case transport == nil:
			return &providers.Failure{Code: route.prefix + "_UNAVAILABLE", Message: route.name + " requires an HTTP transport."}
		default:
			return nil
		}
	}
	transport = interruptibleTransport(transport)
	router := providers.NewClient("openrouter", routes["openrouter"].key, transport)
	fal := providers.NewClient("fal", routes["fal"].key, transport)
	result := submitCommandResult{Identity: identity, Order: order.ID, Parts: make([]submitPartResult, len(order.Parts))}
	interrupted := problem("SUBMIT_INTERRUPTED", "Submission was interrupted.", "Run cue submit again to continue the order.")
	type finishedPart struct {
		index int
		part  submitPartResult
	}
	finished := make(chan finishedPart, submitConcurrency)
	active := 0
	collect := func() {
		done := <-finished
		result.Parts[done.index] = done.part
		active--
	}
	process := func(prepareCtx context.Context, i int, part project.OrderPart) {
		if active == submitConcurrency {
			collect()
		}
		if prepareCtx.Err() != nil {
			result.Parts[i] = submitPartResult{OrderPart: part, Error: interrupted}
			return
		}
		submission, err := p.PrepareOrderPart(prepareCtx, order, part, now, checkTransport)
		switch {
		case err != nil && prepareCtx.Err() != nil:
			result.Parts[i] = submitPartResult{OrderPart: part, Error: interrupted}
		case err != nil:
			result.Parts[i] = finishSubmitPart(submission.Part, err)
		case submission.Recover:
			_, attempt, err := p.RecoverProviderDelivery(submission.Part.Attempt)
			if err == nil {
				submission.Part.SetOrderAttempt(attempt, attempt.Status)
			}
			result.Parts[i] = finishSubmitPart(submission.Part, err)
		case len(submission.Send.Body) != 0:
			// The hold is committed. The exchange runs to its provider deadline
			// even if the context for preparing new parts is canceled.
			if stderr != nil {
				fmt.Fprintf(stderr, "Sending %s (%s, %s)\n", part.ID, part.Scene, part.Job)
			}
			active++
			go func() {
				if submission.Send.Provider == "fal" {
					finished <- finishedPart{i, enqueueOrderPart(p, fal, submission)}
					return
				}
				finished <- finishedPart{i, sendOrderPart(p, router, submission)}
			}()
		default:
			result.Parts[i] = finishSubmitPart(submission.Part, nil)
		}
	}
	// Recover this order's arrivals before taking any holds or sending requests.
	for i, part := range order.Parts {
		if part.HasSubmission() {
			process(context.Background(), i, part)
		}
	}
	for i, part := range order.Parts {
		if !part.HasSubmission() {
			process(ctx, i, part)
		}
	}
	for active != 0 {
		collect()
	}
	if len(args) > 1 {
		polls := make([]falPoll, 0, len(result.Parts))
		for i, part := range result.Parts {
			if part.State == "pending" && part.RequestID != "" && part.Error == nil {
				polls = append(polls, falPoll{index: i, ref: part.Attempt})
			}
		}
		for _, poll := range collectFalParts(ctx, p, fal, polls, wait) {
			part := &result.Parts[poll.index]
			if poll.attempt.Ref != "" {
				part.SetOrderAttempt(poll.attempt, poll.state())
			}
			part.Error = poll.issue
		}
	}
	// Deliveries and concurrent editorial changes may have advanced the project.
	updated, err := p.ReadIdentity()
	if err != nil {
		issue = catalogDiagnostic(err)
	} else {
		result.Identity = updated
	}
	for i := range result.Parts {
		part := &result.Parts[i]
		switch part.State {
		case "recorded", "reused":
			part.NextArgs = orderNextArgs(root, "listen", part.Take)
		default:
			if issue == nil {
				issue = problem("ORDER_INCOMPLETE", "Some order parts have no usable recording.", "Review the reported parts and their next steps.")
			}
			switch {
			case part.Error == interrupted:
				part.NextArgs = orderNextArgs(root, "submit", order.ID)
			case part.Error != nil && part.Error.Code == "BUDGET_UNAVAILABLE":
				part.NextArgs = orderNextArgs(root, "budget")
			case part.State == "pending" && part.RequestID != "":
				part.NextArgs = orderNextArgs(root, "sync")
			case part.State == "pending" || part.Error != nil && part.Error.Code == "CATALOG_BUSY":
				part.NextArgs = orderNextArgs(root, "submit", order.ID)
			default:
				part.NextArgs = orderNextArgs(root, "eval", "project.order("+strconv.Quote(order.ID)+").summary()")
			}
		}
	}
	if ctx.Err() != nil {
		issue = interrupted
	}
	return result, issue
}

func enqueueOrderPart(p *project.Project, client *providers.Client, submission project.OrderPartSubmission) submitPartResult {
	send, part := submission.Send, submission.Part
	id, failure := client.EnqueueFal(context.Background(), send.Endpoint, send.Body)
	if failure != nil {
		return recordOrderFailure(p, submission, failure)
	}
	send.RequestID = id
	part.SetOrderAttempt(send.SpendAttempt, "queued")
	if err := p.KeepFalAcknowledgment(send); err != nil {
		return finishSubmitPart(part, err)
	}
	_, attempt, err := p.RecoverProviderDelivery(send.Ref)
	if err == nil {
		part.SetOrderAttempt(attempt, attempt.Status)
	}
	return finishSubmitPart(part, err)
}

func sendOrderPart(p *project.Project, client *providers.Client, submission project.OrderPartSubmission) submitPartResult {
	send, part := submission.Send, submission.Part
	data, id, failure := client.OrderSpeech(context.Background(), send.Body)
	if failure == nil {
		_, recorded, err := p.AcceptProviderDelivery(send, data, generationID(id))
		if err == nil {
			part.SetOrderAttempt(recorded, "recorded")
			return finishSubmitPart(part, nil)
		}
		if !errors.Is(err, project.ErrSubmissionAudio) {
			part.SetOrderAttempt(send.SpendAttempt, "uncertain")
			return finishSubmitPart(part, err)
		}
		failure = &providers.Failure{Code: "OPENROUTER_INVALID_AUDIO", Message: err.Error(), GenerationID: id}
	}
	return recordOrderFailure(p, submission, failure)
}

func recordOrderFailure(p *project.Project, submission project.OrderPartSubmission, failure *providers.Failure) submitPartResult {
	send, part := submission.Send, submission.Part
	attempt := send.SpendAttempt
	attempt.FailureCode, attempt.FailureReason = failure.Code, failure.Reason
	attempt.GenerationID = generationID(failure.GenerationID)
	if failure.HTTPStatus != 0 {
		attempt.HTTPStatus = &failure.HTTPStatus
	}
	err := p.FailSubmission(send.Ref, failure.Code, failure.Reason, attempt.HTTPStatus, attempt.GenerationID, failure.Rejected)
	state := "uncertain"
	if failure.Rejected {
		state = "failed"
	}
	part.SetOrderAttempt(attempt, state)
	return finishSubmitPart(part, err)
}

func generationID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func finishSubmitPart(part project.OrderPart, err error) submitPartResult {
	result := submitPartResult{OrderPart: part}
	if err == nil {
		return result
	}
	if result.Attempt == "" && result.State != "pending" {
		// A preflight failure records no hold and may be retried if resolved.
		result.State, result.Take = "failed", ""
	}
	var failure *providers.Failure
	switch {
	case errors.As(err, &failure):
		result.Error = problem(failure.Code, failure.Message, "Check the local provider configuration before retrying this part.")
	case errors.Is(err, project.ErrGrantScope):
		result.Error = problem("GRANT_REQUIRED", err.Error(), "Use cue grant to authorize the order's remaining parts.")
	case errors.Is(err, project.ErrOrderRequestBlocked):
		result.Error = problem("REQUEST_ALREADY_ORDERED", err.Error(), "Review the original order part before purchasing this recording.")
	case errors.Is(err, project.ErrSubmissionRoute):
		result.Error = problem("SUBMISSION_ROUTE_UNAVAILABLE", "This provider route is unavailable for cue submit.", "Use a supported OpenRouter or fal route.")
	case errors.Is(err, project.ErrSubmissionRecovery):
		result.Error = recoveryDiagnostic(err)
	default:
		result.Error = scriptDiagnostic(err)
	}
	if result.Attempt == "" {
		result.Guidance = result.Error.Hint
	}
	return result
}
