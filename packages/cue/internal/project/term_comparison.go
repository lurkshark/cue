package project

import (
	"cmp"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrTermSelector = errors.New("invalid term comparison selector")

type TermMatch struct {
	GlossaryMatch
	Occurrence   int    `json:"occurrence"`
	Ref          string `json:"ref,omitempty"`
	SourceDigest string `json:"source_digest,omitempty"`
	Stage        string `json:"stage,omitempty"`
	Timing       string `json:"timing"`
	*TranscriptRange
	Take          Take         `json:"-"`
	ResultWindows []ReviewSpan `json:"result_windows,omitempty"`
}

func (p *Project) CompareTerm(term string, selectors []ComparisonSelector) (Identity, []TermMatch, error) {
	if !glossaryTextValid(term) {
		return Identity{}, nil, ErrInvalidTerm
	}
	manual := make(map[ComparisonLine]TranscriptRange, len(selectors))
	for _, selector := range selectors {
		line := selector.ComparisonLine
		if _, exists := manual[line]; exists {
			return Identity{}, nil, sceneProblem(ErrTermSelector, line.Scene+":"+line.Cue, "supply --at once per cue")
		}
		manual[line] = TranscriptRange{selector.StartMS, selector.EndMS}
	}

	identity := p.initial
	matches := []TermMatch{}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return identity, nil, err
	}
	if tx != nil {
		defer tx.close()
		identity, err = tx.identity(identity)
		if err != nil {
			return identity, nil, err
		}
		scenes, err := tx.activeSceneDocuments(true)
		if err != nil {
			return identity, nil, err
		}
		selections, err := tx.rawSelections()
		if err != nil {
			return identity, nil, err
		}
		for _, scene := range scenes {
			takeID := selections[strings.TrimPrefix(scene.Ref, ScenePrefix)][performanceJob]
			matches, err = tx.appendTermMatches(matches, scene, term, takeID, manual, true)
			if err != nil {
				return identity, nil, err
			}
		}
	}
	for _, selector := range selectors {
		if _, unused := manual[selector.ComparisonLine]; unused {
			return identity, nil, sceneProblem(ErrTermSelector, selector.Scene+":"+selector.Cue, "the active cue has no occurrence of the requested term")
		}
	}
	return identity, matches, nil
}

func (v *Inspection) TermMatches(term, sceneRef string) ([]TermMatch, error) {
	if !glossaryTextValid(term) {
		return nil, sceneProblem(ErrInvalidTerm, term, "supply a nonblank whole term or phrase")
	}
	scenes, err := v.ScopedScenes(sceneRef)
	if err != nil {
		return nil, err
	}
	matches := []TermMatch{}
	if len(scenes) == 0 {
		return matches, nil
	}
	selections, err := v.tx.rawSelections()
	if err != nil {
		return nil, err
	}
	for _, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		stagedDocument := v.edits != nil && v.edits.scenes[id].Ref != ""
		matches, err = v.tx.appendTermMatches(matches, scene.Scene, term, selections[id][performanceJob], nil, !stagedDocument)
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}

func (c *catalogTx) appendTermMatches(matches []TermMatch, scene Scene, term, takeID string, manual map[ComparisonLine]TranscriptRange, useAlignment bool) ([]TermMatch, error) {
	lines := scene.dialogueCues()
	speech := make([]string, len(lines))
	for i, line := range lines {
		speech[i] = projectSpeech(line.Text).text
	}
	var take Take
	var aligned [][]wordPair
	for i, line := range lines {
		starts := slices.Collect(glossaryPhraseStarts(speech[i], term))
		if len(starts) == 0 {
			continue
		}
		key := ComparisonLine{Scene: scene.Ref, Cue: line.ID}
		subject := scene.Ref + ":" + line.ID
		span, explicit := manual[key]
		if explicit && len(starts) != 1 {
			return nil, sceneProblem(ErrTermSelector, subject, "the cue contains multiple occurrences of the requested term")
		}
		if takeID != "" && take.Ref == "" {
			var err error
			take, err = c.take(takeID)
			if err != nil {
				return nil, err
			}
		}
		if explicit {
			if take.Ref == "" {
				return nil, sceneProblem(ErrTermSelector, subject, "the scene has no selected performance take")
			}
			if span.StartMS < 0 || span.EndMS <= span.StartMS || span.EndMS > take.DurationMS || !playableTranscriptRange(take, span) {
				return nil, sceneProblem(ErrComparisonRange, subject, "check the duration of "+take.Ref)
			}
			delete(manual, key)
		} else if useAlignment && take.Ref != "" && aligned == nil {
			var err error
			aligned, err = c.termAlignment(take, scene, speech)
			if err != nil {
				return nil, err
			}
		}
		base := TermMatch{GlossaryMatch: glossaryMatch(scene.Ref, lines, i), Take: take, Timing: "untimed"}
		if take.Ref != "" {
			base.Ref, base.SourceDigest, base.Stage = take.Ref, take.Digest, RawReviewStage
		}
		for ordinal, start := range starts {
			match := base
			match.Occurrence = ordinal + 1
			if explicit {
				match.Timing, match.TranscriptRange = TimingExplicit, &span
			} else if aligned != nil {
				if estimate := estimateTermRange(take, aligned[i], start, start+len(term)); estimate != nil {
					match.Timing, match.TranscriptRange = TimingEstimated, estimate
				}
			}
			matches = append(matches, match)
		}
	}
	return matches, nil
}

