package project

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type AuditionRefinement struct {
	Cue                    string
	AtMS, HoldMS, OffsetMS *int64
	GainDB                 *float64
}

func (r AuditionRefinement) Requested() bool {
	return r.AtMS != nil || r.HoldMS != nil || r.OffsetMS != nil || r.GainDB != nil
}

func (r AuditionRefinement) apply(body []byte, draft layeredDraft, subject string) (json.RawMessage, layeredDraft, error) {
	if _, ok := draft.layers[r.Cue]; !ok {
		return nil, draft, missingAuditionCue(r.Cue)
	}
	document, err := editLayeredDraft(body)
	if err != nil {
		return nil, draft, err
	}
	if r.AtMS != nil || r.HoldMS != nil {
		index := slices.IndexFunc(draft.gaps, func(g layeredGapDraft) bool { return slices.Contains(g.effects, r.Cue) })
		if index < 0 {
			return nil, draft, sceneProblem(ErrInvalidMixDraft, r.Cue, "--at-ms and --hold-ms require a cue in an insert gap")
		}
		if r.AtMS != nil {
			document.Gaps[index]["at_ms"] = *r.AtMS
		}
		if r.HoldMS != nil {
			document.Gaps[index]["hold_ms"] = *r.HoldMS
		}
	}
	if r.OffsetMS != nil {
		document.Layers[r.Cue]["offset_ms"] = *r.OffsetMS
	}
	if r.GainDB != nil {
		document.Layers[r.Cue]["gain_db"] = *r.GainDB
	}
	return document.prepare(subject)
}

type LayeredAudition struct {
	Draft   json.RawMessage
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

	result := &LayeredAudition{Draft: m.refinedDraft, Windows: make([]LayeredAuditionWindow, 0, len(ids))}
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
	return sceneProblem(ErrInvalidMixJoin, cue, "choose a sound cue in the layered draft")
}
