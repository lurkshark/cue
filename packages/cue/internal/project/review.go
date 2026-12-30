package project

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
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
	ErrReviewPage          = errors.New("review page is outside the recording")
	ErrHeardRange          = errors.New("heard range is empty or outside the recording")
	ErrHeardNote           = errors.New("a heard report requires a nonblank UTF-8 note")
	ErrReviewSource        = errors.New("review audio does not match the retained original")
	ErrReviewCache         = errors.New("cannot save prepared review audio")
	ErrObservationNotFound = errors.New("heard report not found for this reference")
	ErrWithdrawalReason    = errors.New("withdrawing a heard report requires a nonblank UTF-8 reason")
)

type ReviewSpan struct {
	StartFrame int64 `json:"start_frame"`
	EndFrame   int64 `json:"end_frame"`
}

type ReviewPage struct {
	ReviewSpan
	Page                int64                `json:"page"`
	CueIDs              []string             `json:"cue_ids"`
	Transitions         []ProgramOverlap     `json:"transitions,omitempty"`
	TimeMap             *media.MixTimeMap    `json:"time_map,omitempty"`
	Source              ReviewSource         `json:"-"`
	Policy              EditorialPolicy      `json:"-"`
	PronunciationChecks []PronunciationCheck `json:"pronunciation_checks,omitempty"`
}

type ReviewSource struct {
	Ref, Scene, Stage string
	media.ProbeResult
	Policy   *EditorialPolicy `json:"-"`
	take     *Take
	edit     *PerformanceEdit
	mix      *placementMix
	delivery *ProgramManifest
}

func rawReviewSource(take Take) ReviewSource {
	return ReviewSource{Ref: take.Ref, Scene: take.Scene, Stage: RawReviewStage, ProbeResult: take.ProbeResult, take: &take}
}

func editedReviewSource(edit *PerformanceEdit, take Take) ReviewSource {
	return ReviewSource{Ref: edit.Ref, Scene: edit.Scene, Stage: EditReviewStage, ProbeResult: edit.Probe(), take: &take, edit: edit}
}

func (c *catalogTx) reviewSource(ref string) (ReviewSource, error) {
	if strings.HasPrefix(ref, DeliveryPrefix) {
		saved, err := c.deliveryRender(ref)
		if err != nil {
			return ReviewSource{}, err
		}
		return saved.delivery(c.projectID).reviewSource(), nil
	}
	if strings.HasPrefix(ref, MixArtifactPrefix) {
		return c.programRepairSource(ref)
	}
	if strings.HasPrefix(ref, PlacementMixPrefix) {
		mix, err := c.placementMix("ref", ref)
		if err != nil {
			return ReviewSource{}, err
		}
		if mix == nil || mix.frames == 0 {
			return ReviewSource{}, sceneProblem(ErrPlacementMixMissing, ref, "use a mix reference from cue status")
		}
		return mix.reviewSource(), nil
	}
	if strings.HasPrefix(ref, EditPrefix) {
		edit, take, err := c.requirePerformanceEdit(ref)
		if err != nil {
			return ReviewSource{}, err
		}
		return editedReviewSource(edit, take), nil
	}
	take, err := c.requireTake(ref)
	return rawReviewSource(take), err
}

