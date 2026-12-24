package project

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type GapSuggestions struct {
	Identity `json:"-"`
	MixSource
	Draft             json.RawMessage      `json:"draft"`
	Suggestions       []CueSuggestion      `json:"suggestions"`
	CandidateSilences []media.AnalysisSpan `json:"candidate_silences"`
}

type CueSuggestion struct {
	Cue         string  `json:"cue"`
	After       *string `json:"after"`
	Timing      string  `json:"timing"`
	AtMS        *int64  `json:"at_ms,omitempty"`
	AudioSHA256 string  `json:"audio_sha256,omitempty"`
}

func (p *Project) SuggestGaps(ref, template string) (GapSuggestions, error) {
	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return GapSuggestions{}, invalidSceneID(ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return GapSuggestions{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, err := tx.scene(id)
	if err != nil {
		return GapSuggestions{}, err
	}
	if err := checkMixSceneReadiness(stored.SceneSummary, stored.retired); err != nil {
		return GapSuggestions{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return GapSuggestions{}, err
	}
	if strategy.Layout != layeredLayout {
		return GapSuggestions{}, sceneProblem(ErrMixStrategy, stored.Ref, "choose a layered scene to suggest effect inserts")
	}
	scene, err := stored.document()
	if err != nil {
		return GapSuggestions{}, err
	}
	selected := selections[id]
	identity, take, _, err := p.mixSelection(tx, id, selected[performanceJob], false, false)
	if err != nil {
		return GapSuggestions{}, err
	}

	draft := layeredDraft{}
	document := layeredDraftDocument{Version: 1, DialogueDigest: take.Digest}
	if template != "" {
		body, err := mixDraftBody(template)
		if err != nil {
			return GapSuggestions{}, err
		}
		draft, err = parseLayeredDraft(body, template)
		if err != nil {
			return GapSuggestions{}, err
		}
		if draft.dialogueDigest != take.Digest {
			return GapSuggestions{}, sceneProblem(ErrMixDraftSource, take.Ref, "dialogue_sha256 must identify the selected performance")
		}
		document, err = editLayeredDraft(body)
		if err != nil {
			return GapSuggestions{}, err
		}
	}
	if document.Layers == nil {
		document.Layers = make(map[string]map[string]any)
	}

	options := p.defaultLayeredRender(tx, false)
	dialogue, err := options.load(take, take.Ref)
	if err != nil {
		return GapSuggestions{}, err
	}
	speech, err := confirmedMixSpeech(tx, scene, take)
	if err != nil {
		return GapSuggestions{}, err
	}
	times, err := suggestionLineTimes(tx, scene, take, speech)
	if err != nil {
		return GapSuggestions{}, err
	}
	silences, err := dialogue.QuietSpans(options.check)
	if err != nil {
		return GapSuggestions{}, err
	}
	evidence := suggestionEvidence{take: take, dialogue: dialogue, speech: speech, times: times, silences: silences}
	result := GapSuggestions{Identity: identity, MixSource: mixSource(take, stored.revision)}
	if err := result.suggest(tx, scene, selected, evidence, draft, &document); err != nil {
		return GapSuggestions{}, err
	}
	subject := scene.Ref
	if template != "" {
		subject = template
	}
	body, finalDraft, err := document.prepare(subject)
	if err != nil {
		return GapSuggestions{}, err
	}
	load := options.load
	options.load = func(source Take, subject string) (media.Audio, error) {
		if source.Ref == take.Ref {
			return dialogue, nil
		}
		return load(source, subject)
	}
	if _, err := resolveLayeredMix(tx, scene, take, selected, finalDraft, subject, options); err != nil {
		return GapSuggestions{}, err
	}
	result.Draft = body
	return result, nil
}

type suggestionEvidence struct {
	take     Take
	dialogue media.Audio
	speech   []layeredSpeechSpan
	times    map[string]suggestionLine
	silences []media.AnalysisSpan
	fades    []ReviewSpan
}

func (result *GapSuggestions) suggest(tx *catalogTx, scene Scene, selected map[string]string, evidence suggestionEvidence, draft layeredDraft, document *layeredDraftDocument) error {
	occupied := make(map[int64]bool)
	names := make(map[string]bool)
	explicit := make(map[string]*int64)
	for i, gap := range draft.gaps {
		if *gap.atMS < 0 || *gap.atMS > evidence.take.DurationMS || gap.fadeMS < 0 {
			return sceneProblem(ErrInvalidMixDraft, gap.name, "choose an original at_ms within the dialogue and a nonnegative fade_ms")
		}
		if i > 0 && *gap.atMS <= *draft.gaps[i-1].atMS {
			return sceneProblem(ErrInvalidMixDraft, gap.name, "gap cuts must be in strictly increasing original positions")
		}
		frame := evidence.cutFrame(*gap.atMS)
		occupied[frame], names[gap.name] = true, true
		if gap.fadeMS > 0 {
			fade := min(evidence.dialogue.Frames(), media.FrameAtMS(gap.fadeMS, media.StereoRate))
			evidence.fades = append(evidence.fades, ReviewSpan{StartFrame: frame - fade, EndFrame: frame + fade})
		}
		for _, cue := range gap.effects {
			explicit[cue] = gap.atMS
		}
	}

	// Template gaps keep their original order and settings. Additional gaps
	// are inserted by source time after all cue associations are considered.
	var added []suggestedGap
	for _, cue := range scene.Cues {
		if cue.Kind == "pause" && cue.StartMS != nil && !names[cue.ID] && evidence.quietCut(*cue.StartMS, occupied) {
			at := *cue.StartMS
			added = append(added, suggestedGap{at, map[string]any{"name": cue.ID, "at_ms": at, "duration_ms": cue.DurationMS}})
			occupied[evidence.cutFrame(at)], names[cue.ID] = true, true
		}
	}

	associations := make(map[string]TimingSound)
	for _, sound := range timingSounds(scene.Cues) {
		associations[sound.Cue] = sound
	}
	manualLines := make(map[string]bool)
	for cue := range explicit {
		if line := associations[cue].Before; line != nil {
			manualLines[*line] = true
		}
	}
	result.Suggestions = []CueSuggestion{}
	byLine := make(map[string]*suggestedGap)
	for _, cue := range scene.Cues {
		if !isTimingSound(cue) {
			continue
		}
		layer, supplied := draft.layers[cue.ID]
		digest := layer.digest
		if !supplied && selected[cue.ID] != "" {
			soundTake, err := tx.take(selected[cue.ID])
			if err != nil {
				return err
			}
			digest = soundTake.Digest
		}
		if cue.Kind == "sfx" {
			sound := associations[cue.ID]
			suggestion := CueSuggestion{Cue: cue.ID, After: sound.Before, Timing: "uncertain", AudioSHA256: digest}
			switch {
			case supplied && (layer.start != (layeredAnchor{}) || explicit[cue.ID] != nil):
				suggestion.Timing, suggestion.AtMS = TimingExplicit, explicit[cue.ID]
			case sound.Before != nil && !manualLines[*sound.Before] && digest != "":
				line := *sound.Before
				gap, tried := byLine[line]
				if !tried {
					if at := evidence.lineBoundary(occupied, sound); at != nil {
						name := suggestedGapName(cue.ID, names)
						gap = &suggestedGap{*at, map[string]any{"name": name, "at_ms": *at}}
						occupied[evidence.cutFrame(*at)], names[name] = true, true
					}
					byLine[line] = gap
				}
				if gap != nil {
					effects, _ := gap.fields["effects"].([]string)
					gap.fields["effects"] = append(effects, cue.ID)
					suggestion.Timing, suggestion.AtMS = TimingEstimated, &gap.at
				}
			}
			result.Suggestions = append(result.Suggestions, suggestion)
			if supplied || suggestion.Timing == "uncertain" {
				continue
			}
		}
		if supplied || digest == "" {
			continue
		}
		fields := map[string]any{"audio_sha256": digest}
		switch cue.Kind {
		case "ambience":
			fields["anchor"] = "start"
		case "music":
			fields["anchor"] = "finish"
		}
		document.Layers[cue.ID] = fields
	}
	for _, gap := range byLine {
		if gap != nil {
			added = append(added, *gap)
		}
	}
	document.Gaps = mergeSuggestedGaps(document.Gaps, draft.gaps, added)

	result.CandidateSilences = evidence.unassignedSilences(result.Suggestions)
	return nil
}

func (e suggestionEvidence) unassignedSilences(suggestions []CueSuggestion) []media.AnalysisSpan {
	var assigned []int64
	for _, suggestion := range suggestions {
		if suggestion.AtMS != nil {
			assigned = append(assigned, *suggestion.AtMS)
		}
	}
	slices.Sort(assigned)
	unassigned := []media.AnalysisSpan{}
	for _, silence := range e.silences {
		silence.EndMS = min(silence.EndMS, e.take.DurationMS)
		i, _ := slices.BinarySearch(assigned, silence.StartMS)
		if silence.StartMS < silence.EndMS && (i == len(assigned) || assigned[i] >= silence.EndMS) {
			unassigned = append(unassigned, silence)
		}
	}
	return unassigned
}

type suggestedGap struct {
	at     int64
	fields map[string]any
}

type suggestionLine struct {
	TranscriptRange
	confirmed bool
}

func suggestionLineTimes(tx *catalogTx, scene Scene, take Take, speech []layeredSpeechSpan) (map[string]suggestionLine, error) {
	times := make(map[string]suggestionLine)
	id, body, err := tx.currentTranscript(take)
	if err != nil {
		return nil, err
	}
	if id != "" {
		alignment, err := loadAlignment(take, scene, id, body)
		if err != nil {
			return nil, err
		}
		pairs, _, _ := alignment.alignedWords()
		alignment.estimateCueTimes(take, pairs)
		for _, match := range alignment.Matches {
			if match.TranscriptRange != nil {
				times[match.Cue] = suggestionLine{TranscriptRange: *match.TranscriptRange}
			}
		}
	}
	for _, span := range speech {
		times[span.Cue] = suggestionLine{TranscriptRange{
			media.FloorMS(span.StartFrame, media.StereoRate), media.DurationMS(span.EndFrame, media.StereoRate),
		}, true}
	}
	return times, nil
}

// Search only between the neighboring lines' interiors and near the expected
// end of the preceding line. A shared transcript segment is usable only when
// those constraints and the signal leave a single quiet interval.
func (e suggestionEvidence) lineBoundary(occupied map[int64]bool, sound TimingSound) *int64 {
	before, ok := e.times[*sound.Before]
	if !ok {
		return nil
	}
	const radius, margin = 750, 10
	first := max(before.StartMS+(before.EndMS-before.StartMS)/2, before.EndMS-radius)
	last := min(e.take.DurationMS-1, before.EndMS+radius)
	if before.confirmed {
		first = before.EndMS
	}
	if sound.After != nil {
		after, ok := e.times[*sound.After]
		if !ok || after.StartMS <= before.StartMS {
			return nil
		}
		last = min(last, after.StartMS+(after.EndMS-after.StartMS)/2)
		if after.confirmed {
			last = min(last, after.StartMS)
		}
	}

	var cut *int64
	index := sort.Search(len(e.silences), func(i int) bool { return e.silences[i].EndMS > first })
	for _, silence := range e.silences[index:] {
		if silence.StartMS > last {
			break
		}
		lo, hi := max(first, silence.StartMS+margin), min(last, silence.EndMS-margin)
		if lo > hi {
			continue
		}
		// Prefer a point near the expected line ending, with room on both sides
		// of the boundary. Quiet block averages can still hide short transients.
		near := max(lo, min(before.EndMS+margin, hi))
		for distance := int64(0); distance <= max(near-lo, hi-near); distance++ {
			found := false
			for _, at := range [...]int64{near - distance, near + distance} {
				if at >= lo && at <= hi && e.quietCut(at, occupied) {
					if cut != nil {
						return nil
					}
					cut, found = &at, true
					break
				}
			}
			if found {
				break
			}
		}
	}
	return cut
}

func (e suggestionEvidence) cutFrame(at int64) int64 {
	_, frame := sourceInterval(e.take.ProbeResult, at, at)
	return frame
}

func (e suggestionEvidence) quietCut(at int64, occupied map[int64]bool) bool {
	if at < 0 || at > e.take.DurationMS {
		return false
	}
	frame := e.cutFrame(at)
	return !occupied[frame] && e.dialogue.QuietCut(frame) && !slices.ContainsFunc(e.speech, func(span layeredSpeechSpan) bool {
		return span.StartFrame < frame && frame < span.EndFrame
	}) && !slices.ContainsFunc(e.fades, func(span ReviewSpan) bool {
		return span.StartFrame < frame && frame < span.EndFrame
	})
}

func suggestedGapName(cue string, names map[string]bool) string {
	name := "insert-" + cue
	for n := 2; names[name]; n++ {
		name = fmt.Sprintf("insert-%s-%d", cue, n)
	}
	return name
}

func mergeSuggestedGaps(fields []map[string]any, existing []layeredGapDraft, added []suggestedGap) []map[string]any {
	sort.Slice(added, func(i, j int) bool { return added[i].at < added[j].at })
	if len(added) == 0 {
		return fields
	}
	gaps := make([]map[string]any, 0, len(fields)+len(added))
	for i, gap := range existing {
		for len(added) > 0 && added[0].at < *gap.atMS {
			gaps, added = append(gaps, added[0].fields), added[1:]
		}
		gaps = append(gaps, fields[i])
	}
	for _, gap := range added {
		gaps = append(gaps, gap.fields)
	}
	return gaps
}
