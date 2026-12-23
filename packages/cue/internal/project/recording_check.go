package project

import (
	"database/sql"
	"errors"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type RecordingCheck struct {
	Scene  string           `json:"scene"`
	Jobs   []RecordingJob   `json:"jobs"`
	Review []ReviewCoverage `json:"-"`
}

type RecordingJob struct {
	Job    string `json:"job"`
	Status string `json:"status"`
	Take   string `json:"take,omitempty"`
}

const (
	recordingMissing  = "missing_selection"
	recordingBadHash  = "failed_digest"
	recordingBadAudio = "failed_decode"
	RecordingUsable   = "usable"
)

func recordingJobs(scene Scene, strategy Strategy) ([]string, error) {
	jobs := []string{performanceJob}
	if strategy.Layout == layeredLayout {
		for _, cue := range scene.Cues {
			switch cue.Kind {
			case "sfx", "ambience", "music":
				if cue.ID == performanceJob {
					return nil, sceneProblem(ErrRecordingJob, cue.ID, "rename this sound cue because performance identifies the dialogue job")
				}
				jobs = append(jobs, cue.ID)
			}
		}
	}
	return jobs, nil
}

func (c *catalogTx) readyRecordingJobs(id string) ([]string, error) {
	stored, err := c.scene(id)
	if err != nil {
		return nil, err
	}
	if stored.retired {
		return nil, sceneProblem(ErrSceneRetired, stored.Ref, "restore the scene before working with its recording jobs")
	}
	if stored.Draft {
		return nil, sceneProblem(ErrSceneDraft, stored.Ref, "finish adaptation and mark the scene ready first")
	}
	strategy, err := c.recordingStrategy()
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBriefMissing
	}
	if err != nil {
		return nil, err
	}
	scene, err := stored.document()
	if err != nil {
		return nil, err
	}
	return recordingJobs(scene, strategy)
}

func (c *catalogTx) rawSelections() (map[string]map[string]string, error) {
	selections := make(map[string]map[string]string)
	if !c.hasRecordings {
		return selections, nil
	}
	rows, err := c.Query(`SELECT scene_id, job, take_id FROM raw_recordings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sceneID, job, takeID string
		if err := rows.Scan(&sceneID, &job, &takeID); err != nil {
			return nil, err
		}
		if selections[sceneID] == nil {
			selections[sceneID] = make(map[string]string)
		}
		selections[sceneID][job] = takeID
	}
	return selections, rows.Err()
}

func (p *Project) CheckRecordings(id string) (Identity, RecordingCheck, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, RecordingCheck{}, invalidSceneID(id)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	jobs, err := tx.readyRecordingJobs(id)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	strategy, selections, err := tx.recordingState()
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	report := RecordingCheck{Scene: ScenePrefix + id, Jobs: make([]RecordingJob, 0, len(jobs))}
	takes := make(map[string]Take, len(jobs))
	for _, job := range jobs {
		entry := RecordingJob{Job: job, Status: recordingMissing}
		if selected := selections[id][job]; selected != "" {
			take, err := tx.take(selected)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
			entry.Take = take.Ref
			takes[take.Ref] = take
			report.Review, err = tx.appendSelectionCoverage(report.Review, take, strategy)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
		}
		report.Jobs = append(report.Jobs, entry)
	}
	// The committed selection snapshot is complete. Release the catalog before
	// decoding the immutable originals.
	if err := tx.Commit(); err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	for i, entry := range report.Jobs {
		if take, selected := takes[entry.Take]; selected {
			report.Jobs[i].Status = p.checkOriginal(take)
		}
	}
	return identity, report, nil
}

func (p *Project) checkOriginal(take Take) string {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return recordingBadHash
	}
	defer file.Close()
	facts, err := media.Inspect(file, take.Ref)
	switch {
	case err != nil:
		return recordingBadAudio
	case facts.Digest != take.Digest:
		return recordingBadHash
	default:
		return RecordingUsable
	}
}

func (c *catalogTx) recordingState() (Strategy, map[string]map[string]string, error) {
	if c == nil || !c.versioned {
		return Strategy{}, nil, nil
	}
	strategy, err := c.recordingStrategy()
	if errors.Is(err, sql.ErrNoRows) {
		return Strategy{}, nil, nil
	}
	if err != nil {
		return Strategy{}, nil, err
	}
	selections, err := c.rawSelections()
	return strategy, selections, err
}
