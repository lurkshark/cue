package playback

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"sort"
)

type crossfade struct {
	frames int64
	curve  CrossfadeCurve
}

type sequencePart struct {
	value   Value
	start   int64
	fadeIn  crossfade
	fadeOut crossfade
}

func (p sequencePart) end() int64 { return p.start + p.value.frames }

func (p sequencePart) selection(selected frameRange) frameRange {
	return frameRange{max(0, selected.start-p.start), min(p.value.frames, selected.end-p.start)}
}

type sequenceShape struct {
	parts  []sequencePart
	repeat *repetition
	strict bool
}

type repetition struct {
	value         Value
	count, stride int64
	limit         int64 // Optional cut at the loop's requested end.
	fade          crossfade
}

func (s *sequenceShape) strictMixPCM() bool { return s.strict }

func Concat(parts []JoinPart) (Value, error) {
	if err := checkInteger("part count", int64(len(parts)), 1, math.MaxInt64); err != nil {
		return Value{}, err
	}
	sequence := &sequenceShape{parts: make([]sequencePart, 0, len(parts))}
	recipe := recipeFor("concat")
	var frames, available int64
	for i, part := range parts {
		if !part.Value.valid() {
			return Value{}, invalidValue(fmt.Sprintf("part %d value", i+1))
		}
		if err := checkInteger("gap", part.Gap, 0, math.MaxInt64-frames); err != nil {
			return Value{}, err
		}
		if err := checkInteger("overlap", part.Overlap, 0, min(available, part.Value.frames)); err != nil {
			return Value{}, err
		}
		if part.Gap != 0 && part.Overlap != 0 {
			return Value{}, fmt.Errorf("%w: overlap must be 0 when gap is positive", ErrInvalidRange)
		}
		if err := checkInteger("curve", int64(part.Curve), int64(CrossfadeEqualPower), int64(CrossfadeLinear)); err != nil {
			return Value{}, err
		}
		start := frames + part.Gap - part.Overlap
		if err := checkInteger("part frames", part.Value.frames, 0, math.MaxInt64-start); err != nil {
			return Value{}, err
		}

		fade := crossfade{part.Overlap, part.Curve}
		if fade.frames != 0 {
			sequence.parts[len(sequence.parts)-1].fadeOut = fade
		}
		if part.Value.frames != 0 {
			sequence.parts = append(sequence.parts, sequencePart{value: part.Value, start: start, fadeIn: fade})
			sequence.strict = sequence.strict || part.Value.strictMixPCM()
		}
		frames, available = start+part.Value.frames, part.Value.frames-part.Overlap
		recipe.input(part.Value)
		recipe.integer(part.Gap)
		recipe.integer(part.Overlap)
		recipe.integer(int64(part.Curve))
	}
	return recipe.value(sequence, frames), nil
}

// Repeat plays count copies, with an optional equal-power overlap in frames.
func (v Value) Repeat(count, overlap int64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	if err := checkInteger("count", count, 1, math.MaxInt64); err != nil {
		return Value{}, err
	}
	maxOverlap := v.frames
	if count > 2 {
		maxOverlap /= 2
	}
	if err := checkInteger("overlap", overlap, 0, maxOverlap); err != nil {
		return Value{}, err
	}
	stride := v.frames - overlap
	if stride != 0 {
		if err := checkInteger("count", count, 1, 1+(math.MaxInt64-v.frames)/stride); err != nil {
			return Value{}, err
		}
	}
	recipe := recipeFor("repeat")
	recipe.input(v)
	recipe.integer(count)
	recipe.integer(overlap)
	if v.frames == 0 {
		return recipe.value(silentShape{}, 0), nil
	}
	repeat := &repetition{value: v, count: count, stride: stride, fade: crossfade{frames: overlap}}
	return recipe.value(&sequenceShape{repeat: repeat, strict: v.strictMixPCM()}, v.frames+(count-1)*stride), nil
}

// Insert places material at a frame boundary, overlapping each existing neighbor.
func (v Value) Insert(at int64, material Value, overlap int64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	if !material.valid() {
		return Value{}, invalidValue("material")
	}
	if err := checkInteger("at", at, 0, v.frames); err != nil {
		return Value{}, err
	}
	limit := material.frames
	if at > 0 {
		limit = min(limit, at)
	}
	if at < v.frames {
		limit = min(limit, v.frames-at)
	}
	if at > 0 && at < v.frames {
		limit = min(limit, material.frames/2)
	}
	if v.frames == 0 {
		limit = 0
	}
	if err := checkInteger("overlap", overlap, 0, limit); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("insert")
	recipe.input(v)
	recipe.input(material)
	recipe.integer(at)
	recipe.integer(overlap)
	if material.frames == 0 {
		v.digest = sha256.Sum256(recipe)
		return v, nil
	}
	return v.splice(at, at, material, overlap, recipe)
}

