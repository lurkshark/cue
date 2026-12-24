package project

import (
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	EditPrefix      = "edit:"
	EditReviewStage = "edited"
	editSchema      = `
CREATE TABLE IF NOT EXISTS performance_edits (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE,
	scene_id TEXT NOT NULL REFERENCES scene_book(id),
	take_ref TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	run_id TEXT NOT NULL,
	digest TEXT NOT NULL,
	frames INTEGER NOT NULL CHECK (frames > 0),
	timing TEXT NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS performance_edits_scene ON performance_edits (scene_id, position);
CREATE TABLE IF NOT EXISTS performance_repair_links (
	edit_ref TEXT NOT NULL REFERENCES performance_edits(ref),
	issue_id TEXT NOT NULL REFERENCES review_issues(id),
	issue_version TEXT NOT NULL,
	start_frame INTEGER NOT NULL,
	end_frame INTEGER NOT NULL,
	PRIMARY KEY (edit_ref, issue_id)
) STRICT;
CREATE INDEX IF NOT EXISTS performance_repair_issue ON performance_repair_links (issue_id, issue_version);`
)

var (
	ErrInvalidPerformanceEdit = errors.New("invalid performance edit")
	ErrEditMissing            = errors.New("performance edit is not in the catalog")
	ErrRepairLink             = errors.New("invalid repair link")
	ErrRepairDecision         = errors.New("a current edit decision is required")
	ErrRepairScope            = errors.New("repair scope is ambiguous")
)

type EditTiming struct {
	Spans    []media.AudioSpan  `json:"spans"`
	Warnings []media.CutWarning `json:"warnings,omitempty"`
	Joins    *[]media.AudioJoin `json:"joins,omitempty"`
}

func (timing EditTiming) describeAudio(value media.Audio, stage, digest string) media.Audio {
	value = value.WithEditMap(stage, digest, timing.Spans, timing.Warnings)
	if timing.Joins != nil {
		return value.WithJoins(*timing.Joins)
	}
	// Earlier edits only stored their contributor map. Recover cuts at
	// touching spans and overlaps between consecutive contributors.
	var joins []media.AudioJoin
	for i := 1; i < len(timing.Spans); i++ {
		prior, incoming := timing.Spans[i-1], timing.Spans[i]
		if prior.ResultStart <= incoming.ResultStart && prior.ResultEnd >= incoming.ResultStart &&
			prior.ResultEnd <= incoming.ResultEnd {
			joins = append(joins, media.AudioJoin{Start: incoming.ResultStart, End: prior.ResultEnd})
		}
	}
	slices.SortStableFunc(joins, func(a, b media.AudioJoin) int {
		return cmp.Compare(a.Start, b.Start)
	})
	return value.WithJoins(joins)
}

type PerformanceEdit struct {
	Ref, Scene, TakeRef, Digest string
	Frames                      int64
	EditTiming
}

type PerformanceEditHistory struct {
	Ref     string            `json:"ref"`
	Reason  string            `json:"reason"`
	Parent  string            `json:"parent"`
	Current bool              `json:"current"`
	Names   []PerformanceName `json:"names,omitempty"`
}

// SavedPerformance holds a recalled edit and its original recording identity.
type SavedPerformance struct {
	PerformanceEdit
	take Take
}

