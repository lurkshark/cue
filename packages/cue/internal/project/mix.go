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
	SampleRate int   `json:"sample_rate"`
	Channels   int   `json:"channels"`
	Frames     int64 `json:"frames"`
	media.MixLevels
	TimeMap  media.MixTimeMap   `json:"time_map"`
	Warnings []media.CutWarning `json:"warnings,omitempty"`
}

type SceneMix struct {
	Identity
	MixSource
	mix media.Mix
}

func (p *Project) PrepareSceneMix(ref, draftPath string) (SceneMix, error) {
	identity, sceneRevision, take, err := p.mixSelection(ref)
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
	source, err := p.readTakeAudio(take, func() error { return nil })
	if err != nil {
		return SceneMix{}, sceneProblem(ErrReviewSource, take.Ref, err.Error())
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
	facts := source.Metadata()
	return SceneMix{
		Identity: identity, mix: mix,
		MixSource: MixSource{
			Scene: take.Scene, SceneRevision: sceneRevision, Take: take.Ref, SourceDigest: facts.Digest,
			SourceSampleRate: facts.SourceSampleRate, SourceFrames: facts.SourceFrames,
			SourceDurationMS: media.DurationMS(facts.SourceFrames, facts.SourceSampleRate),
		},
	}, nil
}

func (p *Project) mixSelection(ref string) (Identity, string, Take, error) {
	id := strings.TrimPrefix(ref, ScenePrefix)
	if !catalogID.MatchString(id) {
		return Identity{}, "", Take{}, invalidSceneID(ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, "", Take{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	scene, err := tx.scene(id)
	if err != nil {
		return Identity{}, "", Take{}, err
	}
	switch {
	case scene.retired:
		err = sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene to finish its performance")
	case scene.Draft:
		err = sceneProblem(ErrSceneDraft, scene.Ref, "mark the scene ready before finishing its performance")
	}
	if err != nil {
		return Identity{}, "", Take{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, "", Take{}, err
	}
	if strategy != "integrated-scene@1" {
		return Identity{}, "", Take{}, sceneProblem(ErrMixStrategy, scene.Ref, "use a scene with a selected integrated performance")
	}
	takeID := selections[id][performanceJob]
	if takeID == "" {
		return Identity{}, "", Take{}, sceneProblem(ErrMixSelection, scene.Ref, "import a performance recording for the scene")
	}
	take, err := tx.take(takeID)
	if err != nil {
		return Identity{}, "", Take{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, scene.revision, take, err
}

func (m SceneMix) Render(w io.Writer) (MixReport, error) {
	frames := m.mix.Frames()
	levels, err := m.mix.Render(w, 0, frames)
	if err != nil {
		return MixReport{}, err
	}
	return MixReport{
		MixSource: m.MixSource, SampleRate: media.StereoRate, Channels: 2, Frames: frames, MixLevels: levels,
		TimeMap: m.mix.TimeMap(0, frames), Warnings: m.mix.Warnings(),
	}, nil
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
