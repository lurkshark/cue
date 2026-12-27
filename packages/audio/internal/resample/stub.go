package resample

// These stubs let the retained facade compile for fail-first evals.
func OutputFrames(sourceRate, outputRate, sourceFrames int64) (int64, error) {
	return 0, nil
}

func Range(sourceRate, outputRate, sourceFrames, start, end int64, read func(start int64, dst []float64) error) ([]float64, error) {
	return nil, nil
}
