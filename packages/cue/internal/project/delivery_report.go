package project

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

type DeliveryReport struct {
	Ref              string                  `json:"ref"`
	Render           string                  `json:"render"`
	Revision         string                  `json:"revision"`
	Digest           string                  `json:"digest"`
	Settings         MasterProfile           `json:"settings"`
	Media            string                  `json:"media"`
	Approval         ApprovalStatus          `json:"approval"`
	Scenes           []DeliveryReportScene   `json:"scenes"`
	Findings         []AuditFinding          `json:"findings"`
	ConfirmedCharges []DeliveryRecordingCost `json:"confirmed_charges"`
	OpenHolds        []DeliveryRecordingCost `json:"open_holds"`
}

type DeliveryRecordingCost struct {
	Take         string `json:"take"`
	ChargeMicros *int64 `json:"charge_micros,omitempty"`
	HoldMicros   *int64 `json:"hold_micros,omitempty"`
}

type DeliveryReportScene struct {
	Scene      string           `json:"scene"`
	Artifact   MixArtifactRef   `json:"artifact"`
	Takes      []MixArtifactRef `json:"takes"`
	OpenIssues []DeliveryIssue  `json:"open_issues"`
	Unheard    []PlaybackRange  `json:"unheard"`
	Approvals  []ApprovalStatus `json:"approvals"`
}

type DeliveryIssue struct {
	Ref   string `json:"ref"`
	State string `json:"state"`
}

func (r *ChangeRun) DeliveryReport(ctx context.Context, delivery Delivery, base bool) (DeliveryReport, error) {
	saved, err := r.base.tx.programRenderForPublication(delivery.Render)
	if err != nil {
		return DeliveryReport{}, err
	}
	report := DeliveryReport{
		Ref: delivery.Ref, Render: saved.Ref, Revision: saved.Manifest.InputRevision,
		Digest: saved.Digest, Settings: delivery.Settings, Media: "intact",
		Scenes: []DeliveryReportScene{}, Findings: []AuditFinding{},
	}
	masterErr := r.storage.verifyMasterWAVChecked(saved.Ref, saved.Digest, ctx.Err)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if masterErr != nil {
		report.Media = "damaged"
		report.finding("DAMAGED_FILE", delivery.Ref, "Restore the exact retained master.")
	}
	if err := r.observe(decisionReadPrefix + delivery.Ref); err != nil {
		return report, err
	}
	report.Approval, err = r.base.tx.deliveryApproval(delivery, masterErr)
	if err != nil {
		return report, err
	}
	approvals, err := r.decisionView(base)
	if err != nil {
		return report, err
	}
	issues, err := r.Issues(base)
	if err != nil {
		return report, err
	}
	issuesByScene := make(map[string][]DeliveryIssue)
	for _, issue := range issues {
		if err := r.observe(IssuePrefix + issue.ID); err != nil {
			return report, err
		}
		if openDeliveryIssue(issue) {
			key := ScenePrefix + programSceneID(issue.Scene)
			issuesByScene[key] = append(issuesByScene[key], DeliveryIssue{IssuePrefix + issue.ID, "open"})
		}
	}

	ranges, err := r.base.deliveryHeardRanges()
	if err != nil {
		return report, err
	}
	verified := make(map[string]error)
	for i, chapter := range saved.Manifest.Chapters {
		id := programSceneID(chapter.Scene)
		artifact := saved.ChapterArtifacts[id]
		entry := DeliveryReportScene{
			Scene: chapter.Scene, Artifact: artifact,
			Takes: []MixArtifactRef{}, OpenIssues: append([]DeliveryIssue{}, issuesByScene[chapter.Scene]...),
			Unheard: ranges.chapterUnheard(delivery.Ref, saved, chapter), Approvals: []ApprovalStatus{},
		}
		if err := r.storage.verifyMasterWAVChecked(artifact.Ref, artifact.Digest, ctx.Err); err != nil {
			if stopped := ctx.Err(); stopped != nil {
				return report, stopped
			}
			report.finding("DAMAGED_FILE", artifact.Ref, "Restore the exact retained chapter for "+chapter.Scene+".")
		}
		if err := r.reportDeliveryTakes(ctx, &report, &entry, chapter, saved, i, verified); err != nil {
			return report, err
		}

		scene, err := r.Scene(id, base, true)
		switch {
		case errors.Is(err, ErrSceneMissing):
			report.finding("MISSING_SCENE", chapter.Scene, "The scene is absent from the active program.")
		case err != nil:
			return report, err
		default:
			if scene.Retired {
				report.finding("MISSING_SCENE", chapter.Scene, "The scene is retired from the active program.")
			}
			if err := r.reportDeliveryScene(&report, &entry, delivery, approvals, id, base); err != nil {
				return report, err
			}
		}
		report.Scenes = append(report.Scenes, entry)
	}
	err = r.base.tx.reportDeliveryCosts(&report, delivery.Selections)
	return report, err
}

