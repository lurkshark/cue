package entry

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const registerRecipeUsage = "cue [--project DIR] register @project/NAME"

func recipeCommand(override, action, ref string, limits hosted.Limits) (any, *commandError) {
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(limits.TimeMS)*time.Millisecond)
	defer cancel()
	deadline, _ := ctx.Deadline()

	if action == "register" {
		if !strings.HasPrefix(ref, project.RecipePrefix) || strings.Contains(strings.TrimPrefix(ref, project.RecipePrefix), "/") {
			return nil, &commandError{Code: "INVALID_RECIPE_REF", Message: "Expected a recipe at @project/NAME.", Subject: ref, Hint: registerRecipeUsage}
		}
		source, err := p.ReadRecipe(ref, limits.ProgramBytes)
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		header, err := project.ParseRecipeHeader(ref, source, true)
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		script, err := hosted.CompileScript(ref, source, p.ReadRecipeModule, limits, deadline)
		if err != nil {
			return nil, scriptError(err)
		}
		summary := project.RecipeSummary{Ref: ref, Description: header.Description}
		identity, pin, err := p.RegisterRecipe(ctx, summary, source, script.Sources)
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		return struct {
			projectResult
			project.RecipeSummary
			Digest       string            `json:"digest"`
			Dependencies map[string]string `json:"dependencies"`
		}{projectResult{identity, scopedArgs(override, "show", ref)}, summary, pin.Digest, pin.Dependencies}, nil
	}

	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, recipeCommandError(err, deadline)
	}
	defer view.Close()

	switch action {
	case "recipes":
		recipes, err := view.Recipes()
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		return struct {
			project.Identity
			Recipes []project.RecipeSummary `json:"recipes"`
		}{view.Identity, recipes}, nil
	case "libraries":
		libraries, err := p.Libraries(ctx, limits.ProgramBytes)
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		return struct {
			project.Identity
			Libraries []project.RecipeSummary `json:"libraries"`
		}{view.Identity, libraries}, nil
	default: // show
		return showRecipe(p, view, override, ref, limits.ProgramBytes, deadline)
	}
}

func showRecipe(p *project.Project, view *project.Inspection, override, ref string, maxBytes int, deadline time.Time) (any, *commandError) {
	var pin project.RecipePin
	var source []byte
	var dependencies *map[string]string
	var err error
	if strings.HasPrefix(ref, project.RecipeLibraryPrefix) {
		source, err = p.ReadRecipe(ref, maxBytes)
		pin.Digest = project.RecipeDigest(source)
	} else {
		pin, err = view.Recipe(ref)
		if err == nil {
			source, err = view.RecipeBytes(ref, pin.Digest, maxBytes)
			dependencies = &pin.Dependencies
		}
	}
	if err != nil {
		return nil, recipeCommandError(err, deadline)
	}
	header, err := project.ParseRecipeHeader(ref, source, true)
	if err != nil {
		return nil, recipeCommandError(err, deadline)
	}
	return struct {
		projectResult
		*project.RecipeHeader
		Ref          string             `json:"ref"`
		Source       string             `json:"source"`
		Digest       string             `json:"digest"`
		Dependencies *map[string]string `json:"dependencies,omitempty"`
	}{projectResult{view.Identity, scopedArgs(override, "api", "recipes")}, header, ref, string(source), pin.Digest, dependencies}, nil
}

func recipeCommandError(err error, deadline time.Time) *commandError {
	if errors.Is(err, context.DeadlineExceeded) || hosted.CheckDeadline(deadline) != nil {
		return scriptError(hosted.TimeLimit)
	}
	if diagnostic := recipeError(err); diagnostic != nil {
		return diagnostic
	}
	return projectCommandError(err)
}

func recipeError(err error) *commandError {
	var code, hint string
	switch {
	case errors.Is(err, project.ErrRecipeSize):
		return scriptError(hosted.LimitError("program_bytes"))
	case errors.Is(err, project.ErrRecipeRef):
		code, hint = "INVALID_RECIPE_REF", "Use @project/NAME for a recipe and project:lib/NAME.star in load statements."
	case errors.Is(err, project.ErrRecipeMissing):
		code, hint = "RECIPE_NOT_FOUND", "Run cue api recipes or register the source with cue register @project/NAME."
	case errors.Is(err, project.ErrRecipeHeader):
		code, hint = "INVALID_RECIPE_HEADER", "Check the first-line # cue JSON header. See cue help register for the supported schema."
	case errors.Is(err, project.ErrRecipeSource):
		code, hint = "RECIPE_SOURCE_UNAVAILABLE", "Check the recipe and its project library files. Register the recipe again to replace damaged pins."
	case errors.Is(err, project.ErrRecipeArgument):
		code, hint = "INVALID_RECIPE_ARGUMENT", "Inspect the recipe with cue show @project/NAME and pass each input as --arg KEY=VALUE."
	case errors.Is(err, hosted.ErrRecipeCapability):
		code, hint = "RECIPE_CAPABILITY_REQUIRED", "Inspect the recipe capabilities and declare the required scope before registering it again."
	default:
		return nil
	}
	diagnostic := &commandError{Code: code, Message: err.Error(), Hint: hint}
	var problem *project.SceneProblem
	if errors.As(err, &problem) {
		diagnostic.Subject = problem.Subject
		diagnostic.includeSubject = true
	}
	return diagnostic
}
