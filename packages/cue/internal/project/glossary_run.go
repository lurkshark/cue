package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	glossaryReadingsRef   = "glossary.readings"
	glossaryReadingPrefix = "glossary.reading:"
	glossaryNotePrefix    = "glossary.note:"
)

const pronunciationRevisionSchema = `
CREATE TABLE IF NOT EXISTS pronunciation_revisions (
	term TEXT PRIMARY KEY,
	revision TEXT NOT NULL REFERENCES content_revisions(revision)
) STRICT;`

type GlossaryNote struct {
	Term    string `json:"term"`
	Voice   string `json:"voice"`
	Reading string `json:"reading"`
	Reason  string `json:"reason"`
}

type GlossarySpelling struct {
	Term    string `json:"term"`
	Count   int    `json:"count"`
	Reading string `json:"reading,omitempty"`
}

type GlossaryLookup struct {
	Matches      []GlossaryMatch    `json:"matches"`
	CaseVariants []GlossarySpelling `json:"case_variants"`
	NoteHistory  []GlossaryNote     `json:"note_history"`
}

func (r *ChangeRun) GlossaryReadings(base bool) ([]Pronunciation, error) {
	if err := r.observe(glossaryReadingsRef); err != nil {
		return nil, err
	}
	return r.view(base).pronunciations()
}

func (v *Inspection) pronunciations() ([]Pronunciation, error) {
	readings, err := v.tx.pronunciations()
	if err != nil || v.edits == nil || len(v.edits.readings) == 0 {
		return readings, err
	}
	for term, reading := range v.edits.readings {
		readings, _ = changeReading(readings, term, reading)
	}
	slices.SortFunc(readings, func(a, b Pronunciation) int { return strings.Compare(a.Term, b.Term) })
	return readings, nil
}

func (r *ChangeRun) SetGlossaryReading(term string, reading *string) error {
	if err := validateGlossaryTerm(term); err != nil {
		return err
	}
	if reading != nil {
		if err := validateGlossaryReading(*reading); err != nil {
			return err
		}
	}
	current, err := r.base.tx.pronunciation(term)
	if err != nil {
		return err
	}
	if pointerEqual(current, reading) {
		delete(r.work.edits.readings, term)
	} else {
		r.work.edits.readings[term] = reading
	}
	return nil
}

func (r *ChangeRun) AddGlossaryNote(term, voice, reading, reason string) error {
	if err := validateGlossaryTerm(term); err != nil {
		return err
	}
	if err := validateGlossaryReading(reading); err != nil {
		return err
	}
	if !glossaryTextValid(reason) {
		return sceneProblem(ErrPronunciationNote, "reason", "explain why the voice uses this reading")
	}
	if _, err := r.Voice(voice, false, false); err != nil {
		return err
	}
	r.work.edits.glossaryNotes = append(r.work.edits.glossaryNotes, PronunciationNote{
		ID: "pronunciation_" + rand.Text(), Term: term, Voice: voice, Reading: reading, Reason: reason,
	})
	return nil
}

func validateGlossaryTerm(term string) error {
	if !glossaryTextValid(term) || strings.ContainsAny(term, "[]") {
		return sceneProblem(ErrInvalidTerm, "term", "supply a nonblank phrase without acting tags")
	}
	return nil
}

func validateGlossaryReading(reading string) error {
	if !glossaryTextValid(reading) || strings.ContainsAny(reading, "[]<>") {
		return sceneProblem(ErrInvalidReading, "reading", "supply nonblank spoken text without markup")
	}
	return nil
}

func (r *ChangeRun) glossaryDialogue(base bool) ([]Scene, error) {
	scenes, err := r.Scenes(base, true)
	if err != nil {
		return nil, err
	}
	dialogue := make([]Scene, 0, len(scenes))
	for _, scene := range scenes {
		if err := r.observe(scene.Ref); err != nil {
			return nil, err
		}
		dialogue = append(dialogue, scene.Scene)
	}
	return dialogue, nil
}

func (r *ChangeRun) GlossarySuggestions(base bool) ([]TermSuggestion, error) {
	scenes, err := r.glossaryDialogue(base)
	if err != nil {
		return nil, err
	}
	return glossarySuggestions(scenes), nil
}

func (r *ChangeRun) FindGlossaryTerm(base bool, term string, aliases []string) (GlossaryLookup, error) {
	lookup := GlossaryLookup{Matches: []GlossaryMatch{}, CaseVariants: []GlossarySpelling{}, NoteHistory: []GlossaryNote{}}
	forms := []string{term}
	if err := validateGlossaryTerm(term); err != nil {
		return lookup, err
	}
	for _, alias := range aliases {
		if err := validateGlossaryTerm(alias); err != nil {
			return lookup, sceneProblem(ErrInvalidTerm, "also", fmt.Sprintf("invalid phrase %q", alias))
		}
		if !slices.Contains(forms, alias) {
			forms = append(forms, alias)
		}
	}
	scenes, err := r.glossaryDialogue(base)
	if err != nil {
		return lookup, err
	}
	view := r.view(base)
	readings, err := view.pronunciations()
	if err != nil {
		return lookup, err
	}
	lookup.CaseVariants = glossarySpellings(scenes, term, readings)
	for _, spelling := range lookup.CaseVariants {
		if err := r.observe(glossaryReadingPrefix + spelling.Term); err != nil {
			return lookup, err
		}
	}
	history, err := view.glossaryNoteHistory(forms)
	if err != nil {
		return lookup, err
	}
	current := make(map[[2]string]*GlossaryNote)
	for _, note := range history {
		lookup.NoteHistory = append(lookup.NoteHistory, note)
		current[[2]string{note.Term, note.Voice}] = &note
	}
	for _, scene := range scenes {
		lines := scene.dialogueCues()
		for i, line := range lines {
			text := projectSpeech(line.Text).text
			var occurrences []glossaryOccurrence
			for _, form := range forms {
				for start := range glossaryPhraseStarts(text, form) {
					occurrences = append(occurrences, glossaryOccurrence{start, form})
				}
			}
			slices.SortStableFunc(occurrences, func(a, b glossaryOccurrence) int { return a.start - b.start })
			for _, occurrence := range occurrences {
				match := glossaryMatch(scene.Ref, lines, i)
				match.Form = occurrence.form
				match.Note = current[[2]string{match.Form, line.Voice}]
				lookup.Matches = append(lookup.Matches, match)
			}
		}
	}
	return lookup, nil
}