func (tx *catalogTx) reportDeliveryCosts(report *DeliveryReport, selections map[string][]takeSelection) error {
	report.ConfirmedCharges = []DeliveryRecordingCost{}
	report.OpenHolds = []DeliveryRecordingCost{}
	takes := map[string]bool{}
	for _, scene := range report.Scenes {
		for _, take := range scene.Takes {
			takes[take.Ref] = true
		}
		for _, selection := range selections[scene.Scene] {
			takes[selection.Take] = true
		}
	}
	if len(takes) == 0 {
		return nil
	}
	attempts, err := tx.spendAttempts()
	if err != nil {
		return err
	}
	for _, attempt := range attempts {
		if !takes[attempt.Take] {
			continue
		}
		if attempt.ChargeMicros != nil {
			report.ConfirmedCharges = append(report.ConfirmedCharges, DeliveryRecordingCost{Take: attempt.Take, ChargeMicros: attempt.ChargeMicros})
		} else if attempt.HoldMicros != nil {
			report.OpenHolds = append(report.OpenHolds, DeliveryRecordingCost{Take: attempt.Take, HoldMicros: attempt.HoldMicros})
		}
	}
	return nil
}

func (r *ChangeRun) reportDeliveryTakes(ctx context.Context, report *DeliveryReport, entry *DeliveryReportScene, chapter ProgramChapter, saved savedProgramRender, index int, verified map[string]error) error {
	pins := make(map[string]string)
	if saved.Arrangement != nil && index < len(saved.Arrangement.Scenes) {
		assets := saved.Arrangement.Scenes[index].Mix.deliveryAssets()
		for _, placement := range saved.Arrangement.Placements {
			if chapter.StartFrame < placement.EndFrame && placement.StartFrame < chapter.EndFrame {
				assets = placement.Input.appendAssets(assets)
			}
		}
		for _, asset := range assets {
			pins[asset.Ref] = asset.Digest
			if !strings.HasPrefix(asset.Ref, TakePrefix) {
				if err := r.verifyDeliveryAsset(ctx, asset, verified); err != nil {
					if stopped := ctx.Err(); stopped != nil {
						return stopped
					}
					report.finding("DAMAGED_FILE", asset.Ref, "Restore the exact retained audio used in "+chapter.Scene+".")
				}
			}
		}
	}
	for _, ref := range chapter.Takes {
		take, err := r.base.tx.requireTake(ref)
		if errors.Is(err, ErrTakeMissing) {
			entry.Takes = append(entry.Takes, MixArtifactRef{Ref: ref, Digest: pins[ref]})
			report.finding("DAMAGED_FILE", ref, "The retained take used in "+chapter.Scene+" is missing.")
			continue
		}
		if err != nil {
			return err
		}
		asset := assetForTake(take)
		if pin := pins[ref]; pin != "" {
			asset.Digest = pin
		}
		entry.Takes = append(entry.Takes, MixArtifactRef{Ref: ref, Digest: asset.Digest})
		if err := r.verifyDeliveryAsset(ctx, asset, verified); err != nil {
			if stopped := ctx.Err(); stopped != nil {
				return stopped
			}
			report.finding("DAMAGED_FILE", ref, "Restore the exact retained take used in "+chapter.Scene+".")
		}
	}
	return nil
}

func (r *ChangeRun) verifyDeliveryAsset(ctx context.Context, asset audioAsset, verified map[string]error) error {
	err, checked := verified[asset.name()]
	if !checked {
		err = asset.verifyChecked(r.storage, ctx.Err)
		verified[asset.name()] = err
	}
	return err
}

