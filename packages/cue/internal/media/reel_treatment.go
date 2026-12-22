package media

// ReelTreatment is the public manifest and listening receipt representation of
// the room settings. The stored edit keeps its existing treatment encoding.
type ReelTreatment struct {
	FadeInMS  int64         `json:"fade_in_ms"`
	FadeOutMS int64         `json:"fade_out_ms"`
	GainDB    float64       `json:"gain_db"`
	Pan       float64       `json:"pan"`
	Acoustics ReelAcoustics `json:"acoustics"`
}

type ReelAcoustics struct {
	HighpassHz  *float64         `json:"highpass_hz,omitempty"`
	LowpassHz   *float64         `json:"lowpass_hz,omitempty"`
	Width       *float64         `json:"width,omitempty"`
	EndPan      *float64         `json:"end_pan,omitempty"`
	Reflections []ReelReflection `json:"reflections,omitempty"`
}

type ReelReflection struct {
	DelayMS   int64    `json:"delay_ms"`
	GainDB    float64  `json:"gain_db"`
	Pan       float64  `json:"pan"`
	LowpassHz *float64 `json:"lowpass_hz,omitempty"`
}

func (s Treatment) ReelSettings() ReelTreatment {
	a := s.Acoustics
	r := ReelTreatment{s.FadeInMS, s.FadeOutMS, s.GainDB, s.Pan,
		ReelAcoustics{a.HighpassHz, a.LowpassHz, a.Width, a.EndPan, nil}}
	for _, tap := range a.Reflections {
		r.Acoustics.Reflections = append(r.Acoustics.Reflections, ReelReflection(tap))
	}
	return r
}

func (r ReelTreatment) Extent(frames int64) (int64, error) {
	a := r.Acoustics
	s := Treatment{r.FadeInMS, r.FadeOutMS, r.GainDB, r.Pan,
		Acoustics{a.HighpassHz, a.LowpassHz, a.Width, a.EndPan, nil}}
	for _, tap := range a.Reflections {
		s.Acoustics.Reflections = append(s.Acoustics.Reflections, Reflection(tap))
	}
	return s.Extent(frames)
}