func (c *catalogTx) performanceEditHistory(scene string, names []editName) ([]PerformanceEditHistory, error) {
	history := []PerformanceEditHistory{}
	if c == nil || !c.hasPerformanceEdits {
		return history, nil
	}
	query := ` FROM performance_edits AS edit`
	directReason, proposalReason := "NULL", "NULL"
	if c.hasRunReceipts {
		query += ` LEFT JOIN run_receipts AS run ON run.id = edit.run_id`
		directReason = "run.reason"
	}
	if c.hasProposalReceipts {
		query += ` LEFT JOIN proposal_receipts AS proposal ON json_extract(CAST(proposal.body AS TEXT), '$.id') = edit.run_id`
		proposalReason = `json_extract(CAST(proposal.body AS TEXT), '$.reason')`
	}
	rows, err := c.Query(`SELECT edit.ref, COALESCE(`+directReason+`, `+proposalReason+`, '')`+query+
		` WHERE edit.scene_id = ? ORDER BY edit.position`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	namesByRef := make(map[string][]PerformanceName)
	for _, name := range names {
		namesByRef[name.ref] = append(namesByRef[name.ref], name.PerformanceName)
	}
	var parent string
	for rows.Next() {
		var row PerformanceEditHistory
		if err := rows.Scan(&row.Ref, &row.Reason); err != nil {
			return nil, err
		}
		row.Parent, row.Names = parent, namesByRef[row.Ref]
		history = append(history, row)
		parent = row.Ref
	}
	if len(history) > 0 {
		history[len(history)-1].Current = true
	}
	return history, rows.Err()
}

type stagedPerformance struct {
	take     Take
	previous *PerformanceEdit
	before   media.Audio
	audio    media.Audio
	timing   EditTiming
}

func (c *catalogTx) performanceEdit(where, value string) (*PerformanceEdit, error) {
	if c == nil || !c.hasPerformanceEdits {
		return nil, nil
	}
	var edit PerformanceEdit
	var id, timing string
	err := c.QueryRow(`SELECT ref, scene_id, take_ref, digest, frames, timing
		FROM performance_edits WHERE `+where+` = ? ORDER BY position DESC LIMIT 1`, value).
		Scan(&edit.Ref, &id, &edit.TakeRef, &edit.Digest, &edit.Frames, &timing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	edit.Scene = ScenePrefix + id
	if err := json.Unmarshal([]byte(timing), &edit.EditTiming); err != nil {
		return nil, sceneProblem(ErrReviewSource, edit.Ref, "the retained edit timing cannot be read")
	}
	for i := range edit.Spans {
		if edit.Spans[i].SourceDigest != "" {
			edit.Spans[i].SourceRef = edit.TakeRef
		}
	}
	return &edit, nil
}

func (c *catalogTx) currentEdit(take Take) (*PerformanceEdit, error) {
	edit, err := c.performanceEdit("scene_id", strings.TrimPrefix(take.Scene, ScenePrefix))
	if edit != nil && edit.TakeRef != take.Ref {
		return nil, sceneProblem(ErrInvalidPerformanceEdit, take.Scene, "the active edit belongs to "+edit.TakeRef)
	}
	return edit, err
}

func (c *catalogTx) requirePerformanceEdit(ref string) (*PerformanceEdit, Take, error) {
	edit, err := c.performanceEdit("ref", ref)
	if err != nil {
		return nil, Take{}, err
	}
	if edit == nil {
		return nil, Take{}, missingPerformanceEdit(ref)
	}
	take, err := c.performanceEditTake(*edit)
	return edit, take, err
}

func (c *catalogTx) performanceEditTake(edit PerformanceEdit) (Take, error) {
	take, err := c.requireTake(edit.TakeRef)
	if err != nil {
		return Take{}, sceneProblem(ErrReviewSource, edit.Ref, "the edit's original recording is missing or invalid")
	}
	if err := edit.validateSource(take); err != nil {
		return Take{}, err
	}
	return take, nil
}

func missingPerformanceEdit(ref string) error {
	return sceneProblem(ErrEditMissing, ref, "choose an edit ID from cue takes SCENE in this project")
}

func (edit PerformanceEdit) validateSource(take Take) error {
	stale := func() error {
		return sceneProblem(ErrReviewSource, edit.Ref, "the saved timing does not match the retained performance")
	}
	if take.Scene != edit.Scene || take.Job != performanceJob || take.SampleRate <= 0 || take.Frames <= 0 ||
		!validMediaDigest(edit.Digest) || len(edit.Spans) == 0 {
		return stale()
	}
	sourceFrames := media.StereoFrames(take.Frames, take.SampleRate)
	for _, span := range edit.Spans {
		if span.ResultStart < 0 || span.ResultEnd <= span.ResultStart || span.ResultEnd > edit.Frames {
			return stale()
		}
		if span.SourceDigest != "" && (span.SourceDigest != take.Digest || span.SourceStart < 0 ||
			span.SourceEnd > sourceFrames || span.SourceEnd-span.SourceStart != span.ResultEnd-span.ResultStart) {
			return stale()
		}
	}
	if edit.Joins != nil {
		for _, join := range *edit.Joins {
			if join.Start < 0 || join.End < join.Start || join.End > edit.Frames {
				return stale()
			}
		}
	}
	return nil
}

func (p *Project) ShowPerformanceEdit(ref string) (Identity, PerformanceEdit, error) {
	if !strings.HasPrefix(ref, EditPrefix) {
		return Identity{}, PerformanceEdit{}, missingPerformanceEdit(ref)
	}
	identity, source, err := p.ShowReviewSource(ref)
	if err != nil {
		return Identity{}, PerformanceEdit{}, err
	}
	if err := p.verifyReviewSource(source); err != nil {
		return Identity{}, PerformanceEdit{}, err
	}
	return identity, *source.edit, nil
}

func (v *Inspection) SavedPerformance(scene, id string) (SavedPerformance, error) {
	if strings.HasPrefix(id, ProposalPrefix) {
		return v.savedProposalPerformance(scene, id)
	}
	if !catalogID.MatchString(id) {
		return SavedPerformance{}, missingPerformanceEdit(id)
	}
	edit, take, err := v.tx.requirePerformanceEdit(EditPrefix + id)
	if err != nil {
		return SavedPerformance{}, err
	}
	if edit.Scene != ScenePrefix+scene {
		return SavedPerformance{}, missingPerformanceEdit(id)
	}
	return SavedPerformance{*edit, take}, nil
}

func (v *Inspection) ReadSavedPerformance(saved SavedPerformance, check func() error) (media.Audio, error) {
	if !strings.HasPrefix(saved.Ref, ProposalPrefix) {
		return v.ReadPerformanceEdit(saved.take, saved.PerformanceEdit, check)
	}
	if err := v.project.verifyEditOriginal(saved.take, saved.Ref, check); err != nil {
		return media.Audio{}, err
	}
	scene := strings.TrimPrefix(saved.Scene, ScenePrefix)
	audio, err := v.project.readProposalAsset(saved.Ref, scene, saved.Digest, saved.Frames, check)
	if err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, saved.Ref, err.Error())
	}
	return saved.describeAudio(audio, "preview", saved.Digest), nil
}

