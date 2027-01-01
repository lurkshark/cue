package scripthost

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const (
	importStoryName = project.BuiltinRecipePrefix + "import-story"
	importStoryCode = `# cue {"api":1,"description":"Store a named story file as a project source.","args":{"id":{"type":"string"}}}
project.add_source(args["id"], files["story"].text)
`
)

const compareTermName = project.BuiltinRecipePrefix + "compare-term"
const compareVoiceName = project.BuiltinRecipePrefix + "compare-voice"

const compareTermCode = `# cue {"api":1,"description":"Play the timed uses of a term in script order.","args":{"term":{"type":"string"},"at":{"type":"string","default":"[]"}}}
comparison = review.term(args["term"], at=args["at"])
report(comparison)
for item in comparison["matches"]:
    if item["audio"] != None:
        listen(item["audio"], label=item["scene"] + " · " + item["cue"])
`

const compareVoiceCode = `# cue {"api":1,"description":"Play a passage from each scene with timed lines for a voice.","args":{"voice":{"type":"string"},"at":{"type":"string","default":"[]"}}}
comparison = review.voice(args["voice"], at=args["at"])
report(comparison)
for item in comparison["excerpts"]:
    listen(item["audio"], label=item["scene"] + " · " + item["cue"])
`

const compareSoundName = project.BuiltinRecipePrefix + "compare-sound"
const compareSoundCode = `# cue {"api":1,"description":"Play a reel of a sound’s placements in the program.","args":{"sound":{"type":"string"}}}
hits = review.occurrences(project.program.render(), project.sound(args["sound"]))
if hits:
    listen(review.reel([hit.excerpt(before_ms=40, after_ms=40, tail=True) for hit in hits], labels=["Occurrence at %d ms" % hit.at_ms for hit in hits]))
`

const reviewJoinsName = project.BuiltinRecipePrefix + "review-joins"

const reviewJoinsCode = `# cue {"api":1,"description":"Play an excerpt across each join in the current scene edit.","args":{"scene":{"type":"string"}}}
scene = project.scene(args["scene"])
for excerpt in review.joins(scene.edit.audio):
    listen(excerpt["audio"], label=excerpt["label"])
`

func builtinRecipe(ref string) string {
	switch ref {
	case compareSoundName:
		return compareSoundCode
	case compareTermName:
		return compareTermCode
	case compareVoiceName:
		return compareVoiceCode
	case reviewJoinsName:
		return reviewJoinsCode
	case importStoryName:
		return importStoryCode
	}
	return ""
}

func BuiltinRecipes() []project.RecipeSummary {
	refs := []string{compareSoundName, compareTermName, compareVoiceName, importStoryName, reviewJoinsName}
	recipes := make([]project.RecipeSummary, 0, len(refs))
	for _, ref := range refs {
		header, _ := project.ParseRecipeHeader(ref, builtinRecipe(ref), false)
		recipes = append(recipes, project.RecipeSummary{Ref: ref, Description: header.Description})
	}
	return recipes
}

func RecipeHelp(view *project.Inspection, ref string, limits Limits) (*project.RecipeHeader, error) {
	text := builtinRecipe(ref)
	var err error
	if text != "" {
		return project.ParseRecipeHeader(ref, text, false)
	}
	if !strings.HasPrefix(ref, project.RecipePrefix) {
		return nil, missingBuiltin(ref)
	} else if strings.HasPrefix(ref, project.RecipeLibraryPrefix) {
		return nil, &InputError{ref, project.ErrRecipeRef, "use cue help load to see how to import a library"}
	} else if view == nil {
		return nil, ErrNoProject
	} else {
		text, _, err = view.ReadProgram(ref, limits.ProgramBytes)
		if err != nil {
			return nil, recipeProgramError(err)
		}
	}
	return project.ParseRecipeHeader(ref, text, false)
}

func missingBuiltin(ref string) error {
	return &InputError{ref, project.ErrRecipeMissing, "find built-in names with cue help recipes"}
}

func recipeProgramError(err error) error {
	if errors.Is(err, project.ErrRecipeSize) {
		return ProgramLimit
	}
	return err
}

