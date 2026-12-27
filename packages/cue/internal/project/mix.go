package project

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidMixDraft = errors.New("invalid mix draft")
	ErrInvalidMixJoin  = errors.New("invalid mix join")
	ErrMixDraftSource  = errors.New("draft digest differs from the selected performance")
	ErrMixOverload     = errors.New("the mix exceeds full scale")
	ErrMixSelection    = errors.New("the scene has no selected performance")
	ErrMixStrategy     = errors.New("scene finishing settings do not match the scene strategy")
)

type MixSource struct {
	Scene            string `json:"scene"`
	SceneRevision    string `json:"scene_revision"`
	Take             string `json:"take"`
	SourceDigest     string `json:"source_digest"`
	SourceSampleRate int64  `json:"source_sample_rate"`
	SourceFrames     int64  `json:"source_frames"`
	SourceDurationMS int64  `json:"source_duration_ms"`
}

type MixReport struct {
	MixSource
	*LayeredMixReport
	Edit         string `json:"edit,omitempty"`
	MasterSHA256 string `json:"master_sha256,omitempty"`
	MixRef       string `json:"mix_ref,omitempty"`
	Guidance     string `json:"guidance,omitempty"`
	SampleRate   int    `json:"sample_rate"`
	Channels     int    `json:"channels"`
	Frames       int64  `json:"frames"`
	media.MixLevels
	TimeMap  media.MixTimeMap   `json:"time_map"`
	Warnings []media.CutWarning `json:"warnings,omitempty"`
}

type SceneMix struct {
	Identity
	MixSource
	mix          media.Mix
	edit         *PerformanceEdit
	layered      *layeredMix
	mixRef       string
	cues         []Cue
	refinedDraft json.RawMessage
	writeStems   func(map[string]io.Writer) (MixReport, error)
}

// CheckSceneMix meters the active finishing settings without writing media.
func (p *Project) CheckSceneMix(ref, draftPath string) (Identity, MixReport, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, MixReport{}, err
	}
	defer view.Close()

	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return Identity{}, MixReport{}, invalidSceneID(ref)
	}
	if draftPath == "" {
		settings, err := view.placementSettings(id)
		if err != nil {
			return Identity{}, MixReport{}, err
		}
		if settings.hasAutomation() {
			report, err := view.checkPlacementMix(id, settings)
			return view.Identity, report, err
		}
	}

	mix, err := p.prepareSceneMix(view.tx, ref, draftPath, false, false, AuditionRefinement{})
	if err != nil {
		return Identity{}, MixReport{}, err
	}
	report, err := mix.Render(nil)
	if err == nil && draftPath == "" && mix.layered == nil {
		report.MasterSHA256, err = mix.mix.SourceWAVDigest(view.tx.ctx.Err)
	}
	return view.Identity, report, err
}

func (v *Inspection) checkPlacementMix(id string, settings placementSettings) (MixReport, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return MixReport{}, err
	}
	take, edit, err := v.PlacementPerformance(id)
	if err != nil {
		return MixReport{}, err
	}
	if take.Ref == "" {
		return MixReport{}, missingMixSelection(scene.Ref)
	}
	check := v.tx.ctx.Err
	reserve := placementScratch(check)
	info := take.ProbeResult
	if edit != nil {
		info = edit.Probe()
	}
	dry, err := media.ReadReservedAudio(info, reserve, func() (media.Audio, error) {
		return v.project.readMixPerformance(take, edit, check)
	})
	if err != nil {
		return MixReport{}, err
	}
	resolved, err := v.ResolvedPlacements(id, settings.Placements)
	if err != nil {
		return MixReport{}, err
	}
	load := v.placementSoundLoader(reserve, check)
	audio, levels, err := RenderPlacements(id, dry, resolved, settings.Envelopes, load, reserve, check, false)
	if err != nil {
		return MixReport{}, err
	}
	dryDigest, err := dry.WAVDigest(check)
	if err != nil {
		return MixReport{}, err
	}
	report := MixReport{
		MixSource: mixSource(take, scene.Revision), SampleRate: media.StereoRate, Channels: 2,
		Frames: audio.Frames(), MixLevels: levels, MasterSHA256: dryDigest,
		TimeMap: media.MixTimeMap{Spans: slices.Collect(audio.Contributors())},
	}
	if edit != nil {
		report.Edit, report.Warnings = edit.Ref, edit.Warnings
	}
	if hasReplacement(resolved) {
		report.Guidance = "Replacement suppresses the original sound, including any dialogue under the patch. Audition the span with surrounding speech."
	}
	saved, err := v.tx.placementMix("scene_id", id)
	if err == nil && saved != nil && saved.digest == audio.Metadata().Digest {
		report.MixRef = saved.ref
	}
	return report, err
}

