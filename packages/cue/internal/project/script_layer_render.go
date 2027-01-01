package project

import (
	"fmt"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

// Quiet is evaluated on the working dialogue around a cut in both channels.
const sceneQuietSample = 104
const sceneCutSide = 8

func quietStereo(frame mix.Frame) bool {
	return frame[0] >= -sceneQuietSample && frame[0] <= sceneQuietSample &&
		frame[1] >= -sceneQuietSample && frame[1] <= sceneQuietSample
}

// quietSceneSpans reports contiguous quiet frames clipped to the inspected range.
func quietSceneSpans(dialogue mix.Value, start, end int64, options mix.ReadOptions) ([]mix.FrameInterval, error) {
	if start >= end {
		return nil, nil
	}
	var runs []mix.FrameInterval
	frames := make([]mix.Frame, end-start)
	if err := dialogue.Read(start, frames, options); err != nil {
		return nil, err
	}
	inQuiet := false
	for i, frame := range frames {
		at := start + int64(i)
		if quietStereo(frame) {
			if !inQuiet {
				runs = append(runs, mix.FrameInterval{Start: at})
				inQuiet = true
			}
			runs[len(runs)-1].End = at + 1
		} else {
			inQuiet = false
		}
	}
	return runs, nil
}

func validateSceneCut(id string, cut int64, dialogue mix.Value, inserted bool, options mix.ReadOptions) error {
	if !inserted && (cut == 0 || cut == dialogue.Frames()) {
		return nil
	}
	left, right := max(0, cut-sceneCutSide), min(dialogue.Frames(), cut+sceneCutSide)
	near, err := quietSceneSpans(dialogue, left, right, options)
	if err != nil {
		return err
	}
	if len(near) == 1 && near[0].Start == left && near[0].End == right {
		return nil
	}
	const search = 100 * mixFramesPerMS
	near, err = quietSceneSpans(dialogue, max(0, cut-search), min(dialogue.Frames(), cut+search), options)
	if err != nil {
		return err
	}
	suggestion, best := int64(-1), int64(search+1)
	for _, span := range near {
		lo, hi := span.Start+sceneCutSide, span.End-sceneCutSide
		firstMS, lastMS := (lo+mixFramesPerMS-1)/mixFramesPerMS, hi/mixFramesPerMS
		if firstMS > lastMS {
			continue
		}
		ms := min(max(cut/mixFramesPerMS, firstMS), lastMS)
		if distance := max(cut-ms*mixFramesPerMS, ms*mixFramesPerMS-cut); distance < best {
			suggestion, best = ms, distance
		}
	}
	reason := "choose a quiet point in both dialogue channels"
	if suggestion >= 0 {
		reason += fmt.Sprintf(" near %d ms", suggestion)
	}
	return invalidMixGap(id, reason)
}

func (record scriptMixRecord) layeredDialogue(openSource func(audioAsset) (ScriptAudio, error), options mix.ReadOptions) (mix.Value, error) {
	if len(record.Dry) == 0 {
		return mix.Value{}, sceneProblem(ErrTakeMissing, ScenePrefix+record.Scene, "select a dialogue recording")
	}
	audio, err := record.Dry.open(openSource)
	if err != nil {
		return mix.Value{}, err
	}
	dry := audio.Value
	parts := make([]mix.JoinPart, 0, 2*len(record.Settings.Gaps)+1)
	start := int64(0)
	inserted := make(map[string]bool, len(record.Settings.Gaps))
	for _, placement := range record.Settings.Placements {
		if placement.HasTiming && placement.Anchor == "gap" {
			inserted[placement.Layer.Gap] = true
		}
	}
	for _, gap := range record.Settings.Gaps {
		if gap.UnresolvedReason != "" {
			continue
		}
		if err := validateSceneCut(gap.ID, gap.CutFrame, dry, inserted[gap.ID], options); err != nil {
			return mix.Value{}, err
		}
		if gap.CutFrame > start {
			value, err := dry.Clip(start, gap.CutFrame)
			if err != nil {
				return mix.Value{}, err
			}
			parts = append(parts, mix.JoinPart{Value: value})
		}
		if length := gap.EndFrame - gap.StartFrame; length > 0 {
			silence, err := mix.Silence(length)
			if err != nil {
				return mix.Value{}, err
			}
			parts = append(parts, mix.JoinPart{Value: silence})
		}
		start = gap.CutFrame
	}
	if start < dry.Frames() {
		value, err := dry.Clip(start, dry.Frames())
		if err != nil {
			return mix.Value{}, err
		}
		parts = append(parts, mix.JoinPart{Value: value})
	}
	if len(parts) > 0 {
		dry, err = mix.Concat(parts)
		if err != nil {
			return mix.Value{}, err
		}
	}
	return sceneMixEnvelopes(dry, record.Settings.Envelopes)
}

func (r *ChangeRun) MixDuckingIntervals(id, placement string, base bool, options mix.ReadOptions) ([]ReviewSpan, error) {
	settings, _, err := r.mixSettings(id, base)
	if err != nil {
		return nil, err
	}
	record, err := r.makeMixRecord(id, settings, base)
	if err != nil {
		return nil, err
	}
	i := mixPlacementIndex(record.Settings.Placements, placement)
	if i < 0 {
		return nil, InvalidPlacement(placement, "choose a placement in this scene")
	}
	p := record.Settings.Placements[i]
	dialogue, err := record.layeredDialogue(r.mixAudioOpener(base), options)
	if err != nil {
		return nil, err
	}
	speech, err := mix.SpeechIntervals(dialogue, options)
	if err != nil {
		return nil, err
	}
	report := make([]ReviewSpan, 0, len(speech))
	for _, interval := range speech {
		if interval.End > p.StartFrame && interval.Start < p.EndFrame {
			report = append(report, ReviewSpan{interval.Start, interval.End})
		}
	}
	return report, nil
}

func (record scriptMixRecord) openLayered(openSource func(audioAsset) (ScriptAudio, error), options mix.ReadOptions, keepStems bool) (ScriptAudio, map[string]mix.Value, error) {
	dialogue, err := record.layeredDialogue(openSource, options)
	if err != nil {
		return ScriptAudio{}, nil, err
	}
	var speech []mix.FrameInterval
	if slices.ContainsFunc(record.Settings.Placements, func(p ScenePlacement) bool { return p.HasTiming && p.Layer.DuckDB != 0 }) {
		speech, err = mix.SpeechIntervals(dialogue, options)
		if err != nil {
			return ScriptAudio{}, nil, err
		}
	}
	positions := make(map[string]ReviewSpan)
	groups := map[string][]mix.PlacedSound{}
	var sounds []mix.PlacedSound
	for _, p := range record.Settings.Placements {
		if !p.HasTiming {
			continue
		}
		item, err := p.layerSound(openSource, dialogue.Frames(), speech)
		if err != nil {
			return ScriptAudio{}, nil, InvalidPlacement(p.ID, err.Error())
		}
		positions[p.ID] = ReviewSpan{p.StartFrame, p.EndFrame}
		if keepStems {
			groups[p.Layer.Stem] = append(groups[p.Layer.Stem], item)
		} else {
			sounds = append(sounds, item)
		}
	}
	result := ScriptAudio{Origin: AudioOrigin{Kind: "edit"}, Playback: record.source(), PlacementPositions: positions}
	if !keepStems {
		result.Value, err = mix.Mix(dialogue, sounds)
		return result, nil, err
	}
	unscored := []string{media.DialogueStem, media.EffectsStem, media.AmbienceStem}
	names := append(slices.Clone(unscored), media.MusicStem)
	stems := make([]mix.StemGroup, 0, len(names))
	for _, stem := range names {
		stems = append(stems, mix.StemGroup{Name: stem, Sounds: groups[stem]})
	}
	set, err := mix.Stems(dialogue, stems, mix.StemOptions{BaseGroup: media.DialogueStem, UnscoredGroups: unscored})
	if err != nil {
		return ScriptAudio{}, nil, err
	}
	result.Value = set.Whole
	set.Groups[media.UnscoredStem] = set.Unscored
	set.Groups[media.MasterStem] = set.Whole
	return result, set.Groups, nil
}

func (p ScenePlacement) layerSound(openSource func(audioAsset) (ScriptAudio, error), dryFrames int64, speech []mix.FrameInterval) (mix.PlacedSound, error) {
	recipe := p.Layer.Input
	top := recipe[len(recipe)-1]
	var reflections []mix.Reflection
	if top.Operation == "reflections" && recipe[top.Inputs[0]].Operation != "reflections" &&
		!slices.ContainsFunc(top.Reflections, func(t RecipeReflection) bool { return t.Delay%mixFramesPerMS != 0 }) {
		// Treat the room returns after the loop, so repeat boundaries and gap length use the direct sound.
		recipe = recipe[:top.Inputs[0]+1]
		for _, tap := range top.Reflections {
			reflections = append(reflections, mix.Reflection{DelayMS: tap.Delay / mixFramesPerMS, GainDB: tap.Gain, Pan: tap.Pan, LowpassHz: tap.Lowpass})
		}
	}
	source, err := recipe.open(openSource)
	if err != nil {
		return mix.PlacedSound{}, err
	}
	item := mix.PlacedSound{Value: source.Value, Start: p.StartFrame, GainDB: p.GainDB, Pan: p.Pan,
		NormalizePeak: p.Layer.NormalizePeak, Reflections: reflections,
		FadeIn: p.Treatment.FadeInMS * mixFramesPerMS, FadeOut: p.Treatment.FadeOutMS * mixFramesPerMS}
	if p.Layer.Until.Kind != "" {
		item.Loop = &mix.Loop{End: p.DirectEndFrame, Overlap: p.Layer.CrossfadeMS * mixFramesPerMS}
	}
	if p.Layer.DuckDB != 0 {
		item.Ducking = &mix.Ducking{GainDB: p.Layer.DuckDB, Speech: speech}
	}
	if p.ReplaceMS > 0 {
		item.SuppressBase = &mix.FrameInterval{Start: p.StartFrame, End: min(dryFrames, p.StartFrame+p.ReplaceMS*mixFramesPerMS)}
	}
	return item, nil
}

// dryShape describes the shifted dialogue clock without inspecting samples.
// The same map is used to align historical listening to the current mix.
func (record scriptMixRecord) dryShape() (*AudioRecipe, error) {
	dry, err := record.Dry.shape()
	if err != nil || len(record.Settings.Gaps) == 0 {
		return dry, err
	}
	result := &AudioRecipe{Operation: "concat", Frames: dry.Frames}
	start := int64(0)
	appendClip := func(end int64) {
		if end > start {
			result.Inputs = append(result.Inputs, &AudioRecipe{Operation: "clip", Frames: end - start,
				Times: map[string]int64{"start_ms": start, "end_ms": end}, Inputs: []*AudioRecipe{dry}})
		}
		start = end
	}
	for _, gap := range record.Settings.Gaps {
		if gap.UnresolvedReason != "" || gap.EndFrame == gap.StartFrame {
			continue
		}
		appendClip(gap.CutFrame)
		length := gap.EndFrame - gap.StartFrame
		result.Inputs = append(result.Inputs, &AudioRecipe{Operation: "silence", Frames: length, Times: map[string]int64{"ms": length}})
		result.Frames += length
	}
	appendClip(dry.Frames)
	return result, nil
}
