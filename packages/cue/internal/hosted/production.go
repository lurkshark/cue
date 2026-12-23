package hosted

import (
	"errors"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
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
			values = append(values, o.recordingRequest(scene.id, view.Revision, request))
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

const auditionExample = `report(production.quote(production.audition(None, project.scene("01").line("opening"), direction="Low and measured")).summary())`

func (o *object) recordingRequest(scene, revision string, request project.CompiledRequest) *object {
	return &object{host: o.host, family: "Request", id: request.RequestDigest,
		revision: revision, data: recordingRequest{scene, request}}
}

func productionAudition(o *object) (starlark.Value, error) {
	return bind(o, "audition", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var voiceValue, lineValue starlark.Value
		var direction string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "voice", &voiceValue, "line", &lineValue, "direction?", &direction); err != nil {
			return nil, err
		}
		line, ok := lineValue.(*object)
		if !ok || line.family != "Line" || line.host != o.host {
			return nil, errors.New("audition requires a Line from this project")
		}
		source := project.AuditionSource{Cue: line.id, Direction: direction}
		if voiceValue != starlark.None {
			voice, ok := voiceValue.(*object)
			if !ok || voice.family != "Voice" || voice.host != o.host || voice.base != line.base {
				return nil, errors.New("use a Voice and Line from the same project view, or pass None with direction")
			}
			if direction == "" {
				source.Voice = voice.id
			}
		}
		view := line.view()
		request, err := view.CompileAudition(line.scope, source)
		if err != nil {
			return nil, err
		}
		return o.recordingRequest(line.scope, view.Revision, request), nil
	})
}

func setVoiceReference(o *object) (starlark.Value, error) {
	return bind(o, "set_reference", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var input starlark.Value
		var purpose string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "take", &input, "purpose", &purpose); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		take, ok := input.(*object)
		if !ok || take.family != "Take" || take.host != o.host {
			return nil, errors.New("set_reference requires a Take from this project")
		}
		options := project.CompileOptions{Check: o.host.checkTime, DebitFrames: o.host.debitDecodedFrames}
		retained := take.data.(project.Take)
		if err := o.host.working.SetReference(o.id, retained, purpose, options); err != nil {
			return nil, err
		}
		if purpose == project.GenerationPurpose {
			workingFrames := media.StereoFrames(retained.Frames, retained.SampleRate)
			if err := o.host.debitScratch((retained.Frames + workingFrames) * media.StereoFrameBytes); err != nil {
				return nil, err
			}
		}
		return starlark.None, nil
	})
}
