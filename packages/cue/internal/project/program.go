package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidProgramPlan = errors.New("invalid program plan")
	ErrProgramEmpty       = errors.New("the program has no active scenes")
	ErrProgramTooLarge    = errors.New("the program exceeds the stereo RIFF size limit")
	ErrProgramMissing     = errors.New("no saved program render")
)

type ProgramPlan struct {
	GapMS       int64
	GapBeforeMS map[string]int64
}

func ReadProgramPlan(path string) (ProgramPlan, error) {
	body, err := readRegularFile(path)
	if err != nil {
		return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
	}
	if !utf8.Valid(body) {
		return ProgramPlan{}, InvalidProgramPlan(path, "use a UTF-8 JSON plan")
	}
	var plan ProgramPlan
	var overrides json.RawMessage
	if err := decodeMixFields(body, map[string]any{"gap_ms": &plan.GapMS, "gap_before_ms": &overrides}); err != nil {
		return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
	}
	if overrides != nil {
		plan.GapBeforeMS = make(map[string]int64)
		err := visitMixFields(overrides, func(id string, raw json.RawMessage) error {
			var gap int64
			_, repeated := plan.GapBeforeMS[id]
			if repeated || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &gap) != nil {
				return fmt.Errorf("supply one whole millisecond gap for scene %q", id)
			}
			plan.GapBeforeMS[id] = gap
			return nil
		})
		if err != nil {
			return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
		}
	}
	return plan, nil
}

func InvalidProgramPlan(subject, detail string) error {
	return sceneProblem(ErrInvalidProgramPlan, subject, detail)
}

type ProgramManifest struct {
	Digest        string           `json:"digest"`
	InputRevision string           `json:"input_revision"`
	Format        string           `json:"format"`
	SampleRate    int              `json:"sample_rate"`
	Channels      int              `json:"channels"`
	Frames        int64            `json:"frames"`
	DurationMS    int64            `json:"duration_ms"`
	Peak          float64          `json:"peak"`
	Chapters      []ProgramChapter `json:"chapters"`
}

type ProgramChapter struct {
	Scene          string  `json:"scene"`
	SceneRevision  string  `json:"scene_revision"`
	DryDigest      string  `json:"dry_digest"`
	RenderedDigest string  `json:"rendered_digest"`
	StartFrame     int64   `json:"start_frame"`
	EndFrame       int64   `json:"end_frame"`
	Peak           float64 `json:"peak"`
}

type programScene struct {
	scene InspectionScene
	id    string
	gap   int64
}

type programAudioOptions struct {
	load       MixAudioLoader
	reserve    func(int64) error
	check      func() error
	measureDry bool
}

func (v *Inspection) programScenes(plan ProgramPlan) ([]programScene, error) {
	if plan.GapMS < 0 {
		return nil, InvalidProgramPlan("program", "gap_ms must be nonnegative")
	}
	for _, id := range slices.Sorted(maps.Keys(plan.GapBeforeMS)) {
		if !catalogID.MatchString(id) {
			return nil, sceneProblem(ErrSceneMissing, id, "use a bare scene ID from this project")
		}
		if _, err := v.Scene(id); err != nil {
			if errors.Is(err, ErrSceneMissing) {
				return nil, sceneProblem(ErrSceneMissing, id, "use a bare scene ID from this project")
			}
			return nil, err
		}
		if plan.GapBeforeMS[id] < 0 {
			return nil, InvalidProgramPlan(id, "the gap override must be nonnegative")
		}
	}
	scenes, err := v.Scenes()
	if err != nil {
		return nil, err
	}
	if len(scenes) == 0 {
		return nil, sceneProblem(ErrProgramEmpty, "program", "add or restore a scene before assembling the program")
	}
	chapters := make([]programScene, 0, len(scenes))
	var gapFrames int64
	for i, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		ms, overridden := plan.GapBeforeMS[id]
		if !overridden && i != 0 {
			ms = plan.GapMS
		}
		gap := media.FrameAtMS(ms, media.StereoRate)
		gapFrames, err = advanceProgram(gapFrames, gap)
		if err != nil {
			return nil, err
		}
		chapters = append(chapters, programScene{scene, id, gap})
	}
	return chapters, nil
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
	view, err := v.approvals()
	if err != nil {
		return 0, err
	}
	var position int64
	for _, chapter := range scenes {
		if err := options.check(); err != nil {
			return 0, err
		}
		start, err := advanceProgram(position, chapter.gap)
		if err != nil {
			return 0, err
		}
		sceneOptions := options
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
		position, err = advanceProgram(start, audio.Frames())
		if err != nil {
			return 0, err
		}
		report := ProgramChapter{Scene: chapter.scene.Ref, SceneRevision: chapter.scene.Revision,
			DryDigest: dryDigest, StartFrame: start, EndFrame: position}
		if err := visit(chapter, report, audio); err != nil {
			return 0, err
		}
	}
	return position, nil
}

