package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type recordingWorkCost struct {
	estimate, reserve int64
	unpriced          int64
}

func (cost *recordingWorkCost) add(estimate, reserve *int64) bool {
	if estimate == nil {
		cost.unpriced++
		return true
	}
	return addProductionAmount(&cost.estimate, *estimate) && addProductionAmount(&cost.reserve, *reserve)
}

func (cost recordingWorkCost) reason() string {
	reason := fmt.Sprintf("The estimate is %d USD micros and the suggested reserve is %d USD micros.", cost.estimate, cost.reserve)
	if cost.unpriced > 0 {
		reason = fmt.Sprintf("The known estimate is %d USD micros and the suggested reserve for priced parts is %d USD micros. The number of parts without a price is %d.",
			cost.estimate, cost.reserve, cost.unpriced)
	}
	return reason + " You can supply a recording with scene.add_take instead."
}

func (r *ChangeRun) planRecordingWork(scene workScene, rateAvailable func(string, string) bool) (WorkStep, error) {
	inputs, err := r.productionInputs(true, false, CompileOptions{})
	if err != nil {
		return WorkStep{}, err
	}
	jobs, err := r.productionJobs(scene.InspectionScene, inputs, true)
	if err != nil {
		return WorkStep{}, err
	}
	missing := make(map[string]ProductionJob, len(scene.missing))
	for _, job := range jobs {
		if slices.ContainsFunc(scene.missing, func(need WorkItem) bool { return need.Job == job.Job && need.Take == "" }) {
			missing[job.Job] = job
		}
	}
	order, grantedPart, err := r.matchingWorkOrder(scene.Ref, missing)
	if err != nil {
		return WorkStep{}, err
	}
	if order.ID != "" {
		return r.continueWorkOrder(order, grantedPart)
	}

	first := missing[scene.missing[0].Job]
	switch first.Action {
	case "blocked":
		return blockedRecordingWork(scene, first), nil
	case "pending":
		return workStep("Recover the recording for "+scene.Ref+" ("+first.Job+").",
			"The matching provider request "+first.Attempt+" is still outstanding.", "agent", "sync", "sync"), nil
	case "unpriced":
		return editRecordingWork(scene, first.Reason+" Shorten the recording job to bring its cost into range."), nil
	case "record":
		budget, err := r.Budget()
		if err != nil {
			return WorkStep{}, err
		}
		if budget.UnreservedUnknowns > 0 {
			return workStep("Settle provider costs before preparing an order for "+scene.Ref+".",
				"The project has unsettled provider costs without holds.", "agent", "sync", "sync"), nil
		}
		return prepareRecordingWork(scene, jobs, missing, rateAvailable), nil
	default:
		return importWorkTake(scene.Ref, scene.missing[0].Job, ""), nil
	}
}

func (r *ChangeRun) matchingWorkOrder(scene string, missing map[string]ProductionJob) (Order, string, error) {
	var prepared, granted Order
	var grantedPart string
	err := r.visitOrders(true, false, func(order Order) error {
		if granted.ID != "" || order.State != "prepared" || (prepared.ID != "" && order.Grant == nil) {
			return nil
		}
		for _, part := range order.Parts {
			job := missing[part.Job]
			if part.Scene != scene || !part.needsGrant() || part.request.audition != nil || job.Action != "record" ||
				part.RequestDigest != job.Digest || !slices.Equal(part.References, job.Request.referenceSummaries()) {
				continue
			}
			if err := r.base.tx.requireLocalOrder(order.ID); err != nil {
				if errors.Is(err, ErrInheritedOrder) {
					return nil
				}
				return err
			}
			if order.Grant != nil && slices.ContainsFunc(order.Grant.Parts, func(allocation OrderAllocation) bool { return allocation.ID == part.ID }) {
				granted, grantedPart = order, part.ID
				return nil
			}
			if prepared.ID == "" {
				prepared = order
			}
		}
		return nil
	})
	if granted.ID != "" {
		return granted, grantedPart, err
	}
	return prepared, "", err
}

func prepareRecordingWork(scene workScene, jobs []ProductionJob, missing map[string]ProductionJob, rateAvailable func(string, string) bool) WorkStep {
	var cost recordingWorkCost
	seen := make(map[string]bool)
	for _, job := range jobs {
		if missing[job.Job].Action != "record" || seen[job.Digest] {
			continue
		}
		seen[job.Digest] = true
		if rateAvailable != nil && !rateAvailable(job.Request.Via, job.Request.Model) {
			cost.add(nil, nil)
		} else if !cost.add(job.EstimateMicros, job.ReserveMicros) {
			return editRecordingWork(scene, "Shorten the recording jobs to bring their total cost into range.")
		}
	}
	code := fmt.Sprintf(`scene = %s
requests = [request for request in production.compile(scene) if request.action == "record" and scene.take(request.job) == None]
report(production.order(requests, label=%q))`, sceneWorkExpr(scene.Ref), "Record "+scene.Ref)
	reason := cost.reason()
	if cost.unpriced > 0 {
		reason += " The producer will need to include a per-part allowance using --unpriced when granting the order."
	}
	return scriptStep("Prepare a recording order for "+scene.Ref+".", reason, "agent", "production.order", code)
}

