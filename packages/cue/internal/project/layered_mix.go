package project

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type LayeredMixReport struct {
	Clock             string                      `json:"clock"`
	Gaps              []media.DialogueGapSpan     `json:"gaps"`
	SpeechSpans       []layeredSpeechSpan         `json:"speech_spans"`
	ActiveSpeechSpans []media.SpeechActivitySpan  `json:"active_speech_spans"`
	Layers            map[string]layeredSoundSpan `json:"layers"`
}

type layeredSpeechSpan struct {
	Cue        string `json:"cue"`
	StartFrame int64  `json:"start_frame"`
	EndFrame   int64  `json:"end_frame"`
}

type layeredSoundSpan struct {
	SourceDigest string `json:"source_digest"`
	SourceStart  int64  `json:"source_start_frame"`
	SourceEnd    int64  `json:"source_end_frame"`
	Start        int64  `json:"start_frame"`
	DirectEnd    int64  `json:"direct_end_frame"`
	End          int64  `json:"end_frame"`
}

type layeredMix struct {
	report LayeredMixReport
	audio  media.Audio
	levels media.MixLevels
}

type preparedLayeredSound struct {
	draft     layeredSoundDraft
	placement media.PositionedTreatment
	span      layeredSoundSpan
	offset    int64
}

type insertPosition struct {
	gap    int
	offset int64
}

