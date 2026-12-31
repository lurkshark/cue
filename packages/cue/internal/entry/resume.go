package entry

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type resumeAction struct {
	productionStep
	actor string
	learn []string
}

func resumeProduction(override, root string, state project.Production) intakeResult {
	result := nextIntake(override, state)
	result.deliveryHandoff = productionDelivery(root, state)
	result.Billing = productionBilling(root, state.Budget, state.SpendAttempts)
	result.OpenIssues = openIssueSummaries(state.OpenIssues)
	result.IssueOutcomes = state.IssueOutcomes
	result.PendingChoices = state.PendingChoices
	if state.ObsoleteChoices && len(state.PendingChoices) == 0 {
		result.PreviewRecovery = "Rerun the edit recipe to prepare a fresh comparison on the current inputs, then save the new auditions with cue run --propose."
	}

	billing := billingAction(root, state)
	editorial, localIssue := editorialActions(root, state, result.Policy)
	verification, remedy, regeneration := remedyActions(root, state)
	result.Regeneration = regeneration
	choice := resumeAction{}
	if len(state.PendingChoices) > 0 {
		choice = resumeAction{productionStep{Stage: "proposal", NextArgs: scopedArgs(root, "proposals"),
			Task: "Compare the saved auditions, then use cue apply PROPOSAL --reason TEXT to select an option and record why."},
			"agent", []string{"proposals", "apply"}}
	}
	ordinary := resumeAction{result.productionStep, "agent", nil}
	if ordinary.Stage == "brief" && ordinary.Question != "" {
		ordinary.actor = "producer"
	}
	production := productionAction(root, state, result, ordinary, localIssue, remedy)
	approval := approvalAction(root, state.Approvals)
	result.OpenCategories = []string{}
	for _, category := range []struct {
		name   string
		action resumeAction
	}{
		{"billing", billing}, {"editorial", editorial}, {"choice", choice}, {"verification", verification},
		{"production", production}, {"approvals", approval},
	} {
		if category.action.NextArgs != nil {
			result.OpenCategories = append(result.OpenCategories, category.name)
		}
	}

	for _, action := range []resumeAction{billing, editorial, verification, choice, production, approval, ordinary} {
		if action.NextArgs == nil {
			continue
		}
		if action.Task != ordinary.Task {
			planned := ordinary.productionStep
			planned.NextArgs = bindResumeRead(root, state.Identity, planned.NextArgs)
			result.PlannedWork = &planned
		}
		result.productionStep = action.productionStep
		result.NextArgs = bindResumeRead(root, state.Identity, action.NextArgs)
		result.Actor = action.actor
		result.Reason = resumeReason(action)
		if result.EditorialPolicy.Reason != "" {
			result.Reason += " The recorded policy rationale was “" + result.EditorialPolicy.Reason + "”"
		}
		result.Learn = action.learn
		if len(result.Learn) == 0 {
			result.Learn = productionHelp(action.productionStep)
		}
		break
	}
	result.summarizeApprovals(root, state.Approvals)
	return result
}

func resumeReason(action resumeAction) string {
	switch action.Stage {
	case "billing":
		return "The existing order still has an unconfirmed provider charge."
	case "issue":
		if action.actor == "producer" {
			return "The editorial policy reserves this remedy decision for the producer."
		}
		return "The reported issue needs a remedy or listening evidence before it can be closed."
	case "proposal":
		return "The saved auditions still apply to the current production inputs."
	case "recovery":
		return "The cited audio is required to continue this review."
	case "review":
		if action.Uncovered != nil {
			return "Listening reports leave an uncovered range on this recording."
		}
		return "The selected recordings have complete listening coverage."
	case "approval":
		return "Approval needs its own decision on the current target."
	case project.ApprovalRevisionRequested:
		return "The producer requested a revision on the current target."
	case "delivery":
		return "Delivery review depends on a playable master for the current chapters."
	default:
		return "This input is needed to advance the current production."
	}
}

func bindResumeRead(root string, id project.Identity, args []string) []string {
	command := args
	if len(command) >= 2 && command[0] == "--project" {
		if filepath.IsAbs(command[1]) {
			root = command[1]
		}
		command = command[2:]
	}
	if len(command) == 0 || !resumeReadCommand(command) {
		return args
	}
	return append(scopedArgs(root, command...), "--expect", id.Project, id.Revision)
}

func productionBilling(root string, budget project.SpendBudget, jobs []project.SpendAttempt) *billingHandoff {
	if budget.LimitMicros == 0 && len(jobs) == 0 && !budget.HasExternalCharges {
		return nil
	}
	return &billingHandoff{budget, cliargs.BillingJobs(root, jobs)}
}

