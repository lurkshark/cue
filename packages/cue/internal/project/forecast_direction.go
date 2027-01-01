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

func (v *Inspection) forecastDramaPerformance(scene Scene, template string, readings readingMatcher) ([]DramaTurn, error) {
	deliveries := scene.deliveries()
	voices := make(map[string]Voice)
	var turns []DramaTurn
	var foregroundStart int64
	for _, cue := range scene.Cues {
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
		if !ok && cue.Voice != "" {
			var err error
			voice, err = v.Voice(cue.Voice)
			if err != nil {
				return nil, sceneProblem(err, cue.Voice, "choose an existing voice card")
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
