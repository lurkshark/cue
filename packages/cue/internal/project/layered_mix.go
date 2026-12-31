package project

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type LayeredMixReport struct {
	Clock             string                      `json:"clock"`
	Gaps              []media.DialogueGapSpan     `json:"gaps"`
	SpeechSpans       []layeredSpeechSpan         `json:"speech_spans"`
	ActiveSpeechSpans []media.SpeechActivitySpan  `json:"active_speech_spans"`
	Layers            map[string]layeredSoundSpan `json:"layers"`
	Peaks             map[string]float64          `json:"peaks,omitempty"`
}

type layeredSpeechSpan struct {
	Cue        string `json:"cue"`
	StartFrame int64  `json:"start_frame"`
	EndFrame   int64  `json:"end_frame"`
}

type layeredSoundSpan struct {
	Stem         string  `json:"stem"`
	Take         string  `json:"take"`
	GainDB       float64 `json:"gain_db"`
	SourceDigest string  `json:"source_digest"`
	SourceStart  int64   `json:"source_start_frame"`
	SourceEnd    int64   `json:"source_end_frame"`
	Start        int64   `json:"start_frame"`
	DirectEnd    int64   `json:"direct_end_frame"`
	End          int64   `json:"end_frame"`
}

type layeredMix struct {
	report LayeredMixReport
	audio  media.Audio
	levels media.MixLevels
	frames int64
	spans  []media.AudioSpan
}

func (m layeredMix) mixReport(source MixSource) MixReport {
	frames, spans := m.frames, m.spans
	if m.audio.Frames() != 0 {
		frames, spans = m.audio.Frames(), slices.Collect(m.audio.Contributors())
	}
	return MixReport{
		MixSource: source, LayeredMixReport: &m.report,
		SampleRate: media.StereoRate, Channels: 2, Frames: frames,
		MixLevels: m.levels, TimeMap: media.MixTimeMap{Spans: spans},
	}
}

func (p *Project) prepareLayeredScene(tx *catalogTx, stored storedScene, id string, selected map[string]string, stems bool) (SceneMix, error) {
	scene, err := stored.document()
	if err != nil {
		return SceneMix{}, err
	}
	identity, take, _, err := p.mixSelection(tx, id, selected[performanceJob], false, false)
	if err != nil {
		return SceneMix{}, err
	}
	mix := SceneMix{Identity: identity, MixSource: mixSource(take, stored.revision), cues: scene.Cues}
	settings, err := tx.scenePlacementSettings(id, "")
	if err != nil {
		return SceneMix{}, err
	}
	if settings.Layered == nil {
		return SceneMix{}, sceneProblem(ErrMixStrategy, scene.Ref, "set the layered mix before rendering")
	}
	report := settings.Layered.Manifest
	check := tx.ctx.Err
	if err := p.verifyLayeredInputs(tx, scene, selected, report, check); err != nil {
		return SceneMix{}, err
	}
	if stems {
		options := p.defaultLayeredRender(tx, true)
		plan, err := resolveLayeredMix(tx, scene, take, selected, settings.Layered.Settings, options)
		if err != nil {
			return SceneMix{}, err
		}
		mix.writeStems = func(writers map[string]io.Writer) (MixReport, error) {
			layered, err := plan.render(scene.Ref, options, writers)
			return layered.mixReport(mix.MixSource), err
		}
		return mix, nil
	}
	saved, err := tx.placementMix("scene_id", id)
	if err != nil {
		return SceneMix{}, err
	}
	if saved == nil {
		return SceneMix{}, sceneProblem(ErrReviewSource, scene.Ref, "restore the committed layered mix")
	}
	if err := placementScratch(check)(saved.frames * media.StereoFrameBytes); err != nil {
		return SceneMix{}, err
	}
	audio, err := p.readLayeredMix(saved, check)
	if err != nil {
		return SceneMix{}, err
	}
	mix.layered = &layeredMix{report: *report.LayeredMixReport, audio: audio, levels: report.MixLevels}
	mix.mixRef = saved.ref
	return mix, nil
}

