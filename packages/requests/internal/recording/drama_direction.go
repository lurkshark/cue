package recording

import (
	"strings"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
)

func compileDrama(scene Scene, voices map[string]Voice, readings dialogue.Readings, route Route) Request {
	var request Request
	var foregroundStart int64
	canEstimate := true
	missing := make(map[string]bool)
	for _, cue := range scene.Cues {
		if cue.Kind == Music {
			continue
		}
		if message := validateCueTiming(cue, &foregroundStart); message != "" {
			request.blockDirection(cue.ID, message)
		}
		if cue.Kind != Dialogue {
			continue
		}
		voice := voices[cue.Voice]
		providerID := voice.ProviderVoiceID
		if strings.TrimSpace(providerID) == "" && !missing[voiceSubject(cue)] {
			subject := voiceSubject(cue)
			missing[subject] = true
			request.Blockers = append(request.Blockers, Blocker{
				Code: MissingProviderVoiceID, Subject: subject,
				Message: "Assign a Fish Audio voice ID for " + subject + ".",
			})
		}
		line, err := renderLine(cue, readings)
		if err != nil {
			request.blockDirection(cue.ID, err.Error())
			canEstimate = false
			continue
		}
		text := strings.NewReplacer(
			"{{direction}}", actingTag(voice.Direction),
			"{{delivery}}", actingTag(line.Instruction),
			"{{reading}}", line.Directed,
		).Replace(route.Template)
		if !plainUTF8(text) || hasAngleMarkup(text) || !dialogue.PreservesSpeech(text, line.Directed) {
			request.blockDirection(cue.ID, "keep direction in well-formed bracketed tags and the reading outside the tags")
			canEstimate = false
			continue
		}
		request.Turns = append(request.Turns, providers.Turn{Voice: providerID, Text: text})
	}
	if canEstimate {
		request.Estimate = dramaEstimate(request.Turns)
		if request.Estimate == nil {
			request.blockDirection(scene.ID, "the directed text exceeds the supported price range")
		}
	}
	return request.withIdentity(PerformanceJob, route)
}