// Remove deletes the half-open range and closes the resulting gap.
func (v Value) Remove(start, end int64) (Value, error) {
	if err := v.checkRange(start, end); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("remove")
	recipe.input(v)
	recipe.integer(start)
	recipe.integer(end)
	empty, _ := Silence(0)
	return v.splice(start, end, empty, 0, recipe)
}

// Replace substitutes material for the half-open range without overlaps.
func (v Value) Replace(start, end int64, material Value) (Value, error) {
	if err := v.checkRange(start, end); err != nil {
		return Value{}, err
	}
	if !material.valid() {
		return Value{}, invalidValue("material")
	}
	recipe := recipeFor("replace")
	recipe.input(v)
	recipe.input(material)
	recipe.integer(start)
	recipe.integer(end)
	return v.splice(start, end, material, 0, recipe)
}

func (v Value) splice(start, end int64, material Value, overlap int64, recipe recipeBytes) (Value, error) {
	parts := make([]JoinPart, 0, 3)
	if start > 0 {
		left, _ := v.Clip(0, start)
		parts = append(parts, JoinPart{Value: left})
	}
	if material.frames > 0 {
		part := JoinPart{Value: material}
		if len(parts) > 0 {
			part.Overlap = overlap
		}
		parts = append(parts, part)
	}
	if end < v.frames {
		right, _ := v.Clip(end, v.frames)
		parts = append(parts, JoinPart{Value: right, Overlap: overlap})
	}
	if len(parts) == 0 {
		return recipe.value(silentShape{}, 0), nil
	}
	result, err := Concat(parts)
	if err != nil {
		return Value{}, err
	}
	result.digest = sha256.Sum256(recipe)
	return result, nil
}

func (s *sequenceShape) count() int64 {
	if s.repeat != nil {
		return s.repeat.count
	}
	return int64(len(s.parts))
}

func (s *sequenceShape) first(frame int64) int64 {
	if r := s.repeat; r != nil {
		if frame < r.value.frames || r.stride == 0 {
			return 0
		}
		return min(r.count, (frame-r.value.frames)/r.stride+1)
	}
	return int64(sort.Search(len(s.parts), func(i int) bool {
		return s.parts[i].end() > frame
	}))
}

func (s *sequenceShape) part(i int64) sequencePart {
	r := s.repeat
	if r == nil {
		return s.parts[i]
	}
	part := sequencePart{value: r.value, start: i * r.stride}
	if i != 0 {
		part.fadeIn = r.fade
	}
	if i+1 < r.count {
		part.fadeOut = r.fade
	} else if r.limit != 0 {
		part.value.frames = min(part.value.frames, r.limit-part.start)
	}
	return part
}

func (s *sequenceShape) scan(session *readSession, selected frameRange) (int64, error) {
	var peak, previousSize, previousEnd int64
	for i := s.first(selected.start); i < s.count(); i++ {
		part := s.part(i)
		if part.start >= selected.end {
			break
		}
		window := part.selection(selected)
		before := session.cost - session.peakCost
		size, err := part.value.scan(session, window)
		if err != nil {
			return 0, err
		}
		peak = max(peak, size)
		if part.start < previousEnd {
			peak = max(peak, previousSize+size)
		}
		previousSize, previousEnd = size, part.end()
		// Full middle copies use the same readers and native frame cost.
		// Account for them together so preflight stays bounded for a loop.
		if r := s.repeat; r != nil && r.stride > 0 && window.start == 0 && window.end == r.value.frames {
			last := min(r.count-1, (selected.end-r.value.frames)/r.stride)
			if r.limit != 0 {
				last = min(last, r.count-2)
			}
			if last > i {
				if r.fade.frames != 0 {
					peak = max(peak, 2*size)
				}
				cost := session.cost - session.peakCost - before
				if cost > (math.MaxInt64-session.cost)/(last-i) {
					return 0, fmt.Errorf("%w: decode frame count exceeds %d", ErrInvalidRange, int64(math.MaxInt64))
				}
				session.cost += cost * (last - i)
				previousEnd = s.part(last).end()
				i = last
			}
		}
	}
	memory := readerOverhead + peak
	return memory, session.checkMemory(memory)
}

func (s *sequenceShape) open(session *readSession, selected frameRange) sampleReader {
	return &sequenceReader{sequence: s, session: session, selected: selected,
		at: selected.start, index: s.first(selected.start)}
}

func (s *sequenceShape) origins(out []Origin, frame int64) []Origin {
	for i := s.first(frame); i < s.count(); i++ {
		part := s.part(i)
		if part.start > frame {
			break
		}
		out = part.value.appendOrigins(out, frame-part.start)
	}
	return out
}

type activePart struct {
	part   sequencePart
	reader sampleReader
}

type sequenceReader struct {
	sequence  *sequenceShape
	session   *readSession
	selected  frameRange
	at, index int64
	active    [2]activePart
	count     int
}