type LayeredSettings struct {
	DialogueDigest string
	LeadMS         int64
	TailMS         int64
	Gaps           []LayeredGap
	Layers         map[string]LayeredSound
}

type LayeredGap struct {
	Name       string
	AtMS       *int64
	DurationMS *int64
	HoldMS     *int64
	FadeMS     int64
	Effects    []string
}

type LayeredSound struct {
	Digest        string
	Start         LayeredAnchor
	Until         *LayeredAnchor
	OffsetMS      int64
	TrimStartMS   int64
	TrimEndMS     int64
	CrossfadeMS   int64
	DuckDB        float64
	NormalizePeak *float64
	Treatment     media.Treatment
}

type LayeredAnchor struct {
	Anchor *string
	Gap    *string
	After  *string
}

type preparedLayeredSound struct {
	settings  LayeredSound
	placement media.PositionedTreatment
	span      layeredSoundSpan
	offset    int64
}

type insertPosition struct {
	gap    int
	offset int64
}

type layeredAudioLoader func(Take, string) (media.Audio, error)

type layeredRenderOptions struct {
	stems   bool
	reserve func(int64) error
	check   func() error
	load    layeredAudioLoader
}

func (p *Project) defaultLayeredRender(tx *catalogTx, stems bool) layeredRenderOptions {
	check := tx.ctx.Err
	reserve := placementScratch(check)
	return layeredRenderOptions{stems: stems, reserve: reserve, check: check, load: func(take Take, subject string) (media.Audio, error) {
		return p.readLayeredAudio(take, subject, reserve, check)
	}}
}

func compileLayeredMix(tx *catalogTx, scene Scene, take Take, selected map[string]string, settings LayeredSettings, options layeredRenderOptions) (layeredMix, error) {
	plan, err := resolveLayeredMix(tx, scene, take, selected, settings, options)
	if err != nil {
		return layeredMix{}, err
	}
	return plan.render(scene.Ref, options, nil)
}

func (plan layeredMixPlan) render(sceneRef string, options layeredRenderOptions, writers map[string]io.Writer) (layeredMix, error) {
	report, timeline := plan.report, plan.timeline
	reserve, check := options.reserve, options.check
	active, err := timeline.ActiveSpeech(reserve, check)
	if err != nil {
		return layeredMix{}, err
	}
	report.ActiveSpeechSpans = active
	if options.stems {
		frames := plan.lastSound + plan.tailFrames
		audio, spans, peaks, err := timeline.MixStems(plan.groups, active, frames, writers, reserve, check)
		if errors.Is(err, media.ErrStemOverload) {
			return layeredMix{}, sceneProblem(ErrMixOverload, sceneRef, err.Error())
		}
		if err != nil {
			return layeredMix{}, err
		}
		report.Peaks = peaks
		return layeredMix{report: report, audio: audio, frames: frames, spans: spans, levels: media.MixLevels{Peak: peaks[media.MasterStem]}}, nil
	}
	audio, levels, err := timeline.Mix(plan.placements, report.ActiveSpeechSpans, plan.tailFrames, reserve, check)
	return layeredMix{report: report, audio: audio, levels: levels}, err
}

type layeredMixPlan struct {
	timeline              media.DialogueTimeline
	report                LayeredMixReport
	placements            []media.PositionedTreatment
	groups                map[string][]media.PositionedTreatment
	lastSound, tailFrames int64
}

