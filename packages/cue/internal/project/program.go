package project

import (
	"errors"
	"io"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidProgramPlan = errors.New("invalid program plan")
	ErrProgramEmpty       = errors.New("the program has no active scenes")
	ErrProgramTooLarge    = errors.New("the program exceeds the stereo RIFF size limit")
	ErrProgramMissing     = errors.New("no saved program render")
)

type ProgramManifest struct {
	*MasterMeasurements
	Digest        string             `json:"digest"`
	InputRevision string             `json:"input_revision"`
	Format        string             `json:"format"`
	SampleRate    int                `json:"sample_rate"`
	Channels      int                `json:"channels"`
	Frames        int64              `json:"frames"`
	DurationMS    int64              `json:"duration_ms"`
	Peak          float64            `json:"peak"`
	Chapters      []ProgramChapter   `json:"chapters"`
	Transitions   []ProgramOverlap   `json:"transitions"`
	Placements    []ProgramPlacement `json:"placements"`
}

type ProgramOverlap struct {
	From       string `json:"from"`
	To         string `json:"to"`
	StartFrame int64  `json:"start_frame"`
	EndFrame   int64  `json:"end_frame"`
}

type ProgramChapter struct {
	Scene          string             `json:"scene"`
	SceneRevision  string             `json:"scene_revision"`
	DryDigest      string             `json:"dry_digest"`
	RenderedDigest string             `json:"rendered_digest"`
	StartFrame     int64              `json:"start_frame"`
	EndFrame       int64              `json:"end_frame"`
	Peak           float64            `json:"peak"`
	Placements     []ProgramPlacement `json:"placements,omitempty"`
	inputs         string
}

type programScene struct {
	scene        InspectionScene
	id           string
	gap, overlap int64
}

type programAudioOptions struct {
	cache      *programCache
	load       MixAudioLoader
	reserve    func(int64) error
	check      func() error
	measureDry bool
	priorClock bool
	capture    func(programScene, ProgramChapter, media.Audio) error
	placements func([]Placement) error
	track      func(programMediaInput)
}

func advanceProgram(position, frames int64) (int64, error) {
	if frames > media.MaxStereoWAVFrames-position {
		return 0, sceneProblem(ErrProgramTooLarge, "program", "shorten the gaps or assemble fewer scenes")
	}
	return position + frames, nil
}

// walkProgram resolves active chapter audio against a single committed or
// hosted working view. CLI callers can spool each chapter as it is resolved.
func (v *Inspection) walkProgram(plan ProgramPlan, options programAudioOptions,
	visit func(programScene, ProgramChapter, media.Audio) error) (int64, error) {
	scenes, err := v.programScenes(plan)
	if err != nil {
		return 0, err
	}
	if len(scenes) == 0 {
		return 0, sceneProblem(ErrProgramEmpty, "program", "add or restore a scene before assembling the program")
	}
	view, err := v.approvals()
	if err != nil {
		return 0, err
	}
	var position, available int64
	for _, chapter := range scenes {
		if err := options.check(); err != nil {
			return 0, err
		}
		if chapter.overlap > available {
			if !options.priorClock {
				return 0, InvalidProgramPlan(chapter.id, "the overlap exceeds the available outgoing chapter frames")
			}
			chapter.overlap = 0
		}
		start, err := advanceProgram(position-chapter.overlap, chapter.gap)
		if err != nil {
			return 0, err
		}
		sceneOptions := options
		var placements []ProgramPlacement
		sceneOptions.placements = func(items []Placement) error {
			var err error
			placements, err = manifestPlacements(items, sceneOptions.reserve)
			return err
		}
		var inputs [][2]string
		if options.measureDry {
			sceneOptions.track = func(input programMediaInput) {
				inputs = append(inputs, [2]string{input.ref, input.digest})
				options.trackInput(input)
			}
		}
		if sceneOptions.reserve == nil {
			sceneOptions.reserve = placementScratch(options.check)
		}
		if sceneOptions.load == nil {
			loaded := make(map[string]media.Audio)
			sceneOptions.load = func(ref string, _ media.ProbeResult, read func() (media.Audio, error)) (media.Audio, error) {
				if audio, ok := loaded[ref]; ok {
					return audio, nil
				}
				audio, err := read()
				if err == nil {
					loaded[ref] = audio
				}
				return audio, err
			}
		}
		audio, dryDigest, err := v.programSceneAudio(chapter, view.strategy, start, sceneOptions)
		if err != nil {
			if stopped := options.check(); stopped != nil {
				return 0, stopped
			}
			return 0, err
		}
		if chapter.overlap > audio.Frames() {
			if !options.priorClock {
				return 0, InvalidProgramPlan(chapter.id, "the overlap exceeds the incoming chapter length")
			}
			start, chapter.overlap = position, 0
		}
		if pin, pinned := plan.DryPins[chapter.id]; pinned && !options.priorClock && pin != dryDigest {
			return 0, InvalidProgramPlan(chapter.id, "recheck the current chapter and update its dry_digest pin")
		}
		available = audio.Frames() - chapter.overlap
		position, err = advanceProgram(start, audio.Frames())
		if err != nil {
			return 0, err
		}
		report := ProgramChapter{Scene: chapter.scene.Ref, SceneRevision: chapter.scene.Revision,
			DryDigest: dryDigest, StartFrame: start, EndFrame: position, Placements: placements}
		if options.measureDry {
			report.inputs = fingerprint(view.strategy, inputs)
		}
		if options.capture != nil {
			if err := options.capture(chapter, report, audio); err != nil {
				return 0, err
			}
		}
		if err := visit(chapter, report, audio); err != nil {
			return 0, err
		}
	}
	return position, nil
}

