package project

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

func (r *ChangeRun) readWorkListening(out *WorkStatus, base bool, options mix.ReadOptions) error {
	var coverage []ListeningCoverage
	if out.scope.kind == "" {
		var err error
		coverage, err = r.ListeningCoverage("", base, options)
		if err != nil {
			return err
		}
	} else {
		for _, scene := range out.scenes {
			id := programSceneID(scene.Ref)
			if out.scope.kind == "scene" {
				if err := r.observe(sceneStatusTakesPrefix + id); err != nil {
					return err
				}
			}
			entries, err := r.ListeningCoverage(id, base, options)
			if err != nil {
				return err
			}
			coverage = append(coverage, entries...)
		}
	}
	active := make(map[string]bool, len(out.scenes))
	for _, scene := range out.scenes {
		active[scene.Ref] = true
	}
	for _, entry := range coverage {
		if entry.Scene == "" && out.scope.kind != "" || entry.Scene != "" && !active[entry.Scene] {
			continue
		}
		if entry.Ref == "" && entry.Stage == MixReviewStage {
			entry.Ref = entry.Scene
		}
		out.includeCoverage(entry)
	}
	if out.scope.kind == "" && len(out.scenes) != 0 {
		program, err := r.Program(base)
		if err != nil {
			return err
		}
		out.program = &program
		if len(program.Scenes) != 0 || program.Frames != 0 {
			entry, err := r.ProgramListening(program, base, options)
			if err != nil {
				return err
			}
			out.includeCoverage(entry)
		}
	}
	return nil
}

func (s *WorkStatus) includeCoverage(entry ListeningCoverage) {
	if entry.TotalFrames == 0 {
		return
	}
	s.Listening.Coverage = append(s.Listening.Coverage, entry)
	for _, span := range entry.heard {
		s.Listening.Heard = append(s.Listening.Heard, WorkRange{entry.Ref, entry.Scene, entry.Stage, span})
	}
	for _, span := range entry.remaining {
		s.Listening.Remaining = append(s.Listening.Remaining, WorkRange{entry.Ref, entry.Scene, entry.Stage, span})
	}
}

func (s *WorkStatus) compactFinishedWork() {
	if s.scope.kind != "" || s.currentDelivery == "" || s.Approvals.Pending != 0 || len(s.Unfinished) != 0 ||
		len(s.Production.Missing)+len(s.Production.Unsettled)+len(s.Editorial.Items) != 0 || len(s.unheardTasks()) != 0 {
		return
	}
	if !slices.ContainsFunc(s.Listening.Coverage, func(entry ListeningCoverage) bool {
		return entry.Ref == s.currentDelivery && entry.Status == "complete"
	}) {
		return
	}
	// A finished handoff needs its final coverage. Individual recording
	// histories are still available by asking for the relevant scene.
	keep := func(ref string) bool { return ref == programDependency || ref == s.currentDelivery }
	s.Listening.Coverage = slices.DeleteFunc(s.Listening.Coverage, func(c ListeningCoverage) bool { return !keep(c.Ref) })
	s.Listening.Heard = slices.DeleteFunc(s.Listening.Heard, func(c WorkRange) bool { return !keep(c.Ref) })
	s.Listening.Remaining = slices.DeleteFunc(s.Listening.Remaining, func(c WorkRange) bool { return !keep(c.Ref) })
}

type workSoundChange struct {
	id, revision                          string
	scenes                                map[string]sceneSoundChange
	programRevision, priorProgramRevision string
}

