package hosted

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func sceneEdit(o *object) (starlark.Value, error) {
	return relatedObject(o, "SceneEdit", o.id), nil
}

func sceneEditAt(o *object, id string) (starlark.Value, error) {
	saved, err := o.view().SavedPerformance(o.id, id)
	if err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	value, err := o.host.loadAudio(saved.Ref, saved.Probe(), func() (media.Audio, error) {
		if err := o.host.debitScratch(160 * int64(len(saved.Spans))); err != nil {
			return media.Audio{}, err
		}
		return o.view().ReadSavedPerformance(saved, o.host.checkTime)
	})
	if err != nil {
		return nil, err
	}
	result := relatedObject(o, "SceneEdit", saved.Ref)
	result.data = value
	return result, nil
}

func sceneMix(o *object) (starlark.Value, error) {
	return relatedObject(o, "SceneMix", o.id), nil
}

func currentPerformance(o *object) (media.Audio, error) {
	if saved, ok := o.data.(media.Audio); ok {
		return saved, nil
	}
	take, edit, err := o.view().PerformanceSelection(o.id)
	if err != nil {
		return media.Audio{}, err
	}
	if staged, ok := o.view().StagedPerformance(o.id); ok {
		return staged, nil
	}
	return loadPerformance(o, take, edit)
}

func loadPerformance(o *object, take project.Take, edit *project.PerformanceEdit) (media.Audio, error) {
	if edit != nil {
		return o.host.loadAudio(edit.Ref, edit.Probe(), func() (media.Audio, error) {
			if err := o.host.debitScratch(160 * int64(len(edit.Spans))); err != nil {
				return media.Audio{}, err
			}
			return o.view().ReadPerformanceEdit(take, *edit, o.host.checkTime)
		})
	}
	return o.host.loadAudio(take.Ref, take.ProbeResult, func() (media.Audio, error) {
		return o.view().TakeAudio(take, o.host.checkTime)
	})
}

func editAudio(o *object) (starlark.Value, error) {
	value, err := currentPerformance(o)
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(value), nil
}

func editDuration(o *object) (starlark.Value, error) {
	value, err := currentPerformance(o)
	if err != nil {
		return nil, err
	}
	return starlark.MakeInt64(media.DurationMS(value.Frames(), media.StereoRate)), nil
}

func editJoins(o *object) (starlark.Value, error) {
	return bind(o, "joins", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackArgs(b.Name(), args, kwargs); err != nil {
			return nil, err
		}
		value, err := currentPerformance(o)
		if err != nil {
			return nil, err
		}
		type contextWindow struct {
			media.AudioJoin
			Label       string `json:"label"`
			OutputStart int64  `json:"output_start_frame"`
			OutputEnd   int64  `json:"output_end_frame"`
		}
		windows := []contextWindow{}
		for join := range value.Joins() {
			if err := o.host.debitScratch(256); err != nil {
				return nil, err
			}
			start, end := media.JoinContextWindow(value.Frames(), join.Start, join.End)
			windows = append(windows, contextWindow{join, fmt.Sprintf("Join %d", len(windows)+1), start, end})
		}
		return summaryValue(thread, windows)
	})
}

func renderSceneMix(o *object) (starlark.Value, error) {
	return bind(o, "render", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		if mix, layered, err := o.view().LayeredMixAudio(o.id, o.host.loadAudio, o.host.checkTime); layered || err != nil {
			return o.host.spliceResult(mix, err)
		}
		hasMix, err := o.view().HasPlacementMix(o.id)
		if err != nil {
			return nil, err
		}
		if !hasMix {
			return editAudio(o)
		}
		return o.host.spliceResult(placementMixAudio(o, false))
	})
}

func setSceneEdit(o *object) (starlark.Value, error) {
	return bind(o, "set_edit", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var value, issueValue starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "audio", &value, "issue?", &issueValue); err != nil {
			return nil, err
		}
		var issue string
		if issueValue != nil {
			var ok bool
			if issue, ok = starlark.AsString(issueValue); !ok || issue == "" {
				return nil, errors.New("issue must be a bare issue ID")
			}
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		audio, err := audioValue(value)
		if err != nil {
			return nil, err
		}
		take, prior, err := o.view().PerformanceSelection(o.id)
		if err != nil {
			return nil, err
		}
		before, err := loadPerformance(o, take, prior)
		if err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetPerformanceEdit(take, prior, before, audio, issue, o.host.debitScratch)
	})
}

func linkRepair(o *object) (starlark.Value, error) {
	return bind(o, "link_repair", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id, version string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "version", &version); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.LinkRepair(id, version)
	})
}
