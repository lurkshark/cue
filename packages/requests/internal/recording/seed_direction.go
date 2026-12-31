package recording

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
)

func compileSeedScene(scene Scene, voices map[string]Voice, readings dialogue.Readings, route Route) Request {
	var request Request
	var cast, timeline, speakers []string
	slots := make(map[string]string)
	var foregroundStart, totalMS, latestEndMS int64
	canEstimate := true
	for _, cue := range scene.Cues {
		if cue.Kind == Music {
			continue
		}
		duration := cueDuration(cue)
		var timing string
		if timingProblem := validateCueTiming(cue, &foregroundStart); timingProblem != "" {
			request.blockDirection(cue.ID, timingProblem)
			canEstimate = false
		} else {
			timing = seedCueTiming(cue, duration)
			if cue.StartMS != nil {
				latestEndMS = max(latestEndMS, *cue.StartMS+duration)
			}
		}
		var addedMS int64
		switch cue.Kind {
		case Dialogue:
			slot, seen := slots[cue.Voice]
			if !seen {
				voice := voices[cue.Voice]
				speakers = append(speakers, cue.Voice)
				slot = seedSlot(len(speakers))
				slots[cue.Voice] = slot
				name := voice.Name
				if name == "" {
					name = cue.Voice
				}
				cast = append(cast, fmt.Sprintf("%s %s: %s", slot, name, voice.Direction))
				request.addReference(voice, voiceSubject(cue), slot)
			}
			line, err := renderLine(cue, readings)
			if err != nil {
				request.blockDirection(cue.ID, err.Error())
				canEstimate = false
				continue
			}
			addedMS = spokenDuration(line.Spoken)
			timeline = append(timeline, timing+slot+": "+seedLineText(line))
		case Effect, Pause, Ambience:
			timeline = append(timeline, timing+seedCueLabel(cue.Kind)+": "+cue.Description)
			if cue.Kind != Ambience {
				addedMS = duration
			}
		default:
			request.blockDirection(cue.ID, "unsupported cue kind "+cue.Kind)
			canEstimate = false
		}
		if canEstimate {
			if addedMS > maxSeedDurationMS-totalMS || latestEndMS > maxSeedDurationMS {
				request.blockDirection(cue.ID, "the cue exceeds the supported price range")
				canEstimate = false
			} else {
				totalMS += addedMS
			}
		}
	}
	if canEstimate {
		request.Estimate = seedEstimate(max(totalMS, latestEndMS))
	}
	if limit := providers.MaxReferences(route.Provider, route.Model); len(speakers) > limit {
		request.Blockers = append(request.Blockers, Blocker{
			Code: VoiceLimitExceeded, Subject: scene.ID, Limit: limit, Count: len(speakers), Voices: speakers,
			Message: fmt.Sprintf("%s This scene has %d speaking voices: %s.", voiceLimitText(route), len(speakers), strings.Join(speakers, ", ")),
		})
	}
	request.Prompt = strings.NewReplacer(
		"{{cast}}", strings.Join(cast, "\n"),
		"{{sounds}}", strings.Join(timeline, "\n"),
		"{{notes}}", seedNotes(scene),
	).Replace(route.Template)
	return request.withIdentity(PerformanceJob, route)
}

func voiceLimitText(route Route) string {
	provider := route.Provider
	if provider == openRouter {
		provider = "OpenRouter"
	}
	return fmt.Sprintf("%s Seed accepts at most %d speaking voices per scene.", provider, providers.MaxReferences(route.Provider, route.Model))
}

func voiceSubject(cue Cue) string {
	if cue.Voice == "" {
		return cue.ID
	}
	return cue.Voice
}

func seedLineText(line dialogue.RenderedLine) string {
	if direction := actingTag(line.Instruction); direction != "" {
		return direction + " " + line.Directed
	}
	return line.Directed
}

func actingTag(instruction string) string {
	if words := strings.Fields(instruction); len(words) > 0 {
		return "[" + strings.Join(words, " ") + "]"
	}
	return ""
}

func seedNotes(scene Scene) string {
	notes := []string{"Record one continuous performance with clear dialogue, effects, and ambience as directed. No music.", "Beat: " + scene.Beat}
	if scene.Location != "" {
		notes = append(notes, "Location: "+scene.Location)
	}
	if scene.Exterior != nil {
		setting := "Interior"
		if *scene.Exterior {
			setting = "Exterior"
		}
		notes = append(notes, setting+" scene.")
	}
	if scene.Notes != "" {
		notes = append(notes, scene.Notes)
	}
	return strings.Join(notes, "\n")
}

func seedCueTiming(cue Cue, duration int64) string {
	var timing []string
	if cue.StartMS != nil {
		timing = append(timing, "at "+seedSeconds(*cue.StartMS)+" s")
	}
	if duration > 0 {
		timing = append(timing, "for "+seedSeconds(duration)+" s")
	}
	if len(timing) == 0 {
		return ""
	}
	return "(" + strings.Join(timing, " ") + ") "
}

func seedSeconds(ms int64) string {
	if ms%1000 == 0 {
		return fmt.Sprint(ms / 1000)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%03d", ms/1000, ms%1000), "0")
}

func seedCueLabel(kind string) string {
	switch kind {
	case Effect:
		return "Sound effect"
	case Ambience:
		return "Ambience"
	default:
		return "Pause"
	}
}
