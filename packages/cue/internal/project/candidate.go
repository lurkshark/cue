package project

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// Candidate owns the staged state at capture and a single mix for audition.
type Candidate struct {
	work       *WorkingCopy
	label      string
	sceneID    string
	preview    stagedPerformance
	program    *programCandidate
	operations json.RawMessage
	impact     ImpactSummary
}

type performanceInput struct {
	Source     Take   `json:"source"`
	PriorRef   string `json:"prior_edit,omitempty"`
	PriorSHA   string `json:"prior_edit_digest,omitempty"`
	PriorState string `json:"prior_edit_state,omitempty"`
}

type performanceOperation struct {
	Digest string `json:"digest"`
	Frames int64  `json:"frames"`
	EditTiming
	performanceInput
}

type programCandidate struct {
	preview     *programPreview
	cache       ProgramCacheStats
	pins        map[string]string
	clock       string
	planChanged bool
}

func (edit stagedPerformance) input() performanceInput {
	input := performanceInput{Source: edit.take}
	if edit.previous != nil {
		input.PriorRef, input.PriorSHA = edit.previous.Ref, edit.previous.Digest
		input.PriorState = fingerprint(edit.previous)
	}
	return input
}

func (w *WorkingCopy) CaptureCandidate(label string, take Take, prior *PerformanceEdit, before, audio media.Audio, issue string, reserve func(int64) error) (*Candidate, error) {
	frozen := w.snapshot()
	edit, err := frozen.stagePerformanceEdit(take, prior, before, audio, issue, reserve)
	if err != nil {
		return nil, err
	}
	sceneID := strings.TrimPrefix(take.Scene, ScenePrefix)
	if _, changed := frozen.edits.performance[sceneID]; !changed {
		if err := edit.identifyPreview(); err != nil {
			return nil, err
		}
	}
	return frozen.finishCandidate(&Candidate{work: frozen, label: label, sceneID: sceneID, preview: edit}, nil, reserve)
}

type ProgramCandidateLimits struct {
	Reserve, Capture func(int64) error
	Scratch          func() (func(int64) error, func())
	Decode           func(media.ProbeResult) error
	Spool            func(int64) error
	Check            func() error
}

func (w *WorkingCopy) CaptureProgramCandidate(label string, load MixAudioLoader, settings ProgramCacheOptions, limits ProgramCandidateLimits) (*Candidate, error) {
	reserve, capture, check := limits.Reserve, limits.Capture, limits.Check
	frozen := w.snapshot()
	if err := frozen.stageProgramSceneMixes(load, reserve, check); err != nil {
		return nil, err
	}
	plan, err := frozen.activeProgramPlan(nil)
	if err != nil {
		return nil, err
	}
	if err := capture(int64(len(label)) + 256); err != nil {
		return nil, err
	}
	cache := w.project.programCache(settings)
	defer cache.close()
	preview, pins, clock, err := frozen.prepareProgramCandidate(plan, programAudioOptions{
		cache: cache, reserve: reserve, check: check, scratch: limits.Scratch, decode: limits.Decode,
	}, limits.Spool)
	if err != nil {
		return nil, err
	}
	for ref, digest := range pins {
		if err := capture(int64(len(ref) + len(digest) + 16)); err != nil {
			preview.close()
			return nil, err
		}
	}
	c := &Candidate{work: frozen, label: label, program: &programCandidate{preview, cache.stats, pins, clock, frozen.HasProgramChanges()}}
	result, err := frozen.finishCandidate(c, &plan, func(size int64) error {
		if err := reserve(size); err != nil {
			return err
		}
		return capture(size)
	})
	if err != nil {
		preview.close()
	}
	return result, err
}

func (w *WorkingCopy) finishCandidate(c *Candidate, plan *ProgramPlan, reserve func(int64) error) (*Candidate, error) {
	operations, err := w.captureOperations(plan)
	if err != nil {
		return nil, err
	}
	if err := reserve(int64(len(operations))); err != nil {
		return nil, err
	}
	impact, err := w.Impact()
	if err != nil {
		return nil, err
	}
	if c.program != nil {
		impact.AffectedScenes = w.edits.programRepair.affectedScenes(impact.AffectedScenes)
	}
	body, err := json.Marshal(impact)
	if err != nil {
		return nil, err
	}
	if err := reserve(int64(len(body))); err != nil {
		return nil, err
	}
	c.operations, c.impact = operations, impact
	return c, nil
}

func (c *Candidate) Close() {
	if c.program != nil {
		c.program.preview.close()
	}
}

func (c *Candidate) Cache() *ProgramCacheStats {
	if c.program != nil {
		return &c.program.cache
	}
	return nil
}

