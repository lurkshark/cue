package project

import (
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidPlacement   = errors.New("invalid sound placement")
	ErrPlacementMixLimit  = errors.New("scene mix exceeds the scratch memory limit")
	ErrProposalPlacements = errors.New("saving a performance comparison requires committed placements")
)

type PlacementInfo struct {
	ID               string           `json:"id"`
	SoundID          string           `json:"sound_id"`
	DryDigest        string           `json:"dry_digest"`
	Anchor           string           `json:"anchor"`
	SourceStart      int64            `json:"source_start_frame"`
	SourceEnd        int64            `json:"source_end_frame"`
	StartFrame       int64            `json:"start_frame"`
	DirectEndFrame   int64            `json:"direct_end_frame"`
	EndFrame         int64            `json:"end_frame"`
	GainDB           float64          `json:"gain_db"`
	Pan              float64          `json:"pan"`
	UnresolvedReason string           `json:"unresolved_reason,omitempty"`
	Source           *PlacementSource `json:"source_anchor,omitempty"`
}

type Placement struct {
	PlacementInfo
	TrimStartMS, TrimEndMS int64
	Treatment              media.Treatment
}

func InvalidPlacement(id, detail string) error {
	return sceneProblem(ErrInvalidPlacement, id, detail)
}

func (v *Inspection) ResolvePlacement(p Placement, soundAudio media.Audio) (Placement, error) {
	if !catalogID.MatchString(p.ID) {
		return Placement{}, InvalidPlacement(p.ID, "supply a valid bare placement ID")
	}
	soundID, ok := strings.CutPrefix(soundAudio.StoredSoundRef(), SoundPrefix)
	if !ok {
		return Placement{}, InvalidPlacement(p.ID, "supply the whole dry audio from project.sound(id).audio")
	}
	sound, err := v.Sound(soundID)
	if err != nil {
		return Placement{}, err
	}
	meta := soundAudio.Metadata()
	if sound.Digest != meta.Digest || meta.TimeMap.StartFrame != 0 || sound.Frames != meta.Frames {
		return Placement{}, InvalidPlacement(p.ID, "supply the whole dry audio from project.sound(id).audio")
	}
	trimStart := media.FrameAtMS(p.TrimStartMS, media.StereoRate)
	trimEnd := media.FrameAtMS(p.TrimEndMS, media.StereoRate)
	if p.TrimStartMS < 0 || p.TrimEndMS < 0 || trimStart >= sound.Frames || trimEnd >= sound.Frames-trimStart {
		return Placement{}, InvalidPlacement(p.ID, "trims must be nonnegative and leave at least one dry frame")
	}
	direct := sound.Frames - trimStart - trimEnd
	extent, err := p.Treatment.Extent(direct)
	if err != nil {
		return Placement{}, InvalidPlacement(p.ID, err.Error())
	}
	if p.Source == nil && (p.StartFrame < 0 || p.StartFrame > media.MaxStereoWAVFrames-extent) {
		return Placement{}, InvalidPlacement(p.ID, "place the whole occurrence at a nonnegative position within the stereo WAV timeline")
	}
	p.SoundID, p.DryDigest = soundID, sound.Digest
	p.SourceStart, p.SourceEnd = trimStart, sound.Frames-trimEnd
	p.DirectEndFrame, p.EndFrame = p.StartFrame+direct, p.StartFrame+extent
	p.GainDB, p.Pan = p.Treatment.GainDB, p.Treatment.Pan
	return p, nil
}

func (v *Inspection) Placements(scene string) ([]Placement, error) {
	if v.edits != nil {
		if staged, ok := v.edits.placements[scene]; ok {
			return staged.current, nil
		}
	}
	return v.tx.scenePlacements(scene, "")
}

func (v *Inspection) Placement(scene, id string) (Placement, error) {
	placements, err := v.Placements(scene)
	if err != nil {
		return Placement{}, err
	}
	if i := placementIndex(placements, id); i >= 0 {
		return placements[i], nil
	}
	return Placement{}, InvalidPlacement(id, "use an existing placement ID in this scene")
}

func (v *Inspection) PlacementPosition(scene, id string) (PlacementInfo, error) {
	p, err := v.Placement(scene, id)
	if err != nil {
		return PlacementInfo{}, err
	}
	items, err := v.ResolvedPlacements(scene, []Placement{p})
	if err != nil {
		return PlacementInfo{}, err
	}
	return items[0].PlacementInfo, nil
}

func placementIndex(placements []Placement, id string) int {
	return slices.IndexFunc(placements, func(p Placement) bool { return p.ID == id })
}

