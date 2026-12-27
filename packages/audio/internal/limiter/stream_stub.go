package limiter

// Stream is the disposable fail-first stub for the streaming limiter.
type Stream struct{}

func NewStream(gainDB, ceilingDBTP float64, emit func([][2]float64) error) (*Stream, error) {
	return &Stream{}, nil
}

func (s *Stream) Add(block [][2]float64) error {
	return nil
}

func (s *Stream) Finish() (float64, error) {
	return 0, nil
}