func (p *Project) prepareLayeredMix(tx *catalogTx, stored storedScene, take Take, selected map[string]string, path string) (layeredMix, error) {
	draft, err := readLayeredDraft(path)
	if err != nil {
		return layeredMix{}, err
	}
	if draft.dialogueDigest != take.Digest {
		return layeredMix{}, sceneProblem(ErrMixDraftSource, take.Ref, "dialogue_sha256 must identify the selected performance")
	}
	if draft.leadMS < 0 || draft.tailMS < 0 {
		return layeredMix{}, sceneProblem(ErrInvalidMixDraft, path, "lead_in_ms and tail_ms must be nonnegative")
	}
	scene, err := stored.document()
	if err != nil {
		return layeredMix{}, err
	}
	check := tx.ctx.Err
	reserve := placementScratch(check)
	dialogue, err := p.readLayeredAudio(take, take.Ref, reserve, check)
	if err != nil {
		return layeredMix{}, err
	}
	speech, err := confirmedMixSpeech(tx, scene, take)
	if err != nil {
		return layeredMix{}, err
	}
	jobs, err := recordingJobs(scene, "layered-scene@1")
	if err != nil {
		return layeredMix{}, err
	}
	soundJobs := make(map[string]bool, len(jobs)-1)
	for _, job := range jobs[1:] {
		soundJobs[job] = true
	}
	ids := slices.Sorted(maps.Keys(draft.layers))
	layers := make(map[string]preparedLayeredSound, len(ids))
	for _, id := range ids {
		if !soundJobs[id] {
			return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, "choose a bare sound cue ID from this scene")
		}
		layer, err := p.prepareLayeredSound(tx, id, draft.layers[id], selected[id], len(ids), reserve)
		if err != nil {
			return layeredMix{}, err
		}
		layers[id] = layer
	}

	gaps, inserts, err := planLayeredGaps(draft.gaps, take, speech, layers)
	if err != nil {
		return layeredMix{}, err
	}
	leadFrames, tailFrames := media.FrameAtMS(draft.leadMS, media.StereoRate), media.FrameAtMS(draft.tailMS, media.StereoRate)
	timeline, err := media.CompileDialogue(dialogue, leadFrames, gaps, reserve)
	if err != nil {
		var problem *media.MixProblem
		if errors.As(err, &problem) {
			if problem.Cut != "" {
				path = problem.Cut
			}
			err = sceneProblem(ErrInvalidMixDraft, path, problem.Reason)
		}
		return layeredMix{}, err
	}
	gapStarts := make(map[string]int64, len(timeline.Gaps))
	for _, gap := range timeline.Gaps {
		gapStarts[gap.Name] = gap.StartFrame
	}
	report := LayeredMixReport{
		Clock: "chapter", Gaps: timeline.Gaps, SpeechSpans: speech, Layers: make(map[string]layeredSoundSpan, len(ids)),
	}
	speechEnds := make(map[string]int64, len(speech))
	for i, span := range speech {
		span.StartFrame = rebaseDialogueFrame(span.StartFrame, leadFrames, timeline.Gaps, true)
		span.EndFrame = rebaseDialogueFrame(span.EndFrame, leadFrames, timeline.Gaps, false)
		speechEnds[span.Cue] = span.EndFrame
		report.SpeechSpans[i] = span
	}
	placements := make([]media.PositionedTreatment, 0, len(ids))
	lastSound := timeline.Frames()
	for _, id := range ids {
		layer := layers[id]
		placement := layer.placement
		insert, isInsert := inserts[id]
		var start int64
		if isInsert {
			start = timeline.Gaps[insert.gap].StartFrame + insert.offset
		} else {
			start, err = layer.draft.start.resolve(timeline.Frames(), gapStarts, speechEnds)
			if err != nil {
				return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, err.Error())
			}
			start += layer.offset
			if start < 0 || start > timeline.Frames() {
				return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, "the layer must start between chapter zero and dry dialogue end")
			}
		}
		if layer.draft.until != nil {
			end, err := layer.draft.until.resolve(timeline.Frames(), gapStarts, speechEnds)
			if err != nil {
				return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, "until: "+err.Error())
			}
			overlap := media.FrameAtMS(layer.draft.crossfadeMS, media.StereoRate)
			if err := placement.SetLoop(end-start, overlap); err != nil {
				return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, err.Error())
			}
		}
		extent, err := placement.Treatment.Extent(placement.Frames())
		if err != nil {
			return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, err.Error())
		}
		if start > media.MaxStereoWAVFrames-extent {
			return layeredMix{}, sceneProblem(ErrInvalidMixDraft, id, "the layer and its reflections exceed the WAV size limit")
		}
		placement.StartFrame = start
		layer.span.Start, layer.span.DirectEnd, layer.span.End = start, start+placement.Frames(), start+extent
		report.Layers[id] = layer.span
		placements = append(placements, placement)
		lastSound = max(lastSound, layer.span.End)
	}
	if tailFrames > media.MaxStereoWAVFrames-lastSound {
		return layeredMix{}, sceneProblem(ErrInvalidMixDraft, path, "tail_ms exceeds the remaining WAV size limit")
	}
	report.ActiveSpeechSpans, err = timeline.ActiveSpeech(reserve, check)
	if err != nil {
		return layeredMix{}, err
	}
	audio, levels, err := timeline.Mix(placements, report.ActiveSpeechSpans, tailFrames, reserve, check)
	return layeredMix{report: report, audio: audio, levels: levels}, err
}

func (p *Project) readLayeredAudio(take Take, subject string, reserve func(int64) error, check func() error) (media.Audio, error) {
	frames := media.StereoFrames(take.Frames, take.SampleRate)
	// Conversion holds both the decoded signal and the working PCM for nonnative input.
	bytes := frames * media.StereoFrameBytes
	if take.SampleRate != media.StereoRate || take.Channels != 2 {
		bytes += take.Frames * media.StereoFrameBytes
	}
	if err := reserve(bytes); err != nil {
		return media.Audio{}, err
	}
	audio, err := p.readTakeAudio(take, check)
	if err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, subject, err.Error())
	}
	return audio, nil
}

func confirmedMixSpeech(tx *catalogTx, scene Scene, take Take) ([]layeredSpeechSpan, error) {
	speech := make([]layeredSpeechSpan, 0)
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		mark, err := tx.takeMark(take, cue.ID)
		if err != nil {
			return nil, err
		}
		if mark != nil && mark.Digest == take.Digest && mark.EndMS > mark.StartMS {
			start, end := sourceInterval(take.ProbeResult, mark.StartMS, mark.EndMS)
			speech = append(speech, layeredSpeechSpan{cue.ID, start, end})
		}
	}
	return speech, nil
}

