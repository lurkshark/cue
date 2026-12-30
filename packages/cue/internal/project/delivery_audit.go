package project

import (
	"context"
	"strings"
)

// The receipt names the saved artifacts. SelectedTakes and Approvals describe
// the project at the same starting snapshot as the optional cold render.
type DeliveryAudit struct {
	Master     auditMaster     `json:"master"`
	Chapters   []auditChapter  `json:"chapters"`
	Cold       *coldProgram    `json:"cold,omitempty"`
	Review     []auditReview   `json:"review"`
	Approvals  []auditApproval `json:"approvals"`
	OpenIssues []auditIssue    `json:"open_issues"`
	Repairs    []auditIssue    `json:"repairs"`
	Billing    auditBilling    `json:"billing"`
	Findings   []AuditFinding  `json:"findings"`
}

type AuditFinding struct {
	Code     string   `json:"code"`
	Target   string   `json:"target"`
	Hint     string   `json:"hint"`
	NextArgs []string `json:"next_args,omitempty"`
}

type auditMaster struct {
	MixArtifactRef
	Frames        int64         `json:"frames"`
	Status        string        `json:"status"`
	InputRevision string        `json:"input_revision"`
	Settings      MasterProfile `json:"settings"`
}

type auditChapter struct {
	ProgramChapter
	ArtifactRef    string            `json:"artifact_ref,omitempty"`
	ArtifactDigest string            `json:"artifact_digest"`
	Status         string            `json:"status,omitempty"`
	RenderedTakes  map[string]string `json:"rendered_takes,omitempty"`
	SelectedTakes  []auditTake       `json:"selected_takes,omitempty"`
}

type auditTake struct {
	Take
	RequestReuse
}

type auditReview struct {
	ReviewCoverage
	reviewIntervals
}

type auditApproval struct {
	ApprovalStatus
	Decision *DecisionEvent `json:"decision,omitempty"`
}

type auditIssue struct {
	ID               string             `json:"id"`
	Scene            string             `json:"scene"`
	Ref              string             `json:"ref"`
	IssueVersion     string             `json:"issue_version"`
	Resolution       *IssueResolution   `json:"resolution,omitempty"`
	PriorResolutions []IssueResolution  `json:"prior_resolutions,omitempty"`
	Verification     *IssueVerification `json:"verification,omitempty"`
}

type auditBilling struct {
	ExternalCharges []ExternalCharge `json:"external_charges"`
	Budget          SpendBudget      `json:"budget"`
	Jobs            []auditJob       `json:"jobs"`
}

type auditJob struct {
	SpendAttempt
	BillingState string `json:"billing_state"`
}

func (a *DeliveryAudit) finding(code, target, hint string) {
	a.Findings = append(a.Findings, AuditFinding{Code: code, Target: target, Hint: hint})
}

func (p *Project) AuditDelivery(cold bool) (Identity, DeliveryAudit, error) {
	a := DeliveryAudit{Findings: []AuditFinding{}, OpenIssues: []auditIssue{}, Repairs: []auditIssue{}}
	snapshot, err := p.inspectProgram(context.Background())
	if err != nil {
		return Identity{}, a, err
	}
	defer snapshot.Close()
	v := snapshot.Inspection
	saved, err := v.tx.latestProgramRender()
	if err != nil {
		return v.Identity, a, err
	}
	if saved.Ref == "" {
		return v.Identity, a, sceneProblem(ErrProgramMissing, "program", "render the program before auditing a delivery")
	}
	delivery := saved.delivery(v.Project)
	a.Master = auditMaster{delivery.MixArtifactRef, saved.Manifest.Frames, "verified", saved.Manifest.InputRevision, delivery.Settings}
	masterErr := p.verifyProgramMaster(saved)
	if masterErr != nil {
		a.Master.Status = "unavailable"
		a.finding("MASTER_UNAVAILABLE", delivery.Ref, "Restore the exact master WAV or render the program again.")
	}
	if err := a.review(v, delivery.reviewSource(), masterErr); err != nil {
		return v.Identity, a, err
	}
	if err := a.chapters(v, saved); err != nil {
		return v.Identity, a, err
	}
	if err := a.decisions(v, delivery, masterErr); err != nil {
		return v.Identity, a, err
	}
	if cold {
		a.Cold, err = v.reproduce(saved, delivery.Settings)
		if err != nil {
			a.Cold = &coldProgram{Status: "unavailable"}
			a.finding("COLD_RENDER_FAILED", delivery.Ref, "Check the committed sources and assembly before rendering again. "+err.Error())
		} else if a.Cold.Status != "reproduced" {
			a.finding("COLD_MISMATCH", delivery.Ref, "Compare chapter hashes and settings, then render and review the current program.")
		}
	}
	err = a.bills(v)
	return v.Identity, a, err
}

