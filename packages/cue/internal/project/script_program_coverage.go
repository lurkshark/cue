package project

import (
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

func (p ScriptProgram) signals(plain bool) ([]editSignalSpan, error) {
	var spans []editSignalSpan
	for i, s := range p.Scenes {
		local, err := s.Mix.mapSignals(plain, allSignalCuts)
		if err != nil {
			return nil, err
		}
		in, out := p.overlap(i), p.overlap(i+1)
		local = signalTreatment(local, 0, in, fingerprint("program-fade-in", in), true)
		local = signalTreatment(local, s.Mix.Frames-out, s.Mix.Frames, fingerprint("program-fade-out", out), true)
		for _, span := range local {
			span.StartFrame += s.StartFrame
			span.EndFrame += s.StartFrame
			spans = append(spans, span)
		}
	}
	var placed []editSignalSpan
	for _, item := range p.Placements {
		if !item.HasTiming {
			continue
		}
		if item.ReplaceMS > 0 {
			spans = withoutSignal(spans, item.StartFrame, item.StartFrame+item.ReplaceMS*mixFramesPerMS)
		}
		span := editSignalSpan{ReviewSpan: ReviewSpan{item.StartFrame, item.EndFrame},
			Key: fingerprint("program-placement", item.Input, item.GainDB, item.Pan, item.FadeInMS, item.FadeOutMS, item.CrossfadeMS, item.NormalizePeak, item.DirectEndFrame-item.StartFrame)}
		if item.DuckDB != 0 {
			span.Key = fingerprint(span.Key, item.DuckDB, min(item.StartFrame, speechContext), item.StartFrame%speechBlock, p.placementDialogue(item))
		}
		placed = append(placed, span)
	}
	spans = combineSignals(append(spans, placed...))
	var out []editSignalSpan
	var previous editSignalSpan
	for _, span := range spans {
		if previous.EndFrame < span.StartFrame {
			out = append(out, issueMixGap(previous.EndFrame, span.StartFrame, previous, span, plain))
		}
		out = append(out, span)
		previous = span
	}
	if previous.EndFrame < p.Frames {
		out = append(out, issueMixGap(previous.EndFrame, p.Frames, previous, editSignalSpan{}, plain))
	}
	return out, nil
}

func (p ScriptProgram) placementDialogue(item ProgramPlacementView) []string {
	var keys []string
	for i, scene := range p.Scenes {
		if scene.StartFrame-speechContext >= item.EndFrame || scene.EndFrame <= item.StartFrame-speechContext {
			continue
		}
		key := fingerprint(scene.StartFrame-item.StartFrame, scene.EndFrame-item.StartFrame, p.overlap(i), p.overlap(i+1),
			scene.Mix.Dry, scene.Mix.Settings.Gaps, scene.Mix.Settings.Envelopes)
		keys = append(keys, key)
	}
	return keys
}

func programChangeSpans(before, after ScriptProgram) []ReviewSpan {
	a, aErr := before.signals(true)
	b, bErr := after.signals(true)
	if aErr != nil || bErr != nil {
		return []ReviewSpan{{0, max(before.Frames, after.Frames)}}
	}
	return changedSignalFrames(a, b, before.Frames, after.Frames)
}

type programIssueComparison struct {
	before, after          ScriptProgram
	oldSignals, newSignals []editSignalSpan
	oldAudio, newAudio     ScriptAudio
	read                   mix.ReadOptions
	local                  bool
}

func (r *ChangeRun) programIssueComparison(before, after ScriptProgram) programIssueComparison {
	oldSignals, _ := before.signals(true)
	newSignals, _ := after.signals(true)
	return programIssueComparison{
		before: before, after: after, oldSignals: oldSignals, newSignals: newSignals,
		oldAudio: r.programIssueAudio(before, true), newAudio: r.programIssueAudio(after, false),
		read:  mix.ReadOptions{Context: r.base.tx.ctx},
		local: before.deliveryProfile().LoudnessLUFS == nil && after.deliveryProfile().LoudnessLUFS == nil,
	}
}

// Compare ordinary delivery gain only over the issue's span. Loudness
// mastering needs the whole program to determine gain and limiter behavior.
func (r *ChangeRun) programIssueAudio(p ScriptProgram, base bool) ScriptAudio {
	clock, _ := mix.Silence(p.Frames)
	profile := p.deliveryProfile()
	var master mix.Value
	var masterErr error
	masterRead := false
	return ScriptAudio{Value: clock, deferredValue: func(windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
		if masterRead {
			return master, masterErr
		}
		if profile.LoudnessLUFS != nil {
			windows = []ReviewSpan{{0, p.Frames}}
		}
		value, err := p.programValue(r.mixAudioOpener(options.Context, base), windows, options)
		if err != nil {
			return mix.Value{}, err
		}
		if profile.LoudnessLUFS == nil {
			return value.Gain(profile.GainDB)
		}
		masterRead = true
		reader, _, err := deliveryPCM(options.Context, value, profile, options)
		masterErr = err
		if err == nil {
			master = reader.value
		}
		return master, masterErr
	}}
}

func (c programIssueComparison) locate(window ReviewSpan, scene string) (ReviewSpan, bool, error) {
	if c.before.source().Digest == c.after.source().Digest &&
		(c.local && c.before.deliveryProfile().GainDB == c.after.deliveryProfile().GainDB ||
			c.before.deliveryFingerprint() == c.after.deliveryFingerprint()) {
		return window, false, nil
	}
	windows, err := c.before.issueDestinations(c.after, window, scene)
	if err != nil {
		return ReviewSpan{}, false, err
	}
	if c.local && c.before.deliveryProfile().GainDB == c.after.deliveryProfile().GainDB &&
		len(c.oldSignals) != 0 && len(c.newSignals) != 0 {
		for _, dest := range windows {
			if equalProgramSignals(c.oldSignals, c.newSignals, window, dest, c.before.Frames, c.after.Frames) {
				return dest, false, nil
			}
		}
	}
	for _, dest := range windows {
		if dest.StartFrame < 0 || dest.EndFrame > c.after.Frames || window.EndFrame <= window.StartFrame {
			continue
		}
		old, err := c.oldAudio.ValueForRead(window.StartFrame, window.EndFrame, c.read)
		if err != nil {
			if unavailableProgramComparison(err) {
				break
			}
			return ReviewSpan{}, false, err
		}
		current, err := c.newAudio.ValueForRead(dest.StartFrame, dest.EndFrame, c.read)
		if unavailableProgramComparison(err) {
			continue
		}
		if err != nil {
			return ReviewSpan{}, false, err
		}
		matches, err := equalMixFrames(old, current, mixAlignment{dest, window.StartFrame - dest.StartFrame}, c.read)
		if err != nil {
			return ReviewSpan{}, false, err
		}
		if len(matches) == 1 && matches[0] == dest {
			return dest, false, nil
		}
	}
	dest := windows[0]
	dest.StartFrame = max(0, min(dest.StartFrame, c.after.Frames-1))
	dest.EndFrame = max(dest.StartFrame+min(1, c.after.Frames), min(dest.EndFrame, c.after.Frames))
	return dest, true, nil
}

func unavailableProgramComparison(err error) bool {
	return errors.Is(err, ErrStaleAudio) || errors.Is(err, ErrLoudnessUnreachable) || errors.Is(err, mix.ErrMixOverload)
}

func equalProgramSignals(before, after []editSignalSpan, from, to ReviewSpan, beforeFrames, afterFrames int64) bool {
	if to.StartFrame < 0 || to.EndFrame > afterFrames || from.EndFrame > beforeFrames || from.EndFrame <= from.StartFrame {
		return false
	}
	i, j := 0, 0
	for a, b := from.StartFrame, to.StartFrame; a < from.EndFrame; {
		left, aEnd, _ := frameSignal(before, &i, a, beforeFrames, from.EndFrame)
		right, bEnd, _ := frameSignal(after, &j, b, afterFrames, to.EndFrame)
		if left.Key != right.Key || left.At != right.At {
			return false
		}
		advance := min(aEnd-a, bEnd-b)
		a, b = a+advance, b+advance
	}
	return true
}

func (before ScriptProgram) issueDestinations(after ScriptProgram, window ReviewSpan, scene string) ([]ReviewSpan, error) {
	var destinations []ReviewSpan
	add := func(shift int64) {
		dest := ReviewSpan{window.StartFrame + shift, window.EndFrame + shift}
		if !slices.Contains(destinations, dest) {
			destinations = append(destinations, dest)
		}
	}
	for _, prior := range before.Placements {
		if !prior.HasTiming || prior.StartFrame > window.StartFrame || prior.EndFrame < window.EndFrame {
			continue
		}
		if next, err := after.Placement(prior.ID); err == nil && next.HasTiming {
			add(next.StartFrame - prior.StartFrame)
		}
	}
	// Keep the program clock as the default at a join. Within a chapter,
	// also follow the underlying source through local edits and moves.
	if prior, err := before.Scene(scene); err == nil && prior.StartFrame <= window.StartFrame && prior.EndFrame >= window.EndFrame {
		if next, err := after.Scene(scene); err == nil && next.Mix.Frames != 0 {
			alignments, err := alignProgramChapters(prior, next)
			if err != nil {
				return nil, err
			}
			for i, a := range alignments {
				if i != 0 && a.StartFrame <= window.StartFrame-a.offset && a.EndFrame >= window.EndFrame-a.offset {
					add(-a.offset)
				}
			}
			add(next.StartFrame - prior.StartFrame)
		}
	}
	// A passage can straddle a join or contain only part of a sound. Test
	// those movements too, but require the whole passage to match before
	// following one of those contributors away from the program clock.
	if len(destinations) == 0 {
		add(0)
	}
	for _, prior := range before.Scenes {
		if prior.StartFrame < window.EndFrame && window.StartFrame < prior.EndFrame {
			if next, err := after.Scene(prior.ID); err == nil && next.Mix.Frames != 0 {
				add(next.StartFrame - prior.StartFrame)
			}
		}
	}
	for _, prior := range before.Placements {
		if prior.HasTiming && prior.StartFrame < window.EndFrame && window.StartFrame < prior.EndFrame {
			if next, err := after.Placement(prior.ID); err == nil && next.HasTiming {
				add(next.StartFrame - prior.StartFrame)
			}
		}
	}
	add(0)
	return destinations, nil
}

type heardProgramSignals map[string][]ReviewSpan

func (h heardProgramSignals) add(signals []editSignalSpan, window ReviewSpan) {
	for _, signal := range signals {
		from, to := max(signal.StartFrame, window.StartFrame), min(signal.EndFrame, window.EndFrame)
		if from < to {
			h[signal.Key] = append(h[signal.Key], ReviewSpan{signal.At + from - signal.StartFrame, signal.At + to - signal.StartFrame})
		}
	}
}

func (h heardProgramSignals) cover(signals []editSignalSpan) []ReviewSpan {
	for key, spans := range h {
		h[key] = mergeEditSpans(spans)
	}
	var covered []ReviewSpan
	for _, s := range signals {
		for _, span := range h[s.Key] {
			from, to := max(s.At, span.StartFrame), min(s.At+s.EndFrame-s.StartFrame, span.EndFrame)
			if from < to {
				covered = append(covered, ReviewSpan{s.StartFrame + from - s.At, s.StartFrame + to - s.At})
			}
		}
	}
	return mergeEditSpans(covered)
}

type heardProgram struct {
	program ScriptProgram
	spans   []ReviewSpan
	joins   []editSignalSpan
}

func (r *ChangeRun) heardPrograms(reports []HeardReport, current *ScriptProgram) (heardProgramSignals, []heardProgram, error) {
	heard := make(heardProgramSignals)
	var versions []heardProgram
	byDigest := make(map[string]int)
	saved := make(map[string]ScriptProgram)
	if current != nil {
		saved[current.Revision] = *current
	}
	signals := make(map[string][]editSignalSpan)
	add := func(source PlaybackSource, span PlaybackRange) error {
		if source.Stage != ProgramReviewStage || source.Ref != programDependency {
			return nil
		}
		p, ok := saved[source.Revision]
		if !ok || p.source().Digest != source.Digest {
			var err error
			p, err = r.ProgramAt(source.Revision)
			if err != nil {
				return err
			}
			saved[source.Revision] = p
		}
		if p.source().Digest != source.Digest {
			return nil
		}
		shape, ok := signals[source.Digest]
		if !ok {
			var err error
			shape, err = p.signals(false)
			if err != nil {
				return err
			}
			signals[source.Digest] = shape
		}
		heard.add(shape, ReviewSpan{span.StartFrame, span.EndFrame})
		index, exists := byDigest[source.Digest]
		if !exists {
			index = len(versions)
			byDigest[source.Digest] = index
			versions = append(versions, heardProgram{program: p, joins: signalJoins(shape)})
		}
		versions[index].spans = append(versions[index].spans, ReviewSpan{span.StartFrame, span.EndFrame})
		return nil
	}
	if err := visitHeardWindows(reports, add); err != nil {
		return nil, nil, err
	}
	for i := range versions {
		versions[i].spans = mergeEditSpans(versions[i].spans)
	}
	return heard, versions, nil
}

func (r *ChangeRun) ProgramListening(p ScriptProgram, base bool, options mix.ReadOptions) (ListeningCoverage, error) {
	signals, err := p.signals(false)
	if err != nil {
		return ListeningCoverage{}, err
	}
	reports, err := r.base.ListeningReports()
	if err != nil {
		return ListeningCoverage{}, err
	}
	heard, programs, err := r.heardPrograms(reports, &p)
	if err != nil {
		return ListeningCoverage{}, err
	}
	var scenes []heardMix
	sceneKeys := make(map[PlaybackSource]int)
	add := func(source PlaybackSource, span PlaybackRange) error {
		if source.Scene == "" || source.SampleRate <= 0 {
			return nil
		}
		id := programSceneID(source.Scene)
		scale := func(frame int64) int64 {
			return frame/source.SampleRate*mix.WorkingRate + frame%source.SampleRate*mix.WorkingRate/source.SampleRate
		}
		from, to := scale(span.StartFrame), scale(span.EndFrame)
		index, known := sceneKeys[source]
		if !known {
			scene, err := r.heardSceneMix(id, source)
			if err != nil || scene.Frames == 0 {
				return err
			}
			index = len(scenes)
			sceneKeys[source] = index
			scenes = append(scenes, heardMix{record: scene})
		}
		scene := &scenes[index]
		if span.EndFrame == source.Frames {
			to = scene.record.Frames
		}
		from, to = max(0, from), min(scene.record.Frames, to)
		if from < to {
			scene.spans = append(scene.spans, ReviewSpan{from, to})
		}
		return nil
	}
	if err := visitHeardWindows(reports, add); err != nil {
		return ListeningCoverage{}, err
	}
	for i := range scenes {
		scene := &scenes[i]
		scene.spans = mergeEditSpans(scene.spans)
		local, err := scene.record.signals()
		if err != nil {
			return ListeningCoverage{}, err
		}
		scene.joins = signalJoins(local)
		for _, span := range scene.spans {
			heard.add(local, span)
		}
	}
	covered, err := r.matchProgramListening(p, base, signalJoins(signals), programs, scenes, heard.cover(signals), options)
	if err != nil {
		return ListeningCoverage{}, err
	}
	source := p.source()
	source.Stage = ProgramReviewStage
	return summarizeSignalCoverage(source, covered), nil
}

func visitHeardWindows(reports []HeardReport, visit func(PlaybackSource, PlaybackRange) error) error {
	for _, report := range reports {
		if report.WithdrawnReason != "" {
			continue
		}
		if err := visit(report.Source, report.Range); err != nil {
			return err
		}
		if err := visitPlaybackSegments(report.Segments, func(s PlaybackSegment) error { return visit(s.Source, s.SourceRange) }); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChangeRun) heardSceneMix(id string, source PlaybackSource) (scriptMixRecord, error) {
	var recipe savedRecipe
	switch source.Stage {
	case RawReviewStage:
		take, err := r.base.tx.requireTake(source.Ref)
		if err != nil || source.Digest != take.Digest {
			return scriptMixRecord{}, err
		}
		recipe, err = mixTakeRecipe(take).saved()
		if err != nil {
			return scriptMixRecord{}, err
		}
	case EditReviewStage:
		record, err := r.base.tx.scriptEdit(strings.TrimPrefix(source.Ref, EditPrefix), source.Revision)
		if err != nil || record.Digest != source.Digest {
			return scriptMixRecord{}, err
		}
		recipe = record.Recipe
	case MixReviewStage:
		scene, err := r.base.tx.scriptMixRecord("ref", source.Ref)
		if err != nil || scene.source().Digest != source.Digest {
			return scriptMixRecord{}, err
		}
		return scene, nil
	}
	if len(recipe) == 0 {
		return scriptMixRecord{}, nil
	}
	return scriptMixRecord{Scene: id, Dry: recipe, Frames: recipe[len(recipe)-1].Frames}, nil
}

func (r *ChangeRun) programSceneListening(record scriptMixRecord, base bool, covered []ReviewSpan, options mix.ReadOptions) ([]ReviewSpan, error) {
	if record.Frames == 0 {
		return covered, nil
	}
	reports, err := r.base.ListeningReports()
	if err != nil {
		return nil, err
	}
	if record.Ref != "" || !record.Settings.empty() {
		covered, err = r.reuseSceneSourceListening(record, reports, covered)
		if err != nil {
			return nil, err
		}
	}
	if !slices.ContainsFunc(reports, func(report HeardReport) bool {
		if report.Source.Stage == ProgramReviewStage {
			return true
		}
		found := false
		_ = visitPlaybackSegments(report.Segments, func(s PlaybackSegment) error { found = found || s.Source.Stage == ProgramReviewStage; return nil })
		return found
	}) {
		return covered, nil
	}
	p, err := programRun(r.base).Program(true)
	if err != nil {
		return nil, err
	}
	heard, programs, err := r.heardPrograms(reports, &p)
	if err != nil {
		return nil, err
	}
	local, err := record.signals()
	if err != nil {
		return nil, err
	}
	covered = append(covered, heard.cover(local)...)
	joins := signalJoins(local)
	after := r.sceneCoverageAudio(record, base)
	for _, old := range programs {
		missing := unheardMixSpans(record.Frames, covered)
		if len(missing) == 0 {
			break
		}
		chapter, err := old.program.Scene(record.Scene)
		if err != nil {
			continue
		}
		alignments, err := alignProgramChapters(chapter, ScriptProgramScene{Mix: record})
		if err != nil {
			return nil, err
		}
		windows := mixComparisonWindows(alignments, missing, old.spans, old.joins, joins)
		if len(windows) == 0 {
			continue
		}
		before, err := r.programAudio(options.Context, old.program, true, nil)
		if err != nil {
			return nil, err
		}
		covered, err = compareProgramCoverage(before, after, windows, covered, options)
		if err != nil {
			return nil, err
		}
	}
	return covered, nil
}

// A report on dry audio covers portions of the mix with the same signal and
// source offsets. A report on a rebuilt mix covers its exact recipe.
func (r *ChangeRun) reuseSceneSourceListening(record scriptMixRecord, reports []HeardReport, covered []ReviewSpan) ([]ReviewSpan, error) {
	heard := make(heardProgramSignals)
	sources := make(map[PlaybackSource][]editSignalSpan)
	snapshot := record.snapshotSource("")
	err := visitHeardWindows(reports, func(source PlaybackSource, span PlaybackRange) error {
		if source.Stage == snapshot.Stage && source.Ref == snapshot.Ref && source.Digest == snapshot.Digest {
			if first, last := max(0, span.StartFrame), min(record.Frames, span.EndFrame); first < last {
				covered = append(covered, ReviewSpan{first, last})
			}
			return nil
		}
		if source.Scene != ScenePrefix+record.Scene || source.SampleRate <= 0 ||
			source.Stage != RawReviewStage && source.Stage != EditReviewStage {
			return nil
		}
		signals, known := sources[source]
		if !known {
			original, err := r.heardSceneMix(record.Scene, source)
			if err != nil {
				return err
			}
			signals, err = original.signals()
			if err != nil {
				return err
			}
			sources[source] = signals
		}
		// Round inward: a source report never certifies extra samples on
		// the working clock.
		from := (span.StartFrame*mix.WorkingRate + source.SampleRate - 1) / source.SampleRate
		to := span.EndFrame * mix.WorkingRate / source.SampleRate
		if from < to {
			heard.add(signals, ReviewSpan{from, to})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(heard) == 0 {
		return covered, nil
	}
	local, err := record.signals()
	if err != nil {
		return nil, err
	}
	return append(covered, heard.cover(local)...), nil
}

func (r *ChangeRun) sceneCoverageAudio(record scriptMixRecord, base bool) ScriptAudio {
	value, _ := mix.Silence(record.Frames)
	return ScriptAudio{Value: value, deferredValue: func(windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
		return record.valueForProgram(r.mixAudioOpener(options.Context, base), windows, options)
	}}
}

func alignProgramChapters(before, after ScriptProgramScene) ([]mixAlignment, error) {
	if before.Mix.Frames == 0 || after.Mix.Frames == 0 {
		return nil, nil
	}
	positions, err := after.Mix.dryPositions()
	if err != nil {
		return nil, err
	}
	alignments, err := before.Mix.alignMix(positions, after.Mix.Frames)
	for i := range alignments {
		alignments[i].StartFrame += after.StartFrame
		alignments[i].EndFrame += after.StartFrame
		alignments[i].offset += before.StartFrame - after.StartFrame
	}
	return alignments, err
}

func (r *ChangeRun) matchProgramListening(p ScriptProgram, base bool, joins []editSignalSpan, programs []heardProgram, scenes []heardMix, covered []ReviewSpan, options mix.ReadOptions) ([]ReviewSpan, error) {
	if len(programs)+len(scenes) == 0 || len(unheardMixSpans(p.Frames, covered)) == 0 {
		return covered, nil
	}
	after, err := r.programAudio(options.Context, p, base, nil)
	if err != nil {
		return nil, err
	}
	for _, old := range programs {
		missing := unheardMixSpans(p.Frames, covered)
		if len(missing) == 0 {
			return covered, nil
		}
		alignments := []mixAlignment{{ReviewSpan{0, min(old.program.Frames, p.Frames)}, 0}}
		for _, scene := range p.Scenes {
			prior, err := old.program.Scene(scene.ID)
			if err != nil {
				continue
			}
			local, err := alignProgramChapters(prior, scene)
			if err != nil {
				return nil, err
			}
			alignments = append(alignments, local...)
		}
		windows := mixComparisonWindows(alignments, missing, old.spans, old.joins, joins)
		if len(windows) == 0 {
			continue
		}
		before, err := r.programAudio(options.Context, old.program, true, nil)
		if err != nil {
			return nil, err
		}
		covered, err = compareProgramCoverage(before, after, windows, covered, options)
		if err != nil {
			return nil, err
		}
	}
	for _, old := range scenes {
		missing := unheardMixSpans(p.Frames, covered)
		if len(missing) == 0 {
			break
		}
		scene, err := p.Scene(old.record.Scene)
		if err != nil {
			continue
		}
		alignments, err := alignProgramChapters(ScriptProgramScene{Mix: old.record}, scene)
		if err != nil {
			return nil, err
		}
		windows := mixComparisonWindows(alignments, missing, old.spans, old.joins, joins)
		covered, err = compareProgramCoverage(r.sceneCoverageAudio(old.record, true), after, windows, covered, options)
		if err != nil {
			return nil, err
		}
	}
	return covered, nil
}

func compareProgramCoverage(before, after ScriptAudio, windows []mixAlignment, covered []ReviewSpan, options mix.ReadOptions) ([]ReviewSpan, error) {
	// The shared scene comparison works in exact working stereo frames. When
	// two alignments cover the same frames, only compare the uncovered portion.
	compared := make(map[int64][]ReviewSpan)
	for _, window := range windows {
		covered = mergeEditSpans(covered)
		missing := subtractIssueSpans([]ReviewSpan{window.ReviewSpan}, covered)
		for _, span := range subtractIssueSpans(missing, compared[window.offset]) {
			old, err := before.ValueForRead(span.StartFrame+window.offset, span.EndFrame+window.offset, options)
			if errors.Is(err, ErrStaleAudio) {
				continue
			}
			if err != nil {
				return nil, err
			}
			current, err := after.ValueForRead(span.StartFrame, span.EndFrame, options)
			if err != nil {
				return nil, err
			}
			matches, err := equalMixFrames(old, current, mixAlignment{span, window.offset}, options)
			if err != nil {
				return nil, err
			}
			covered = append(covered, matches...)
		}
		compared[window.offset] = mergeEditSpans(append(compared[window.offset], window.ReviewSpan))
	}
	return covered, nil
}