func (p *Project) PrepareSceneMix(ref, draftPath string, stems bool, refinement AuditionRefinement) (SceneMix, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return SceneMix{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	return p.prepareSceneMix(tx, ref, draftPath, draftPath == "", stems, refinement)
}

func (p *Project) prepareSceneMix(tx *catalogTx, ref, draftPath string, final, stems bool, refinement AuditionRefinement) (SceneMix, error) {
	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return SceneMix{}, invalidSceneID(ref)
	}
	scene, err := tx.scene(id)
	if err != nil {
		return SceneMix{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return SceneMix{}, err
	}
	if err := checkMixSceneReadiness(scene.SceneSummary, scene.retired); err != nil {
		return SceneMix{}, err
	}
	if stems && strategy.Layout != layeredLayout {
		return SceneMix{}, sceneProblem(ErrMixStrategy, scene.Ref, "use --stems with a layered scene and draft")
	}
	if strategy.Layout == layeredLayout {
		return p.prepareLayeredScene(tx, scene, id, selections[id], draftPath, stems, refinement)
	}
	if strategy.Layout != integratedLayout {
		return SceneMix{}, sceneProblem(ErrMixStrategy, scene.Ref, "choose an integrated or layered scene")
	}
	if refinement.Requested() {
		return SceneMix{}, sceneProblem(ErrInvalidMixDraft, draftPath, "audition refinements require a layered draft")
	}
	identity, take, edit, err := p.mixSelection(tx, id, selections[id][performanceJob], draftPath == "", final)
	if err != nil {
		return SceneMix{}, err
	}
	var draft mixDraft
	if draftPath != "" {
		draft, err = readMixDraft(draftPath)
		if err != nil {
			return SceneMix{}, err
		}
		if draft.digest != take.Digest {
			return SceneMix{}, sceneProblem(ErrMixDraftSource, take.Ref, "audio_sha256 must identify the selected take")
		}
	}
	source, err := p.readMixPerformance(take, edit, tx.ctx.Err)
	if err != nil {
		return SceneMix{}, err
	}
	var mix media.Mix
	if draftPath == "" {
		mix, err = media.UncutMix(source, performanceJob)
	} else {
		mix, err = media.CompileMix(source, draft.cuts, draft.tailMS)
	}
	if err != nil {
		var problem *media.MixProblem
		if errors.As(err, &problem) && problem.Cut != "" {
			draftPath = problem.Cut
		}
		return SceneMix{}, sceneProblem(ErrInvalidMixDraft, draftPath, err.Error())
	}
	return SceneMix{Identity: identity, mix: mix, edit: edit, MixSource: mixSource(take, scene.revision)}, nil
}

func mixSource(take Take, sceneRevision string) MixSource {
	return MixSource{
		Scene: take.Scene, SceneRevision: sceneRevision, Take: take.Ref, SourceDigest: take.Digest,
		SourceSampleRate: take.SampleRate, SourceFrames: take.Frames, SourceDurationMS: take.DurationMS,
	}
}

func (p *Project) readMixPerformance(take Take, edit *PerformanceEdit, check func() error) (media.Audio, error) {
	if edit == nil {
		source, err := p.readTakeAudio(take, check)
		if err != nil {
			return media.Audio{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
		return source, nil
	}
	if err := p.verifyOriginal(take); err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	return p.readPerformanceEdit(*edit, check)
}

func (p *Project) mixSelection(tx *catalogTx, id, takeID string, activeEdit, final bool) (Identity, Take, *PerformanceEdit, error) {
	if final {
		view := Inspection{tx: tx, project: p}
		items, err := view.Placements(id)
		if err != nil {
			return Identity{}, Take{}, nil, err
		}
		resolved, err := view.ResolvedPlacements(id, items)
		if err != nil {
			return Identity{}, Take{}, nil, err
		}
		if err := RequireResolvedPlacements(resolved); err != nil {
			return Identity{}, Take{}, nil, err
		}
	}
	if takeID == "" {
		return Identity{}, Take{}, nil, missingMixSelection(ScenePrefix + id)
	}
	take, err := tx.take(takeID)
	if err != nil {
		return Identity{}, Take{}, nil, err
	}
	var edit *PerformanceEdit
	if activeEdit {
		edit, err = tx.currentEdit(take)
		if err != nil {
			return Identity{}, Take{}, nil, err
		}
	}
	identity, err := tx.identity(p.initial)
	return identity, take, edit, err
}

func checkMixScene(scene SceneSummary, retired bool, strategy Strategy) error {
	if err := checkMixSceneReadiness(scene, retired); err != nil {
		return err
	}
	if strategy.Layout != integratedLayout {
		return sceneProblem(ErrMixStrategy, scene.Ref, "use a scene with a selected integrated performance")
	}
	return nil
}

func checkMixSceneReadiness(scene SceneSummary, retired bool) error {
	switch {
	case retired:
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene to finish its performance")
	case scene.Draft:
		return sceneProblem(ErrSceneDraft, scene.Ref, "mark the scene ready before finishing its performance")
	}
	return nil
}

func missingMixSelection(scene string) error {
	return sceneProblem(ErrMixSelection, scene, "import a performance recording for the scene")
}

func (m SceneMix) Render(w io.Writer) (MixReport, error) {
	if m.layered != nil {
		preview := m.layered
		if w != nil {
			if err := preview.audio.WriteWAV(w); err != nil {
				return MixReport{}, err
			}
		}
		report := preview.mixReport(m.MixSource)
		report.MixRef = m.mixRef
		return report, nil
	}
	frames := m.mix.Frames()
	levels, err := m.mix.Render(w, 0, frames)
	if err != nil {
		return MixReport{}, err
	}
	report := MixReport{
		MixSource: m.MixSource, SampleRate: media.StereoRate, Channels: 2, Frames: frames, MixLevels: levels,
		TimeMap: m.mix.TimeMap(0, frames), Warnings: m.mix.Warnings(),
	}
	if m.edit != nil {
		report.Edit = m.edit.Ref
		report.TimeMap.Spans = m.edit.Spans
		report.Warnings = m.edit.Warnings
	}
	return report, nil
}

type MixAudition struct {
	Join        string           `json:"join"`
	OutputStart int64            `json:"output_start_frame"`
	OutputEnd   int64            `json:"output_end_frame"`
	TimeMap     media.MixTimeMap `json:"time_map"`
}

func (m SceneMix) Audition(w io.Writer, name string) (MixAudition, error) {
	join, start, end, ok := m.mix.JoinWindow(name)
	if !ok {
		return MixAudition{}, sceneProblem(ErrInvalidMixJoin, name, "choose an incoming cut after the first cut")
	}
	if _, err := m.mix.Render(w, start, end); err != nil {
		return MixAudition{}, err
	}
	return MixAudition{Join: join, OutputStart: start, OutputEnd: end, TimeMap: m.mix.TimeMap(start, end)}, nil
}
