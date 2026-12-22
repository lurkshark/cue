package project

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	RawReviewStage      = "raw"
	reviewPageSeconds   = 20
	reviewStrideSeconds = 18
)

var (
	ErrReviewPage   = errors.New("review page is outside the recording")
	ErrHeardRange   = errors.New("heard range is empty or outside the recording")
	ErrHeardNote    = errors.New("a heard report requires a nonblank UTF-8 note")
	ErrReviewSource = errors.New("review audio does not match the retained original")
	ErrReviewCache  = errors.New("cannot save prepared review audio")
)

type ReviewSpan struct {
	StartFrame int64 `json:"start_frame"`
	EndFrame   int64 `json:"end_frame"`
}

type ReviewPage struct {
	ReviewSpan
	Page   int64           `json:"page"`
	CueIDs []string        `json:"cue_ids"`
	Take   Take            `json:"-"`
	Policy EditorialPolicy `json:"-"`
}

func (p *Project) ReviewPage(ref string, number int64) (Identity, ReviewPage, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, ReviewPage{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return Identity{}, ReviewPage{}, err
	}
	lastPage := reviewPageFor(take.Frames-1, take.SampleRate)
	if number < 1 || number > lastPage {
		return Identity{}, ReviewPage{}, fmt.Errorf("%w: choose a page from 1 through %d", ErrReviewPage, lastPage)
	}
	start := (number - 1) * reviewStrideSeconds * take.SampleRate
	page := ReviewPage{
		Take: take, Page: number,
		ReviewSpan: ReviewSpan{start, start + min(reviewPageSeconds*take.SampleRate, take.Frames-start)},
	}
	page.CueIDs, err = tx.reviewCueIDs(take, page.ReviewSpan)
	if err != nil {
		return Identity{}, ReviewPage{}, err
	}
	if number == 1 {
		interview, err := tx.interview()
		if err != nil {
			return Identity{}, ReviewPage{}, err
		}
		page.Policy = interview.Policy()
	}
	identity, err := tx.identity(p.initial)
	return identity, page, err
}

// reviewPageFor chooses the first page containing frame, retaining the most
// preceding context when the frame falls in the overlap.
func reviewPageFor(frame, rate int64) int64 {
	width := reviewPageSeconds * rate
	if frame < width {
		return 1
	}
	return 2 + (frame-width)/(reviewStrideSeconds*rate)
}

func (c *catalogTx) reviewCueIDs(take Take, span ReviewSpan) ([]string, error) {
	if take.Job != performanceJob {
		// An isolated sound starts at its own origin, regardless of its scene placement.
		return []string{take.Job}, nil
	}
	stored, err := c.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
	if err != nil {
		return nil, err
	}
	scene, err := stored.document()
	if err != nil {
		return nil, err
	}
	strategy, err := c.frozenStrategy()
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, cue := range scene.Cues {
		if strategy == "layered-scene@1" && cue.Kind != "dialogue" && cue.Kind != "pause" {
			continue
		}
		if cue.StartMS != nil {
			start := media.FrameAtMS(*cue.StartMS, take.SampleRate)
			endMS := *cue.StartMS + min(cue.DurationMS, math.MaxInt64-*cue.StartMS)
			end := media.FrameAtMS(endMS, take.SampleRate)
			// A timed cue without a duration identifies a point on the timeline.
			if start >= span.EndFrame || (end <= span.StartFrame && start < span.StartFrame) {
				continue
			}
		}
		ids = append(ids, cue.ID)
	}
	return ids, nil
}

const reviewObservationsSchema = `
CREATE TABLE review_observations (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL,
	digest TEXT NOT NULL,
	stage TEXT NOT NULL,
	start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
	end_ms INTEGER NOT NULL CHECK (end_ms > start_ms),
	start_frame INTEGER NOT NULL CHECK (start_frame >= 0),
	end_frame INTEGER NOT NULL CHECK (end_frame > start_frame),
	actor TEXT NOT NULL,
	note TEXT NOT NULL
) STRICT;
CREATE INDEX review_observations_coverage ON review_observations (ref, stage, digest, start_frame, end_frame);`

type ReviewObservation struct {
	Ref     string `json:"ref"`
	Digest  string `json:"digest"`
	Stage   string `json:"stage"`
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Actor   string `json:"actor"`
	Note    string `json:"note"`
}

