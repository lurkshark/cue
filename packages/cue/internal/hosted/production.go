package hosted

import (
	"errors"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const compilePrerequisite = "Prepare ready scene 01 with permitted WAV generation references for integrated Seed or a fish_id on each speaking voice card for layered Drama."

type recordingRequest struct {
	sceneID string
	project.CompiledRequest
}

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
				revision: view.Revision, data: recordingRequest{scene.id, request}})
		}
		return frozenList(values), nil
	})
}

func requestSummary(o *object) (starlark.Value, error) {
	return bind(o, "summary", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackArgs(b.Name(), args, kwargs); err != nil {
			return nil, err
		}
		return summaryValue(thread, o.data.(recordingRequest).RequestSummary)
	})
}

const quoteExample = `report(production.quote(production.compile(project.scene("01"))[0]).summary())`

func productionQuote(o *object) (starlark.Value, error) {
	return bind(o, "quote", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := o.host.checkModuleEffect(); err != nil {
			return nil, err
		}
		var value starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "request", &value); err != nil {
			return nil, err
		}
		input, ok := value.(*object)
		if !ok || input.family != "Request" || input.host != o.host {
			return nil, errors.New("quote requires a compiled Request from this project")
		}
		request := input.data.(recordingRequest)
		options := project.CompileOptions{Check: o.host.checkTime, DebitFrames: o.host.debitDecodedFrames}
		quote, err := o.host.view.PrepareRecordingQuote(request.sceneID, request.CompiledRequest, options, o.host.editorial.Now())
		if err != nil {
			return nil, err
		}
		summary := quote.Summary()
		id := request.RequestDigest
		if summary.Quote != "" {
			size := quote.RetainedBytes()
			if size > o.host.remaining {
				return nil, LimitError("snapshot bytes")
			}
			o.host.remaining -= size
			o.host.quotes = append(o.host.quotes, quote)
			id = summary.Quote
		}
		return &object{host: o.host, family: "Quote", id: id, scope: request.sceneID, revision: input.revision, data: summary}, nil
	})
}

func quoteSummary(o *object) (starlark.Value, error) {
	return bind(o, "summary", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackArgs(b.Name(), args, kwargs); err != nil {
			return nil, err
		}
		return summaryValue(thread, o.data.(project.RecordingQuoteSummary))
	})
}
