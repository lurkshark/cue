package hosted

import (
	"encoding/json"
	"fmt"

	starjson "go.starlark.net/lib/json"
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func projectBase(o *object) (starlark.Value, error) {
	snapshot := *o
	snapshot.base = true
	return &snapshot, nil
}

func relatedObject(o *object, family, id string) *object {
	return &object{host: o.host, base: o.base, family: family, id: id, revision: o.revision}
}

func projectBrief(o *object) (starlark.Value, error) {
	return relatedObject(o, "Brief", "brief"), nil
}

func projectImpact(o *object) (starlark.Value, error) {
	return bind(o, "impact", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		if o.base {
			return nil, fmt.Errorf("inspect staged impact through project.impact()")
		}
		return relatedObject(o, "Impact", "impact"), nil
	})
}

func impactSummary(o *object) (starlark.Value, error) {
	return bind(o, "summary", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		summary, err := o.host.working.Impact()
		if err != nil {
			return nil, err
		}
		return summaryValue(thread, summary)
	})
}

func summaryValue(thread *starlark.Thread, summary any) (starlark.Value, error) {
	raw, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	if len(raw) > SnapshotBytes {
		return nil, LimitError("snapshot bytes")
	}
	return starlark.Call(thread, starjson.Module.Members["decode"], starlark.Tuple{starlark.String(raw)}, nil)
}

func sceneLine(o *object, id string) (starlark.Value, error) {
	if _, err := o.view().Line(o.id, id); err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	line := relatedObject(o, "Line", id)
	line.scope = o.id
	return line, nil
}

func lineText(o *object) (starlark.Value, error) {
	cue, err := o.view().Line(o.scope, o.id)
	return starlark.String(cue.Text), err
}

func lineSetText(o *object) (starlark.Value, error) {
	return bind(o, "set_text", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var text string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "text", &text); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetLineText(o.scope, o.id, text)
	})
}

func briefUpdate(o *object) (starlark.Value, error) {
	return bind(o, "update", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("%s accepts title and bible as keyword arguments", b.Name())
		}
		var title, bible starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "title?", &title, "bible?", &bible); err != nil {
			return nil, err
		}
		var titleText, bibleText *string
		for _, field := range []struct {
			name  string
			value starlark.Value
			text  **string
		}{{"title", title, &titleText}, {"bible", bible, &bibleText}} {
			if field.value != nil {
				value, ok := starlark.AsString(field.value)
				if !ok {
					return nil, fmt.Errorf("%s: %s must be a string", b.Name(), field.name)
				}
				*field.text = &value
			}
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.UpdateBrief(titleText, bibleText)
	})
}

func voiceDirection(o *object) (starlark.Value, error) {
	voice, err := o.view().Voice(o.id)
	return starlark.String(voice.Direction), err
}

func (o *object) SetField(name string, value starlark.Value) error {
	operation := o.family + "." + name
	if o.family != "Voice" || name != "direction" {
		return &Error{Operation: operation, Err: fmt.Errorf("field %s is read-only or unavailable", operation)}
	}
	if err := o.requireWorking(); err != nil {
		return &Error{Operation: operation, Subject: &o.id, Err: err}
	}
	direction, ok := starlark.AsString(value)
	if !ok {
		return &Error{Operation: operation, Subject: &o.id, Err: fmt.Errorf("direction must be a string")}
	}
	if err := o.host.working.SetVoiceDirection(o.id, direction); err != nil {
		return &Error{Operation: operation, Subject: &o.id, Err: err}
	}
	return nil
}

func (o *object) requireWorking() error {
	if o.base || o.host.working == nil {
		return fmt.Errorf("this handle is read-only. Edit the working project in cue run")
	}
	if err := o.host.checkModuleEffect(); err != nil {
		return err
	}
	return o.host.requireCapability(project.RecipeEditCapability)
}

func bind(o *object, name string, fn func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) (starlark.Value, error) {
	return starlark.NewBuiltin(o.family+"."+name, fn), nil
}
