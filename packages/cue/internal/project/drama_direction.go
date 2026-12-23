package project

import (
	"errors"
	"strings"
)

var (
	ErrDramaDirection = errors.New("invalid Drama direction")
	ErrFishIDRequired = errors.New("Fish Audio voice ID required")
)

type DramaTurn struct {
	Voice string `json:"voice"`
	Text  string `json:"text"`
}

func (v *Inspection) compileLayeredScene(scene Scene, strategy Strategy, readings readingMatcher, check func() error) ([]CompiledRequest, error) {
	performance, err := v.compileDramaPerformance(scene, strategy.Performance, readings, check)
	var requests []CompiledRequest
	if err == nil {
		requests = append(requests, performance)
	} else if !isCompileBlocker(err) {
		return nil, err
	}
	for _, cue := range scene.Cues {
		if check != nil {
			if err := check(); err != nil {
				return nil, err
			}
		}
		if route := strategy.soundRoute(cue.Kind); route.Adapter == seedSound {
			requests = append(requests, compileSeedSound(cue, route))
		}
	}
	return requests, err
}

func (v *Inspection) compileDramaPerformance(scene Scene, route strategyRoute, readings readingMatcher, check func() error) (CompiledRequest, error) {
	turns, err := v.directDramaPerformance(scene, route.Template, readings, check, true)
	if err != nil {
		return CompiledRequest{}, err
	}
	return CompiledRequest{Turns: turns}.withIdentity(performanceJob, route), nil
}

func (v *Inspection) directDramaPerformance(scene Scene, template string, readings readingMatcher, check func() error, requireFishID bool) ([]DramaTurn, error) {
	deliveries := scene.deliveries()
	voices := make(map[string]Voice)
	var turns []DramaTurn
	var foregroundStart int64
	for _, cue := range scene.Cues {
		if check != nil {
			if err := check(); err != nil {
				return nil, err
			}
		}
		if cue.Kind == "music" {
			continue
		}
		if err := validateCueTiming(cue, &foregroundStart, ErrDramaDirection); err != nil {
			return nil, err
		}
		if cue.Kind != "dialogue" {
			continue
		}
		voice, ok := voices[cue.Voice]
		if !ok && (cue.Voice != "" || requireFishID) {
			var err error
			voice, err = v.Voice(cue.Voice)
			if err != nil {
				return nil, sceneProblem(err, cue.Voice, "choose an existing voice card")
			}
			if requireFishID && strings.TrimSpace(voice.FishID) == "" {
				return nil, sceneProblem(ErrFishIDRequired, cue.Voice, "set fish_id on the speaking voice card")
			}
			voices[cue.Voice] = voice
		}
		text, err := renderDramaTurn(cue, voice.Direction, deliveries[cue.ID], template, readings)
		if err != nil {
			return nil, err
		}
		turns = append(turns, DramaTurn{Voice: voice.FishID, Text: text})
	}
	return turns, nil
}

func renderDramaTurn(cue Cue, direction, delivery, template string, readings readingMatcher) (string, error) {
	directed, reason := projectDirectedLine(cue.Text, delivery)
	if reason != "" {
		return "", sceneProblem(ErrDramaDirection, cue.ID, reason)
	}
	reading, blocked := readings.render(directed.source, directed.speech)
	if blocked != "" {
		return "", sceneProblem(ErrDramaDirection, cue.ID, blocked)
	}
	text := strings.NewReplacer(
		"{{direction}}", dramaActingTag(direction),
		"{{delivery}}", dramaActingTag(directed.instruction),
		"{{reading}}", reading,
	).Replace(template)
	spoken := projectSpeech(text)
	expected := projectSpeech(reading).text
	if spoken.malformed || strings.TrimSpace(spoken.text) != strings.TrimSpace(expected) {
		return "", sceneProblem(ErrDramaDirection, cue.ID, "keep direction in well-formed bracketed tags and put the reading outside the tags")
	}
	return text, nil
}

func dramaActingTag(instruction string) string {
	if instruction == "" {
		return ""
	}
	return "[" + strings.Join(strings.Fields(instruction), " ") + "]"
}
