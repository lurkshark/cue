package project

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidTerm    = errors.New("invalid glossary term")
	ErrInvalidReading = errors.New("invalid glossary reading")
	ErrReadingBase    = errors.New("applying a glossary edit requires --base")
	ErrStaleReading   = errors.New("glossary base does not match the current project revision")
	ErrReadingBlocked = errors.New("one or more dialogue substitutions are blocked")
)

type GlossaryLine struct {
	Scene string `json:"scene"`
	Cue   string `json:"cue"`
	Voice string `json:"voice"`
}

type GlossaryMatch struct {
	GlossaryLine
	Text   string        `json:"text"`
	Before string        `json:"before"`
	After  string        `json:"after"`
	Form   string        `json:"form,omitempty"`
	Note   *GlossaryNote `json:"note,omitempty"`
}

type CaseVariant struct {
	Term    string         `json:"term"`
	Count   int            `json:"count"`
	Reading string         `json:"reading,omitempty"`
	Lines   []GlossaryLine `json:"lines"`
}

type TermLookup struct {
	TermVariants
	Matches      []GlossaryMatch `json:"matches"`
	CaseVariants []CaseVariant   `json:"case_variants"`
}

type GlossaryChange struct {
	GlossaryLine
	Before string `json:"before"`
	After  string `json:"after"`
}

type BlockedReading struct {
	GlossaryLine
	Reason string `json:"reason"`
}

type ReadingPreview struct {
	Identity
	Changes      []GlossaryChange `json:"changes"`
	Blocked      []BlockedReading `json:"blocked"`
	Impact       *ImpactSummary   `json:"impact,omitempty"`
	CaseVariants []CaseVariant    `json:"case_variants"`
}

func (p *Project) GlossarySuggestions() (Identity, []TermSuggestion, error) {
	identity, scenes, err := p.glossaryScenes()
	if err != nil {
		return Identity{}, nil, err
	}
	return identity, glossarySuggestions(scenes), nil
}

func glossarySuggestions(scenes []Scene) []TermSuggestion {
	suggestions := []TermSuggestion{}
	seen := make(map[string]bool)
	for _, scene := range scenes {
		for _, cue := range scene.Cues {
			if cue.Kind != "dialogue" {
				continue
			}
			for _, term := range suggestTerms(projectSpeech(cue.Text).text) {
				if !seen[term] {
					seen[term] = true
					suggestions = append(suggestions, TermSuggestion{Term: term})
				}
			}
		}
	}
	return suggestions
}

func (p *Project) FindTerm(term string) (Identity, TermLookup, error) {
	if !glossaryTextValid(term) {
		return Identity{}, TermLookup{}, ErrInvalidTerm
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, TermLookup{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return identity, TermLookup{}, err
	}
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return identity, TermLookup{}, err
	}
	variants, err := tx.termVariants(term)
	if err != nil {
		return identity, TermLookup{}, err
	}
	var readings []Pronunciation
	if len(scenes) > 0 {
		readings, err = tx.pronunciations()
		if err != nil {
			return identity, TermLookup{}, err
		}
	}
	lookup := TermLookup{
		TermVariants: variants,
		Matches:      []GlossaryMatch{},
		CaseVariants: glossaryCaseVariants(scenes, term, readings),
	}
	for _, scene := range scenes {
		for _, match := range findSceneTerm(scene, term) {
			lookup.Matches = append(lookup.Matches, match)
			lookup.addUnreviewed(match.GlossaryLine)
		}
	}
	return identity, lookup, nil
}

