package project

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

func (r *ChangeRun) appendMixCoverage(items []ListeningCoverage, scene string, base, hasReports bool, options mix.ReadOptions) ([]ListeningCoverage, error) {
	var ids []string
	if scene != "" {
		ids = append(ids, scene)
	} else {
		scenes, err := r.Scenes(base, false)
		if err != nil {
			return nil, err
		}
		for _, s := range scenes {
			ids = append(ids, strings.TrimPrefix(s.Ref, ScenePrefix))
		}
	}
	for _, id := range ids {
		settings, committed, err := r.mixSettings(id, base)
		if err != nil {
			return nil, err
		}
		if committed.Ref == "" && settings.empty() && !hasReports {
			continue
		}
		current, err := r.resolveMixRecord(id, settings, committed, base)
		if err != nil {
			return nil, err
		}
		var covered []ReviewSpan
		if hasReports {
			covered, err = r.reuseMixListening(current, base, options)
			if err != nil {
				return nil, err
			}
			covered, err = r.programSceneListening(current, base, covered, options)
			if err != nil {
				return nil, err
			}
			if len(covered) == 0 && committed.Ref == "" && settings.empty() {
				continue
			}
			if current.Ref == "" && len(covered) > 0 {
				current.Ref = "scene:" + id + ":mix"
			}
		}
		items = append(items, summarizeMixCoverage(current, covered))
	}
	return items, nil
}

func summarizeMixCoverage(current scriptMixRecord, covered []ReviewSpan) ListeningCoverage {
	source := current.source()
	source.Stage = MixReviewStage
	return summarizeSignalCoverage(source, covered)
}

func summarizeSignalCoverage(source PlaybackSource, covered []ReviewSpan) ListeningCoverage {
	item := ListeningCoverage{Digest: source.Digest, Ref: source.Ref, Scene: source.Scene, Stage: source.Stage,
		Status: "unknown", TotalFrames: source.Frames}
	var cursor int64
	for _, span := range mergeEditSpans(covered) {
		if cursor < span.StartFrame {
			item.remaining = append(item.remaining, playbackRange(cursor, span.StartFrame, source.SampleRate))
		}
		item.heard = append(item.heard, playbackRange(span.StartFrame, span.EndFrame, source.SampleRate))
		item.CoveredFrames += span.EndFrame - span.StartFrame
		cursor = span.EndFrame
	}
	if cursor < source.Frames {
		item.remaining = append(item.remaining, playbackRange(cursor, source.Frames, source.SampleRate))
	}
	if len(item.remaining) != 0 {
		item.FirstUnheard = &item.remaining[0]
	}
	if item.FirstUnheard == nil && source.Frames > 0 {
		item.Status = "complete"
	} else if item.CoveredFrames != 0 {
		item.Status = "partial"
	}
	return item
}

type heardMix struct {
	record scriptMixRecord
	spans  []ReviewSpan
	joins  []editSignalSpan
}

