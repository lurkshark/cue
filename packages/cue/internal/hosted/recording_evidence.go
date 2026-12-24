package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func voiceGenerationDigest(o *object) (starlark.Value, error) {
	digest, err := o.view().VoiceGenerationDigest(o.id)
	if err != nil || digest == "" {
		return starlark.None, err
	}
	return starlark.String(digest), nil
}

func takeRequestReferences(o *object) (starlark.Value, error) {
	return bind(o, "request_references", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		take := o.data.(project.Take)
		refs, err := o.view().TakeRequestReferences(take)
		if err != nil {
			return nil, &Error{Subject: &take.Ref, Err: err}
		}
		return summaryValue(thread, refs)
	})
}