func resolveLayeredMix(tx *catalogTx, scene Scene, take Take, selected map[string]string, settings LayeredSettings, options layeredRenderOptions) (layeredMixPlan, error) {
	if settings.DialogueDigest != take.Digest {
		return layeredMixPlan{}, sceneProblem(ErrMixSource, take.Ref, "dialogue_sha256 must identify the selected performance")
	}
	if settings.LeadMS < 0 || settings.TailMS < 0 {
		return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, scene.Ref, "lead_in_ms and tail_ms must be nonnegative")
	}
	reserve := options.reserve
	dialogue, err := options.load(take, take.Ref)
	if err != nil {
		return layeredMixPlan{}, err
	}
	speech, err := confirmedMixSpeech(tx, scene, take)
	if err != nil {
		return layeredMixPlan{}, err
	}
	soundJobs := layeredSoundStems(scene)
	ids := slices.Sorted(maps.Keys(settings.Layers))
	layers := make(map[string]preparedLayeredSound, len(ids))
	for _, id := range ids {
		stem, ok := soundJobs[id]
		if !ok {
			return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, "choose a bare sound cue ID from this scene")
		}
		layer, err := prepareLayeredSound(tx, id, settings.Layers[id], selected[id], len(ids), options.load)
		if err != nil {
			return layeredMixPlan{}, err
		}
		layer.span.Stem = stem
		layers[id] = layer
	}

	gaps, inserts, err := planLayeredGaps(settings.Gaps, take, speech, layers)
	if err != nil {
		return layeredMixPlan{}, err
	}
	leadFrames, tailFrames := media.FrameAtMS(settings.LeadMS, media.StereoRate), media.FrameAtMS(settings.TailMS, media.StereoRate)
	timeline, err := media.CompileDialogue(dialogue, leadFrames, gaps, reserve)
	if err != nil {
		var problem *media.MixProblem
		if errors.As(err, &problem) {
			subject := problem.Cut
			if subject == "" {
				subject = scene.Ref
			}
			err = sceneProblem(ErrInvalidLayeredMix, subject, problem.Reason)
		}
		return layeredMixPlan{}, err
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
	groups := make(map[string][]media.PositionedTreatment)
	lastSound := timeline.Frames()
	for _, id := range ids {
		layer := layers[id]
		placement := layer.placement
		insert, isInsert := inserts[id]
		var start int64
		if isInsert {
			start = timeline.Gaps[insert.gap].StartFrame + insert.offset
		} else {
			start, err = layer.settings.Start.resolve(timeline.Frames(), gapStarts, speechEnds)
			if err != nil {
				return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, err.Error())
			}
			start += layer.offset
			if start < 0 || start > timeline.Frames() {
				return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, "the layer must start between chapter zero and dry dialogue end")
			}
		}
		if layer.settings.Until != nil {
			end, err := layer.settings.Until.resolve(timeline.Frames(), gapStarts, speechEnds)
			if err != nil {
				return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, "until: "+err.Error())
			}
			overlap := media.FrameAtMS(layer.settings.CrossfadeMS, media.StereoRate)
			if err := placement.SetLoop(end-start, overlap); err != nil {
				return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, err.Error())
			}
		}
		extent, err := placement.Treatment.Extent(placement.Frames())
		if err != nil {
			return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, err.Error())
		}
		if start > media.MaxStereoWAVFrames-extent {
			return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, id, "the layer and its reflections exceed the WAV size limit")
		}
		placement.StartFrame = start
		layer.span.Start, layer.span.DirectEnd, layer.span.End = start, start+placement.Frames(), start+extent
		report.Layers[id] = layer.span
		if options.stems {
			group := soundJobs[id]
			groups[group] = append(groups[group], placement)
		} else {
			placements = append(placements, placement)
		}
		lastSound = max(lastSound, layer.span.End)
	}
	if tailFrames > media.MaxStereoWAVFrames-lastSound {
		return layeredMixPlan{}, sceneProblem(ErrInvalidLayeredMix, scene.Ref, "tail_ms exceeds the remaining WAV size limit")
	}
	return layeredMixPlan{timeline, report, placements, groups, lastSound, tailFrames}, nil
}

func layeredSoundStems(scene Scene) map[string]string {
	kinds := make(map[string]string)
	for _, cue := range scene.Cues {
		switch cue.Kind {
		case "sfx":
			kinds[cue.ID] = media.EffectsStem
		case "ambience":
			kinds[cue.ID] = media.AmbienceStem
		case "music":
			kinds[cue.ID] = media.MusicStem
		}
	}
	return kinds
}

