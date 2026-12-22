package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	PlacementMixPrefix = "mix:"
	MixReviewStage     = "mix"
)

var ErrPlacementMixMissing = errors.New("placement mix not found")

const placementMixSchema = `
CREATE TABLE scene_placement_mixes (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE,
	scene_id TEXT NOT NULL,
	revision TEXT NOT NULL REFERENCES content_revisions(revision),
	digest TEXT NOT NULL,
	frames INTEGER NOT NULL,
	placements TEXT NOT NULL,
	timing TEXT NOT NULL
) STRICT;
CREATE INDEX scene_placement_mix_current ON scene_placement_mixes (scene_id, position DESC);
CREATE TABLE placement_repair_links (
	mix_ref TEXT NOT NULL REFERENCES scene_placement_mixes(ref),
	issue_id TEXT NOT NULL,
	issue_version TEXT NOT NULL,
	start_frame INTEGER NOT NULL,
	end_frame INTEGER NOT NULL,
	PRIMARY KEY (mix_ref, issue_id)
) STRICT;`

type placementMix struct {
	ref, scene, digest string
	frames             int64
	spans              []media.AudioSpan
}

func (m placementMix) reviewSource() ReviewSource {
	var facts media.ProbeResult
	facts.Digest, facts.SampleRate, facts.Channels, facts.Frames = m.digest, media.StereoRate, 2, m.frames
	facts.DurationMS = media.DurationMS(m.frames, media.StereoRate)
	return ReviewSource{Ref: m.ref, Scene: m.scene, Stage: MixReviewStage, ProbeResult: facts, mix: &m}
}

func placementMixWAV(digest string) string { return "placement-mix-" + digest + ".wav" }

func (c *catalogTx) placementMix(column, value string) (*placementMix, error) {
	if c == nil || !c.hasPlacementMixes {
		return nil, nil
	}
	var m placementMix
	var id, timing string
	err := c.QueryRow(`SELECT ref, scene_id, digest, frames, timing
		FROM scene_placement_mixes WHERE `+column+` = ? ORDER BY position DESC LIMIT 1`, value).
		Scan(&m.ref, &id, &m.digest, &m.frames, &timing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(timing), &m.spans); err != nil {
		return nil, err
	}
	m.scene = ScenePrefix + id
	return &m, nil
}

func (c *catalogTx) scenePlacements(id, at string) ([]Placement, error) {
	if c == nil || !c.hasPlacementMixes {
		return nil, nil
	}
	var body string
	query := `SELECT placements FROM scene_placement_mixes WHERE scene_id = ?`
	args := []any{id}
	if at != "" {
		query += ` AND revision IN (SELECT revision FROM content_revisions WHERE position <=
			(SELECT position FROM content_revisions WHERE revision = ?))`
		args = append(args, at)
	}
	err := c.QueryRow(query+` ORDER BY position DESC LIMIT 1`, args...).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var placements []Placement
	err = json.Unmarshal([]byte(body), &placements)
	return placements, err
}

func (v *Inspection) ScenePlacementInfo(id, at string) ([]PlacementInfo, error) {
	rows, err := v.tx.scenePlacements(id, at)
	if err != nil {
		return nil, err
	}
	if at == "" && len(rows) != 0 {
		rows, err = v.ResolvedPlacements(id, rows)
		if err != nil {
			return nil, err
		}
	}
	info := make([]PlacementInfo, 0, len(rows))
	for _, row := range rows {
		info = append(info, row.PlacementInfo)
	}
	return info, nil
}

type stagedPlacementMix struct {
	audio, performance media.Audio
	take               Take
	edit               *PerformanceEdit
	frames             int64
	placements         stagedPlacements
}

func (w *WorkingCopy) StagePlacementMix(id string, audio, performance media.Audio, take Take, edit *PerformanceEdit, items []Placement) error {
	before, err := w.tx.scenePlacements(id, "")
	if err != nil {
		return err
	}
	frames := performance.Frames()
	for _, placement := range items {
		frames = max(frames, placement.EndFrame)
	}
	w.edits.placementMixes[id] = stagedPlacementMix{audio, performance, take, edit, frames, stagedPlacements{before, items}}
	return nil
}