type glossaryOccurrence struct {
	start int
	form  string
}

func (v *Inspection) glossaryNoteHistory(terms []string) ([]GlossaryNote, error) {
	history, err := v.tx.glossaryNoteHistory(terms)
	if err != nil {
		return nil, err
	}
	if v.edits != nil {
		for _, note := range v.edits.glossaryNotes {
			if slices.Contains(terms, note.Term) {
				history = append(history, GlossaryNote{note.Term, note.Voice, note.Reading, note.Reason})
			}
		}
	}
	return history, nil
}

func (c *catalogTx) glossaryNoteHistory(terms []string) ([]GlossaryNote, error) {
	if c == nil || !c.hasPronunciationNotes {
		return nil, nil
	}
	// Pass the forms as one JSON parameter so searches with many aliases do
	// not depend on SQLite's placeholder limit.
	query := `SELECT term, voice, reading, reason FROM pronunciation_notes
		WHERE term IN (SELECT value FROM json_each(?)) ORDER BY position`
	encoded, err := json.Marshal(terms)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(query, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []GlossaryNote
	for rows.Next() {
		var note GlossaryNote
		if err := rows.Scan(&note.Term, &note.Voice, &note.Reading, &note.Reason); err != nil {
			return nil, err
		}
		history = append(history, note)
	}
	return history, rows.Err()
}

func (c *catalogTx) pronunciation(term string) (*string, error) {
	if c == nil || !c.hasSceneBook {
		return nil, nil
	}
	var reading string
	err := c.QueryRow(`SELECT reading FROM pronunciations WHERE term = ?`, term).Scan(&reading)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &reading, err
}

func (c *catalogTx) glossaryReadingVersion(ref string) (string, error) {
	if c == nil || !c.hasSceneBook {
		return "", nil
	}
	term, single := strings.CutPrefix(ref, glossaryReadingPrefix)
	if c.hasReadingVersions {
		var revision string
		var err error
		if single {
			err = c.QueryRow(`SELECT revision FROM pronunciation_revisions WHERE term = ?`, term).Scan(&revision)
		} else {
			err = c.QueryRow(`SELECT p.revision FROM pronunciation_revisions p
				JOIN content_revisions c ON c.revision = p.revision ORDER BY c.position DESC LIMIT 1`).Scan(&revision)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return revision, err
		}
	}
	if single {
		reading, err := c.pronunciation(term)
		if err != nil || reading == nil {
			return "", err
		}
		return "reading:" + *reading, nil
	}
	readings, err := c.pronunciations()
	if err != nil || len(readings) == 0 {
		return "", err
	}
	return fingerprint(readings), nil
}

func (c *catalogTx) currentGlossaryNote(term, voice string) (string, error) {
	if c == nil || !c.hasPronunciationNotes {
		return "", nil
	}
	var id string
	err := c.QueryRow(`SELECT id FROM pronunciation_notes WHERE term = ? AND voice = ?
		ORDER BY position DESC LIMIT 1`, term, voice).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (c *catalogTx) writeGlossaryEdits(edits *workingEdits, revision string) error {
	if len(edits.readings) > 0 {
		if err := c.ensureSceneBook(); err != nil {
			return err
		}
	}
	for _, term := range slices.Sorted(maps.Keys(edits.readings)) {
		if err := c.writeGlossaryReading(term, edits.readings[term], revision); err != nil {
			return err
		}
	}
	for _, note := range edits.glossaryNotes {
		current, err := c.currentGlossaryNote(note.Term, note.Voice)
		if err != nil {
			return err
		}
		note.Supersedes = current
		if err := c.insertPronunciationNote(note); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) writeGlossaryReading(term string, reading *string, revision string) error {
	if !c.hasReadingVersions {
		if _, err := c.Exec(pronunciationRevisionSchema); err != nil {
			return err
		}
		c.hasReadingVersions = true
	}
	if _, err := c.Exec(`INSERT INTO pronunciation_revisions(term, revision) VALUES (?, ?)
		ON CONFLICT(term) DO UPDATE SET revision = excluded.revision`, term, revision); err != nil {
		return err
	}
	if reading == nil {
		_, err := c.Exec(`DELETE FROM pronunciations WHERE term = ?`, term)
		return err
	}
	_, err := c.Exec(`INSERT INTO pronunciations(term, reading) VALUES (?, ?)
		ON CONFLICT(term) DO UPDATE SET reading = excluded.reading`, term, *reading)
	return err
}
