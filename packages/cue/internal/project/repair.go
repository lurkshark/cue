package project

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type repairRange struct {
	issue            Issue
	window           ReviewSpan
	mixWindow        ReviewSpan
	programWindow    ReviewSpan
	requiresProducer bool
}

func (w *WorkingCopy) validateRunAuthority(tx *catalogTx, policy string, issues []Issue) (map[string][]repairRange, error) {
	if err := w.checkDocumentChoices(tx, policy); err != nil {
		return nil, err
	}
	return w.validateRepairAuthority(tx, policy, issues)
}

func (w *WorkingCopy) validateRepairAuthority(tx *catalogTx, policy string, issues []Issue) (map[string][]repairRange, error) {
	if err := w.recheckProgramMedia(tx); err != nil {
		return nil, err
	}
	links := maps.Clone(w.edits.repairLinks)
	repairs := make(map[string][]repairRange)
	for _, id := range slices.Sorted(maps.Keys(w.edits.performance)) {
		edit := w.edits.performance[id]
		if edit.audio.HasClipping() {
			return nil, sceneProblem(ErrMixOverload, edit.take.Scene, "reduce gain before the overloaded splice or processing step")
		}
		scene, err := tx.scene(id)
		if err != nil {
			return nil, err
		}
		strategy, selections, err := tx.recordingState()
		if err != nil {
			return nil, err
		}
		if w.edits.strategy != "" {
			strategy, err = tx.strategy(w.edits.strategy)
			if err != nil {
				return nil, err
			}
		}
		retired := scene.retired
		if event, ok := w.edits.membership[id]; ok {
			retired = event.Action == "retire"
		}
		summary := scene.SceneSummary
		if staged, ok := w.edits.scenes[id]; ok {
			summary = staged.SceneSummary
		}
		if err := checkMixScene(summary, retired, strategy); err != nil {
			return nil, err
		}
		if TakePrefix+selections[id][performanceJob] != edit.take.Ref {
			return nil, sceneProblem(ErrReviewSource, edit.take.Ref, "the selected performance changed; restage the repair")
		}
		if err := w.project.verifyPerformanceInputs(edit.take, edit.previous); err != nil {
			return nil, err
		}
	}

	placementChanges := make(map[string][]ReviewSpan, len(w.edits.placementMixes))
	for _, id := range slices.Sorted(maps.Keys(w.edits.placementMixes)) {
		mix := w.edits.placementMixes[id]
		staged := mix.placements
		if staged.current.Layered != nil {
			if err := w.verifyStagedLayeredInputs(tx, id, mix); err != nil {
				return nil, err
			}
		} else if mix.take.Ref != "" {
			if err := w.project.verifyPerformanceInputs(mix.take, mix.edit); err != nil {
				return nil, err
			}
		}
		for _, p := range staged.current.Placements {
			ref := SoundPrefix + p.SoundID
			if _, pending := w.edits.sounds[ref]; !pending {
				if err := w.project.verifyMedia((Sound{Digest: p.DryDigest}).wavName(), p.DryDigest); err != nil {
					return nil, sceneProblem(ErrReviewSource, ref, err.Error())
				}
			}
		}
		if changes := mix.changedSpans(); len(changes) != 0 {
			placementChanges[id] = changes
		}
	}
	var authorizedProgramRepair bool
	if len(w.edits.performance) != 0 || len(w.edits.placementMixes) != 0 || w.edits.programRepair != nil {
		if issues == nil {
			var err error
			issues, err = tx.issues("", false)
			if err != nil {
				return nil, err
			}
		}
		for _, issue := range issues {
			if err := tx.ctx.Err(); err != nil {
				return nil, err
			}
			id := strings.TrimPrefix(issue.Scene, ScenePrefix)
			if issue.Verification != nil || issue.SupersededBy != "" {
				continue
			}
			var window ReviewSpan
			var affected bool
			if edit, staged := w.edits.performance[id]; staged {
				var err error
				window, affected, err = edit.affectedIssue(tx, issue)
				if err != nil {
					return nil, err
				}
			}
			mixWindow, err := w.placementIssueWindow(tx, id, issue, placementChanges[id])
			if err != nil {
				return nil, err
			}
			programAffected, err := w.programAffectsIssue(tx, issue)
			if err != nil {
				return nil, err
			}
			if !affected && mixWindow.EndFrame == 0 && !programAffected {
				continue
			}
			version, linked := links[issue.ID]
			subject := IssuePrefix + issue.ID
			if !linked {
				return nil, sceneProblem(ErrRepairLink, subject,
					"link this affected issue with project.link_repair(id, version) using the current issue_version")
			}
			if err := issue.checkVersion(version); err != nil {
				return nil, err
			}
			requiresProducer, err := issue.authorizeRepair(policy)
			if err != nil {
				return nil, err
			}
			if err := w.project.verifyIssueEvidence(tx, issue.Scene, issue.issueInput); err != nil {
				return nil, err
			}
			repair := repairRange{issue: issue, window: window, mixWindow: mixWindow, requiresProducer: requiresProducer}
			if program := w.edits.programRepair; program != nil && program.proposal {
				local := window
				if mixWindow.EndFrame != 0 {
					local = mixWindow
				}
				repair.programWindow, err = program.resultWindow(tx, issue, local)
				if err != nil {
					return nil, err
				}
			}
			repairs[id] = append(repairs[id], repair)
			authorizedProgramRepair = authorizedProgramRepair || programAffected
			delete(links, issue.ID)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(links)) {
		return nil, sceneProblem(ErrRepairLink, IssuePrefix+id, "the staged edit does not affect this unresolved issue")
	}
	if policy == "consultative" {
		if w.HasProgramChanges() && !authorizedProgramRepair {
			return nil, sceneProblem(ErrRunAuthority, "program", "record the producer's choice for the program repair")
		}
		for _, id := range slices.Sorted(maps.Keys(w.edits.performance)) {
			if !slices.ContainsFunc(repairs[id], func(r repairRange) bool { return r.window.EndFrame != 0 }) {
				return nil, sceneProblem(ErrRunAuthority, ScenePrefix+id, "record the producer's choice for the repair")
			}
		}
		for _, id := range slices.Sorted(maps.Keys(placementChanges)) {
			if !slices.ContainsFunc(repairs[id], func(r repairRange) bool { return r.mixWindow.EndFrame != 0 }) {
				return nil, sceneProblem(ErrRunAuthority, ScenePrefix+id, "record the producer's choice for the scene mix repair")
			}
		}
	}
	return repairs, nil
}

func (p *Project) verifyPerformanceInputs(take Take, previous *PerformanceEdit) error {
	if err := p.verifyOriginal(take); err != nil {
		return sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	if previous != nil {
		if err := p.verifyMedia(editWAVName(previous.Ref), previous.Digest); err != nil {
			return sceneProblem(ErrReviewSource, previous.Ref, err.Error())
		}
	}
	return nil
}

func (issue Issue) authorizeRepair(policy string) (bool, error) {
	target := IssuePrefix + issue.ID
	choice := issue.Resolution
	if choice == nil || choice.Action != "edit" {
		detail := "record a current edit choice before applying this repair"
		if policy == "consultative" {
			detail = "record the producer's edit choice before applying this repair"
		}
		return false, sceneProblem(ErrRepairDecision, target, detail)
	}
	if choice.Policy != policy || choice.AudioSHA256 != issue.AudioSHA256 {
		return false, sceneProblem(ErrRepairDecision, target, "choose the remedy again against the current policy and evidence")
	}
	for _, remedy := range issue.Remedies {
		if remedy.Action == "edit" {
			requiresProducer := remedy.RequiresProducer(policy)
			if choice.Actor == "producer" || choice.Actor == "agent" && !requiresProducer {
				return requiresProducer, nil
			}
			return false, sceneProblem(ErrIssueAuthority, target, "the current policy requires a recorded producer choice")
		}
	}
	return false, sceneProblem(ErrRepairDecision, target, "the issue must offer an edit remedy")
}

type mappedEvidence struct {
	source ReviewSpan
	offset int64
}

func projectEvidence(spans []media.AudioSpan, start, end int64) []mappedEvidence {
	var mapped []mappedEvidence
	for _, span := range spans {
		if span.SourceDigest == "" {
			continue
		}
		first, last := max(start, span.SourceStart), min(end, span.SourceEnd)
		if first < last {
			mapped = append(mapped, mappedEvidence{ReviewSpan{first, last}, span.ResultStart - span.SourceStart})
		}
	}
	slices.SortFunc(mapped, func(a, b mappedEvidence) int {
		return cmp.Or(cmp.Compare(a.offset, b.offset), cmp.Compare(a.source.StartFrame, b.source.StartFrame))
	})
	// Splitting a contiguous source contribution into several splice parts
	// does not change the source locations.
	merged := mapped[:0]
	for _, part := range mapped {
		if n := len(merged); n != 0 && merged[n-1].offset == part.offset && merged[n-1].source.EndFrame == part.source.StartFrame {
			merged[n-1].source.EndFrame = part.source.EndFrame
		} else {
			merged = append(merged, part)
		}
	}
	return merged
}

func (m mappedEvidence) window() ReviewSpan {
	return ReviewSpan{m.source.StartFrame + m.offset, m.source.EndFrame + m.offset}
}

func (edit stagedPerformance) affectedIssue(tx *catalogTx, issue Issue) (ReviewSpan, bool, error) {
	if issue.Ref != edit.take.Ref {
		return edit.affectedEditedIssue(tx, issue)
	}
	start, end := sourceInterval(edit.take.ProbeResult, issue.StartMS, issue.EndMS)
	before, after := slices.Collect(edit.before.Contributors()), edit.timing.Spans
	old, proposed := projectEvidence(before, start, end), projectEvidence(after, start, end)
	unchanged, copies, unchangedCopies := 0, 0, 0
	for _, span := range old {
		window := span.window()
		same := slices.Contains(proposed, span) && edit.samePassage(window)
		if same {
			unchanged++
		}
		if span.source == (ReviewSpan{start, end}) {
			copies++
			if same {
				unchangedCopies++
			}
		}
	}
	if unchanged == len(old) && slices.Equal(old, proposed) {
		if len(old) == 0 {
			_, prior, err := tx.issueRepair(issue.ID, "")
			if err != nil {
				return ReviewSpan{}, false, err
			}
			next := replacementWindow(after, start, end, edit.audio.Frames())
			if prior.EndFrame == 0 {
				prior = replacementWindow(before, start, end, edit.before.Frames())
			}
			return next, prior != next || !edit.samePassage(prior), nil
		}
		return ReviewSpan{}, false, nil
	}
	// Each distinct offset is a potential occurrence of the reported source
	// interval. Keep the complete affected set when all copies change.
	if copies > 1 && unchangedCopies > 0 && unchangedCopies < copies {
		return ReviewSpan{}, false, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID,
			"the raw interval maps to multiple passages and only part of that evidence changes; clarify which occurrence the issue refers to")
	}
	var window ReviewSpan
	for _, span := range proposed {
		window = unionWindow(window, span.window())
	}
	// If source frames disappeared, include the replacement between the
	// surrounding source boundaries so the new join can be checked by ear.
	bySource := slices.Clone(proposed)
	slices.SortFunc(bySource, func(a, b mappedEvidence) int { return cmp.Compare(a.source.StartFrame, b.source.StartFrame) })
	cursor := start
	for _, span := range bySource {
		if cursor < span.source.StartFrame {
			window = unionWindow(window, replacementWindow(after, cursor, span.source.StartFrame, edit.audio.Frames()))
		}
		cursor = max(cursor, span.source.EndFrame)
	}
	if cursor < end {
		window = unionWindow(window, replacementWindow(after, cursor, end, edit.audio.Frames()))
	}
	return window, true, nil
}

func (edit stagedPerformance) samePassage(window ReviewSpan) bool {
	start, end := window.StartFrame, window.EndFrame
	if !edit.before.SamePCM(edit.audio, start, end) {
		return false
	}
	before, _ := edit.before.Clip(start, end)
	after, _ := edit.audio.Clip(start, end)
	return sameContributors(before, after)
}

func sameContributors(a, b media.Audio) bool {
	// Compare source contributions in both clocks, ignoring contiguous splits.
	return slices.Equal(projectEvidence(slices.Collect(a.Contributors()), 0, math.MaxInt64),
		projectEvidence(slices.Collect(b.Contributors()), 0, math.MaxInt64))
}

func replacementWindow(spans []media.AudioSpan, start, end, frames int64) ReviewSpan {
	var left, right int64
	var leftSource, rightSource int64 = -1, math.MaxInt64
	right = frames
	for _, part := range spans {
		if part.SourceDigest == "" {
			continue
		}
		if part.SourceEnd <= start && part.SourceEnd > leftSource {
			left, leftSource = part.ResultEnd, part.SourceEnd
		}
		if part.SourceStart >= end && part.SourceStart < rightSource {
			right, rightSource = part.ResultStart, part.SourceStart
		}
	}
	if left < right {
		return ReviewSpan{left, right}
	}
	if left == right {
		return ReviewSpan{max(0, left-1), min(frames, right+1)}
	}
	return ReviewSpan{right, left}
}

func unionWindow(a, b ReviewSpan) ReviewSpan {
	if a.EndFrame == 0 {
		return b
	}
	return ReviewSpan{min(a.StartFrame, b.StartFrame), max(a.EndFrame, b.EndFrame)}
}

func sourceInterval(info media.ProbeResult, startMS, endMS int64) (int64, int64) {
	start := media.FrameAtMS(startMS, info.SampleRate)
	end := min(info.Frames, media.FrameAtMS(endMS, info.SampleRate))
	return media.StereoFrames(start, info.SampleRate), media.StereoFrames(end, info.SampleRate)
}

func (edit stagedPerformance) affectedEditedIssue(tx *catalogTx, issue Issue) (ReviewSpan, bool, error) {
	if !strings.HasPrefix(issue.Ref, EditPrefix) || edit.previous == nil {
		return ReviewSpan{}, false, nil
	}
	_, window, err := tx.issueRepair(issue.ID, "")
	if err != nil {
		return ReviewSpan{}, false, err
	}
	if window.EndFrame == 0 {
		evidence, err := tx.performanceEdit("ref", issue.Ref)
		if err != nil || evidence == nil {
			return ReviewSpan{}, false, err
		}
		start, end := sourceInterval(evidence.Probe(), issue.StartMS, issue.EndMS)
		window = ReviewSpan{start, end}
	}
	if edit.samePassage(window) {
		return ReviewSpan{}, false, nil
	}
	result, err := edit.remapEditedWindow(window, issue)
	return result, true, err
}

func (edit stagedPerformance) remapEditedWindow(window ReviewSpan, issue Issue) (ReviewSpan, error) {
	var result ReviewSpan
	if cited, err := edit.before.Clip(window.StartFrame, window.EndFrame); err == nil {
		for span := range cited.Contributors() {
			if span.SourceDigest == "" {
				continue
			}
			proposed := projectEvidence(edit.timing.Spans, span.SourceStart, span.SourceEnd)
			if len(proposed) == 0 {
				result = unionWindow(result, replacementWindow(edit.timing.Spans, span.SourceStart, span.SourceEnd, edit.audio.Frames()))
				continue
			}
			if len(proposed) > 1 {
				// The cited edit locates a specific copy. If it survives at
				// that offset, retain it. Otherwise ask the listener which copy moved.
				offset := window.StartFrame + span.ResultStart - span.SourceStart
				at := slices.IndexFunc(proposed, func(part mappedEvidence) bool { return part.offset == offset })
				if at < 0 {
					return ReviewSpan{}, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID,
						"the cited edited passage could map to multiple new positions; clarify which occurrence to recheck")
				}
				proposed = proposed[at : at+1]
			}
			result = unionWindow(result, proposed[0].window())
		}
	}
	if result.EndFrame != 0 {
		return result, nil
	}
	if issue.Ref == edit.take.Ref {
		// A repair can replace the entire cited passage with silence. Use
		// the original evidence to find its replacement in the new edit.
		start, end := sourceInterval(edit.take.ProbeResult, issue.StartMS, issue.EndMS)
		for _, part := range projectEvidence(edit.timing.Spans, start, end) {
			result = unionWindow(result, part.window())
		}
		if result.EndFrame != 0 {
			return result, nil
		}
		return replacementWindow(edit.timing.Spans, start, end, edit.audio.Frames()), nil
	}
	frames := edit.audio.Frames()
	return ReviewSpan{min(window.StartFrame, frames-1), min(window.EndFrame, frames)}, nil
}

