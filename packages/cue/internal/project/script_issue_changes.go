package project

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

var ErrIssueOverlap = errors.New("the audio change needs a committed remedy for every affected issue")

type soundChange struct {
	Scene, Issue, Kind, Job, Take string
	Before, After                 scriptMixRecord
	Spans                         []ReviewSpan
}

type sceneSoundChange struct {
	Before, After scriptMixRecord
	Spans         []ReviewSpan
}

func (r *ChangeRun) soundRecord(id string, base bool) (scriptMixRecord, error) {
	record, err := r.currentMixRecord(id, base)
	if base && errors.Is(err, ErrSceneMissing) {
		return scriptMixRecord{}, nil
	}
	record.Ref, record.Revision = "", ""
	return record, err
}

func (r *ChangeRun) sceneAudioStaged(id string) (bool, error) {
	if r.work.edits.strategy == "" {
		ids, err := r.mixUpdateIDs()
		if err != nil || !ids[id] {
			return false, err
		}
	}
	before, err := r.soundRecord(id, true)
	if err != nil {
		return false, err
	}
	after, err := r.soundRecord(id, false)
	if err != nil {
		return false, err
	}
	return !before.sameSettings(after), nil
}

// SoundChange captures frame descriptions on both sides of a script operation.
func (r *ChangeRun) SoundChange(scene, issue, kind, job string, edit func() (string, error)) error {
	before, err := r.soundRecord(scene, false)
	if err != nil {
		return err
	}
	take, err := edit()
	if err != nil {
		return err
	}
	after, err := r.soundRecord(scene, false)
	if err != nil {
		return err
	}
	spans, err := changedIssueFrames(before, after)
	if err != nil {
		return err
	}
	if !before.sameSettings(after) || issue != "" {
		r.soundChanges = append(r.soundChanges, soundChange{scene, strings.TrimPrefix(issue, IssuePrefix), kind, job, take, before, after, spans})
	}
	return nil
}

func (r *ChangeRun) captureSoundChanges(edits *savedEdits) error {
	edits.SoundChanges = slices.Clone(r.soundChanges)
	ids, err := r.mixUpdateIDs()
	if err != nil {
		return err
	}
	for _, operation := range r.soundChanges {
		ids[operation.Scene] = true
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		before, err := r.soundRecord(id, true)
		if err != nil {
			return err
		}
		after, err := r.soundRecord(id, false)
		if err != nil {
			return err
		}
		spans, err := changedIssueFrames(before, after)
		if err != nil {
			return err
		}
		if len(spans) == 0 {
			continue
		}
		if edits.SceneSound == nil {
			edits.SceneSound = make(map[string]sceneSoundChange)
		}
		edits.SceneSound[id] = sceneSoundChange{before, after, spans}
	}
	return nil
}

func changedIssueFrames(before, after scriptMixRecord) ([]ReviewSpan, error) {
	if before.sameSettings(after) {
		return nil, nil
	}
	old, err := before.mapSignals(true, allSignalCuts)
	if err != nil {
		return nil, err
	}
	next, err := after.mapSignals(true, allSignalCuts)
	if err != nil {
		return nil, err
	}
	return changedSignalFrames(old, next, before.Frames, after.Frames), nil
}

func changedSignalFrames(old, next []editSignalSpan, oldFrames, newFrames int64) []ReviewSpan {
	var result []ReviewSpan
	frames := max(oldFrames, newFrames)
	for at, i, j := int64(0), 0, 0; at < frames; {
		a, aEnd, aOK := frameSignal(old, &i, at, oldFrames, frames)
		b, bEnd, bOK := frameSignal(next, &j, at, newFrames, frames)
		to := min(aEnd, bEnd)
		if aOK != bOK || a.Key != b.Key || a.At != b.At {
			result = append(result, ReviewSpan{at, to})
		}
		at = to
	}
	return mergeEditSpans(result)
}

