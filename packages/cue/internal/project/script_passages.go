package project

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type ScriptGap struct {
	Edited    bool           `json:"-"`
	Effect    TimingPosition `json:"effect"`
	Line      TimingPosition `json:"line"`
	PlannedMS *int64         `json:"planned_ms"`
	ActualMS  *int64         `json:"actual_ms"`
}

func (r *ChangeRun) selectedPerformance(scene string, base bool) (Take, error) {
	ref, err := r.takeSelection(strings.TrimPrefix(scene, ScenePrefix), performanceJob, base)
	if err != nil || ref == "" {
		return Take{}, err
	}
	return r.Take(ref, base)
}

func (r *ChangeRun) ReviewGap(sceneRef, effectID, lineID string, base bool) (ScriptGap, Take, error) {
	var result ScriptGap
	scene, err := r.Scene(sceneRef, base, true)
	if err != nil {
		return result, Take{}, err
	}
	effect, line := timingCue(scene.Cues, effectID), timingCue(scene.Cues, lineID)
	if !isTimingSound(effect) {
		return result, Take{}, sceneProblem(ErrTimingCue, effectID, "choose a sound cue in "+scene.Ref)
	}
	if line.Kind != "dialogue" {
		return result, Take{}, sceneProblem(ErrTimingCue, lineID, "choose a dialogue cue in "+scene.Ref)
	}
	result.Effect = TimingPosition{Cue: effect.ID, PlannedStartMS: effect.StartMS, Timing: "unknown"}
	result.Line = TimingPosition{Cue: line.ID, PlannedStartMS: line.StartMS, Timing: "unknown"}
	if line.StartMS != nil && effect.StartMS != nil {
		result.PlannedMS = new(*line.StartMS - *effect.StartMS)
	}
	take, err := r.selectedPerformance(scene.Ref, base)
	if err != nil || take.Ref == "" {
		return result, take, err
	}
	edit, err := r.passageEdit(scene.Ref, take, base)
	if err != nil {
		return result, take, err
	}
	result.Edited = edit != nil
	marks, err := r.Marks(take, base)
	if err != nil {
		return result, take, err
	}
	var hasLineMark bool
	for _, mark := range marks {
		offset := &mark.StartMS
		if edit != nil {
			offset, _ = edit.mapPosition(take, mark.StartMS, mark.EndMS)
		}
		switch mark.Name {
		case effectID:
			if offset != nil {
				result.Effect.StartMS, result.Effect.Timing = offset, timingConfirmed
			}
		case lineID:
			hasLineMark = true
			if offset != nil {
				result.Line.StartMS, result.Line.Timing = offset, timingConfirmed
			}
		}
	}
	if result.Line.StartMS == nil && !hasLineMark {
		alignment, err := r.passageAlignment(take, scene, base)
		if err != nil {
			return result, take, err
		}
		alignment.matchWords(take)
		for _, match := range alignment.Matches {
			if match.Cue == lineID && match.TranscriptRange != nil {
				if edit == nil {
					result.Line.StartMS, result.Line.Timing = &match.StartMS, TimingEstimated
				} else if parts := edit.mapRanges(take, *match.TranscriptRange); len(parts) != 0 {
					result.Line.StartMS, result.Line.Timing = new(mappedPassageRange(parts[0]).StartMS), TimingEstimated
				}
				break
			}
		}
	}
	result.SetActual()
	return result, take, nil
}

func (g *ScriptGap) SetActual() {
	if g.Line.StartMS != nil && g.Effect.StartMS != nil {
		g.ActualMS = new(*g.Line.StartMS - *g.Effect.StartMS)
	}
}

func (r *ChangeRun) passageAlignment(take Take, scene InspectionScene, base bool) (Alignment, error) {
	records, err := r.transcripts(take, base)
	if err != nil {
		return Alignment{}, err
	}
	lines := scene.dialogueCues()
	for _, record := range slices.Backward(records) {
		alignment, err := record.alignment(take)
		if err != nil {
			return Alignment{}, err
		}
		sameScript := len(lines) == len(alignment.Matches)
		for i := 0; sameScript && i < len(lines); i++ {
			match := alignment.Matches[i]
			line := lines[i]
			sameScript = match.Cue == line.ID && match.Voice == line.Voice && match.ScriptText == line.Text
		}
		if sameScript {
			return alignment, nil
		}
	}
	return Alignment{}, nil
}

type ScriptPassage struct {
	GlossaryMatch
	Timing     string `json:"timing"`
	Occurrence int    `json:"occurrence,omitempty"`
	*TranscriptRange
	Take         Take              `json:"-"`
	Parts        []TranscriptRange `json:"parts,omitempty"`
	Edited       bool              `json:"-"`
	EditedFrames []ReviewSpan      `json:"-"`
}

func (r *ChangeRun) reviewScenes(base bool) ([]InspectionScene, error) {
	scenes, err := r.Scenes(base, true)
	if err != nil {
		return nil, err
	}
	for _, scene := range scenes {
		if err := r.observe(scene.Ref); err != nil {
			return nil, err
		}
	}
	return scenes, nil
}