func (r *ChangeRun) appliedSoundChanges() ([]workSoundChange, error) {
	tx := r.base.tx
	if exists, err := tx.hasSavedChanges(); err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT c.id, v.revision, json_extract(c.edits, '$.scene_sound'),
		CASE WHEN json_type(c.edits, '$.program_plan') = 'object' OR json_type(c.edits, '$.scene_order') = 'array'
		THEN v.revision ELSE '' END
		FROM saved_changes c JOIN content_revisions v
		ON v.revision = json_extract(c.receipt, '$.revision')
		WHERE c.project_id = ? AND c.receipt IS NOT NULL
		AND (json_type(c.edits, '$.scene_sound') = 'object' OR json_type(c.edits, '$.program_plan') = 'object'
		OR json_type(c.edits, '$.scene_order') = 'array')
		ORDER BY v.position DESC, c.position DESC`, tx.projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []workSoundChange
	for rows.Next() {
		var change workSoundChange
		var raw []byte
		if err := rows.Scan(&change.id, &change.revision, &raw, &change.programRevision); err != nil {
			return nil, err
		}
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &change.scenes); err != nil {
				return nil, err
			}
		}
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	history, err := tx.hasScriptProgramHistory()
	if err != nil || !history {
		return changes, err
	}
	for i := range changes {
		change := &changes[i]
		if change.programRevision == "" {
			continue
		}
		change.priorProgramRevision, err = tx.previousWorkProgram(change.programRevision)
		if err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func (tx *catalogTx) previousWorkProgram(revision string) (string, error) {
	var previous string
	err := tx.QueryRow(`SELECT coalesce((SELECT earlier.revision
		FROM script_program_history earlier, script_program_history applied
		WHERE applied.revision = ? AND earlier.position < applied.position
		ORDER BY earlier.position DESC LIMIT 1), '')`, revision).Scan(&previous)
	return previous, err
}

func (r *ChangeRun) readWorkChecks(out *WorkStatus, base bool, options mix.ReadOptions) error {
	if len(out.scenes) == 0 || out.scope.kind == "issue" {
		return nil
	}
	changes, err := r.appliedSoundChanges()
	if err != nil {
		return err
	}
	// Match each affected passage against the current signal and listening
	// coverage. An earlier edit can still need a check after a later edit.
	for i, change := range changes {
		if out.scope.kind == "change" && out.scope.ref != change.id {
			continue
		}
		for _, issue := range out.issueDetails {
			if issue.programRecheck() && issue.Result.Revision == change.revision {
				guidance := r.issueGuidance(issue, out.Policy.Policy)
				out.Editorial.Items = append(out.Editorial.Items, issueWorkItem(guidance))
			}
		}
		if change.priorProgramRevision != "" {
			item, err := r.checkProgramChange(out, change, base, options)
			if err != nil {
				return err
			}
			if item.Range != nil {
				out.Editorial.Items = append(out.Editorial.Items, item)
				continue // A program check covers the same applied edit.
			}
		}
		for _, scene := range out.scenes {
			id := programSceneID(scene.Ref)
			sound, found := change.scenes[id]
			if !found || sound.Before.Frames == 0 || scene.mix.Frames == 0 || len(scene.flags) != 0 {
				continue
			}
			if restoredWorkSound(sound, id, changes[i+1:]) {
				continue
			}
			stillDifferent, err := changedIssueFrames(sound.Before, scene.mix)
			if err != nil {
				return err
			}
			var remaining []ReviewSpan
			for _, span := range sound.Spans {
				for _, difference := range stillDifferent {
					start, end := max(span.StartFrame, difference.StartFrame), min(span.EndFrame, difference.EndFrame, scene.mix.Frames)
					if start < end {
						remaining = append(remaining, ReviewSpan{start, end})
					}
				}
			}
			var heardWindows []PlaybackRange
			for _, entry := range out.Listening.Coverage {
				if entry.Scene != scene.Ref || entry.Stage != MixReviewStage && (entry.Stage != EditReviewStage || !scene.mix.Settings.empty()) {
					continue
				}
				heardWindows = append(heardWindows, entry.heard...)
			}
			for _, heard := range heardWindows {
				remaining = subtractWorkSpan(remaining, heard.ReviewSpan)
			}
			if len(remaining) != 0 {
				window := WorkRange{Ref: scene.Ref, Scene: scene.Ref, Stage: MixReviewStage}
				item := out.appliedWorkCheck(change.id, window, remaining[0], scene.mix.Frames, heardWindows)
				out.Editorial.Items = append(out.Editorial.Items, item)
			}
		}
	}
	return nil
}

func (r *ChangeRun) checkProgramChange(out *WorkStatus, change workSoundChange, base bool, options mix.ReadOptions) (WorkItem, error) {
	var item WorkItem
	before, err := r.ProgramAt(change.priorProgramRevision)
	if err != nil {
		return item, err
	}
	after, err := r.ProgramAt(change.programRevision)
	if err != nil {
		return item, err
	}
	earlier, err := r.base.tx.previousWorkProgram(change.priorProgramRevision)
	if err != nil {
		return item, err
	}
	if earlier != "" {
		original, err := r.ProgramAt(earlier)
		if err != nil {
			return item, err
		}
		if len(programChangeSpans(original, after)) == 0 {
			return item, nil
		}
	}
	var current ScriptProgram
	if out.program != nil {
		current = *out.program
	} else if current, err = r.Program(base); err != nil {
		return item, err
	}
	changed := intersectIssueSpans(programChangeSpans(before, after), programChangeSpans(before, current))
	if before.Frames == 0 || len(changed) == 0 {
		return item, nil
	}
	var focus []ReviewSpan
	if out.scope.kind == "" {
		focus = []ReviewSpan{{0, current.Frames}}
	} else {
		for _, scene := range current.Scenes {
			if out.scope.scene(scene.ID) {
				focus = append(focus, ReviewSpan{scene.StartFrame, scene.EndFrame})
			}
		}
	}
	changed = intersectIssueSpans(changed, focus)
	if len(changed) == 0 {
		return item, nil
	}
	var coverage ListeningCoverage
	if index := slices.IndexFunc(out.Listening.Coverage, func(c ListeningCoverage) bool { return c.Ref == programDependency }); index >= 0 {
		coverage = out.Listening.Coverage[index]
	} else if coverage, err = r.ProgramListening(current, base, options); err != nil {
		return item, err
	}
	for _, heard := range coverage.heard {
		changed = subtractWorkSpan(changed, heard.ReviewSpan)
	}
	if len(changed) == 0 {
		return item, nil
	}
	ref := out.scope.ref
	if ref == "" || out.scope.kind == "change" {
		ref = programDependency
	}
	window := WorkRange{Ref: programDependency, Scene: ref, Stage: ProgramReviewStage}
	return out.appliedWorkCheck(change.id, window, changed[0], current.Frames, coverage.heard), nil
}

func (s WorkStatus) appliedWorkCheck(change string, window WorkRange, changed ReviewSpan, frames int64, heard []PlaybackRange) WorkItem {
	item := WorkItem{Kind: "applied_check", Ref: change, Scene: window.Scene}
	rangeToHear := changed
	for _, issue := range s.issueDetails {
		result := issue.Result
		if result == nil || (result.Program != nil) != (window.Stage == ProgramReviewStage) {
			continue
		}
		if result.Program == nil && issue.Scene != window.Scene {
			continue
		}
		if result.Window.StartFrame < changed.EndFrame && changed.StartFrame < result.Window.EndFrame {
			item.Issues = append(item.Issues, IssuePrefix+issue.ID)
			rangeToHear = frameHull(rangeToHear, result.Window)
		}
	}
	remaining := []ReviewSpan{rangeToHear}
	for _, span := range heard {
		remaining = subtractWorkSpan(remaining, span.ReviewSpan)
	}
	first := remaining[0] // The change supplied an unheard span within the range.
	window.PlaybackRange = playbackRange(first.StartFrame, min(first.EndFrame, frames), mix.WorkingRate)
	item.Range = &window
	return item
}

func restoredWorkSound(sound sceneSoundChange, scene string, older []workSoundChange) bool {
	for _, change := range older {
		previous, found := change.scenes[scene]
		if !found {
			continue
		}
		return previous.Before.sameSettings(sound.After) && previous.After.sameSettings(sound.Before)
	}
	return false
}

func subtractWorkSpan(spans []ReviewSpan, heard ReviewSpan) []ReviewSpan {
	var remaining []ReviewSpan
	for _, span := range spans {
		if span.EndFrame <= heard.StartFrame || heard.EndFrame <= span.StartFrame {
			remaining = append(remaining, span)
			continue
		}
		if span.StartFrame < heard.StartFrame {
			remaining = append(remaining, ReviewSpan{span.StartFrame, heard.StartFrame})
		}
		if heard.EndFrame < span.EndFrame {
			remaining = append(remaining, ReviewSpan{heard.EndFrame, span.EndFrame})
		}
	}
	return remaining
}

func (s WorkStatus) unheardTasks() []WorkRange {
	var tasks []WorkRange
	for _, scene := range s.scenes {
		if len(scene.missing) != 0 || len(scene.blockers) != 0 || len(scene.flags) != 0 {
			continue
		}
		var stage string
		for _, entry := range s.Listening.Coverage {
			if entry.Scene != scene.Ref {
				continue
			}
			switch {
			case entry.Stage == MixReviewStage:
				stage = MixReviewStage
			case entry.Stage == EditReviewStage && stage != MixReviewStage:
				stage = EditReviewStage
			}
		}
		for _, item := range s.Listening.Remaining {
			if item.Scene != scene.Ref {
				continue
			}
			if stage != "" {
				if item.Stage != stage {
					continue
				}
				item.Ref = scene.Ref
			} else if item.Stage != RawReviewStage || !slices.ContainsFunc(scene.selected, func(t Take) bool { return t.Ref == item.Ref }) {
				continue
			}
			// Scene scopes only recommend checks on this scene's working mix or
			// selected recordings. The other retained takes remain inspectable.
			tasks = append(tasks, item)
		}
	}
	if s.scope.kind == "" && s.currentRender != "" {
		for _, item := range s.Listening.Remaining {
			if item.Ref == s.currentRender && item.Stage == renderPlaybackStage ||
				s.currentDelivery != "" && item.Ref == s.currentDelivery && item.Stage == DeliveryReviewStage {
				tasks = append(tasks, item)
			}
		}
	}
	return tasks
}

func workListenArgs(window WorkRange) []string {
	return []string{"listen", window.Ref, "--start", fmtInt(window.StartMS), "--end", fmtInt(window.EndMS)}
}

func workMixExpression(scene string) string {
	return "project.scene(" + scriptQuote(strings.TrimPrefix(scene, ScenePrefix)) + ").mix.render()"
}

// Issue guidance uses reports on the cited signal and its own clock.
func (r *ChangeRun) unheardSourceRange(source PlaybackSource, startMS, endMS int64) ([]PlaybackRange, error) {
	tx := r.base.tx
	hasReports, err := tx.hasListeningReports()
	if err != nil {
		return nil, err
	}
	coverage, err := tx.listeningCoverage(source, hasReports)
	if err != nil {
		return nil, err
	}
	from := startMS * source.SampleRate / 1000
	to := min(endMS*source.SampleRate/1000, source.Frames)
	var remaining []PlaybackRange
	for _, span := range coverage.remaining {
		if start, end := max(from, span.StartFrame), min(to, span.EndFrame); start < end {
			remaining = append(remaining, playbackRange(start, end, source.SampleRate))
		}
	}
	return remaining, nil
}
