package playback

import "errors"

type Analysis struct {
	FrameInterval
	Peaks
	RMS        float64
	QuietSpans []FrameInterval
	Tones      []Tone
	Attacks    []Attack
	Events     []FrameInterval
	Endings    []FrameInterval
}

type Tone struct {
	FrameInterval
	FrequencyHz   float64
	Concentration float64
}

type Attack struct {
	Frame  int64
	RiseDB float64
}

func Analyze(value Value, interval *FrameInterval, options ReadOptions) (Analysis, error) {
	return Analysis{}, errors.New("analysis is unavailable")
}

type SoundMatch struct {
	FrameInterval
	Score     float64
	Uncertain bool
}

func SearchSound(value, sample Value, interval *FrameInterval, options ReadOptions) ([]SoundMatch, error) {
	return nil, errors.New("sound search is unavailable")
}

func Windows(value Value, length, overlap int64) ([]FrameInterval, error) {
	return nil, errors.New("analysis windows are unavailable")
}
