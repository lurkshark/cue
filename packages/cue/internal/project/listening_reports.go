package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/mix"
)

type HeardReport struct {
	ID              string            `json:"id"`
	Ref             string            `json:"ref,omitempty"`
	AudioID         string            `json:"audio_id,omitempty"`
	Digest          string            `json:"digest"`
	Stage           string            `json:"stage"`
	Source          PlaybackSource    `json:"source"`
	Range           PlaybackRange     `json:"range"`
	Segments        []PlaybackSegment `json:"segments,omitempty"`
	Actor           string            `json:"actor"`
	Reported        bool              `json:"reported"`
	Note            string            `json:"note"`
	WithdrawnReason string            `json:"withdrawn_reason,omitempty"`
}

const listeningReportsSchema = `
CREATE TABLE IF NOT EXISTS listening_reports (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL,
	withdrawn_reason TEXT
) STRICT;
CREATE TABLE IF NOT EXISTS listening_ranges (
	report_id TEXT NOT NULL,
	ref TEXT NOT NULL,
	stage TEXT NOT NULL,
	digest TEXT NOT NULL,
	start_frame INTEGER NOT NULL,
	end_frame INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS listening_range_source ON listening_ranges (ref, stage, digest, start_frame, end_frame);`

func (p *Project) AttestListening(ctx context.Context, store PlaybackStore, ref, note string) (Identity, HeardReport, error) {
	if strings.TrimSpace(note) == "" || !utf8.ValidString(note) {
		return Identity{}, HeardReport{}, ErrHeardNote
	}
	var h playbackHandle
	var err error
	if strings.HasPrefix(ref, TakePrefix) {
		_, h, _, err = p.listenSource(ref)
		if err == nil {
			h.Range = playbackRange(0, h.Source.Frames, h.Source.SampleRate)
			err = p.verifyMedia(h.Storage, h.Source.Digest)
		}
	} else {
		if !audioIDPattern.MatchString(ref) {
			return Identity{}, HeardReport{}, ErrPlaybackUnavailable
		}
		var snapshot []byte
		_, h, snapshot, err = p.loadPlayback(store, ref)
		if err == nil {
			err = p.verifyPlaybackBytes(ctx, h, snapshot)
		}
	}
	if err != nil {
		return Identity{}, HeardReport{}, err
	}

	report := HeardReport{
		ID: "heard_" + strings.TrimPrefix(newAudioID(), "a_"), Ref: h.Source.Ref, AudioID: h.ID, Digest: h.Source.Digest,
		Stage: h.Stage, Source: h.Source, Range: h.Range, Segments: h.Segments,
		Actor: "agent", Reported: true, Note: note,
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	defer tx.close()
	id, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	if _, err := tx.Exec(listeningReportsSchema); err != nil {
		return Identity{}, HeardReport{}, err
	}
	body, err := json.Marshal(report)
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	if _, err := tx.Exec("INSERT INTO listening_reports (id, body) VALUES (?, ?)", report.ID, string(body)); err != nil {
		return Identity{}, HeardReport{}, err
	}
	if err := tx.addListeningRange(report.ID, report.Source, report.Range); err != nil {
		return Identity{}, HeardReport{}, err
	}
	if err := visitPlaybackSegments(report.Segments, func(segment PlaybackSegment) error {
		return tx.addListeningRange(report.ID, segment.Source, segment.SourceRange)
	}); err != nil {
		return Identity{}, HeardReport{}, err
	}
	if report.AudioID != "" {
		if _, err := tx.Exec("INSERT INTO listening_audio_keeps VALUES (?, 'heard', ?)", report.AudioID, report.ID); err != nil {
			return Identity{}, HeardReport{}, err
		}
	}
	return id, report, tx.Commit()
}

func visitPlaybackSegments(segments []PlaybackSegment, visit func(PlaybackSegment) error) error {
	for _, segment := range segments {
		if err := visit(segment); err != nil {
			return err
		}
		if err := visitPlaybackSegments(segment.Contributors, visit); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) addListeningRange(report string, source PlaybackSource, span PlaybackRange) error {
	if source.Ref == "" {
		return nil
	}
	_, err := c.Exec(`INSERT INTO listening_ranges (report_id, ref, stage, digest, start_frame, end_frame)
		VALUES (?, ?, ?, ?, ?, ?)`, report, source.Ref, source.Stage, source.Digest, span.StartFrame, span.EndFrame)
	return err
}

func (p *Project) verifyPlaybackBytes(ctx context.Context, h playbackHandle, snapshot []byte) error {
	if h.Snapshot != "" {
		if h.Snapshot == snapshotName(snapshot) {
			return nil
		}
		return ErrPlaybackUnavailable
	}
	if h.Stage == MixReviewStage {
		record, err := p.playbackMixRecord(h.Source)
		if err != nil {
			return err
		}
		var assets []audioAsset
		for _, node := range record.Dry {
			if node.Asset != nil {
				assets = append(assets, *node.Asset)
			}
		}
		for _, placement := range record.Settings.Placements {
			assets = append(assets, mixSoundAsset(placement))
		}
		return verifyAudioAssets(ctx, p, assets, make(map[string]bool))
	}
	if h.Stage == EditReviewStage && h.Source.Revision != "" {
		record, err := p.playbackEditRecord(h)
		if err != nil {
			return err
		}
		var assets []audioAsset
		for _, node := range record.Recipe {
			if node.Asset != nil {
				assets = append(assets, *node.Asset)
			}
		}
		return verifyAudioAssets(ctx, p, assets, make(map[string]bool))
	}
	if h.Storage != "" {
		if err := p.verifyMedia(h.Storage, h.Source.Digest); err != nil {
			return fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
		}
		return nil
	}
	facts, err := loosePlaybackSource(h.Source.Path)
	if err != nil || facts.Digest != h.Source.Digest {
		return ErrPlaybackUnavailable
	}
	return nil
}

func (p *Project) WithdrawListening(ctx context.Context, ref, reason string) (Identity, HeardReport, error) {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, HeardReport{}, ErrWithdrawalReason
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	defer tx.close()
	exists, err := tx.hasListeningReports()
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	if !exists {
		return Identity{}, HeardReport{}, ErrObservationNotFound
	}
	report, err := readHeardReport(tx.QueryRow(`SELECT body, COALESCE(withdrawn_reason, '') FROM listening_reports WHERE id = ?`, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, HeardReport{}, ErrObservationNotFound
	}
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	id, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, HeardReport{}, err
	}
	if report.WithdrawnReason != "" {
		return id, report, nil
	}
	if _, err := tx.Exec("UPDATE listening_reports SET withdrawn_reason = ? WHERE id = ?", reason, ref); err != nil {
		return Identity{}, HeardReport{}, err
	}
	report.WithdrawnReason = reason
	return id, report, tx.Commit()
}

func (c *catalogTx) hasListeningReports() (bool, error) {
	var exists bool
	err := c.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'listening_reports')").Scan(&exists)
	return exists, err
}

func readHeardReport(row interface{ Scan(...any) error }) (HeardReport, error) {
	var raw []byte
	var reason string
	if err := row.Scan(&raw, &reason); err != nil {
		return HeardReport{}, err
	}
	var report HeardReport
	err := json.Unmarshal(raw, &report)
	report.WithdrawnReason = reason
	return report, err
}

func (v *Inspection) ListeningReports() ([]HeardReport, error) {
	reports := []HeardReport{}
	if exists, err := v.tx.hasListeningReports(); err != nil || !exists {
		return reports, err
	}
	rows, err := v.tx.Query("SELECT body, COALESCE(withdrawn_reason, '') FROM listening_reports ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		report, err := readHeardReport(rows)
		if err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

type ListeningCoverage struct {
	Digest        string         `json:"digest"`
	Ref           string         `json:"ref"`
	Scene         string         `json:"scene,omitempty"`
	Stage         string         `json:"stage"`
	Status        string         `json:"status"`
	CoveredFrames int64          `json:"covered_frames"`
	TotalFrames   int64          `json:"total_frames"`
	FirstUnheard  *PlaybackRange `json:"first_unheard"`
}

func (r *ChangeRun) ListeningCoverage(scene string, base bool, options mix.ReadOptions) ([]ListeningCoverage, error) {
	coverage := []ListeningCoverage{}
	hasReports, err := r.base.tx.hasListeningReports()
	if err != nil {
		return nil, err
	}
	err = r.VisitTakes(base, false, func(take Take) error {
		if scene != "" && ScenePrefix+scene != take.Scene {
			return nil
		}
		item, err := r.base.tx.listeningCoverage(sourceForTake(take), hasReports)
		if err != nil {
			return err
		}
		coverage = append(coverage, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if scene == "" {
		if err := r.VisitSounds(base, false, func(sound Sound) error {
			item, err := r.base.tx.listeningCoverage(sourceForSound(sound), hasReports)
			if err == nil {
				coverage = append(coverage, item)
			}
			return err
		}); err != nil {
			return nil, err
		}
	}
	if hasReports {
		reports, err := r.base.ListeningReports()
		if err != nil {
			return nil, err
		}
		type recordingKey struct{ ref, stage, digest string }
		seen := make(map[recordingKey]bool)
		for _, report := range reports {
			sources := []PlaybackSource{report.Source}
			visitPlaybackSegments(report.Segments, func(segment PlaybackSegment) error {
				sources = append(sources, segment.Source)
				return nil
			})
			for _, source := range sources {
				key := recordingKey{source.Ref, source.Stage, source.Digest}
				if source.Ref == "" || source.Stage == RawReviewStage || source.Stage == SoundStage || source.Stage == EditReviewStage || source.Stage == MixReviewStage || seen[key] || (scene != "" && ScenePrefix+scene != source.Scene) {
					continue
				}
				seen[key] = true
				item, err := r.base.tx.listeningCoverage(source, true)
				if err != nil {
					return nil, err
				}
				coverage = append(coverage, item)
			}
		}
	}
	coverage, err = r.appendEditCoverage(coverage, scene, base, hasReports)
	if err != nil {
		return nil, err
	}
	return r.appendMixCoverage(coverage, scene, base, hasReports, options)
}

func (c *catalogTx) listeningCoverage(source PlaybackSource, hasReports bool) (ListeningCoverage, error) {
	item := ListeningCoverage{Digest: source.Digest, Ref: source.Ref, Scene: source.Scene, Stage: source.Stage, Status: "unknown", TotalFrames: source.Frames}
	var mergedEnd int64
	addGap := func(end int64) {
		if item.FirstUnheard == nil && mergedEnd < end {
			gap := playbackRange(mergedEnd, end, source.SampleRate)
			item.FirstUnheard = &gap
		}
	}
	if hasReports {
		rows, err := c.Query(`SELECT start_frame, end_frame FROM listening_ranges
			JOIN listening_reports ON listening_reports.id = listening_ranges.report_id
			WHERE ref = ? AND stage = ? AND digest = ? AND withdrawn_reason IS NULL ORDER BY start_frame, end_frame`,
			source.Ref, source.Stage, source.Digest)
		if err != nil {
			return item, err
		}
		defer rows.Close()
		for rows.Next() {
			var start, end int64
			if err := rows.Scan(&start, &end); err != nil {
				return item, err
			}
			start, end = min(start, source.Frames), min(end, source.Frames)
			addGap(start)
			item.CoveredFrames += max(0, end-max(start, mergedEnd))
			mergedEnd = max(mergedEnd, end)
		}
		if err := rows.Err(); err != nil {
			return item, err
		}
	}
	addGap(source.Frames)
	switch {
	case item.CoveredFrames == 0:
	case item.FirstUnheard == nil:
		item.Status = "complete"
	default:
		item.Status = "partial"
	}
	return item, nil
}