func editWAVName(ref string) string { return "edit-" + strings.TrimPrefix(ref, EditPrefix) + ".wav" }

func (v *Inspection) PerformanceSelection(id string) (Take, *PerformanceEdit, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return Take{}, nil, err
	}
	view, err := v.approvals()
	if err != nil {
		return Take{}, nil, err
	}
	if err := checkMixScene(scene.SceneSummary, scene.Retired, view.strategy); err != nil {
		return Take{}, nil, err
	}
	take, err := v.SceneTake(scene, performanceJob)
	if err != nil {
		return Take{}, nil, err
	}
	if take == nil {
		return Take{}, nil, missingMixSelection(scene.Ref)
	}
	edit, err := v.tx.currentEdit(take.Take)
	return take.Take, edit, err
}

func (v *Inspection) StagedPerformance(id string) (media.Audio, bool) {
	if v.edits != nil {
		if edit, ok := v.edits.performance[id]; ok {
			return edit.audio, true
		}
	}
	return media.Audio{}, false
}

func (v *Inspection) ReadPerformanceEdit(take Take, edit PerformanceEdit, check func() error) (media.Audio, error) {
	if err := edit.validateSource(take); err != nil {
		return media.Audio{}, err
	}
	if err := v.project.verifyEditOriginal(take, edit.Ref, check); err != nil {
		return media.Audio{}, err
	}
	return v.project.readPerformanceEdit(edit, check)
}

func (p *Project) verifyEditOriginal(take Take, ref string, check func() error) error {
	err := p.verifyOriginalWith(take, func(source io.Reader) (string, error) {
		return media.DigestChecked(source, check)
	})
	if err != nil {
		return sceneProblem(errors.Join(ErrReviewSource, err), ref, "restore the retained original recording")
	}
	return nil
}

