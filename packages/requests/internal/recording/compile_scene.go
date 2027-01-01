package recording

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
)

func CompileScene(scene Scene, voices []Voice, readings dialogue.Readings, strategy Strategy) ([]Request, error) {
	if err := ValidateStrategy(strategy); err != nil {
		return nil, err
	}
	byID := make(map[string]Voice, len(voices))
	for _, voice := range voices {
		if _, seen := byID[voice.ID]; !seen {
			byID[voice.ID] = voice
		}
	}
	if strategy.Layout == Integrated {
		return []Request{compileSeedScene(scene, byID, readings, strategy.Performance)}, nil
	}
	jobs := []Request{compileDrama(scene, byID, readings, strategy.Performance)}
	for _, cue := range scene.Cues {
		if route := strategy.soundRoute(cue.Kind); route != nil {
			jobs = append(jobs, compileSeedSound(cue, *route))
		}
	}
	return jobs, nil
}

func (r *Request) blockDirection(subject, message string) {
	r.Blockers = append(r.Blockers, Blocker{Code: InvalidDirection, Subject: subject, Message: message})
}

func cueDuration(cue Cue) int64 {
	if cue.Kind == Effect && cue.DurationMS == 0 {
		return 1000
	}
	return cue.DurationMS
}

func validateCueTiming(cue Cue, foregroundStart *int64) string {
	duration := cueDuration(cue)
	if cue.Kind == Pause && duration <= 0 {
		return "a pause needs a positive duration"
	}
	if duration < 0 {
		return "the cue duration cannot be negative"
	}
	if cue.StartMS == nil {
		return ""
	}
	start := *cue.StartMS
	if start < 0 || start > math.MaxInt64-duration {
		return "the cue is outside the supported timeline"
	}
	if cue.Kind != Ambience {
		if start < *foregroundStart {
			return "the foreground start reverses cue order"
		}
		*foregroundStart = start
	}
	return ""
}

func renderLine(cue Cue, readings dialogue.Readings) (dialogue.RenderedLine, error) {
	if !plainUTF8(cue.Text) || !plainUTF8(cue.Delivery) {
		return dialogue.RenderedLine{}, fmt.Errorf("use UTF-8 dialogue and direction without NUL bytes")
	}
	if strings.TrimSpace(cue.Text) == "" {
		return dialogue.RenderedLine{}, fmt.Errorf("supply the canonical spoken words")
	}
	line, err := readings.Render(cue.Text, cue.Delivery)
	if err != nil {
		return dialogue.RenderedLine{}, err
	}
	if !plainUTF8(line.Spoken) || strings.ContainsAny(line.Spoken, "[]") ||
		hasAngleMarkup(cue.Text) || hasAngleMarkup(line.Directed) || hasAngleMarkup(line.Instruction) {
		return dialogue.RenderedLine{}, fmt.Errorf("keep markup out of spoken words and use bracketed acting tags only in delivery")
	}
	return line, nil
}

// Detect tag openers without treating a plain comparison such as 1 < 2 as markup.
func hasAngleMarkup(text string) bool {
	for {
		_, rest, found := strings.Cut(text, "<")
		if !found {
			return false
		}
		if strings.HasPrefix(rest, "!") || strings.HasPrefix(rest, "?") {
			return true
		}
		name := strings.TrimPrefix(rest, "/")
		first, _ := utf8.DecodeRuneInString(name)
		if unicode.IsLetter(first) || first == '_' || first == ':' {
			return true
		}
		text = rest
	}
}
