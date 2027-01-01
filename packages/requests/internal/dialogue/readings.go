package dialogue

import (
	"fmt"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

type Reading struct {
	Term    string
	Reading string
}

type RenderedLine struct {
	Spoken      string
	Directed    string
	Instruction string
}

type Span struct {
	Start int
	End   int
}

type Use struct {
	Line int
	Span Span
}

type CaseVariant struct {
	Spelling string
	Lines    []int
	Count    int
}

type BlockedReadingError struct {
	Terms []string
}

func (e *BlockedReadingError) Error() string {
	terms := make([]string, len(e.Terms))
	for i, term := range e.Terms {
		terms[i] = fmt.Sprintf("%q", term)
	}
	return "An acting tag splits the phrase for " + strings.Join(terms, ", ") + "."
}

type AmbiguousUseError struct {
	Term string
	Uses []Span
}

func (e *AmbiguousUseError) Error() string {
	uses := make([]string, len(e.Uses))
	for i, use := range e.Uses {
		uses[i] = fmt.Sprintf("[%d,%d)", use.Start, use.End)
	}
	return fmt.Sprintf("%q has multiple uses at byte ranges %s", e.Term, strings.Join(uses, ", "))
}

type Readings struct {
	byFirstByte map[byte][]Reading
}

func CompileReadings(entries []Reading) Readings {
	matcher := make(map[byte][]Reading)
	for _, entry := range entries {
		if entry.Term != "" && utf8.ValidString(entry.Term) {
			first := entry.Term[0]
			matcher[first] = append(matcher[first], entry)
		}
	}
	for _, candidates := range matcher {
		slices.SortStableFunc(candidates, func(a, b Reading) int { return len(b.Term) - len(a.Term) })
	}
	return Readings{byFirstByte: matcher}
}

func (r Readings) Render(text, delivery string) (RenderedLine, error) {
	directed, err := projectDirectedLine(text, delivery)
	if err != nil {
		return RenderedLine{}, err
	}
	rendered, err := r.render(directed.source, directed.speech)
	if err != nil {
		return RenderedLine{}, err
	}
	spoken := rendered
	if len(directed.speech.gaps) > 0 {
		spoken, _ = r.render(text, spokenProjection{text: text})
	}
	return RenderedLine{Spoken: spoken, Directed: rendered, Instruction: directed.instruction}, nil
}

func (r Readings) match(text string, start int) (Reading, bool) {
	for _, entry := range r.byFirstByte[text[start]] {
		if strings.HasPrefix(text[start:], entry.Term) &&
			glossaryBoundary(text, start) && glossaryBoundary(text, start+len(entry.Term)) {
			return entry, true
		}
	}
	return Reading{}, false
}

// matches walks the original text once. An identity reading also takes
// precedence over shorter matches.
func (r Readings) matches(text string) iter.Seq2[Span, Reading] {
	return func(yield func(Span, Reading) bool) {
		for start := 0; start < len(text); {
			entry, found := r.match(text, start)
			if !found {
				_, size := utf8.DecodeRuneInString(text[start:])
				start += size
				continue
			}
			end := start + len(entry.Term)
			if !yield(Span{Start: start, End: end}, entry) {
				return
			}
			start = end
		}
	}
}

func (r Readings) render(source string, speech spokenProjection) (string, error) {
	if len(r.byFirstByte) == 0 {
		return source, nil
	}
	var rendered strings.Builder
	var blocked []string
	written := 0
	for span, entry := range r.matches(speech.text) {
		gap := sort.Search(len(speech.gaps), func(i int) bool { return speech.gaps[i].offset > span.Start })
		if gap < len(speech.gaps) && speech.gaps[gap].offset < span.End {
			if !slices.Contains(blocked, entry.Term) {
				blocked = append(blocked, entry.Term)
			}
			continue
		}
		if entry.Reading == entry.Term {
			continue
		}
		sourceStart := span.Start
		if gap > 0 {
			sourceStart += speech.gaps[gap-1].removed
		}
		rendered.WriteString(source[written:sourceStart])
		rendered.WriteString(entry.Reading)
		written = sourceStart + len(entry.Term)
	}
	if len(blocked) > 0 {
		return "", &BlockedReadingError{Terms: blocked}
	}
	if written == 0 {
		return source, nil
	}
	rendered.WriteString(source[written:])
	return rendered.String(), nil
}
