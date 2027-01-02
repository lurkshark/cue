package project

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// A signal span pairs a presentation-independent description with its
// position on that signal's own clock. The same source interval can be
// matched even after it moves to a different position in the edit.
type editSignalSpan struct {
	ReviewSpan
	Key string
	At  int64
	// A join identifies the hard edits at this frame independently of the mix.
	join string
}

func signalWindow(span editSignalSpan, start, end int64) editSignalSpan {
	span.At += start - span.StartFrame
	span.ReviewSpan = ReviewSpan{start, end}
	return span
}

func appendSignal(spans []editSignalSpan, span editSignalSpan) []editSignalSpan {
	if len(spans) != 0 {
		last := &spans[len(spans)-1]
		if last.EndFrame == span.StartFrame && last.Key == span.Key && last.join == "" && span.join == "" && last.At+last.EndFrame-last.StartFrame == span.At {
			last.EndFrame = span.EndFrame
			return spans
		}
	}
	return append(spans, span)
}

func signalTreatment(spans []editSignalSpan, start, end int64, key string, moving bool) []editSignalSpan {
	if start >= end {
		return spans
	}
	result := make([]editSignalSpan, 0, len(spans))
	for _, span := range spans {
		from, to := max(span.StartFrame, start), min(span.EndFrame, end)
		if from >= to {
			result = append(result, span)
			continue
		}
		if span.StartFrame < from {
			result = append(result, signalWindow(span, span.StartFrame, from))
		}
		part := signalWindow(span, from, to)
		var phase int64
		if moving {
			phase = from - start - part.At
		}
		part.Key = fingerprint(part.Key, key, phase)
		result = appendSignal(result, part)
		if to < span.EndFrame {
			result = append(result, signalWindow(span, to, span.EndFrame))
		}
	}
	return result
}

func signalTreatmentOf(r *AudioRecipe, spans []editSignalSpan) []editSignalSpan {
	t, n := r.Times, r.Numbers
	switch r.Operation {
	case "envelope":
		if n["gain_db"] == 0 {
			return spans
		}
		start, end, fade := t["start_ms"], t["end_ms"], t["fade_ms"]
		spans = signalTreatment(spans, start, start+fade, fingerprint("envelope-in", fade, n["gain_db"]), true)
		spans = signalTreatment(spans, start+fade, end-fade, fingerprint("gain", n["gain_db"]), false)
		return signalTreatment(spans, end-fade, end, fingerprint("envelope-out", fade, n["gain_db"]), true)
	case "fade":
		in, out := t["in_ms"], t["out_ms"]
		spans = signalTreatment(spans, 0, in, fingerprint("fade-in", in), true)
		return signalTreatment(spans, r.Frames-out, r.Frames, fingerprint("fade-out", out), true)
	case "gain":
		if n["db"] != 0 {
			return signalTreatment(spans, 0, r.Frames, fingerprint("gain", n["db"]), false)
		}
	case "width":
		if n["amount"] != 1 {
			return signalTreatment(spans, 0, r.Frames, fingerprint("width", n["amount"]), false)
		}
	case "pan":
		start, end := n["position"], n["position"]
		if finish, exists := n["end"]; exists {
			end = finish
		}
		if start != end {
			return signalTreatment(spans, 0, r.Frames, fingerprint("moving-pan", start, end, r.Frames), true)
		}
		if start != 0 {
			return signalTreatment(spans, 0, r.Frames, fingerprint("pan", start), false)
		}
	case "lowpass", "highpass":
		// A filter carries state from earlier input. Match it only if
		// the entire filter input and the filter settings match.
		recipe, _ := r.saved()
		filtered := editSignalSpan{ReviewSpan: signalExtent(spans), Key: fingerprint(recipe), At: spans[0].StartFrame}
		var result []editSignalSpan
		start := filtered.StartFrame
		for _, span := range spans {
			if span.join == "" {
				continue
			}
			if start < span.StartFrame {
				result = append(result, signalWindow(filtered, start, span.StartFrame))
			}
			part := signalWindow(filtered, span.StartFrame, span.EndFrame)
			part.join = span.join
			result = append(result, part)
			start = span.EndFrame
		}
		if start < filtered.EndFrame {
			result = append(result, signalWindow(filtered, start, filtered.EndFrame))
		}
		return result
	}
	return spans
}

