package hosted

import (
	"errors"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func setLayers(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_layers", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var edit *starlark.Dict
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "edit", &edit); err != nil {
			return nil, project.InvalidLayeredDraft(o.id, err.Error())
		}
		encoder := reportEncoder{deadline: o.host.deadline, maxBytes: o.host.audio.budget.ScratchBytes}
		if err := encoder.value(edit, 0); err != nil {
			var limit LimitError
			if errors.As(err, &limit) {
				return nil, err
			}
			return nil, project.InvalidLayeredDraft(o.id, err.Error())
		}
		if err := o.host.debitScratch(int64(encoder.buf.Len())); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetLayers(o.id, encoder.buf.Bytes(), o.host.loadAudio, o.host.debitScratch, o.host.checkTime)
	})
}
