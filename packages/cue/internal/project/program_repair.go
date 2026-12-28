package project

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"sync"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type programRepairChapter struct {
	timing  ProgramChapter
	spans   []media.AudioSpan
	takes   map[string]bool
	edit    string
	mix     string
	layered bool
}

type programRepairClock struct {
	timeline programTimeline
	chapters map[string]programRepairChapter
}

type programRepair struct {
	before, after programRepairClock
	changes       []ReviewSpan
	inputs        []programMediaInput
	proposal      bool
}

func (w *WorkingCopy) StageProgramRepair(load MixAudioLoader, reserve func(int64) error, check func() error) error {
	if !w.HasProgramChanges() {
		return nil
	}

	plan := *w.edits.program
	options := programAudioOptions{load: load, reserve: reserve, check: check}
	after := programRepairClock{chapters: make(map[string]programRepairChapter)}
	options.capture = after.capture(w.Inspection, reserve)
	var inputs []programMediaInput
	seen := make(map[string]bool)
	options.track = func(input programMediaInput) {
		if input.name != "" && !seen[input.name] {
			seen[input.name] = true
			inputs = append(inputs, input)
		}
	}
	var err error
	options.measureDry = len(plan.DryPins) != 0
	if len(plan.Transitions) != 0 || len(plan.Placements) != 0 {
		pcm, err := os.CreateTemp("", "cue-program-review-*.pcm")
		if err != nil {
			return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
		}
		defer os.Remove(pcm.Name())
		defer pcm.Close()
		after.timeline, err = w.spoolProgramPCM(plan, pcm, options)
		if err != nil {
			return err
		}
	} else {
		after.timeline, err = w.inspectProgramTimeline(plan, options, nil)
		if err != nil {
			return err
		}
	}

	return w.recordProgramRepair(after, inputs, options, false)
}

func (w *WorkingCopy) recordProgramRepair(after programRepairClock, inputs []programMediaInput, options programAudioOptions, proposal bool) error {
	base, err := w.base.activeProgramPlan(nil)
	if err != nil {
		return err
	}
	repairablePriorProgram(&base)
	before := programRepairClock{chapters: make(map[string]programRepairChapter)}
	if len(base.Order) != 0 {
		options.capture = before.capture(w.base, options.reserve)
		options.track = nil
		options.priorClock = true
		options.measureDry = proposal
		if options.cache != nil {
			options.cache = &programCache{
				dryRoot: options.cache.dryRoot, chapterRoot: options.cache.chapterRoot,
				version: options.cache.version, readOnly: true,
			}
		}
		if proposal && w.edits.strategy == "" {
			// The current candidate already verified unchanged chapter audio.
			// Use its local facts when rebuilding the previous program clock.
			options.known = func(chapter programScene) (ProgramChapter, bool) {
				id := chapter.id
				item, exists := after.chapters[chapter.scene.Ref]
				_, script := w.edits.scenes[id]
				_, membership := w.edits.membership[id]
				_, performance := w.edits.performance[id]
				_, mix := w.edits.placements[id]
				if !exists || script || membership || performance || mix {
					return ProgramChapter{}, false
				}
				before.chapters[chapter.scene.Ref] = item
				return item.timing, true
			}
		}
		before.timeline, err = w.base.inspectProgramTimeline(base, options, nil)
		if err != nil {
			return err
		}
		for _, report := range before.timeline.chapters {
			item := before.chapters[report.Scene]
			item.timing.StartFrame, item.timing.EndFrame = report.StartFrame, report.EndFrame
			before.chapters[report.Scene] = item
		}
	}
	w.edits.programRepair = &programRepair{
		before: before, after: after, changes: programChangedSpans(before.timeline, after.timeline), inputs: inputs, proposal: proposal,
	}
	return nil
}

type programPreview struct {
	closeOnce sync.Once
	pcm       *os.File
	frames    int64
	digest    string
	bytes     int64
	spool     func(int64) error
}