func (c *Candidate) Clip(start, end int64, reserve func(int64) error, check func() error) (media.Audio, error) {
	frames := c.preview.audio.Frames()
	if c.program != nil {
		frames = c.program.preview.frames
	}
	if start < 0 || end <= start || end > media.DurationMS(frames, media.StereoRate) {
		return media.Audio{}, errors.New("choose a nonempty millisecond range within the audio duration")
	}
	first := media.FrameAtMS(start, media.StereoRate)
	last := min(frames, media.FrameAtMS(end, media.StereoRate))
	if c.program == nil {
		return c.preview.audio.Clip(first, last)
	}
	audio, err := readProgramPCM(c.program.preview.pcm, first, last-first, reserve, check)
	if err != nil {
		return media.Audio{}, err
	}
	return audio.WithProgramWindow(c.program.preview.digest, frames, first), nil
}

func (c *Candidate) Label() string { return c.label }

type proposalOperations struct {
	SceneMixes  map[string]placementSettings    `json:"scene_mixes,omitempty"`
	Program     *ProgramPlan                    `json:"program,omitempty"`
	RepairLinks map[string]string               `json:"repair_links,omitempty"`
	Title       string                          `json:"title,omitempty"`
	Bible       *string                         `json:"bible,omitempty"`
	Strategy    string                          `json:"strategy,omitempty"`
	Scenes      map[string]InspectionScene      `json:"scenes,omitempty"`
	Voices      map[string]Voice                `json:"voices,omitempty"`
	Membership  map[string]SceneEvent           `json:"membership,omitempty"`
	NewScenes   []string                        `json:"new_scenes,omitempty"`
	NewVoices   []string                        `json:"new_voices,omitempty"`
	Performance map[string]performanceOperation `json:"performance,omitempty"`
}

func (w *WorkingCopy) captureOperations(plan *ProgramPlan) (json.RawMessage, error) {
	edits := w.edits
	operations := proposalOperations{
		Program: plan, Bible: edits.bible, Strategy: edits.strategy, Scenes: edits.scenes,
		Voices: edits.voices, Membership: edits.membership, NewScenes: edits.newScenes, NewVoices: edits.newVoices,
		Performance: make(map[string]performanceOperation, len(edits.performance)),
	}
	if plan != nil {
		operations.RepairLinks = edits.repairLinks
		operations.SceneMixes = make(map[string]placementSettings, len(edits.placements))
		for id, mix := range edits.placements {
			operations.SceneMixes[id] = mix.current
		}
	}
	if w.Title != w.base.Title {
		operations.Title = w.Title
	}
	for id, edit := range edits.performance {
		operations.Performance[id] = performanceOperation{
			Digest: edit.audio.Metadata().Digest, Frames: edit.audio.Frames(),
			EditTiming: edit.timing, performanceInput: edit.input(),
		}
	}
	return json.Marshal(operations)
}

func (c *Candidate) performanceAssets() map[string]stagedPerformance {
	assets := maps.Clone(c.work.edits.performance)
	if c.program == nil {
		assets[c.sceneID] = c.preview
	}
	return assets
}

func (c *Candidate) performanceInputs() []performanceInput {
	assets := c.performanceAssets()
	inputs := make([]performanceInput, 0, len(assets))
	for _, id := range slices.Sorted(maps.Keys(assets)) {
		inputs = append(inputs, assets[id].input())
	}
	return inputs
}

func (w *WorkingCopy) stageProgramSceneMixes(load MixAudioLoader, reserve func(int64) error, check func() error) error {
	ids, err := w.PlacementMixScenes()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if layered, err := w.StageLayeredRepair(id, load, reserve, check); err != nil {
			return err
		} else if layered {
			continue
		}
		if err := w.stageProgramPlacementMix(id, load, reserve, check); err != nil {
			return err
		}
	}
	return nil
}

func (w *WorkingCopy) stageProgramPlacementMix(id string, load MixAudioLoader, reserve func(int64) error, check func() error) error {
	settings, err := w.placementSettings(id)
	if err != nil {
		return err
	}
	items, err := w.ResolvedPlacements(id, settings.Placements)
	if err != nil {
		return err
	}
	take, prior, err := w.PlacementPerformance(id)
	if err != nil {
		return err
	}
	dry, staged := w.StagedPerformance(id)
	if !staged && take.Ref != "" {
		if prior == nil {
			dry, err = w.programTakeAudio(take, load, check)
		} else {
			dry, err = load(prior.Ref, prior.Probe(), func() (media.Audio, error) {
				return w.ReadPerformanceEdit(take, *prior, check)
			})
		}
		if err != nil {
			return err
		}
	}
	audio, _, err := RenderPlacements(id, dry, items, settings.Envelopes, func(id string) (media.Audio, error) {
		sound, err := w.Sound(id)
		if err != nil {
			return media.Audio{}, err
		}
		return w.programSoundAudio(sound, programAudioOptions{load: load, check: check})
	}, reserve, check, true)
	if err != nil {
		return err
	}
	return w.StagePlacementMix(id, audio, dry, take, prior, items, settings.Envelopes)
}
