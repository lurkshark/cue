package playback

import (
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
)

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
	ReadOptions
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

var ErrMixOverload = errors.New("mix exceeds the signed PCM16 range")

func Mix(base Value, sounds []PlacedSound) (Value, error) {
	if !base.valid() {
		return Value{}, invalidValue("base")
	}
	scores, suppressed, frames, err := placeSounds(sounds, base.frames, ReadOptions{})
	if err != nil {
		return Value{}, err
	}
	return newMix(frames, rawMix, append(baseTracks(base, suppressed), scores...)), nil
}

func placeSounds(sounds []PlacedSound, frames int64, options ReadOptions) ([]mixTrack, []FrameInterval, int64, error) {
	tracks := make([]mixTrack, 0, len(sounds))
	var suppressed []FrameInterval
	for i, sound := range sounds {
		if err := options.check(); err != nil {
			return nil, nil, 0, err
		}
		value, err := sound.treated()
		if err != nil {
			return nil, nil, 0, fmt.Errorf("sound %d: %w", i+1, err)
		}
		if suppression := sound.SuppressBase; suppression != nil {
			if err := checkInterval("base suppression", *suppression); err != nil {
				return nil, nil, 0, fmt.Errorf("sound %d: %w", i+1, err)
			}
			suppressed = append(suppressed, *suppression)
		}
		if value.frames != 0 {
			frames = max(frames, sound.Start+value.frames)
			tracks = append(tracks, mixTrack{value: value, start: sound.Start})
		}
	}
	return tracks, suppressed, frames, nil
}

// Base segments omit the muted ranges from both decoding and source origins.
func baseTracks(base Value, suppressed []FrameInterval) []mixTrack {
	suppressed = mergeIntervals(suppressed, 0)
	var tracks []mixTrack
	var at int64
	for _, interval := range suppressed {
		if interval.Start >= base.frames {
			break
		}
		if at < interval.Start {
			part, _ := base.Clip(at, interval.Start)
			tracks = append(tracks, mixTrack{value: part, start: at})
		}
		at = min(base.frames, interval.End)
	}
	if at == 0 && base.frames > 0 {
		tracks = append(tracks, mixTrack{value: base})
	} else if at < base.frames {
		part, _ := base.Clip(at, base.frames)
		tracks = append(tracks, mixTrack{value: part, start: at})
	}
	return tracks
}

type mixEncoding uint8

const (
	rawMix mixEncoding = iota
	pcmGroup
	pcmUnscored
	pcmWhole
)

type mixTrack struct {
	value    Value
	start    int64
	order    int
	unscored bool
}

func (t mixTrack) end() int64 { return t.start + t.value.frames }

func (t mixTrack) selection(selected frameRange) frameRange {
	return frameRange{max(0, selected.start-t.start), min(t.value.frames, selected.end-t.start)}
}

type mixShape struct {
	tracks   []mixTrack // Sorted by onset; order is the original summation order.
	encoding mixEncoding
	hasJoins bool
}

func newMix(frames int64, encoding mixEncoding, tracks []mixTrack) Value {
	recipe := recipeFor("sum")
	recipe.integer(frames)
	recipe.integer(int64(encoding))
	kept := tracks[:0]
	var hasJoins bool
	for _, track := range tracks {
		if _, silent := track.value.shape.(silentShape); silent || track.value.frames == 0 {
			continue
		}
		recipe.input(track.value)
		recipe.integer(track.start)
		if track.unscored {
			recipe.integer(1)
		} else {
			recipe.integer(0)
		}
		hasJoins = hasJoins || track.value.hasJoins()
		track.order = len(kept)
		kept = append(kept, track)
	}
	slices.SortStableFunc(kept, func(a, b mixTrack) int { return cmp.Compare(a.start, b.start) })
	return recipe.value(&mixShape{tracks: kept, encoding: encoding, hasJoins: hasJoins}, frames)
}

func (s *mixShape) strictMixPCM() bool { return true }

func (s *mixShape) scan(session *readSession, selected frameRange) (int64, error) {
	var inline [2]trackMemory
	active := trackMemoryHeap(inline[:0])
	var current, peak int64
	for _, track := range s.tracks {
		if err := session.options.check(); err != nil {
			return 0, err
		}
		if track.start >= selected.end {
			break
		}
		window := track.selection(selected)
		if window.start >= window.end {
			continue
		}
		size, err := track.value.scan(session, window)
		if err != nil {
			return 0, err
		}
		if session.verifyOnly {
			continue
		}
		for len(active) != 0 && active[0].end <= track.start {
			current -= heap.Pop(&active).(trackMemory).size
		}
		// The active track slice and heap both grow with overlap. Include
		// spare capacity and the temporary copies made during growth.
		size += readerOverhead
		current += size
		peak = max(peak, current)
		if err := session.checkMemory(readerOverhead + peak); err != nil {
			return 0, err
		}
		heap.Push(&active, trackMemory{track.end(), size})
	}
	return readerOverhead + peak, nil
}

