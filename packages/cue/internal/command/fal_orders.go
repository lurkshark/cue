package command

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

type falPoll struct {
	index     int
	id        string
	ref       string
	requestID string
}

type falCollection struct {
	falPoll
	attempt   project.SpendAttempt
	issue     *diagnostic
	retryable bool
}

func (result falCollection) state() string {
	switch result.attempt.Status {
	case "ready":
		return "recorded"
	case "failed":
		return "failed"
	default:
		return "pending"
	}
}

func collectFalParts(stop context.Context, p *project.Project, client *providers.Client, polls []falPoll, wait time.Duration) []falCollection {
	// Stopping the polling loop leaves the current exchange free to collect and
	// store a result within its existing time limit.
	ctx := context.Background()
	if wait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	results := make([]falCollection, len(polls))
	for i, poll := range polls {
		results[i] = falCollection{falPoll: poll, retryable: true}
	}
	for {
		retry := false
		for i, result := range results {
			if ctx.Err() != nil || stop.Err() != nil {
				return results
			}
			if result.retryable {
				results[i] = collectFalPart(ctx, p, client, result.falPoll)
				retry = retry || results[i].retryable
			}
		}
		if wait == 0 || !retry {
			return results
		}
		pause := time.NewTimer(syncRetryInterval)
		select {
		case <-stop.Done():
			pause.Stop()
			return results
		case <-ctx.Done():
			pause.Stop()
			return results
		case <-pause.C:
		}
	}
}

func collectFalPart(ctx context.Context, p *project.Project, client *providers.Client, poll falPoll) falCollection {
	result := falCollection{falPoll: poll}
	sub, err := p.PrepareFalPoll(poll.ref)
	if err != nil {
		result.issue = recoveryDiagnostic(err)
		return result
	}
	result.attempt = sub.SpendAttempt
	if sub.Status != "queued" {
		return result
	}
	data, waiting, failure := client.PollFal(ctx, sub.RequestID)
	if waiting {
		result.retryable = true
		return result
	}
	if failure != nil {
		return handleFalResultFailure(p, sub, result, failure)
	}
	_, attempt, err := p.AcceptProviderDelivery(sub, data, nil)
	if errors.Is(err, project.ErrSubmissionAudio) {
		return handleFalResultFailure(p, sub, result, &providers.Failure{
			Code: "FAL_INVALID_AUDIO", Message: err.Error(),
		})
	}
	if err != nil {
		result.issue = recoveryDiagnostic(err)
		return result
	}
	result.attempt = attempt
	return result
}

func handleFalResultFailure(p *project.Project, sub project.ProviderSubmission, result falCollection, failure *providers.Failure) falCollection {
	result.issue = providerReadDiagnostic(failure, "Check the fal request and run cue sync again.")
	status := failure.HTTPStatus
	// The provider distinguishes a result read from a status read or media
	// download. A conflicting result must not mark the retained job complete.
	completed := false
	if failure.JobCompleted {
		switch failure.Code {
		case "FAL_RESPONSE_FAILED", "FAL_INVALID_MEDIA_URL", "FAL_RESPONSE_TOO_LARGE":
			completed = true
		case "FAL_INVALID_RESPONSE":
			completed = failure.Message != "The fal result identifies a different request."
		}
	}
	if completed || failure.Code == "FAL_INVALID_AUDIO" || failure.Code == "FAL_AUDIO_TOO_LARGE" {
		refused := completed && failure.Code == "FAL_RESPONSE_FAILED" &&
			(status == http.StatusBadRequest || status == http.StatusUnprocessableEntity)
		_, attempt, err := p.RecordFalResultFailure(sub, failure.Code, status, refused)
		if err != nil {
			result.issue = recoveryDiagnostic(err)
			return result
		}
		result.attempt = attempt
		if attempt.Status == "ready" {
			result.issue = nil
		}
	}
	if result.attempt.Status == "queued" {
		switch failure.Code {
		case "FAL_TIMEOUT", "FAL_INTERRUPTED", "FAL_UNAVAILABLE":
			result.retryable = true
		case "FAL_RESPONSE_FAILED":
			result.retryable = status == http.StatusNotFound || status == http.StatusTooManyRequests || status >= 500
		}
	}
	return result
}
