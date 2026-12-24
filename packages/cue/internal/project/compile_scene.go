package project

import (
	"database/sql"
	"errors"
	"math"
	"strings"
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
	case seedScene:
		digests := make([]string, 0, len(r.References))
		for _, ref := range r.References {
			digests = append(digests, ref.Digest)
		}
		return fingerprint(r.Via, route.Supplier, r.Model, r.Prompt, digests)
	case drama:
		return fingerprint(r.Via, route.Supplier, r.Model, r.Turns)
	case seedAudition:
		return fingerprint(seedAudition, r.Via, route.Supplier, r.Model, r.Prompt)
	case seedSound:
		return fingerprint(route, r.Prompt)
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
	IncludeAudio bool
	Check        func() error
	DebitFrames  func(int64) error
	references   map[string]bool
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
	readings, err := v.tx.pronunciations()
	if err != nil {
		return nil, err
	}
	return v.compileRequests(scene.Scene, strategy, compileReadings(readings), options)
}

func (v *Inspection) compileRequests(scene Scene, strategy Strategy, readings readingMatcher, options CompileOptions) ([]CompiledRequest, error) {
	route := strategy.Performance
	switch {
	case strategy.Layout == integratedLayout && route.Adapter == seedScene:
		return v.compileSeedScene(scene, route, readings, options)
	case strategy.Layout == layeredLayout && route.Adapter == drama:
		return v.compileLayeredScene(scene, strategy, readings, options.Check)
	default:
		return nil, sceneProblem(ErrCompileStrategy, strings.TrimPrefix(scene.Ref, ScenePrefix), "select an integrated Seed or layered Drama strategy")
	}
}

// A blocked generation request does not prevent inspecting local audio or
// reporting the other jobs that were able to compile.
func isCompileBlocker(err error) bool {
	return errors.Is(err, ErrSeedDirection) || errors.Is(err, ErrDramaDirection) ||
		errors.Is(err, ErrFishIDRequired) || errors.Is(err, ErrGenerationReferenceRequired) ||
		errors.Is(err, ErrInvalidGenerationReference) || errors.Is(err, ErrCompileStrategy) ||
		errors.Is(err, ErrVoiceMissing)
}

func (v *Inspection) compileStrategy() (Strategy, error) {
	if v.edits != nil && v.edits.strategy != "" {
		return v.tx.strategy(v.edits.strategy)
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
