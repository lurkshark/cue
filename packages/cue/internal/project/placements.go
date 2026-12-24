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
	ErrProposalPlacements = errors.New("saving a performance comparison requires committed placements and envelopes")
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
	ReplaceMS        int64            `json:"replace_ms,omitempty"`
	UnresolvedReason string           `json:"unresolved_reason,omitempty"`
	Source           *PlacementSource `json:"source_anchor,omitempty"`
}

type Placement struct {
	PlacementInfo
	TrimStartMS, TrimEndMS int64
	Treatment              media.Treatment
	ReplaceSHA256          string `json:"replace_sha256,omitempty"`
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
	return resolvePlacementSound(p, sound, soundID)
}

func resolvePlacementSound(p Placement, sound Sound, soundID string) (Placement, error) {
	trimStart := media.FrameAtMS(p.TrimStartMS, media.StereoRate)
	trimEnd := media.FrameAtMS(p.TrimEndMS, media.StereoRate)
	if p.TrimStartMS < 0 || p.TrimEndMS < 0 || trimStart >= sound.Frames || trimEnd >= sound.Frames-trimStart {
		return Placement{}, InvalidPlacement(p.ID, "trims must be nonnegative and leave at least one dry frame")
	}
	direct := sound.Frames - trimStart - trimEnd
	if p.ReplaceMS < 0 || media.FrameAtMS(p.ReplaceMS, media.StereoRate) > direct {
		return Placement{}, InvalidPlacement(p.ID, "replace_ms must be nonnegative and fit within the trimmed direct sound")
	}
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
	settings, err := v.placementSettings(scene)
	return settings.Placements, err
}

func (v *Inspection) Envelopes(scene string) (GainEnvelopes, error) {
	settings, err := v.placementSettings(scene)
	return settings.Envelopes, err
}