// MapTermTiming projects each canonical match onto the supplied audio's
// immediate 48 kHz clock. Keep one row per occurrence, even for repeated audio.
func (m *TermMatch) MapTermTiming(spans []media.AudioSpan, digest, stage string) {
	m.Ref, m.SourceDigest, m.Stage = "", digest, stage
	if m.TranscriptRange == nil {
		return
	}
	start, end := sourceInterval(m.Take.ProbeResult, m.StartMS, m.EndMS)
	owned := slices.DeleteFunc(slices.Clone(spans), func(span media.AudioSpan) bool {
		return span.SourceRef != m.Take.Ref || span.SourceDigest != m.Take.Digest
	})
	mapped := projectEvidence(owned, start, end)
	if len(mapped) == 1 && mapped[0].source == (ReviewSpan{start, end}) {
		window := mapped[0].window()
		m.ResultWindows = []ReviewSpan{window}
		m.TranscriptRange = &TranscriptRange{
			StartMS: media.FloorMS(window.StartFrame, media.StereoRate),
			EndMS:   media.DurationMS(window.EndFrame, media.StereoRate),
		}
		return
	}
	m.Timing, m.TranscriptRange = "untimed", nil
	for _, part := range mapped {
		m.ResultWindows = append(m.ResultWindows, part.window())
	}
	slices.SortFunc(m.ResultWindows, func(a, b ReviewSpan) int {
		return cmp.Or(cmp.Compare(a.StartFrame, b.StartFrame), cmp.Compare(a.EndFrame, b.EndFrame))
	})
}

func (c *catalogTx) termAlignment(take Take, scene Scene, speech []string) ([][]wordPair, error) {
	byCue := make([][]wordPair, len(speech))
	id, body, err := c.currentTranscript(take)
	if err != nil || id == "" {
		return byCue, err
	}
	alignment, err := loadAlignment(take, scene, id, body)
	if err != nil {
		return nil, err
	}
	// Align the canonical words in the same projection used for lookup so
	// acting tags cannot shift the offsets or count as spoken evidence.
	for i := range alignment.Matches {
		alignment.Matches[i].ScriptText = speech[i]
	}
	pairs, _, _ := alignment.alignedWords()
	for _, pair := range pairs {
		if pair.script != nil && pair.heard != nil {
			cue := pair.script.group
			byCue[cue] = append(byCue[cue], pair)
		}
	}
	return byCue, nil
}

func estimateTermRange(take Take, pairs []wordPair, start, end int) *TranscriptRange {
	// Pair by script position, including substitutions, so each occurrence
	// has its own estimate even when the transcript uses a different spelling.
	first := sort.Search(len(pairs), func(i int) bool { return pairs[i].script.end > start })
	last := sort.Search(len(pairs), func(i int) bool { return pairs[i].script.first >= end })
	if first >= last {
		return nil
	}
	span := TranscriptRange{pairs[first].heard.span.StartMS, pairs[last-1].heard.span.EndMS}
	if !playableTranscriptRange(take, span) {
		// At low source rates, a word's interpolated bounds can select no frames.
		return nil
	}
	return &span
}
