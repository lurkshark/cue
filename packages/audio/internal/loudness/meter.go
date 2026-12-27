package loudness

type Result struct {
	IntegratedLUFS   *float64
	MaxMomentaryLUFS *float64
	MaxShortTermLUFS *float64
	RangeLU          *float64
	TruePeakDBTP     *float64
}

// Meter is a placeholder for the loudness implementation.
type Meter struct{}

func (*Meter) Add([][2]float64) {}

func (*Meter) Result() Result { return Result{} }