type stagedPlacements struct {
	// Each operation replaces the slice, so frozen views keep their inputs.
	before, current []Placement
}

func (w *WorkingCopy) ChangePlacement(scene, id string, replacement *Placement, add bool) error {
	if _, err := w.editableScene(scene); err != nil {
		return err
	}
	staged, ok := w.edits.placements[scene]
	if !ok {
		saved, err := w.tx.scenePlacements(scene, "")
		if err != nil {
			return err
		}
		staged = stagedPlacements{before: saved, current: saved}
	}
	index := placementIndex(staged.current, id)
	switch {
	case add && index >= 0:
		return InvalidPlacement(id, "choose an unused placement ID in this scene")
	case add:
		staged.current = append(slices.Clone(staged.current), *replacement)
	case index < 0:
		return InvalidPlacement(id, "use an existing placement ID in this scene")
	case replacement == nil:
		staged.current = slices.Delete(slices.Clone(staged.current), index, index+1)
	default:
		staged.current = slices.Clone(staged.current)
		staged.current[index] = *replacement
	}
	if slices.EqualFunc(staged.before, staged.current, equalPlacements) {
		delete(w.edits.placements, scene)
	} else {
		w.edits.placements[scene] = staged
	}
	w.approval = nil
	return nil
}

func equalPlacements(a, b Placement) bool { return reflect.DeepEqual(a, b) }

func (w *WorkingCopy) HasPlacementChanges() bool { return len(w.edits.placements) != 0 }

func (w *WorkingCopy) PlacementMixScenes() ([]string, error) {
	ids := make([]string, 0, len(w.edits.placements)+len(w.edits.performance))
	for id := range w.edits.placements {
		ids = append(ids, id)
	}
	for id := range w.edits.performance {
		if _, staged := w.edits.placements[id]; staged {
			continue
		}
		mix, err := w.tx.placementMix("scene_id", id)
		if err != nil {
			return nil, err
		}
		if mix != nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (v *Inspection) PlacementPerformance(id string) (Take, *PerformanceEdit, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return Take{}, nil, err
	}
	if scene.Retired {
		return Take{}, nil, sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before rendering its mix")
	}
	return v.placementPerformance(scene)
}

func (v *Inspection) placementPerformance(scene InspectionScene) (Take, *PerformanceEdit, error) {
	view, err := v.approvals()
	if err != nil {
		return Take{}, nil, err
	}
	selected := view.selections[strings.TrimPrefix(scene.Ref, ScenePrefix)][performanceJob]
	if scene.Draft || selected == "" {
		return Take{}, nil, nil
	}
	take, err := v.tx.take(selected)
	if err != nil || view.strategy != "integrated-scene@1" {
		return take, nil, err
	}
	edit, err := v.tx.currentEdit(take)
	return take, edit, err
}

func (v *Inspection) HasPlacementMix(id string) (bool, error) {
	if v.edits != nil {
		if _, ok := v.edits.placements[id]; ok {
			return true, nil
		}
	}
	mix, err := v.tx.placementMix("scene_id", id)
	return mix != nil, err
}

func RenderPlacements(scene string, base media.Audio, items []Placement, load func(string) (media.Audio, error), reserve func(int64) error, check func() error) (media.Audio, error) {
	if err := RequireResolvedPlacements(items); err != nil {
		return media.Audio{}, err
	}
	if err := reserve(int64(len(items)) * 256); err != nil {
		return media.Audio{}, err
	}
	placements := make([]media.PositionedTreatment, 0, len(items))
	for _, p := range items {
		dry, err := load(p.SoundID)
		if err != nil {
			return media.Audio{}, err
		}
		if dry.Metadata().Digest != p.DryDigest {
			return media.Audio{}, sceneProblem(ErrReviewSource, SoundPrefix+p.SoundID, "restore the dry asset used by this placement")
		}
		dry, err = dry.Clip(p.SourceStart, p.SourceEnd)
		if err != nil {
			return media.Audio{}, InvalidPlacement(p.ID, err.Error())
		}
		placements = append(placements, media.PositionedTreatment{Audio: dry, StartFrame: p.StartFrame, Name: p.ID, Treatment: p.Treatment})
	}
	mix, err := media.MixPlacements(base, placements, reserve, check)
	if err == nil && mix.HasClipping() {
		return media.Audio{}, sceneProblem(ErrMixOverload, ScenePrefix+scene, "reduce the gain of overlapping placements before rendering the scene mix")
	}
	return mix, err
}