func (p *Project) ReportHeard(ref, digest, note string, startMS, endMS int64) (Identity, ReviewObservation, error) {
	if strings.TrimSpace(note) == "" || !utf8.ValidString(note) {
		return Identity{}, ReviewObservation{}, ErrHeardNote
	}
	_, take, err := p.ShowTake(ref)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if digest != take.Digest {
		return Identity{}, ReviewObservation{}, ErrReviewSource
	}
	if startMS < 0 || endMS <= startMS || endMS > take.DurationMS {
		return Identity{}, ReviewObservation{}, ErrHeardRange
	}
	start := media.FrameAtMS(startMS, take.SampleRate)
	end := min(take.Frames, media.FrameAtMS(endMS, take.SampleRate))
	if end <= start {
		return Identity{}, ReviewObservation{}, ErrHeardRange
	}
	// Takes are immutable. Verify the bytes before taking the catalog write lock.
	if err := p.verifyOriginal(take); err != nil {
		return Identity{}, ReviewObservation{}, fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if tx == nil {
		return Identity{}, ReviewObservation{}, ErrTakeMissing
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if !tx.hasReviewObservations {
		if _, err := tx.Exec(reviewObservationsSchema); err != nil {
			return Identity{}, ReviewObservation{}, err
		}
	}
	observation := ReviewObservation{take.Ref, digest, RawReviewStage, startMS, endMS, "agent", note}
	if _, err := tx.Exec(`INSERT INTO review_observations
		(ref, digest, stage, start_ms, end_ms, start_frame, end_frame, actor, note) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observation.Ref, observation.Digest, observation.Stage, startMS, endMS, start, end, observation.Actor, observation.Note); err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	return identity, observation, tx.Commit()
}

func (p *Project) TakeReviewHistory(ref string) (Identity, []ReviewObservation, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return Identity{}, nil, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	history, err := tx.reviewHistory(take)
	return identity, history, err
}

func (c *catalogTx) reviewHistory(take Take) ([]ReviewObservation, error) {
	history := []ReviewObservation{}
	if !c.hasReviewObservations {
		return history, nil
	}
	rows, err := c.Query(`SELECT start_ms, end_ms, actor, note FROM review_observations
		WHERE ref = ? AND stage = ? AND digest = ? ORDER BY position`, take.Ref, RawReviewStage, take.Digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		observation := ReviewObservation{Ref: take.Ref, Digest: take.Digest, Stage: RawReviewStage}
		if err := rows.Scan(&observation.StartMS, &observation.EndMS, &observation.Actor, &observation.Note); err != nil {
			return nil, err
		}
		history = append(history, observation)
	}
	return history, rows.Err()
}

type ReviewCoverage struct {
	Ref           string      `json:"ref"`
	Digest        string      `json:"digest"`
	Stage         string      `json:"stage"`
	Status        string      `json:"status"`
	CoveredFrames int64       `json:"covered_frames"`
	TotalFrames   int64       `json:"total_frames"`
	Uncovered     *ReviewSpan `json:"-"`
	sampleRate    int64
}

func (r ReviewCoverage) ResumePage() int64 {
	return reviewPageFor(r.Uncovered.StartFrame, r.sampleRate)
}

func (c *catalogTx) takeCoverage(take Take) (ReviewCoverage, error) {
	coverage := ReviewCoverage{
		Ref: take.Ref, Digest: take.Digest, Stage: RawReviewStage, Status: "unknown",
		TotalFrames: take.Frames, sampleRate: take.SampleRate,
	}
	var coveredEnd int64
	if c.hasReviewObservations {
		rows, err := c.Query(`SELECT start_frame, end_frame FROM review_observations
			WHERE ref = ? AND stage = ? AND digest = ? ORDER BY start_frame, end_frame`, take.Ref, RawReviewStage, take.Digest)
		if err != nil {
			return ReviewCoverage{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var start, end int64
			if err := rows.Scan(&start, &end); err != nil {
				return ReviewCoverage{}, err
			}
			if start > coveredEnd && coverage.Uncovered == nil {
				coverage.Uncovered = &ReviewSpan{coveredEnd, start}
			}
			coverage.CoveredFrames += max(0, end-max(start, coveredEnd))
			coveredEnd = max(coveredEnd, end)
		}
		if err := rows.Err(); err != nil {
			return ReviewCoverage{}, err
		}
	}
	if coverage.Uncovered == nil && coveredEnd < take.Frames {
		coverage.Uncovered = &ReviewSpan{coveredEnd, take.Frames}
	}
	if coverage.CoveredFrames > 0 {
		coverage.Status = "partial"
		if coverage.Uncovered == nil {
			coverage.Status = "complete"
		}
	}
	return coverage, nil
}
