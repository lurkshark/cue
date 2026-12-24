package entry

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const builtinRecipePrefix = "@builtin/"

const reviewJoinsRecipe = `# cue {"api_version":1,"description":"Audition the joins of the active scene performance edit","capabilities":["project.read","audio.render"],"arguments":{"scene":{"type":"string"}}}
edit = project.scene(args["scene"]).edit
joins = edit.joins()
report(joins)
if joins:
    source = edit.audio
    for join in joins:
        listen(source.clip_frames(join["output_start_frame"], join["output_end_frame"]), label=join["label"])
`

func namedRecipeRef(ref string) bool {
	return strings.HasPrefix(ref, project.RecipePrefix) || strings.HasPrefix(ref, builtinRecipePrefix)
}

func loadNamedRecipe(view *project.Inspection, ref string, maxBytes int) (project.RecipePin, []byte, error) {
	switch {
	case ref == builtinRecipePrefix+"review-joins":
		if len(reviewJoinsRecipe) > maxBytes {
			return project.RecipePin{}, nil, project.ErrRecipeSize
		}
		source := []byte(reviewJoinsRecipe)
		return project.RecipePin{Digest: project.RecipeDigest(source), Dependencies: map[string]string{}}, source, nil
	case strings.HasPrefix(ref, builtinRecipePrefix):
		return project.RecipePin{}, nil, fmt.Errorf("%w: %q", project.ErrRecipeMissing, ref)
	default:
		pin, err := view.Recipe(ref)
		if err != nil {
			return project.RecipePin{}, nil, err
		}
		source, err := view.RecipeBytes(ref, pin.Digest, maxBytes)
		return pin, source, err
	}
}