func frameSignal(spans []editSignalSpan, index *int, at, end, horizon int64) (editSignalSpan, int64, bool) {
	for *index < len(spans) && spans[*index].EndFrame <= at {
		*index++
	}
	if at >= end {
		return editSignalSpan{}, horizon, false
	}
	if *index == len(spans) {
		return editSignalSpan{}, end, true
	}
	span := spans[*index]
	if at < span.StartFrame {
		return editSignalSpan{}, span.StartFrame, true
	}
	part := signalWindow(span, at, span.EndFrame)
	if part.Key == "silence" {
		part.At = 0
	}
	return part, span.EndFrame, true
}

type issueCheckPlan struct {
	covered      map[string]bool
	uncovered    map[string][]ReviewSpan
	results      map[string]checkedSoundIssue
	replacements []issueReplacement
}

type checkedSoundIssue struct {
	issue  Issue
	result scriptIssueResult
}

type issueReplacement struct{ version, take string }

func (c *catalogTx) checkSoundIssues(edits savedEdits) (issueCheckPlan, error) {
	plan := issueCheckPlan{covered: make(map[string]bool), uncovered: make(map[string][]ReviewSpan), results: make(map[string]checkedSoundIssue)}
	if len(edits.SceneSound)+len(edits.SoundChanges) == 0 {
		return plan, nil
	}
	items, err := c.issues("", true)
	if err != nil {
		return plan, err
	}
	current := make(map[string]Issue, len(items))
	for _, issue := range items {
		current[issue.ID] = issue
	}
	// A report filed in this same change is also protected, but neither it
	// nor a remedy staged in this change can authorize carrying it out.
	for _, event := range edits.IssueChanges {
		if event.Report != nil {
			items = append(items, *event.Report)
		}
	}
	var blocked []string
	mustApply := false
	addBlocked := func(id string) {
		ref := IssuePrefix + id
		if !slices.Contains(blocked, ref) {
			blocked = append(blocked, ref)
		}
	}
	producerChoices := make([]bool, len(edits.SoundChanges))
	for i, operation := range edits.SoundChanges {
		if operation.Issue == "" {
			continue
		}
		issue := current[operation.Issue]
		for _, event := range edits.IssueChanges {
			if event.ID == operation.Issue && event.Resolution != nil {
				mustApply = true
				addBlocked(operation.Issue)
			}
		}
		allowed, err := c.soundRemedyMatches(issue, operation)
		if err != nil {
			return plan, err
		}
		if !allowed {
			addBlocked(operation.Issue)
			continue
		}
		producerChoices[i] = issue.Resolution.Actor == "producer"
		if operation.Kind == "add_take" {
			plan.replacements = append(plan.replacements, issueReplacement{issue.resolutionVersion, operation.Take})
		}
	}
	for scene, change := range edits.SceneSound {
		covered := true
		var attributed, uncovered []ReviewSpan
		var producerRepair bool
		for i, op := range edits.SoundChanges {
			if op.Scene != scene || op.Before.sameSettings(op.After) {
				continue
			}
			issue := current[op.Issue]
			chosen := producerChoices[i]
			covered = covered && chosen
			spans := intersectIssueSpans(change.Spans, op.Spans)
			switch {
			case !chosen:
				uncovered = append(uncovered, spans...)
			case issue.Resolution.Action == "edit":
				producerRepair = true
				outside, err := c.outsideRepairWindow(issue, op)
				if err != nil {
					return plan, err
				}
				uncovered = append(uncovered, intersectIssueSpans(change.Spans, outside)...)
			}
			if len(spans) == 0 {
				continue
			}
			attributed = append(attributed, spans...)
			for _, item := range items {
				if item.Stage == ProgramReviewStage || item.Scene != ScenePrefix+scene || item.SupersededBy != "" {
					continue
				}
				window, err := c.affectedIssueWindow(item, op.Before, op.After, spans)
				if err != nil {
					return plan, err
				}
				if window.EndFrame == 0 {
					continue
				}
				if item.Verification == nil && item.ID != op.Issue {
					addBlocked(item.ID)
				}
				if item.Verification != nil || item.ID == op.Issue {
					includeIssueResult(plan.results, item, change.After, window)
				}
			}
		}
		// Changes caused by scene edits, including the timing of anchors,
		// have no sound-operation argument to bind them.
		unattributed := subtractIssueSpans(change.Spans, mergeEditSpans(attributed))
		if len(unattributed) != 0 {
			covered = false
			uncovered = append(uncovered, unattributed...)
			for _, item := range items {
				if item.Stage == ProgramReviewStage || item.Scene != ScenePrefix+scene || item.SupersededBy != "" {
					continue
				}
				window, err := c.affectedIssueWindow(item, change.Before, change.After, unattributed)
				if err != nil {
					return plan, err
				}
				if window.EndFrame == 0 {
					continue
				}
				if item.Verification == nil {
					addBlocked(item.ID)
				} else {
					includeIssueResult(plan.results, item, change.After, window)
				}
			}
		}
		plan.covered[scene] = covered && len(uncovered) == 0
		if producerRepair && len(uncovered) != 0 {
			plan.uncovered[scene] = mergeEditSpans(uncovered)
		}
	}
	for _, event := range edits.IssueChanges {
		if event.Check != nil {
			if issue := current[event.ID]; issue.ID != "" {
				_, soundChanged := edits.SceneSound[strings.TrimPrefix(issue.Scene, ScenePrefix)]
				if soundChanged && (event.Check.Stage == MixReviewStage || plan.results[event.ID].issue.ID != "") {
					return plan, sceneProblem(ErrVerificationResult, IssuePrefix+event.ID, "apply the audio change before checking its result")
				}
			}
		}
	}
	if len(blocked) != 0 {
		slices.Sort(blocked)
		detail := "name each affected issue and follow its chosen remedy"
		if mustApply {
			detail = "apply the remedy choice before saving the change that carries it out"
		}
		return plan, sceneProblem(ErrIssueOverlap, strings.Join(blocked, ", "), detail)
	}
	return plan, nil
}

