package project

import (
	"context"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type sceneDeliveryInputs struct {
	key, sceneRevision string
	frames             int64
	record             scriptMixRecord
	assets             []audioAsset
}

func (v *DeliverySnapshot) sceneDeliveryInputs(id string) (sceneDeliveryInputs, error) {
	var inputs sceneDeliveryInputs
	scene, err := v.Scene(id)
	if err != nil {
		return inputs, err
	}
	inputs.sceneRevision = scene.Revision
	record, err := programRun(v.Inspection).soundRecord(id, true)
	if err != nil {
		return inputs, err
	}
	inputs.record, inputs.frames = record, record.Frames
	inputs.assets = record.deliveryAssets()
	committed, err := v.tx.scriptMixRecord("scene_id", id)
	if err != nil {
		return inputs, err
	}
	inputs.assets = append(inputs.assets, committed.deliveryAssets()...)
	edit, err := v.tx.scriptEdit(id, "")
	if err != nil {
		return inputs, err
	}
	strategy, err := v.tx.recordingStrategy()
	if err != nil {
		return inputs, err
	}
	jobs, err := recordingJobs(scene.Scene, strategy)
	if err != nil {
		return inputs, err
	}
	var takes []Take
	var marks []TakeMark
	for _, job := range jobs {
		ref, err := v.tx.scriptTakeSelection(id, job)
		if err != nil {
			return inputs, err
		}
		if ref == "" {
			continue
		}
		take, err := v.tx.requireTake(ref)
		if err != nil {
			return inputs, err
		}
		takes = append(takes, take)
		inputs.assets = append(inputs.assets, assetForTake(take))
		if job == performanceJob {
			if inputs.frames == 0 {
				inputs.frames = (take.Frames*media.StereoRate + take.SampleRate - 1) / take.SampleRate
			}
			marks, err = v.tx.takeMarks(ref)
			if err != nil {
				return inputs, err
			}
			if edit.Take == ref {
				inputs.assets = edit.Recipe.appendAssets(inputs.assets)
			}
		}
	}
	inputs.key = deliveryKey("scene", scene.Ref, scene.Draft, scene.Retired, scene.Cues, strategy.Layout,
		takes, marks, record, committed, edit)
	return inputs, nil
}

func (v *DeliverySnapshot) VerifySelectedRecordings(ctx context.Context, id string, progress DeliveryProgress) (RecordingVerification, error) {
	if !catalogID.MatchString(id) {
		return RecordingVerification{}, invalidSceneID(id)
	}
	progress.report(ScenePrefix+id, 0, false)
	inputs, err := v.sceneDeliveryInputs(id)
	if err != nil {
		// Use the verification route's original diagnostics for unready scenes.
		return v.project.verifySelectedRecordings(v.tx, id, nil)
	}
	cache := v.project.deliveryCache(false)
	defer cache.close()
	key := deliveryKey("scene verification", inputs.key)
	work := newDeliveryWork()
	var saved struct {
		Report RecordingVerification
		HasMix bool
	}
	if file, ok := cache.load(ctx, key, 0, &saved); ok {
		file.Close()
		if verifyAudioAssets(ctx, v.project, inputs.assets, map[string]bool{}) == nil {
			work.deliveryRange(ScenePrefix+id, ReviewSpan{EndFrame: inputs.frames}, true)
			saved.Report.Identity, saved.Report.HasMix, saved.Report.Cache = v.Identity, saved.HasMix, &work
			progress.report(ScenePrefix+id, 0.98, true)
			return saved.Report, nil
		}
	}
	report, err := v.project.verifySelectedRecordings(v.tx, id, &work)
	if err != nil {
		return report, err
	}
	// Failed verification may reflect temporarily unavailable retained bytes.
	// Only store reports based on successfully inspected originals.
	available := true
	for _, job := range report.Jobs {
		if job.Take != "" && job.Status != RecordingUsable {
			available = false
		}
	}
	if available {
		saved.Report, saved.HasMix = report, report.HasMix
		cache.save(ctx, key, nil, 0, saved)
	}
	work.deliveryRange(ScenePrefix+id, ReviewSpan{EndFrame: inputs.frames}, false)
	report.Cache = &work
	progress.report(ScenePrefix+id, 0.98, true)
	return report, nil
}