func (p *Project) prepareLayeredSound(tx *catalogTx, cue string, draft layeredSoundDraft, selected string, count int, reserve func(int64) error) (preparedLayeredSound, error) {
	var layer preparedLayeredSound
	invalid := func(reason string) (preparedLayeredSound, error) {
		return layer, sceneProblem(ErrInvalidMixDraft, cue, reason)
	}
	const maxOffset = media.MaxStereoWAVFrames / (media.StereoRate / 1000)
	if draft.offsetMS < -maxOffset || draft.offsetMS > maxOffset {
		return invalid("offset_ms exceeds the WAV size limit")
	}
	if draft.crossfadeMS < 0 || draft.crossfadeMS > 0 && draft.until == nil {
		return invalid("use a nonnegative crossfade_ms and supply until for a loop crossfade")
	}
	if draft.duckDB > 0 {
		return invalid("duck_db must be zero or negative")
	}
	// Keep enough numeric headroom for filters, pan, all returns, and the final sum.
	maxGain := math.MaxFloat64 / (32768 * 16 * float64(1+media.MaxReflections) * float64(count+1))
	if math.Pow(10, draft.treatment.GainDB/20) > maxGain {
		return invalid("gain_db is too large to measure")
	}
	take, err := tx.take(selected)
	if errors.Is(err, sql.ErrNoRows) {
		return layer, sceneProblem(ErrMixSelection, cue, "import or select a recording for this sound cue")
	}
	if err != nil {
		return layer, err
	}
	if draft.digest != take.Digest {
		return layer, sceneProblem(ErrMixDraftSource, cue, "audio_sha256 must identify the selected recording for this cue")
	}
	audio, err := p.readLayeredAudio(take, cue, reserve, tx.ctx.Err)
	if err != nil {
		return layer, err
	}
	start := media.FrameAtMS(draft.trimStartMS, media.StereoRate)
	trimEnd := media.FrameAtMS(draft.trimEndMS, media.StereoRate)
	if draft.trimStartMS < 0 || draft.trimEndMS < 0 || start >= audio.Frames() || trimEnd >= audio.Frames()-start {
		return invalid("trims must be nonnegative and leave a nonempty direct signal")
	}
	end := audio.Frames() - trimEnd
	clip, err := audio.Clip(start, end)
	if err != nil {
		return invalid(err.Error())
	}
	gain := 1.0
	if draft.normalizePeak != nil {
		gain, err = clip.PeakNormalization(*draft.normalizePeak, tx.ctx.Err)
		if err != nil {
			return invalid(err.Error())
		}
	}
	return preparedLayeredSound{
		draft: draft, offset: draft.offsetMS * (media.StereoRate / 1000),
		placement: media.PositionedTreatment{Audio: clip, Name: cue, Treatment: draft.treatment, InputGain: gain, DuckDB: draft.duckDB},
		span:      layeredSoundSpan{SourceDigest: take.Digest, SourceStart: start, SourceEnd: end},
	}, nil
}