func (c *catalogTx) soundRemedyMatches(issue Issue, op soundChange) (bool, error) {
	if issue.Resolution == nil || issue.Verification != nil || issue.SupersededBy != "" || issue.Scene != ScenePrefix+op.Scene {
		return false, nil
	}
	switch issue.Resolution.Action {
	case "edit":
		if op.Kind == "select_take" || op.Kind == "add_take" {
			return false, nil
		}
		window, err := c.affectedIssueWindow(issue, op.Before, op.After, op.Spans)
		return window.EndFrame > 0, err
	case "regenerate":
		job, prior, err := c.issueRecording(issue)
		if err != nil || op.Job != job {
			return false, err
		}
		if op.Kind == "add_take" {
			return op.Take != "" && op.Take != prior, nil
		}
		if op.Kind == "select_take" {
			if op.Take == prior {
				return c.scriptIssueReplacement(issue.resolutionVersion, "")
			}
			return c.scriptIssueReplacement(issue.resolutionVersion, op.Take)
		}
	}
	return false, nil
}

func includeIssueResult(results map[string]checkedSoundIssue, issue Issue, record scriptMixRecord, window ReviewSpan) {
	if issue.ScriptEvidence == nil || issue.Resolution == nil {
		return
	}
	if previous, found := results[issue.ID]; found {
		window = frameHull(previous.result.Window, window)
	}
	window.EndFrame = min(window.EndFrame, record.Frames)
	if window.EndFrame <= window.StartFrame {
		window.StartFrame = max(0, window.EndFrame-1)
	}
	results[issue.ID] = checkedSoundIssue{issue, scriptIssueResult{Window: window, Mix: record}}
}