type programTimeline struct {
	chapters    []ProgramChapter
	transitions []ProgramOverlap
	placements  []Placement
	frames      int64
}

func (t *programTimeline) addChapter(chapter ProgramChapter, overlap int64) {
	if overlap > 0 {
		t.transitions = append(t.transitions, ProgramOverlap{
			From: t.chapters[len(t.chapters)-1].Scene, To: chapter.Scene,
			StartFrame: chapter.StartFrame, EndFrame: chapter.StartFrame + overlap,
		})
	}
	t.chapters = append(t.chapters, chapter)
}

func (v *Inspection) resolveProgramPlacements(plan ProgramPlan, timeline *programTimeline, priorClock bool) error {
	starts := make(map[string]int64, len(timeline.chapters))
	for _, chapter := range timeline.chapters {
		starts[strings.TrimPrefix(chapter.Scene, ScenePrefix)] = chapter.StartFrame
	}
	for _, p := range plan.Placements {
		var start int64
		if p.AtMS != nil {
			start = media.FrameAtMS(*p.AtMS, media.StereoRate)
		} else {
			start = starts[*p.Chapter]
			if p.OffsetMS != nil {
				const maxMS = media.MaxStereoWAVFrames / (media.StereoRate / 1000)
				if *p.OffsetMS > maxMS || *p.OffsetMS < -maxMS {
					return InvalidPlacement(p.ID, "resolve the offset within the program WAV clock")
				}
				start += *p.OffsetMS * (media.StereoRate / 1000)
			}
		}
		item, err := p.resolve(v, start)
		if err != nil {
			if priorClock && errors.Is(err, ErrInvalidPlacement) {
				// A changed chapter clock can leave an old placement outside
				// the program. Its invalid position contributes no PCM.
				continue
			}
			return err
		}
		timeline.placements = append(timeline.placements, item)
		timeline.frames = max(timeline.frames, item.EndFrame)
	}
	return nil
}

func (t programTimeline) inputFingerprint(plan ProgramPlan) string {
	inputs := make([]string, 0, len(t.chapters))
	for _, chapter := range t.chapters {
		inputs = append(inputs, chapter.inputs)
	}
	chapters := make([]ProgramChapter, len(t.chapters))
	copy(chapters, t.chapters)
	for i := range chapters {
		chapters[i].Placements = nil
	}
	return fingerprint(plan, inputs, chapters, t.transitions, t.placements)
}