func planLayeredGaps(drafts []layeredGapDraft, take Take, speech []layeredSpeechSpan, layers map[string]preparedLayeredSound) ([]media.DialogueGap, map[string]insertPosition, error) {
	gaps := make([]media.DialogueGap, 0, len(drafts))
	inserts := make(map[string]insertPosition)
	names := make(map[string]bool, len(drafts))
	for i, draft := range drafts {
		if names[draft.name] {
			return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "gap names must be unique")
		}
		names[draft.name] = true
		if *draft.atMS < 0 || *draft.atMS > take.DurationMS || draft.fadeMS < 0 {
			return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "choose an original at_ms within the dialogue and a nonnegative fade_ms")
		}
		_, cut := sourceInterval(take.ProbeResult, *draft.atMS, *draft.atMS)
		for _, span := range speech {
			if span.StartFrame < cut && cut < span.EndFrame {
				return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "the gap cuts through confirmed speech for "+span.Cue)
			}
		}
		gap := media.DialogueGap{Name: draft.name, SourceFrame: cut, FadeFrames: media.FrameAtMS(draft.fadeMS, media.StereoRate)}
		if draft.effects == nil {
			if draft.holdMS != nil || draft.durationMS != nil && *draft.durationMS < 0 {
				return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "fixed gaps take a nonnegative duration_ms and inserts take hold_ms")
			}
			if draft.durationMS != nil {
				gap.Frames = media.FrameAtMS(*draft.durationMS, media.StereoRate)
			}
		} else {
			if len(draft.effects) == 0 || draft.durationMS != nil || draft.holdMS != nil && *draft.holdMS < 0 {
				return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "insert gaps require a nonempty effects list and optional nonnegative hold_ms")
			}
			gap.Insert = true
			for _, cue := range draft.effects {
				layer, ok := layers[cue]
				_, repeated := inserts[cue]
				if !ok || repeated {
					return nil, nil, sceneProblem(ErrInvalidMixDraft, cue, "give each inserted cue a layer and list it only once")
				}
				if layer.draft.until != nil {
					return nil, nil, sceneProblem(ErrInvalidMixDraft, cue, "use until on a standalone layer")
				}
				if layer.offset < 0 || layer.draft.start != (layeredAnchor{}) {
					return nil, nil, sceneProblem(ErrInvalidMixDraft, cue, "inserted layers use a nonnegative offset_ms within the effects list")
				}
				if layer.offset+layer.placement.Frames() > media.MaxStereoWAVFrames-gap.Frames {
					return nil, nil, sceneProblem(ErrInvalidMixDraft, cue, "the effect insert exceeds the WAV size limit")
				}
				inserts[cue] = insertPosition{i, gap.Frames + layer.offset}
				gap.Frames += layer.offset + layer.placement.Frames()
			}
			if draft.holdMS != nil {
				hold := media.FrameAtMS(*draft.holdMS, media.StereoRate)
				if hold > media.MaxStereoWAVFrames-gap.Frames {
					return nil, nil, sceneProblem(ErrInvalidMixDraft, draft.name, "hold_ms exceeds the WAV size limit")
				}
				gap.Frames += hold
			}
		}
		gaps = append(gaps, gap)
	}
	return gaps, inserts, nil
}

// A cut at a range start precedes the range. A cut at its end follows it.
func rebaseDialogueFrame(frame, lead int64, gaps []media.DialogueGapSpan, atStart bool) int64 {
	firstLater := sort.Search(len(gaps), func(i int) bool {
		cut := gaps[i].SourceFrame
		return cut > frame || cut == frame && !atStart
	})
	if firstLater == 0 {
		return frame + lead
	}
	previous := gaps[firstLater-1]
	return frame + previous.EndFrame - previous.SourceFrame
}

func (a layeredAnchor) resolve(finish int64, gaps, speechEnds map[string]int64) (int64, error) {
	var count int
	for _, selector := range []*string{a.anchor, a.gap, a.after} {
		if selector != nil {
			count++
		}
	}
	if count != 1 {
		return 0, errors.New("choose exactly one of anchor, gap, or after")
	}
	switch {
	case a.gap != nil:
		frame, found := gaps[*a.gap]
		if !found {
			return 0, fmt.Errorf("unknown gap %q", *a.gap)
		}
		return frame, nil
	case a.after != nil:
		frame, found := speechEnds[*a.after]
		if !found {
			return 0, fmt.Errorf("confirm dialogue cue %q on the selected take with cue mark", *a.after)
		}
		return frame, nil
	default:
		switch *a.anchor {
		case "start":
			return 0, nil
		case "finish":
			return finish, nil
		default:
			return 0, errors.New("anchor must be start or finish")
		}
	}
}
