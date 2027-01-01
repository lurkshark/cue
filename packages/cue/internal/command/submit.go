package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const submitUsage = "cue submit ORDER"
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

func submitCommand(root string, args []string, stderr io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) (any, *diagnostic) {
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return nil, usage("Use " + submitUsage + ".")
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
	key := getenv("OPENROUTER_API_KEY")
	checkTransport := func(provider string) error {
		switch {
		case provider != "openrouter":
			return project.ErrSubmissionRoute
		case key == "" || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r >= 127 }):
			return &providers.Failure{Code: "OPENROUTER_AUTH_REQUIRED", Message: "OpenRouter requires a valid OPENROUTER_API_KEY."}
		case transport == nil:
			return &providers.Failure{Code: "OPENROUTER_UNAVAILABLE", Message: "OpenRouter requires an HTTP transport."}
		default:
			return nil
		}
	}
	client := providers.NewClient("openrouter", key, transport)
	result := submitCommandResult{Identity: identity, Order: order.ID, Parts: make([]submitPartResult, len(order.Parts))}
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
	process := func(i int, part project.OrderPart) {
		if active == submitConcurrency {
			collect()
		}
		submission, err := p.PrepareOrderPart(order, part, now, checkTransport)
		switch {
		case err != nil:
			result.Parts[i] = finishSubmitPart(submission.Part, err)
		case submission.Recover:
			_, attempt, err := p.RecoverProviderDelivery(submission.Part.Attempt)
			if err == nil {
				state := "recorded"
				if attempt.Status == "queued" {
					state = "queued"
				}
				submission.Part.SetOrderAttempt(attempt, state)
			}
			result.Parts[i] = finishSubmitPart(submission.Part, err)
		case len(submission.Send.Body) != 0:
			if stderr != nil {
				fmt.Fprintf(stderr, "Sending %s (%s, %s)\n", part.ID, part.Scene, part.Job)
			}
			active++
			go func() {
				finished <- finishedPart{i, sendOrderPart(p, client, submission)}
			}()
		default:
			result.Parts[i] = finishSubmitPart(submission.Part, nil)
		}
	}
	// Recover this order's arrivals before taking any holds or sending requests.
	for i, part := range order.Parts {
		if part.HasSubmission() {
			process(i, part)
		}
	}
	for i, part := range order.Parts {
		if !part.HasSubmission() {
			process(i, part)
		}
	}
	for active != 0 {
		collect()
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
			case part.Error != nil && part.Error.Code == "BUDGET_UNAVAILABLE":
				part.NextArgs = orderNextArgs(root, "budget")
			case part.State == "pending" || part.Error != nil && part.Error.Code == "CATALOG_BUSY":
				part.NextArgs = orderNextArgs(root, "submit", order.ID)
			default:
				part.NextArgs = orderNextArgs(root, "eval", "project.order("+strconv.Quote(order.ID)+").summary()")
			}
		}
	}
	return result, issue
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
		result.Error = problem("SUBMISSION_ROUTE_UNAVAILABLE", "This provider route is unavailable for cue submit.", "Use an OpenRouter order.")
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
