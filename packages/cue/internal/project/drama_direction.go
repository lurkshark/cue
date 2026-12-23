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
	route := strategy.Performance
	deliveries := scene.deliveries()
	voices := make(map[string]Voice)
	var turns []DramaTurn
	requests := make([]CompiledRequest, 1)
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
			if soundRoute := strategy.soundRoute(cue.Kind); soundRoute.Adapter == seedSound {
				requests = append(requests, compileSeedSound(cue, soundRoute))
			}
			continue
		}
		voice, ok := voices[cue.Voice]
		if !ok {
			var err error
			voice, err = v.Voice(cue.Voice)
			if err != nil {
				return nil, sceneProblem(err, cue.Voice, "choose an existing voice card")
			}
			if strings.TrimSpace(voice.FishID) == "" {
				return nil, sceneProblem(ErrFishIDRequired, cue.Voice, "set fish_id on the speaking voice card")
			}
			voices[cue.Voice] = voice
		}
		text, err := renderDramaTurn(cue, voice.Direction, deliveries[cue.ID], route.Template, readings)
		if err != nil {
			return nil, err
		}
		turns = append(turns, DramaTurn{Voice: voice.FishID, Text: text})
	}
	requests[0] = CompiledRequest{
		RequestSummary: RequestSummary{
			Job:           performanceJob,
			RequestDigest: fingerprint(route.Via, route.Supplier, route.Model, turns),
		},
		Via: route.Via, Model: route.Model, Turns: turns,
	}
	return requests, nil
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