func (c RunCommit) writePlacementMixes(tx *catalogTx, repairs map[string][]repairRange, published *[]string) error {
	if len(c.work.edits.placementMixes) == 0 {
		return nil
	}
	if !tx.hasPlacementMixes {
		if _, err := tx.Exec(placementMixSchema); err != nil {
			return err
		}
		tx.hasPlacementMixes = true
	}
	for _, id := range slices.Sorted(maps.Keys(c.work.edits.placementMixes)) {
		mix := c.work.edits.placementMixes[id]
		staged := mix.placements
		ref, digest := PlacementMixPrefix+rand.Text(), mix.audio.Metadata().Digest
		settings, err := json.Marshal(staged.current)
		if err != nil {
			return err
		}
		timing, err := json.Marshal(slices.Collect(mix.audio.Contributors()))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO scene_placement_mixes
			(ref, scene_id, revision, digest, frames, placements, timing) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ref, id, c.identity.Revision, digest, mix.audio.Frames(), string(settings), string(timing)); err != nil {
			return err
		}
		for _, repair := range repairs[id] {
			if repair.mixWindow.EndFrame != 0 {
				if err := tx.linkPlacementRepair(ref, repair.issue, repair.mixWindow); err != nil {
					return err
				}
			}
		}
		if err := tx.linkPlacementRechecks(id, ref, mix.audio.Frames(), staged); err != nil {
			return err
		}
		p := c.work.project
		temp := "placement-stage-" + rand.Text()
		if err := p.stageMedia(temp, func(f *os.File) error { return mix.audio.WriteWAV(f) }); err != nil {
			return err
		}
		name := placementMixWAV(digest)
		created, err := p.linkMedia(temp, name, digest)
		p.metadata.Remove(temp)
		if err != nil {
			return err
		}
		if created {
			*published = append(*published, name)
		}
	}
	return nil
}

func (c *catalogTx) linkPlacementRepair(ref string, issue Issue, window ReviewSpan) error {
	_, err := c.Exec(`INSERT INTO placement_repair_links
		(mix_ref, issue_id, issue_version, start_frame, end_frame) VALUES (?, ?, ?, ?, ?)`,
		ref, issue.ID, issue.IssueVersion, window.StartFrame, window.EndFrame)
	return err
}

func (c *catalogTx) linkPlacementRechecks(id, ref string, frames int64, staged stagedPlacements) error {
	if frames == 0 || !c.hasIssueOutcomeEvents {
		return nil
	}
	changes := changedPlacementSpans(staged)
	if len(changes) == 0 {
		return nil
	}
	issues, err := c.issues("", false)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		check := issue.Verification
		if issue.Scene != ScenePrefix+id || issue.SupersededBy != "" || check == nil ||
			check.Stage != MixReviewStage || issue.Resolution == nil || issue.Resolution.Action != "edit" {
			continue
		}
		source, err := c.reviewSource(check.Ref)
		if err != nil {
			return err
		}
		start, end := sourceInterval(source.ProbeResult, check.StartMS, check.EndMS)
		if overlapsPlacement(ReviewSpan{start, end}, changes) {
			window := ReviewSpan{min(start, frames-1), min(end, frames)}
			if err := c.linkPlacementRepair(ref, issue, window); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *catalogTx) placementRepair(issue Issue) (*placementMix, ReviewSpan, error) {
	if c == nil || !c.hasPlacementMixes {
		return nil, ReviewSpan{}, nil
	}
	var ref string
	var window ReviewSpan
	err := c.QueryRow(`SELECT r.mix_ref, r.start_frame, r.end_frame FROM placement_repair_links r
		JOIN scene_placement_mixes m ON m.ref = r.mix_ref
		WHERE r.issue_id = ? AND r.issue_version = ? ORDER BY m.position DESC LIMIT 1`,
		issue.ID, issue.IssueVersion).Scan(&ref, &window.StartFrame, &window.EndFrame)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, window, nil
	}
	if err != nil {
		return nil, window, err
	}
	mix, err := c.placementMix("scene_id", strings.TrimPrefix(issue.Scene, ScenePrefix))
	return mix, window, err
}

// A frozen performance option keeps the same prospective placement positions
// in its repair checks. Only apply needs to encode the resulting scene mix.
func (w *WorkingCopy) stageAnchoredProposalMixes(render bool) error {
	if !w.tx.hasPlacementMixes {
		return nil
	}
	remaining := int64(128 << 20)
	reserve := func(bytes int64) error {
		remaining -= bytes
		if remaining < 0 {
			return ErrPlacementMixLimit
		}
		return w.tx.ctx.Err()
	}
	load := func(id string) (media.Audio, error) {
		sound, err := w.Sound(id)
		if err != nil {
			return media.Audio{}, err
		}
		if err := reserve(sound.Frames * media.StereoFrameBytes); err != nil {
			return media.Audio{}, err
		}
		return w.ReadSoundAudio(sound, w.tx.ctx.Err)
	}
	for _, id := range slices.Sorted(maps.Keys(w.edits.performance)) {
		items, err := w.Placements(id)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(items, func(p Placement) bool { return p.Source != nil }) {
			continue
		}
		resolved, err := w.ResolvedPlacements(id, items)
		if err != nil {
			return err
		}
		if err := RequireResolvedPlacements(resolved); err != nil {
			return err
		}
		edit := w.edits.performance[id]
		var mix media.Audio
		if render {
			mix, err = RenderPlacements(id, edit.audio, resolved, load, reserve, w.tx.ctx.Err)
			if err != nil {
				return err
			}
		}
		if err := w.StagePlacementMix(id, mix, edit.audio, edit.take, edit.previous, resolved); err != nil {
			return err
		}
	}
	return nil
}