func (p *Project) readLayeredAudio(take Take, subject string, reserve func(int64) error, check func() error) (media.Audio, error) {
	return media.ReadReservedAudio(take.ProbeResult, reserve, func() (media.Audio, error) {
		audio, err := p.readTakeAudio(take, check)
		if err != nil {
			return media.Audio{}, sceneProblem(ErrReviewSource, subject, err.Error())
		}
		return audio, nil
	})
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

func prepareLayeredSound(tx *catalogTx, cue string, settings LayeredSound, selected string, count int, load layeredAudioLoader) (preparedLayeredSound, error) {
	var layer preparedLayeredSound
	invalid := func(reason string) (preparedLayeredSound, error) {
		return layer, sceneProblem(ErrInvalidLayeredMix, cue, reason)
	}
	const maxOffset = media.MaxStereoWAVFrames / (media.StereoRate / 1000)
	if settings.OffsetMS < -maxOffset || settings.OffsetMS > maxOffset {
		return invalid("offset_ms exceeds the WAV size limit")
	}
	if settings.CrossfadeMS < 0 || settings.CrossfadeMS > 0 && settings.Until == nil {
		return invalid("use a nonnegative crossfade_ms and supply until for a loop crossfade")
	}
	if settings.DuckDB > 0 {
		return invalid("duck_db must be zero or negative")
	}
	// Keep enough numeric headroom for filters, pan, all returns, and the final sum.
	maxGain := math.MaxFloat64 / (32768 * 16 * float64(1+media.MaxReflections) * float64(count+1))
	if math.Pow(10, settings.Treatment.GainDB/20) > maxGain {
		return invalid("gain_db is too large to measure")
	}
	take, err := tx.take(selected)
	if errors.Is(err, sql.ErrNoRows) {
		return layer, sceneProblem(ErrMixSelection, cue, "import or select a recording for this sound cue")
	}
	if err != nil {
		return layer, err
	}
	if settings.Digest != take.Digest {
		return layer, sceneProblem(ErrMixSource, cue, "audio_sha256 must identify the selected recording for this cue")
	}
	audio, err := load(take, cue)
	if err != nil {
		return layer, err
	}
	start := media.FrameAtMS(settings.TrimStartMS, media.StereoRate)
	trimEnd := media.FrameAtMS(settings.TrimEndMS, media.StereoRate)
	if settings.TrimStartMS < 0 || settings.TrimEndMS < 0 || start >= audio.Frames() || trimEnd >= audio.Frames()-start {
		return invalid("trims must be nonnegative and leave a nonempty direct signal")
	}
	end := audio.Frames() - trimEnd
	clip, err := audio.Clip(start, end)
	if err != nil {
		return invalid(err.Error())
	}
	gain := 1.0
	if settings.NormalizePeak != nil {
		gain, err = clip.PeakNormalization(*settings.NormalizePeak, tx.ctx.Err)
		if err != nil {
			return invalid(err.Error())
		}
	}
	return preparedLayeredSound{
		settings: settings, offset: settings.OffsetMS * (media.StereoRate / 1000),
		placement: media.PositionedTreatment{Audio: clip, Name: cue, Treatment: settings.Treatment, InputGain: gain, DuckDB: settings.DuckDB},
		span:      layeredSoundSpan{Take: take.Ref, GainDB: settings.Treatment.GainDB, SourceDigest: take.Digest, SourceStart: start, SourceEnd: end},
	}, nil
}

func planLayeredGaps(gapSettings []LayeredGap, take Take, speech []layeredSpeechSpan, layers map[string]preparedLayeredSound) ([]media.DialogueGap, map[string]insertPosition, error) {
	gaps := make([]media.DialogueGap, 0, len(gapSettings))
	inserts := make(map[string]insertPosition)
	names := make(map[string]bool, len(gapSettings))
	for i, settings := range gapSettings {
		if strings.TrimSpace(settings.Name) == "" || settings.AtMS == nil {
			return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "supply a nonblank gap name and a source time")
		}
		if names[settings.Name] {
			return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "gap names must be unique")
		}
		names[settings.Name] = true
		if *settings.AtMS < 0 || *settings.AtMS > take.DurationMS || settings.FadeMS < 0 {
			return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "choose an original at_ms within the dialogue and a nonnegative fade_ms")
		}
		_, cut := sourceInterval(take.ProbeResult, *settings.AtMS, *settings.AtMS)
		for _, span := range speech {
			if span.StartFrame < cut && cut < span.EndFrame {
				return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "the gap cuts through confirmed speech for "+span.Cue)
			}
		}
		gap := media.DialogueGap{Name: settings.Name, SourceFrame: cut, FadeFrames: media.FrameAtMS(settings.FadeMS, media.StereoRate)}
		if settings.Effects == nil {
			if settings.HoldMS != nil || settings.DurationMS != nil && *settings.DurationMS < 0 {
				return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "fixed gaps take a nonnegative duration_ms and inserts take hold_ms")
			}
			if settings.DurationMS != nil {
				gap.Frames = media.FrameAtMS(*settings.DurationMS, media.StereoRate)
			}
		} else {
			if len(settings.Effects) == 0 || settings.DurationMS != nil || settings.HoldMS != nil && *settings.HoldMS < 0 {
				return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "insert gaps require a nonempty effects list and optional nonnegative hold_ms")
			}
			gap.Insert = true
			for _, cue := range settings.Effects {
				layer, ok := layers[cue]
				_, repeated := inserts[cue]
				if !ok || repeated {
					return nil, nil, sceneProblem(ErrInvalidLayeredMix, cue, "give each inserted cue a layer and list it only once")
				}
				if layer.settings.Until != nil {
					return nil, nil, sceneProblem(ErrInvalidLayeredMix, cue, "use until on a standalone layer")
				}
				if layer.offset < 0 || layer.settings.Start != (LayeredAnchor{}) {
					return nil, nil, sceneProblem(ErrInvalidLayeredMix, cue, "inserted layers use a nonnegative offset_ms within the effects list")
				}
				if layer.offset+layer.placement.Frames() > media.MaxStereoWAVFrames-gap.Frames {
					return nil, nil, sceneProblem(ErrInvalidLayeredMix, cue, "the effect insert exceeds the WAV size limit")
				}
				inserts[cue] = insertPosition{i, gap.Frames + layer.offset}
				gap.Frames += layer.offset + layer.placement.Frames()
			}
			if settings.HoldMS != nil {
				hold := media.FrameAtMS(*settings.HoldMS, media.StereoRate)
				if hold > media.MaxStereoWAVFrames-gap.Frames {
					return nil, nil, sceneProblem(ErrInvalidLayeredMix, settings.Name, "hold_ms exceeds the WAV size limit")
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

func (a LayeredAnchor) resolve(finish int64, gaps, speechEnds map[string]int64) (int64, error) {
	var count int
	for _, selector := range []*string{a.Anchor, a.Gap, a.After} {
		if selector != nil {
			count++
		}
	}
	if count != 1 {
		return 0, errors.New("choose exactly one of anchor, gap, or after")
	}
	switch {
	case a.Gap != nil:
		frame, found := gaps[*a.Gap]
		if !found {
			return 0, fmt.Errorf("unknown gap %q", *a.Gap)
		}
		return frame, nil
	case a.After != nil:
		frame, found := speechEnds[*a.After]
		if !found {
			return 0, fmt.Errorf("confirm dialogue cue %q on the selected take", *a.After)
		}
		return frame, nil
	default:
		switch *a.Anchor {
		case "start":
			return 0, nil
		case "finish":
			return finish, nil
		default:
			return 0, errors.New("anchor must be start or finish")
		}
	}
}
