package project

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

const MaxSceneMixMS = media.MaxStereoWAVFrames / mixFramesPerMS

type SceneGap struct {
	ID                             string
	AtMS                           int64
	After                          *PlacementSource
	MS                             *int64
	HoldMS                         int64
	CutFrame, StartFrame, EndFrame int64
	UnresolvedReason               string
}

type UnresolvedGap struct {
	Scene  string `json:"scene"`
	Gap    string `json:"gap"`
	Reason string `json:"reason"`
}

type SceneLayer struct {
	Track, Stem, Gap, Uncertain, AudioRef string
	Audio, Input                          savedRecipe
	Until                                 MixPosition
	UntilLine                             *PlacementSource
	CrossfadeMS                           int64
	DuckDB                                float64
	NormalizePeak                         *float64
	DirectFrames, TailFrames              int64
}

type SceneLayerOptions struct {
	Track         string
	Until         *MixPosition
	CrossfadeMS   int64
	DuckDB        float64
	NormalizePeak *float64
}

func (o SceneLayerOptions) active() bool {
	return o.Track != "" || o.Until != nil || o.CrossfadeMS != 0 || o.DuckDB != 0 || o.NormalizePeak != nil
}

func (r *ChangeRun) ChangeMixGap(id, name, action string, pos *MixPosition, length *int64) error {
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return err
	}
	if scene.Retired {
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before editing its mix")
	}
	strategy, err := r.Strategy(false)
	if err != nil {
		return err
	}
	if strategy.Layout != layeredLayout && action != "remove" {
		return invalidMixGap(name, "gaps require a layered scene")
	}
	if length != nil && (*length < 0 || *length > MaxSceneMixMS) {
		return invalidMixGap(name, "use a nonnegative length within the WAV timeline")
	}
	settings, committed, err := r.mixSettings(id, false)
	if err != nil {
		return err
	}
	i := gapIndex(settings.Gaps, name)
	if !catalogID.MatchString(name) || (action == "add") == (i >= 0) {
		return invalidMixGap(name, "use a unique bare ID to add a gap or an existing ID to edit it")
	}
	settings.Gaps = slices.Clone(settings.Gaps)
	gap := SceneGap{ID: name}
	if i >= 0 {
		gap = settings.Gaps[i]
	}
	if pos != nil {
		if err := r.setGapPosition(id, &gap, *pos, scene.Cues); err != nil {
			return err
		}
	}
	switch action {
	case "add":
		gap.MS = length
		if pos != nil {
			gap.HoldMS = pos.OffsetMS
		}
		settings.Gaps = append(settings.Gaps, gap)
	case "move":
		settings.Gaps[i] = gap
	case "length":
		gap.MS = length
		settings.Gaps[i] = gap
	case "hold":
		gap.HoldMS = *length
		settings.Gaps[i] = gap
	case "remove":
		settings.Gaps = slices.Delete(settings.Gaps, i, i+1)
	}
	r.keepMixSettings(id, settings, committed)
	return nil
}

func (r *ChangeRun) setGapPosition(id string, gap *SceneGap, pos MixPosition, cues []Cue) error {
	switch pos.Kind {
	case "fixed":
		if pos.AtMS < 0 || pos.AtMS > MaxSceneMixMS {
			return invalidMixGap(gap.ID, "choose a nonnegative cut position within the dialogue")
		}
		gap.AtMS, gap.After = pos.AtMS, nil
	case "after":
		dry, err := r.mixDry(id, false)
		if err != nil {
			return err
		}
		pos.OffsetMS = 0
		p, err := r.placeAt(id, ScenePlacement{}, pos, dry, cues)
		if err != nil {
			return err
		}
		gap.AtMS, gap.After = 0, p.Source
	default:
		return invalidMixGap(gap.ID, "supply exactly one of at_ms or after")
	}
	return nil
}

func gapIndex(gaps []SceneGap, name string) int {
	return slices.IndexFunc(gaps, func(g SceneGap) bool { return g.ID == name })
}

func invalidMixGap(id, detail string) error {
	return sceneProblem(ErrInvalidLayeredMix, id, detail)
}