func (r *ChangeRun) continueWorkOrder(order Order, grantedPart string) (WorkStep, error) {
	var cost recordingWorkCost
	var part OrderPart
	for _, candidate := range order.Parts {
		if candidate.needsGrant() {
			cost.add(candidate.EstimateMicros, candidate.ReserveMicros)
		}
		if candidate.ID == grantedPart {
			part = candidate
		}
	}
	reason := cost.reason()
	budget, err := r.Budget()
	if err != nil {
		return WorkStep{}, err
	}
	if budget.UnreservedUnknowns > 0 {
		return workStep("Settle unsettled provider costs before sending "+order.ID+".",
			reason+" The project has provider costs without holds.", "agent", "sync", "sync"), nil
	}
	if grantedPart != "" {
		_, _, err := r.base.checkOrderPurchase(order, part, r.startedAt.UnixMilli())
		switch {
		case err == nil:
			return workStep("Submit "+order.ID+" for recording.",
				fmt.Sprintf("The current grant reserves %d USD micros. ", order.Grant.ReserveMicros)+reason,
				"agent", "submit", "submit", order.ID), nil
		case errors.Is(err, ErrBudgetUnavailable):
			index := slices.IndexFunc(order.Grant.Parts, func(allocation OrderAllocation) bool { return allocation.ID == grantedPart })
			return budgetRecordingWork(order.ID, reason, budget, order.Grant.Parts[index].HoldMicros, false), nil
		case !errors.Is(err, ErrGrantReservation):
			return WorkStep{}, err
		}
	}
	minimum := cost.reserve
	if !addProductionAmount(&minimum, cost.unpriced) {
		return WorkStep{}, ErrScriptForecastRange
	}
	if budget.LimitMicros == 0 || minimum > budget.AvailableMicros {
		return budgetRecordingWork(order.ID, reason, budget, minimum, cost.unpriced > 0), nil
	}
	args := []string{"grant", order.ID, "--reason", "<reason>"}
	step := workStep("Have the producer grant "+order.ID+".", reason, "producer", "grant", args...)
	if cost.unpriced > 0 {
		step.NextArgs = append(step.NextArgs, "--reserve", "<reserve>", "--unpriced", "<unpriced>")
		step.Reason += " The producer must include a positive --unpriced allowance for each unpriced part in the total --reserve."
		return withFill(step, "reason", "reserve", "unpriced"), nil
	}
	step.NextArgs = append(step.NextArgs, "--reserve", fmtInt(cost.reserve))
	return withFill(step, "reason"), nil
}

func budgetRecordingWork(orderID, reason string, budget SpendBudget, required int64, unpriced bool) WorkStep {
	shortfall := max(0, required-budget.AvailableMicros)
	if budget.LimitMicros == 0 {
		shortfall = max(1, shortfall)
	}
	reason += fmt.Sprintf(" The project needs at least %d more USD micros available.", shortfall)
	task := "Have the producer set the budget for " + orderID + "."
	limit := max(1, required)
	if !addProductionAmount(&limit, budget.ConfirmedMicros) || !addProductionAmount(&limit, budget.HeldMicros) {
		return workStep(task, reason+" Review existing charges and holds to bring the required budget into range.", "producer", "budget", "budget")
	}
	if unpriced {
		reason += " Include room for the producer's --unpriced allowance in the budget limit."
		return withFill(workStep(task, reason, "producer", "budget", "budget", "<budget>"), "budget")
	}
	return workStep(task, reason, "producer", "budget", "budget", fmtInt(limit))
}

func blockedRecordingWork(scene workScene, job ProductionJob) WorkStep {
	if job.damaged {
		return workStep("Restore the recording for "+scene.Ref+" ("+job.Job+").", job.Reason, "agent", "storage", "storage", "--verify")
	}
	if len(job.Request.blockers) == 0 {
		return intakeWorkStep(Question{Field: "strategy", Question: job.Reason})
	}
	blocker := identifyRecordingBlocker(job.Request.blockers[0].err)
	switch blocker.cause {
	case ErrFishIDRequired:
		code := fmt.Sprintf(`project.voice(%q).set_provider_voice(args["provider_voice"])`, blocker.subject)
		return scriptStep("Cast "+VoicePrefix+blocker.subject+" for "+scene.Ref+".",
			"The recording strategy needs a provider voice ID for this role.", "producer", "voice.set_provider_voice", code, "provider_voice")
	case ErrGenerationPermission:
		voice := strings.TrimPrefix(blocker.subject, VoicePrefix)
		code := fmt.Sprintf(`project.voice(%q).set_reference(files["reference"].audio)`, voice)
		step := scriptStep("Renew generation permission for "+blocker.subject+".",
			"Supply the same recording, then confirm the producer's permission for this project and apply with --permit-generation "+voice+".",
			"agent", "voice.set_reference", code, "reference")
		step.NextArgs = []string{"run", "--file", "reference=<reference>", "-"}
		return step
	case ErrGenerationReferenceRequired, ErrInvalidGenerationReference:
		step := importWorkTake(scene.Ref, job.Job, "")
		step.Reason += " To generate it, fix the voice reference using voice.set_reference and obtain the producer's permission to use it. " + job.Reason
		step.Learn = append(step.Learn, "cue help voice.set_reference")
		return step
	default:
		return editRecordingWork(scene, job.Reason)
	}
}

func editRecordingWork(scene workScene, reason string) WorkStep {
	return scriptStep("Revise "+scene.Ref+" for recording.", reason, "agent", "scene.set_script",
		sceneWorkExpr(scene.Ref)+`.set_script(files["screenplay"].text)`, "screenplay")
}