func billingAction(root string, state project.Production) resumeAction {
	for _, job := range state.SpendAttempts {
		args := cliargs.BillingNextArgs(root, job)
		if args == nil {
			continue
		}
		step := productionStep{Stage: "billing", NextArgs: args,
			Task: "Reconcile the outstanding charge for " + job.Ref + " before continuing production."}
		learn := []string{"budget", "sync-cost", "charge"}
		for _, scene := range state.Scenes {
			switch job.Ref {
			case scene.RecoveryJob:
				step.Scene = scene.Ref
				step.NextArgs = scopedArgs(root, "recover", job.Ref)
				step.Task = "Check the retained evidence for the interrupted recording in " + scene.Ref + ". Keep its hold pending until the provider charge is verified."
				learn = append([]string{"recover"}, learn...)
			case scene.QueuedJob:
				step.Scene = scene.Ref
				step.NextArgs = scopedArgs(root, "poll", job.Ref)
				step.Task = "Check the existing queued recording for " + scene.Ref + ". Its charge remains outstanding."
				learn = append([]string{"poll"}, learn...)
			}
			if step.Scene != "" {
				break
			}
		}
		if job.NoUsableCost {
			step.NextArgs = args
			step.Task = "Verify the charge independently. You can also run cue sync-cost " + job.Ref + " to check again."
		}
		if step.NextArgs[2] == "charge" {
			step.Task += " Replace <micros> with the verified charge and <verification reason> with the supporting evidence."
		}
		return resumeAction{step, "agent", learn}
	}
	return resumeAction{}
}

func editorialActions(root string, state project.Production, policy string) (authority, local resumeAction) {
	for _, issue := range state.OpenIssues {
		step := productionStep{Stage: "issue", Scene: issue.Scene, MediaStage: issue.Stage, Clock: project.ReviewClock(issue.Stage),
			Task: issueGuidance(issue, policy), NextArgs: scopedArgs(root, "issues", issue.ID)}
		actor := "agent"
		if issue.UnavailableEvidence != "" {
			step = unavailableAudioStep(root, issue.Scene, issue.UnavailableEvidence)
		} else if slices.ContainsFunc(issue.Remedies, func(remedy project.IssueRemedy) bool {
			return remedy.Action == issue.Recommendation && remedy.RequiresProducer(policy)
		}) {
			actor = "producer"
		}
		action := resumeAction{step, actor, []string{"issues", "decide"}}
		if actor == "producer" && authority.NextArgs == nil {
			authority = action
		} else if actor == "agent" && local.NextArgs == nil {
			local = action
		}
	}
	if authority.NextArgs == nil && state.RevisionRequest != "" {
		target := state.RevisionRequest
		authority = resumeAction{productionStep{Stage: project.ApprovalRevisionRequested,
			Task:     "The director reviews the recorded revision request for " + target + " and its rationale.",
			NextArgs: scopedArgs(root, "history", target)}, "agent", []string{"history", "decide"}}
	}
	if authority.NextArgs == nil {
		for _, issue := range state.SelectedIssues {
			if issue.UnavailableEvidence == "" && issue.Resolution.Action == "regenerate" &&
				issue.Resolution.Policy == "delegated" && issue.Resolution.Actor == "agent" {
				authority = resumeAction{productionStep{Stage: "issue", Scene: issue.Scene,
					Task:     "Review the regeneration choice and record the producer's confirmation before authorizing a paid retake.",
					NextArgs: scopedArgs(root, "issues", issue.ID)}, "producer", []string{"issues", "decide"}}
				break
			}
		}
	}
	return authority, local
}

func remedyActions(root string, state project.Production) (verification, remedy resumeAction, regeneration *project.Regeneration) {
	for _, issue := range state.SelectedIssues {
		step := selectedIssueStep(root, issueWithPlayback(root, state.Project, issue))
		learn := []string{"issues", "review"}
		switch issue.Resolution.Action {
		case "edit":
			learn = append(learn, "proposals")
		case "regenerate":
			learn = append(learn, "takes", "estimate")
		}
		action := resumeAction{step, "agent", learn}
		if regeneration == nil {
			regeneration = issue.Regeneration
		}
		switch {
		case issue.UnavailableEvidence == "" && (issue.RepairRef != "" || issue.Resolution.Action == "accept" ||
			issue.Regeneration != nil && issue.Regeneration.ReplacementTake != "" && !issue.Regeneration.ReplacementDamaged):
			action.learn = []string{"review", "verify", "takes"}
			if verification.NextArgs == nil {
				verification = action
			}
		case remedy.NextArgs == nil:
			remedy = action
		}
	}
	return verification, remedy, regeneration
}

