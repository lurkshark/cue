package loudness

type kWeighting struct {
	shelf, highPass biquadState
}

type biquadState struct {
	z1, z2 float64
}

func (s *biquadState) apply(input, b0, b1, b2, a1, a2 float64) float64 {
	output := b0*input + s.z1
	s.z1 = b1*input - a1*output + s.z2
	s.z2 = b2*input - a2*output
	return output
}

func (k *kWeighting) apply(input float64) float64 {
	// BS.1770 Annex 1, Tables 1 and 2, give these coefficients for 48 kHz.
	shelved := k.shelf.apply(input, 1.53512485958697, -2.69169618940638, 1.19839281085285,
		-1.69065929318241, 0.73248077421585)
	return k.highPass.apply(shelved, 1, -2, 1, -1.99004745483398, 0.99007225036621)
}
