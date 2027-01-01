package project

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/requests"
)

const (
	seedAudition = "seed-audition"
	auditionJob  = "audition"
	seedLineTest = "seed-line-test"
	lineTestJob  = "test-line"
	JobPrefix    = "job:"
)

var (
	ErrAuditionLine         = errors.New("invalid audition line")
	ErrAuditionJob          = errors.New("invalid audition job")
	ErrReferenceDuration    = errors.New("invalid reference duration")
	ErrGenerationPermission = errors.New("generation attachment requires explicit permission")
	ErrReferencePurpose     = errors.New("invalid reference purpose")
)

// AuditionSource identifies the local inputs to recheck when inspecting a quote.
// Only the rendered direction and line enter the model request.
type AuditionSource struct {
	Cue        string
	Direction  string
	Voice      string
	Canonical  string               `json:",omitempty"`
	Term       string               `json:",omitempty"`
	Role       *roleAuditionReading `json:",omitempty"`
	InputScene string               `json:",omitempty"`
	InputCue   string               `json:",omitempty"`
	LineTest   *LineTestSummary     `json:",omitempty"`
}

type roleAuditionReading struct {
	SpokenLine string
	Direction  string
}

type RoleAuditionText struct {
	Voice      string `json:"voice"`
	Line       string `json:"line"`
	SpokenLine string `json:"spoken_line"`
	Direction  string `json:"direction"`
}

func (source *AuditionSource) roleText() *RoleAuditionText {
	if source == nil || source.Role == nil {
		return nil
	}
	return &RoleAuditionText{source.Voice, source.Canonical, source.Role.SpokenLine, source.Role.Direction}
}

func (v *Inspection) CompileRoleAudition(id, line string, direction *string) (CompiledRequest, error) {
	voice, err := v.Voice(id)
	if err != nil {
		return CompiledRequest{}, err
	}
	source := AuditionSource{Voice: id, Role: &roleAuditionReading{}}
	readingDirection := voice.Direction
	if direction != nil {
		source.Direction, readingDirection = *direction, *direction
	}
	if strings.TrimSpace(line) == "" || !utf8.ValidString(line) || strings.ContainsRune(line, 0) {
		return CompiledRequest{}, sceneProblem(ErrAuditionLine, id, "provide nonblank UTF-8 audition text")
	}
	return v.compileAudition(Cue{ID: id, Text: line}, source, readingDirection)
}

func (v *Inspection) CompileAudition(sceneID string, source AuditionSource) (CompiledRequest, error) {
	scene, err := v.Scene(sceneID)
	if err != nil {
		return CompiledRequest{}, err
	}
	if scene.Retired {
		return CompiledRequest{}, sceneProblem(ErrSceneRetired, sceneID, "restore the scene before quoting an audition")
	}
	i, err := dialogueIndex(scene.Scene, source.Cue)
	if err != nil {
		return CompiledRequest{}, sceneProblem(ErrAuditionLine, source.Cue, "choose a dialogue line in "+scene.Ref)
	}
	direction := source.Direction
	if source.Voice != "" {
		voice, err := v.Voice(source.Voice)
		if err != nil {
			return CompiledRequest{}, err
		}
		direction = voice.Direction
	}
	return v.compileAudition(scene.Cues[i], source, direction)
}

func (v *Inspection) compileAudition(cue Cue, source AuditionSource, direction string) (CompiledRequest, error) {
	fail := func(reason string) (CompiledRequest, error) {
		return CompiledRequest{}, sceneProblem(ErrAuditionLine, cue.ID, reason)
	}
	if strings.TrimSpace(direction) == "" || !utf8.ValidString(direction) || strings.ContainsRune(direction, 0) {
		return fail("provide a nonblank direction for the audition line")
	}
	entries, err := v.pronunciations()
	if err != nil {
		return CompiledRequest{}, err
	}
	line, _, err := seedReading(cue, "", compileReadings(entries))
	if err != nil {
		return fail(err.Error())
	}
	words := len(transcriptWords(line, 0))
	if words == 0 || words > 25 {
		return fail("choose a line that reads as 1–25 spoken words after pronunciation. For a reference, choose a varied 6–20 word line")
	}

	source.Canonical = cue.Text
	if source.Role != nil {
		source.Role = &roleAuditionReading{SpokenLine: line, Direction: direction}
	}
	prompt := auditionPrompt(direction, line)
	guidance := "Generated duration can vary. A generation reference must be 2–30 seconds. Prefer a varied 6–20 word line."
	if words < 6 {
		guidance = "This short line risks a take under 2 seconds. Choose a varied 6–20 word line before buying an audition for a reference."
	} else if words > 20 {
		guidance = "A slow reading risks exceeding the 30-second reference limit. Choose a varied 6–20 word line before buying."
	}
	request := CompiledRequest{
		Prompt: prompt, References: []CompiledReference{}, audition: &source,
		durationMS: int64(words)*500 + 1000, guidance: guidance,
	}
	return v.compileSample(request, auditionJob, seedAudition)
}

func auditionPrompt(direction, line string) string {
	return fmt.Sprintf("Create one dry reading in a new original voice. Use no music, effects, or ambience. Speak only the dialogue below, once.\nVoice direction: %s\nDialogue: %s", direction, line)
}

func (v *Inspection) compileSample(request CompiledRequest, job, adapter string) (CompiledRequest, error) {
	strategy, err := v.compileStrategy()
	if errors.Is(err, ErrBriefMissing) && request.audition != nil && request.audition.Role != nil {
		id, lookupErr := v.tx.authoringStrategy()
		if lookupErr != nil {
			return CompiledRequest{}, lookupErr
		}
		if id != "" {
			strategy, err = v.tx.strategy(id)
		}
	}
	if err != nil && !errors.Is(err, ErrBriefMissing) {
		return CompiledRequest{}, err
	}
	route := strategy.Performance
	if route.Adapter != seedScene {
		// Drama needs a provider voice. Use the layered strategy's Seed route
		// for original voices, falling back to the bundled Seed route.
		route = strategyRoute{Via: openRouter, Model: seedModel, Supplier: seedCompany}
		for _, candidate := range []*strategyRoute{strategy.SFX, strategy.Ambience} {
			if candidate != nil {
				route = *candidate
				break
			}
		}
	}
	// Only the original strategy route identifies the production layout.
	request.guidance = strings.TrimSpace(request.guidance + " " + route.supplierWarning())
	price, err := forecastSeedDuration(job, request.durationMS)
	if err != nil {
		return CompiledRequest{}, err
	}
	request.estimate = &requests.Estimate{Basis: requests.DurationBasis, DurationMS: price.DurationMS, Micros: price.EstimateMicros}
	route.Adapter, route.Template = adapter, ""
	return request.withIdentity(job, route), nil
}
