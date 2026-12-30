package project

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	RecordingQuotePrefix   = "q_"
	recordingQuoteLifetime = time.Hour
)

type RecordingQuoteSummary struct {
	*LineTestSummary
	*RoleAuditionText
	Job            string             `json:"job"`
	Model          string             `json:"model"`
	Provider       string             `json:"provider"`
	Basis          string             `json:"basis,omitempty"`
	DurationMS     int64              `json:"duration_ms,omitempty"`
	UTF8Bytes      int64              `json:"utf8_bytes,omitempty"`
	References     []ReferenceSummary `json:"references"`
	RequestDigest  string             `json:"request_digest,omitempty"`
	RequestTake    string             `json:"request_take,omitempty"`
	EstimateMicros *int64             `json:"estimate_micros,omitempty"`
	ReserveMicros  *int64             `json:"reserve_micros,omitempty"`
	UnknownRate    bool               `json:"unknown_rate,omitempty"`
	Action         string             `json:"action"`
	Attempt        string             `json:"attempt,omitempty"`
	Quote          string             `json:"quote,omitempty"`
	ExpiresAt      *int64             `json:"expires_at,omitempty"`
	Applicability  string             `json:"applicability,omitempty"`
	Reason         string             `json:"reason,omitempty"`
	Guidance       string             `json:"guidance,omitempty"`
}

type RecordingEstimate struct {
	Scene             string                  `json:"scene"`
	RatePreset        string                  `json:"rate_preset"`
	Jobs              []RecordingQuoteSummary `json:"jobs"`
	NewEstimateMicros int64                   `json:"new_estimate_micros"`
	NewReserveMicros  int64                   `json:"new_reserve_micros"`
}

func (v *Inspection) EstimateRecordings(id string, now time.Time, unknownRate bool) (RecordingEstimate, []RecordingQuote, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	if scene.Retired {
		return RecordingEstimate{}, nil, sceneProblem(ErrSceneRetired, id, "restore the scene before estimating recordings")
	}
	strategy, err := v.compileStrategy()
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	entries, err := v.tx.pronunciations()
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	readings := compileReadings(entries)

	performance := RecordingQuoteSummary{
		Job: performanceJob, Model: strategy.Performance.Model, Provider: strategy.Performance.Via,
		References: []ReferenceSummary{},
	}
	var requests []CompiledRequest
	var blocker error
	if scene.Draft {
		blocker = sceneProblem(ErrSceneDraft, id, "finish adaptation and mark the scene ready")
	} else {
		requests, blocker = v.compileRequests(scene.Scene, strategy, readings, CompileOptions{})
		if blocker != nil && !isCompileBlocker(blocker) {
			return RecordingEstimate{}, nil, blocker
		}
	}
	estimate := RecordingEstimate{Scene: scene.Ref, RatePreset: historicalRatePreset}
	if blocker != nil {
		performance.Guidance = strategy.Performance.supplierWarning()
		performance.Action, performance.Reason = "blocked", blocker.Error()
		if reason := strategy.Performance.voiceBlocker(scene.Scene.speakingVoices()); reason != "" {
			performance.Reason = reason
		}
		price, priceErr := v.forecastPerformance(scene.Scene, strategy.Performance, readings)
		performance.setPrice(price, priceErr)
		estimate.Jobs = append(estimate.Jobs, performance)
	}
	if scene.Draft {
		for _, cue := range scene.Cues {
			route := strategy.soundRoute(cue.Kind)
			if route.Adapter != seedSound {
				continue
			}
			row := RecordingQuoteSummary{
				Job: cue.ID, Model: route.Model, Provider: route.Via, References: []ReferenceSummary{},
				Action: "blocked", Reason: blocker.Error(), Guidance: route.supplierWarning(),
			}
			price, priceErr := forecastSeedDuration(cue.ID, cue.DurationMS)
			row.setPrice(price, priceErr)
			estimate.Jobs = append(estimate.Jobs, row)
		}
		return estimate, nil, nil
	}

	selections, err := v.tx.rawSelections()
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	integrity := make(map[string]string)
	seen := make(map[string]string, len(requests))
	var quotes []RecordingQuote
	for _, request := range requests {
		row := summarizeQuote(request)
		if pending, duplicate := seen[request.RequestDigest]; pending != "" {
			row.Action, row.Attempt = "pending", pending
		} else if duplicate {
			row.Action = "duplicate"
		} else {
			if row.Action == "record" {
				if err := v.checkQuoteReuse(id, request, selections[id], integrity, &row, CompileOptions{}); err != nil {
					return RecordingEstimate{}, nil, err
				}
			}
			if err := v.checkOrderAvailability(request, &row); err != nil {
				return RecordingEstimate{}, nil, err
			}
			if row.Action == "record" {
				if unknownRate {
					row.UnknownRate = true
					row.EstimateMicros, row.ReserveMicros = nil, nil
					row.Reason = "No usable provider rate was supplied."
				} else if *row.EstimateMicros > math.MaxInt64-estimate.NewEstimateMicros ||
					*row.ReserveMicros > math.MaxInt64-estimate.NewReserveMicros {
					return RecordingEstimate{}, nil, sceneProblem(ErrScriptForecastRange, id, "shorten the new recording jobs to bring the scene subtotal into range")
				} else {
					estimate.NewEstimateMicros += *row.EstimateMicros
					estimate.NewReserveMicros += *row.ReserveMicros
				}
				quote, err := v.freezeRecordingQuote(id, request, row, now)
				if err != nil {
					return RecordingEstimate{}, nil, err
				}
				quotes = append(quotes, quote)
				row = quote.Summary()
			}
		}
		seen[request.RequestDigest] = row.Attempt
		estimate.Jobs = append(estimate.Jobs, row)
	}
	return estimate, quotes, nil
}

