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

type TermComparison struct {
	Identity
	TermVariants
	Source  ReviewSource
	Matches []TermMatch
}

func (p *Project) CompareTerm(term string, selectors []ComparisonSelector, takeRef string) (TermComparison, error) {
	var result TermComparison
	if !glossaryTextValid(term) {
		return result, ErrInvalidTerm
	}
	manual := make(map[ComparisonLine]TranscriptRange, len(selectors))
	for _, selector := range selectors {
		line := selector.ComparisonLine
		if _, exists := manual[line]; exists {
			return result, sceneProblem(ErrTermSelector, line.Scene+":"+line.Cue, "supply --at once per cue")
		}
		manual[line] = TranscriptRange{selector.StartMS, selector.EndMS}
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return result, err
	}
	if tx != nil {
		defer tx.close()
	}
	result.Identity, err = tx.identity(p.initial)
	if err != nil {
		return result, err
	}
	result.Matches, err = tx.rawTermMatches(term, takeRef, manual)
	if err != nil {
		return result, err
	}
	for _, selector := range selectors {
		if _, unused := manual[selector.ComparisonLine]; unused {
			return result, sceneProblem(ErrTermSelector, selector.Scene+":"+selector.Cue, "the selected script has no occurrence of the requested term in this cue")
		}
	}
	err = tx.classifyTermComparison(term, &result)
	return result, err
}

func (tx *catalogTx) rawTermMatches(term, takeRef string, manual map[ComparisonLine]TranscriptRange) ([]TermMatch, error) {
	matches := []TermMatch{}
	if takeRef != "" {
		take, err := tx.requireTake(takeRef)
		if err != nil {
			return nil, err
		}
		if take.Job != performanceJob {
			return nil, sceneProblem(ErrTermSelector, takeRef, "choose a retained performance take")
		}
		scene, err := tx.pronunciationTakeScene(take)
		if err != nil {
			return nil, err
		}
		return tx.appendTermMatches(matches, scene.Scene, term, strings.TrimPrefix(take.Ref, TakePrefix), manual, scene.Revision, true)
	}
	if tx == nil {
		return matches, nil
	}
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return nil, err
	}
	selections, err := tx.rawSelections()
	if err != nil {
		return nil, err
	}
	for _, scene := range scenes {
		takeID := selections[strings.TrimPrefix(scene.Ref, ScenePrefix)][performanceJob]
		matches, err = tx.appendTermMatches(matches, scene, term, takeID, manual, "", true)
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}

func (tx *catalogTx) classifyTermComparison(term string, result *TermComparison) error {
	variants, err := tx.termVariants(term)
	if err != nil {
		return err
	}
	seen := make(map[GlossaryLine]bool)
	for _, match := range result.Matches {
		if !seen[match.GlossaryLine] {
			variants.addUnreviewed(match.GlossaryLine)
			seen[match.GlossaryLine] = true
		}
	}
	result.TermVariants = variants
	return nil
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
		matches, err = v.tx.appendTermMatches(matches, scene.Scene, term, selections[id][performanceJob], nil, scene.Revision, !stagedDocument)
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}