func (a *DeliveryAudit) chapters(v *Inspection, saved savedProgramRender) error {
	view, err := v.approvals()
	if err != nil {
		return err
	}
	// A library sound can recur in more than one room or in the assembly.
	checked := make(map[string]bool)
	verifySounds := func(placements []ProgramPlacement) {
		for _, placement := range placements {
			digest := placement.DryDigest
			if checked[digest] {
				continue
			}
			checked[digest] = true
			if err := v.project.verifyMedia((Sound{Digest: digest}).wavName(), digest); err != nil {
				a.finding("ALTERED_SOURCE", SoundPrefix+placement.SoundID, "Restore the original dry sound from an intact copy and check the program again.")
			}
		}
	}
	verifySounds(saved.Manifest.Placements)
	for _, c := range saved.Manifest.Chapters {
		verifySounds(c.Placements)
		id := strings.TrimPrefix(c.Scene, ScenePrefix)
		artifact := saved.ChapterArtifacts[id]
		ch := auditChapter{ProgramChapter: c, ArtifactRef: artifact.Ref, ArtifactDigest: artifact.Digest, Status: "verified"}
		ch.Placements = nil
		if saved.Delivery != nil {
			ch.RenderedTakes = make(map[string]string)
			for job, take := range saved.Delivery.Chapters[c.Scene].Takes {
				if take != "" {
					ch.RenderedTakes[job] = TakePrefix + take
				}
			}
		}
		if err := v.project.verifyMasterWAV(artifact.Ref, artifact.Digest); err != nil {
			ch.Status = "unavailable"
			target := artifact.Ref
			if target == "" {
				target = c.Scene
			}
			a.finding("MISSING_CHAPTER", target, "Restore the verified WAV for "+c.Scene+" or render the program again.")
		}
		if err := a.selections(v, view, id, &ch); err != nil {
			return err
		}
		a.Chapters = append(a.Chapters, ch)
	}
	changes, err := v.deliveryChanges(saved)
	if err != nil {
		return err
	}
	for _, change := range changes {
		a.finding("OBSOLETE_SELECTION", change.Scene, change.Reason+" Check the scene and render a fresh program.")
	}
	return nil
}

func (a *DeliveryAudit) selections(v *Inspection, view *approvalView, id string, chapter *auditChapter) error {
	scene, err := view.scene(id)
	if err != nil {
		return err
	}
	digests, err := view.impactRequestDigests(scene, CompileOptions{})
	if err != nil {
		return err
	}
	for _, job := range scene.jobs {
		selected := view.selections[id][job]
		if selected == "" {
			continue
		}
		take, err := v.tx.take(selected)
		if err != nil {
			return err
		}
		status, err := view.selectedRequestIdentity(take, digests[job], CompileOptions{})
		if err != nil {
			return err
		}
		request := RequestReuse{RequestStatus: status}
		if status != requestUnassessed {
			request.RequestDigest = digests[job]
		}
		if status == requestMatched {
			request.RequestTake = take.Ref
		}
		chapter.SelectedTakes = append(chapter.SelectedTakes, auditTake{take, request})
		if err := a.source(v, rawReviewSource(take)); err != nil {
			return err
		}
		if job == performanceJob && view.strategy.Layout == integratedLayout {
			edit, err := v.tx.currentEdit(take)
			if err != nil {
				return err
			}
			if edit != nil {
				if err := a.source(v, editedReviewSource(edit, take)); err != nil {
					return err
				}
			}
		}
	}
	mix, err := v.tx.placementMix("scene_id", id)
	if err != nil {
		return err
	}
	if mix != nil {
		return a.source(v, mix.reviewSource())
	}
	return nil
}