// PrepareRecordingQuote compares an immutable hosted request with the starting
// committed snapshot, regardless of subsequent changes in the working copy.
func (v *Inspection) PrepareRecordingQuote(id string, request CompiledRequest, options CompileOptions, now time.Time) (RecordingQuote, error) {
	row := summarizeQuote(request)
	matches, err := v.matchesQuoteRequest(id, request, row, options)
	if err != nil {
		return RecordingQuote{}, err
	}
	if !matches {
		row.checkVoiceLimit(request.route)
		row.Applicability = "preview_only"
		if request.audition != nil {
			row.Guidance = strings.TrimSpace(row.Guidance + " Commit the intended line and direction, then prepare a new audition quote.")
		} else {
			row.Guidance = strings.TrimSpace(row.Guidance + " Commit the intended request inputs, then refresh with cue estimate " + ScenePrefix + id + ".")
		}
		return RecordingQuote{summary: row}, nil
	}
	if row.Action != "record" {
		return RecordingQuote{summary: row}, nil
	}
	if request.audition != nil {
		return v.freezeRecordingQuote(id, request, row, now)
	}
	selections, err := v.tx.rawSelections()
	if err != nil {
		return RecordingQuote{}, err
	}
	if err := v.checkQuoteReuse(id, request, selections[id], make(map[string]string), &row, options); err != nil {
		return RecordingQuote{}, err
	}
	if err := v.checkOrderAvailability(request, &row); err != nil {
		return RecordingQuote{}, err
	}
	if row.Action != "record" {
		return RecordingQuote{summary: row}, nil
	}
	return v.freezeRecordingQuote(id, request, row, now)
}

func summarizeQuote(request CompiledRequest) RecordingQuoteSummary {
	row := RecordingQuoteSummary{
		Job: request.Job, Model: request.Model, Provider: request.Via, References: request.referenceSummaries(),
		RequestDigest: request.RequestDigest, Action: "record", Guidance: strings.TrimSpace(request.guidance + " " + request.route.supplierWarning()),
		RoleAuditionText: request.audition.roleText(),
	}
	var price scriptForecastJob
	var err error
	if request.route.Adapter == drama {
		price, err = forecastDramaTurns(request.Job, request.Turns)
	} else {
		price, err = forecastSeedDuration(request.Job, request.durationMS)
	}
	row.setPrice(price, err)
	if err != nil {
		row.Action, row.Reason = "unpriced", err.Error()
	}
	return row
}

