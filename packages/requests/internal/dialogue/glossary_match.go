package dialogue

import (
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"
)

func FindUses(lines []string, term string) []Use {
	var uses []Use
	for line, text := range lines {
		for start := range glossaryPhraseStarts(text, term) {
			uses = append(uses, Use{Line: line, Span: Span{Start: start, End: start + len(term)}})
		}
	}
	return uses
}

func OtherSpellings(lines []string, term string) []CaseVariant {
	if term == "" || !utf8.ValidString(term) {
		return nil
	}
	var variants []CaseVariant
	positions := make(map[string]int)
	for line, text := range lines {
		for spelling := range glossaryCaseSpellings(text, term) {
			position, exists := positions[spelling]
			if !exists {
				position = len(variants)
				positions[spelling] = position
				variants = append(variants, CaseVariant{Spelling: spelling})
			}
			variant := &variants[position]
			variant.Count++
			if len(variant.Lines) == 0 || variant.Lines[len(variant.Lines)-1] != line {
				variant.Lines = append(variant.Lines, line)
			}
		}
	}
	return variants
}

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
		if term == "" || !utf8.ValidString(term) {
			return
		}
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
