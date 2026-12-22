package project

import (
	"errors"
	"io"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidMixDraft = errors.New("invalid mix draft")
	ErrInvalidMixJoin  = errors.New("invalid mix join")
	ErrMixDraftSource  = errors.New("draft digest differs from the selected performance")
	ErrMixOverload     = errors.New("the mix exceeds full scale")
	ErrMixSelection    = errors.New("the scene has no selected performance")
	ErrMixStrategy     = errors.New("scene finishing requires an integrated performance")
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
	Edit       string `json:"edit,omitempty"`
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Frames     int64  `json:"frames"`
	media.MixLevels
	TimeMap  media.MixTimeMap   `json:"time_map"`
	Warnings []media.CutWarning `json:"warnings,omitempty"`
}

type SceneMix struct {
	Identity
	MixSource
	mix  media.Mix
	edit *PerformanceEdit
}

func (p *Project) PrepareSceneMix(ref, draftPath string, final bool) (SceneMix, error) {
	identity, sceneRevision, take, edit, err := p.mixSelection(ref, draftPath == "", final)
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
	check := func() error { return nil }
	var source media.Audio
	if edit == nil {
		source, err = p.readTakeAudio(take, check)
		if err != nil {
			return SceneMix{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
	} else {
		if err := p.verifyOriginal(take); err != nil {
			return SceneMix{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
		source, err = p.readPerformanceEdit(*edit, check)
		if err != nil {
			return SceneMix{}, err
		}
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
	return SceneMix{
		Identity: identity, mix: mix, edit: edit,
		MixSource: MixSource{
			Scene: take.Scene, SceneRevision: sceneRevision, Take: take.Ref, SourceDigest: take.Digest,
			SourceSampleRate: take.SampleRate, SourceFrames: take.Frames, SourceDurationMS: take.DurationMS,
		},
	}, nil
}

func (p *Project) mixSelection(ref string, activeEdit, final bool) (Identity, string, Take, *PerformanceEdit, error) {
	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return Identity{}, "", Take{}, nil, invalidSceneID(ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, "", Take{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	scene, err := tx.scene(id)
	if err != nil {
		return Identity{}, "", Take{}, nil, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, "", Take{}, nil, err
	}
	if err := checkMixScene(scene.SceneSummary, scene.retired, strategy); err != nil {
		return Identity{}, "", Take{}, nil, err
	}
	if final {
		view := Inspection{tx: tx, project: p}
		items, err := view.Placements(id)
		if err != nil {
			return Identity{}, "", Take{}, nil, err
		}
		resolved, err := view.ResolvedPlacements(id, items)
		if err != nil {
			return Identity{}, "", Take{}, nil, err
		}
		if err := RequireResolvedPlacements(resolved); err != nil {
			return Identity{}, "", Take{}, nil, err
		}
	}
	takeID := selections[id][performanceJob]
	if takeID == "" {
		return Identity{}, "", Take{}, nil, missingMixSelection(scene.Ref)
	}
	take, err := tx.take(takeID)
	if err != nil {
		return Identity{}, "", Take{}, nil, err
	}
	var edit *PerformanceEdit
	if activeEdit {
		edit, err = tx.currentEdit(take)
		if err != nil {
			return Identity{}, "", Take{}, nil, err
		}
	}
	identity, err := tx.identity(p.initial)
	return identity, scene.revision, take, edit, err
}

func checkMixScene(scene SceneSummary, retired bool, strategy string) error {
	switch {
	case retired:
		return sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene to finish its performance")
	case scene.Draft:
		return sceneProblem(ErrSceneDraft, scene.Ref, "mark the scene ready before finishing its performance")
	case strategy != "integrated-scene@1":
		return sceneProblem(ErrMixStrategy, scene.Ref, "use a scene with a selected integrated performance")
	}
	return nil
}

func missingMixSelection(scene string) error {
	return sceneProblem(ErrMixSelection, scene, "import a performance recording for the scene")
}

func (m SceneMix) Render(w io.Writer) (MixReport, error) {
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