func (v *Inspection) inspectProgramTimeline(plan ProgramPlan, options programAudioOptions, visit func(programScene, ProgramChapter, media.Audio) error) (programTimeline, error) {
	var timeline programTimeline
	frames, err := v.walkProgram(plan, options, func(chapter programScene, report ProgramChapter, audio media.Audio) error {
		if options.measureDry {
			facts, err := audio.Probe(options.check)
			if err != nil {
				return err
			}
			report.RenderedDigest, report.Peak = facts.Digest, facts.Peak
		}
		timeline.addChapter(report, chapter.overlap)
		if visit != nil {
			return visit(chapter, report, audio)
		}
		return nil
	})
	if err != nil {
		return timeline, err
	}
	timeline.frames = frames
	err = v.resolveProgramPlacements(plan, &timeline, options.priorClock)
	return timeline, err
}

// ProgramAudio renders a working timeline without debiting the audition allowance.
func (v *Inspection) ProgramAudio(explicit *ProgramPlan, load MixAudioLoader, reserve func(int64) error, check func() error) (media.Audio, error) {
	plan, err := v.activeProgramPlan(explicit)
	if err != nil {
		return media.Audio{}, err
	}
	audio, timeline, err := v.composeProgram(plan, programAudioOptions{load: load, reserve: reserve, check: check})
	if err != nil {
		return media.Audio{}, err
	}
	placements, err := manifestPlacements(timeline.placements, reserve)
	if err != nil {
		return media.Audio{}, err
	}
	manifest := ProgramManifest{Chapters: timeline.chapters, Placements: placements}
	layout, err := manifest.reelLayout(reserve)
	if err != nil {
		return media.Audio{}, err
	}
	return audio.WithReelLayout(layout), nil
}

func (v *Inspection) composeProgram(plan ProgramPlan, options programAudioOptions) (media.Audio, programTimeline, error) {
	var parts []media.JoinPart
	var timeline programTimeline
	options.measureDry = options.measureDry || len(plan.DryPins) > 0
	frames, err := v.walkProgram(plan, options, func(chapter programScene, report ProgramChapter, audio media.Audio) error {
		if err := options.reserve(256); err != nil {
			return err
		}
		if options.measureDry {
			facts, err := audio.Probe(options.check)
			if err != nil {
				return err
			}
			report.RenderedDigest, report.Peak = facts.Digest, facts.Peak
		}
		timeline.addChapter(report, chapter.overlap)
		parts = append(parts, media.JoinPart{Audio: audio, Gap: chapter.gap, Overlap: chapter.overlap})
		return nil
	})
	if err != nil {
		return media.Audio{}, timeline, err
	}
	timeline.frames = frames
	if err := v.resolveProgramPlacements(plan, &timeline, options.priorClock); err != nil {
		return media.Audio{}, timeline, err
	}
	audio, err := media.JoinAudio(parts, options.reserve, options.check)
	if err != nil {
		return media.Audio{}, timeline, err
	}
	if audio.HasClipping() {
		return media.Audio{}, timeline, programOverload()
	}
	audio, err = v.mixProgramPlacements(audio, timeline.placements, options)
	return audio, timeline, err
}

func (v *Inspection) mixProgramPlacements(base media.Audio, items []Placement, options programAudioOptions) (media.Audio, error) {
	if len(items) == 0 {
		return base, nil
	}
	audio, _, err := renderPlacementAudio("program", base, items, GainEnvelopes{}, func(id string) (media.Audio, error) {
		sound, err := v.Sound(id)
		if err != nil {
			return media.Audio{}, err
		}
		return v.programSoundAudio(sound, options)
	}, options.reserve, options.check)
	if err == nil && audio.HasClipping() {
		err = programOverload()
	}
	return audio, err
}

func programOverload() error {
	return sceneProblem(ErrMixOverload, "program", "reduce transition or program placement levels before rendering")
}