func signalExtent(spans []editSignalSpan) ReviewSpan {
	return ReviewSpan{spans[0].StartFrame, spans[len(spans)-1].EndFrame}
}

type signalEvent struct {
	at     int64
	index  int
	begins bool
}

func combineSignals(spans []editSignalSpan) []editSignalSpan {
	events := make([]signalEvent, 0, len(spans)*2)
	for i, span := range spans {
		events = append(events, signalEvent{span.StartFrame, i, true}, signalEvent{span.EndFrame, i, false})
	}
	slices.SortFunc(events, func(a, b signalEvent) int { return cmp.Compare(a.at, b.at) })
	var result []editSignalSpan
	active := make([]int, 0, 2)
	for i := 0; i < len(events); {
		at := events[i].at
		for i < len(events) && events[i].at == at {
			e := events[i]
			if e.begins {
				active = append(active, e.index)
			} else if old := slices.Index(active, e.index); old >= 0 {
				active = slices.Delete(active, old, old+1)
			}
			i++
		}
		if i == len(events) || len(active) == 0 {
			continue
		}
		to := events[i].at
		slices.Sort(active)
		part := signalWindow(spans[active[0]], at, to)
		if len(active) > 1 {
			type contribution struct {
				Key    string
				Offset int64
			}
			keys := make([]contribution, 0, len(active))
			for _, index := range active {
				span := spans[index]
				keys = append(keys, contribution{span.Key, span.At + at - span.StartFrame - part.At})
				if index != active[0] && span.join != "" {
					if part.join == "" {
						part.join = span.join
					} else {
						part.join = fingerprint(part.join, span.join)
					}
				}
			}
			part.Key = fingerprint("overlap", keys)
		}
		result = appendSignal(result, part)
	}
	return result
}

