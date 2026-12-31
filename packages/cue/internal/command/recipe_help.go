package command

import (
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/cue/internal/scripthost"
)

func recipeHelp(root, topic string, getenv func(string) string) (any, *diagnostic) {
	if topic == "recipes" {
		builtins := scripthost.BuiltinRecipes()
		recipes := append([]project.RecipeSummary{}, builtins...)
		result := map[string]any{
			"topic": topic, "recipes": recipes,
			"usage": []string{"cue help recipes", "cue help @project/NAME", "cue help @builtin/NAME"},
		}
		p, issue := resolveProject(root)
		if issue != nil {
			if root == "" || issue.Code == "NO_PROJECT" {
				return result, nil
			}
			return nil, issue
		}
		defer p.Close()
		err := p.ReadInspection(func(view *project.Inspection) error {
			result["project"], result["revision"] = view.Project, view.Revision
			return view.Recipes(func(recipe project.RecipeSummary) error {
				recipes = append(recipes, recipe)
				return nil
			})
		})
		if err != nil {
			if root == "" {
				return result, nil
			}
			return nil, scriptDiagnostic(err)
		}
		result["recipes"] = recipes
		return result, nil
	}

	limits, issue := hostLimits(getenv)
	if issue != nil {
		return nil, issue
	}
	result := map[string]any{
		"topic": topic,
		"usage": []string{"cue run " + topic + " [--arg NAME=VALUE] [--file NAME=PATH]"},
	}
	var header *project.RecipeHeader
	var err error
	if strings.HasPrefix(topic, project.BuiltinRecipePrefix) {
		header, err = scripthost.RecipeHelp(nil, topic, limits)
		if header != nil {
			result["files"] = []string{"story"}
		}
	} else {
		p, issue := resolveProject(root)
		if issue != nil {
			return nil, issue
		}
		defer p.Close()
		err = p.ReadInspection(func(view *project.Inspection) error {
			result["project"], result["revision"] = view.Project, view.Revision
			header, err = scripthost.RecipeHelp(view, topic, limits)
			return err
		})
	}
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	result["api"], result["description"], result["args"] = header.API, header.Description, header.Arguments
	return result, nil
}