func (p *programPreview) close() {
	p.closeOnce.Do(func() {
		p.pcm.Close()
		os.Remove(p.pcm.Name())
		if p.spool != nil {
			_ = p.spool(-p.bytes)
		}
	})
}

func (p *programPreview) writeWAV(w io.Writer, check func() error) error {
	reader := io.NewSectionReader(p.pcm, 0, p.frames*media.StereoFrameBytes)
	return media.WriteStereoWAV(w, p.frames, programCheckedReader{reader, check})
}

type programCheckedReader struct {
	io.Reader
	check func() error
}

func (r programCheckedReader) Read(dst []byte) (int, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	return r.Reader.Read(dst)
}

func (w *WorkingCopy) prepareProgramCandidate(plan ProgramPlan, options programAudioOptions, spool func(int64) error) (_ *programPreview, _ map[string]string, _ string, err error) {
	pcm, err := os.CreateTemp("", "cue-program-candidate-*.pcm")
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	preview := &programPreview{pcm: pcm, spool: spool}
	defer func() {
		if err != nil {
			preview.close()
		}
	}()
	if spool != nil {
		options.spoolSize = func(size int64) error {
			if err := spool(size - preview.bytes); err != nil {
				return err
			}
			preview.bytes = size
			return nil
		}
	}

	after := programRepairClock{chapters: make(map[string]programRepairChapter)}
	pins := make(map[string]string)
	var inputs []programMediaInput
	options.measureDry = true
	options.capture = after.capture(w.Inspection, options.reserve)
	options.track = func(input programMediaInput) {
		if _, seen := pins[input.ref]; !seen && input.name != "" {
			inputs = append(inputs, input)
		}
		pins[input.ref] = input.digest
	}
	after.timeline, err = w.spoolProgramPCM(plan, pcm, options)
	if err != nil {
		return nil, nil, "", err
	}
	preview.frames = after.timeline.frames
	digest := sha256.New()
	if err := preview.writeWAV(digest, options.check); err != nil {
		return nil, nil, "", err
	}
	preview.digest = fmt.Sprintf("%x", digest.Sum(nil))
	if err := w.recordProgramRepair(after, inputs, options, true); err != nil {
		return nil, nil, "", err
	}
	return preview, pins, programClockFingerprint(plan, after.timeline), nil
}

func programClockFingerprint(plan ProgramPlan, timeline programTimeline) string {
	chapters := slices.Clone(timeline.chapters)
	for i := range chapters {
		// A commit may assign a new document or edit ID to the same chapter.
		chapters[i].SceneRevision = ""
	}
	return fingerprint(plan, chapters, timeline.transitions, timeline.placements)
}

func (r *programRepair) affectedScenes(scenes []string) []string {
	for _, chapter := range append(slices.Clone(r.after.timeline.chapters), r.before.timeline.chapters...) {
		old, next := r.before.chapters[chapter.Scene].timing, r.after.chapters[chapter.Scene].timing
		if !slices.Contains(scenes, chapter.Scene) &&
			(!reflect.DeepEqual(old, next) || overlapsPlacement(ReviewSpan{chapter.StartFrame, chapter.EndFrame}, r.changes)) {
			scenes = append(scenes, chapter.Scene)
		}
	}
	return scenes
}

func (r *programRepair) resultWindow(tx *catalogTx, issue Issue, local ReviewSpan) (ReviewSpan, error) {
	chapter := r.after.chapters[issue.Scene]
	if local.EndFrame != 0 && chapter.timing.Scene != "" {
		return ReviewSpan{chapter.timing.StartFrame + local.StartFrame, chapter.timing.StartFrame + local.EndFrame}, nil
	}
	windows, err := chapter.issueWindows(tx, issue)
	if err != nil {
		return ReviewSpan{}, err
	}
	var result ReviewSpan
	for _, window := range windows {
		result = unionWindow(result, window)
	}
	if result.EndFrame <= result.StartFrame || result.EndFrame > r.after.timeline.frames {
		return ReviewSpan{}, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID, "identify the resulting passage to recheck on the program clock")
	}
	return result, nil
}

