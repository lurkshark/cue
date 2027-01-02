package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

func (e savedEdits) checkReusedRequests(work *WorkingCopy, ctx context.Context) error {
	if len(e.ReusedRequests) == 0 {
		return nil
	}
	run := ChangeRun{work: work, voiceGeneration: e.VoiceGeneration}
	inputs, err := run.productionInputs(false, false, CompileOptions{Check: ctx.Err})
	if err != nil {
		return err
	}
	for _, take := range e.Takes {
		recorded, reused := e.ReusedRequests[take.Ref]
		if !reused {
			continue
		}
		scene, err := work.Scene(programSceneID(take.Scene))
		if err != nil {
			return err
		}
		request, err := inputs.requestForJob(scene, take.Job)
		if err != nil {
			return err
		}
		if request.RequestDigest != recorded.Request.RequestDigest {
			return &StaleChange{Changed: []string{take.Scene}}
		}
	}
	return nil
}

func (r *ChangeRun) ReuseTake(sceneID, job, sourceID, id string, options CompileOptions) (Take, error) {
	sourceRef := TakePrefix + strings.TrimPrefix(sourceID, TakePrefix)
	destination := ScenePrefix + sceneID + " job " + job
	refuse := func(cause error, detail string) (Take, error) {
		return Take{}, sceneProblem(cause, sourceRef, "cannot reuse for "+destination+": "+detail)
	}
	source, err := r.Take(sourceRef, false)
	if errors.Is(err, ErrTakeMissing) {
		return refuse(ErrTakeMissing, "choose a retained source take")
	}
	if errors.Is(err, ErrTakeID) {
		return refuse(ErrTakeID, "choose a valid source take reference")
	}
	if err != nil {
		return Take{}, err
	}
	scene, err := r.recordingJob(sceneID, job, false)
	if errors.Is(err, ErrRecordingJob) {
		return refuse(ErrRecordingJob, "choose a recording job in the destination scene")
	}
	if err != nil {
		return Take{}, err
	}
	if scene.Retired {
		return refuse(ErrSceneRetired, "restore the scene before reusing a take")
	}
	if !validTakeID(id) {
		return Take{}, fmt.Errorf("%w %q", ErrTakeID, id)
	}
	if stored, err := r.Take(id, false); err == nil {
		return Take{}, fmt.Errorf("%w at %s", ErrTakeConflict, stored.Ref)
	} else if !errors.Is(err, ErrTakeMissing) {
		return Take{}, err
	}
	inputs, err := r.productionInputs(false, true, options)
	if err != nil {
		return Take{}, err
	}
	if err := r.observeRequestScene(scene, inputs.strategy); err != nil {
		return Take{}, err
	}
	request, err := inputs.requestForJob(scene, job)
	if err != nil {
		return Take{}, err
	}
	if request.RequestDigest == "" {
		return refuse(ErrRecordingReceipt, "the destination has no matching compiled request")
	}
	recorded, err := r.recordedInputs(source, request.RequestDigest, false)
	if errors.Is(err, ErrRecordingReceipt) {
		return refuse(ErrRecordingReceipt, "the source request receipt cannot be verified")
	}
	if err != nil {
		return Take{}, err
	}
	if recorded == nil {
		return refuse(ErrRecordingReceipt, "the source has no verified receipt matching the destination request")
	}
	status, err := r.storage.inspectOriginal(source, options)
	if err != nil {
		return Take{}, err
	}
	if status != RecordingUsable {
		return refuse(ErrStaleAudio, "restore the exact original source recording")
	}
	selected, err := r.takeSelection(sceneID, job, false)
	if err != nil {
		return Take{}, err
	}

	take := Take{Ref: TakePrefix + id, Scene: scene.Ref, Job: job, Origin: "reused",
		Script: scene.ScriptText(), Format: source.Format, ProbeResult: source.ProbeResult}
	take.recordedScript, err = r.captureTakeScript(scene.Scene, job)
	if err != nil {
		return Take{}, err
	}
	recorded.ReusedFor = job
	if r.work.edits.reusedRequests == nil {
		r.work.edits.reusedRequests = make(map[string]compiledRequestInputs)
	}
	r.observeAudio(assetForTake(source))
	r.work.edits.reusedRequests[take.Ref] = *recorded
	r.work.edits.scriptTakes = append(r.work.edits.scriptTakes, take)
	if selected == "" {
		r.stageTakeSelection(sceneID, job, take.Ref)
	}
	return take, nil
}

func (inputs productionInputs) requestForJob(scene InspectionScene, job string) (CompiledRequest, error) {
	requests, err := inputs.reuseRequests(scene)
	if err != nil {
		return CompiledRequest{}, err
	}
	if i := slices.IndexFunc(requests, func(request CompiledRequest) bool { return request.Job == job }); i >= 0 {
		return requests[i], nil
	}
	return CompiledRequest{}, nil
}

func (inputs productionInputs) reuseRequests(scene InspectionScene) ([]CompiledRequest, error) {
	if inputs.strategy.Layout == "" || scene.Retired {
		return nil, nil
	}
	return inputs.inspect.sceneRequests(scene.Scene, inputs.strategy, inputs.readings, inputs.options, inputs.generationEdits)
}

func (r *ChangeRun) reusableWorkTake(scene workScene) (job, take string, err error) {
	if r.base.tx == nil || !r.base.tx.hasRecordingReceipts {
		return "", "", nil
	}
	inputs, err := r.productionInputs(true, false, CompileOptions{})
	if err != nil {
		return "", "", err
	}
	requests, err := inputs.reuseRequests(scene.InspectionScene)
	if err != nil {
		return "", "", err
	}
	byJob := make(map[string]CompiledRequest, len(requests))
	for _, request := range requests {
		byJob[request.Job] = request
	}
	for _, need := range scene.missing {
		request := byJob[need.Job]
		if need.Take != "" || request.RequestDigest == "" {
			continue
		}
		match, err := r.base.inspectRequestReuse(programSceneID(scene.Ref), "", request, inputs.integrity, true, inputs.options)
		if err != nil || match.RequestTake != "" {
			return need.Job, match.RequestTake, err
		}
	}
	return "", "", nil
}
