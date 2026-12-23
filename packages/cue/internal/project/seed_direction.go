package project

import (
	"errors"
	"fmt"
	"strings"
)

var ErrSeedDirection = errors.New("invalid Seed direction")

func (v *Inspection) compileSeedScene(scene Scene, route strategyRoute, readings readingMatcher, options CompileOptions) ([]CompiledRequest, error) {
	cast, timeline, err := v.directSeed(scene, readings, options.Check)
	if err != nil {
		return nil, err
	}
	prompt := strings.NewReplacer(
		"{{cast}}", cast.text, "{{sounds}}", timeline, "{{notes}}", seedNotes(scene),
	).Replace(route.Template)
	request := CompiledRequest{Via: route.Via, Model: route.Model, Prompt: prompt}
	digests := make([]string, 0, len(cast.voices))
	for i, voice := range cast.voices {
		ref, err := v.compileReference(voice, seedSlot(i+1), options)
		if err != nil {
			return nil, err
		}
		request.References = append(request.References, ref)
		digests = append(digests, ref.Digest)
	}
	request.RequestSummary = RequestSummary{
		Job:           performanceJob,
		RequestDigest: fingerprint(route.Via, route.Supplier, route.Model, prompt, digests),
	}
	return []CompiledRequest{request}, nil
}

type seedCast struct {
	voices []string
	text   string
}

func (v *Inspection) directSeed(scene Scene, readings readingMatcher, check func() error) (seedCast, string, error) {
	turns := scene.deliveries()
	var cast seedCast
	var castLines, timeline []string
	slots := make(map[string]string)
	var foregroundStart int64
	for _, cue := range scene.Cues {
		if check != nil {
			if err := check(); err != nil {
				return seedCast{}, "", err
			}
		}
		if cue.Kind == "music" {
			continue
		}
		timing, err := seedCueTiming(cue, &foregroundStart)
		if err != nil {
			return seedCast{}, "", err
		}
		if cue.Kind != "dialogue" {
			timeline = append(timeline, fmt.Sprintf("%s%s: %s", timing, seedCueLabel(cue.Kind), cue.Description))
			continue
		}
		line, err := directSeedLine(cue, turns[cue.ID], readings)
		if err != nil {
			return seedCast{}, "", err
		}
		slot, ok := slots[cue.Voice]
		if !ok {
			voice, err := v.Voice(cue.Voice)
			if err != nil {
				return seedCast{}, "", sceneProblem(err, cue.Voice, "choose an existing voice card")
			}
			cast.voices = append(cast.voices, cue.Voice)
			slot = seedSlot(len(cast.voices))
			slots[cue.Voice] = slot
			castLines = append(castLines, fmt.Sprintf("%s %s: %s", slot, voice.Name, voice.Direction))
		}
		timeline = append(timeline, fmt.Sprintf("%s%s: %s", timing, slot, line))
	}
	cast.text = strings.Join(castLines, "\n")
	return cast, strings.Join(timeline, "\n"), nil
}

func seedSlot(number int) string { return fmt.Sprintf("@Audio%d", number) }

func directSeedLine(cue Cue, delivery string, readings readingMatcher) (string, error) {
	directed, reason := projectDirectedLine(cue.Text, delivery)
	if reason != "" {
		return "", sceneProblem(ErrSeedDirection, cue.ID, reason)
	}
	line, blocked := readings.render(directed.source, directed.speech)
	if blocked != "" {
		return "", sceneProblem(ErrSeedDirection, cue.ID, blocked)
	}
	if directed.instruction != "" {
		line = "[" + directed.instruction + "] " + line
	}
	return line, nil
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

func seedCueTiming(cue Cue, foregroundStart *int64) (string, error) {
	if err := validateCueTiming(cue, foregroundStart, ErrSeedDirection); err != nil {
		return "", err
	}
	var timing []string
	if cue.StartMS != nil {
		timing = append(timing, "at "+seedSeconds(*cue.StartMS)+" s")
	}
	if cue.DurationMS > 0 {
		timing = append(timing, "for "+seedSeconds(cue.DurationMS)+" s")
	}
	if len(timing) == 0 {
		return "", nil
	}
	return "(" + strings.Join(timing, " ") + ") ", nil
}

func seedSeconds(ms int64) string {
	if ms%1000 == 0 {
		return fmt.Sprint(ms / 1000)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%03d", ms/1000, ms%1000), "0")
}

func seedCueLabel(kind string) string {
	switch kind {
	case "sfx":
		return "Sound effect"
	case "ambience":
		return "Ambience"
	default:
		return "Pause"
	}
}