func (c *catalogTx) heardMixes(scene string) ([]heardMix, error) {
	if exists, err := c.hasScriptMixes(); err != nil || !exists {
		return nil, err
	}
	rows, err := c.Query(`SELECT m.ref, m.revision, m.body, r.start_frame, r.end_frame
		FROM script_scene_mixes m JOIN listening_ranges r ON r.ref = m.ref
		JOIN listening_reports h ON h.id = r.report_id
		WHERE m.scene_id = ? AND r.stage = ? AND h.withdrawn_reason IS NULL
		ORDER BY m.position, r.start_frame, r.end_frame`, scene, MixReviewStage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var heard []heardMix
	for rows.Next() {
		var ref, revision string
		var body []byte
		var span ReviewSpan
		if err := rows.Scan(&ref, &revision, &body, &span.StartFrame, &span.EndFrame); err != nil {
			return nil, err
		}
		if len(heard) == 0 || heard[len(heard)-1].record.Ref != ref {
			record := scriptMixRecord{Ref: ref, Scene: scene, Revision: revision}
			if err := json.Unmarshal(body, &record); err != nil {
				return nil, err
			}
			heard = append(heard, heardMix{record: record})
		}
		item := &heard[len(heard)-1]
		span.StartFrame, span.EndFrame = max(0, span.StartFrame), min(item.record.Frames, span.EndFrame)
		if span.StartFrame < span.EndFrame {
			item.spans = append(item.spans, span)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range heard {
		heard[i].spans = mergeEditSpans(heard[i].spans)
	}
	return heard, nil
}

func (r *ChangeRun) reuseMixListening(current scriptMixRecord, base bool, options mix.ReadOptions) ([]ReviewSpan, error) {
	heard, err := r.base.tx.heardMixes(current.Scene)
	if err != nil || len(heard) == 0 || len(current.Dry) == 0 {
		return nil, err
	}
	currentSignals, err := current.signals()
	if err != nil {
		return nil, err
	}
	known := make(map[string][]ReviewSpan)
	var covered []ReviewSpan
	for i := range heard {
		old := &heard[i]
		if old.record.Ref == current.Ref {
			covered = append(covered, old.spans...)
			continue
		}
		spans, err := old.record.signals()
		if err != nil {
			return nil, err
		}
		old.joins = signalJoins(spans)
		ranges := old.spans
		for _, span := range spans {
			i, _ := slices.BinarySearchFunc(ranges, span.StartFrame, func(r ReviewSpan, at int64) int {
				if r.EndFrame <= at {
					return -1
				}
				return 1
			})
			for _, portion := range ranges[i:] {
				if portion.StartFrame >= span.EndFrame {
					break
				}
				first, last := max(span.StartFrame, portion.StartFrame), min(span.EndFrame, portion.EndFrame)
				key := span.Key
				known[key] = append(known[key], ReviewSpan{span.At + first - span.StartFrame, span.At + last - span.StartFrame})
			}
		}
	}
	for key, spans := range known {
		known[key] = mergeEditSpans(spans)
	}
	for _, span := range currentSignals {
		first, last := span.At, span.At+span.EndFrame-span.StartFrame
		for _, part := range known[span.Key] {
			if from, to := max(first, part.StartFrame), min(last, part.EndFrame); from < to {
				covered = append(covered, ReviewSpan{span.StartFrame + from - first, span.StartFrame + to - first})
			}
		}
	}
	return r.reuseMatchingMixSamples(current, signalJoins(currentSignals), heard, covered, base, options)
}

func (record scriptMixRecord) signals() ([]editSignalSpan, error) {
	return record.mapSignals(false, allSignalCuts)
}

func (record scriptMixRecord) mapSignals(plainSilence bool, joins signalCuts) ([]editSignalSpan, error) {
	if len(record.Dry) == 0 {
		return nil, nil
	}
	dry, err := record.dryShape()
	if err != nil {
		return nil, err
	}
	// The concat added by dryShape lays out scene gaps. The dialogue's
	// own edits supply the joins used for listening coverage.
	if joins == allSignalCuts && len(record.Settings.Gaps) != 0 {
		joins = dialogueSignalCuts
	}
	base, err := recipeSignalSpans(dry, joins)
	if err != nil {
		return nil, err
	}
	if record.Layered {
		base = slices.DeleteFunc(base, func(span editSignalSpan) bool { return span.Key == "silence" })
	}
	for i, span := range base {
		if !plainSilence && span.Key == "silence" {
			var before, after string
			if i > 0 {
				left := base[i-1]
				before = fingerprint(left.Key, left.At+left.EndFrame-left.StartFrame)
			}
			if i+1 < len(base) {
				right := base[i+1]
				after = fingerprint(right.Key, right.At)
			}
			base[i].Key = fingerprint("dry-gap", before, after, span.EndFrame-span.StartFrame)
		}
	}
	for _, e := range record.Settings.Envelopes {
		if e.GainDB == 0 {
			continue
		}
		start, end := e.frameBounds(dry.Frames)
		end = min(end, dry.Frames)
		if end <= start {
			continue
		}
		in := min(end-start, media.FrameAtMS(e.FadeInMS, mix.WorkingRate))
		out := min(end-start-in, media.FrameAtMS(e.FadeOutMS, mix.WorkingRate))
		base = signalTreatment(base, start, start+in, fingerprint("envelope-in", in, e.GainDB), true)
		base = signalTreatment(base, start+in, end-out, fingerprint("gain", e.GainDB), false)
		base = signalTreatment(base, end-out, end, fingerprint("envelope-out", out, e.GainDB), true)
	}
	var placed []editSignalSpan
	var duckClock string
	for _, p := range record.Settings.Placements {
		if !p.HasTiming {
			continue
		}
		if p.ReplaceMS > 0 {
			base = withoutSignal(base, p.StartFrame, p.StartFrame+media.FrameAtMS(p.ReplaceMS, mix.WorkingRate))
		}
		key := fingerprint(p.DryDigest, mix.WorkingRate, p.SourceEnd)
		if record.Layered {
			key = fingerprint(key, p.Layer.Until.Kind != "", p.Layer.CrossfadeMS, p.Layer.NormalizePeak,
				p.DirectEndFrame-p.StartFrame, p.EndFrame-p.StartFrame)
			if p.Layer.DuckDB != 0 {
				if duckClock == "" {
					duckClock = fingerprint(record.Dry, record.Settings.Gaps, record.Settings.Envelopes)
				}
				key = fingerprint(key, p.Layer.DuckDB, duckClock, p.StartFrame)
			}
		}
		parts := []editSignalSpan{{ReviewSpan: ReviewSpan{p.StartFrame, p.EndFrame}, Key: key, At: p.SourceStart}}
		if p.GainDB != 0 {
			parts = signalTreatment(parts, p.StartFrame, p.EndFrame, fingerprint("gain", p.GainDB), false)
		}
		if p.Pan != 0 {
			parts = signalTreatment(parts, p.StartFrame, p.EndFrame, fingerprint("pan", p.Pan), false)
		}
		in := media.FrameAtMS(p.Treatment.FadeInMS, mix.WorkingRate)
		out := media.FrameAtMS(p.Treatment.FadeOutMS, mix.WorkingRate)
		if record.Layered && p.Layer.TailFrames != 0 && in+out != 0 {
			// Fades change both the direct samples and the delayed returns.
			parts = signalTreatment(parts, p.StartFrame, p.EndFrame, fingerprint("fades-with-reflections", in, out), true)
		} else {
			parts = signalTreatment(parts, p.StartFrame, p.StartFrame+in, fingerprint("fade-in", in), true)
			parts = signalTreatment(parts, p.EndFrame-out, p.EndFrame, fingerprint("fade-out", out), true)
		}
		placed = append(placed, parts...)
	}
	mixed := combineSignals(append(base, placed...))
	var result []editSignalSpan
	var cursor int64
	var previous editSignalSpan
	for _, span := range mixed {
		if cursor < span.StartFrame {
			result = append(result, issueMixGap(cursor, span.StartFrame, previous, span, plainSilence))
		}
		result = append(result, span)
		previous, cursor = span, span.EndFrame
	}
	if cursor < record.Frames {
		result = append(result, issueMixGap(cursor, record.Frames, previous, editSignalSpan{}, plainSilence))
	}
	return result, nil
}

func issueMixGap(start, end int64, before, after editSignalSpan, plain bool) editSignalSpan {
	if plain {
		return editSignalSpan{ReviewSpan: ReviewSpan{start, end}, Key: "silence"}
	}
	return mixGap(start, end, before, after)
}

func mixGap(start, end int64, before, after editSignalSpan) editSignalSpan {
	return editSignalSpan{ReviewSpan: ReviewSpan{start, end},
		Key: fingerprint("mix-gap", end-start, before.Key, before.At+before.EndFrame-before.StartFrame, after.Key, after.At)}
}

func withoutSignal(spans []editSignalSpan, start, end int64) []editSignalSpan {
	var result []editSignalSpan
	for _, span := range spans {
		if span.StartFrame < start {
			result = append(result, signalWindow(span, span.StartFrame, min(start, span.EndFrame)))
		}
		if span.EndFrame > end {
			result = append(result, signalWindow(span, max(end, span.StartFrame), span.EndFrame))
		}
	}
	return result
}

// The signal description proves most coverage without reading PCM. Compare
// remaining windows on the same clock or aligned to the same source frames,
// so a setting change that cancels in the sum can retain its exact coverage.
func (r *ChangeRun) reuseMatchingMixSamples(current scriptMixRecord, joins []editSignalSpan, heard []heardMix, covered []ReviewSpan, base bool, options mix.ReadOptions) ([]ReviewSpan, error) {
	unheard := unheardMixSpans(current.Frames, covered)
	if len(unheard) == 0 {
		return covered, nil
	}
	mapping, err := current.dryPositions()
	if err != nil {
		return nil, err
	}
	var after ScriptAudio
	for _, old := range heard {
		if err := r.base.tx.ctx.Err(); err != nil {
			return nil, err
		}
		if old.record.Ref == current.Ref || len(old.spans) == 0 {
			continue
		}
		alignments, err := old.record.alignMix(mapping, current.Frames)
		if err != nil {
			return nil, err
		}
		windows := mixComparisonWindows(alignments, unheard, old.spans, old.joins, joins)
		if len(windows) == 0 {
			continue
		}
		before, err := old.record.openWithOptions(r.storage.openEditSource, options)
		if err != nil {
			if errors.Is(err, ErrStaleAudio) {
				continue
			}
			return nil, err
		}
		if after.Value.Frames() == 0 {
			after, err = current.openWithOptions(func(asset audioAsset) (ScriptAudio, error) {
				if !base && r.audioStages[asset.name()] != "" {
					return r.storedAudio(options.Context, asset, AudioOrigin{Kind: "edit"}, false)
				}
				return r.storage.openEditSource(asset)
			}, options)
			if err != nil {
				return nil, err
			}
		}
		for _, w := range windows {
			var matches []ReviewSpan
			matches, err = equalMixFrames(before.Value, after.Value, w, options)
			if err != nil {
				return nil, err
			}
			covered = append(covered, matches...)
		}
		unheard = unheardMixSpans(current.Frames, covered)
		if len(unheard) == 0 {
			break
		}
	}
	return covered, nil
}

func unheardMixSpans(frames int64, covered []ReviewSpan) []ReviewSpan {
	var result []ReviewSpan
	var at int64
	for _, span := range mergeEditSpans(slices.Clone(covered)) {
		if at < span.StartFrame {
			result = append(result, ReviewSpan{at, span.StartFrame})
		}
		at = span.EndFrame
	}
	if at < frames {
		result = append(result, ReviewSpan{at, frames})
	}
	return result
}

func (record scriptMixRecord) dryPositions() ([]EditMapSpan, error) {
	if len(record.Dry) == 0 {
		return nil, nil
	}
	shape, err := record.dryShape()
	if err != nil {
		return nil, err
	}
	mapping, err := shape.TimeMap()
	return mapping.Spans, err
}

type mixAlignment struct {
	ReviewSpan
	offset int64 // Add to a frame on the new clock to get its old position.
}

func (record scriptMixRecord) alignMix(current []EditMapSpan, frames int64) ([]mixAlignment, error) {
	mapping, err := record.dryPositions()
	if err != nil {
		return nil, err
	}
	alignments := []mixAlignment{{ReviewSpan{0, min(record.Frames, frames)}, 0}}
	sources := make(map[string][]EditMapSpan)
	for _, span := range mapping {
		if span.Source != "" {
			sources[span.Source] = append(sources[span.Source], span)
		}
	}
	var compared int
	for _, span := range current {
		oldSpans := sources[span.Source]
		if len(oldSpans) > editMapWorkLimit-compared {
			return nil, ErrEditMapSize
		}
		compared += len(oldSpans)
		for _, old := range oldSpans {
			offset := old.ResultStart - old.workStart - span.ResultStart + span.workStart
			first, last := max(span.workStart, old.workStart), min(span.workEnd, old.workEnd)
			if first < last && offset != 0 {
				at := span.ResultStart - span.workStart
				alignments = append(alignments, mixAlignment{ReviewSpan{at + first, at + last}, offset})
			}
		}
	}
	return alignments, nil
}

func signalJoins(signals []editSignalSpan) []editSignalSpan {
	var joins []editSignalSpan
	for _, span := range signals {
		if span.join != "" {
			joins = append(joins, span)
		}
	}
	return joins
}

func mixComparisonWindows(alignments []mixAlignment, unheard, heard []ReviewSpan, beforeJoins, afterJoins []editSignalSpan) []mixAlignment {
	var windows []mixAlignment
	endingAfter := func(spans []ReviewSpan, first int64) []ReviewSpan {
		index, _ := slices.BinarySearchFunc(spans, first, func(span ReviewSpan, frame int64) int {
			if span.EndFrame <= frame {
				return -1
			}
			return 1
		})
		return spans[index:]
	}
	for _, alignment := range alignments {
		for _, missing := range endingAfter(unheard, alignment.StartFrame) {
			if missing.StartFrame >= alignment.EndFrame {
				break
			}
			start, end := max(missing.StartFrame, alignment.StartFrame), min(missing.EndFrame, alignment.EndFrame)
			for _, old := range endingAfter(heard, start+alignment.offset) {
				if old.StartFrame >= end+alignment.offset {
					break
				}
				first, last := max(start, old.StartFrame-alignment.offset), min(end, old.EndFrame-alignment.offset)
				if first < last {
					window := mixAlignment{ReviewSpan{first, last}, alignment.offset}
					windows = appendMixComparisonWindow(windows, window, beforeJoins, afterJoins)
				}
			}
		}
	}
	return windows
}

func appendMixComparisonWindow(windows []mixAlignment, window mixAlignment, before, after []editSignalSpan) []mixAlignment {
	// Equal samples cannot show that someone heard the current edit's join.
	// Compare those frames only when the old report covers the same join.
	byFrame := func(span editSignalSpan, frame int64) int { return cmp.Compare(span.StartFrame, frame) }
	index, _ := slices.BinarySearchFunc(after, window.StartFrame, byFrame)
	start := window.StartFrame
	for _, join := range after[index:] {
		if join.StartFrame >= window.EndFrame {
			break
		}
		old, found := slices.BinarySearchFunc(before, join.StartFrame+window.offset, byFrame)
		if found && before[old].join == join.join {
			continue
		}
		if start < join.StartFrame {
			windows = append(windows, mixAlignment{ReviewSpan{start, join.StartFrame}, window.offset})
		}
		start = join.EndFrame
	}
	if start < window.EndFrame {
		windows = append(windows, mixAlignment{ReviewSpan{start, window.EndFrame}, window.offset})
	}
	return windows
}

func equalMixFrames(before, after mix.Value, w mixAlignment, options mix.ReadOptions) ([]ReviewSpan, error) {
	const block = 4096
	b := make([]mix.Frame, min(block, w.EndFrame-w.StartFrame))
	a := make([]mix.Frame, len(b))
	var matches []ReviewSpan
	start := int64(-1)
	for at := w.StartFrame; at < w.EndFrame; {
		n := min(int64(len(b)), w.EndFrame-at)
		left, err := mix.ReadMix(before, at+w.offset, b[:n], options, nil)
		if err != nil {
			return nil, err
		}
		right, err := mix.ReadMix(after, at, a[:n], options, nil)
		if err != nil {
			return nil, err
		}
		for i := int64(0); i < n; i++ {
			equal := left.Overloads == 0 && right.Overloads == 0 && b[i] == a[i]
			if equal && start < 0 {
				start = at + i
			}
			if !equal && start >= 0 {
				matches = append(matches, ReviewSpan{start, at + i})
				start = -1
			}
		}
		at += n
	}
	if start >= 0 {
		matches = append(matches, ReviewSpan{start, w.EndFrame})
	}
	return matches, nil
}