// A retired chapter cannot contribute to the baseline of an explicit repair.
// Hold on to the surviving joins and placements to check their old clock.
func repairablePriorProgram(plan *ProgramPlan) {
	plan.GapBeforeMS = maps.Clone(plan.GapBeforeMS)
	plan.Transitions = slices.Clone(plan.Transitions)
	plan.Placements = slices.Clone(plan.Placements)
	index := make(map[string]int, len(plan.Order))
	for i, id := range plan.Order {
		index[id] = i + 1
	}
	for id := range plan.GapBeforeMS {
		if index[id] == 0 {
			delete(plan.GapBeforeMS, id)
		}
	}
	plan.Transitions = slices.DeleteFunc(plan.Transitions, func(t programTransition) bool {
		return index[t.From] == 0 || index[t.To] != index[t.From]+1
	})
	plan.Placements = slices.DeleteFunc(plan.Placements, func(p programPlacement) bool {
		return p.Chapter != nil && index[*p.Chapter] == 0
	})
}

func (clock *programRepairClock) capture(v *Inspection, reserve func(int64) error) func(programScene, ProgramChapter, media.Audio) error {
	return func(chapter programScene, report ProgramChapter, audio media.Audio) error {
		if err := reserve(256); err != nil {
			return err
		}
		item := programRepairChapter{timing: report, takes: make(map[string]bool)}
		settings, err := v.placementSettings(chapter.id)
		if err != nil {
			return err
		}
		if settings.Layered != nil {
			item.layered = true
			item.takes[settings.Layered.Manifest.Take] = true
			for _, layer := range settings.Layered.Manifest.Layers {
				item.takes[layer.Take] = true
			}
		} else {
			take, edit, err := v.placementPerformance(chapter.scene)
			if err != nil {
				return err
			}
			item.takes[take.Ref] = true
			if edit != nil {
				item.edit = edit.Ref
			}
		}
		mix, err := v.tx.placementMix("scene_id", chapter.id)
		if err != nil {
			return err
		}
		if mix != nil {
			item.mix = mix.ref
		}
		for span := range audio.Contributors() {
			if err := reserve(160); err != nil {
				return err
			}
			item.spans = append(item.spans, span)
		}
		clock.chapters[chapter.scene.Ref] = item
		return nil
	}
}

func programChangedSpans(before, after programTimeline) []ReviewSpan {
	changes := changedPlacementSpans(stagedPlacements{
		before: placementSettings{Placements: before.placements}, current: placementSettings{Placements: after.placements},
	})
	for _, t := range before.transitions {
		if !slices.Contains(after.transitions, t) {
			changes = append(changes, ReviewSpan{t.StartFrame, t.EndFrame})
		}
	}
	for _, t := range after.transitions {
		if !slices.Contains(before.transitions, t) {
			changes = append(changes, ReviewSpan{t.StartFrame, t.EndFrame})
		}
	}
	return changes
}

func (r *programRepair) affectsIssue(tx *catalogTx, issue Issue) (bool, error) {
	old, new := r.before.chapters[issue.Scene], r.after.chapters[issue.Scene]
	if old.timing.Scene == "" && new.timing.Scene == "" {
		return false, nil
	}
	before, err := old.issueWindows(tx, issue)
	if err != nil {
		return false, err
	}
	after, err := new.issueWindows(tx, issue)
	if err != nil {
		return false, err
	}
	affected, unchanged := false, false
	for _, pair := range [][2][]ReviewSpan{{before, after}, {after, before}} {
		for _, window := range pair[0] {
			if !slices.Contains(pair[1], window) || overlapsPlacement(window, r.changes) {
				affected = true
			} else {
				unchanged = true
			}
		}
	}
	if affected && unchanged {
		return false, sceneProblem(ErrRepairScope, IssuePrefix+issue.ID,
			"clarify which passage needs repair because the program changes only some occurrences of the cited audio")
	}
	return affected, nil
}

