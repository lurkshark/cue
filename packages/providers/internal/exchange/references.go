package exchange

func MaxReferences(provider, model string) int {
	switch {
	case provider == openRouter && model == OpenRouterSeedModel:
		return 3
	case provider == fal && model == FalSeedModel:
		return 6
	default:
		return 0
	}
}