func (r *ChangeRun) MixGap(id, name string, base bool) (SceneGap, error) {
	settings, err := r.SceneMixSettings(id, base)
	if err != nil {
		return SceneGap{}, err
	}
	if i := gapIndex(settings.Gaps, name); i >= 0 {
		return settings.Gaps[i], nil
	}
	return SceneGap{}, invalidMixGap(name, "use an existing gap ID in this scene")
}

func (r *ChangeRun) editLayeredPlacement(id string, p ScenePlacement, dry dryMixInput, cues []Cue, action string, audio *ScriptAudio, position *MixPosition, o SceneLayerOptions) (ScenePlacement, error) {
	fail := func(reason string) (ScenePlacement, error) { return p, InvalidPlacement(p.ID, reason) }
	p.GainDB, p.Pan = p.Treatment.GainDB, p.Treatment.Pan
	if _, err := p.Treatment.Extent(media.MaxStereoWAVFrames); err != nil {
		return fail(err.Error())
	}
	if o.CrossfadeMS < 0 || o.CrossfadeMS > MaxSceneMixMS || o.CrossfadeMS > 0 && o.Until == nil ||
		o.DuckDB > 0 || math.IsNaN(o.DuckDB) || math.IsInf(o.DuckDB, 0) {
		return fail("use nonnegative crossfade_ms with until and finite, nonpositive duck_db")
	}
	if o.NormalizePeak != nil && !(*o.NormalizePeak > 0 && *o.NormalizePeak <= 1) {
		return fail("normalize_peak must be greater than zero and at most one")
	}
	if action == "add" {
		p.Layer.CrossfadeMS, p.Layer.DuckDB, p.Layer.NormalizePeak = o.CrossfadeMS, o.DuckDB, o.NormalizePeak
		if o.Until != nil {
			p.Layer.Until = *o.Until
			if o.Until.Kind == "before" {
				target, err := r.placeAt(id, ScenePlacement{Placement: Placement{PlacementInfo: PlacementInfo{ID: p.ID}}}, *o.Until, dry, cues)
				if err != nil {
					return p, err
				}
				p.Layer.UntilLine = target.Source
			}
		}
	}
	if action == "add" || action == "audio" {
		p.Layer.Track, p.Layer.Audio, p.Layer.AudioRef = o.Track, nil, ""
		p.SoundID = o.Track
		if audio != nil {
			recipe, err := audio.Recipe.saved()
			if err != nil {
				return fail("supply audio made from project sounds, recordings or silence")
			}
			p.Layer.Audio = recipe
			for _, node := range recipe {
				if node.Asset == nil {
					continue
				}
				if strings.HasPrefix(node.Asset.Ref, SoundPrefix) {
					p.SoundID = strings.TrimPrefix(node.Asset.Ref, SoundPrefix)
					p.Layer.AudioRef = node.Asset.Ref
					break
				}
				if p.Layer.AudioRef == "" {
					p.Layer.AudioRef = node.Asset.Ref
				}
			}
			if p.Layer.AudioRef == "" {
				p.Layer.AudioRef = "audio"
			}
		}
	}
	if position != nil {
		last := p
		p.StartFrame, p.DirectEndFrame, p.EndFrame = 0, 0, 0
		p, err := r.placeAt(id, p, *position, dry, cues)
		p.HasTiming = last.HasTiming
		if last.HasTiming {
			p.StartFrame, p.DirectEndFrame, p.EndFrame = last.StartFrame, last.DirectEndFrame, last.EndFrame
		}
		return p, err
	}
	return p, nil
}

func mixTakeRecipe(take Take) *AudioRecipe {
	return &AudioRecipe{Operation: "source", Asset: assetForTake(take), Frames: workingTakeFrames(take),
		SourceFrames: take.Frames, Rate: take.SampleRate}
}