func glossaryCaseVariants(scenes []Scene, term string, readings []Pronunciation) []CaseVariant {
	variants := []CaseVariant{}
	positions := make(map[string]int)
	for _, scene := range scenes {
		for _, cue := range scene.Cues {
			if cue.Kind != "dialogue" {
				continue
			}
			line := GlossaryLine{scene.Ref, cue.ID, cue.Voice}
			for spelling := range glossaryCaseSpellings(projectSpeech(cue.Text).text, term) {
				position, exists := positions[spelling]
				if !exists {
					positions[spelling] = len(variants)
					variants = append(variants, CaseVariant{Term: spelling, Count: 1, Lines: []GlossaryLine{line}})
					continue
				}
				variants[position].Count++
				lines := variants[position].Lines
				if lines[len(lines)-1] != line {
					variants[position].Lines = append(lines, line)
				}
			}
		}
	}
	for _, reading := range readings {
		if position, exists := positions[reading.Term]; exists {
			variants[position].Reading = reading.Reading
		}
	}
	return variants
}

func glossarySpellings(scenes []Scene, term string, readings []Pronunciation) []GlossarySpelling {
	variants := glossaryCaseVariants(scenes, term, readings)
	spellings := make([]GlossarySpelling, 0, len(variants))
	for _, variant := range variants {
		spellings = append(spellings, GlossarySpelling{variant.Term, variant.Count, variant.Reading})
	}
	return spellings
}

func findSceneTerm(scene Scene, term string) []GlossaryMatch {
	lines := scene.dialogueCues()
	var matches []GlossaryMatch
	for i, line := range lines {
		if hasPronunciationTerm(projectSpeech(line.Text).text, term) {
			matches = append(matches, glossaryMatch(scene.Ref, lines, i))
		}
	}
	return matches
}

func (s Scene) dialogueCues() []Cue {
	return slices.DeleteFunc(slices.Clone(s.Cues), func(cue Cue) bool { return cue.Kind != "dialogue" })
}

func glossaryMatch(ref string, lines []Cue, i int) GlossaryMatch {
	line := lines[i]
	match := GlossaryMatch{GlossaryLine: GlossaryLine{ref, line.ID, line.Voice}, Text: line.Text}
	if i > 0 {
		match.Before = lines[i-1].Text
	}
	if i+1 < len(lines) {
		match.After = lines[i+1].Text
	}
	return match
}

func (p *Project) glossaryScenes() (Identity, []Scene, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil || tx == nil {
		return p.initial, nil, err
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	scenes, err := tx.activeSceneDocuments(true)
	return identity, scenes, err
}

// EditReading uses a nil reading for removal. Preview and apply use the same
// snapshot logic, with an immediate transaction protecting an applied revision.
func (p *Project) EditReading(term string, reading *string, apply bool, base string) (ReadingPreview, error) {
	if !glossaryTextValid(term) || strings.ContainsAny(term, "[]") {
		return ReadingPreview{}, ErrInvalidTerm
	}
	if reading != nil && (!glossaryTextValid(*reading) || strings.ContainsAny(*reading, "[]<>")) {
		return ReadingPreview{}, ErrInvalidReading
	}
	if apply && base == "" {
		return ReadingPreview{}, ErrReadingBase
	}
	preview := ReadingPreview{
		Identity: p.initial, Changes: []GlossaryChange{}, Blocked: []BlockedReading{}, CaseVariants: []CaseVariant{},
	}
	mode := catalogRead
	if apply {
		mode = catalogWrite
	} else {
		impact := EmptyImpact()
		preview.Impact = &impact
	}
	tx, err := p.beginCatalog(mode)
	if err != nil {
		return preview, err
	}
	if tx == nil {
		if apply && base != preview.Revision {
			return preview, staleReading(preview.Revision)
		}
		if !apply || reading == nil {
			if !apply && reading != nil {
				preview.Impact.ChangedFields = append(preview.Impact.ChangedFields, "reading")
			}
			return preview, nil
		}
		tx, err = p.beginCatalog(catalogCreate)
		if err != nil {
			return preview, err
		}
	}
	defer tx.close()
	preview.Identity, err = tx.identity(p.initial)
	if err != nil {
		return preview, err
	}
	if apply && base != preview.Revision {
		return preview, staleReading(preview.Revision)
	}
	current, err := tx.pronunciations()
	if err != nil {
		return preview, err
	}
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return preview, err
	}
	preview.CaseVariants = glossaryCaseVariants(scenes, term, current)
	proposed, changed := changeReading(current, term, reading)
	if !changed {
		return preview, nil
	}
	strategy, err := tx.recordingStrategy()
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return preview, err
	}
	matcher := compileReadings(proposed)
	preview.compare(scenes, compileReadings(current), matcher,
		strategy.Performance.Adapter == drama || strategy.Performance.Adapter == seedScene)
	if !apply {
		affected := make(map[string]bool)
		for _, change := range preview.Changes {
			affected[change.Scene] = true
		}
		for _, blocked := range preview.Blocked {
			affected[blocked.Scene] = true
		}
		var ids []string
		for _, scene := range scenes {
			if affected[scene.Ref] {
				ids = append(ids, strings.TrimPrefix(scene.Ref, ScenePrefix))
			}
		}
		impact, err := p.compareImpact(tx, impactProposal{fields: []string{"reading"}, readings: matcher}, ids)
		preview.Impact = &impact
		return preview, err
	}
	if len(preview.Blocked) != 0 {
		return preview, ErrReadingBlocked
	}
	if err := p.checkReadingChoices(tx, preview.Changes); err != nil {
		return preview, err
	}
	if err := tx.saveReading(&preview.Identity, term, reading); err != nil {
		return preview, err
	}
	return preview, tx.Commit()
}

