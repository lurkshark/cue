// Package requests prepares recording inputs from caller-supplied values.
package requests

import (
	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
	"github.com/lurkshark/cue/packages/requests/internal/recording"
)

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

// Scene contains the script and any model-facing scene direction.
type Scene = recording.Scene

// Cue is one entry in script order. Dialogue uses Text, Voice and Delivery.
// Sounds and pauses use Description and DurationMS. A nil StartMS leaves the
// cue untimed and preserves its position in the script.
type Cue = recording.Cue

// Voice describes a speaking role. Generation is the clip currently permitted
// for this voice. Listening samples and original source files are not inputs.
type Voice = recording.Voice

// Clip identifies the permitted, canonical WAV. A caller may supply only the
// verified digest and duration for planning, or supply the WAV bytes to attach.
// When bytes are supplied, the digest identifies those exact bytes.
type Clip = recording.Clip

// Strategy is a versioned recording definition. Guidance and summary fields
// describe it to the caller and do not become model inputs.
type Strategy = recording.Strategy

// Route selects a provider, model and supplier and supplies its prompt template.
type Route = recording.Route

// StrategyError identifies the field that made a strategy definition invalid.
type StrategyError = recording.StrategyError

// Request contains a recording job's exact model input, identity and estimate.
// A request with blockers cannot be sent. Its model input and estimate are
// still available when the compiler can determine them.
type Request = recording.Request

// Reference identifies an attachment slot and the generation clip at that slot.
type Reference = recording.Reference

// Estimate records the historical price in USD micros, rounded up, with the
// count of milliseconds or UTF-8 bytes used as the basis.
type Estimate = recording.Estimate

// Blocker identifies the cue, voice or scene that prevents a request. A voice
// limit blocker also lists the permitted count and the speaking voices.
type Blocker = recording.Blocker

// LineMode distinguishes a dry audition from a line test using a reference.
type LineMode = recording.LineMode

const (
	Integrated = recording.Integrated
	Layered    = recording.Layered

	SeedScene = recording.SeedScene
	Drama     = recording.Drama
	SeedSound = recording.SeedSound

	Dialogue = recording.Dialogue
	Effect   = recording.Effect
	Ambience = recording.Ambience
	Pause    = recording.Pause
	Music    = recording.Music

	PerformanceJob = recording.PerformanceJob
	Audition       = recording.Audition
	LineTest       = recording.LineTest

	DurationBasis  = recording.DurationBasis
	UTF8BytesBasis = recording.UTF8BytesBasis

	MissingGenerationClip  = recording.MissingGenerationClip
	MissingProviderVoiceID = recording.MissingProviderVoiceID
	VoiceLimitExceeded     = recording.VoiceLimitExceeded
	InvalidDirection       = recording.InvalidDirection
)

// BuiltinStrategies returns independent copies of Cue's bundled definitions.
func BuiltinStrategies() []Strategy {
	return recording.BuiltinStrategies()
}

// ValidateStrategy checks the layout, routes and template placeholders.
func ValidateStrategy(strategy Strategy) error {
	return recording.ValidateStrategy(strategy)
}

// CompileScene prepares the recording jobs for this scene without sending them.
// An invalid strategy returns an error. A problem with a particular job is
// reported on that job so its estimate and the other jobs can still be read.
func CompileScene(scene Scene, voices []Voice, readings Readings, strategy Strategy) ([]Request, error) {
	return recording.CompileScene(scene, voices, readings.compiled, strategy)
}

// CompileLine prepares a dry Seed audition or a reference-backed line test.
// A zero Strategy selects the bundled OpenRouter Seed route.
func CompileLine(line Cue, voice Voice, readings Readings, strategy Strategy, mode LineMode) (Request, error) {
	return recording.CompileLine(line, voice, readings.compiled, strategy, mode)
}