func (r *ChangeRun) layerInput(id string, p *ScenePlacement, stems map[string]string, base bool) error {
	input := p.Layer.Audio
	p.Layer.Stem = media.EffectsStem
	p.Layer.Input, p.Layer.DirectFrames, p.Layer.TailFrames = nil, 0, 0
	if p.Layer.Track != "" {
		cue := p.Layer.Track
		stem := stems[cue]
		if stem == "" {
			p.UnresolvedReason = "Restore sound cue " + cue + " or select a different track."
			return nil
		}
		p.Layer.Stem = stem
		take, err := r.selectedTrack(id, cue, base)
		if err != nil {
			return err
		}
		if take.Ref == "" {
			p.UnresolvedReason = "Select a recording for sound cue " + cue + "."
			return nil
		}
		record, staged, err := r.activeScriptEdit(scriptEditKey(id, cue), take.Ref, base)
		if err != nil {
			return err
		}
		switch {
		case staged != nil:
			input, err = staged.Recipe.saved()
		case record.Frames != 0:
			input = record.Recipe
		default:
			input, err = mixTakeRecipe(take).saved()
		}
		if err != nil {
			return err
		}
	} else if len(input) == 0 && p.SoundID != "" {
		// A whole project sound authored under the integrated strategy has no
		// layer recipe of its own.
		sound, err := r.Sound(p.SoundID, base)
		if err != nil {
			return err
		}
		recipe := AudioRecipe{Operation: "source", Asset: assetForSound(sound), Frames: sound.Frames,
			SourceFrames: sound.Frames, Rate: sound.SampleRate}
		input, err = recipe.saved()
		if err != nil {
			return err
		}
	}
	if len(input) == 0 {
		p.UnresolvedReason = "Select audio for this placement."
		return nil
	}
	top := input[len(input)-1]
	direct := top.Frames
	for top.Operation == "reflections" {
		top = input[top.Inputs[0]]
		direct = top.Frames
	}
	if direct <= 0 {
		return InvalidPlacement(p.ID, "the placement needs a nonempty direct sound")
	}
	p.Layer.Input = input
	p.Layer.DirectFrames, p.Layer.TailFrames = direct, input[len(input)-1].Frames-direct
	p.DryDigest = fingerprint(input)
	p.SourceStart, p.SourceEnd = 0, direct
	return nil
}

func (r *ChangeRun) resolveSceneMix(s SceneMixSettings, dry dryMixInput, scene Scene, base bool) (SceneMixSettings, error) {
	if !dry.layered {
		return r.resolveIntegratedSceneMix(s, dry, scene.Cues, base)
	}
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	s.Placements, s.Gaps, s.Envelopes = slices.Clone(s.Placements), slices.Clone(s.Gaps), slices.Clone(s.Envelopes)
	stems := layeredSoundStems(scene)
	for i := range s.Placements {
		p := &s.Placements[i]
		p.UnresolvedReason = ""
		if err := r.layerInput(id, p, stems, base); err != nil {
			return s, err
		}
		if p.Layer.Uncertain != "" {
			p.UnresolvedReason = p.Layer.Uncertain
		}
		if p.Layer.Uncertain != "" || len(p.Layer.Input) == 0 {
			p.HasTiming = false
		}
	}
	spans, err := mixAnchorSpans(dry)
	if err != nil {
		return s, err
	}
	var marks []TakeMark
	if len(s.Gaps) != 0 && dry.take.Ref != "" {
		marks, err = r.Marks(dry.take, base)
		if err != nil {
			return s, err
		}
	}
	speech := gapSpeechPortions(dry, scene.Cues, spans, marks)
	clock, err := s.placeGaps(dry, scene.Cues, spans, speech)
	if err != nil {
		return s, err
	}
	nextInGap := make(map[string]int64, len(s.Gaps))
	for _, gap := range s.Gaps {
		nextInGap[gap.ID] = gap.StartFrame
	}
	for i := range s.Placements {
		p := &s.Placements[i]
		if p.Anchor == "gap" && p.UnresolvedReason == "" {
			index := gapIndex(s.Gaps, p.Layer.Gap)
			if index < 0 || s.Gaps[index].UnresolvedReason != "" {
				p.UnresolvedReason = "Restore or resolve gap " + p.Layer.Gap + " or move this placement."
				continue
			}
			gap := s.Gaps[index]
			if p.OffsetMS < 0 {
				return s, InvalidPlacement(p.ID, "use a nonnegative offset inside a gap")
			}
			p.StartFrame = nextInGap[gap.ID] + p.OffsetMS*mixFramesPerMS
			if p.StartFrame > gap.EndFrame {
				return s, invalidMixGap(gap.ID, "the placed sounds do not fit within the gap length")
			}
			if err := s.resolveLayer(p, dry, scene.Cues, spans, clock); err != nil {
				return s, err
			}
			if p.UnresolvedReason != "" {
				continue
			}
			if p.DirectEndFrame > gap.EndFrame {
				return s, invalidMixGap(gap.ID, "the placed sounds do not fit within the gap length")
			}
			nextInGap[gap.ID] = p.DirectEndFrame
		} else if err := s.resolveLayer(p, dry, scene.Cues, spans, clock); err != nil {
			return s, err
		}
	}
	for i := range s.Envelopes {
		s.Envelopes[i].UnresolvedReason = ""
		if s.Envelopes[i].TimingPin != dry.pin {
			s.Envelopes[i].UnresolvedReason = dryTimingReason
		}
	}
	return s, nil
}

