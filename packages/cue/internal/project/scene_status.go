package project

import "strings"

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
	Readiness  string           `json:"readiness"`
	Blockers   []string         `json:"blockers"`
	Review     []ReviewCoverage `json:"review"`
	MissingJob string           `json:"-"`
	Approvals  []ApprovalStatus `json:"approvals,omitempty"`
}

func (p *Project) SceneStatus(id string) (Identity, SceneStatus, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, SceneStatus{}, invalidSceneID(id)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, err := tx.scene(id)
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	status, err := tx.sceneStatus(stored, strategy, selections[id])
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	targets, err := view.sceneTargets(id)
	if err != nil {
		return Identity{}, SceneStatus{}, err
	}
	status.Approvals, err = view.statusesFor(targets)
	return identity, status, err
}

func (c *catalogTx) sceneStatus(s storedScene, strategy string, selections map[string]string) (SceneStatus, error) {
	status := SceneStatus{SceneSummary: s.SceneSummary, Review: []ReviewCoverage{}}
	if s.retired {
		status.Readiness = SceneRetired
		status.Blockers = []string{"Restore the scene to return it to active work."}
		return status, nil
	}
	if !s.Draft && strategy == "" {
		status.Readiness = SceneAwaitingRecording
		status.Blockers = []string{"The scene is missing a recording."}
		return status, nil
	}
	scene, err := s.document()
	if err != nil {
		return SceneStatus{}, err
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
			coverage, err := c.takeCoverage(take)
			if err != nil {
				return SceneStatus{}, err
			}
			status.Review = append(status.Review, coverage)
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