func (c programRepairChapter) issueWindows(tx *catalogTx, issue Issue) ([]ReviewSpan, error) {
	if c.timing.Scene == "" {
		return nil, nil
	}
	var windows []ReviewSpan
	switch {
	case c.takes[issue.Ref]:
		take, err := tx.requireTake(issue.Ref)
		if err != nil {
			return nil, err
		}
		start, end := sourceInterval(take.ProbeResult, issue.StartMS, issue.EndMS)
		spans := slices.DeleteFunc(slices.Clone(c.spans), func(span media.AudioSpan) bool {
			if span.SourceDigest != issue.AudioSHA256 || span.SourceRef != "" && span.SourceRef != issue.Ref {
				return true
			}
			return c.layered && span.Name != take.Job && (span.Name != "" || take.Job != performanceJob)
		})
		for _, part := range projectEvidence(spans, start, end) {
			windows = append(windows, part.window())
		}
		if len(windows) == 0 && c.edit != "" {
			windows = append(windows, replacementWindow(spans, start, end, c.timing.EndFrame-c.timing.StartFrame))
		}
	case c.edit != "" && issue.Ref == c.edit, c.mix != "" && issue.Ref == c.mix:
		evidence, err := tx.reviewSource(issue.Ref)
		if err != nil {
			return nil, err
		}
		start, end := sourceInterval(evidence.ProbeResult, issue.StartMS, issue.EndMS)
		windows = append(windows, ReviewSpan{start, end})
	}
	for i := range windows {
		windows[i].StartFrame += c.timing.StartFrame
		windows[i].EndFrame += c.timing.StartFrame
	}
	return windows, nil
}

// Only program edits request assembly authorization. Earlier component and
// program renders remain available under their original identities.
func (w *WorkingCopy) programAffectsIssue(tx *catalogTx, issue Issue) (bool, error) {
	if w.edits.programRepair == nil {
		return false, nil
	}
	return w.edits.programRepair.affectsIssue(tx, issue)
}

// A program result has its own playback identity and a versioned check for
// each linked issue. The WAV bytes are shared with ordinary render exports.
const ProgramReviewStage = "program"

const programRepairSchema = `
CREATE TABLE IF NOT EXISTS program_repair_results (
	ref TEXT PRIMARY KEY,
	digest TEXT NOT NULL,
	frames INTEGER NOT NULL,
	clock_fingerprint TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS program_repair_links (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL REFERENCES program_repair_results(ref),
	issue_id TEXT NOT NULL,
	issue_version TEXT NOT NULL,
	start_frame INTEGER NOT NULL,
	end_frame INTEGER NOT NULL,
	UNIQUE(ref, issue_id)
) STRICT;
CREATE INDEX IF NOT EXISTS program_repair_issue ON program_repair_links (issue_id, issue_version, position DESC);`

func (p *Project) saveProgramRepairResult(tx *catalogTx, r proposalRecord, runID string, published *[]string) error {
	if _, err := tx.Exec(programRepairSchema); err != nil {
		return err
	}
	ref := MixArtifactPrefix + fingerprint("program repair", runID, r.ID)
	if _, err := tx.Exec(`INSERT INTO program_repair_results (ref, digest, frames, clock_fingerprint) VALUES (?, ?, ?, ?)`,
		ref, r.PreviewDigest, r.Renderer.Frames, r.Program.ClockFingerprint); err != nil {
		return err
	}
	for _, repair := range r.Repairs {
		if _, err := tx.Exec(`INSERT INTO program_repair_links (ref, issue_id, issue_version, start_frame, end_frame)
			VALUES (?, ?, ?, ?, ?)`, ref, repair.ID, repair.IssueVersion, repair.ResultWindow.StartFrame, repair.ResultWindow.EndFrame); err != nil {
			return err
		}
	}

	manifest, err := json.Marshal(ProgramManifest{
		Format: "wav", SampleRate: media.StereoRate, Channels: 2, Frames: r.Renderer.Frames,
		Digest: r.PreviewDigest, DurationMS: media.DurationMS(r.Renderer.Frames, media.StereoRate),
	})
	if err != nil {
		return err
	}
	if err := tx.recordMixArtifacts([]MixArtifactRef{{Ref: ref, Digest: r.PreviewDigest}}, ProgramReviewStage, manifest); err != nil {
		return err
	}
	name := mixWAVName(r.PreviewDigest)
	created, err := p.linkMedia(proposalProgramWAVName(r.ID), name, r.PreviewDigest)
	if created {
		*published = append(*published, name)
	}
	return err
}