func productionAction(root string, state project.Production, result intakeResult, ordinary, localIssue, remedy resumeAction) resumeAction {
	for _, action := range []resumeAction{localIssue, remedy, ordinary} {
		if action.Stage == "recovery" {
			return action
		}
	}
	readyForFirstListen := ordinary.Stage == project.SceneRecorded || ordinary.Stage == "review" && ordinary.Uncovered == nil
	if result.Delivery != nil && !result.Delivery.Stale && readyForFirstListen &&
		len(result.Review) > 0 && result.Review[0].Uncovered != nil {
		step := productionStep{Stage: "delivery", Task: "Listen to the saved master, then review the pending decisions and editorial work.",
			NextArgs: result.Delivery.ListenArgs, Uncovered: result.Review[0].Uncovered}
		step.setReviewClock(result.Review[0])
		return resumeAction{step, "agent", []string{"review", "status", "publish"}}
	}
	if localIssue.NextArgs != nil {
		return localIssue
	}
	if remedy.NextArgs != nil {
		return remedy
	}
	if ordinary.Stage != "review" || ordinary.Uncovered != nil {
		return ordinary
	}
	if result.DeliveryDiagnostic != nil || result.Delivery != nil && result.Delivery.Stale {
		return resumeAction{productionStep{Stage: "delivery", NextArgs: scopedArgs(root, "render", "program"),
			Task: "Review the changed chapters or restore any missing media, then rebuild the program explicitly."},
			"agent", []string{"render", "status", "publish"}}
	}
	if result.Delivery == nil && state.HasBrief && len(state.Scenes) > 0 {
		return resumeAction{productionStep{Stage: "delivery", NextArgs: scopedArgs(root, "render", "program"),
			Task: "The selected recordings have complete reported coverage. Add any scene levels, fades, and music first, then render the assembled program for delivery review."},
			"agent", []string{"assemble", "program", "render", "publish"}}
	}
	return resumeAction{}
}

func approvalAction(root string, approvals []project.ApprovalStatus) resumeAction {
	var first string
	for _, approval := range approvals {
		if approval.State == project.ApprovalApproved {
			continue
		}
		if first == "" {
			first = approval.Target
		}
		if strings.HasPrefix(approval.Target, project.DeliveryPrefix) && len(approval.Blockers) == 0 {
			first = approval.Target
			break
		}
	}
	if first == "" {
		return resumeAction{}
	}
	return resumeAction{productionStep{Stage: "approval", NextArgs: scopedArgs(root, "history", first),
		Task: "Review the decision history and current approval token for " + first + " with the producer."},
		"producer", []string{"decide", "status"}}
}

func unavailableAudioStep(root, scene, ref string) productionStep {
	return productionStep{Stage: "recovery", Scene: scene, NextArgs: scopedArgs(root, "status", scene),
		Task: "Restore the exact retained audio for " + ref + " before playback. For different audio, import it separately and recheck the affected evidence."}
}

func productionHelp(step productionStep) []string {
	switch step.Stage {
	case "source":
		return []string{"import source", "status"}
	case "brief":
		return []string{"answer", "setup"}
	case "casting":
		return []string{"cast", "reference", "import voice", "import scene"}
	case "adaptation":
		return []string{"adapt", "context", "import scene"}
	case project.SceneAwaitingRecording:
		return []string{"import take", "check", "estimate"}
	case "review", project.SceneRecorded:
		return []string{"review", "listen", "issue", "test-line"}
	default:
		return []string{"status", "context"}
	}
}

func sceneContextHelp(scene project.SceneContext) []string {
	learn := []string{"status"}
	switch {
	case scene.Readiness == project.SceneRetired:
		learn = append(learn, "restore")
	case scene.Draft:
		learn = append(learn, "adapt", "import scene", "cast", "import voice")
	case len(scene.Review) > 0:
		learn = append(learn, "review", "listen", "issue", "test-line", "decide")
	default:
		learn = append(learn, "import take", "check")
	}
	for _, job := range scene.SpendAttempts {
		if job.ChargeMicros == nil {
			learn = append(learn, "budget", "sync-cost", "charge")
			if scene.Readiness != project.SceneRetired && (job.Status == "reserved" || job.Status == "uncertain") {
				learn = append(learn, "recover")
			}
			break
		}
	}
	return learn
}

type approvalSummary struct {
	Total    int            `json:"total"`
	Omitted  int            `json:"omitted"`
	States   map[string]int `json:"states"`
	ShowArgs []string       `json:"show_args,omitempty"`
}

// Choose the action from the complete roster before shortening the handoff.
func (r *intakeResult) summarizeApprovals(root string, all []project.ApprovalStatus) {
	const limit = 10
	if len(all) == 0 {
		return
	}
	summary := &approvalSummary{Total: len(all), Omitted: max(0, len(all)-limit), States: make(map[string]int)}
	r.ApprovalSummary = summary
	for _, a := range all {
		summary.States[a.State]++
	}
	if summary.Omitted == 0 {
		r.Approvals = all
		return
	}
	summary.ShowArgs = bindResumeRead(root, r.Identity, []string{"status"})
	// Retain status order within each priority. No group needs more than ten entries.
	var groups [6][]project.ApprovalStatus
	for _, a := range all {
		var rank int
		switch {
		case slices.Contains(r.NextArgs, a.Target):
			rank = 0
		case a.State == project.ApprovalRevisionRequested:
			rank = 1
		case a.State == project.ApprovalStale:
			rank = 2
		case a.State == project.ApprovalPending && len(a.Blockers) == 0:
			rank = 3
		case a.State == project.ApprovalPending:
			rank = 4
		default:
			rank = 5
		}
		if len(groups[rank]) < limit {
			groups[rank] = append(groups[rank], a)
		}
	}
	r.Approvals = slices.Concat(groups[:]...)[:limit]
}
