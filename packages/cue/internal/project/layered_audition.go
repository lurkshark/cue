package project

import (
	"cmp"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type LayeredAudition struct {
	Windows []LayeredAuditionWindow
}

type LayeredAuditionWindow struct {
	Cue         string           `json:"cue"`
	OutputStart int64            `json:"output_start_frame"`
	OutputEnd   int64            `json:"output_end_frame"`
	TimeMap     media.MixTimeMap `json:"time_map"`
	Audio       media.Audio      `json:"-"`
}

func (m SceneMix) LayeredAudition(cue string) (*LayeredAudition, error) {
	if m.layered == nil {
		return nil, nil
	}
	layers := m.layered.report.Layers
	var ids []string
	if cue != "" {
		if _, ok := layers[cue]; !ok {
			return nil, missingAuditionCue(cue)
		}
		ids = []string{cue}
	} else {
		for _, cue := range m.cues {
			if _, ok := layers[cue.ID]; ok {
				ids = append(ids, cue.ID)
			}
		}
		slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(layers[a].Start, layers[b].Start) })
	}

	result := &LayeredAudition{Windows: make([]LayeredAuditionWindow, 0, len(ids))}
	audio := m.layered.audio
	const limit, context = 3500 * media.StereoRate / 1000, 500 * media.StereoRate / 1000
	for _, id := range ids {
		layer := layers[id]
		start := max(0, layer.Start-context)
		if layer.DirectEnd-layer.Start <= limit {
			start = max(start, layer.DirectEnd-limit)
		}
		end := min(start+limit, layer.End+context, audio.Frames())
		clip, err := audio.Clip(start, end)
		if err != nil {
			return nil, err
		}
		spans := slices.Collect(clip.Contributors())
		for i := range spans {
			spans[i].ResultStart += start
			spans[i].ResultEnd += start
		}
		result.Windows = append(result.Windows, LayeredAuditionWindow{
			Cue: id, OutputStart: start, OutputEnd: end, TimeMap: media.MixTimeMap{Spans: spans}, Audio: clip,
		})
	}
	return result, nil
}

func missingAuditionCue(cue string) error {
	return sceneProblem(ErrInvalidMixJoin, cue, "choose a sound cue in the layered mix")
}