func (v *Inspection) programSceneAudio(chapter programScene, strategy string, start int64, options programAudioOptions) (media.Audio, string, error) {
	scene, id := chapter.scene, chapter.id
	load, reserve, check := options.load, options.reserve, options.check
	if err := checkMixSceneReadiness(scene.SceneSummary, scene.Retired); err != nil {
		return media.Audio{}, "", err
	}
	settings, err := v.placementSettings(id)
	if err != nil {
		return media.Audio{}, "", err
	}
	take, edit, err := v.placementPerformance(scene)
	if err != nil {
		return media.Audio{}, "", err
	}
	if take.Ref == "" {
		return media.Audio{}, "", missingMixSelection(scene.Ref)
	}
	options.trackInput(programMediaInput{take.Ref, take.originalName(), take.Digest})
	if edit != nil {
		options.trackInput(programMediaInput{edit.Ref, editWAVName(edit.Ref), edit.Digest})
	}

	switch strategy {
	case "layered-scene@1":
		if settings.Layered == nil {
			return media.Audio{}, "", sceneProblem(ErrMixStrategy, scene.Ref, "commit the active layered mix with SceneMix.set_layers")
		}
		if settings.Layered.Manifest.LayeredMixReport == nil {
			return media.Audio{}, "", sceneProblem(ErrReviewSource, scene.Ref, "restore the committed layered mix settings")
		}
		if _, err := advanceProgram(start, settings.Layered.Manifest.Frames); err != nil {
			return media.Audio{}, "", err
		}
		mix, _, err := v.LayeredMixAudio(id, load, check)
		if err != nil {
			return mix, "", err
		}
		if options.track != nil {
			if err := v.trackLayeredProgramInputs(id, settings.Layered, options); err != nil {
				return media.Audio{}, "", err
			}
		}
		if !options.measureDry {
			return mix, "", nil
		}
		digest, err := v.programLayeredDryDigest(chapter, settings.Layered, take, options)
		return mix, digest, err
	case "integrated-scene@1":
	default:
		return media.Audio{}, "", sceneProblem(ErrMixStrategy, scene.Ref, "choose an integrated or layered scene")
	}

	if options.track != nil && (len(settings.Placements) != 0 || settings.hasAutomation()) {
		options.trackInput(programMediaInput{ref: scene.Ref, digest: fingerprint(settings)})
	}
	resolved, err := v.ResolvedPlacements(id, settings.Placements)
	if err != nil {
		return media.Audio{}, "", err
	}
	if err := RequireResolvedPlacements(resolved); err != nil {
		return media.Audio{}, "", err
	}
	if options.placements != nil && len(resolved) != 0 {
		if err := options.placements(resolved); err != nil {
			return media.Audio{}, "", err
		}
	}
	dry, staged := v.StagedPerformance(id)
	var frames int64
	switch {
	case staged:
		frames = dry.Frames()
	case edit != nil:
		frames = edit.Frames
	default:
		frames = media.StereoFrames(take.Frames, take.SampleRate)
	}
	for _, placement := range resolved {
		frames = max(frames, placement.EndFrame)
	}
	if _, err := advanceProgram(start, frames); err != nil {
		return media.Audio{}, "", err
	}
	var digest string
	switch {
	case !staged:
		dry, digest, err = v.programIntegratedDry(take, edit, options)
	case options.measureDry:
		digest, err = dry.WAVDigest(check)
	}
	if err != nil {
		return media.Audio{}, "", err
	}
	if len(settings.Placements) == 0 && !settings.hasAutomation() {
		if dry.HasClipping() {
			return media.Audio{}, "", sceneProblem(ErrMixOverload, scene.Ref, "reduce gain in the dry edit")
		}
		return dry, digest, nil
	}
	audio, _, err := RenderPlacements(id, dry, resolved, settings.Envelopes, func(id string) (media.Audio, error) {
		sound, err := v.Sound(id)
		if err != nil {
			return media.Audio{}, err
		}
		return v.programSoundAudio(sound, options)
	}, reserve, check, true)
	return audio, digest, err
}

