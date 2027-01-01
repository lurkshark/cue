package project

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
)

const pronunciationNoteSchema = `
CREATE TABLE IF NOT EXISTS pronunciation_notes (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	term TEXT NOT NULL,
	voice TEXT NOT NULL,
	reading TEXT NOT NULL,
	reason TEXT NOT NULL,
	evidence TEXT NOT NULL,
	supersedes TEXT UNIQUE REFERENCES pronunciation_notes(id)
) STRICT;
CREATE INDEX IF NOT EXISTS pronunciation_notes_by_term ON pronunciation_notes(term, position);
CREATE UNIQUE INDEX IF NOT EXISTS pronunciation_note_roots ON pronunciation_notes(term, voice) WHERE supersedes IS NULL;`

var ErrPronunciationNote = errors.New("invalid pronunciation note")

type PronunciationNote struct {
	ID         string `json:"id"`
	Term       string `json:"term"`
	Voice      string `json:"voice"`
	Reading    string `json:"reading"`
	Reason     string `json:"reason"`
	Evidence   string `json:"evidence"`
	Supersedes string `json:"supersedes,omitempty"`
}

type TermVariants struct {
	Intentional []PronunciationNote `json:"intentional_variants"`
	Prior       []PronunciationNote `json:"prior_variants"`
	Unreviewed  []GlossaryLine      `json:"unreviewed"`
}

func (tx *catalogTx) pronunciationNoteTerms() ([]string, error) {
	if !tx.hasPronunciationNotes {
		return nil, nil
	}
	rows, err := tx.Query(`SELECT term FROM pronunciation_notes GROUP BY term ORDER BY MIN(position)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var terms []string
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, err
		}
		terms = append(terms, term)
	}
	return terms, rows.Err()
}

func (tx *catalogTx) termVariants(term string) (TermVariants, error) {
	variants := TermVariants{Intentional: []PronunciationNote{}, Prior: []PronunciationNote{}, Unreviewed: []GlossaryLine{}}
	if tx == nil || !tx.hasPronunciationNotes {
		return variants, nil
	}
	rows, err := tx.Query(`SELECT n.id, n.term, n.voice, n.reading, n.reason, n.evidence, COALESCE(n.supersedes, ''),
		EXISTS(SELECT 1 FROM pronunciation_notes s WHERE s.supersedes = n.id)
		FROM pronunciation_notes n WHERE n.term = ? ORDER BY n.position`, term)
	if err != nil {
		return variants, err
	}
	defer rows.Close()
	for rows.Next() {
		var note PronunciationNote
		var superseded bool
		if err := rows.Scan(&note.ID, &note.Term, &note.Voice, &note.Reading, &note.Reason, &note.Evidence, &note.Supersedes, &superseded); err != nil {
			return variants, err
		}
		if superseded {
			variants.Prior = append(variants.Prior, note)
		} else {
			variants.Intentional = append(variants.Intentional, note)
		}
	}
	return variants, rows.Err()
}

func (v *TermVariants) addUnreviewed(line GlossaryLine) {
	if !slices.ContainsFunc(v.Intentional, func(note PronunciationNote) bool { return note.Voice == line.Voice }) {
		v.Unreviewed = append(v.Unreviewed, line)
	}
}

func (p *Project) SavePronunciationNote(note PronunciationNote) (Identity, PronunciationNote, []GlossaryLine, error) {
	invalid := func(reason string) error { return sceneProblem(ErrPronunciationNote, note.Term, reason) }
	if !glossaryTextValid(note.Term) || strings.ContainsAny(note.Term, "[]") {
		return Identity{}, note, nil, ErrInvalidTerm
	}
	if !glossaryTextValid(note.Reading) || strings.ContainsAny(note.Reading, "[]<>") {
		return Identity{}, note, nil, ErrInvalidReading
	}
	if !glossaryTextValid(note.Reason) {
		return Identity{}, note, nil, invalid("supply a nonblank --reason explaining the variant")
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, note, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	if _, err := tx.requireVoice(note.Voice); err != nil {
		return Identity{}, note, nil, err
	}
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return Identity{}, note, nil, err
	}
	affected := []GlossaryLine{}
	for _, scene := range scenes {
		for _, line := range findSceneTerm(scene, note.Term) {
			if line.Voice == note.Voice {
				affected = append(affected, line.GlossaryLine)
			}
		}
	}
	if len(affected) == 0 {
		return Identity{}, note, nil, invalid("choose a speaker with an active occurrence of the term")
	}
	variants, err := tx.termVariants(note.Term)
	if err != nil {
		return Identity{}, note, nil, err
	}
	var current string
	for _, saved := range variants.Intentional {
		if saved.Voice == note.Voice {
			current = saved.ID
			break
		}
	}
	if current != note.Supersedes {
		return Identity{}, note, nil, invalid("supply the current note for this speaker and term as the note to supersede")
	}
	take, err := tx.requireTake(note.Evidence)
	if err != nil {
		return Identity{}, note, nil, err
	}
	view := Inspection{tx: tx, project: p}
	relevant, err := view.pronunciationTakeContains(take, note.Voice, note.Term)
	if err != nil {
		return Identity{}, note, nil, err
	}
	if !relevant || p.checkOriginal(take) != RecordingUsable {
		return Identity{}, note, nil, invalid("cite an intact take containing this term for the selected speaker")
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, note, nil, err
	}
	note.ID = "pronunciation_" + rand.Text()
	if err := tx.insertPronunciationNote(note); err != nil {
		return Identity{}, note, nil, err
	}
	return identity, note, affected, tx.Commit()
}

func (tx *catalogTx) insertPronunciationNote(note PronunciationNote) error {
	if !tx.hasPronunciationNotes {
		if _, err := tx.Exec(pronunciationNoteSchema); err != nil {
			return err
		}
		tx.hasPronunciationNotes = true
	}
	_, err := tx.Exec(`INSERT INTO pronunciation_notes (id, term, voice, reading, reason, evidence, supersedes)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
		note.ID, note.Term, note.Voice, note.Reading, note.Reason, note.Evidence, note.Supersedes)
	return err
}

func (v *Inspection) pronunciationTakeContains(take Take, voice, term string) (bool, error) {
	if take.isAudition() {
		inputs, err := v.tx.auditionReceiptInputs(take)
		if err != nil {
			return false, err
		}
		canonical, voices, err := v.auditionSpeech(take, inputs)
		return slices.Contains(voices, voice) && hasPronunciationTerm(canonical, term), err
	}
	if take.Job != performanceJob {
		return false, nil
	}
	scene, err := v.tx.pronunciationTakeScene(take)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(findSceneTerm(scene.Scene, term), func(line GlossaryMatch) bool { return line.Voice == voice }), nil
}

func (tx *catalogTx) pronunciationTakeScene(take Take) (InspectionScene, error) {
	id := strings.TrimPrefix(take.Scene, ScenePrefix)
	items, err := tx.recordedSceneTakes(id)
	if err != nil {
		return InspectionScene{}, err
	}
	item := takeForSwitch(items, strings.TrimPrefix(take.Ref, TakePrefix))
	if item.sceneRevision == "" {
		return InspectionScene{}, nil
	}
	stored, err := tx.sceneAt(id, item.sceneRevision)
	if err != nil {
		return InspectionScene{}, err
	}
	return stored.inspectionScene()
}

func hasPronunciationTerm(text, term string) bool {
	for range glossaryPhraseStarts(text, term) {
		return true
	}
	return false
}
