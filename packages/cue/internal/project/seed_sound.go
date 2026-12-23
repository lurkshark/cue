package project

import "strings"

func compileSeedSound(cue Cue, route strategyRoute) CompiledRequest {
	prompt := strings.NewReplacer(
		"{{seconds}}", seedSeconds(cue.DurationMS),
		"{{description}}", cue.Description,
	).Replace(route.Template)
	return CompiledRequest{Prompt: prompt}.withIdentity(cue.ID, route)
}
