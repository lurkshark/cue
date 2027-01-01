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
	Scene      string                  `json:"scene"`
	RatePreset string                  `json:"rate_preset"`
	Jobs       []RecordingQuoteSummary `json:"jobs"`
	recordingCost
}

type recordingCost struct {
	NewEstimateMicros int64 `json:"new_estimate_micros"`
	NewReserveMicros  int64 `json:"new_reserve_micros"`
}

func (cost *recordingCost) add(row RecordingQuoteSummary) bool {
	if *row.EstimateMicros > math.MaxInt64-cost.NewEstimateMicros || *row.ReserveMicros > math.MaxInt64-cost.NewReserveMicros {
		return false
	}
	cost.NewEstimateMicros += *row.EstimateMicros
	cost.NewReserveMicros += *row.ReserveMicros
	return true
}

func (v *Inspection) sceneForEstimate(id string) (InspectionScene, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return InspectionScene{}, err
	}
	if scene.Retired {
		return InspectionScene{}, sceneProblem(ErrSceneRetired, id, "restore the scene before estimating recordings")
	}
	return scene, nil
}

func (v *Inspection) EstimateRecordings(id string, now time.Time, unknownRate bool) (RecordingEstimate, []RecordingQuote, error) {
	scene, err := v.sceneForEstimate(id)
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	estimator, err := v.recordingEstimator(CompileOptions{})
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	estimate := RecordingEstimate{Scene: scene.Ref, RatePreset: historicalRatePreset}
	var quotes []RecordingQuote
	err = estimator.visitScene(scene, func(job estimatedRecordingJob) error {
		row := job.summary
		if row.Action == "record" {
			if unknownRate {
				row.UnknownRate = true
				row.EstimateMicros, row.ReserveMicros = nil, nil
				row.Reason = "No usable provider rate was supplied."
			} else if !estimate.recordingCost.add(row) {
				return sceneProblem(ErrScriptForecastRange, id, "shorten the new recording jobs to bring the scene subtotal into range")
			}
			quote, err := v.freezeRecordingQuote(id, job.request, row, now)
			if err != nil {
				return err
			}
			quotes = append(quotes, quote)
			row = quote.Summary()
		}
		estimate.Jobs = append(estimate.Jobs, row)
		return nil
	})
	if err != nil {
		return RecordingEstimate{}, nil, err
	}
	return estimate, quotes, nil
}

type recordingEstimator struct {
	view       *Inspection
	strategy   Strategy
	readings   readingMatcher
	options    CompileOptions
	selections map[string]map[string]string
	integrity  map[string]string
}

func (v *Inspection) recordingEstimator(options CompileOptions) (*recordingEstimator, error) {
	strategy, err := v.compileStrategy()
	if err != nil {
		return nil, err
	}
	entries, err := v.tx.pronunciations()
	if err != nil {
		return nil, err
	}
	return &recordingEstimator{
		view: v, strategy: strategy, readings: compileReadings(entries), options: options,
		integrity: make(map[string]string),
	}, nil
}

type estimatedRecordingJob struct {
	summary RecordingQuoteSummary
	request CompiledRequest
	blocker recordingBlocker
}

func (e *recordingEstimator) visitScene(scene InspectionScene, visit func(estimatedRecordingJob) error) error {
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	strategy := e.strategy
	performance := RecordingQuoteSummary{
		Job: performanceJob, Model: strategy.Performance.Model, Provider: strategy.Performance.Via,
		References: []ReferenceSummary{},
	}
	var requests []CompiledRequest
	var blocker error
	if scene.Draft {
		blocker = sceneProblem(ErrSceneDraft, id, "finish adaptation and mark the scene ready")
	} else {
		requests, blocker = e.view.compileRequests(scene.Scene, strategy, e.readings, e.options)
		if blocker != nil && !isCompileBlocker(blocker) {
			return blocker
		}
	}
	var blockedBy recordingBlocker
	if blocker != nil {
		blockedBy = identifyRecordingBlocker(blocker)
		performanceBlocker := blockedBy
		performance.Guidance = strategy.Performance.supplierWarning()
		if strategy.Layout == "" {
			performance.Guidance = "Complete setup to select a recording strategy."
		}
		performance.Action, performance.Reason = "blocked", blocker.Error()
		if reason := strategy.Performance.voiceBlocker(scene.Scene.speakingVoices()); reason != "" {
			performance.Reason = reason
			performanceBlocker = voiceLimitBlocker(strategy.Performance)
		}
		price, priceErr := e.view.forecastPerformance(scene.Scene, strategy.Performance, e.readings)
		performance.setPrice(price, priceErr)
		if err := visit(estimatedRecordingJob{summary: performance, blocker: performanceBlocker}); err != nil {
			return err
		}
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
			if err := visit(estimatedRecordingJob{summary: row, blocker: blockedBy}); err != nil {
				return err
			}
		}
		return nil
	}

	if e.selections == nil {
		selections, err := e.view.tx.rawSelections()
		if err != nil {
			return err
		}
		e.selections = selections
	}
	seen := make(map[string]string, len(requests))
	for _, request := range requests {
		row := summarizeQuote(request)
		if pending, duplicate := seen[request.RequestDigest]; pending != "" {
			row.Action, row.Attempt = "pending", pending
		} else if duplicate {
			row.Action = "duplicate"
		} else {
			if row.Action == "record" {
				if err := e.view.checkQuoteReuse(id, request, e.selections[id], e.integrity, &row, e.options); err != nil {
					return err
				}
			}
			if err := e.view.checkOrderAvailability(request, &row); err != nil {
				return err
			}
		}
		seen[request.RequestDigest] = row.Attempt
		job := estimatedRecordingJob{summary: row, request: request}
		if row.Action == "blocked" {
			job.blocker = voiceLimitBlocker(request.route)
		}
		if err := visit(job); err != nil {
			return err
		}
	}
	return nil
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
			row.Guidance = strings.TrimSpace(row.Guidance + " Commit the intended request inputs, then prepare a new quote for " + ScenePrefix + id + ".")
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
			request, _, err := v.compileVoiceLineTest(id, frozen.audition.Cue, frozen.audition.Voice, frozen.audition.Term, options)
			return request, err
		}
		if source := frozen.audition; source.Role != nil {
			var direction *string
			if source.Direction != "" {
				direction = &source.Direction
			}
			return v.productionAudition(source.Voice, source.Canonical, source.InputScene, source.InputCue, direction)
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
