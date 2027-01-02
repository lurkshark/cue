package project

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/mix"
)

const scriptMixDependency = "scene-mix:"
const mixFramesPerMS = mix.WorkingRate / 1000
const dryTimingReason = "The dry performance changed. Confirm the timing or move this edit."

var ErrMixTiming = errors.New("mix timing needs review")

type ScenePlacement struct {
	Placement
	FixedMS   int64
	OffsetMS  int64
	TimingPin string
	HasTiming bool
	Layer     SceneLayer
}

type SceneEnvelope struct {
	ID string
	EnvelopeInterval
	TimingPin        string
	UnresolvedReason string
}

type SceneMixSettings struct {
	Placements []ScenePlacement
	Envelopes  []SceneEnvelope
	Gaps       []SceneGap
}

func (s SceneMixSettings) empty() bool { return len(s.Placements)+len(s.Envelopes)+len(s.Gaps) == 0 }

func (s SceneMixSettings) equal(other SceneMixSettings) bool {
	return slices.EqualFunc(s.Placements, other.Placements, func(a, b ScenePlacement) bool {
		return a.FixedMS == b.FixedMS && a.OffsetMS == b.OffsetMS && a.TimingPin == b.TimingPin && a.HasTiming == b.HasTiming && equalPlacements(a.Placement, b.Placement) && reflect.DeepEqual(a.Layer, b.Layer)
	}) && slices.Equal(s.Envelopes, other.Envelopes) && slices.EqualFunc(s.Gaps, other.Gaps, func(a, b SceneGap) bool { return reflect.DeepEqual(a, b) })
}

type dryMixInput struct {
	take    Take
	frames  int64
	pin     string
	recipe  *AudioRecipe
	layered bool
}

func (r *ChangeRun) mixDry(id string, base bool) (dryMixInput, error) {
	strategy, err := r.Strategy(base)
	dry := dryMixInput{layered: strategy.Layout == layeredLayout}
	if err != nil {
		return dry, err
	}
	take, err := r.selectedPerformance(id, base)
	dry.take = take
	if err != nil || take.Ref == "" {
		return dry, err
	}
	dry.frames = workingTakeFrames(take)
	dry.pin = fingerprint(take.Ref, take.Digest)
	record, staged, err := r.activeScriptEdit(id, take.Ref, base)
	if err != nil {
		return dry, err
	}
	if staged != nil {
		dry.frames, dry.recipe = staged.Value.Frames(), staged.Recipe
		dry.pin = fingerprint(dry.pin, staged.Value.RecipeDigest())
	} else if record.Frames > 0 {
		dry.frames = record.Frames
		dry.recipe, err = record.Recipe.shape()
		dry.pin = fingerprint(dry.pin, record.Digest)
	}
	return dry, err
}

func (r *ChangeRun) mixSettings(id string, base bool) (SceneMixSettings, scriptMixRecord, error) {
	if err := r.observe(scriptMixDependency + id); err != nil {
		return SceneMixSettings{}, scriptMixRecord{}, err
	}
	record, err := r.base.tx.scriptMixRecord("scene_id", id)
	if err == nil && !base {
		if settings, found := r.work.edits.scriptMixSettings[id]; found {
			return settings, record, nil
		}
	}
	return record.Settings, record, err
}

func (r *ChangeRun) keepMixSettings(id string, settings SceneMixSettings, committed scriptMixRecord) {
	if settings.equal(committed.Settings) {
		delete(r.work.edits.scriptMixSettings, id)
		return
	}
	r.work.edits.scriptMixSettings[id] = settings
}

func mixPlacementIndex(items []ScenePlacement, id string) int {
	return slices.IndexFunc(items, func(p ScenePlacement) bool { return p.ID == id })
}

func mixEnvelopeIndex(items []SceneEnvelope, id string) int {
	return slices.IndexFunc(items, func(e SceneEnvelope) bool { return e.ID == id })
}

func (r *ChangeRun) MixPlacement(id, name string, base bool) (ScenePlacement, error) {
	settings, err := r.SceneMixSettings(id, base)
	if err != nil {
		return ScenePlacement{}, err
	}
	if i := mixPlacementIndex(settings.Placements, name); i >= 0 {
		return settings.Placements[i], nil
	}
	return ScenePlacement{}, InvalidPlacement(name, mixIDHint(name, mixPlacementIDs(settings.Placements), "scene.placements"))
}

