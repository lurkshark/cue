package loudness

// TrialMeter is a stub for running the public trial evals before implementation.
type TrialMeter struct{}

type TrialResult struct {
	IntegratedLUFS     *float64
	PeakExceedsCeiling bool
}

func NewTrialMeter(ceilingDBTP *float64) (*TrialMeter, error) {
	return &TrialMeter{}, nil
}

func (m *TrialMeter) Add(block [][2]float64) {}

func (m *TrialMeter) Result() TrialResult {
	return TrialResult{}
}
