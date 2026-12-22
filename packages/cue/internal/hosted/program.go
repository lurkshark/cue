package hosted

import (
	"errors"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const programPrerequisite = "Prepare every active scene with a selected integrated performance or a committed layered mix."

func projectProgram(o *object) (starlark.Value, error) {
	return relatedObject(o, "Program", "program"), nil
}

func programEdit(o *object) (starlark.Value, error) {
	return bind(o, "edit", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		plan, err := o.view().ProgramEdit()
		if err != nil {
			return nil, err
		}
		return summaryValue(thread, plan)
	})
}

func programHistory(o *object) (starlark.Value, error) {
	return bind(o, "history", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		history, err := o.view().ProgramHistory()
		if err != nil {
			return nil, err
		}
		return summaryValue(thread, history)
	})
}

func programAt(o *object) (starlark.Value, error) {
	return bind(o, "at", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var id string
		var sceneValue starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id, "scene?", &sceneValue); err != nil {
			return nil, err
		}
		var chapter *string
		if sceneValue != nil {
			scene, ok := starlark.AsString(sceneValue)
			if !ok {
				return nil, project.InvalidProgramPlan("program", "pass a bare scene ID as the optional chapter selector")
			}
			chapter = &scene
		}
		edit, err := o.view().ProgramEditAt(id, chapter)
		if err != nil {
			return nil, err
		}
		return summaryValue(thread, edit)
	})
}

func setProgramEdit(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_edit", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var edit *starlark.Dict
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "edit", &edit); err != nil {
			return nil, project.InvalidProgramPlan("program", err.Error())
		}
		encoder := reportEncoder{deadline: o.host.deadline, maxBytes: o.host.audio.budget.ScratchBytes}
		if err := encoder.value(edit, 0); err != nil {
			var limit LimitError
			if errors.As(err, &limit) {
				return nil, err
			}
			return nil, project.InvalidProgramPlan("program", err.Error())
		}
		if err := o.host.debitScratch(int64(encoder.buf.Len())); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetProgramEdit(encoder.buf.Bytes())
	})
}

func renderProgram(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if len(args) == 0 && len(kwargs) == 0 {
		return o.host.spliceResult(o.view().ProgramAudio(nil, o.host.loadAudio, o.host.debitScratch, o.host.checkTime))
	}
	var plan project.ProgramPlan
	var overrides *starlark.Dict
	if len(args) != 0 {
		return nil, project.InvalidProgramPlan("program", "pass gap_ms and gap_before_ms as keyword arguments")
	}
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "gap_ms?", &plan.GapMS, "gap_before_ms?", &overrides); err != nil {
		return nil, project.InvalidProgramPlan("program", err.Error())
	}
	if overrides != nil {
		if err := o.host.debitScratch(int64(overrides.Len()) * 96); err != nil {
			return nil, err
		}
		plan.GapBeforeMS = make(map[string]int64, overrides.Len())
		for _, item := range overrides.Items() {
			id, ok := starlark.AsString(item[0])
			if !ok {
				return nil, project.InvalidProgramPlan("program", "use bare scene IDs as gap_before_ms keys")
			}
			var gap int64
			if err := starlark.AsInt(item[1], &gap); err != nil {
				return nil, project.InvalidProgramPlan(id, "supply a whole millisecond gap")
			}
			plan.GapBeforeMS[id] = gap
		}
	}
	return o.host.spliceResult(o.view().ProgramAudio(&plan, o.host.loadAudio, o.host.debitScratch, o.host.checkTime))
}

func masterProgram(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var settings *starlark.Dict
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "profile", &settings); err != nil {
		return nil, project.InvalidMasterProfile(err.Error())
	}
	var profile project.MasterProfile
	for key, value := range settings.Entries() {
		name, _ := starlark.AsString(key)
		switch name {
		case "gain_db", "peak_limit_dbfs":
			number, ok := starlark.AsFloat(value)
			if !ok {
				return nil, project.InvalidMasterProfile(name + " requires a number in decibels")
			}
			if name == "gain_db" {
				profile.GainDB = number
			} else {
				profile.PeakLimitDBFS = number
			}
		default:
			return nil, project.InvalidMasterProfile("use only gain_db and peak_limit_dbfs in the master profile")
		}
	}
	return o.host.spliceResult(o.view().MasterProgramAudio(profile, o.host.loadAudio, o.host.debitScratch, o.host.checkTime))
}
