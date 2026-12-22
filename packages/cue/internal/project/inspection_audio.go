package project

import (
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func (v *Inspection) TakeAudio(take Take, check func() error) (media.Audio, error) {
	file, err := v.project.OpenTakeOriginal(take)
	if err != nil {
		return media.Audio{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	defer file.Close()
	value, err := media.ReadWorkingAudio(file, take.Ref, take.ProbeResult, check)
	if err != nil {
		return media.Audio{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	return value, nil
}
