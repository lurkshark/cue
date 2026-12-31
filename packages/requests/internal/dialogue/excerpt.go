package dialogue

import (
	"fmt"
	"slices"
	"sort"
	"unicode"
	"unicode/utf8"
)

func (r Readings) Excerpt(text, term string, selection *Span, maxWords int) (string, error) {
	var uses []Span
	for start := range glossaryPhraseStarts(text, term) {
		uses = append(uses, Span{Start: start, End: start + len(term)})
	}
	if len(uses) == 0 {
		return "", fmt.Errorf("%q does not occur in the line", term)
	}
	use := uses[0]
	if selection != nil {
		if !slices.Contains(uses, *selection) {
			return "", fmt.Errorf("%q does not occur at byte range [%d,%d)", term, selection.Start, selection.End)
		}
		use = *selection
	} else if len(uses) > 1 {
		return "", &AmbiguousUseError{Term: term, Uses: uses}
	}
	return r.contextualExcerpt(text, use, maxWords)
}

// Excerpt boundaries stay outside substitutions, so a phrase has the same
// reading here as in the full line.
func (r Readings) contextualExcerpt(text string, use Span, maxWords int) (string, error) {
	var cuts []int
	for start := 0; start < len(text); {
		if glossaryBoundary(text, start) {
			cuts = append(cuts, start)
		}
		if reading, ok := r.match(text, start); ok {
			start += len(reading.Term)
		} else {
			_, size := utf8.DecodeRuneInString(text[start:])
			start += size
		}
	}
	cuts = append(cuts, len(text))
	start := cuts[sort.SearchInts(cuts, use.Start+1)-1]
	end := cuts[sort.SearchInts(cuts, use.End)]

	words := transcriptWords(text)
	firstWord := func(start int) int {
		return sort.Search(len(words), func(i int) bool { return words[i].End > start })
	}
	afterWord := func(end int) int {
		return sort.Search(len(words), func(i int) bool { return words[i].Start >= end })
	}
	before, after := firstWord(start), afterWord(end)
	if maxWords < 1 || after-before > maxWords {
		return "", fmt.Errorf("the selected phrase does not fit within %d words", maxWords)
	}

	// Try up to five neighboring words on each side, alternating sides while
	// there is space. Skip directly over punctuation between words.
	leftLimit, rightLimit := max(0, before-5), min(len(words), after+5)
	for before > leftLimit || after < rightLimit {
		if before > leftLimit {
			next := cuts[sort.SearchInts(cuts, words[before-1].Start+1)-1]
			first := firstWord(next)
			if after-first <= maxWords {
				start, before = next, first
			} else {
				leftLimit = before
			}
		}
		if after < rightLimit {
			next := cuts[sort.SearchInts(cuts, words[after].End)]
			last := afterWord(next)
			if last-before <= maxWords {
				end, after = next, last
			} else {
				rightLimit = after
			}
		}
	}
	return text[start:end], nil
}

// transcriptWords returns the original byte ranges of spoken words. An
// apostrophe joins its surrounding letters without extending a word on its own.
func transcriptWords(text string) []Span {
	var words []Span
	first, end := -1, 0
	flush := func() {
		if first >= 0 {
			words = append(words, Span{Start: first, End: end})
			first = -1
		}
	}
	for i, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || first >= 0 && unicode.IsMark(r):
			if first < 0 {
				first = i
			}
			end = i + utf8.RuneLen(r)
		case apostrophe(r):
		default:
			flush()
		}
	}
	flush()
	return words
}
