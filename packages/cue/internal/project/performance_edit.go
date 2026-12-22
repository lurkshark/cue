package project

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
}

type PerformanceEdit struct {
	Ref, Scene, TakeRef, Digest string
	Frames                      int64
	EditTiming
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
		return nil, err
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

func (v *Inspection) ReadPerformanceEdit(edit PerformanceEdit, check func() error) (media.Audio, error) {
	return v.project.readPerformanceEdit(edit, check)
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
	return value.WithEditMap(EditReviewStage, edit.Digest, edit.Spans, edit.Warnings), nil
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
	timing := EditTiming{Warnings: audio.Metadata().Warnings}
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
	if issueID != "" {
		issue, err := w.tx.requireIssue(issueID)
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
		!edit.audio.HasClipping() && slices.Equal(edit.timing.Spans, slices.Collect(edit.before.Contributors()))
}

func (edit *stagedPerformance) identifyPreview() error {
	hasher := sha256.New()
	if err := edit.audio.WriteWAV(hasher); err != nil {
		return err
	}
	edit.audio = edit.audio.WithEditMap("preview", fmt.Sprintf("%x", hasher.Sum(nil)), edit.timing.Spans, edit.timing.Warnings)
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
