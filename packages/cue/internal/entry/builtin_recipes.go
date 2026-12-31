package entry

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const builtinRecipePrefix = "@builtin/"
const reviewJoinsRef = builtinRecipePrefix + "review-joins"

const reviewJoinsRecipe = `# cue {"api_version":1,"description":"Audition the joins of the active scene performance edit","capabilities":["project.read","audio.render"],"arguments":{"scene":{"type":"string"}}}
edit = project.scene(args["scene"]).edit
joins = edit.joins()
report(joins)
if joins:
    source = edit.audio
    for join in joins:
        listen(source.clip_frames(join["output_start_frame"], join["output_end_frame"]), label=join["label"])
`

var builtinRecipes = map[string]string{
	reviewJoinsRef: reviewJoinsRecipe,
}

func builtinRecipeSummaries() ([]project.RecipeSummary, error) {
	summaries := make([]project.RecipeSummary, 0, len(builtinRecipes))
	for _, ref := range slices.Sorted(maps.Keys(builtinRecipes)) {
		header, err := project.ParseRecipeHeader(ref, []byte(builtinRecipes[ref]), true)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, project.RecipeSummary{Ref: ref, Description: header.Description})
	}
	return summaries, nil
}

func namedRecipeRef(ref string) bool {
	return strings.HasPrefix(ref, project.RecipePrefix) || strings.HasPrefix(ref, builtinRecipePrefix)
}

func loadNamedRecipe(view *project.Inspection, ref string, maxBytes int) (project.RecipePin, []byte, error) {
	if strings.HasPrefix(ref, builtinRecipePrefix) {
		script, ok := builtinRecipes[ref]
		if !ok {
			return project.RecipePin{}, nil, fmt.Errorf("%w: %q", project.ErrRecipeMissing, ref)
		}
		if len(script) > maxBytes {
			return project.RecipePin{}, nil, project.ErrRecipeSize
		}
		source := []byte(script)
		return project.RecipePin{Digest: project.RecipeDigest(source), Dependencies: map[string]string{}}, source, nil
	}
	pin, err := view.Recipe(ref)
	if err != nil {
		return project.RecipePin{}, nil, err
	}
	source, err := view.RecipeBytes(ref, pin.Digest, maxBytes)
	return pin, source, err
}
