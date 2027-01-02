package project

import (
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests"
)

var ErrCompileStrategy = errors.New("the selected strategy does not support request compilation")

type RequestSummary struct {
	Job           string `json:"job"`
	RequestDigest string `json:"request_digest"`
}

type RequestPrompt struct {
	Job        string             `json:"job"`
	Prompt     string             `json:"prompt,omitempty"`
	Turns      []DramaTurn        `json:"turns,omitempty"`
	References []ReferenceSummary `json:"references"`
}

type CompiledRequest struct {
	RequestSummary
	Via        string              `json:"via"`
	Model      string              `json:"model"`
	Prompt     string              `json:"prompt,omitempty"`
	Turns      []DramaTurn         `json:"turns,omitempty"`
	References []CompiledReference `json:"references"`
	route      strategyRoute
	durationMS int64
	audition   *AuditionSource
	guidance   string
	estimate   *requests.Estimate
	blockers   []requestBlocker
}

func (r CompiledRequest) withIdentity(job string, route strategyRoute) CompiledRequest {
	r.Job, r.Via, r.Model, r.route = job, route.Via, route.Model, route
	r.RequestDigest = r.digest(route)
	return r
}

func (r CompiledRequest) digest(route strategyRoute) string {
	switch route.Adapter {
	case seedLineTest:
		return fingerprint(seedLineTest, r.Via, route.Supplier, r.Model, r.Prompt, r.referenceSummaries())
	case seedScene, drama, seedSound:
		// Match the requests module's wire identity when verifying stored quotes
		// and receipts. Only attachment slots and digests enter the identity.
		type attachment struct{ Slot, Digest string }
		attachments := make([]attachment, 0, len(r.References))
		for _, ref := range r.References {
			attachments = append(attachments, attachment{ref.Slot, ref.Digest})
		}
		var turns []providers.Turn
		for _, turn := range r.Turns {
			turns = append(turns, providers.Turn(turn))
		}
		return fingerprint(route.Adapter, r.Via, r.Model, route.Supplier, r.Prompt, turns, attachments)
	case seedAudition:
		return fingerprint(seedAudition, r.Via, route.Supplier, r.Model, r.Prompt)
	default:
		return ""
	}
}

func RequestSummaries(requests []CompiledRequest) []RequestSummary {
	summaries := make([]RequestSummary, 0, len(requests))
	for _, request := range requests {
		summaries = append(summaries, request.RequestSummary)
	}
	return summaries
}

func (r CompiledRequest) PromptView() RequestPrompt {
	return RequestPrompt{Job: r.Job, Prompt: r.Prompt, Turns: r.Turns, References: r.referenceSummaries()}
}

func (r CompiledRequest) referenceSummaries() []ReferenceSummary {
	references := make([]ReferenceSummary, 0, len(r.References))
	for _, ref := range r.References {
		references = append(references, ref.ReferenceSummary)
	}
	return references
}

type CompileOptions struct {
	IncludeAudio  bool
	Check         func() error
	DebitFrames   func(int64) error
	references    map[string]bool
	observeAudio  func(audioAsset)
	matchExisting bool
}

// CompileScene uses the same snapshot for the script, route, voice cards,
// glossary and audio permissions. It has no provider or persistence effects.
func (v *Inspection) CompileScene(id string, options CompileOptions) ([]CompiledRequest, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return nil, err
	}
	switch {
	case scene.Retired:
		return nil, sceneProblem(ErrSceneRetired, id, "restore the scene before compiling its performance")
	case scene.Draft:
		return nil, sceneProblem(ErrSceneDraft, id, "finish adaptation and mark the scene ready first")
	}
	strategy, err := v.compileStrategy()
	if err != nil {
		return nil, err
	}
	readings, err := v.pronunciations()
	if err != nil {
		return nil, err
	}
	return v.compileRequests(scene.Scene, strategy, compileReadings(readings), options)
}

type requestBlocker struct {
	reason string
	err    error
}

func (v *Inspection) compileRequests(scene Scene, strategy Strategy, readings readingMatcher, options CompileOptions) ([]CompiledRequest, error) {
	all, err := v.sceneRequests(scene, strategy, readings, options, nil)
	if err != nil {
		return nil, err
	}
	var blocked error
	ready := make([]CompiledRequest, 0, len(all))
	for _, request := range all {
		index := slices.IndexFunc(request.blockers, func(blocker requestBlocker) bool {
			return !options.matchExisting || !errors.Is(blocker.err, ErrGenerationPermission)
		})
		switch {
		case index < 0:
			ready = append(ready, request)
		case blocked == nil:
			blocked = request.blockers[index].err
		}
	}
	return ready, blocked
}