type trackMemory struct{ end, size int64 }
type trackMemoryHeap []trackMemory

func (h trackMemoryHeap) Len() int           { return len(h) }
func (h trackMemoryHeap) Less(i, j int) bool { return h[i].end < h[j].end }
func (h trackMemoryHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *trackMemoryHeap) Push(item any)     { *h = append(*h, item.(trackMemory)) }
func (h *trackMemoryHeap) Pop() any {
	last := len(*h) - 1
	item := (*h)[last]
	*h = (*h)[:last]
	return item
}

func (s *mixShape) open(session *readSession, selected frameRange) sampleReader {
	return &mixReader{shape: s, session: session, selected: selected, at: selected.start, boundary: selected.start}
}

func (s *mixShape) origins(out []Origin, at int64) []Origin {
	type trackOrigins struct {
		order   int
		origins []Origin
	}
	var tracks []trackOrigins
	for _, track := range s.tracks {
		if track.start > at {
			break
		}
		if at < track.end() {
			tracks = append(tracks, trackOrigins{track.order, track.value.appendOrigins(nil, at-track.start)})
		}
	}
	slices.SortFunc(tracks, func(a, b trackOrigins) int { return cmp.Compare(a.order, b.order) })
	for _, track := range tracks {
		out = append(out, track.origins...)
	}
	return out
}

func (s *mixShape) joins(scan *joinScan, selected frameRange) error {
	if !s.hasJoins {
		return nil
	}
	for _, track := range s.tracks {
		if track.start >= selected.end {
			break
		}
		scan.offset += track.start
		err := track.value.scanJoins(scan, track.selection(selected))
		scan.offset -= track.start
		if err != nil {
			return err
		}
	}
	return nil
}

type activeMixTrack struct {
	track  mixTrack
	reader sampleReader
}

type mixReader struct {
	shape        *mixShape
	session      *readSession
	selected     frameRange
	at, boundary int64
	nextTrack    int
	active       []activeMixTrack
}

func (r *mixReader) update() error {
	r.active = slices.DeleteFunc(r.active, func(active activeMixTrack) bool { return active.track.end() <= r.at })
	r.boundary = r.selected.end
	for r.nextTrack < len(r.shape.tracks) {
		if r.nextTrack%256 == 0 {
			if err := r.session.options.check(); err != nil {
				return err
			}
		}
		track := r.shape.tracks[r.nextTrack]
		if track.start > r.at {
			r.boundary = min(r.boundary, track.start)
			break
		}
		r.nextTrack++
		if track.end() <= r.at {
			continue
		}
		active := activeMixTrack{track, track.value.openSamples(r.session, track.selection(r.selected))}
		index := sort.Search(len(r.active), func(i int) bool { return r.active[i].track.order > track.order })
		r.active = slices.Insert(r.active, index, active)
	}
	for _, active := range r.active {
		r.boundary = min(r.boundary, active.track.end())
	}
	return nil
}

func (r *mixReader) next() (stereoSample, error) {
	if r.at == r.boundary {
		if err := r.update(); err != nil {
			return stereoSample{}, err
		}
	}
	at := r.at
	r.at++
	if len(r.active) == 0 {
		return stereoSample{}, nil
	}
	var sum, unscored stereoSample
	for i, active := range r.active {
		if i%256 == 0 {
			if err := r.session.options.check(); err != nil {
				return stereoSample{}, err
			}
		}
		frame, err := active.reader.next()
		if err != nil {
			return stereoSample{}, err
		}
		for ch, sample := range frame {
			sum[ch] += sample
			if active.track.unscored {
				unscored[ch] += sample
			}
		}
	}
	switch r.shape.encoding {
	case pcmGroup:
		for ch, sample := range sum {
			if outsidePCM16(sample) {
				return stereoSample{}, mixOverload("stem", at, ch, sample)
			}
			sum[ch] = float64(quantizePCM16(sample))
		}
	case pcmUnscored, pcmWhole:
		for ch, sample := range sum {
			if r.shape.encoding == pcmWhole && outsidePCM16(unscored[ch]) {
				return stereoSample{}, mixOverload("unscored mix", at, ch, unscored[ch])
			}
			if outsidePCM16(sample) {
				return stereoSample{}, mixOverload("stem sum", at, ch, sample)
			}
		}
	}
	return sum, nil
}

func ReadMix(value Value, start int64, dst []Frame, options ReadOptions, onOverload func(ClippedSample)) (MixLevels, error) {
	var levels MixLevels
	report := func(sample ClippedSample) {
		peak := math.Abs(sample.Sample) / 32768
		levels.Peak = max(levels.Peak, peak)
		if peak > 1 {
			levels.Overloads++
			if onOverload != nil {
				onOverload(sample)
			}
		}
	}
	err := value.readPreview(start, dst, options, previewReader{measure: report})
	return levels, err
}