func mixPlacementIDs(items []ScenePlacement) []string {
	ids := make([]string, len(items))
	for i, p := range items {
		ids[i] = p.ID
	}
	return ids
}

func mixIDHint(id string, available []string, collection string) string {
	if closest := names.Closest(id, available); len(closest) != 0 {
		return "did you mean " + strings.Join(closest, ", ") + "? Use " + collection + " to list the available IDs."
	}
	return "use " + collection + " to list the available IDs"
}

func (r *ChangeRun) MixEnvelope(id, name string, base bool) (SceneEnvelope, error) {
	settings, err := r.SceneMixSettings(id, base)
	if err != nil {
		return SceneEnvelope{}, err
	}
	if i := mixEnvelopeIndex(settings.Envelopes, name); i >= 0 {
		return settings.Envelopes[i], nil
	}
	names := make([]string, len(settings.Envelopes))
	for i, e := range settings.Envelopes {
		names[i] = e.ID
	}
	return SceneEnvelope{}, sceneProblem(ErrInvalidEnvelope, name, mixIDHint(name, names, "scene.envelopes"))
}

func (r *ChangeRun) SceneMixSettings(id string, base bool) (SceneMixSettings, error) {
	settings, _, err := r.mixSettings(id, base)
	if err != nil || settings.empty() {
		return settings, err
	}
	scene, err := r.Scene(id, base, true)
	if err != nil {
		return settings, err
	}
	dry, err := r.mixDry(id, base)
	if err != nil {
		return settings, err
	}
	return r.resolveSceneMix(settings, dry, scene.Scene, base)
}

func (s SceneMixSettings) resolve(dry dryMixInput, cues []Cue) (SceneMixSettings, error) {
	s.Placements = slices.Clone(s.Placements)
	s.Envelopes = slices.Clone(s.Envelopes)
	var spans []media.AudioSpan
	if slices.ContainsFunc(s.Placements, func(p ScenePlacement) bool { return p.Source != nil }) {
		var err error
		spans, err = mixAnchorSpans(dry)
		if err != nil {
			return s, err
		}
	}
	for i, p := range s.Placements {
		p.UnresolvedReason = ""
		if p.Source != nil {
			p.Placement = p.resolveAnchor(dry.take, cues, spans)
			p.HasTiming = p.HasTiming || p.UnresolvedReason == ""
		} else if p.TimingPin != dry.pin {
			p.UnresolvedReason = dryTimingReason
		}
		if p.UnresolvedReason == "" && p.ReplaceMS != 0 && p.CheckReplacement(dry.frames) != nil {
			p.UnresolvedReason = "The replacement falls outside the dry performance. Move it to a confirmed interval."
		}
		s.Placements[i] = p
	}
	for i := range s.Envelopes {
		s.Envelopes[i].UnresolvedReason = ""
		if s.Envelopes[i].TimingPin != dry.pin {
			s.Envelopes[i].UnresolvedReason = dryTimingReason
		}
	}
	return s, nil
}

func mixAnchorSpans(dry dryMixInput) ([]media.AudioSpan, error) {
	if dry.take.Ref == "" {
		return nil, nil
	}
	if dry.recipe == nil {
		return []media.AudioSpan{{SourceRef: dry.take.Ref, SourceDigest: dry.take.Digest, SourceEnd: dry.frames, ResultEnd: dry.frames}}, nil
	}
	mapping, err := dry.recipe.TimeMap()
	if err != nil {
		return nil, err
	}
	var spans []media.AudioSpan
	for _, span := range mapping.Spans {
		if span.Source == dry.take.Ref {
			spans = append(spans, media.AudioSpan{SourceRef: dry.take.Ref, SourceDigest: dry.take.Digest, SourceStart: span.workStart,
				SourceEnd: span.workEnd, ResultStart: span.ResultStart, ResultEnd: span.ResultEnd})
		}
	}
	slices.SortFunc(spans, func(a, b media.AudioSpan) int { return cmp.Compare(a.SourceStart, b.SourceStart) })
	return spans, nil
}

