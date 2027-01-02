package project

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type MixSuggestion struct {
	Gaps       []string         `json:"gaps"`
	Placements []string         `json:"placements"`
	Uncertain  []MixUncertainty `json:"uncertain"`
}

type MixUncertainty struct {
	Cue    string `json:"cue"`
	Reason string `json:"reason"`
}

func (r *ChangeRun) SuggestSceneMix(id string, options mix.ReadOptions) (MixSuggestion, error) {
	result := MixSuggestion{Gaps: []string{}, Placements: []string{}, Uncertain: []MixUncertainty{}}
	scene, err := r.Scene(id, false, true)
	if err != nil {
		return result, err
	}
	if scene.Retired {
		return result, sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before suggesting its mix")
	}
	settings, committed, err := r.mixSettings(id, false)
	if err != nil {
		return result, err
	}
	if !settings.empty() || committed.Ref != "" {
		return result, sceneProblem(ErrMixStrategy, scene.Ref, "this scene already has a mix")
	}
	dry, err := r.mixDry(id, false)
	if err != nil {
		return result, err
	}
	if !dry.layered {
		return result, sceneProblem(ErrMixStrategy, scene.Ref, "suggest_mix requires a layered scene")
	}
	if dry.take.Ref == "" {
		return result, sceneProblem(ErrTakeMissing, scene.Ref, "select a dialogue recording before suggesting a mix")
	}
	evidence, err := r.suggestMixEvidence(id, dry, scene.Cues, options)
	if err != nil {
		return result, err
	}
	gapAt := make(map[int64]string)
	for i, cue := range scene.Cues {
		if !isTimingSound(cue) {
			continue
		}
		selected, err := r.takeSelection(id, cue.ID, false)
		if err != nil {
			return result, err
		}
		if selected == "" {
			continue
		}
		placement := ScenePlacement{Placement: Placement{PlacementInfo: PlacementInfo{ID: cue.ID, SoundID: cue.ID, Anchor: "fixed"}},
			TimingPin: dry.pin, Layer: SceneLayer{Track: cue.ID}}
		switch cue.Kind {
		case "sfx":
			cut, reason, err := evidence.effectCut(i, cue.ID)
			if err != nil {
				return result, err
			}
			if reason != "" {
				placement.Anchor, placement.Layer.Uncertain = "unresolved", reason
				result.Uncertain = append(result.Uncertain, MixUncertainty{cue.ID, reason})
				break
			}
			gap := gapAt[cut]
			if gap == "" {
				gap = "gap-" + cue.ID
				if !catalogID.MatchString(gap) {
					gap = fmt.Sprintf("gap-%d", i+1)
				}
				gapAt[cut] = gap
				settings.Gaps = append(settings.Gaps, SceneGap{ID: gap, AtMS: cut})
				result.Gaps = append(result.Gaps, gap)
			}
			placement.Anchor, placement.Layer.Gap = "gap", gap
		case "ambience":
			placement.Layer.Until = MixPosition{Kind: "end"}
		case "music":
			if point, ok := evidence.points[cue.ID]; ok {
				p := point
				placement.Anchor = "marker"
				placement.Source = &PlacementSource{TakeMark: p, Confirmed: true}
			}
		}
		settings.Placements = append(settings.Placements, placement)
		result.Placements = append(result.Placements, cue.ID)
	}
	slices.SortStableFunc(settings.Gaps, func(a, b SceneGap) int { return cmp.Compare(a.AtMS, b.AtMS) })
	r.keepMixSettings(id, settings, committed)
	return result, nil
}

type mixSuggestionEvidence struct {
	cues    []Cue
	dry     dryMixInput
	audio   mix.Value
	options mix.ReadOptions
	spans   []mix.FrameInterval
	sources map[string]mix.FrameInterval
	points  map[string]TakeMark
	mapping []media.AudioSpan
	cuts    map[mix.FrameInterval][]mix.FrameInterval
}