func (plan issueCheckPlan) write(tx *catalogTx, revision string, savedMixes map[string]scriptMixRecord) error {
	for _, replacement := range plan.replacements {
		if _, err := tx.Exec(scriptIssueResultsSchema); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT OR IGNORE INTO script_issue_replacements VALUES (?, ?)", replacement.version, replacement.take); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(plan.results)) {
		entry := plan.results[id]
		scene := strings.TrimPrefix(entry.issue.Scene, ScenePrefix)
		if _, saved := savedMixes[scene]; saved {
			entry.result.Ref = PlacementMixPrefix + revision + ":" + scene
		} else {
			entry.result.Ref = "mix-result:" + entry.result.Mix.source().Digest
		}
		if err := tx.saveScriptIssueResult(entry.issue, entry.result); err != nil {
			return err
		}
		if err := tx.recordIssueDecisionRevision(IssuePrefix+id, revision); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) affectedIssueWindow(issue Issue, before, after scriptMixRecord, changed []ReviewSpan) (ReviewSpan, error) {
	if len(changed) == 0 {
		return ReviewSpan{}, nil
	}
	var windows []ReviewSpan
	if issue.Verification != nil && (issue.Verification.Stage == MixReviewStage || issue.Stage == MixReviewStage) {
		windows = []ReviewSpan{{issue.Verification.StartMS * mixFramesPerMS, issue.Verification.EndMS * mixFramesPerMS}}
	} else if issue.Result != nil {
		windows = []ReviewSpan{issue.Result.Window}
	} else if reported, ok := reportedIssueMixWindow(issue); ok {
		windows = []ReviewSpan{reported}
	} else {
		targets, err := c.issueSourceIntervals(issue)
		if err != nil {
			return ReviewSpan{}, err
		}
		old, err := issuePositions(before, targets)
		if err != nil {
			return ReviewSpan{}, err
		}
		next, err := issuePositions(after, targets)
		if err != nil {
			return ReviewSpan{}, err
		}
		// Use the preceding presentation's bounded passage for an edit
		// within it, and add destinations that moved clear of that range.
		windows = append(old, subtractIssueSpans(next, old)...)
		if len(old) == 1 && len(next) == 1 && next[0].StartFrame == old[0].StartFrame {
			windows = old
		}
	}
	var result ReviewSpan
	for _, hit := range intersectIssueSpans(changed, mergeEditSpans(windows)) {
		result = frameHull(result, hit)
	}
	if result.EndFrame > 0 {
		// A verification of a repaired passage includes the surrounding
		// cited range, even when only part of it needed an adjustment.
		for _, span := range windows {
			if span.StartFrame < result.EndFrame && span.EndFrame > result.StartFrame {
				result = frameHull(result, span)
			}
		}
	}
	return result, nil
}

type sourceIssueWindow struct {
	ref string
	ReviewSpan
}

func (c *catalogTx) issueSourceIntervals(issue Issue) ([]sourceIssueWindow, error) {
	window := issue.ScriptEvidence.Window
	if issue.Stage == RawReviewStage {
		return []sourceIssueWindow{{issue.Ref, window}}, nil
	}
	record, err := c.scriptEdit(strings.TrimPrefix(issue.Ref, EditPrefix), issue.ScriptEvidence.Source.Revision)
	if err != nil {
		return nil, err
	}
	shape, err := record.Recipe.shape()
	if err != nil {
		return nil, err
	}
	mapping, err := shape.TimeMap()
	if err != nil {
		return nil, err
	}
	var result []sourceIssueWindow
	for _, span := range mapping.Spans {
		start, end := max(window.StartFrame, span.ResultStart), min(window.EndFrame, span.ResultEnd)
		if span.Source != "" && start < end {
			first := span.workStart + start - span.ResultStart
			result = append(result, sourceIssueWindow{span.Source, ReviewSpan{first, first + end - start}})
		}
	}
	return result, nil
}

func issuePositions(record scriptMixRecord, targets []sourceIssueWindow) ([]ReviewSpan, error) {
	spans, err := record.dryPositions()
	if err != nil {
		return nil, err
	}
	// Only live tracks follow their take. A standalone sound cut from
	// that take has its own position and is not the original passage.
	for _, placement := range record.Settings.Placements {
		if !placement.HasTiming || placement.Layer.Track == "" || len(placement.Layer.Input) == 0 {
			continue
		}
		shape, err := placement.Layer.Input.shape()
		if err != nil {
			return nil, err
		}
		mapping, err := shape.TimeMap()
		if err != nil {
			return nil, err
		}
		for _, span := range mapping.Spans {
			first, last := max(span.ResultStart, placement.SourceStart), min(span.ResultEnd, placement.SourceEnd)
			if first >= last {
				continue
			}
			span.workStart += first - span.ResultStart
			span.workEnd = span.workStart + last - first
			span.ResultStart = first - placement.SourceStart + placement.StartFrame
			span.ResultEnd = span.ResultStart + last - first
			spans = append(spans, span)
		}
	}
	var result []ReviewSpan
	if len(targets) > 0 && len(spans) > editMapWorkLimit/len(targets) {
		return nil, ErrEditMapSize
	}
	for _, span := range spans {
		for _, target := range targets {
			first, last := max(span.workStart, target.StartFrame), min(span.workEnd, target.EndFrame)
			if span.Source == target.ref && first < last {
				offset := span.ResultStart - span.workStart
				result = append(result, ReviewSpan{offset + first, offset + last})
			}
		}
	}
	return mergeEditSpans(result), nil
}

func frameHull(a, b ReviewSpan) ReviewSpan {
	if a.EndFrame == 0 {
		return b
	}
	return ReviewSpan{min(a.StartFrame, b.StartFrame), max(a.EndFrame, b.EndFrame)}
}

func intersectIssueSpans(a, b []ReviewSpan) []ReviewSpan {
	var result []ReviewSpan
	for i, j := 0, 0; i < len(a) && j < len(b); {
		start, end := max(a[i].StartFrame, b[j].StartFrame), min(a[i].EndFrame, b[j].EndFrame)
		if start < end {
			result = append(result, ReviewSpan{start, end})
		}
		if a[i].EndFrame < b[j].EndFrame {
			i++
		} else {
			j++
		}
	}
	return result
}

func subtractIssueSpans(a, b []ReviewSpan) []ReviewSpan {
	var result []ReviewSpan
	j := 0
	for _, span := range a {
		start := span.StartFrame
		for j < len(b) && b[j].EndFrame <= start {
			j++
		}
		for k := j; k < len(b) && b[k].StartFrame < span.EndFrame; k++ {
			if start < b[k].StartFrame {
				result = append(result, ReviewSpan{start, b[k].StartFrame})
			}
			start = max(start, b[k].EndFrame)
			if start >= span.EndFrame {
				break
			}
		}
		if start < span.EndFrame {
			result = append(result, ReviewSpan{start, span.EndFrame})
		}
	}
	return result
}

type SceneCandidate struct {
	run       *ChangeRun
	ID, Label string
	record    scriptMixRecord
}

func (r *ChangeRun) SceneCandidate(scene, label string, audio ScriptAudio, issue string) (SceneCandidate, error) {
	work, changes, programOps := r.work, r.soundChanges, r.programOperations
	r.work, r.soundChanges = work.snapshot(), slices.Clone(changes)
	defer func() { r.work, r.soundChanges, r.programOperations = work, changes, programOps }()
	err := r.SoundChange(scene, issue, "edit", performanceJob, func() (string, error) {
		return "", r.SetSceneEdit(scene, audio)
	})
	if err != nil {
		return SceneCandidate{}, err
	}
	record, err := r.soundRecord(scene, false)
	if err != nil {
		return SceneCandidate{}, err
	}
	details, err := r.Candidate(label)
	if err != nil {
		return SceneCandidate{}, err
	}
	r.candidates[len(r.candidates)-1].sceneCandidate = true
	return SceneCandidate{r, details.ID, label, record}, nil
}

func (c SceneCandidate) Audio(start, end int64, options mix.ReadOptions) (ScriptAudio, error) {
	from, to, valid := workingIssueRange(start, end, c.record.Frames)
	if !valid {
		return ScriptAudio{}, fmt.Errorf("%w: choose a range within the candidate's mix", ErrPlaybackRange)
	}
	audio, err := c.record.openWithOptions(c.run.mixAudioOpener(options.Context, false), options)
	if err != nil {
		return ScriptAudio{}, err
	}
	clip, err := audio.Value.Clip(from, to)
	if err != nil {
		return ScriptAudio{}, err
	}
	return audio.ClipForPlayback(clip, from, to), nil
}

func (p *PreparedPlayback) BindCandidate(id string) { p.candidate = id }
