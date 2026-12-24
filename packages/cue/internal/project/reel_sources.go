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
	return p.ReadReviewExcerpt(rawReviewSource(take), bounds)
}

func (p *Project) BatchSources(refs []string) (Identity, map[string]ReviewSource, error) {
	identity, takes, err := p.ReelTakes(refs)
	if err != nil {
		return Identity{}, nil, err
	}
	sources := make(map[string]ReviewSource, len(takes))
	for ref, take := range takes {
		sources[ref] = rawReviewSource(take)
	}
	return identity, sources, nil
}

func (p *Project) ReadReviewExcerpt(source ReviewSource, bounds func(int64) (int64, int64)) (media.Window, error) {
	file, err := p.OpenReviewSource(source)
	if err != nil {
		return media.Window{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, source.Ref, bounds)
	if err != nil {
		return media.Window{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	if window.Digest != source.Digest || window.SampleRate != source.SampleRate || window.Frames != source.Frames ||
		window.Channels != source.Channels {
		return media.Window{}, ErrReviewSource
	}
	return window, nil
}
