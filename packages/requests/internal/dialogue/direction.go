package dialogue

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tagGap struct {
	offset  int // Byte offset in the spoken projection.
	removed int // Total omitted bytes through this tag.
}

type spokenProjection struct {
	text      string
	gaps      []tagGap
	malformed bool
}

type directedLine struct {
	source      string
	speech      spokenProjection
	instruction string
}

// PreservesSpeech reports whether two versions differ only in acting tags and
// surrounding space, and both use well-formed tags.
func PreservesSpeech(directed, reading string) bool {
	projected, expected := projectSpeech(directed), projectSpeech(reading)
	return !projected.malformed && !expected.malformed &&
		strings.TrimSpace(projected.text) == strings.TrimSpace(expected.text)
}

func projectDirectedLine(text, delivery string) (directedLine, error) {
	if strings.ContainsAny(text, "[]") {
		return directedLine{}, errors.New("move acting tags out of the canonical text and into delivery")
	}
	if !strings.ContainsAny(delivery, "[]") {
		return directedLine{source: text, speech: spokenProjection{text: text}, instruction: delivery}, nil
	}
	speech := projectSpeech(delivery)
	if speech.malformed || strings.TrimSpace(speech.text) != strings.TrimSpace(text) {
		return directedLine{}, errors.New("use well-formed acting tags and preserve the canonical words and punctuation in the directed line")
	}
	return directedLine{source: delivery, speech: speech}, nil
}

// Project bracketed tags out of spoken text while retaining their positions in
// the source. Spaces on both sides of an inline tag form one separator.
func projectSpeech(text string) spokenProjection {
	if !strings.ContainsAny(text, "[]") {
		return spokenProjection{text: text}
	}
	var speech spokenProjection
	var plain strings.Builder
	for start := 0; start < len(text); {
		index := strings.IndexAny(text[start:], "[]")
		if index < 0 {
			plain.WriteString(text[start:])
			break
		}
		at := start + index
		plain.WriteString(text[start:at])
		start = at + 1
		if text[at] == '[' {
			index := strings.IndexAny(text[start:], "[]\r\n")
			if index >= 0 && text[start+index] == ']' && strings.TrimSpace(text[start:start+index]) != "" {
				start += index + 1
				last, _ := utf8.DecodeLastRuneInString(plain.String())
				if inlineSpace(last) {
					start = len(text) - len(strings.TrimLeftFunc(text[start:], inlineSpace))
				}
				speech.gaps = append(speech.gaps, tagGap{plain.Len(), start - plain.Len()})
				continue
			}
		}
		speech.malformed = true
		plain.WriteByte(text[at])
	}
	speech.text = plain.String()
	return speech
}

func inlineSpace(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) }
