package hosted

import (
	"errors"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const compilePrerequisite = "Prepare ready scene 01 with permitted WAV generation references for integrated Seed or a fish_id on each speaking voice card for layered Drama."

func productionCompileMember() member {
	m := property("compile", "list[Request]", "Compile a ready scene into immutable performance and configured sound requests.",
		`production.compile(project.scene("01"))`, "", productionCompile)
	m.Signature = "compile(scene: Scene)"
	return m
}

func productionCompile(o *object) (starlark.Value, error) {
	return bind(o, "compile", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var value starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "scene", &value); err != nil {
			return nil, err
		}
		scene, ok := value.(*object)
		if !ok || scene.family != "Scene" || scene.host != o.host {
			return nil, errors.New("compile requires a Scene from this project")
		}
		view := scene.view()
		requests, err := view.CompileScene(scene.id, project.CompileOptions{
			Check: o.host.checkTime, DebitFrames: o.host.debitDecodedFrames,
		})
		if err != nil {
			return nil, err
		}
		values := make([]starlark.Value, 0, len(requests))
		for _, request := range requests {
			values = append(values, &object{host: o.host, family: "Request", id: request.RequestDigest,
				revision: view.Revision, data: request})
		}
		return frozenList(values), nil
	})
}

func requestSummary(o *object) (starlark.Value, error) {
	return bind(o, "summary", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackArgs(b.Name(), args, kwargs); err != nil {
			return nil, err
		}
		return summaryValue(thread, o.data.(project.CompiledRequest).RequestSummary)
	})
}