func (p *Project) ShowReviewSource(ref string) (Identity, ReviewSource, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, ReviewSource{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	source, err := tx.reviewSource(ref)
	if err != nil {
		return Identity{}, ReviewSource{}, err
	}
	if source.Scene != "" || source.Stage == DeliveryReviewStage {
		interview, err := tx.interview()
		if err != nil {
			return Identity{}, ReviewSource{}, err
		}
		policy := interview.Policy()
		source.Policy = &policy
	}
	id, err := tx.identity(p.initial)
	return id, source, err
}

func (p *Project) OpenReviewSource(source ReviewSource) (*os.File, error) {
	if source.delivery != nil {
		return p.openRenderWAV(source.Ref, source.Digest)
	}
	if source.Stage == ProgramReviewStage {
		return p.openStoredMedia(mixWAVName(source.Digest))
	}
	if source.mix != nil {
		return p.openStoredMedia(placementMixWAV(source.Digest))
	}
	if source.Stage == SoundStage {
		return p.openSoundWAV(Sound{Ref: source.Ref, Digest: source.Digest})
	}
	if source.edit != nil {
		if err := p.verifyOriginal(*source.take); err != nil {
			return nil, err
		}
		return p.openStoredMedia(editWAVName(source.Ref))
	}
	return p.OpenTakeOriginal(*source.take)
}

func (p *Project) verifyReviewSource(source ReviewSource) error {
	if source.delivery != nil {
		return p.verifyMasterWAV(source.Ref, source.Digest)
	}
	if source.Stage == ProgramReviewStage {
		return p.verifyMedia(mixWAVName(source.Digest), source.Digest)
	}
	if source.mix != nil {
		return p.verifyMedia(placementMixWAV(source.Digest), source.Digest)
	}
	if source.edit == nil {
		return p.verifyOriginal(*source.take)
	}
	if err := p.verifyPerformanceInputs(*source.take, source.edit); err != nil {
		return sceneProblem(ErrReviewSource, source.Ref, err.Error())
	}
	return nil
}

func (p *Project) ReviewPage(ref string, number int64) (Identity, ReviewPage, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, ReviewPage{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	source, err := tx.reviewSource(ref)
	if err != nil {
		return Identity{}, ReviewPage{}, err
	}
	lastPage := reviewPageFor(source.Frames-1, source.SampleRate)
	if number < 1 || number > lastPage {
		return Identity{}, ReviewPage{}, fmt.Errorf("%w: choose a page from 1 through %d", ErrReviewPage, lastPage)
	}
	start := (number - 1) * reviewStrideSeconds * source.SampleRate
	page := ReviewPage{
		Source: source, Page: number,
		ReviewSpan: ReviewSpan{start, start + min(reviewPageSeconds*source.SampleRate, source.Frames-start)},
	}
	if source.delivery != nil {
		page.Transitions = slices.DeleteFunc(slices.Clone(source.delivery.Transitions), func(t ProgramOverlap) bool {
			return t.EndFrame <= page.StartFrame || t.StartFrame >= page.EndFrame
		})
	} else if source.edit != nil {
		page.TimeMap = &media.MixTimeMap{Spans: reviewContributors(source.edit.Spans, page.ReviewSpan)}
	} else if source.mix != nil {
		page.TimeMap = &media.MixTimeMap{Spans: reviewContributors(source.mix.spans, page.ReviewSpan)}
	}
	if source.delivery == nil {
		page.CueIDs, err = tx.reviewCueIDs(source, page.ReviewSpan)
	} else {
		page.CueIDs = []string{}
	}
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
	if err == nil && source.Scene != "" && (source.take == nil || source.take.Job == performanceJob) {
		view := Inspection{Identity: identity, tx: tx, project: p}
		page.PronunciationChecks, err = view.PronunciationChecks(source.Scene)
	}
	return identity, page, err
}

func reviewContributors(spans []media.AudioSpan, window ReviewSpan) []media.AudioSpan {
	clipped := []media.AudioSpan{}
	for _, span := range spans {
		start, end := max(window.StartFrame, span.ResultStart), min(window.EndFrame, span.ResultEnd)
		if start >= end {
			continue
		}
		if span.SourceDigest != "" {
			span.SourceStart += start - span.ResultStart
			span.SourceEnd -= span.ResultEnd - end
		}
		span.ResultStart, span.ResultEnd = start, end
		clipped = append(clipped, span)
	}
	return clipped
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

func (c *catalogTx) reviewCueIDs(source ReviewSource, span ReviewSpan) ([]string, error) {
	if source.take != nil && source.take.Job != performanceJob {
		// An isolated sound starts at its own origin, regardless of its scene placement.
		return []string{source.take.Job}, nil
	}
	stored, err := c.scene(strings.TrimPrefix(source.Scene, ScenePrefix))
	if err != nil {
		return nil, err
	}
	scene, err := stored.document()
	if err != nil {
		return nil, err
	}
	strategy, err := c.recordingStrategy()
	if err != nil {
		return nil, err
	}
	ids := []string{}
	var performanceSpans []media.AudioSpan
	if source.edit != nil {
		performanceSpans = source.edit.Spans
	} else if source.mix != nil {
		for _, part := range source.mix.spans {
			if part.Name == "" && part.SourceDigest != "" {
				performanceSpans = append(performanceSpans, part)
			}
		}
	}
	for _, cue := range scene.Cues {
		if strategy.Layout == layeredLayout && cue.Kind != "dialogue" && cue.Kind != "pause" {
			continue
		}
		if cue.StartMS != nil {
			start := media.FrameAtMS(*cue.StartMS, source.SampleRate)
			endMS := *cue.StartMS + min(cue.DurationMS, math.MaxInt64-*cue.StartMS)
			end := media.FrameAtMS(endMS, source.SampleRate)
			if source.edit != nil || len(performanceSpans) != 0 {
				for _, part := range projectEvidence(performanceSpans, start, max(start+1, end)) {
					window := part.window()
					if window.StartFrame < span.EndFrame && window.EndFrame > span.StartFrame {
						ids = append(ids, cue.ID)
						break
					}
				}
				continue
			}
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
CREATE TABLE IF NOT EXISTS review_observations (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL,
	digest TEXT NOT NULL,
	stage TEXT NOT NULL,
	start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
	end_ms INTEGER NOT NULL CHECK (end_ms > start_ms),
	start_frame INTEGER NOT NULL CHECK (start_frame >= 0),
	end_frame INTEGER NOT NULL CHECK (end_frame > start_frame),
	actor TEXT NOT NULL,
	note TEXT NOT NULL,
	withdrawn_reason TEXT
) STRICT;
CREATE INDEX IF NOT EXISTS review_observations_coverage ON review_observations (ref, stage, digest, start_frame, end_frame);`

type ReviewObservation struct {
	ID              string `json:"id"`
	Ref             string `json:"ref"`
	Digest          string `json:"digest"`
	Stage           string `json:"stage"`
	StartMS         int64  `json:"start_ms"`
	EndMS           int64  `json:"end_ms"`
	Actor           string `json:"actor"`
	Note            string `json:"note"`
	WithdrawnReason string `json:"withdrawn_reason,omitempty"`
	Scene           string `json:"-"`
}

const reviewObservationPrefix = "observation:"

func reviewObservationID(position int64) string {
	return reviewObservationPrefix + strconv.FormatInt(position, 10)
}

func (p *Project) ReportHeard(ref, digest, note string, startMS, endMS int64) (Identity, ReviewObservation, error) {
	if strings.TrimSpace(note) == "" || !utf8.ValidString(note) {
		return Identity{}, ReviewObservation{}, ErrHeardNote
	}
	_, source, err := p.ShowReviewSource(ref)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if digest != source.Digest {
		return Identity{}, ReviewObservation{}, ErrReviewSource
	}
	if startMS < 0 || endMS <= startMS || endMS > source.DurationMS {
		return Identity{}, ReviewObservation{}, ErrHeardRange
	}
	start := media.FrameAtMS(startMS, source.SampleRate)
	end := min(source.Frames, media.FrameAtMS(endMS, source.SampleRate))
	if end <= start {
		return Identity{}, ReviewObservation{}, ErrHeardRange
	}
	// Review sources are immutable. Verify the bytes before the catalog write lock.
	if err := p.verifyReviewSource(source); err != nil {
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
	observation := ReviewObservation{
		Ref: source.Ref, Digest: digest, Stage: source.Stage, StartMS: startMS, EndMS: endMS,
		Actor: "agent", Note: note, Scene: source.Scene,
	}
	result, err := tx.Exec(`INSERT INTO review_observations
		(ref, digest, stage, start_ms, end_ms, start_frame, end_frame, actor, note) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observation.Ref, observation.Digest, observation.Stage, startMS, endMS, start, end, observation.Actor, observation.Note)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	position, err := result.LastInsertId()
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	observation.ID = reviewObservationID(position)
	return identity, observation, tx.Commit()
}

func (p *Project) WithdrawHeard(ref, id, reason string) (Identity, ReviewObservation, error) {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, ReviewObservation{}, ErrWithdrawalReason
	}
	value, ok := strings.CutPrefix(id, reviewObservationPrefix)
	position, err := strconv.ParseInt(value, 10, 64)
	if !ok || err != nil || reviewObservationID(position) != id {
		return Identity{}, ReviewObservation{}, ErrObservationNotFound
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if tx == nil {
		return Identity{}, ReviewObservation{}, ErrObservationNotFound
	}
	defer tx.close()
	if !tx.hasReviewObservations {
		return Identity{}, ReviewObservation{}, ErrObservationNotFound
	}
	// A withdrawal corrects the report itself and needs no access to the audio.
	observation := ReviewObservation{ID: id, Ref: ref}
	err = tx.QueryRow(`SELECT digest, stage, start_ms, end_ms, actor, note, COALESCE(withdrawn_reason, '')
		FROM review_observations WHERE position = ? AND ref = ?`, position, ref).
		Scan(&observation.Digest, &observation.Stage, &observation.StartMS, &observation.EndMS,
			&observation.Actor, &observation.Note, &observation.WithdrawnReason)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, ReviewObservation{}, ErrObservationNotFound
	}
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	if observation.WithdrawnReason != "" {
		return identity, observation, nil
	}
	if _, err := tx.Exec(`UPDATE review_observations SET withdrawn_reason = ? WHERE position = ?`, reason, position); err != nil {
		return Identity{}, ReviewObservation{}, err
	}
	observation.WithdrawnReason = reason
	return identity, observation, tx.Commit()
}

func (c *catalogTx) reviewHistory(source ReviewSource) ([]ReviewObservation, error) {
	history := []ReviewObservation{}
	if !c.hasReviewObservations {
		return history, nil
	}
	rows, err := c.Query(`SELECT position, start_ms, end_ms, actor, note, COALESCE(withdrawn_reason, '') FROM review_observations
		WHERE ref = ? AND stage = ? AND digest = ? ORDER BY position`, source.Ref, source.Stage, source.Digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var position int64
		observation := ReviewObservation{Ref: source.Ref, Digest: source.Digest, Stage: source.Stage}
		if err := rows.Scan(&position, &observation.StartMS, &observation.EndMS, &observation.Actor, &observation.Note, &observation.WithdrawnReason); err != nil {
			return nil, err
		}
		observation.ID = reviewObservationID(position)
		history = append(history, observation)
	}
	return history, rows.Err()
}

type ReviewCoverage struct {
	Ref              string      `json:"ref"`
	Digest           string      `json:"digest"`
	Stage            string      `json:"stage"`
	Status           string      `json:"status"`
	CoveredFrames    int64       `json:"covered_frames"`
	TotalFrames      int64       `json:"total_frames"`
	Clock            string      `json:"clock"`
	SourceSampleRate int64       `json:"source_sample_rate,omitempty"`
	SampleRate       int64       `json:"sample_rate,omitempty"`
	Unavailable      bool        `json:"unavailable,omitempty"`
	HasReports       bool        `json:"-"`
	Uncovered        *ReviewSpan `json:"-"`
}

func (r ReviewCoverage) ResumePage() int64 {
	return reviewPageFor(r.Uncovered.StartFrame, max(r.SourceSampleRate, r.SampleRate))
}

func ReviewClock(stage string) string {
	switch stage {
	case RawReviewStage:
		return "source"
	case DeliveryReviewStage, ProgramReviewStage:
		return ProgramReviewStage
	case MixReviewStage:
		return "chapter"
	default:
		return stage
	}
}

func (c *catalogTx) takeCoverage(take Take) (ReviewCoverage, error) {
	return c.reviewCoverage(rawReviewSource(take))
}

func (c *catalogTx) appendSelectionCoverage(list []ReviewCoverage, take Take, strategy Strategy) ([]ReviewCoverage, error) {
	raw, err := c.takeCoverage(take)
	if err != nil {
		return nil, err
	}
	list = append(list, raw)
	if take.Job != performanceJob || strategy.Layout != integratedLayout {
		return list, nil
	}
	edit, err := c.currentEdit(take)
	if err != nil || edit == nil {
		return list, err
	}
	coverage, err := c.reviewCoverage(editedReviewSource(edit, take))
	return append(list, coverage), err
}

func (c *catalogTx) reviewCoverage(source ReviewSource) (ReviewCoverage, error) {
	return c.measureReview(source, nil)
}

type reviewIntervals struct {
	Heard     []ReviewSpan `json:"heard"`
	Uncovered []ReviewSpan `json:"uncovered"`
}

// The audit needs every interval. Ordinary handoffs retain only the first gap.
func (c *catalogTx) measureReview(source ReviewSource, intervals *reviewIntervals) (ReviewCoverage, error) {
	coverage := ReviewCoverage{
		Ref: source.Ref, Digest: source.Digest, Stage: source.Stage, Status: "unknown",
		TotalFrames: source.Frames, Clock: ReviewClock(source.Stage),
	}
	if source.Stage == RawReviewStage {
		coverage.SourceSampleRate = source.SampleRate
	} else {
		coverage.SampleRate = source.SampleRate
	}
	recordGap := func(start, end int64) {
		if start >= end {
			return
		}
		gap := ReviewSpan{start, end}
		if coverage.Uncovered == nil {
			coverage.Uncovered = &gap
		}
		if intervals != nil {
			intervals.Uncovered = append(intervals.Uncovered, gap)
		}
	}
	var coveredEnd int64
	if c.hasReviewObservations {
		rows, err := c.Query(`SELECT start_frame, end_frame, withdrawn_reason IS NOT NULL FROM review_observations
			WHERE ref = ? AND stage = ? AND digest = ? ORDER BY start_frame, end_frame`, source.Ref, source.Stage, source.Digest)
		if err != nil {
			return ReviewCoverage{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var start, end int64
			var withdrawn bool
			if err := rows.Scan(&start, &end, &withdrawn); err != nil {
				return ReviewCoverage{}, err
			}
			coverage.HasReports = true
			if withdrawn {
				continue
			}
			recordGap(coveredEnd, start)
			if intervals != nil {
				if n := len(intervals.Heard); n > 0 && start <= coveredEnd {
					intervals.Heard[n-1].EndFrame = max(coveredEnd, end)
				} else {
					intervals.Heard = append(intervals.Heard, ReviewSpan{start, end})
				}
			}
			coverage.CoveredFrames += max(0, end-max(start, coveredEnd))
			coveredEnd = max(coveredEnd, end)
		}
		if err := rows.Err(); err != nil {
			return ReviewCoverage{}, err
		}
	}
	recordGap(coveredEnd, source.Frames)
	if coverage.CoveredFrames > 0 {
		coverage.Status = "partial"
		if coverage.Uncovered == nil {
			coverage.Status = "complete"
		}
	}
	return coverage, nil
}