func staleReading(current string) error {
	return fmt.Errorf("%w (current revision %s)", ErrStaleReading, current)
}

func glossaryTextValid(text string) bool {
	return utf8.ValidString(text) && strings.TrimSpace(text) != "" &&
		!strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) })
}

func changeReading(entries []Pronunciation, term string, reading *string) ([]Pronunciation, bool) {
	index := slices.IndexFunc(entries, func(entry Pronunciation) bool { return entry.Term == term })
	if reading == nil {
		if index < 0 {
			return entries, false
		}
		return slices.Delete(slices.Clone(entries), index, index+1), true
	}
	entry := Pronunciation{Term: term, Reading: *reading}
	if index < 0 {
		return append(slices.Clone(entries), entry), true
	}
	if entries[index] == entry {
		return entries, false
	}
	proposed := slices.Clone(entries)
	proposed[index] = entry
	return proposed, true
}

func (c *catalogTx) saveReading(identity *Identity, term string, reading *string) error {
	if err := c.ensureSceneBook(); err != nil {
		return err
	}
	if err := c.recordRevision(identity, nil); err != nil {
		return err
	}
	return c.writeGlossaryReading(term, reading, identity.Revision)
}

func (p *ReadingPreview) compare(scenes []Scene, current, proposed readingMatcher, useDirectedDelivery bool) {
	for _, scene := range scenes {
		var deliveries map[string]string
		if useDirectedDelivery {
			deliveries = scene.deliveries()
		}
		for _, cue := range scene.Cues {
			if cue.Kind != "dialogue" {
				continue
			}
			line := GlossaryLine{scene.Ref, cue.ID, cue.Voice}
			source := cue.Text
			speech := projectSpeech(source)
			if delivery := deliveries[cue.ID]; strings.ContainsAny(delivery, "[]") {
				directed, reason := projectDirectedLine(source, delivery)
				if reason != "" {
					if after, blocked := proposed.render(source, speech); after != source || blocked != "" {
						p.Blocked = append(p.Blocked, BlockedReading{line, reason})
					}
					continue
				}
				source, speech = directed.source, directed.speech
			}
			before, _ := current.render(source, speech)
			after, blocked := proposed.render(source, speech)
			if before != after {
				p.Changes = append(p.Changes, GlossaryChange{line, before, after})
			}
			if blocked != "" {
				p.Blocked = append(p.Blocked, BlockedReading{line, blocked})
			}
		}
	}
}