func (r *sequenceReader) next() (stereoSample, error) {
	at := r.at
	r.at++
	if r.count > 0 && r.active[0].part.end() <= at {
		r.count--
		r.active[0], r.active[1] = r.active[1], activePart{}
	}
	for r.index < r.sequence.count() {
		part := r.sequence.part(r.index)
		if part.start > at {
			break
		}
		r.active[r.count] = activePart{part, part.value.openSamples(r.session, part.selection(r.selected))}
		r.count++
		r.index++
	}

	var result stereoSample
	for _, active := range r.active[:r.count] {
		sample, err := active.reader.next()
		if err != nil {
			return stereoSample{}, err
		}
		part := active.part
		position := at - part.start
		gain := 1.0
		if position < part.fadeIn.frames {
			gain = part.fadeIn.weight(position, true)
		} else if left := part.end() - 1 - at; left < part.fadeOut.frames {
			gain = part.fadeOut.weight(part.fadeOut.frames-1-left, false)
		}
		for ch := range result {
			result[ch] += scaleSample(sample[ch], gain)
		}
	}
	return result, nil
}

func (fade crossfade) weight(frame int64, in bool) float64 {
	position := 0.5
	if fade.frames > 1 {
		position = float64(frame) / float64(fade.frames-1)
	}
	if fade.curve == CrossfadeLinear {
		if in {
			return position
		}
		return 1 - position
	}
	if position == 0 || position == 1 {
		if in {
			return position
		}
		return 1 - position
	}
	if in {
		return math.Sin(position * (math.Pi / 2))
	}
	return math.Cos(position * (math.Pi / 2))
}

// Joins returns the transitions in the value's frame coordinates.
func (v Value) Joins() []Join {
	joins, _ := v.collectJoins(joinScan{})
	return joins
}

func (v Value) hasJoins() bool {
	switch shape := v.shape.(type) {
	case nil, silentShape:
		return false
	case *mixShape:
		return shape.hasJoins
	case interface{ hasJoins() bool }:
		return shape.hasJoins()
	default:
		return true
	}
}

type joinScan struct {
	options ReadOptions
	limited bool
	offset  int64
	depth   int
	visits  int
	joins   []Join
}

func (v Value) collectJoins(scan joinScan) ([]Join, error) {
	if err := v.scanJoins(&scan, frameRange{0, v.frames}); err != nil {
		return nil, err
	}
	slices.SortFunc(scan.joins, func(a, b Join) int {
		if order := cmp.Compare(a.Start, b.Start); order != 0 {
			return order
		}
		return cmp.Compare(a.End, b.End)
	})
	return slices.Compact(scan.joins), scan.options.check()
}

func (v Value) scanJoins(scan *joinScan, selected frameRange) error {
	if err := scan.options.check(); err != nil {
		return err
	}
	selected.end = min(selected.end, v.frames)
	if selected.start >= selected.end || !v.hasJoins() || scan.limited && selected.length() <= 1 {
		return nil
	}
	if scan.limited {
		scan.visits++
		if scan.depth == maxReadDepth || scan.visits > readMemoryLimit/64 {
			return ErrTooComplex
		}
	}
	scan.depth++
	scan.offset -= v.start
	err := v.shape.joins(scan, frameRange{v.start + selected.start, v.start + selected.end})
	scan.offset += v.start
	scan.depth--
	return err
}

func (s *joinScan) add(join Join, selected frameRange) error {
	if join.Start == join.End {
		if join.Start <= selected.start || join.Start >= selected.end {
			return nil
		}
	} else {
		if s.limited {
			return nil // Cut warnings are only for hard cuts.
		}
		join.Start, join.End = max(join.Start, selected.start), min(join.End, selected.end)
		if join.Start >= join.End {
			return nil
		}
	}
	if s.limited && len(s.joins) >= readMemoryLimit/64 {
		return ErrTooComplex
	}
	s.joins = append(s.joins, Join{join.Start + s.offset, join.End + s.offset})
	return nil
}

func (s *sequenceShape) joins(scan *joinScan, selected frameRange) error {
	if scan.limited && s.repeat != nil && s.repeat.fade.frames > 0 && !s.repeat.value.hasJoins() {
		return nil
	}
	for i := s.first(selected.start); i < s.count(); i++ {
		part := s.part(i)
		if part.start >= selected.end {
			break
		}
		if err := scan.add(Join{part.start, part.start + part.fadeIn.frames}, selected); err != nil {
			return err
		}
		if i+1 == s.count() || s.part(i+1).start > part.end() {
			if err := scan.add(Join{part.end(), part.end()}, selected); err != nil {
				return err
			}
		}
		scan.offset += part.start
		err := part.value.scanJoins(scan, part.selection(selected))
		scan.offset -= part.start
		if err != nil {
			return err
		}
	}
	return nil
}
