package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const programPrerequisite = "Prepare every active scene with a selected integrated performance or a committed layered mix."

func projectProgram(o *object) (starlark.Value, error) {
	return relatedObject(o, "Program", "program"), nil
}

func renderProgram(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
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
	return o.host.spliceResult(o.view().ProgramAudio(plan, o.host.loadAudio, o.host.debitScratch, o.host.checkTime))
}