// ProgramAudio uses the same scene and gap resolution as the CLI. The hosted
// execution budgets the returned PCM without debiting the audition allowance.
func (v *Inspection) ProgramAudio(plan ProgramPlan, load MixAudioLoader, reserve func(int64) error, check func() error) (media.Audio, error) {
	var parts []media.JoinPart
	options := programAudioOptions{load: load, reserve: reserve, check: check}
	_, err := v.walkProgram(plan, options, func(chapter programScene, _ ProgramChapter, audio media.Audio) error {
		if err := reserve(256); err != nil {
			return err
		}
		parts = append(parts, media.JoinPart{Audio: audio, Gap: chapter.gap})
		return nil
	})
	if err != nil {
		return media.Audio{}, err
	}
	return media.JoinAudio(parts, reserve, check)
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
		if err != nil || !options.measureDry {
			return mix, "", err
		}
		digest, err := v.programLayeredDryDigest(chapter, settings.Layered, take, options)
		return mix, digest, err
	case "integrated-scene@1":
	default:
		return media.Audio{}, "", sceneProblem(ErrMixStrategy, scene.Ref, "choose an integrated or layered scene")
	}

	resolved, err := v.ResolvedPlacements(id, settings.Placements)
	if err != nil {
		return media.Audio{}, "", err
	}
	if err := RequireResolvedPlacements(resolved); err != nil {
		return media.Audio{}, "", err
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
	if !staged {
		if edit != nil {
			dry, err = load(edit.Ref, edit.Probe(), func() (media.Audio, error) {
				return v.ReadPerformanceEdit(take, *edit, check)
			})
		} else {
			dry, err = v.programTakeAudio(take, load, check)
		}
		if err != nil {
			return media.Audio{}, "", err
		}
	}
	var digest string
	if options.measureDry {
		digest, err = dry.WAVDigest(check)
		if err != nil {
			return media.Audio{}, "", err
		}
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
		if staged, ok := v.StagedSoundAudio(sound.Ref); ok {
			return staged, nil
		}
		return load(sound.Ref, sound.Probe(), func() (media.Audio, error) {
			return v.ReadSoundAudio(sound, check)
		})
	}, reserve, check, true)
	return audio, digest, err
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
	dialogue, err := v.programTakeAudio(take, options.load, options.check)
	if err != nil {
		return "", err
	}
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
	for i, span := range settings.Manifest.Gaps {
		gap := draft.gaps[i]
		gaps[i] = media.DialogueGap{Name: span.Name, SourceFrame: span.SourceFrame,
			Frames: span.EndFrame - span.StartFrame, FadeFrames: media.FrameAtMS(gap.fadeMS, media.StereoRate),
			Insert: len(gap.effects) != 0}
	}
	if len(gaps) == 0 && draft.leadMS == 0 {
		return dialogue.WAVDigest(options.check)
	}
	timeline, err := media.CompileDialogue(dialogue, media.FrameAtMS(draft.leadMS, media.StereoRate), gaps, options.reserve)
	if err != nil {
		return "", err
	}
	return timeline.DryWAVDigest(options.reserve, options.check)
}
