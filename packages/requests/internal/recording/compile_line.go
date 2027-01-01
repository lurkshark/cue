package recording

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
)

func CompileLine(cue Cue, voice Voice, readings dialogue.Readings, strategy Strategy, mode LineMode) (Request, error) {
	if mode != Audition && mode != LineTest {
		return Request{}, fmt.Errorf("unknown line mode %q", mode)
	}
	if strategy != (Strategy{}) {
		if err := ValidateStrategy(strategy); err != nil {
			return Request{}, err
		}
	}
	route := defaultSeedRoute()
	switch {
	case strategy.Layout == Integrated:
		route = strategy.Performance
	case strategy.SFX != nil:
		route = *strategy.SFX
	case strategy.Ambience != nil:
		route = *strategy.Ambience
	}
	route.Adapter = string(mode)
	var request Request
	var prompt []string
	if mode == LineTest {
		slot := seedSlot(1)
		subject := voice.ID
		if subject == "" {
			subject = voiceSubject(cue)
		}
		request.addReference(voice, subject, slot)
		prompt = append(prompt, slot+":")
	}
	line, err := renderLine(cue, readings)
	if err != nil {
		request.blockDirection(cue.ID, err.Error())
	} else {
		if direction := actingTag(voice.Direction); direction != "" {
			if !plainUTF8(direction) || hasAngleMarkup(direction) || !dialogue.PreservesSpeech(direction, "") {
				request.blockDirection(cue.ID, "use plain text for the voice direction")
			} else {
				prompt = append(prompt, direction)
			}
		}
		prompt = append(prompt, seedLineText(line))
		request.Prompt = strings.Join(prompt, " ")
		request.Estimate = seedEstimate(spokenDuration(line.Spoken))
	}
	return request.withIdentity(string(mode), route), nil
}
