package project

import (
	"fmt"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// ReelTakes resolves all project selectors against one catalog snapshot.
func (p *Project) ReelTakes(refs []string) (Identity, map[string]Take, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	takes := make(map[string]Take, len(refs))
	for _, ref := range refs {
		if _, found := takes[ref]; found {
			continue
		}
		take, err := tx.requireTake(ref)
		if err != nil {
			return Identity{}, nil, err
		}
		takes[ref] = take
	}
	identity, err := tx.identity(p.initial)
	return identity, takes, err
}

func (p *Project) ReadTakeExcerpt(take Take, bounds func(int64) (int64, int64)) (media.Window, error) {
	file, err := p.OpenTakeOriginal(take)
	if err != nil {
		return media.Window{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, take.Ref, bounds)
	if err != nil {
		return media.Window{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	if window.Digest != take.Digest || window.SampleRate != take.SampleRate || window.Frames != take.Frames {
		return media.Window{}, ErrReviewSource
	}
	return window, nil
}
