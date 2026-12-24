package project

import (
	"math"
	"strings"
)

const timingConfirmed = "confirmed"

func (s *comparisonSources) selectRepresentatives(tx *catalogTx, voice string, selections map[string]map[string]string) error {
	scenes, err := tx.activeSceneDocuments(false)
	if err != nil {
		return err
	}
	for _, scene := range scenes {
		var lines []Cue
		for _, cue := range scene.Cues {
			if cue.Kind == "dialogue" && cue.Voice == voice {
				lines = append(lines, cue)
			}
		}
		if len(lines) == 0 {
			continue
		}
		var take Take
		var matches map[string]TranscriptMatch
		takeID := selections[strings.TrimPrefix(scene.Ref, ScenePrefix)][performanceJob]
		if takeID != "" {
			take, err = tx.take(takeID)
			if err != nil {
				return err
			}
			matches, err = tx.comparisonMatches(take, scene)
			if err != nil {
				return err
			}
		}

		best := performanceExcerpt{ComparisonSelector: ComparisonSelector{ComparisonLine: ComparisonLine{Scene: scene.Ref}}, take: take}
		bestScore := int64(math.MinInt64)
		for _, cue := range lines {
			match := matches[cue.ID]
			if match.TranscriptRange == nil {
				s.Unresolved = append(s.Unresolved, ComparisonLine{Scene: scene.Ref, Cue: cue.ID})
				continue
			}
			shared := max(match.sharedMS, min(match.speechMS, authoredSpeechOverlap(cue, scene.Cues)))
			score := match.speechMS - 2*shared
			if best.Cue == "" || (match.Timing == timingConfirmed && best.timing != timingConfirmed) ||
				(match.Timing == best.timing && score > bestScore) {
				bestScore = score
				best.Cue, best.timing = cue.ID, match.Timing
				best.StartMS, best.EndMS = match.StartMS, match.EndMS
			}
		}
		if best.Cue == "" {
			best.skip = "The selected take has no timed dialogue for this voice. Supply a cue and a manual range."
			if takeID == "" {
				best.skip = "The scene has no selected performance take."
			}
		}
		s.selected = append(s.selected, best)
	}
	return nil
}

func (c *catalogTx) comparisonMatches(take Take, scene Scene) (map[string]TranscriptMatch, error) {
	id, body, err := c.currentTranscript(take)
	if err != nil {
		return nil, err
	}
	matches := make(map[string]TranscriptMatch)
	if id != "" {
		alignment, err := buildAlignment(take, scene, id, body)
		if err != nil {
			return nil, err
		}
		for _, match := range alignment.Matches {
			matches[match.Cue] = match
		}
	}
	if !c.hasTakeMarks {
		return matches, nil
	}
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		mark, err := c.takeMark(take, cue.ID)
		if err != nil {
			return nil, err
		}
		if mark != nil && mark.Digest == take.Digest && mark.StartMS < mark.EndMS {
			matches[cue.ID] = TranscriptMatch{
				Cue: cue.ID, Voice: cue.Voice, ScriptText: cue.Text, Timing: timingConfirmed,
				TranscriptRange: &TranscriptRange{StartMS: mark.StartMS, EndMS: mark.EndMS},
				speechMS:        mark.EndMS - mark.StartMS,
			}
		}
	}
	return matches, nil
}

// Authored timing can indicate an intended overlap. Excerpt boundaries still
// come from the take's transcript.
func authoredSpeechOverlap(line Cue, cues []Cue) int64 {
	if line.StartMS == nil || line.DurationMS <= 0 {
		return 0
	}
	start := *line.StartMS
	end := start + min(line.DurationMS, math.MaxInt64-start)
	var overlap int64
	for _, other := range cues {
		if other.Kind != "dialogue" || other.Voice == line.Voice || other.StartMS == nil || other.DurationMS <= 0 {
			continue
		}
		otherStart := *other.StartMS
		otherEnd := otherStart + min(other.DurationMS, math.MaxInt64-otherStart)
		overlap = max(overlap, min(end, otherEnd)-max(start, otherStart))
	}
	return overlap
}
