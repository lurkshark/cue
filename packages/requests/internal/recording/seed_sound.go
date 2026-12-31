package recording

import "strings"

func compileSeedSound(cue Cue, route Route) Request {
	var request Request
	duration := cueDuration(cue)
	if duration < 0 {
		request.blockDirection(cue.ID, "the cue duration cannot be negative")
	} else {
		request.Prompt = strings.NewReplacer(
			"{{seconds}}", seedSeconds(duration),
			"{{description}}", cue.Description,
		).Replace(route.Template)
		request.Estimate = seedEstimate(duration)
		if request.Estimate == nil {
			request.blockDirection(cue.ID, "the cue exceeds the supported price range")
		}
	}
	return request.withIdentity(cue.ID, route)
}