func (p *Project) readPerformanceEdit(edit PerformanceEdit, check func() error) (media.Audio, error) {
	file, err := p.openStoredMedia(editWAVName(edit.Ref))
	if err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, edit.Ref, err.Error())
	}
	defer file.Close()
	value, err := media.ReadWorkingAudio(file, edit.Ref, edit.Probe(), check)
	if err != nil {
		return media.Audio{}, sceneProblem(errors.Join(ErrReviewSource, err), edit.Ref, "restore the retained edit WAV")
	}
	return edit.describeAudio(value, EditReviewStage, edit.Digest), nil
}

func (edit PerformanceEdit) Probe() media.ProbeResult {
	var facts media.ProbeResult
	facts.Digest, facts.SampleRate, facts.Channels, facts.Frames = edit.Digest, media.StereoRate, 2, edit.Frames
	facts.DurationMS = media.DurationMS(edit.Frames, media.StereoRate)
	return facts
}

func (w *WorkingCopy) SetPerformanceEdit(take Take, previous *PerformanceEdit, before, audio media.Audio, issueID string, reserve func(int64) error) error {
	_, err := w.stagePerformanceEdit(take, previous, before, audio, issueID, reserve)
	return err
}

func (w *WorkingCopy) stagePerformanceEdit(take Take, previous *PerformanceEdit, before, audio media.Audio, issueID string, reserve func(int64) error) (stagedPerformance, error) {
	if audio.Frames() == 0 {
		return stagedPerformance{}, sceneProblem(ErrInvalidPerformanceEdit, take.Scene, "stage at least one frame of performance audio")
	}
	joins := []media.AudioJoin{}
	timing := EditTiming{Warnings: audio.Metadata().Warnings, Joins: &joins}
	for span := range audio.Contributors() {
		if span.SourceDigest != "" && (span.SourceRef != take.Ref || span.SourceDigest != take.Digest) {
			return stagedPerformance{}, sceneProblem(ErrInvalidPerformanceEdit, take.Scene,
				"audio from "+span.SourceRef+" does not belong to the selected performance "+take.Ref)
		}
		if err := reserve(160); err != nil {
			return stagedPerformance{}, err
		}
		timing.Spans = append(timing.Spans, span)
	}
	for join := range audio.Joins() {
		if err := reserve(32); err != nil {
			return stagedPerformance{}, err
		}
		joins = append(joins, join)
	}
	if issueID != "" {
		issue, err := w.requireIssue(issueID)
		if err != nil {
			return stagedPerformance{}, err
		}
		if err := w.LinkRepair(issueID, issue.IssueVersion); err != nil {
			return stagedPerformance{}, err
		}
	}

	id := strings.TrimPrefix(take.Scene, ScenePrefix)
	edit := stagedPerformance{take, previous, before, audio, timing}
	if edit.unchanged() {
		delete(w.edits.performance, id)
	} else {
		if err := edit.identifyPreview(); err != nil {
			return stagedPerformance{}, err
		}
		w.edits.performance[id] = edit
	}
	w.approval = nil
	return edit, reserve(0)
}

func (edit stagedPerformance) unchanged() bool {
	return edit.before.Frames() == edit.audio.Frames() && edit.audio.SamePCM(edit.before, 0, edit.audio.Frames()) &&
		!edit.audio.HasClipping() && slices.Equal(edit.timing.Spans, slices.Collect(edit.before.Contributors())) &&
		slices.Equal(slices.Collect(edit.audio.Joins()), slices.Collect(edit.before.Joins()))
}

func (edit *stagedPerformance) identifyPreview() error {
	hasher := sha256.New()
	if err := edit.audio.WriteWAV(hasher); err != nil {
		return err
	}
	edit.audio = edit.timing.describeAudio(edit.audio, "preview", fmt.Sprintf("%x", hasher.Sum(nil)))
	return nil
}

func (w *WorkingCopy) LinkRepair(id, version string) error {
	if !catalogID.MatchString(id) || strings.TrimSpace(version) == "" {
		return sceneProblem(ErrRepairLink, id, "supply a bare issue ID and its current issue_version")
	}
	if prior, ok := w.edits.repairLinks[id]; ok && prior != version {
		return sceneProblem(ErrRepairLink, IssuePrefix+id, "supply one issue version for this repair")
	}
	w.edits.repairLinks[id] = version
	return nil
}
