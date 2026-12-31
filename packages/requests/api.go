// Package requests prepares recording inputs from caller-supplied values.
package requests

import "github.com/lurkshark/cue/packages/requests/internal/dialogue"

// Reading maps one exact script term to its spoken spelling.
type Reading = dialogue.Reading

// RenderedLine contains spoken text, text retaining inline acting tags, and
// any plain whole-line instruction. With a plain instruction, the two texts agree.
type RenderedLine = dialogue.RenderedLine

// Span identifies a half-open UTF-8 byte range in an input line.
type Span = dialogue.Span

// Use locates an occurrence in a zero-based input line and byte span.
type Use = dialogue.Use

// CaseVariant identifies a spelling, the distinct zero-based lines containing
// it, and its total number of occurrences.
type CaseVariant = dialogue.CaseVariant

// BlockedReadingError names the terms whose matches an inline tag splits.
type BlockedReadingError = dialogue.BlockedReadingError

// AmbiguousUseError names the term and lists its possible spans in line order.
type AmbiguousUseError = dialogue.AmbiguousUseError

// Readings is a reusable set of exact script readings. Its zero value is empty.
type Readings struct{ compiled dialogue.Readings }

// CompileReadings prepares readings for repeated use on dialogue lines.
func CompileReadings(entries []Reading) Readings {
	return Readings{compiled: dialogue.CompileReadings(entries)}
}

// Render applies readings to canonical text and its delivery. Delivery can be
// a plain whole-line instruction or the original line with inline acting tags.
func (r Readings) Render(text, delivery string) (RenderedLine, error) {
	return r.compiled.Render(text, delivery)
}

// FindUses finds every exact whole-term occurrence in input line and byte order.
func FindUses(lines []string, term string) []Use {
	return dialogue.FindUses(lines, term)
}

// OtherSpellings finds whole-term case variants in order of first appearance.
func OtherSpellings(lines []string, term string) []CaseVariant {
	return dialogue.OtherSpellings(lines, term)
}

// Excerpt returns a short whole-word excerpt around the selected exact use.
// A nil selection chooses the sole use or reports an ambiguity.
func (r Readings) Excerpt(text, term string, selection *Span, maxWords int) (string, error) {
	return r.compiled.Excerpt(text, term, selection, maxWords)
}