// A changed result needs another check under the recorded remedy. The link
// uses the passing issue version so the earlier verification remains intact.
func (c *catalogTx) linkRechecks(edit stagedPerformance, ref string) error {
	if edit.previous == nil || !c.hasIssueOutcomeEvents {
		return nil
	}
	issues, err := c.issues("", false)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if issue.Scene != edit.take.Scene || issue.SupersededBy != "" || issue.Verification == nil ||
			issue.Verification.Stage != EditReviewStage || issue.Resolution == nil || issue.Resolution.Action != "edit" {
			continue
		}
		_, window, err := c.issueRepair(issue.ID, "")
		if err != nil {
			return err
		}
		if window.EndFrame == 0 || edit.samePassage(window) {
			continue
		}
		window, err = edit.remapEditedWindow(window, issue)
		if err != nil {
			return err
		}
		if _, err := c.Exec(`INSERT INTO performance_repair_links (edit_ref, issue_id, issue_version, start_frame, end_frame)
			VALUES (?, ?, ?, ?, ?)`, ref, issue.ID, issue.IssueVersion, window.StartFrame, window.EndFrame); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) issueRepair(id, version string) (string, ReviewSpan, error) {
	if c == nil || !c.hasPerformanceEdits {
		return "", ReviewSpan{}, nil
	}
	var ref string
	var window ReviewSpan
	err := c.QueryRow(`SELECT r.edit_ref, r.start_frame, r.end_frame
		FROM performance_repair_links AS r JOIN performance_edits AS e ON e.ref = r.edit_ref
		WHERE r.issue_id = ? AND (? = '' OR r.issue_version = ?) ORDER BY e.position DESC LIMIT 1`,
		id, version, version).Scan(&ref, &window.StartFrame, &window.EndFrame)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return ref, window, err
}

func (c *catalogTx) currentRepairSource(issue Issue) (ReviewSource, ReviewSpan, error) {
	if program, window, err := c.programRepairForIssue(issue); err != nil || program.Ref != "" {
		return program, window, err
	}
	mix, window, err := c.placementRepair(issue)
	if err != nil {
		return ReviewSource{}, window, err
	}
	if mix != nil {
		return mix.reviewSource(), window, nil
	}
	ref, window, err := c.issueRepair(issue.ID, issue.IssueVersion)
	if err != nil || ref == "" {
		return ReviewSource{}, window, err
	}
	edit, err := c.performanceEdit("scene_id", strings.TrimPrefix(issue.Scene, ScenePrefix))
	if err != nil {
		return ReviewSource{}, window, err
	}
	if edit == nil {
		return ReviewSource{}, window, fmt.Errorf("missing performance edit for %s", issue.Scene)
	}
	take, err := c.performanceEditTake(*edit)
	return editedReviewSource(edit, take), window, err
}