func (p ScenePlacement) supportsIntegratedMix() bool {
	layer := p.Layer
	if layer.Track != "" || layer.Gap != "" || layer.Until.Kind != "" || layer.DuckDB != 0 || layer.NormalizePeak != nil {
		return false
	}
	return len(layer.Audio) == 0 || len(layer.Audio) == 1 && layer.Audio[0].Operation == "source" &&
		layer.Audio[0].Asset != nil && layer.Audio[0].Asset.Ref == SoundPrefix+p.SoundID
}

func (r *ChangeRun) resolveIntegratedSceneMix(s SceneMixSettings, dry dryMixInput, cues []Cue, base bool) (SceneMixSettings, error) {
	s.Placements, s.Gaps = slices.Clone(s.Placements), slices.Clone(s.Gaps)
	for i := range s.Placements {
		p := &s.Placements[i]
		if !p.supportsIntegratedMix() || len(p.Layer.Input) == 0 {
			continue
		}
		sound, err := r.Sound(p.SoundID, base)
		if err != nil {
			return s, err
		}
		p.Placement, err = resolvePlacementSound(p.Placement, sound, p.SoundID)
		if err != nil {
			return s, err
		}
		p.Layer = SceneLayer{}
	}
	s, err := s.resolve(dry, cues)
	if err != nil {
		return s, err
	}
	for i := range s.Placements {
		p := &s.Placements[i]
		if !p.supportsIntegratedMix() {
			p.HasTiming = false
			p.UnresolvedReason = "This placement requires a layered strategy. Remove it or choose a layered strategy."
		}
	}
	for i := range s.Gaps {
		s.Gaps[i].UnresolvedReason = "This gap requires a layered strategy. Remove it or choose a layered strategy."
	}
	return s, nil
}

func mappedGapSpeech(dry dryMixInput, cues []Cue, spans []media.AudioSpan, marks []TakeMark) []layeredSpeechSpan {
	var speech []layeredSpeechSpan
	for _, mark := range marks {
		if mark.EndMS <= mark.StartMS || timingCue(cues, mark.Name).Kind != "dialogue" {
			continue
		}
		first, last := sourceInterval(dry.take.ProbeResult, mark.StartMS, mark.EndMS)
		start, end, reason := mapAnchor(dry.take, spans, first, last)
		if reason == "" {
			speech = append(speech, layeredSpeechSpan{mark.Name, start, end})
		}
	}
	return speech
}

// A surviving piece of a confirmed line is still speech even if an edit makes
// the whole line ineligible as an anchor.
func gapSpeechPortions(dry dryMixInput, cues []Cue, spans []media.AudioSpan, marks []TakeMark) []layeredSpeechSpan {
	var speech []layeredSpeechSpan
	for _, mark := range marks {
		if mark.Digest != dry.take.Digest || mark.EndMS <= mark.StartMS || timingCue(cues, mark.Name).Kind != "dialogue" {
			continue
		}
		first, last := sourceInterval(dry.take.ProbeResult, mark.StartMS, mark.EndMS)
		start, end, reason := mapAnchor(dry.take, spans, first, last)
		if reason == "" {
			speech = append(speech, layeredSpeechSpan{mark.Name, start, end})
			continue
		}
		for _, span := range spans {
			from, to := max(first, span.SourceStart), min(last, span.SourceEnd)
			if from < to {
				offset := span.ResultStart - span.SourceStart
				speech = append(speech, layeredSpeechSpan{mark.Name, from + offset, to + offset})
			}
		}
	}
	return speech
}