func (r *ChangeRun) reportDeliveryScene(report *DeliveryReport, entry *DeliveryReportScene, delivery Delivery, approvals *approvalView, id string, base bool) error {
	for _, selection := range delivery.Selections[entry.Scene] {
		current, err := r.takeSelection(id, selection.Job, base)
		if err != nil {
			return err
		}
		if current != selection.Take {
			report.finding("OLD_SELECTION", entry.Scene, "The delivery used "+selection.Take+" for "+selection.Job+".")
		}
	}
	targets, err := approvals.sceneTargets(id)
	if err != nil {
		return err
	}
	for _, take := range entry.Takes {
		if _, err := r.base.tx.requireTake(take.Ref); err == nil {
			targets = append(targets, take.Ref)
		} else if !errors.Is(err, ErrTakeMissing) {
			return err
		}
	}
	for _, target := range targets {
		if err := r.observeDecisionTarget(target); err != nil {
			return err
		}
	}
	entry.Approvals, err = approvals.statusesFor(targets)
	for _, status := range entry.Approvals {
		if status.State == ApprovalStale || status.staleApproval {
			report.finding("STALE_APPROVAL", status.Target, "Review the current version before approving.")
		}
	}
	return err
}

func (r *DeliveryReport) finding(code, target, hint string) {
	finding := AuditFinding{Code: code, Target: target, Hint: hint}
	if !slices.ContainsFunc(r.Findings, func(prior AuditFinding) bool {
		return prior.Code == code && prior.Target == target && prior.Hint == hint
	}) {
		r.Findings = append(r.Findings, finding)
	}
}

type deliveryHeardRanges map[MixArtifactRef][]ReviewSpan

func (v *Inspection) deliveryHeardRanges() (deliveryHeardRanges, error) {
	heard, err := v.ListeningReports()
	if err != nil {
		return nil, err
	}
	ranges := make(deliveryHeardRanges)
	err = visitHeardWindows(heard, func(source PlaybackSource, span PlaybackRange) error {
		if source.Stage == renderPlaybackStage || source.Stage == DeliveryReviewStage {
			key := MixArtifactRef{Ref: source.Ref, Digest: source.Digest}
			ranges[key] = append(ranges[key], span.ReviewSpan)
		}
		return nil
	})
	return ranges, err
}

func (r deliveryHeardRanges) chapterUnheard(ref string, saved savedProgramRender, chapter ProgramChapter) []PlaybackRange {
	artifact := saved.ChapterArtifacts[programSceneID(chapter.Scene)]
	delivery := MixArtifactRef{Ref: ref, Digest: saved.Digest}
	master := slices.Concat(r[saved.MixArtifactRef], r[delivery])
	heard := slices.Clone(r[artifact])
	length := chapter.EndFrame - chapter.StartFrame
	for _, span := range master {
		in := max(0, span.StartFrame-chapter.StartFrame)
		out := min(length, span.EndFrame-chapter.StartFrame)
		if out > in {
			heard = append(heard, ReviewSpan{in, out})
		}
	}
	unheard := []PlaybackRange{}
	var cursor int64
	for _, span := range mergeEditSpans(heard) {
		if cursor < span.StartFrame {
			unheard = append(unheard, playbackRange(cursor, span.StartFrame, mix.WorkingRate))
		}
		cursor = span.EndFrame
	}
	if cursor < length {
		unheard = append(unheard, playbackRange(cursor, length, mix.WorkingRate))
	}
	return unheard
}

type DeliveryImpact struct {
	Ref     string                     `json:"ref"`
	Render  string                     `json:"render"`
	Unheard map[string][]PlaybackRange `json:"unheard"`
}

func (r *ChangeRun) publicationImpact() ([]DeliveryImpact, error) {
	ranges, err := r.base.deliveryHeardRanges()
	if err != nil {
		return nil, err
	}
	impacts := make([]DeliveryImpact, 0, len(r.publications))
	for _, staged := range r.publications {
		saved, err := r.base.tx.programRenderForPublication(staged.Render)
		if err != nil {
			return nil, err
		}
		impact := DeliveryImpact{Ref: staged.Delivery, Render: staged.Render, Unheard: make(map[string][]PlaybackRange)}
		for _, chapter := range saved.Manifest.Chapters {
			if missing := ranges.chapterUnheard(staged.Delivery, saved, chapter); len(missing) > 0 {
				impact.Unheard[chapter.Scene] = missing
			}
		}
		impacts = append(impacts, impact)
	}
	return impacts, nil
}
