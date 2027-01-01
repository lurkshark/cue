package project

import (
	"errors"
	"fmt"
)

var ErrSeedDirection = errors.New("invalid Seed direction")

func seedSlot(number int) string { return fmt.Sprintf("@Audio%d", number) }

func seedReading(cue Cue, delivery string, readings readingMatcher) (line, instruction string, err error) {
	directed, reason := projectDirectedLine(cue.Text, delivery)
	if reason != "" {
		return "", "", sceneProblem(ErrSeedDirection, cue.ID, reason)
	}
	line, blocked := readings.render(directed.source, directed.speech)
	if blocked != "" {
		return "", "", sceneProblem(ErrSeedDirection, cue.ID, blocked)
	}
	return line, directed.instruction, nil
}