func manualPassages(selectors []ComparisonSelector) (map[ComparisonLine]TranscriptRange, error) {
	selected := make(map[ComparisonLine]TranscriptRange, len(selectors))
	for _, selector := range selectors {
		key := selector.ComparisonLine
		if _, exists := selected[key]; exists {
			return nil, sceneProblem(ErrTermSelector, key.Scene+":"+key.Cue, "supply one range per line")
		}
		selected[key] = TranscriptRange{selector.StartMS, selector.EndMS}
	}
	return selected, nil
}

func explicitPassage(passage *ScriptPassage, span TranscriptRange, edit *passageEditMap) error {
	if edit != nil {
		if span.StartMS < 0 || span.EndMS <= span.StartMS || span.EndMS > (edit.frames+47)/48 {
			return sceneProblem(ErrComparisonRange, passage.Scene+":"+passage.Cue, "choose a nonempty range on the edit clock")
		}
		passage.Timing, passage.TranscriptRange = TimingExplicit, &span
		edit.remap(passage)
		return nil
	}
	take := passage.Take
	if take.Ref == "" || span.StartMS < 0 || span.EndMS <= span.StartMS || span.EndMS > take.DurationMS || !playableTranscriptRange(take, span) {
		return sceneProblem(ErrComparisonRange, passage.Scene+":"+passage.Cue, "choose a nonempty range in the selected performance")
	}
	passage.Timing, passage.TranscriptRange = TimingExplicit, &span
	return nil
}

func comparisonMarks(marks []TakeMark) map[string]TranscriptRange {
	byCue := make(map[string]TranscriptRange, len(marks))
	for _, mark := range marks {
		if mark.StartMS < mark.EndMS {
			byCue[mark.Name] = TranscriptRange{mark.StartMS, mark.EndMS}
		}
	}
	return byCue
}

func (r *ChangeRun) ReviewVoice(voice string, selectors []ComparisonSelector, base bool) ([]ScriptPassage, []ComparisonSkip, error) {
	voice = strings.TrimPrefix(voice, VoicePrefix)
	if _, err := r.Voice(voice, base, true); err != nil {
		return nil, nil, err
	}
	manual, err := manualPassages(selectors)
	if err != nil {
		return nil, nil, err
	}
	scenes, err := r.reviewScenes(base)
	if err != nil {
		return nil, nil, err
	}
	excerpts, skipped := []ScriptPassage{}, []ComparisonSkip{}
	for _, scene := range scenes {
		lines := scene.dialogueCues()
		if !slices.ContainsFunc(lines, func(line Cue) bool { return line.Voice == voice }) {
			continue
		}
		if len(selectors) != 0 && !slices.ContainsFunc(selectors, func(s ComparisonSelector) bool { return s.Scene == scene.Ref }) {
			continue
		}
		take, err := r.selectedPerformance(scene.Ref, base)
		if err != nil {
			return nil, nil, err
		}
		edit, err := r.passageEdit(scene.Ref, take, base)
		if err != nil {
			return nil, nil, err
		}
		if len(selectors) != 0 {
			for i, line := range lines {
				key := ComparisonLine{Scene: scene.Ref, Cue: line.ID}
				if span, ok := manual[key]; ok && line.Voice == voice {
					passage := ScriptPassage{GlossaryMatch: glossaryMatch(scene.Ref, lines, i), Take: take}
					if err := explicitPassage(&passage, span, edit); err != nil {
						return nil, nil, err
					}
					excerpts = append(excerpts, passage)
					delete(manual, key)
				}
			}
			continue
		}
		if take.Ref == "" {
			skipped = append(skipped, ComparisonSkip{scene.Ref, "No selected performance take."})
			continue
		}
		marks, err := r.Marks(take, base)
		if err != nil {
			return nil, nil, err
		}
		byCue := comparisonMarks(marks)
		timing := timingConfirmed
		candidates := byCue
		if edit != nil {
			candidates = edit.mapConfirmedRanges(take, byCue)
		}
		candidate := bestVoiceLine(lines, voice, candidates)
		if candidate < 0 {
			alignment, err := r.passageAlignment(take, scene, base)
			if err != nil {
				return nil, nil, err
			}
			alignment.matchWords(take)
			estimated := make(map[string]TranscriptRange)
			candidates = make(map[string]TranscriptRange)
			for _, match := range alignment.Matches {
				if match.TranscriptRange == nil {
					continue
				}
				if _, confirmed := byCue[match.Cue]; confirmed && edit != nil {
					continue
				}
				estimated[match.Cue] = *match.TranscriptRange
				if edit == nil {
					candidates[match.Cue] = *match.TranscriptRange
				} else if parts := edit.mapRanges(take, *match.TranscriptRange); len(parts) != 0 {
					candidates[match.Cue] = mappedPassageRange(parts[0])
				}
			}
			byCue = estimated
			timing = TimingEstimated
			candidate = bestVoiceLine(lines, voice, candidates)
		}
		if candidate < 0 {
			skipped = append(skipped, ComparisonSkip{scene.Ref, "No confirmed or estimated line position."})
			continue
		}
		match := glossaryMatch(scene.Ref, lines, candidate)
		span := byCue[match.Cue]
		passage := ScriptPassage{GlossaryMatch: match, Take: take, Timing: timing, TranscriptRange: &span}
		if edit != nil {
			edit.remap(&passage)
		}
		excerpts = append(excerpts, passage)
	}
	if len(manual) != 0 {
		return nil, nil, sceneProblem(ErrTermSelector, voice, "choose lines spoken by this voice in active scenes")
	}
	return excerpts, skipped, nil
}

