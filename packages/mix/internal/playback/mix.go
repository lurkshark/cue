package playback

import "errors"

type FrameInterval struct{ Start, End int64 }

type Loop struct{ End, Overlap int64 }

type Ducking struct {
	GainDB float64
	Speech []FrameInterval
}

type PlacedSound struct {
	Value              Value
	Start              int64
	GainDB             float64
	TrimStart, TrimEnd int64
	NormalizePeak      *float64
	FadeIn, FadeOut    int64
	Pan                float64
	EndPan             *float64
	Reflections        []Reflection
	Loop               *Loop
	Ducking            *Ducking
	SuppressBase       *FrameInterval
}

type StemGroup struct {
	Name   string
	Sounds []PlacedSound
}

type StemOptions struct {
	BaseGroup      string
	UnscoredGroups []string
}

type StemSet struct {
	Groups          map[string]Value
	Unscored, Whole Value
}

type MixLevels struct {
	Peak      float64
	Overloads int64
}

var (
	ErrMixOverload = errors.New("mix exceeds the signed PCM16 range")
	errMixStub     = errors.New("mix behavior is unavailable")
)

func Mix(Value, []PlacedSound) (Value, error) { return Value{}, errMixStub }

func SpeechIntervals(Value, ReadOptions) ([]FrameInterval, error) { return nil, errMixStub }

func Stems(Value, []StemGroup, StemOptions) (StemSet, error) { return StemSet{}, errMixStub }

func ReadMix(Value, int64, []Frame, ReadOptions, func(ClippedSample)) (MixLevels, error) {
	return MixLevels{}, errMixStub
}