func (r *ChangeRun) suggestMixEvidence(id string, dry dryMixInput, cues []Cue, options mix.ReadOptions) (mixSuggestionEvidence, error) {
	evidence := mixSuggestionEvidence{cues: cues, dry: dry, options: options, sources: make(map[string]mix.FrameInterval),
		points: make(map[string]TakeMark), cuts: make(map[mix.FrameInterval][]mix.FrameInterval)}
	marks, err := r.Marks(dry.take, false)
	if err != nil {
		return evidence, err
	}
	evidence.mapping, err = mixAnchorSpans(dry)
	if err != nil {
		return evidence, err
	}
	for _, mark := range marks {
		if mark.StartMS == mark.EndMS {
			evidence.points[mark.Name] = mark
		}
	}
	for _, span := range mappedGapSpeech(dry, cues, evidence.mapping, marks) {
		interval := mix.FrameInterval{Start: span.StartFrame, End: span.EndFrame}
		evidence.sources[span.Cue] = interval
		evidence.spans = append(evidence.spans, interval)
	}
	transcripts, err := r.TakeTranscripts(dry.take, false)
	if err != nil {
		return evidence, err
	}
	if len(transcripts) > 0 {
		for _, match := range transcripts[len(transcripts)-1].Matches {
			if _, confirmed := evidence.sources[match.Cue]; confirmed || match.TranscriptRange == nil {
				continue
			}
			from, to := sourceInterval(dry.take.ProbeResult, match.StartMS, match.EndMS)
			start, end, reason := mapAnchor(dry.take, evidence.mapping, from, to)
			if reason == "" && start < end {
				evidence.sources[match.Cue] = mix.FrameInterval{Start: start, End: end}
			}
		}
	}
	audio, err := r.SceneEditAudio(options.Context, id, "", false)
	evidence.audio = audio.Value
	return evidence, err
}

func (e mixSuggestionEvidence) effectCut(index int, cue string) (int64, string, error) {
	if mark, ok := e.points[cue]; ok {
		start, _ := sourceInterval(e.dry.take.ProbeResult, mark.StartMS, mark.EndMS)
		at, _, reason := mapAnchor(e.dry.take, e.mapping, start, start+1)
		atMS := (at + mixFramesPerMS - 1) / mixFramesPerMS
		cut := atMS * mixFramesPerMS
		if reason == "" && cut < e.audio.Frames() && e.outsideSpeech(cut) {
			quiet, err := quietSceneSpans(e.audio, max(0, cut-sceneCutSide), min(e.audio.Frames(), cut+sceneCutSide), e.options)
			if len(quiet) == 1 && quiet[0].End-quiet[0].Start == min(e.audio.Frames(), cut+sceneCutSide)-max(0, cut-sceneCutSide) {
				return atMS, "", err
			}
			if err != nil {
				return 0, "", err
			}
		}
		return 0, "The marked point is not a quiet cut outside confirmed speech.", nil
	}
	rangeToSearch := mix.FrameInterval{Start: -1, End: -1}
	for i := index - 1; i >= 0; i-- {
		if c := e.cues[i]; c.Kind == "dialogue" {
			if left, ok := e.sources[c.ID]; ok {
				rangeToSearch.Start = left.End
			}
			break
		}
	}
	for _, c := range e.cues[index+1:] {
		if c.Kind == "dialogue" {
			if right, ok := e.sources[c.ID]; ok {
				rangeToSearch.End = right.Start
			}
			break
		}
	}
	if rangeToSearch.Start < 0 || rangeToSearch.End <= rangeToSearch.Start {
		return 0, "The neighboring dialogue lines need timing evidence.", nil
	}
	rangeToSearch.End = min(rangeToSearch.End, rangeToSearch.Start+750*mixFramesPerMS)
	quiet, ok := e.cuts[rangeToSearch]
	if !ok {
		ranges, err := quietSceneSpans(e.audio, rangeToSearch.Start, rangeToSearch.End, e.options)
		if err != nil {
			return 0, "", err
		}
		for _, span := range ranges {
			first := (span.Start + sceneCutSide + mixFramesPerMS - 1) / mixFramesPerMS
			last := (span.End - sceneCutSide) / mixFramesPerMS
			if first <= last {
				quiet = append(quiet, mix.FrameInterval{Start: first, End: last})
			}
		}
		e.cuts[rangeToSearch] = quiet
	}
	if len(quiet) == 1 {
		cut := (quiet[0].Start + quiet[0].End) / 2
		if e.outsideSpeech(cut * mixFramesPerMS) {
			return cut, "", nil
		}
	}
	return 0, "There is no unique quiet interval within 750 ms of the preceding line.", nil
}

func (e mixSuggestionEvidence) outsideSpeech(frame int64) bool {
	return !slices.ContainsFunc(e.spans, func(line mix.FrameInterval) bool { return line.Start < frame && frame < line.End })
}
