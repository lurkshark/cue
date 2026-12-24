package project

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var (
	ErrInvalidEnvelope = errors.New("invalid gain envelope")
	ErrStaleDryTiming  = errors.New("dry master digest changed or does not match")
)

func InvalidEnvelope(scene, detail string) error {
	return sceneProblem(ErrInvalidEnvelope, ScenePrefix+scene, detail)
}

type EnvelopeInterval struct {
	StartMS, EndMS      int64
	FadeInMS, FadeOutMS int64
	Mute                bool
	GainDB              float64
}

type GainEnvelopes struct {
	MasterSHA256 string
	DryFrames    int64
	Intervals    []EnvelopeInterval
}

func (e EnvelopeInterval) frameBounds(dryFrames int64) (start, end int64) {
	start = media.FrameAtMS(e.StartMS, media.StereoRate)
	end = media.FrameAtMS(e.EndMS, media.StereoRate)
	if e.EndMS == media.DurationMS(dryFrames, media.StereoRate) {
		end = dryFrames
	}
	return start, end
}

func (e GainEnvelopes) frames(scene string, dryFrames int64) ([]media.GainEnvelope, error) {
	var envelopes []media.GainEnvelope
	var previousEnd int64
	for _, interval := range e.Intervals {
		start, end := interval.frameBounds(dryFrames)
		if interval.StartMS < 0 || interval.EndMS <= interval.StartMS || start >= end || end > dryFrames {
			return nil, InvalidEnvelope(scene, fmt.Sprintf("interval %d–%d ms must be nonempty and within the dry master", interval.StartMS, interval.EndMS))
		}
		if start < previousEnd {
			return nil, InvalidEnvelope(scene, "envelope intervals must not overlap")
		}
		previousEnd = end
		fadeIn := media.FrameAtMS(interval.FadeInMS, media.StereoRate)
		fadeOut := media.FrameAtMS(interval.FadeOutMS, media.StereoRate)
		if interval.FadeInMS < 0 || interval.FadeOutMS < 0 || fadeIn > end-start || fadeOut > end-start-fadeIn {
			return nil, InvalidEnvelope(scene, "nonnegative fades must fit together within the interval")
		}
		db := interval.GainDB
		if math.IsNaN(db) || db < -96 || db > 24 {
			return nil, InvalidEnvelope(scene, "gain_db must be finite and between -96 and +24 dB")
		}
		target := math.Pow(10, db/20)
		if interval.Mute {
			target = 0
		}
		envelopes = append(envelopes, media.GainEnvelope{
			Start: start, End: end, FadeIn: fadeIn, FadeOut: fadeOut, Target: target,
		})
	}
	return envelopes, nil
}

func (e GainEnvelopes) equal(other GainEnvelopes) bool {
	return e.MasterSHA256 == other.MasterSHA256 && slices.Equal(e.Intervals, other.Intervals)
}

func (w *WorkingCopy) SetEnvelopes(id, digest, dryDigest string, dryFrames int64, intervals []EnvelopeInterval) error {
	if _, err := w.editableScene(id); err != nil {
		return err
	}
	if digest != dryDigest {
		return staleEnvelopeTiming(id)
	}
	settings := GainEnvelopes{MasterSHA256: digest, DryFrames: dryFrames, Intervals: slices.Clone(intervals)}
	slices.SortFunc(settings.Intervals, func(a, b EnvelopeInterval) int { return cmp.Compare(a.StartMS, b.StartMS) })
	if _, err := settings.frames(id, dryFrames); err != nil {
		return err
	}
	if len(intervals) == 0 {
		settings = GainEnvelopes{}
	}
	staged, err := w.editPlacementSettings(id)
	if err != nil {
		return err
	}
	if staged.current.Layered != nil {
		return InvalidEnvelope(id, "edit the layered draft with SceneMix.set_layers")
	}
	staged.current.Envelopes = settings
	w.keepPlacementSettings(id, staged)
	return nil
}

func staleEnvelopeTiming(id string) error {
	return sceneProblem(ErrStaleDryTiming, ScenePrefix+id,
		"audition the current dry edit and recheck the intervals with scene.set_envelopes using its master_sha256")
}