func checkGapSpeech(id string, cut int64, speech []layeredSpeechSpan) error {
	for _, line := range speech {
		if line.StartFrame < cut && cut < line.EndFrame {
			return invalidMixGap(id, "the gap cuts through confirmed speech for "+line.Cue)
		}
	}
	return nil
}

func (record scriptMixRecord) checkGapEvidence(tx *catalogTx, scene Scene, take Take) error {
	if len(record.Settings.Gaps) == 0 {
		return nil
	}
	shape, err := record.Dry.shape()
	if err != nil {
		return err
	}
	dry := dryMixInput{take: take, frames: shape.Frames, recipe: shape}
	spans, err := mixAnchorSpans(dry)
	if err != nil {
		return err
	}
	marks, err := tx.takeMarks(take.Ref)
	if err != nil {
		return err
	}
	speech := gapSpeechPortions(dry, scene.Cues, spans, marks)
	for _, gap := range record.Settings.Gaps {
		if err := checkGapSpeech(gap.ID, gap.CutFrame, speech); err != nil {
			return err
		}
	}
	return nil
}

func mapLayerAnchor(kind string, source *PlacementSource, dry dryMixInput, cues []Cue, spans []media.AudioSpan) (int64, string) {
	copy := *source
	copy.OffsetMS = 0
	p := Placement{PlacementInfo: PlacementInfo{Anchor: kind, Source: &copy}}
	p = p.resolveAnchor(dry.take, cues, spans)
	return p.StartFrame, p.UnresolvedReason
}

type sceneLayerClock struct {
	end  int64
	gaps []media.DialogueGapSpan
}

func (s *SceneMixSettings) placeGaps(dry dryMixInput, cues []Cue, spans []media.AudioSpan, speech []layeredSpeechSpan) (sceneLayerClock, error) {
	clock := sceneLayerClock{end: dry.frames}
	last := int64(-1)
	byGap := make(map[string][]int, len(s.Gaps))
	for i, p := range s.Placements {
		if p.Anchor == "gap" {
			byGap[p.Layer.Gap] = append(byGap[p.Layer.Gap], i)
		}
	}
	for i := range s.Gaps {
		gap := &s.Gaps[i]
		gap.CutFrame, gap.StartFrame, gap.EndFrame, gap.UnresolvedReason = 0, 0, 0, ""
		cut := min(dry.frames, gap.AtMS*mixFramesPerMS)
		if gap.AtMS > media.DurationMS(dry.frames, mix.WorkingRate) {
			return clock, invalidMixGap(gap.ID, "the cut must be within the dry dialogue")
		}
		if gap.After != nil {
			cut, gap.UnresolvedReason = mapLayerAnchor("after", gap.After, dry, cues, spans)
			if gap.UnresolvedReason != "" {
				continue
			}
		}
		if cut <= last {
			return clock, invalidMixGap(gap.ID, "gap cuts must be in strictly increasing dialogue positions")
		}
		if err := checkGapSpeech(gap.ID, cut, speech); err != nil {
			return clock, err
		}
		start := cut + clock.end - dry.frames
		length := gap.HoldMS * mixFramesPerMS
		if gap.MS != nil {
			length = *gap.MS * mixFramesPerMS
		} else {
			for _, index := range byGap[gap.ID] {
				p := &s.Placements[index]
				if p.UnresolvedReason != "" {
					continue
				}
				if p.OffsetMS < 0 {
					return clock, InvalidPlacement(p.ID, "use a nonnegative offset inside a gap")
				}
				if p.Layer.Until.Kind != "" {
					return clock, InvalidPlacement(p.ID, "use a fixed-length gap for a loop, since a later loop endpoint moves with an automatic gap")
				}
				length += p.OffsetMS*mixFramesPerMS + p.Layer.DirectFrames
				if length > media.MaxStereoWAVFrames-clock.end {
					return clock, invalidMixGap(gap.ID, "the gap exceeds the remaining WAV timeline")
				}
			}
		}
		if length > media.MaxStereoWAVFrames-clock.end {
			return clock, invalidMixGap(gap.ID, "the gap exceeds the remaining WAV timeline")
		}
		gap.CutFrame, gap.StartFrame, gap.EndFrame = cut, start, start+length
		clock.end += length
		clock.gaps = append(clock.gaps, media.DialogueGapSpan{Name: gap.ID, SourceFrame: cut, StartFrame: start, EndFrame: start + length})
		last = cut
	}
	return clock, nil
}

