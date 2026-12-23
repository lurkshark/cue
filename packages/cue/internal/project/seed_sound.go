package project

import "strings"

func compileSeedSound(cue Cue, route strategyRoute) CompiledRequest {
	prompt := strings.NewReplacer(
		"{{seconds}}", seedSeconds(cue.DurationMS),
		"{{description}}", cue.Description,
	).Replace(route.Template)
	return CompiledRequest{
		RequestSummary: RequestSummary{
			Job:           cue.ID,
			RequestDigest: fingerprint(route, prompt),
		},
		Via: route.Via, Model: route.Model, Prompt: prompt,
	}
}
