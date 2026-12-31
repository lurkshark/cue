package project

import (
	"fmt"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func glossaryWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r)
}

func apostrophe(r rune) bool { return r == '\'' || r == '’' }

// A word boundary cannot split a combining sequence or an internal apostrophe.
func glossaryBoundary(text string, offset int) bool {
	left, leftSize := utf8.DecodeLastRuneInString(text[:offset])
	right, rightSize := utf8.DecodeRuneInString(text[offset:])
	if glossaryWordRune(left) {
		if glossaryWordRune(right) {
			return false
		}
		if apostrophe(right) {
			next, _ := utf8.DecodeRuneInString(text[offset+rightSize:])
			return !glossaryWordRune(next)
		}
	}
	if apostrophe(left) && glossaryWordRune(right) {
		previous, _ := utf8.DecodeLastRuneInString(text[:offset-leftSize])
		return !glossaryWordRune(previous)
	}
	return true
}

func glossaryPhraseStarts(text, term string) iter.Seq[int] {
	return func(yield func(int) bool) {
		for from := 0; from < len(text); {
			offset := strings.Index(text[from:], term)
			if offset < 0 {
				return
			}
			start := from + offset
			if glossaryBoundary(text, start) && glossaryBoundary(text, start+len(term)) && !yield(start) {
				return
			}
			_, size := utf8.DecodeRuneInString(text[start:])
			from = start + size
		}
	}
}

func glossaryCaseSpellings(text, term string) iter.Seq[string] {
	return func(yield func(string) bool) {
		// Simple case folding preserves rune counts but can change byte lengths.
		// Keep both ends of the candidate window in the original spoken text.
		end := 0
		for range term {
			if end == len(text) {
				return
			}
			_, size := utf8.DecodeRuneInString(text[end:])
			end += size
		}
		for start := range text {
			spelling := text[start:end]
			if spelling != term && strings.EqualFold(spelling, term) &&
				glossaryBoundary(text, start) && glossaryBoundary(text, end) && !yield(spelling) {
				return
			}
			if end == len(text) {
				return
			}
			_, size := utf8.DecodeRuneInString(text[end:])
			end += size
		}
	}
}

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

func projectDirectedLine(text, delivery string) (directedLine, string) {
	if strings.ContainsAny(text, "[]") {
		return directedLine{}, "move acting tags out of the canonical text and into delivery"
	}
	if !strings.ContainsAny(delivery, "[]") {
		return directedLine{text, spokenProjection{text: text}, delivery}, ""
	}
	speech := projectSpeech(delivery)
	if speech.malformed || strings.TrimSpace(speech.text) != strings.TrimSpace(text) {
		return directedLine{}, "use well-formed acting tags and preserve the canonical words and punctuation in the directed line"
	}
	return directedLine{source: delivery, speech: speech}, ""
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

type readingMatcher map[byte][]Pronunciation

func compileReadings(entries []Pronunciation) readingMatcher {
	matcher := make(readingMatcher)
	for _, entry := range entries {
		if entry.Term != "" {
			first := entry.Term[0]
			matcher[first] = append(matcher[first], entry)
		}
	}
	for _, candidates := range matcher {
		slices.SortFunc(candidates, func(a, b Pronunciation) int { return len(b.Term) - len(a.Term) })
	}
	return matcher
}

func (m readingMatcher) match(text string, start int) (Pronunciation, bool) {
	for _, entry := range m[text[start]] {
		if strings.HasPrefix(text[start:], entry.Term) &&
			glossaryBoundary(text, start) && glossaryBoundary(text, start+len(entry.Term)) {
			return entry, true
		}
	}
	return Pronunciation{}, false
}

func (m readingMatcher) render(source string, speech spokenProjection) (string, string) {
	if len(m) == 0 {
		return source, ""
	}
	var rendered strings.Builder
	var blocked []string
	written := 0
	for start := 0; start < len(speech.text); {
		entry, found := m.match(speech.text, start)
		if !found {
			_, size := utf8.DecodeRuneInString(speech.text[start:])
			start += size
			continue
		}
		end := start + len(entry.Term)
		if entry.Reading == entry.Term {
			// An identity reading still takes precedence over shorter matches.
			start = end
			continue
		}
		gap := sort.Search(len(speech.gaps), func(i int) bool { return speech.gaps[i].offset > start })
		switch {
		case speech.malformed, gap < len(speech.gaps) && speech.gaps[gap].offset < end:
			term := fmt.Sprintf("%q", entry.Term)
			if !slices.Contains(blocked, term) {
				blocked = append(blocked, term)
			}
		default:
			sourceStart := start
			if gap > 0 {
				sourceStart += speech.gaps[gap-1].removed
			}
			rendered.WriteString(source[written:sourceStart])
			rendered.WriteString(entry.Reading)
			written = sourceStart + len(entry.Term)
		}
		start = end
	}
	result := source
	if written > 0 {
		rendered.WriteString(source[written:])
		result = rendered.String()
	}
	if len(blocked) == 0 {
		return result, ""
	}
	if speech.malformed {
		return result, "Malformed acting markup blocks the reading for " + strings.Join(blocked, ", ") + "."
	}
	return result, "An acting tag splits the phrase for " + strings.Join(blocked, ", ") + "."
}