func markSignalCuts(spans []editSignalSpan, cuts []int64) []editSignalSpan {
	if len(cuts) == 0 {
		return spans
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	var result []editSignalSpan
	for i, span := range spans {
		// The two neighboring samples encode a hard join, separately
		// from coverage of the source material on either side.
		if i > 0 {
			cut := span.StartFrame
			_, found := slices.BinarySearch(cuts, cut)
			left := spans[i-1]
			if found && left.EndFrame == cut {
				leftAt := left.At + left.EndFrame - left.StartFrame - 1
				if left.Key != span.Key || leftAt+1 != span.At {
					key := fingerprint("cut", left.Key, leftAt, span.Key, span.At)
					if len(result) != 0 {
						last := result[len(result)-1]
						join := fingerprint(last.join, key, 0)
						if last.EndFrame > last.StartFrame+1 {
							last.EndFrame--
							result[len(result)-1] = last
							result = append(result, editSignalSpan{ReviewSpan: ReviewSpan{cut - 1, cut}, Key: key, join: join})
						} else {
							result[len(result)-1].Key = fingerprint(last.Key, key)
							result[len(result)-1].At = 0
							result[len(result)-1].join = join
						}
					}
					right := editSignalSpan{ReviewSpan: ReviewSpan{cut, cut + 1}, Key: key, At: 1, join: fingerprint(span.join, key, 1)}
					result = append(result, right)
					span = signalWindow(span, cut+1, span.EndFrame)
				}
			}
		}
		if span.StartFrame < span.EndFrame {
			result = appendSignal(result, span)
		}
	}
	return result
}

func recipeSignals(recipe *AudioRecipe) ([]editSignalSpan, error) {
	return recipeSignalSpans(recipe, allSignalCuts)
}

type signalCuts int

const (
	allSignalCuts signalCuts = iota
	dialogueSignalCuts
	noSignalCuts
)

func recipeSignalSpans(recipe *AudioRecipe, joins signalCuts) ([]editSignalSpan, error) {
	remaining := editMapWorkLimit
	var scan func(*AudioRecipe, int64, int64) ([]editSignalSpan, error)
	scan = func(r *AudioRecipe, start, end int64) ([]editSignalSpan, error) {
		remaining--
		if remaining < 0 {
			return nil, ErrEditMapSize
		}
		if start >= end {
			return nil, nil
		}
		if r == nil || r.Operation == "silence" {
			return []editSignalSpan{{ReviewSpan: ReviewSpan{start, end}, Key: "silence", At: start}}, nil
		}
		if r.Operation == "source" {
			key := fingerprint(r.Asset.Digest, r.Rate, r.SourceFrames)
			return []editSignalSpan{{ReviewSpan: ReviewSpan{start, end}, Key: key, At: start}}, nil
		}
		var all []editSignalSpan
		var cuts []int64
		err := r.windows(start, end, func(w recipeWindow) error {
			from, to := max(start, w.start), min(end, w.start+w.frames)
			parts, err := scan(w.input, from-w.start+w.offset, to-w.start+w.offset)
			if err != nil {
				return err
			}
			for i := range parts {
				parts[i].StartFrame += w.start - w.offset
				parts[i].EndFrame += w.start - w.offset
			}
			if w.fadeIn != 0 {
				parts = signalTreatment(parts, w.start, w.start+w.fadeIn, fingerprint("crossfade-in", w.fadeIn), true)
			}
			if w.fadeOut != 0 {
				last := w.start + w.frames
				parts = signalTreatment(parts, last-w.fadeOut, last, fingerprint("crossfade-out", w.fadeOut), true)
			}
			switch r.Operation {
			case "concat", "remove", "insert", "replace", "repeat":
				if w.fadeIn == 0 && w.start > start && w.start < end {
					cuts = append(cuts, w.start)
				}
			case "reflections":
				if tap := w.reflection; tap != nil {
					key := fingerprint("reflection", tap.Gain, tap.Pan, tap.Lowpass)
					if tap.Lowpass != nil {
						recipe, _ := w.input.saved()
						key = fingerprint(key, recipe)
					}
					parts = signalTreatment(parts, w.start, w.start+w.frames, key, tap.Lowpass != nil)
				}
			}
			all = append(all, parts...)
			return nil
		})
		if err != nil || len(all) == 0 {
			return all, err
		}
		result := combineSignals(all)
		if len(result) == 0 {
			return result, nil
		}
		if joins == allSignalCuts || joins == dialogueSignalCuts && r != recipe {
			result = markSignalCuts(result, cuts)
		}
		return signalTreatmentOf(r, result), nil
	}
	return scan(recipe, 0, recipe.Frames)
}

func (c *catalogTx) editHeardRanges(ref string) (map[string][]ReviewSpan, error) {
	result := make(map[string][]ReviewSpan)
	rows, err := c.Query(`SELECT digest, start_frame, end_frame FROM listening_ranges
		JOIN listening_reports ON listening_reports.id = listening_ranges.report_id
		WHERE ref = ? AND stage = ? AND withdrawn_reason IS NULL ORDER BY start_frame, end_frame`, ref, EditReviewStage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var digest string
		var span ReviewSpan
		if err := rows.Scan(&digest, &span.StartFrame, &span.EndFrame); err != nil {
			return nil, err
		}
		result[digest] = append(result[digest], span)
	}
	return result, rows.Err()
}

func (c *catalogTx) historicalEditRecipes(scene string, heard map[string][]ReviewSpan) (map[string]savedRecipe, error) {
	recipes := make(map[string]savedRecipe)
	if len(heard) == 0 {
		return recipes, nil
	}
	rows, err := c.Query(`SELECT digest, recipe FROM script_performance_edits WHERE scene_id = ? AND frames > 0`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var digest string
		var data []byte
		if err := rows.Scan(&digest, &data); err != nil {
			return nil, err
		}
		if _, needed := heard[digest]; needed {
			var recipe savedRecipe
			if err := json.Unmarshal(data, &recipe); err != nil {
				return nil, err
			}
			recipes[digest] = recipe
		}
	}
	return recipes, rows.Err()
}

func mergeEditSpans(spans []ReviewSpan) []ReviewSpan {
	slices.SortFunc(spans, func(a, b ReviewSpan) int { return cmp.Compare(a.StartFrame, b.StartFrame) })
	merged := spans[:0]
	for _, span := range spans {
		if len(merged) == 0 || span.StartFrame > merged[len(merged)-1].EndFrame {
			merged = append(merged, span)
		} else {
			merged[len(merged)-1].EndFrame = max(merged[len(merged)-1].EndFrame, span.EndFrame)
		}
	}
	return merged
}

func (r *ChangeRun) sceneEditCoverage(scene string, base, hasReports bool) (*ListeningCoverage, error) {
	selected, err := r.takeSelection(scene, performanceJob, base)
	if err != nil || selected == "" {
		return nil, err
	}
	record, staged, err := r.activeScriptEdit(scene, selected, base)
	if err != nil || (staged == nil && record.Frames == 0) {
		return nil, err
	}
	if staged != nil {
		record = scriptEditRecord{key: scene, ScriptEditRevision: ScriptEditRevision{Scene: ScenePrefix + scene},
			savedPerformanceEdit: savedPerformanceEdit{Frames: staged.Value.Frames(), Digest: staged.Value.RecipeDigest()}}
	}
	current := record.source()

	var covered []ReviewSpan
	if hasReports {
		heard, err := r.base.tx.editHeardRanges(current.Ref)
		if err != nil {
			return nil, err
		}
		covered = append(covered, heard[current.Digest]...)
		delete(heard, current.Digest)
		if len(heard) != 0 {
			var recipe *AudioRecipe
			if staged != nil {
				recipe = staged.Recipe
			} else {
				recipe, err = record.Recipe.shape()
				if err != nil {
					return nil, err
				}
			}
			mapped, err := r.base.tx.reuseEditListening(scene, recipe, heard)
			if err != nil {
				return nil, err
			}
			covered = append(covered, mapped...)
		}
	}
	item := summarizeSignalCoverage(current, covered)
	return &item, nil
}

func (c *catalogTx) reuseEditListening(scene string, current *AudioRecipe, heard map[string][]ReviewSpan) ([]ReviewSpan, error) {
	recipes, err := c.historicalEditRecipes(scene, heard)
	if err != nil {
		return nil, err
	}
	known := make(map[string][]ReviewSpan)
	for digest, recipe := range recipes {
		shape, err := recipe.shape()
		if err != nil {
			return nil, err
		}
		spans, err := recipeSignals(shape)
		if err != nil {
			return nil, err
		}
		ranges := mergeEditSpans(heard[digest])
		for _, span := range spans {
			start, _ := slices.BinarySearchFunc(ranges, span.StartFrame, func(r ReviewSpan, at int64) int {
				if r.EndFrame <= at {
					return -1
				}
				return 1
			})
			for _, portion := range ranges[start:] {
				if portion.StartFrame >= span.EndFrame {
					break
				}
				from, to := max(span.StartFrame, portion.StartFrame), min(span.EndFrame, portion.EndFrame)
				known[span.Key] = append(known[span.Key], ReviewSpan{span.At + from - span.StartFrame, span.At + to - span.StartFrame})
			}
		}
	}
	for key, spans := range known {
		known[key] = mergeEditSpans(spans)
	}
	spans, err := recipeSignals(current)
	if err != nil {
		return nil, err
	}
	var covered []ReviewSpan
	for _, span := range spans {
		first, last := span.At, span.At+span.EndFrame-span.StartFrame
		for _, part := range known[span.Key] {
			if from, to := max(first, part.StartFrame), min(last, part.EndFrame); from < to {
				covered = append(covered, ReviewSpan{span.StartFrame + from - first, span.StartFrame + to - first})
			}
		}
	}
	return covered, nil
}

func (r *ChangeRun) appendEditCoverage(coverage []ListeningCoverage, scene string, base, hasReports bool) ([]ListeningCoverage, error) {
	var ids []string
	if scene != "" {
		ids = []string{scene}
	} else {
		scenes, err := r.Scenes(base, false)
		if err != nil {
			return nil, err
		}
		for _, scene := range scenes {
			ids = append(ids, strings.TrimPrefix(scene.Ref, ScenePrefix))
		}
	}
	for _, id := range ids {
		item, err := r.sceneEditCoverage(id, base, hasReports)
		if err != nil {
			return nil, err
		}
		if item != nil {
			coverage = append(coverage, *item)
		}
	}
	return coverage, nil
}