func (row *RecordingQuoteSummary) setPrice(price scriptForecastJob, err error) {
	row.Basis, row.DurationMS, row.UTF8Bytes = price.Basis, price.DurationMS, price.UTF8Bytes
	if err == nil {
		row.EstimateMicros, row.ReserveMicros = &price.EstimateMicros, &price.ReserveMicros
	}
}

// A limit on new orders must not hide an existing take or an outstanding request.
func (v *Inspection) checkOrderAvailability(request CompiledRequest, row *RecordingQuoteSummary) error {
	if row.Action == "reuse" {
		return nil
	}
	attempt, err := v.blockingRequestAttempt(request.Via, request.RequestDigest)
	if err != nil {
		return err
	}
	if attempt.Ref != "" && attempt.Status != "ready" && attempt.Take == "" {
		row.Action, row.Attempt = "pending", attempt.Ref
	} else {
		row.checkVoiceLimit(request.route)
	}
	return nil
}

func (row *RecordingQuoteSummary) checkVoiceLimit(route strategyRoute) {
	if route.Adapter != seedScene {
		return
	}
	voices := make([]string, len(row.References))
	for i, ref := range row.References {
		voices[i] = ref.Voice
	}
	if reason := route.voiceBlocker(voices); reason != "" {
		row.Action, row.Reason = "blocked", reason
	}
}

func (v *Inspection) checkQuoteReuse(id string, request CompiledRequest, selected map[string]string, integrity map[string]string, row *RecordingQuoteSummary, options CompileOptions) error {
	reuse, err := v.inspectRequestReuse(id, selected[request.Job], request, integrity, true, options)
	if err != nil {
		return err
	}
	if reuse.RequestStatus == requestMatched {
		row.Action, row.RequestTake = "reuse", reuse.RequestTake
	}
	return nil
}

func (v *Inspection) matchesQuoteRequest(id string, frozen CompiledRequest, quoted RecordingQuoteSummary, options CompileOptions) (bool, error) {
	request, err := v.currentQuoteRequest(id, frozen, options)
	if isQuoteInputBlocker(err) {
		return false, nil
	}
	return matchesQuotedInputs(request, quoted), err
}

func isQuoteInputBlocker(err error) bool {
	return isCompileBlocker(err) || errors.Is(err, ErrAuditionLine) || errors.Is(err, ErrTestTermMissing) ||
		errors.Is(err, ErrTestTermAmbiguous) || errors.Is(err, ErrSceneMissing) ||
		errors.Is(err, ErrSceneDraft) || errors.Is(err, ErrSceneRetired) || errors.Is(err, ErrBriefMissing) ||
		errors.Is(err, ErrVoiceMissing)
}

func matchesQuotedInputs(request CompiledRequest, quoted RecordingQuoteSummary) bool {
	return request.RequestDigest == quoted.RequestDigest && slices.Equal(request.referenceSummaries(), quoted.References)
}

func (v *Inspection) currentQuoteRequest(id string, frozen CompiledRequest, options CompileOptions) (CompiledRequest, error) {
	if frozen.audition != nil {
		if frozen.route.Adapter == seedLineTest {
			request, _, err := v.compileLineTest(id, frozen.audition.Cue, frozen.audition.Term, options)
			return request, err
		}
		if source := frozen.audition; source.Role != nil {
			var direction *string
			if source.Direction != "" {
				direction = &source.Direction
			}
			return v.CompileRoleAudition(source.Voice, source.Canonical, direction)
		}
		return v.CompileAudition(id, *frozen.audition)
	}
	requests, err := v.CompileScene(id, options)
	for _, request := range requests {
		if request.Job == frozen.Job {
			return request, nil
		}
	}
	return CompiledRequest{}, err
}
