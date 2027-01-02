package playback

import "fmt"

func Stems(base Value, groups []StemGroup, options StemOptions) (StemSet, error) {
	if err := options.check(); err != nil {
		return StemSet{}, err
	}
	if !base.valid() {
		return StemSet{}, invalidValue("base")
	}
	names := make(map[string]bool, len(groups))
	for _, group := range groups {
		if err := options.check(); err != nil {
			return StemSet{}, err
		}
		if group.Name == "" || names[group.Name] {
			return StemSet{}, fmt.Errorf("%w: stem group names must be nonempty and unique, got %q", ErrInvalidRange, group.Name)
		}
		names[group.Name] = true
	}
	if !names[options.BaseGroup] {
		return StemSet{}, fmt.Errorf("%w: base group %q is not a named stem group", ErrInvalidRange, options.BaseGroup)
	}
	unscoredNames := make(map[string]bool, len(options.UnscoredGroups))
	for _, name := range options.UnscoredGroups {
		if err := options.check(); err != nil {
			return StemSet{}, err
		}
		if !names[name] || unscoredNames[name] {
			return StemSet{}, fmt.Errorf("%w: unscored group %q must name a distinct stem group", ErrInvalidRange, name)
		}
		unscoredNames[name] = true
	}

	var suppressed []FrameInterval
	frames := base.frames
	placements := make([][]mixTrack, len(groups))
	for i, group := range groups {
		tracks, intervals, extent, err := placeSounds(group.Sounds, frames, options.ReadOptions)
		if err != nil {
			return StemSet{}, fmt.Errorf("stem %q: %w", group.Name, err)
		}
		placements[i] = tracks
		suppressed = append(suppressed, intervals...)
		frames = extent
	}

	stems := StemSet{Groups: make(map[string]Value, len(groups))}
	whole := make([]mixTrack, 0, len(groups))
	unscored := make([]mixTrack, 0, len(options.UnscoredGroups))
	for i, group := range groups {
		if err := options.check(); err != nil {
			return StemSet{}, err
		}
		tracks := placements[i]
		if group.Name == options.BaseGroup {
			tracks = append(baseTracks(base, suppressed), tracks...)
		}
		stem := newMix(frames, pcmGroup, tracks)
		stems.Groups[group.Name] = stem
		if len(stem.shape.(*mixShape).tracks) == 0 {
			continue
		}
		track := mixTrack{value: stem, unscored: unscoredNames[group.Name]}
		whole = append(whole, track)
		if track.unscored {
			unscored = append(unscored, mixTrack{value: stem})
		}
	}
	stems.Unscored = newMix(frames, pcmUnscored, unscored)
	stems.Whole = newMix(frames, pcmWhole, whole)
	if err := options.check(); err != nil {
		return StemSet{}, err
	}
	return stems, nil
}
