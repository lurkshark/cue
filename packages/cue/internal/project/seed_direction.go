package project

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
)

var (
	ErrSeedDirection   = errors.New("invalid Seed direction")
	ErrCompileStrategy = errors.New("the selected strategy does not compile integrated Seed scenes")
)

type RequestSummary struct {
	Job           string `json:"job"`
	RequestDigest string `json:"request_digest"`
}

type RequestPrompt struct {
	Job        string             `json:"job"`
	Prompt     string             `json:"prompt"`
	References []ReferenceSummary `json:"references"`
}

type CompiledRequest struct {
	RequestSummary
	Via        string              `json:"via"`
	Model      string              `json:"model"`
	Prompt     string              `json:"prompt"`
	References []CompiledReference `json:"references"`
}

func RequestSummaries(requests []CompiledRequest) []RequestSummary {
	summaries := make([]RequestSummary, 0, len(requests))
	for _, request := range requests {
		summaries = append(summaries, request.RequestSummary)
	}
	return summaries
}

func (r CompiledRequest) PromptView() RequestPrompt {
	references := make([]ReferenceSummary, 0, len(r.References))
	for _, ref := range r.References {
		references = append(references, ref.ReferenceSummary)
	}
	return RequestPrompt{Job: r.Job, Prompt: r.Prompt, References: references}
}

type CompileOptions struct {
	IncludeAudio bool
	Check        func() error
	DebitFrames  func(int64) error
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
	route := strategy.Performance
	if strategy.Layout != integratedLayout || route.Adapter != seedScene {
		return nil, sceneProblem(ErrCompileStrategy, id, "select an integrated Seed strategy to compile this scene")
	}
	readings, err := v.tx.pronunciations()
	if err != nil {
		return nil, err
	}
	cast, timeline, err := v.directSeed(scene.Scene, compileReadings(readings), options.Check)
	if err != nil {
		return nil, err
	}
	prompt := strings.NewReplacer(
		"{{cast}}", cast.text, "{{sounds}}", timeline, "{{notes}}", seedNotes(scene.Scene),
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

type seedCast struct {
	voices []string
	text   string
}

func (v *Inspection) directSeed(scene Scene, readings readingMatcher, check func() error) (seedCast, string, error) {
	turns := make(map[string]string, len(scene.Turns))
	for _, turn := range scene.Turns {
		turns[turn.Cue] = turn.Delivery
	}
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
	if strings.ContainsAny(cue.Text, "[]") {
		return "", sceneProblem(ErrSeedDirection, cue.ID, "move acting tags out of the canonical text and into delivery")
	}
	source := cue.Text
	speech := spokenProjection{text: source}
	directed := strings.ContainsAny(delivery, "[]")
	if directed {
		source = delivery
		speech = projectSpeech(source)
		if speech.malformed || strings.TrimSpace(speech.text) != strings.TrimSpace(cue.Text) {
			return "", sceneProblem(ErrSeedDirection, cue.ID, "use well-formed acting tags and keep the canonical words in the directed line")
		}
	}
	line, blocked := readings.render(source, speech)
	if blocked != "" {
		return "", sceneProblem(ErrSeedDirection, cue.ID, blocked)
	}
	if !directed {
		line = "[" + delivery + "] " + line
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
	var timing []string
	if cue.StartMS != nil {
		start := *cue.StartMS
		if start > math.MaxInt64-cue.DurationMS {
			return "", sceneProblem(ErrSeedDirection, cue.ID, "the cue end exceeds the supported timeline")
		}
		if cue.Kind != "ambience" {
			if start < *foregroundStart {
				return "", sceneProblem(ErrSeedDirection, cue.ID, "the foreground start reverses cue order")
			}
			*foregroundStart = start
		}
		timing = append(timing, "at "+seedSeconds(start)+" s")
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