func (a *DeliveryAudit) source(v *Inspection, source ReviewSource) error {
	err := v.project.verifyReviewSource(source)
	if err != nil {
		a.finding("ALTERED_SOURCE", source.Ref, "Restore the exact original bytes for this source and check its recording or mix again.")
	}
	return a.review(v, source, err)
}

func (a *DeliveryAudit) review(v *Inspection, source ReviewSource, mediaErr error) error {
	intervals := reviewIntervals{[]ReviewSpan{}, []ReviewSpan{}}
	coverage, err := v.tx.measureReview(source, &intervals)
	if err != nil {
		return err
	}
	coverage.Unavailable = mediaErr != nil
	a.Review = append(a.Review, auditReview{coverage, intervals})
	return nil
}

func (a *DeliveryAudit) decisions(v *Inspection, delivery Delivery, masterErr error) error {
	view, err := v.approvals()
	if err != nil {
		return err
	}
	var targets []string
	for _, c := range a.Chapters {
		scope, err := view.sceneTargets(strings.TrimPrefix(c.Scene, ScenePrefix))
		if err != nil {
			return err
		}
		targets = append(targets, scope...)
	}
	statuses, err := view.statusesFor(targets)
	if err != nil {
		return err
	}
	master, err := v.tx.deliveryApproval(delivery, masterErr)
	if err != nil {
		return err
	}
	history, err := v.tx.decisionHistory(v.Identity, "")
	if err != nil {
		return err
	}
	latest := map[string]*DecisionEvent{}
	for _, event := range history.Decisions {
		if event.Action != "note" {
			latest[event.Target] = &event
		}
	}
	for _, status := range append(statuses, master) {
		a.Approvals = append(a.Approvals, auditApproval{status, latest[status.Target]})
		if status.State == ApprovalStale {
			a.finding("STALE_APPROVAL", status.Target, "Review the changed inputs, then use cue decide with the current token.")
		}
	}
	issues, err := v.tx.issues("", true)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if issue.SupersededBy != "" {
			continue
		}
		row := auditIssue{
			ID: issue.ID, Scene: issue.Scene, Ref: issue.Ref, IssueVersion: issue.IssueVersion,
			Resolution: issue.Resolution, PriorResolutions: issue.PriorResolutions, Verification: issue.Verification,
		}
		if issue.Verification != nil {
			a.Repairs = append(a.Repairs, row)
		} else {
			a.OpenIssues = append(a.OpenIssues, row)
		}
	}
	return nil
}

func (a *DeliveryAudit) bills(v *Inspection) error {
	budget, err := v.Budget()
	if err != nil {
		return err
	}
	jobs, err := v.SpendAttempts()
	if err != nil {
		return err
	}
	external, err := v.tx.externalCharges()
	if err != nil {
		return err
	}
	a.Billing = auditBilling{ExternalCharges: external, Budget: budget, Jobs: make([]auditJob, 0, len(jobs))}
	for _, job := range jobs {
		state := "pending"
		switch {
		case job.ChargeMicros != nil:
			state = "settled"
		case job.Archived:
			state = "archived"
		case job.Provider == "openrouter" && job.BillingGenerationID() == "":
			state = "missing_generation_id"
		}
		a.Billing.Jobs = append(a.Billing.Jobs, auditJob{job, state})
		if !job.Archived && job.ChargeMicros == nil && job.HoldMicros != nil && *job.HoldMicros > 0 {
			hint := "Verify the provider cost and use cue charge with the confirmed micros and supporting evidence."
			if job.BillingGenerationID() != "" && !job.NoUsableCost {
				hint = "Use cue sync-cost to reconcile the hold against the provider receipt."
			}
			a.finding("OUTSTANDING_HOLD", job.Ref, hint)
		}
	}
	return nil
}
