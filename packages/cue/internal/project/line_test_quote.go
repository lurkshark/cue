package project

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
	"unicode/utf8"
)

var (
	ErrTestTermMissing   = errors.New("term does not occur in the dialogue cue")
	ErrTestTermAmbiguous = errors.New("term occurs more than once in the dialogue cue")
)

type LineTestSummary struct {
	Canonical string `json:"canonical_text"`
	Excerpt   string `json:"excerpt,omitempty"`
	Spoken    string `json:"spoken_text"`
	Optional  bool   `json:"optional"`
}

func (v *Inspection) PrepareLineTest(sceneID, cueID, term string, now time.Time) (RecordingQuote, error) {
	request, line, err := v.compileLineTest(sceneID, cueID, term, CompileOptions{})
	if err != nil {
		return RecordingQuote{}, err
	}
	row := summarizeQuote(request)
	row.LineTestSummary = &line
	return v.freezeRecordingQuote(sceneID, request, row, now)
}

func (v *Inspection) compileLineTest(sceneID, cueID, term string, options CompileOptions) (CompiledRequest, LineTestSummary, error) {
	return v.compileVoiceLineTest(sceneID, cueID, "", term, options)
}

func (v *Inspection) compileVoiceLineTest(sceneID, cueID, voiceID, term string, options CompileOptions) (CompiledRequest, LineTestSummary, error) {
	scene, err := v.Scene(sceneID)
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, err
	}
	if scene.Retired {
		return CompiledRequest{}, LineTestSummary{}, sceneProblem(ErrSceneRetired, sceneID, "restore the scene before testing a line")
	}
	index, err := dialogueIndex(scene.Scene, cueID)
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, sceneProblem(ErrAuditionLine, cueID, "choose a dialogue line in "+scene.Ref)
	}
	cue := scene.Cues[index]
	entries, err := v.pronunciations()
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, err
	}
	line, err := lineTestText(cue, term, compileReadings(entries))
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, err
	}
	if voiceID == "" {
		voiceID = cue.Voice
	}
	if voiceID == "" {
		return CompiledRequest{}, LineTestSummary{}, sceneProblem(ErrVoiceMissing, cueID, "assign a voice to the cue before testing its reading")
	}
	voice, err := v.Voice(voiceID)
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, err
	}
	ref, err := v.compileReference(voiceID, seedSlot(1), options)
	if err != nil {
		return CompiledRequest{}, LineTestSummary{}, err
	}
	canonical := line.Canonical
	if line.Excerpt != "" {
		canonical = line.Excerpt
	}
	request := CompiledRequest{
		Prompt:     fmt.Sprintf("Use the voice in %s for one dry reading. Use no music, effects, or ambience. Speak only the dialogue below, once.\nVoice direction: %s\nDialogue: %s", ref.Slot, voice.Direction, line.Spoken),
		References: []CompiledReference{ref},
		audition:   &AuditionSource{Cue: cueID, Voice: voiceID, Term: term, Canonical: canonical, LineTest: &line},
		durationMS: int64(len(transcriptWords(line.Spoken, 0)))*500 + 1000,
		guidance:   "Compare existing pronunciation evidence first. This optional test is priced separately from the scene.",
	}
	request, err = v.compileSample(request, lineTestJob, seedLineTest)
	return request, line, err
}

func lineTestText(cue Cue, term string, readings readingMatcher) (LineTestSummary, error) {
	line := LineTestSummary{Canonical: cue.Text, Optional: true}
	if term != "" {
		if !glossaryTextValid(term) {
			return line, sceneProblem(ErrTestTermMissing, cue.ID, "supply an exact whole term or phrase")
		}
		starts := slices.Collect(glossaryPhraseStarts(cue.Text, term))
		switch len(starts) {
		case 0:
			return line, sceneProblem(ErrTestTermMissing, cue.ID, fmt.Sprintf("%q does not occur in this cue", term))
		case 1:
			line.Excerpt = contextualExcerpt(cue.Text, starts[0], starts[0]+len(term), readings)
		default:
			return line, sceneProblem(ErrTestTermAmbiguous, cue.ID, fmt.Sprintf("%q matches %d occurrences in this cue", term, len(starts)))
		}
		cue.Text = line.Excerpt
	}
	spoken, _, err := seedReading(cue, "", readings)
	if err != nil {
		return line, sceneProblem(ErrAuditionLine, cue.ID, err.Error())
	}
	if words := len(transcriptWords(spoken, 0)); words < 1 || words > 25 {
		return line, sceneProblem(ErrAuditionLine, cue.ID, "choose an excerpt that reads as 1–25 words after pronunciation")
	}
	line.Spoken = spoken
	return line, nil
}

// Excerpt boundaries follow the glossary's word rules and stay outside
// substitutions, so a phrase has the same reading here as in the full line.
func contextualExcerpt(text string, first, last int, readings readingMatcher) string {
	var cuts []int
	for start := 0; start < len(text); {
		if glossaryBoundary(text, start) {
			cuts = append(cuts, start)
		}
		if reading, ok := readings.match(text, start); ok {
			start += len(reading.Term)
		} else {
			_, size := utf8.DecodeRuneInString(text[start:])
			start += size
		}
	}
	cuts = append(cuts, len(text))
	start := cuts[sort.SearchInts(cuts, first+1)-1]
	end := cuts[sort.SearchInts(cuts, last)]
	// Try at most five neighboring words on each side. Jump directly to word
	// boundaries so long runs of surrounding punctuation take a single step.
	words := transcriptWords(text, 0)
	before := sort.Search(len(words), func(i int) bool { return words[i].end > start })
	after := sort.Search(len(words), func(i int) bool { return words[i].first >= end })
	leftLimit, rightLimit := max(0, before-5), min(len(words), after+5)
	grow := func(start, end int) bool {
		candidate := text[start:end]
		spoken, _ := readings.render(candidate, spokenProjection{text: candidate})
		return len(transcriptWords(spoken, 0)) <= 25
	}
	for before > leftLimit || after < rightLimit {
		if before > leftLimit {
			before--
			next := cuts[sort.SearchInts(cuts, words[before].first+1)-1]
			if grow(next, end) {
				start = next
			} else {
				before = leftLimit
			}
		}
		if after < rightLimit {
			next := cuts[sort.SearchInts(cuts, words[after].end)]
			after++
			if grow(start, next) {
				end = next
			} else {
				after = rightLimit
			}
		}
	}
	return text[start:end]
}
