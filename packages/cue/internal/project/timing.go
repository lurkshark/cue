package project

import (
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrTimingCue   = errors.New("invalid timing cue")
	ErrTimingRange = errors.New("invalid timing point")
)

type TimingSelection struct {
	Sound, Line     string
	SoundMS, LineMS *int64
}

type TimingSound struct {
	Cue            string  `json:"cue"`
	PlannedStartMS *int64  `json:"planned_start_ms"`
	Before         *string `json:"before"`
	After          *string `json:"after"`
}

type TimingPosition struct {
	Cue            string `json:"cue"`
	PlannedStartMS *int64 `json:"planned_start_ms"`
	StartMS        *int64 `json:"start_ms"`
	Timing         string `json:"timing"`
}

type TimingReview struct {
	Identity
	Scene       string
	Sounds      []TimingSound
	Take        Take
	Sound, Line TimingPosition
	LineText    string
}

func (p *Project) ReviewTiming(ref string, selection *TimingSelection) (TimingReview, error) {
	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return TimingReview{}, invalidSceneID(ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return TimingReview{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, err := tx.scene(id)
	if err != nil {
		return TimingReview{}, err
	}
	scene, err := stored.document()
	if err != nil {
		return TimingReview{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return TimingReview{}, err
	}
	result := TimingReview{Identity: identity, Scene: scene.Ref}
	var sound, line Cue
	if selection == nil {
		result.Sounds = timingSounds(scene.Cues)
	} else {
		sound = timingCue(scene.Cues, selection.Sound)
		if !isTimingSound(sound) {
			return result, sceneProblem(ErrTimingCue, selection.Sound, "choose an sfx, ambience, or music cue in the scene")
		}
		line = timingCue(scene.Cues, selection.Line)
		if line.Kind != "dialogue" {
			return result, sceneProblem(ErrTimingCue, selection.Line, "choose a dialogue cue in the scene")
		}
	}
	selections, err := tx.rawSelections()
	if err != nil {
		return result, err
	}
	if takeID := selections[id][performanceJob]; takeID != "" {
		result.Take, err = tx.take(takeID)
		if err != nil {
			return result, err
		}
	}
	if selection == nil {
		return result, nil
	}
	result.LineText = line.Text
	result.Sound, err = timingPosition(sound, selection.SoundMS, result.Take)
	if err != nil {
		return result, err
	}
	result.Line, err = timingPosition(line, selection.LineMS, result.Take)
	if err != nil || result.Take.Ref == "" {
		return result, err
	}
	var transcriptID, transcriptBody string
	if selection.LineMS == nil {
		transcriptID, transcriptBody, err = tx.currentTranscript(result.Take)
		if err != nil {
			return result, err
		}
	}
	// Audio analysis and word alignment use the captured catalog snapshot.
	if err := tx.Commit(); err != nil {
		return result, err
	}
	if err := p.measureTimingSound(result.Take, &result.Sound); err != nil {
		return result, err
	}
	if transcriptID != "" {
		alignment, err := buildAlignment(result.Take, scene, transcriptID, transcriptBody)
		if err != nil {
			return result, err
		}
		for _, match := range alignment.Matches {
			if match.Cue == line.ID && match.TranscriptRange != nil {
				result.Line.StartMS, result.Line.Timing = &match.StartMS, TimingEstimated
				break
			}
		}
	}
	return result, nil
}

func timingSounds(cues []Cue) []TimingSound {
	sounds := []TimingSound{}
	var before *string
	var pending int
	for _, cue := range cues {
		switch {
		case cue.Kind == "dialogue":
			for i := pending; i < len(sounds); i++ {
				sounds[i].After = &cue.ID
			}
			before, pending = &cue.ID, len(sounds)
		case isTimingSound(cue):
			sounds = append(sounds, TimingSound{Cue: cue.ID, PlannedStartMS: cue.StartMS, Before: before})
		}
	}
	return sounds
}

func timingCue(cues []Cue, id string) Cue {
	if i := slices.IndexFunc(cues, func(cue Cue) bool { return cue.ID == id }); i >= 0 {
		return cues[i]
	}
	return Cue{}
}

func isTimingSound(cue Cue) bool {
	return cue.Kind == "sfx" || cue.Kind == "ambience" || cue.Kind == "music"
}

func timingPosition(cue Cue, manual *int64, take Take) (TimingPosition, error) {
	position := TimingPosition{Cue: cue.ID, PlannedStartMS: cue.StartMS, Timing: "unavailable"}
	if manual == nil {
		return position, nil
	}
	if take.Ref == "" {
		return position, sceneProblem(ErrTimingRange, cue.ID, "manual timing requires a selected raw performance take")
	}
	if *manual < 0 || media.FrameAtMS(*manual, take.SampleRate) >= take.Frames {
		return position, sceneProblem(ErrTimingRange, cue.ID, "choose a whole millisecond that identifies a frame before EOF in "+take.Ref)
	}
	position.StartMS, position.Timing = manual, TimingExplicit
	return position, nil
}

func (p *Project) measureTimingSound(take Take, sound *TimingPosition) error {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	defer file.Close()
	source, err := media.InspectAnalysisSource(file, take.Ref)
	if err != nil || source.SampleRate != take.SampleRate || source.Frames != take.Frames || source.Channels != take.Channels {
		return sceneProblem(ErrReviewSource, take.Ref, "the original could not be read in the recorded source clock")
	}
	digest, err := media.Digest(file)
	if err != nil || digest != take.Digest {
		return sceneProblem(ErrReviewSource, take.Ref, "the retained bytes could not be verified")
	}
	if sound.StartMS != nil || sound.PlannedStartMS == nil || *sound.PlannedStartMS >= source.DurationMS {
		return nil
	}
	const radiusMS, baselineMS = 1000, 40
	planned := *sound.PlannedStartMS
	start := max(0, planned-radiusMS-baselineMS)
	end := planned + min(radiusMS+baselineMS, source.DurationMS-planned)
	attacks, err := source.Attacks(start, end)
	if err != nil {
		return sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	bestDistance := int64(radiusMS + 1)
	for _, attack := range attacks {
		if distance := max(planned-attack.TimeMS, attack.TimeMS-planned); distance < bestDistance {
			bestDistance = distance
			sound.StartMS, sound.Timing = &attack.TimeMS, TimingEstimated
		}
	}
	return nil
}