func (v *Inspection) placementSettings(scene string) (placementSettings, error) {
	if v.edits != nil {
		if staged, ok := v.edits.placements[scene]; ok {
			return staged.current, nil
		}
	}
	return v.tx.scenePlacementSettings(scene, "")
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

type placementSettings struct {
	Placements []Placement
	Envelopes  GainEnvelopes
	Layered    *layeredMixSettings `json:"layered,omitempty"`
}

func (s placementSettings) hasAutomation() bool {
	return len(s.Envelopes.Intervals) != 0 || hasReplacement(s.Placements)
}

func hasReplacement(items []Placement) bool {
	return slices.ContainsFunc(items, func(p Placement) bool { return p.ReplaceMS > 0 })
}

type stagedPlacements struct {
	// Each operation replaces its settings, so frozen views keep their inputs.
	before, current placementSettings
}

func (w *WorkingCopy) editPlacementSettings(scene string) (stagedPlacements, error) {
	if staged, ok := w.edits.placements[scene]; ok {
		return staged, nil
	}
	saved, err := w.tx.scenePlacementSettings(scene, "")
	return stagedPlacements{before: saved, current: saved}, err
}

func (w *WorkingCopy) keepPlacementSettings(scene string, staged stagedPlacements) {
	if !staged.placementsChanged() && !staged.envelopesChanged() && !staged.layersChanged() {
		delete(w.edits.placements, scene)
	} else {
		w.edits.placements[scene] = staged
	}
	w.approval = nil
}

func (w *WorkingCopy) ChangePlacement(scene, id string, replacement *Placement, add bool) error {
	if _, err := w.editableScene(scene); err != nil {
		return err
	}
	staged, err := w.editPlacementSettings(scene)
	if err != nil {
		return err
	}
	if staged.current.Layered != nil {
		return InvalidPlacement(id, "edit the layered draft with SceneMix.set_layers")
	}
	items := staged.current.Placements
	index := placementIndex(items, id)
	switch {
	case add && index >= 0:
		return InvalidPlacement(id, "choose an unused placement ID in this scene")
	case add:
		items = append(slices.Clone(items), *replacement)
	case index < 0:
		return InvalidPlacement(id, "use an existing placement ID in this scene")
	case replacement == nil:
		items = slices.Delete(slices.Clone(items), index, index+1)
	default:
		items = slices.Clone(items)
		items[index] = *replacement
	}
	staged.current.Placements = items
	w.keepPlacementSettings(scene, staged)
	return nil
}

func equalPlacements(a, b Placement) bool { return reflect.DeepEqual(a, b) }

func (s stagedPlacements) placementsChanged() bool {
	return !slices.EqualFunc(s.before.Placements, s.current.Placements, equalPlacements)
}

func (s stagedPlacements) envelopesChanged() bool {
	return !s.before.Envelopes.equal(s.current.Envelopes)
}

func (s stagedPlacements) layersChanged() bool {
	return s.before.Layered != s.current.Layered
}

func (w *WorkingCopy) HasMixSettingsChanges() bool { return len(w.edits.placements) != 0 }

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
	if err != nil || view.strategy.Layout != integratedLayout {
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

// CheckReplacement validates the suppression window on the resolved scene clock.
func (p Placement) CheckReplacement(dryFrames int64) error {
	if p.ReplaceMS == 0 {
		return nil
	}
	span := media.FrameAtMS(p.ReplaceMS, media.StereoRate)
	if p.ReplaceMS < 0 || span > p.DirectEndFrame-p.StartFrame ||
		p.StartFrame < 0 || span > dryFrames-p.StartFrame {
		return InvalidPlacement(p.ID, "replace_ms must fit within the trimmed direct sound and the dry scene from the resolved start")
	}
	return nil
}

func RenderPlacements(scene string, base media.Audio, items []Placement, envelopes GainEnvelopes, load func(string) (media.Audio, error), reserve func(int64) error, check func() error, final bool) (media.Audio, media.MixLevels, error) {
	mix, levels, err := renderPlacementAudio(scene, base, items, envelopes, load, reserve, check)
	if err == nil && final && mix.HasClipping() {
		err = sceneProblem(ErrMixOverload, ScenePrefix+scene, "reduce envelope or placement gain before rendering the scene mix")
	}
	return mix, levels, err
}

func checkDryTiming(scene string, base media.Audio, items []Placement, envelopes GainEnvelopes, check func() error) error {
	if err := RequireResolvedPlacements(items); err != nil {
		return err
	}
	var dryDigest string
	if len(envelopes.Intervals) != 0 || hasReplacement(items) {
		var err error
		dryDigest, err = base.WAVDigest(check)
		if err != nil {
			return err
		}
	}
	if len(envelopes.Intervals) != 0 && envelopes.MasterSHA256 != dryDigest {
		return staleEnvelopeTiming(scene)
	}
	for _, p := range items {
		if p.ReplaceMS > 0 && p.ReplaceSHA256 != dryDigest {
			return sceneProblem(ErrStaleDryTiming, p.ID,
				"audition the current dry edit and recreate the replacement placement over the rechecked dialogue span")
		}
		if err := p.CheckReplacement(base.Frames()); err != nil {
			return err
		}
	}
	return nil
}

func renderPlacementAudio(scene string, base media.Audio, items []Placement, envelopes GainEnvelopes, load func(string) (media.Audio, error), reserve func(int64) error, check func() error) (media.Audio, media.MixLevels, error) {
	var levels media.MixLevels
	if err := checkDryTiming(scene, base, items, envelopes, check); err != nil {
		return media.Audio{}, levels, err
	}
	if err := reserve(int64(len(items))*256 + int64(len(envelopes.Intervals))*48); err != nil {
		return media.Audio{}, levels, err
	}
	gains, err := envelopes.frames(scene, base.Frames())
	if err != nil {
		return media.Audio{}, levels, err
	}
	placements, err := placementTreatments(items, load)
	if err != nil {
		return media.Audio{}, levels, err
	}
	return media.MixPlacements(base, placements, gains, reserve, check)
}

func placementTreatments(items []Placement, load func(string) (media.Audio, error)) ([]media.PositionedTreatment, error) {
	placements := make([]media.PositionedTreatment, 0, len(items))
	for _, p := range items {
		dry, err := load(p.SoundID)
		if err != nil {
			return nil, err
		}
		if dry.Metadata().Digest != p.DryDigest {
			return nil, sceneProblem(ErrReviewSource, SoundPrefix+p.SoundID, "restore the dry asset used by this placement")
		}
		dry, err = dry.Clip(p.SourceStart, p.SourceEnd)
		if err != nil {
			return nil, InvalidPlacement(p.ID, err.Error())
		}
		placements = append(placements, media.PositionedTreatment{
			Audio: dry, StartFrame: p.StartFrame, Name: p.ID, Treatment: p.Treatment,
			ReplaceFrames: media.FrameAtMS(p.ReplaceMS, media.StereoRate),
		})
	}
	return placements, nil
}