// MixPosition is a new position on the output clock or on one confirmed source.
type MixPosition struct {
	Kind, Name, Take string
	AtMS, OffsetMS   int64
}

func (r *ChangeRun) placeAt(id string, p ScenePlacement, pos MixPosition, dry dryMixInput, cues []Cue) (ScenePlacement, error) {
	p.Anchor, p.FixedMS, p.OffsetMS = pos.Kind, pos.AtMS, pos.OffsetMS
	p.Source, p.TimingPin, p.UnresolvedReason = nil, "", ""
	p.Layer.Gap, p.Layer.Uncertain = "", ""
	const limit = media.MaxStereoWAVFrames / mixFramesPerMS
	if pos.OffsetMS < -limit || pos.OffsetMS > limit {
		return p, InvalidPlacement(p.ID, "offset_ms is outside the scene timeline")
	}
	switch pos.Kind {
	case "fixed":
		at := pos.AtMS + pos.OffsetMS
		if pos.AtMS < 0 || pos.AtMS > limit || at < 0 || at > limit {
			return p, InvalidPlacement(p.ID, "place the sound at a nonnegative time within the scene timeline")
		}
		p.TimingPin, p.HasTiming = dry.pin, true
		movePlacement(&p, at*mixFramesPerMS)
	case "gap":
		p.Layer.Gap = pos.Name
		p.HasTiming = false
	case "before", "after", "marker":
		take := dry.take
		if pos.Kind != "marker" && timingCue(cues, pos.Name).Kind != "dialogue" {
			return p, InvalidPlacement(p.ID, "anchor to a dialogue line in this scene")
		}
		if pos.Take != "" && pos.Take != take.Ref {
			var err error
			take, err = r.Take(pos.Take, false)
			if err != nil {
				return p, err
			}
			if take.Scene != ScenePrefix+id {
				return p, InvalidPlacement(p.ID, "anchor to a marker on a take from this scene")
			}
		}
		p.Source = &PlacementSource{TakeMark: TakeMark{Take: take.Ref, Digest: take.Digest, Name: pos.Name}, OffsetMS: pos.OffsetMS}
		if take.Ref != "" && pos.Name != "" {
			marks, err := r.Marks(take, false)
			if err != nil {
				return p, err
			}
			for _, mark := range marks {
				if mark.Name == pos.Name && (mark.StartMS == mark.EndMS) == (pos.Kind == "marker") {
					p.Source.TakeMark, p.Source.Confirmed = mark, true
					break
				}
			}
		}
		spans, err := mixAnchorSpans(dry)
		if err != nil {
			return p, err
		}
		p.Placement = p.resolveAnchor(dry.take, cues, spans)
		p.HasTiming = p.HasTiming || p.UnresolvedReason == ""
		if strings.Contains(p.UnresolvedReason, "offset") {
			return p, InvalidPlacement(p.ID, p.UnresolvedReason)
		}
	default:
		return p, InvalidPlacement(p.ID, "supply exactly one of at_ms, before, after or at")
	}
	return p, nil
}

func movePlacement(p *ScenePlacement, start int64) {
	p.DirectEndFrame += start - p.StartFrame
	p.EndFrame += start - p.StartFrame
	p.StartFrame = start
}