func (c *catalogTx) hasProgramRepairs() (bool, error) {
	if c == nil || !c.hasProposals {
		return false, nil
	}
	var exists bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'program_repair_results' AND type = 'table')`).Scan(&exists)
	return exists, err
}

func (c *catalogTx) programRepairSource(ref string) (ReviewSource, error) {
	exists, err := c.hasProgramRepairs()
	if err != nil {
		return ReviewSource{}, err
	}
	if !exists {
		return ReviewSource{}, sceneProblem(ErrMixArtifactMissing, ref, "use the committed program playback reference from cue next")
	}
	var digest string
	var frames int64
	err = c.QueryRow(`SELECT digest, frames FROM program_repair_results WHERE ref = ?`, ref).Scan(&digest, &frames)
	if errors.Is(err, sql.ErrNoRows) {
		return ReviewSource{}, sceneProblem(ErrMixArtifactMissing, ref, "use the committed program playback reference from cue next")
	}
	return programReviewSource(ref, digest, frames), err
}

func (c *catalogTx) programRepairForIssue(issue Issue) (ReviewSource, ReviewSpan, error) {
	exists, err := c.hasProgramRepairs()
	if err != nil || !exists {
		return ReviewSource{}, ReviewSpan{}, err
	}
	var ref, digest string
	var frames int64
	var window ReviewSpan
	err = c.QueryRow(`SELECT p.ref, p.digest, p.frames, l.start_frame, l.end_frame
		FROM program_repair_links l JOIN program_repair_results p ON p.ref = l.ref
		WHERE l.issue_id = ? AND l.issue_version = ? ORDER BY l.position DESC LIMIT 1`,
		issue.ID, issue.IssueVersion).Scan(&ref, &digest, &frames, &window.StartFrame, &window.EndFrame)
	if errors.Is(err, sql.ErrNoRows) {
		return ReviewSource{}, window, nil
	}
	return programReviewSource(ref, digest, frames), window, err
}

func programReviewSource(ref, digest string, frames int64) ReviewSource {
	return ReviewSource{Ref: ref, Stage: ProgramReviewStage, ProbeResult: (PerformanceEdit{Digest: digest, Frames: frames}).Probe()}
}

func (p *Project) verifyCurrentProgramRepair(tx *catalogTx, ref string) error {
	var expected string
	if err := tx.QueryRow(`SELECT clock_fingerprint FROM program_repair_results WHERE ref = ?`, ref).Scan(&expected); err != nil {
		return err
	}
	view := Inspection{tx: tx, project: p}
	plan, err := view.activeProgramPlan(nil)
	if err != nil {
		return err
	}
	timeline, err := view.inspectProgramTimeline(plan, programAudioOptions{check: tx.ctx.Err, measureDry: true}, nil)
	if err != nil {
		return err
	}
	if expected != programClockFingerprint(plan, timeline) {
		return ErrVerificationResult
	}
	for _, placement := range timeline.placements {
		if err := p.verifyMedia((Sound{Digest: placement.DryDigest}).wavName(), placement.DryDigest); err != nil {
			return err
		}
	}
	return nil
}