func (h *host) configureProgram(ctx context.Context, request *script.Request, input Input, expression bool) error {
	resolvedArgs := make(map[string]any, len(input.Arguments))
	for key, value := range input.Arguments {
		resolvedArgs[key] = value
	}
	if input.Recipe != "" {
		if err := h.selectRecipe(request, input.Recipe); err != nil {
			return err
		}
		header, err := project.ParseRecipeHeader(input.Recipe, request.Source.Text, false)
		if err != nil {
			return err
		}
		resolvedArgs, err = header.BindArguments(input.Arguments)
		if err != nil {
			return err
		}
	}
	request.Values["args"] = resolvedArgs
	if expression {
		return nil
	}

	var libraries map[string]script.Source
	if strings.Contains(request.Source.Text, "load") {
		options := syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
		file, err := options.Parse(request.Source.Name, request.Source.Text, 0)
		if err == nil {
			graph := imports{
				programRemaining: h.limits.ProgramBytes - int64(len(request.Source.Text)),
				bytesRemaining:   h.limits.LibraryBytes, programs: make(map[string]script.Source),
				active: make(map[string]bool), check: h.check(ctx), host: h, request: request,
			}
			if err := graph.visit(file, 0); err != nil {
				return err
			}
			libraries = graph.programs
		}
	}
	request.Load = func(_ *script.Call, module string) (script.Source, error) {
		source, exists := libraries[module]
		if !exists {
			return script.Source{}, fmt.Errorf("library %q was not supplied", module)
		}
		return source, nil
	}
	return nil
}

func (h *host) selectRecipe(request *script.Request, ref string) error {
	if h.changeRun == nil {
		return ErrNoProject
	}
	text := builtinRecipe(ref)
	var digest string
	switch {
	case text != "":
		digest = project.RecipeDigest(text)
	case strings.HasPrefix(ref, project.BuiltinRecipePrefix):
		return missingBuiltin(ref)
	case strings.HasPrefix(ref, project.RecipeLibraryPrefix):
		return &InputError{ref, project.ErrRecipeRef, "run an @project/NAME recipe"}
	default:
		var err error
		text, digest, err = h.changeRun.ReadProgram(ref, h.limits.ProgramBytes)
		if err != nil {
			return recipeProgramError(err)
		}
	}
	if int64(len(text)) > h.limits.ProgramBytes {
		return ProgramLimit
	}
	request.Source = script.Source{Name: ref, Text: text}
	h.versions.Recipe, h.versions.Digest = ref, digest
	return nil
}

type imports struct {
	programRemaining int64
	bytesRemaining   int64
	programs         map[string]script.Source
	active           map[string]bool
	check            func() error
	host             *host
	request          *script.Request
}

func (g *imports) visit(file *syntax.File, depth int) error {
	for _, stmt := range file.Stmts {
		load, ok := stmt.(*syntax.LoadStmt)
		if !ok {
			continue
		}
		name := load.ModuleName()
		if err := g.add(name, depth+1); err != nil {
			pos := syntax.Start(load)
			var located *script.Error
			if errors.As(err, &located) {
				return err
			}
			return &script.Error{Line: int(pos.Line), Operation: "load", Message: err.Error(), Cause: err}
		}
	}
	return g.check()
}

func (g *imports) add(module string, depth int) error {
	if g.active[module] {
		return fmt.Errorf("cyclic library import %q", module)
	}
	if _, exists := g.programs[module]; exists {
		return nil
	}
	if int64(depth) > g.host.limits.LibraryDepth {
		return libraryDepth
	}
	if int64(len(g.programs)+len(g.active)) >= g.host.limits.Libraries {
		return libraryCount
	}
	ref, err := project.ModuleRef(module)
	if err != nil {
		return err
	}
	if g.host.changeRun == nil {
		return ErrNoProject
	}
	if err := g.check(); err != nil {
		return err
	}
	text, digest, err := g.host.changeRun.ReadProgram(ref, min(g.programRemaining, g.bytesRemaining))
	if errors.Is(err, project.ErrRecipeSize) {
		if g.programRemaining < g.bytesRemaining {
			return ProgramLimit
		}
		return libraryBytes
	}
	if err != nil {
		return err
	}
	if _, err := project.ParseRecipeHeader(ref, text, true); err != nil {
		return err
	}
	g.programRemaining -= int64(len(text))
	g.bytesRemaining -= int64(len(text))
	options := syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
	file, err := options.Parse(module, text, 0)
	if err != nil {
		return err
	}
	// Accept input values through function parameters so initialization
	// cannot change the caller's files or argument dictionaries.
	predeclared := func(name string) bool {
		if name == "files" || name == "args" {
			return false
		}
		_, value := g.request.Values[name]
		_, operation := g.request.Operations[name]
		return value || operation
	}
	if err := resolve.File(file, predeclared, starlark.Universe.Has); err != nil {
		return fmt.Errorf("library %q: %w", module, err)
	}
	g.active[module] = true
	defer delete(g.active, module)
	if err := g.visit(file, depth); err != nil {
		return err
	}
	library := script.Request{Source: script.Source{Name: module, Text: text}, Operations: g.request.Operations}
	if err := bindSummarySelectors(&library, false, g.check); err != nil {
		return err
	}
	g.request.Limits.SourceBytes += len(library.Source.Text) - len(text)
	g.programs[module] = library.Source
	if g.host.versions.Libraries == nil {
		g.host.versions.Libraries = make(map[string]string)
	}
	g.host.versions.Libraries[module] = digest
	return nil
}
