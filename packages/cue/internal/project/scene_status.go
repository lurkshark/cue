package project

import (
	"context"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	SceneNeedsAdaptation    = "adaptation"
	SceneNeedsCasting       = "casting"
	SceneNeedsFinalization  = "draft"
	SceneAwaitingRecording  = "awaiting_recording"
	SceneNeedsRecordingJobs = "recording_jobs"
	SceneRecorded           = "recorded"
	SceneRetired            = "retired"
)

type SceneStatus struct {
	SceneSummary
	Readiness   string           `json:"readiness"`
	Blockers    []string         `json:"blockers"`
	Review      []ReviewCoverage `json:"review"`
	MissingJob  string           `json:"-"`
	RecoveryJob string           `json:"-"`
	QueuedJob   string           `json:"-"`
	Approvals   []ApprovalStatus `json:"approvals,omitempty"`
}

func (p *Project) SceneStatus(id string) (Identity, SceneStatus, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	defer view.Close()
	status, err := view.SceneStatus(id)
	return view.Identity, status, err
}

func (v *Inspection) SceneStatus(id string) (SceneStatus, error) {
	if !catalogID.MatchString(id) {
		return SceneStatus{}, invalidSceneID(id)
	}
	scene, err := v.Scene(id)
	if err != nil {
		return SceneStatus{}, err
	}
	view, err := v.approvals()
	if err != nil {
		return SceneStatus{}, err
	}
	status, err := v.sceneStatus(scene.Scene, view)
	if err != nil {
		return SceneStatus{}, err
	}
	if scene.Retired {
		return status, nil
	}
	targets, err := view.sceneTargets(id)
	if err != nil {
		return SceneStatus{}, err
	}
	status.Approvals, err = view.statusesFor(targets)
	return status, err
}

func (p *Project) checkSceneReviewMedia(tx *catalogTx, scene *SceneStatus) error {
	for i := range scene.Review {
		coverage := &scene.Review[i]
		source, err := tx.reviewSource(coverage.Ref)
		if err != nil {
			return err
		}
		coverage.Unavailable = p.verifyReviewSource(source) != nil
	}
	return nil
}

func (v *Inspection) sceneStatus(scene Scene, view *approvalView) (SceneStatus, error) {
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	status, err := v.tx.sceneStatus(scene, view.strategy, view.selections[id], view.performanceEdits[id])
	if err != nil || v.edits == nil {
		return status, err
	}
	if _, changed := v.edits.placements[id]; changed || view.performanceEdits[id].audio.Frames() > 0 {
		status.Review = slices.DeleteFunc(status.Review, func(r ReviewCoverage) bool { return r.Stage == MixReviewStage })
	}
	return status, nil
}

func (c *catalogTx) sceneStatus(scene Scene, strategy Strategy, selections map[string]string, staged stagedPerformance) (SceneStatus, error) {
	status, err := c.recordingSceneStatus(scene, strategy, selections, staged)
	if err != nil || scene.Retired {
		return status, err
	}
	mix, err := c.placementMix("scene_id", strings.TrimPrefix(scene.Ref, ScenePrefix))
	if err != nil || mix == nil || mix.frames == 0 {
		return status, err
	}
	coverage, err := c.reviewCoverage(mix.reviewSource())
	status.Review = append(status.Review, coverage)
	return status, err
}

func (c *catalogTx) recordingSceneStatus(scene Scene, strategy Strategy, selections map[string]string, staged stagedPerformance) (SceneStatus, error) {
	status := SceneStatus{SceneSummary: scene.SceneSummary, Review: []ReviewCoverage{}}
	if scene.Retired {
		status.Readiness = SceneRetired
		status.Blockers = []string{"Restore the scene to return it to active work."}
		return status, nil
	}
	if !scene.Draft && strategy.Layout == "" {
		status.Readiness = SceneAwaitingRecording
		status.Blockers = []string{"The scene is missing a recording."}
		return status, nil
	}
	if scene.Draft {
		status := draftStatus(scene)
		status.Review = []ReviewCoverage{}
		return status, nil
	}
	jobs, err := recordingJobs(scene, strategy)
	if err != nil {
		status.Readiness = SceneNeedsRecordingJobs
		status.Blockers = []string{err.Error()}
		return status, nil
	}
	status.Readiness = SceneRecorded
	status.Blockers = []string{}
	for _, job := range jobs {
		if selected := selections[job]; selected != "" {
			take, err := c.take(selected)
			if err != nil {
				return SceneStatus{}, err
			}
			if job == performanceJob && staged.audio.Frames() > 0 {
				var raw ReviewCoverage
				raw, err = c.takeCoverage(take)
				frames := staged.audio.Frames()
				status.Review = append(status.Review, raw, ReviewCoverage{
					Digest: staged.audio.Metadata().Digest, Stage: "preview", Status: "unknown",
					TotalFrames: frames, Uncovered: &ReviewSpan{0, frames}, Clock: "preview", SampleRate: media.StereoRate,
				})
			} else {
				status.Review, err = c.appendSelectionCoverage(status.Review, take, strategy)
			}
			if err != nil {
				return SceneStatus{}, err
			}
			continue
		}
		if status.MissingJob == "" {
			status.MissingJob = job
			status.Readiness = SceneAwaitingRecording
		}
		status.Blockers = append(status.Blockers, "The scene is missing a recording for "+job+".")
	}
	return status, nil
}

func draftStatus(scene Scene) SceneStatus {
	status := SceneStatus{SceneSummary: scene.SceneSummary, Readiness: SceneNeedsAdaptation}
	if strings.TrimSpace(scene.Title) == "" {
		status.Blockers = append(status.Blockers, "Add a title.")
	}
	if scene.Source == "" {
		status.Blockers = append(status.Blockers, "Cite an imported source.")
	}
	if strings.TrimSpace(scene.Beat) == "" {
		status.Blockers = append(status.Blockers, "Describe the scene beat.")
	}

	// Import already validates cue identities, explicit voice references, and turn structure.
	deliveries := make(map[string]string, len(scene.Turns))
	for _, turn := range scene.Turns {
		deliveries[turn.Cue] = turn.Delivery
	}
	var hasDialogue bool
	var missingScript, missingVoices []string
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		hasDialogue = true
		if strings.TrimSpace(cue.Text) == "" {
			missingScript = append(missingScript, "Write dialogue text for cue "+cue.ID+".")
		}
		if strings.TrimSpace(deliveries[cue.ID]) == "" {
			missingScript = append(missingScript, "Add a turn with delivery direction for cue "+cue.ID+".")
		}
		if cue.Voice == "" {
			missingVoices = append(missingVoices, "Assign a voice card to cue "+cue.ID+".")
		}
	}
	if !hasDialogue {
		status.Blockers = append(status.Blockers, "Write at least one dialogue cue.")
	}
	status.Blockers = append(status.Blockers, missingScript...)
	status.Blockers = append(status.Blockers, missingVoices...)
	switch {
	case len(missingScript) == 0 && len(missingVoices) > 0:
		status.Readiness = SceneNeedsCasting
	case len(status.Blockers) == 0:
		status.Readiness = SceneNeedsFinalization
		status.Blockers = []string{"Mark the scene document ready by setting draft to false."}
	}
	return status
}
