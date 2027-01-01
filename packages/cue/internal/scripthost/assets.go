package scripthost

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/names"
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const (
	sourceExample  = `story = project.add_source("opening", "The lantern went out.")`
	recipeExample  = `recipe = project.add_recipe("show-title", "# cue {\"api\":1,\"description\":\"Show the working title.\",\"args\":{}}\nreport(project.title)\n")`
	libraryExample = `project.add_library("labels", "# cue {\"api\":1}\ndef label(value):\n    return value.upper()\n")`
)

func textMethod(name string, invoke func(*script.Call) (any, error)) script.Operation {
	op := stringMethod(name, true, invoke)
	op.Parameters = append(op.Parameters, script.Parameter{Name: "text", Types: []string{"string"}})
	return op
}

func (h *host) bindAssets(members map[string]script.Operation) {
	members["add_source"] = document(textMethod("id", h.addSource),
		"project.add_source(id, text)", "Stage exact text as a source.", "source", unitless, sourceExample,
		"NO_PROJECT", "SOURCE_EXISTS", "SOURCE_ID", "SOURCE_EMPTY", "SOURCE_ENCODING")
	members["source"] = document(stringMethod("id", false, h.source),
		"project.source(id)", "Look up one story or other text source.", "source", unitless,
		sourceExample+"\nreport(project.source(\"opening\"))", "NO_PROJECT", "SOURCE_NOT_FOUND")
	members["sources"] = document(memberProperty(h.sources),
		"project.sources", "List the text sources in the order they were added.", "collection of source", unitless,
		"report(project.sources)", "NO_PROJECT")
	members["add_recipe"] = document(textMethod("name", h.addProgram(false)),
		"project.add_recipe(name, text)", "Stage a named recipe with an API version, description and typed arguments.", "recipe", unitless,
		recipeExample, "NO_PROJECT", "RECIPE_HEADER", "RECIPE_REF")
	members["add_library"] = document(textMethod("name", h.addProgram(true)),
		"project.add_library(name, text)", "Stage a reusable Starlark library with an API version.", "None", unitless,
		libraryExample, "NO_PROJECT", "RECIPE_HEADER", "RECIPE_REF")
	members["recipes"] = document(memberProperty(h.recipes),
		"project.recipes", "List the named recipes in this project.", "collection of recipe", unitless,
		"report(project.recipes)", "NO_PROJECT")
}

type sourceView struct {
	ref, revision string
	base          bool
}

func (s sourceView) result() (any, error) {
	return map[string]any{"ref": s.ref, "revision": s.revision}, nil
}

func (h *host) sourceObject(ref string, base bool) *script.Object {
	return &script.Object{Type: "source", Key: ref, Data: sourceView{ref, h.id.Revision, base}}
}

func (h *host) sourceText(call *script.Call) (any, error) {
	source := call.Receiver.Data.(sourceView)
	text, err := h.changeRun.SourceText(source.ref, source.base, h.limits.MemoryBytes/3)
	if errors.Is(err, project.ErrSourceSize) {
		return nil, script.MemoryLimit
	}
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(text))); err != nil {
		return nil, err
	}
	return text, nil
}

func (h *host) addSource(call *script.Call) (any, error) {
	if call.Receiver.Data.(projectView).base {
		return nil, fmt.Errorf("project.base is read-only")
	}
	id, text := call.Arguments["id"].(string), call.Arguments["text"].(string)
	if _, err := call.ReserveMemory(int64(len(id)+len(text)) + 128); err != nil {
		return nil, err
	}
	ref, err := h.changeRun.AddSource(id, text)
	if err != nil {
		return nil, err
	}
	return h.sourceObject(ref, false), nil
}

func (h *host) source(call *script.Call) (any, error) {
	id := call.Arguments["id"].(string)
	base := call.Receiver.Data.(projectView).base
	ref, err := h.changeRun.SourceRef(id, base)
	if errors.Is(err, project.ErrSourceMissing) {
		var valid []string
		listErr := h.changeRun.SourceRefs(base, false, func(ref string) error {
			if _, err := call.ReserveMemory(int64(len(ref)) + 64); err != nil {
				return err
			}
			valid = append(valid, strings.TrimPrefix(ref, "source:"))
			return call.Check()
		})
		if listErr != nil {
			return nil, listErr
		}
		return nil, &unknownObject{cause: err, suggestions: names.Closest(strings.TrimPrefix(id, "source:"), valid)}
	}
	if err != nil {
		return nil, err
	}
	return h.sourceObject(ref, base), nil
}

func (h *host) sources(call *script.Call) (any, error) {
	items := []any{}
	base := call.Receiver.Data.(projectView).base
	err := h.changeRun.SourceRefs(base, true, func(ref string) error {
		if _, err := call.ReserveMemory(int64(len(ref)) + 128); err != nil {
			return err
		}
		items = append(items, h.sourceObject(ref, base))
		return call.Check()
	})
	return items, err
}

func (h *host) addProgram(library bool) func(*script.Call) (any, error) {
	return func(call *script.Call) (any, error) {
		if call.Receiver.Data.(projectView).base {
			return nil, fmt.Errorf("project.base is read-only")
		}
		name, text := call.Arguments["name"].(string), call.Arguments["text"].(string)
		if int64(len(text)) > h.limits.ProgramBytes {
			return nil, ProgramLimit
		}
		if _, err := call.ReserveMemory(int64(len(name)+len(text)) + 256); err != nil {
			return nil, err
		}
		recipe, err := h.changeRun.AddProgram(name, text, library)
		if err != nil || library {
			return nil, err
		}
		return h.recipeObject(recipe), nil
	}
}

type recipeView struct {
	recipe   project.RecipeSummary
	revision string
	run      *project.ChangeRun
}

func (r recipeView) description() (string, error) {
	return r.recipe.Description, r.run.ObserveRecipe(r.recipe.Ref)
}

func (r recipeView) result() (any, error) {
	description, err := r.description()
	return map[string]any{"ref": r.recipe.Ref, "revision": r.revision, "description": description}, err
}

func (h *host) recipeObject(recipe project.RecipeSummary) *script.Object {
	return &script.Object{Type: "recipe", Key: recipe.Ref, Data: recipeView{recipe, h.id.Revision, h.changeRun}}
}

func (h *host) recipes(call *script.Call) (any, error) {
	items := []any{}
	err := h.changeRun.Recipes(call.Receiver.Data.(projectView).base, func(recipe project.RecipeSummary) error {
		if _, err := call.ReserveMemory(int64(len(recipe.Ref)+len(recipe.Description)) + 256); err != nil {
			return err
		}
		items = append(items, h.recipeObject(recipe))
		return call.Check()
	})
	return items, err
}
