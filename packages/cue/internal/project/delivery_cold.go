package project

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type ColdDelivery struct {
	Identity
	Ref       string            `json:"ref"`
	Digest    string            `json:"digest,omitempty"`
	Identical bool              `json:"identical"`
	Cache     ProgramCacheStats `json:"cache"`
	Problems  []ProgramProblem  `json:"problems,omitempty"`
}

func (v *DeliverySnapshot) CheckColdDelivery(ctx context.Context, ref string, progress DeliveryProgress) (ColdDelivery, error) {
	result := ColdDelivery{Identity: v.Identity, Ref: ref, Cache: newDeliveryWork()}
	saved, err := v.tx.retainedProgram(ref)
	if err != nil {
		return result, err
	}
	if saved.Ref != "" {
		result.Revision = saved.Manifest.InputRevision
		if saved.Arrangement == nil {
			return result, sceneProblem(ErrProgramMissing, ref, "the saved render has no historical assembly")
		}
		report, _, err := v.runDelivery(ctx, *saved.Arrangement, ProgramInspection{Identity: result.Identity, Cache: result.Cache}, false, true, progress)
		result.Digest, result.Cache, result.Problems = report.Digest, report.Cache, report.Problems
		result.Identical = err == nil && report.Digest == saved.Digest && report.Frames == saved.Manifest.Frames
		return result, err
	}
	scene, err := v.tx.sceneRender(ref)
	if err != nil {
		return result, err
	}
	if scene.Ref == "" {
		return result, sceneProblem(ErrProgramMissing, ref, "choose a retained scene or program render")
	}
	result.Revision = scene.Revision
	progress.report(ScenePrefix+scene.Scene, 0.1, true)
	options := mix.ReadOptions{BeforeDecode: func(n int64) error {
		result.Cache.DrySourceDecodedFrames += n
		return ctx.Err()
	}}
	var value mix.Value
	if len(scene.Stems) != 0 {
		_, stems, err := scene.Mix.openLayered(v.project.openEditSource, options, true)
		if err != nil {
			return result, err
		}
		value = stems[media.MasterStem]
	} else {
		audio, err := scene.Mix.openWithOptions(v.project.openEditSource, options)
		if err != nil {
			return result, err
		}
		value = audio.Value
	}
	hash := sha256.New()
	reader := &scenePCMReader{ctx: ctx, value: value, options: options, finishedMix: true, firstOverload: -1}
	if err := media.WriteStereoWAV(hash, value.Frames(), reader); err != nil {
		return result, err
	}
	if reader.firstOverload >= 0 {
		return result, mixOverload(scene.Scene, reader.firstOverload, reader.mixPeak)
	}
	result.Digest = fmt.Sprintf("%x", hash.Sum(nil))
	result.Identical = result.Digest == scene.Digest && value.Frames() == scene.Frames
	result.Cache.deliveryRange(ScenePrefix+scene.Scene, ReviewSpan{EndFrame: value.Frames()}, false)
	return result, nil
}