func (r *ChangeRun) ChangeMixPlacement(id, name, action string, audio *ScriptAudio, position *MixPosition, gain, pan float64, fadeIn, fadeOut, replace int64, layer SceneLayerOptions) error {
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before editing its mix")
	}
	settings, committed, err := r.mixSettings(id, false)
	if err != nil {
		return err
	}
	index := mixPlacementIndex(settings.Placements, name)
	if !catalogID.MatchString(name) || action == "add" && index >= 0 {
		return InvalidPlacement(name, "choose an unused bare placement ID")
	}
	if action != "add" && index < 0 {
		return InvalidPlacement(name, mixIDHint(name, mixPlacementIDs(settings.Placements), "scene.placements"))
	}
	settings.Placements = slices.Clone(settings.Placements)
	if action == "remove" {
		settings.Placements = slices.Delete(settings.Placements, index, index+1)
		r.keepMixSettings(id, settings, committed)
		return nil
	}
	dry, err := r.mixDry(id, false)
	if err != nil {
		return err
	}
	var p ScenePlacement
	if action == "add" {
		p.ID, p.ReplaceMS = name, replace
		p.Treatment = media.Treatment{GainDB: gain, Pan: pan, FadeInMS: fadeIn, FadeOutMS: fadeOut}
	} else {
		p = settings.Placements[index]
	}
	switch action {
	case "gain":
		p.Treatment.GainDB = gain
	case "adjust":
		p.Treatment.GainDB += gain
	case "confirm":
		if p.Source == nil {
			p.TimingPin = dry.pin
		} else {
			position = &MixPosition{Kind: p.Anchor, Name: p.Source.Name, OffsetMS: p.Source.OffsetMS}
		}
	}
	if dry.layered {
		p, err = r.editLayeredPlacement(id, p, dry, scene.Cues, action, audio, position, layer)
		if err != nil {
			return err
		}
	} else if layer.active() || position != nil && position.Kind == "gap" {
		return InvalidPlacement(name, "tracks, gaps, looping, ducking and peak normalization require a layered scene")
	} else if p, err = r.editIntegratedPlacement(id, p, dry, scene.Cues, action, audio, position); err != nil {
		return err
	}
	if action == "add" {
		settings.Placements = append(settings.Placements, p)
	} else {
		settings.Placements[index] = p
	}
	r.keepMixSettings(id, settings, committed)
	if p.Source != nil {
		r.work.rememberCueID(id, p.Source.Name)
	}
	if p.Layer.UntilLine != nil {
		r.work.rememberCueID(id, p.Layer.UntilLine.Name)
	}
	return nil
}

func (r *ChangeRun) editIntegratedPlacement(id string, p ScenePlacement, dry dryMixInput, cues []Cue, action string, audio *ScriptAudio, position *MixPosition) (ScenePlacement, error) {
	name := p.ID
	if audio != nil {
		if audio.Recipe == nil || audio.Recipe.Operation != "source" ||
			!strings.HasPrefix(audio.Recipe.Asset.Ref, SoundPrefix) {
			return p, InvalidPlacement(name, "supply the whole dry audio from project.sound(id).audio")
		}
		p.SoundID = strings.TrimPrefix(audio.Recipe.Asset.Ref, SoundPrefix)
	}
	sound, err := r.Sound(p.SoundID, false)
	if err != nil {
		return p, err
	}
	if audio != nil && (sound.Digest != audio.Recipe.Asset.Digest || sound.Frames != audio.Value.Frames()) {
		return p, InvalidPlacement(name, "supply the whole dry audio from project.sound(id).audio")
	}
	p.Placement, err = resolvePlacementSound(p.Placement, sound, p.SoundID)
	if err != nil {
		return p, err
	}
	if position != nil {
		p, err = r.placeAt(id, p, *position, dry, cues)
		if err != nil {
			return p, err
		}
	}
	if action == "audio" && p.Source != nil {
		spans, err := mixAnchorSpans(dry)
		if err != nil {
			return p, err
		}
		p.Placement = p.resolveAnchor(dry.take, cues, spans)
		p.HasTiming = p.HasTiming || p.UnresolvedReason == ""
	}
	if p.EndFrame > media.MaxStereoWAVFrames {
		return p, InvalidPlacement(name, "the sound extends past the scene timeline")
	}
	if p.UnresolvedReason == "" && (action == "add" || action == "position" || action == "audio" || action == "confirm") {
		if err := p.CheckReplacement(dry.frames); err != nil {
			return p, err
		}
	}
	return p, nil
}

type MixEnvelopeUpdate struct {
	StartMS, EndMS, FadeMS *int64
	GainDB                 *float64
}

