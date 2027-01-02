package project

import (
	"database/sql"
	"errors"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type RecordingCheck struct {
	Scene  string           `json:"scene"`
	Jobs   []RecordingJob   `json:"jobs"`
	Review []ReviewCoverage `json:"-"`
}

type RecordingJob struct {
	Job        string      `json:"job"`
	Status     string      `json:"status"`
	Take       string      `json:"take,omitempty"`
	FinalPause *FinalPause `json:"final_pause,omitempty"`
	RequestReuse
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
	scene, strategy, err := c.readyRecordingScene(id)
	if err != nil {
		return nil, err
	}
	return recordingJobs(scene, strategy)
}

func (c *catalogTx) readyRecordingScene(id string) (Scene, Strategy, error) {
	stored, err := c.scene(id)
	if err != nil {
		return Scene{}, Strategy{}, err
	}
	if stored.retired {
		return Scene{}, Strategy{}, sceneProblem(ErrSceneRetired, stored.Ref, "restore the scene before working with its recording jobs")
	}
	if stored.Draft {
		return Scene{}, Strategy{}, sceneProblem(ErrSceneDraft, stored.Ref, "finish adaptation and mark the scene ready first")
	}
	strategy, err := c.recordingStrategy()
	if errors.Is(err, sql.ErrNoRows) {
		return Scene{}, Strategy{}, ErrBriefMissing
	}
	if err != nil {
		return Scene{}, Strategy{}, err
	}
	scene, err := stored.document()
	return scene, strategy, err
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
	scene, strategy, err := tx.readyRecordingScene(id)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	jobs, err := recordingJobs(scene, strategy)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	selections, err := tx.rawSelections()
	if err != nil {
		return Identity{}, RecordingCheck{}, err
	}
	view := Inspection{Identity: identity, tx: tx, project: p}
	requests, err := view.CompileScene(id, CompileOptions{matchExisting: true})
	if err != nil && !isCompileBlocker(err) {
		return Identity{}, RecordingCheck{}, err
	}
	compiled := make(map[string]CompiledRequest, len(requests))
	for _, request := range requests {
		compiled[request.Job] = request
	}
	report := RecordingCheck{Scene: ScenePrefix + id, Jobs: make([]RecordingJob, 0, len(jobs))}
	integrity := make(map[string]string, len(jobs))
	var pause *FinalPause
	var lastSound Cue
	if strategy.Layout == integratedLayout && selections[id][performanceJob] != "" {
		pause, lastSound = closingPause(scene.Cues)
	}
	for _, job := range jobs {
		entry := RecordingJob{Job: job, Status: recordingMissing}
		selected := selections[id][job]
		if selected != "" {
			take, err := tx.take(selected)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
			entry, err = p.checkSelectedRecording(tx, take, pause, lastSound, integrity)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
			report.Review, err = tx.appendSelectionCoverage(report.Review, take, strategy)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
		}
		if request, ok := compiled[job]; ok {
			entry.RequestReuse, err = view.requestReuse(id, selected, request, integrity)
			if err != nil {
				return Identity{}, RecordingCheck{}, err
			}
		}
		report.Jobs = append(report.Jobs, entry)
	}
	return identity, report, nil
}

func (p *Project) checkOriginal(take Take) string {
	status, _ := p.inspectOriginal(take, CompileOptions{})
	return status
}

func (p *Project) inspectOriginal(take Take, options CompileOptions) (string, error) {
	return p.inspectOriginalEnding(take, options, nil)
}

func (p *Project) inspectOriginalEnding(take Take, options CompileOptions, ending *media.QuietEnding) (string, error) {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return recordingBadHash, nil
	}
	defer file.Close()
	var facts media.ProbeResult
	if ending != nil {
		facts, *ending, err = media.InspectEnding(file, take.Ref, options.Check)
	} else {
		facts, err = media.InspectChecked(file, take.Ref, options.Check)
	}
	if options.Check != nil {
		if err := options.Check(); err != nil {
			return "", err
		}
	}
	if err != nil {
		return recordingBadAudio, nil
	}
	if options.DebitFrames != nil {
		if err := options.DebitFrames(facts.Frames); err != nil {
			return "", err
		}
	}
	if facts.Digest != take.Digest {
		return recordingBadHash, nil
	}
	return RecordingUsable, nil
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

type RecordingVerification struct {
	Identity
	Unfinished []UnfinishedSceneWork `json:"unfinished,omitempty"`
	Scene      string                `json:"scene"`
	Jobs       []RecordingJob        `json:"jobs"`
	Edit       *PerformanceCheck     `json:"edit,omitempty"`
	HasMix     bool                  `json:"-"`
	Cache      *ProgramCacheStats    `json:"cache,omitempty"`
}

func (p *Project) verifySelectedRecordings(tx *catalogTx, id string, work *ProgramCacheStats) (RecordingVerification, error) {
	debit := func(n int64) error {
		if work != nil {
			work.DrySourceDecodedFrames += n
		}
		return tx.ctx.Err()
	}
	options := mix.ReadOptions{BeforeDecode: debit}
	scene, strategy, err := tx.readyRecordingScene(id)
	if err != nil {
		return RecordingVerification{}, err
	}
	jobs, err := recordingJobs(scene, strategy)
	if err != nil {
		return RecordingVerification{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return RecordingVerification{}, err
	}
	report := RecordingVerification{Identity: identity, Scene: ScenePrefix + id, Jobs: make([]RecordingJob, 0, len(jobs))}
	view := Inspection{Identity: identity, project: p, tx: tx}
	mixRecord, err := programRun(&view).currentMixRecord(id, true)
	if err != nil {
		return report, err
	}
	if !mixRecord.Layered {
		if err := mixRecord.Settings.checkTiming(id); err != nil {
			return report, err
		}
	}
	report.HasMix = mixRecord.Ref != "" || !mixRecord.Settings.empty()

	var pause *FinalPause
	var lastSound Cue
	if strategy.Layout == integratedLayout {
		pause, lastSound = closingPause(scene.Cues)
	}

	var performance Take
	for _, job := range jobs {
		ref, err := tx.scriptTakeSelection(id, job)
		if err != nil {
			return RecordingVerification{}, err
		}
		entry := RecordingJob{Job: job, Status: "missing", Take: ref}
		if ref != "" {
			take, err := tx.requireTake(ref)
			if err != nil {
				return RecordingVerification{}, err
			}
			if job == performanceJob {
				performance = take
			}
			entry.Status = "damaged"
			if pause != nil && job == performanceJob {
				checked, err := p.checkSelectedRecordingWithOptions(tx, take, pause, lastSound, make(map[string]string), CompileOptions{Check: tx.ctx.Err, DebitFrames: debit})
				if err != nil {
					return RecordingVerification{}, err
				}
				if checked.Status == RecordingUsable && take.Peak > 0 {
					entry = checked
				}
			} else {
				source := p.scriptAudioSource(assetForTake(take), "")
				facts, _, err := mix.Open(source, mix.OpenOptions{Peaks: true, BeforeDecode: debit})
				if err == nil && facts.Digest == take.Digest && slices.Max(facts.Peaks.Channels) > 0 {
					entry.Status = RecordingUsable
				}
			}
		}
		report.Jobs = append(report.Jobs, entry)
	}
	for _, job := range report.Jobs {
		if (job.Job == performanceJob || report.HasMix && mixRecord.Layered) && job.Status != RecordingUsable {
			return report, nil
		}
	}
	if report.HasMix {
		if mixRecord.Layered {
			if err := mixRecord.Settings.checkTiming(id); err != nil {
				return report, err
			}
			if err := mixRecord.checkGapEvidence(tx, scene, performance); err != nil {
				return report, err
			}
		}
		options.Context = tx.ctx
		audio, err := mixRecord.openWithOptions(p.openEditSource, options)
		if err != nil {
			return report, err
		}
		cache := p.deliveryCache(false)
		defer cache.close()
		levels, err := cache.mixLevels(options, sceneLevelKey(mixRecord), func() (mix.Value, error) {
			return audio.Value, nil
		})
		if err != nil {
			return report, err
		}
		if levels.FirstOverload != nil {
			return report, mixOverload(id, *levels.FirstOverload, levels.Peak)
		}
	}
	report.Edit, err = p.checkPerformance(tx, id, options)
	return report, err
}