func (c *catalogTx) appendTermMatches(matches []TermMatch, scene Scene, term, takeID string, manual map[ComparisonLine]TranscriptRange, sceneRevision string, useAlignment bool) ([]TermMatch, error) {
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
		}
		var confirmed *TakeMark
		if !explicit && useAlignment && take.Ref != "" && len(starts) == 1 && sceneRevision != "" {
			// A focused comparison can use a confirmed whole line if the
			// term has only one occurrence within that line.
			mark, err := c.takeMark(take, line.ID)
			if err != nil {
				return nil, err
			}
			if mark != nil && mark.Digest == take.Digest && mark.StartMS < mark.EndMS {
				confirmed = mark
			}
		}
		if !explicit && confirmed == nil && useAlignment && take.Ref != "" && aligned == nil {
			var err error
			aligned, err = c.termAlignment(take, scene, speech, sceneRevision)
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
			switch {
			case explicit:
				match.Timing, match.TranscriptRange = TimingExplicit, &span
			case confirmed != nil:
				match.Timing = timingConfirmed
				match.TranscriptRange = &TranscriptRange{confirmed.StartMS, confirmed.EndMS}
			case aligned != nil:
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

func (c *catalogTx) termAlignment(take Take, scene Scene, speech []string, revision string) ([][]wordPair, error) {
	byCue := make([][]wordPair, len(speech))
	var id, body string
	var err error
	if revision == "" {
		id, body, err = c.currentTranscript(take)
	} else {
		id, body, err = c.transcriptAt(take, revision)
	}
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

// Capture confirmed dialogue ranges from the exact chapter timeline assembled
// into the saved master. Store frame bounds so replay never rounds a cut.
func (v *Inspection) confirmedDeliveryLines(chapter programScene, audio media.Audio) (map[string]ReviewSpan, error) {
	if !v.tx.hasTakeMarks {
		return nil, nil
	}
	take, _, err := v.placementPerformance(chapter.scene)
	if err != nil || take.Ref == "" {
		return nil, err
	}
	settings, err := v.placementSettings(chapter.id)
	if err != nil {
		return nil, err
	}
	spans := []media.AudioSpan{}
	for span := range audio.Contributors() {
		// The retained layered manifest identifies its dialogue take
		// separately from its named layers.
		if span.SourceDigest == take.Digest && span.Name == "" &&
			(span.SourceRef == take.Ref || span.SourceRef == "" && settings.Layered != nil) {
			spans = append(spans, span)
		}
	}
	replacements, err := v.ResolvedPlacements(chapter.id, settings.Placements)
	if err != nil {
		return nil, err
	}
	lines := make(map[string]ReviewSpan)
	for _, cue := range chapter.scene.dialogueCues() {
		mark, err := v.tx.takeMark(take, cue.ID)
		if err != nil {
			return nil, err
		}
		if mark == nil || mark.Digest != take.Digest || mark.StartMS >= mark.EndMS {
			continue
		}
		start, end := sourceInterval(take.ProbeResult, mark.StartMS, mark.EndMS)
		mapped := projectEvidence(spans, start, end)
		if end <= start || len(mapped) != 1 || mapped[0].source != (ReviewSpan{start, end}) {
			continue
		}
		window := mapped[0].window()
		if slices.ContainsFunc(replacements, func(p Placement) bool {
			return p.ReplaceMS > 0 && p.StartFrame < window.EndFrame &&
				p.StartFrame+media.FrameAtMS(p.ReplaceMS, media.StereoRate) > window.StartFrame
		}) {
			continue
		}
		lines[cue.ID] = window
	}
	return lines, nil
}

func (p *Project) CompareDeliveryTerm(term string, selectors []ComparisonSelector) (TermComparison, error) {
	var result TermComparison
	if !glossaryTextValid(term) {
		return result, ErrInvalidTerm
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return result, err
	}
	if tx != nil {
		defer tx.close()
	}
	saved, err := tx.latestProgramRender()
	if err != nil {
		return result, err
	}
	if saved.Ref == "" {
		return result, sceneProblem(ErrProgramMissing, "program", "save a master with cue render program before comparing delivery terms")
	}
	source := saved.delivery(tx.projectID).reviewSource()
	result.Source = source
	if err := p.verifyMasterWAV(source.Ref, source.Digest); err != nil {
		return result, err
	}
	result.Identity, err = tx.identity(p.initial)
	if err != nil {
		return result, err
	}
	result.Matches, err = tx.deliveryTermMatches(saved, source, term, selectors)
	if err == nil {
		err = tx.classifyTermComparison(term, &result)
	}
	return result, err
}

func (tx *catalogTx) deliveryTermMatches(saved savedProgramRender, source ReviewSource, term string, selectors []ComparisonSelector) ([]TermMatch, error) {
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return nil, err
	}
	revisions := make(map[string]string, len(scenes))
	for _, scene := range scenes {
		doc, err := tx.scene(strings.TrimPrefix(scene.Ref, ScenePrefix))
		if err != nil {
			return nil, err
		}
		revisions[scene.Ref] = doc.revision
	}
	chapters := make(map[string]ProgramChapter, len(saved.Manifest.Chapters))
	for _, chapter := range saved.Manifest.Chapters {
		chapters[chapter.Scene] = chapter
	}
	matches := []TermMatch{}
	for _, scene := range scenes {
		matches, err = tx.appendTermMatches(matches, scene, term, "", nil, "", false)
		if err != nil {
			return nil, err
		}
	}
	occurrences := make(map[ComparisonLine]int)
	for _, match := range matches {
		occurrences[ComparisonLine{Scene: match.Scene, Cue: match.Cue}]++
	}
	manual := make(map[ComparisonLine]ReviewSpan, len(selectors))
	for _, selector := range selectors {
		cue := selector.ComparisonLine
		chapter, exists := chapters[cue.Scene]
		if !exists || occurrences[cue] != 1 {
			return nil, sceneProblem(ErrTermSelector, cue.Cue, "choose a delivery chapter and an active cue with one matching occurrence")
		}
		if _, repeated := manual[cue]; repeated {
			return nil, sceneProblem(ErrTermSelector, cue.Cue, "supply --at once per cue")
		}
		frames := chapter.EndFrame - chapter.StartFrame
		start, end := media.FrameAtMS(selector.StartMS, media.StereoRate), media.FrameAtMS(selector.EndMS, media.StereoRate)
		if selector.StartMS < 0 || selector.EndMS > media.DurationMS(frames, media.StereoRate) || start >= min(end, frames) {
			return nil, sceneProblem(ErrTermSelector, cue.Cue, "use a nonempty range within this delivery chapter's duration")
		}
		manual[cue] = ReviewSpan{start, min(end, frames)}
	}
	for i := range matches {
		match := &matches[i]
		match.Ref, match.SourceDigest, match.Stage = source.Ref, source.Digest, source.Stage
		cue := ComparisonLine{Scene: match.Scene, Cue: match.Cue}
		chapter, exists := chapters[match.Scene]
		if !exists {
			continue
		}
		window, explicit := manual[cue]
		switch {
		case explicit:
			match.Timing = TimingExplicit
		case saved.Delivery != nil && occurrences[cue] == 1 && revisions[match.Scene] == chapter.SceneRevision:
			window = saved.Delivery.Lines[match.Scene][match.Cue]
			if window.EndFrame <= window.StartFrame {
				continue
			}
			match.Timing = "confirmed"
		default:
			continue
		}
		window.StartFrame += chapter.StartFrame
		window.EndFrame += chapter.StartFrame
		match.ResultWindows = []ReviewSpan{window}
		match.TranscriptRange = &TranscriptRange{
			StartMS: media.FloorMS(window.StartFrame, media.StereoRate),
			EndMS:   media.DurationMS(window.EndFrame, media.StereoRate),
		}
	}
	return matches, nil
}