func (r *ChangeRun) ChangeMixEnvelope(id, name, action string, update MixEnvelopeUpdate) error {
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before editing its mix")
	}
	settings, committed, err := r.mixSettings(id, false)
	if err != nil {
		return err
	}
	index := mixEnvelopeIndex(settings.Envelopes, name)
	invalid := func(detail string) error { return sceneProblem(ErrInvalidEnvelope, name, detail) }
	if !catalogID.MatchString(name) || action == "add" && index >= 0 {
		return invalid("choose an unused bare envelope ID")
	}
	if action != "add" && index < 0 {
		return invalid("use an existing envelope ID in this scene")
	}
	settings.Envelopes = slices.Clone(settings.Envelopes)
	if action == "remove" {
		settings.Envelopes = slices.Delete(settings.Envelopes, index, index+1)
		r.keepMixSettings(id, settings, committed)
		return nil
	}
	dry, err := r.mixDry(id, false)
	if err != nil {
		return err
	}
	e := SceneEnvelope{ID: name}
	if index >= 0 {
		e = settings.Envelopes[index]
	}
	if update.StartMS != nil {
		e.StartMS = *update.StartMS
	}
	if update.EndMS != nil {
		e.EndMS = *update.EndMS
	}
	if update.FadeMS != nil {
		e.FadeInMS, e.FadeOutMS = *update.FadeMS, *update.FadeMS
	}
	if update.GainDB != nil {
		e.GainDB = *update.GainDB
	}
	previous := SceneEnvelope{}
	if index >= 0 {
		previous = settings.Envelopes[index]
	}
	moved := action == "add" || e.StartMS != previous.StartMS || e.EndMS != previous.EndMS
	if action == "confirm" || moved {
		e.TimingPin = dry.pin
		e.UnresolvedReason = ""
	}
	bound := dry.frames
	if e.TimingPin != dry.pin {
		bound = max(bound, media.FrameAtMS(e.EndMS, mix.WorkingRate))
	}
	if _, err := (GainEnvelopes{Intervals: []EnvelopeInterval{e.EnvelopeInterval}}).frames(id, bound); err != nil {
		return invalid(err.Error())
	}
	for _, other := range settings.Envelopes {
		if other.ID != name && e.StartMS < other.EndMS && other.StartMS < e.EndMS {
			return invalid("the interval overlaps envelope " + other.ID)
		}
	}
	if index < 0 {
		settings.Envelopes = append(settings.Envelopes, e)
	} else {
		settings.Envelopes[index] = e
	}
	r.keepMixSettings(id, settings, committed)
	return nil
}

type UnresolvedEnvelope struct {
	Scene    string `json:"scene"`
	Envelope string `json:"envelope"`
	Reason   string `json:"reason"`
}

func (s SceneMixSettings) timingErrors(scene string) ([]UnresolvedPlacement, []UnresolvedEnvelope) {
	var placements []UnresolvedPlacement
	var envelopes []UnresolvedEnvelope
	for _, p := range s.Placements {
		if p.UnresolvedReason != "" {
			placements = append(placements, UnresolvedPlacement{ScenePrefix + scene, p.ID, p.UnresolvedReason})
		}
	}
	for _, e := range s.Envelopes {
		if e.UnresolvedReason != "" {
			envelopes = append(envelopes, UnresolvedEnvelope{ScenePrefix + scene, e.ID, e.UnresolvedReason})
		}
	}
	return placements, envelopes
}

func (s SceneMixSettings) checkTiming(scene string) error {
	for _, gap := range s.Gaps {
		if gap.UnresolvedReason != "" {
			return invalidMixGap(gap.ID, gap.UnresolvedReason)
		}
	}
	placements, envelopes := s.timingErrors(scene)
	if len(placements) != 0 {
		return sceneProblem(ErrMixTiming, placements[0].Placement, placements[0].Reason)
	}
	if len(envelopes) != 0 {
		return sceneProblem(ErrMixTiming, envelopes[0].Envelope, envelopes[0].Reason)
	}
	return nil
}

func mixOverload(scene string, frame int64, peak float64) error {
	return sceneProblem(mix.ErrMixOverload, ScenePrefix+scene,
		fmt.Sprintf("the summed mix overloads at frame %d (%.3f ms). Reduce it by %.3f dB", frame, float64(frame)/mixFramesPerMS, 20*math.Log10(peak)))
}

func (r *ChangeRun) SceneMixRevision(id string, base bool) (string, error) {
	record, err := r.currentMixRecord(id, base)
	if record.Revision == "" {
		return r.base.Revision, err
	}
	return record.Revision, err
}