func (s SceneMixSettings) resolveLayer(p *ScenePlacement, dry dryMixInput, cues []Cue, spans []media.AudioSpan, clock sceneLayerClock) error {
	if p.UnresolvedReason != "" {
		return nil
	}
	var startAt int64
	offset := p.OffsetMS * mixFramesPerMS
	switch p.Anchor {
	case "fixed":
		startAt = p.FixedMS*mixFramesPerMS + offset
		if p.TimingPin != dry.pin {
			p.UnresolvedReason = dryTimingReason
			return nil
		}
	case "gap":
		startAt = p.StartFrame
	default:
		if p.Source == nil {
			return InvalidPlacement(p.ID, "supply exactly one placement position")
		}
		start, reason := mapLayerAnchor(p.Anchor, p.Source, dry, cues, spans)
		if reason != "" {
			p.UnresolvedReason = reason
			return nil
		}
		startAt = rebaseDialogueFrame(start, 0, clock.gaps, p.Anchor != "after") + offset
	}
	invalid := func(reason string) error { return InvalidPlacement(p.ID, reason) }
	if startAt < 0 || startAt > clock.end {
		return invalid("the layer must start within chapter zero and the end of dry dialogue")
	}
	end := startAt + p.Layer.DirectFrames
	switch p.Layer.Until.Kind {
	case "end":
		end = clock.end
	case "gap":
		index := gapIndex(s.Gaps, p.Layer.Until.Name)
		if index < 0 || s.Gaps[index].UnresolvedReason != "" {
			p.UnresolvedReason = "Restore or resolve the loop endpoint gap " + p.Layer.Until.Name + "."
			return nil
		}
		end = s.Gaps[index].StartFrame
	case "before":
		at, reason := mapLayerAnchor("before", p.Layer.UntilLine, dry, cues, spans)
		if reason != "" {
			p.UnresolvedReason = reason
			return nil
		}
		end = rebaseDialogueFrame(at, 0, clock.gaps, true)
	}
	if end <= startAt {
		return invalid("the loop end must be after its start")
	}
	if p.Layer.CrossfadeMS*mixFramesPerMS > p.Layer.DirectFrames/3 {
		return invalid("the crossfade needs source material at least three times its overlap")
	}
	if end > media.MaxStereoWAVFrames-p.Layer.TailFrames {
		return invalid("the sound and its reflections exceed the WAV timeline")
	}
	p.StartFrame, p.DirectEndFrame, p.EndFrame, p.HasTiming = startAt, end, end+p.Layer.TailFrames, true
	if p.Treatment.FadeInMS < 0 || p.Treatment.FadeOutMS < 0 ||
		p.Treatment.FadeInMS > MaxSceneMixMS || p.Treatment.FadeOutMS > MaxSceneMixMS ||
		(p.Treatment.FadeInMS+p.Treatment.FadeOutMS)*mixFramesPerMS > end-startAt {
		return invalid("fades must fit within the direct sound")
	}
	if p.ReplaceMS < 0 || p.ReplaceMS > MaxSceneMixMS || p.CheckReplacement(clock.end) != nil {
		return invalid("replace_ms must fit within the direct sound and dry dialogue")
	}
	return nil
}

func (r *ChangeRun) mixAudioOpener(ctx context.Context, base bool) func(audioAsset) (ScriptAudio, error) {
	return func(asset audioAsset) (ScriptAudio, error) {
		return r.storedAudio(ctx, asset, AudioOrigin{Kind: "edit"}, base)
	}
}