func (v *Inspection) programIntegratedDry(take Take, edit *PerformanceEdit, options programAudioOptions) (media.Audio, string, error) {
	read := func() (media.Audio, error) {
		if edit == nil {
			return v.programTakeAudio(take, options.load, options.check)
		}
		return options.load(edit.Ref, edit.Probe(), func() (media.Audio, error) {
			return v.ReadPerformanceEdit(take, *edit, options.check)
		})
	}
	if !options.measureDry {
		audio, err := read()
		return audio, "", err
	}

	decodedFrames, frames := take.Frames, media.StereoFrames(take.Frames, take.SampleRate)
	if edit != nil {
		decodedFrames, frames = edit.Frames, edit.Frames
	}
	inputs := []any{"integrated", dryTakeInputs(take), edit}
	audio, digest, hit, err := options.cache.dryAudio(inputs, decodedFrames, frames, options.check, read)
	if !hit {
		return audio, digest, err
	}
	// Check live bytes even on a hit. The cache cannot stand in for a
	// missing or changed original, or for a damaged retained edit.
	if edit == nil {
		err := v.project.verifyOriginalWith(take, func(r io.Reader) (string, error) {
			return media.DigestChecked(r, options.check)
		})
		if err != nil {
			return media.Audio{}, "", sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
		return audio.WithStoredIdentity(take.Ref, "raw", take.ProbeResult), digest, nil
	}
	if err := edit.validateSource(take); err != nil {
		return media.Audio{}, "", err
	}
	if err := v.project.verifyEditOriginal(take, edit.Ref, options.check); err != nil {
		return media.Audio{}, "", err
	}
	if err := v.project.verifyMedia(editWAVName(edit.Ref), edit.Digest); err != nil {
		return media.Audio{}, "", sceneProblem(ErrReviewSource, edit.Ref, "restore the retained edit WAV")
	}
	return edit.describeAudio(audio, EditReviewStage, edit.Digest), digest, nil
}

func dryTakeInputs(take Take) []any {
	return []any{take.Ref, take.Digest, take.Format, take.Frames, take.SampleRate, take.Channels}
}

func (v *Inspection) programTakeAudio(take Take, load MixAudioLoader, check func() error) (media.Audio, error) {
	return load(take.Ref, take.ProbeResult, func() (media.Audio, error) {
		audio, err := v.TakeAudio(take, check)
		if err != nil {
			return media.Audio{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
		return audio, nil
	})
}

func (v *Inspection) programLayeredDryDigest(chapter programScene, settings *layeredMixSettings, take Take, options programAudioOptions) (string, error) {
	draft, err := parseLayeredDraft(settings.Draft, chapter.scene.Ref)
	if err != nil {
		return "", err
	}
	// Recreate just the dry dialogue from the committed chapter clock.
	// Insert lengths are already resolved, including sound trims and holds.
	if len(settings.Manifest.Gaps) != len(draft.gaps) {
		return "", sceneProblem(ErrReviewSource, chapter.scene.Ref, "restore the committed layered mix settings")
	}
	gaps := make([]media.DialogueGap, len(draft.gaps))
	var inserts []any
	for i, span := range settings.Manifest.Gaps {
		gap := draft.gaps[i]
		gaps[i] = media.DialogueGap{Name: span.Name, SourceFrame: span.SourceFrame,
			Frames: span.EndFrame - span.StartFrame, FadeFrames: media.FrameAtMS(gap.fadeMS, media.StereoRate),
			Insert: len(gap.effects) != 0}
		for _, cue := range gap.effects {
			layer := settings.Manifest.Layers[cue]
			inserts = append(inserts, []any{cue, layer.Take, layer.SourceDigest, layer.SourceStart, layer.SourceEnd})
		}
	}
	leadFrames := media.FrameAtMS(draft.leadMS, media.StereoRate)
	// LayeredMixAudio has already verified the live dialogue and layer
	// bindings. Only the draft settings that shape dry dialogue enter this key.
	inputs := []any{"layered", dryTakeInputs(take), leadFrames, gaps, inserts}
	_, digest, _, err := options.cache.dryAudio(inputs, take.Frames, 0, options.check, func() (media.Audio, error) {
		dialogue, err := v.programTakeAudio(take, options.load, options.check)
		if err != nil || len(gaps) == 0 && leadFrames == 0 {
			return dialogue, err
		}
		timeline, err := media.CompileDialogue(dialogue, leadFrames, gaps, options.reserve)
		if err != nil {
			return media.Audio{}, err
		}
		return timeline.DryAudio(options.reserve, options.check)
	})
	return digest, err
}
