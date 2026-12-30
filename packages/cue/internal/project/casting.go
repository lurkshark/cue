package project

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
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
	Cue       string
	Direction string
	Voice     string
	Canonical string `json:",omitempty"`
	Term      string `json:",omitempty"`
}

func (v *Inspection) CompileAudition(sceneID string, source AuditionSource) (CompiledRequest, error) {
	scene, err := v.Scene(sceneID)
	if err != nil {
		return CompiledRequest{}, err
	}
	if scene.Retired {
		return CompiledRequest{}, sceneProblem(ErrSceneRetired, sceneID, "restore the scene before quoting an audition")
	}
	fail := func(reason string) (CompiledRequest, error) {
		return CompiledRequest{}, sceneProblem(ErrAuditionLine, source.Cue, reason)
	}
	i, err := dialogueIndex(scene.Scene, source.Cue)
	if err != nil {
		return fail("choose a dialogue line in " + scene.Ref)
	}
	direction := source.Direction
	if source.Voice != "" {
		voice, err := v.Voice(source.Voice)
		if err != nil {
			return CompiledRequest{}, err
		}
		direction = voice.Direction
	}
	if strings.TrimSpace(direction) == "" || !utf8.ValidString(direction) || strings.ContainsRune(direction, 0) {
		return fail("provide a nonblank direction for the audition line")
	}
	entries, err := v.tx.pronunciations()
	if err != nil {
		return CompiledRequest{}, err
	}
	line, _, err := seedReading(scene.Cues[i], "", compileReadings(entries))
	if err != nil {
		return fail(err.Error())
	}
	words := len(transcriptWords(line, 0))
	if words == 0 || words > 25 {
		return fail("choose a line that reads as 1–25 spoken words after pronunciation. For a reference, choose a varied 6–20 word line")
	}

	source.Canonical = scene.Cues[i].Text
	prompt := fmt.Sprintf("Create one dry reading in a new original voice. Use no music, effects, or ambience. Speak only the dialogue below, once.\nVoice direction: %s\nDialogue: %s", direction, line)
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

func (v *Inspection) compileSample(request CompiledRequest, job, adapter string) (CompiledRequest, error) {
	strategy, err := v.compileStrategy()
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
	route.Adapter, route.Template = adapter, ""
	return request.withIdentity(job, route), nil
}
