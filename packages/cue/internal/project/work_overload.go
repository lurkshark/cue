package project

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

const mixOverloadWork = "mix_overload"

func (cache *deliveryCache) mixLevels(options mix.ReadOptions, key string, open func() (mix.Value, error)) (deliveryPartLevels, error) {
	var levels deliveryPartLevels
	if file, ok := cache.load(options.Context, key, 0, &levels); ok {
		file.Close()
		return levels, nil
	}
	value, err := open()
	if err != nil {
		return levels, err
	}
	levels, err = measureMixLevels(options, value)
	if err == nil {
		cache.save(options.Context, key, nil, 0, levels)
	}
	return levels, err
}

func measureMixLevels(options mix.ReadOptions, value mix.Value) (deliveryPartLevels, error) {
	var result deliveryPartLevels
	buffer := make([]mix.Frame, min(sceneReadBlock, value.Frames()))
	for at := int64(0); at < value.Frames(); at += int64(len(buffer)) {
		if err := options.Context.Err(); err != nil {
			return result, err
		}
		levels, err := mix.ReadMix(value, at, buffer[:min(int64(len(buffer)), value.Frames()-at)], options, func(sample mix.ClippedSample) {
			if result.FirstOverload == nil {
				result.FirstOverload = new(sample.Frame)
			}
		})
		if err != nil {
			return result, err
		}
		result.Peak = max(result.Peak, levels.Peak)
	}
	return result, nil
}

func sceneLevelKey(record scriptMixRecord) string {
	return deliveryKey("scene levels", record)
}

func programLevelKey(program ScriptProgram) string {
	return deliveryKey("program levels", program.deliveryFingerprint())
}

func (r *ChangeRun) readWorkOverloads(s *WorkStatus, base bool, options mix.ReadOptions) error {
	if len(s.scenes) == 0 {
		return nil
	}
	if options.Context == nil {
		options.Context = r.base.tx.ctx
	}
	cache := r.base.project.deliveryCache(!base)
	defer cache.close()
	open := r.mixAudioOpener(options.Context, base)
	for _, scene := range s.scenes {
		record := scene.mix
		if len(scene.missing)+len(scene.flags) != 0 || len(record.Dry) == 0 || !scene.hasMix && len(record.Dry) == 1 && record.Dry[0].Asset != nil {
			continue
		}
		levels, err := cache.mixLevels(options, sceneLevelKey(record), func() (mix.Value, error) {
			audio, err := record.openWithOptions(open, options)
			return audio.Value, err
		})
		if err != nil {
			if options.Context.Err() != nil {
				return options.Context.Err()
			}
			// Missing or unresolved audio is handled by the existing production work.
			continue
		}
		s.includeWorkOverload(scene.Ref, MixReviewStage, levels)
	}
	if len(s.overloads) != 0 || len(s.Production.Missing) != 0 {
		return nil
	}
	if s.program == nil {
		if !slices.ContainsFunc(s.issueDetails, func(issue Issue) bool {
			return issue.Result != nil && issue.Result.Program != nil
		}) {
			return nil
		}
		program, err := r.Program(base)
		if err != nil {
			return err
		}
		s.program = &program
	}
	program := *s.program
	profile := program.deliveryProfile()
	manifest := program.deliveryManifest("")
	if program.Frames == 0 || len(manifest.Placements)+len(manifest.Transitions) == 0 && profile.GainDB <= 0 {
		return nil
	}
	levels, err := cache.mixLevels(options, programLevelKey(program), func() (mix.Value, error) {
		value, err := program.programValue(open, []ReviewSpan{{0, program.Frames}}, options)
		if err != nil || profile.GainDB == 0 {
			return value, err
		}
		return value.Gain(profile.GainDB)
	})
	if err != nil {
		return options.Context.Err()
	}
	s.includeWorkOverload(programDependency, ProgramReviewStage, levels)
	return nil
}

func (s *WorkStatus) includeWorkOverload(ref, stage string, levels deliveryPartLevels) {
	if levels.FirstOverload == nil || levels.Peak <= 1 {
		return
	}
	if s.overloads == nil {
		s.overloads = make(map[string]deliveryPartLevels)
	}
	s.overloads[ref] = levels
	pos := *levels.FirstOverload
	window := WorkRange{Ref: ref, Stage: stage, PlaybackRange: playbackRange(pos, pos+1, mix.WorkingRate)}
	if stage == MixReviewStage {
		window.Scene = ref
	}
	s.Editorial.Items = append(s.Editorial.Items, WorkItem{Kind: mixOverloadWork, Ref: ref, Scene: window.Scene, Range: &window})
}

func (s WorkStatus) overloadWorkStep(ref string, levels deliveryPartLevels) WorkStep {
	var profile MasterProfile
	if ref == programDependency {
		profile = s.program.deliveryProfile()
	}
	reduction := math.Ceil((20*math.Log10(levels.Peak)-profile.PeakLimitDBFS)*1000)/1000 + 0.001
	task := "Lower the level of " + ref + "."
	reason := fmt.Sprintf("The mix exceeds full scale at frame %d (%.3f ms). Reduce it by %.3f dB.",
		*levels.FirstOverload, float64(*levels.FirstOverload)/mixFramesPerMS, reduction)
	if ref != programDependency {
		return scriptStep(task, reason, "agent", "placement.adjust_gain", fmt.Sprintf("gain = %.3f\n", -reduction)+
			sceneLevelScript(sceneWorkExpr(ref)))
	}
	if profile.LoudnessLUFS == nil {
		code := fmt.Sprintf("project.program.set_delivery(gain_db=%g, peak=%g)", profile.GainDB-reduction, profile.PeakLimitDBFS)
		return scriptStep(task, reason, "agent", "program.set_delivery", code)
	}
	code := fmt.Sprintf("gain = %.3f\nfor placement in project.program.placements:\n    placement.adjust_gain(gain)\n", -reduction)
	code += "for item in project.scenes:\n    " + strings.ReplaceAll(strings.TrimSuffix(sceneLevelScript("item"), "\n"), "\n", "\n    ") + "\n"
	return scriptStep(task, reason, "agent", "placement.adjust_gain", code)
}

func sceneLevelScript(scene string) string {
	return "scene = " + scene + `
scene.set_edit(scene.edit.audio.gain(gain))
for placement in scene.placements:
    if placement.anchor == "fixed":
        placement.confirm_timing()
    placement.adjust_gain(gain)
for envelope in scene.envelopes:
    envelope.confirm_timing()
`
}