func bestVoiceLine(lines []Cue, voice string, positions map[string]TranscriptRange) int {
	best, duration := -1, int64(0)
	for i, line := range lines {
		span := positions[line.ID]
		if length := span.EndMS - span.StartMS; line.Voice == voice && length > duration {
			best, duration = i, length
		}
	}
	return best
}

func (r *ChangeRun) ReviewTerm(term string, selectors []ComparisonSelector, base bool) ([]ScriptPassage, error) {
	if !glossaryTextValid(term) {
		return nil, sceneProblem(ErrInvalidTerm, term, "supply a nonblank term or phrase")
	}
	manual, err := manualPassages(selectors)
	if err != nil {
		return nil, err
	}
	scenes, err := r.reviewScenes(base)
	if err != nil {
		return nil, err
	}
	matches := []ScriptPassage{}
	for _, scene := range scenes {
		matches, err = r.sceneTermPassages(matches, scene, term, manual, base)
		if err != nil {
			return nil, err
		}
	}
	if len(manual) != 0 {
		return nil, sceneProblem(ErrTermSelector, term, "choose lines containing this term in active scenes")
	}
	return matches, nil
}

type termPosition struct{ start, end int }

func termPositions(text, term string) []termPosition {
	end := 0
	for range term {
		if end == len(text) {
			return nil
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	var positions []termPosition
	for start := range text {
		if strings.EqualFold(text[start:end], term) && glossaryBoundary(text, start) && glossaryBoundary(text, end) {
			positions = append(positions, termPosition{start, end})
		}
		if end == len(text) {
			break
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	return positions
}

func (r *ChangeRun) sceneTermPassages(matches []ScriptPassage, scene InspectionScene, term string, manual map[ComparisonLine]TranscriptRange, base bool) ([]ScriptPassage, error) {
	lines := scene.dialogueCues()
	speech := make([]string, len(lines))
	for i, line := range lines {
		speech[i] = projectSpeech(line.Text).text
	}
	var take Take
	var loadedTake bool
	var edit *passageEditMap
	var marks map[string]TranscriptRange
	var aligned [][]wordPair
	for i, line := range lines {
		positions := termPositions(speech[i], term)
		if len(positions) == 0 {
			continue
		}
		if !loadedTake {
			var err error
			take, err = r.selectedPerformance(scene.Ref, base)
			if err != nil {
				return nil, err
			}
			edit, err = r.passageEdit(scene.Ref, take, base)
			if err != nil {
				return nil, err
			}
			loadedTake = true
		}
		key := ComparisonLine{Scene: scene.Ref, Cue: line.ID}
		span, explicit := manual[key]
		if !explicit && take.Ref != "" && marks == nil {
			confirmed, err := r.Marks(take, base)
			if err != nil {
				return nil, err
			}
			marks = comparisonMarks(confirmed)
		}
		mark, confirmed := marks[line.ID]
		confirmed = confirmed && len(positions) == 1
		if !explicit && !confirmed && take.Ref != "" && aligned == nil {
			alignment, err := r.passageAlignment(take, scene, base)
			if err != nil {
				return nil, err
			}
			aligned = make([][]wordPair, len(lines))
			for j := range alignment.Matches {
				alignment.Matches[j].ScriptText = speech[j]
			}
			pairs, _, _ := alignment.alignedWords()
			for _, pair := range pairs {
				if pair.script != nil && pair.heard != nil {
					group := pair.script.group
					aligned[group] = append(aligned[group], pair)
				}
			}
		}
		for ordinal, position := range positions {
			match := ScriptPassage{GlossaryMatch: glossaryMatch(scene.Ref, lines, i), Take: take, Timing: "untimed", Occurrence: ordinal + 1}
			switch {
			case explicit:
				if err := explicitPassage(&match, span, edit); err != nil {
					return nil, err
				}
				delete(manual, key)
			case confirmed:
				match.Timing, match.TranscriptRange = timingConfirmed, &mark
			case aligned != nil:
				if estimated := estimateTermRange(take, aligned[i], position.start, position.end); estimated != nil {
					match.Timing, match.TranscriptRange = TimingEstimated, estimated
				}
			}
			if edit != nil && !explicit {
				edit.remap(&match)
			}
			matches = append(matches, match)
		}
	}
	return matches, nil
}