func (v *Inspection) sceneRequests(scene Scene, strategy Strategy, readings readingMatcher, options CompileOptions, generationEdits map[string]stagedGenerationEdit) ([]CompiledRequest, error) {
	input := requests.Scene{ID: scene.Ref, Beat: scene.Beat, Notes: scene.Notes, Location: scene.Location, Exterior: scene.Exterior}
	deliveries := scene.deliveries()
	references := make(map[string]CompiledReference)
	type soundInput struct {
		route      strategyRoute
		durationMS int64
	}
	sounds := make(map[string]soundInput)
	referenceErrors := make(map[string]error)
	var voices []requests.Voice
	for _, id := range scene.speakingVoices() {
		voice, err := v.Voice(id)
		if err != nil && !errors.Is(err, ErrVoiceMissing) {
			return nil, err
		}
		inputVoice := requests.Voice{ID: id, Name: voice.Name, Direction: voice.Direction, ProviderVoiceID: voice.FishID}
		if strategy.Performance.Adapter == seedScene {
			// A staged renewal leaves the retained recording in the request.
			// A staged withdrawal or replacement removes the previous clip.
			if edit, staged := generationEdits[id]; !staged || edit.Renewal {
				ref, err := v.referenceForRequest(id, seedSlot(len(voices)+1), options, true)
				if ref.Digest != "" {
					references[id] = ref
					inputVoice.Generation = &requests.Clip{Digest: ref.Digest, Duration: time.Duration(ref.frames) * time.Second / media.StereoRate}
				}
				switch {
				case err == nil:
				case isCompileBlocker(err):
					referenceErrors[id] = err
				default:
					return nil, err
				}
			}
		}
		voices = append(voices, inputVoice)
	}
	for _, cue := range scene.Cues {
		if options.Check != nil {
			if err := options.Check(); err != nil {
				return nil, err
			}
		}
		if route := strategy.soundRoute(cue.Kind); route.Adapter != "" {
			sounds[cue.ID] = soundInput{route, cue.DurationMS}
		}
		input.Cues = append(input.Cues, requests.Cue{
			ID: cue.ID, Kind: cue.Kind, Voice: cue.Voice, Text: cue.Text, Delivery: deliveries[cue.ID],
			Description: cue.Description, DurationMS: cue.DurationMS, StartMS: cue.StartMS,
		})
	}
	var entries []requests.Reading
	for _, matches := range readings {
		for _, entry := range matches {
			entries = append(entries, requests.Reading{Term: entry.Term, Reading: entry.Reading})
		}
	}
	compiled, err := requests.CompileScene(input, voices, requests.CompileReadings(entries), strategy.requestDefinition())
	if err != nil {
		return nil, sceneProblem(ErrCompileStrategy, scene.Ref, err.Error())
	}
	result := make([]CompiledRequest, 0, len(compiled))
	for _, item := range compiled {
		route := strategy.Performance
		if item.Job != performanceJob {
			route = sounds[item.Job].route
		}
		request := CompiledRequest{
			RequestSummary: RequestSummary{Job: item.Job, RequestDigest: item.Digest},
			Via:            item.Provider, Model: item.Model, Prompt: item.Prompt, route: route, estimate: item.Estimate,
		}
		if item.Estimate != nil {
			request.durationMS = item.Estimate.DurationMS
		}
		for _, turn := range item.Turns {
			request.Turns = append(request.Turns, DramaTurn(turn))
		}
		for _, ref := range item.References {
			request.References = append(request.References, references[ref.Voice])
			if err := referenceErrors[ref.Voice]; err != nil {
				request.blockers = append(request.blockers, requestBlocker{err.Error(), err})
			}
		}
		for _, blocker := range item.Blockers {
			if route.Adapter == seedSound && item.Estimate == nil && strings.Contains(blocker.Message, "price range") {
				continue
			}
			reason := blocker.Message
			var cause error
			switch blocker.Code {
			case requests.MissingGenerationClip:
				reason = "Generation reference for " + blocker.Subject + ": " + reason
				cause = referenceErrors[blocker.Subject]
				if cause == nil {
					cause = sceneProblem(ErrGenerationReferenceRequired, blocker.Subject, reason)
				} else if errors.Is(cause, ErrInvalidGenerationReference) {
					reason = blocker.Subject + ": " + cause.Error()
				}
			case requests.MissingProviderVoiceID:
				cause = sceneProblem(ErrFishIDRequired, blocker.Subject, "set fish_id on the speaking voice card")
			default:
				kind := ErrSeedDirection
				if route.Adapter == drama {
					kind = ErrDramaDirection
				}
				cause = sceneProblem(kind, blocker.Subject, reason)
			}
			row := requestBlocker{reason, cause}
			if blocker.Code == requests.VoiceLimitExceeded {
				request.blockers = append([]requestBlocker{row}, request.blockers...)
			} else {
				request.blockers = append(request.blockers, row)
			}
		}
		if route.Adapter == seedSound && item.Estimate == nil {
			request.durationMS = sounds[item.Job].durationMS
		}
		result = append(result, request)
	}
	return result, nil
}

// A blocked generation request does not prevent inspecting local audio or
// reporting the other jobs that were able to compile.
func isCompileBlocker(err error) bool {
	return errors.Is(err, ErrSeedDirection) || errors.Is(err, ErrDramaDirection) ||
		errors.Is(err, ErrFishIDRequired) || errors.Is(err, ErrGenerationReferenceRequired) ||
		errors.Is(err, ErrGenerationPermission) || errors.Is(err, ErrInvalidGenerationReference) || errors.Is(err, ErrCompileStrategy) ||
		errors.Is(err, ErrVoiceMissing)
}

func (v *Inspection) compileStrategy() (Strategy, error) {
	if v.edits != nil && v.edits.strategy != "" {
		return v.strategy(v.edits.strategy)
	}
	strategy, err := v.tx.recordingStrategy()
	if errors.Is(err, sql.ErrNoRows) {
		return Strategy{}, ErrBriefMissing
	}
	return strategy, err
}

func validateCueTiming(cue Cue, foregroundStart *int64, invalidDirection error) error {
	if cue.StartMS == nil {
		return nil
	}
	start := *cue.StartMS
	if start > math.MaxInt64-cue.DurationMS {
		return sceneProblem(invalidDirection, cue.ID, "the cue end exceeds the supported timeline")
	}
	if cue.Kind != "ambience" {
		if start < *foregroundStart {
			return sceneProblem(invalidDirection, cue.ID, "the foreground start reverses cue order")
		}
		*foregroundStart = start
	}
	return nil
}
