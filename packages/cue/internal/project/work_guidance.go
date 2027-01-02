package project

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type WorkStep struct {
	Task     string   `json:"task"`
	Reason   string   `json:"reason"`
	Actor    string   `json:"actor"`
	Learn    []string `json:"learn"`
	NextArgs []string `json:"next_args"`
	Script   string   `json:"script,omitempty"`
	Fill     []string `json:"fill"`
}

type WorkStrategyChoice struct {
	Ref         string `json:"ref"`
	Explanation string `json:"explanation"`
}

func fmtInt(n int64) string { return strconv.FormatInt(n, 10) }

func scriptQuote(text string) string {
	// Catalog refs may be embedded in Starlark, never evaluated as code.
	return strconv.Quote(text)
}

func workStep(task, reason, actor, help string, args ...string) WorkStep {
	return WorkStep{Task: task, Reason: reason, Actor: actor, Learn: []string{"cue help " + help},
		NextArgs: args, Fill: []string{}}
}

func scriptStep(task, reason, actor, help, script string, fill ...string) WorkStep {
	step := workStep(task, reason, actor, help, "run", "-")
	step.Script = script
	step.Fill = append(step.Fill, fill...)
	return step
}

func withFill(step WorkStep, fields ...string) WorkStep {
	step.Fill = append(step.Fill, fields...)
	return step
}

func inspectWork(task, reason, help, expression string) WorkStep {
	return workStep(task, reason, "agent", help, "eval", expression)
}

func (r *ChangeRun) WorkGuidance(s WorkStatus, rateAvailable func(string, string) bool) (WorkStep, int, []WorkStrategyChoice, error) {
	var steps []WorkStep
	addedOverloads := make(map[string]bool)
	addOverload := func(ref string) {
		if len(s.overloads) == 0 {
			return
		}
		for _, item := range s.Editorial.Items {
			if item.Kind != mixOverloadWork || (ref != programDependency && ref != item.Ref) || addedOverloads[item.Ref] {
				continue
			}
			steps = append(steps, s.overloadWorkStep(item.Ref, s.overloads[item.Ref]))
			addedOverloads[item.Ref] = true
		}
	}
	for _, part := range s.Production.Unsettled {
		steps = append(steps, workStep("Recover the recording or settle the charge for "+part.Ref+" ("+part.ID+").",
			"The provider's result or final charge is still in doubt.", "agent", "sync", "sync"))
	}
	// Preserve the order of the ranked editorial list. Only the selected
	// issue needs its pinned evidence opened or its replacement located.
	for _, item := range s.Editorial.Items {
		switch item.Kind {
		case "applied_check":
			addOverload(item.Range.Ref)
			task := "Check the sound of " + item.Ref + " in " + item.Scene
			if len(item.Issues) != 0 {
				task += " for " + strings.Join(item.Issues, ", ")
			}
			step := workStep(task+".",
				"The changed passage still needs a heard report.", "agent", "listen", workListenArgs(*item.Range)...)
			steps = append(steps, step)
		case "waiting_change":
			details := s.changes[slices.IndexFunc(s.changes, func(c ChangeDetails) bool { return c.ID == item.Ref })]
			steps = append(steps, changeWorkStep(details, item.Needs, s.scope))
		case "issue":
			if item.State == "verify" && item.Range != nil {
				switch item.Range.Stage {
				case ProgramReviewStage:
					addOverload(programDependency)
				case MixReviewStage:
					addOverload(item.Scene)
				}
			}
			if len(steps) > 0 {
				steps = append(steps, WorkStep{})
				continue
			}
			issue := s.issueDetails[slices.IndexFunc(s.issueDetails, func(i Issue) bool { return IssuePrefix+i.ID == item.Ref })]
			step, err := r.issueWorkStep(issue, s.Policy.Policy)
			if err != nil {
				return WorkStep{}, 0, nil, err
			}
			steps = append(steps, step)
		case "agent_revise", mixOverloadWork:
			continue // These steps are inserted where they can be acted on.
		case "revise":
			expr := "[d for d in project.decisions if d[\"target\"] == " + scriptQuote(item.Ref) + "]"
			steps = append(steps, inspectWork("Revise "+item.Ref+" as requested by the producer.",
				"Read the producer's decision before preparing a revision.", "project.decisions", expr))
		case unplacedSound:
			scene := s.scenes[slices.IndexFunc(s.scenes, func(scene workScene) bool { return scene.Ref == item.Scene })]
			finding := scene.unfinished[slices.IndexFunc(scene.unfinished, func(finding UnfinishedSceneWork) bool {
				return finding.Kind == unplacedSound && finding.Job == item.Job
			})]
			steps = append(steps, placementWorkStep(scene, finding))
		default:
			steps = append(steps, flaggedWorkStep(item))
		}
	}
	var choices []WorkStrategyChoice
	if s.question.Field != "" {
		step := intakeWorkStep(s.question)
		if len(steps) == 0 && s.question.Field == "strategy" {
			err := r.Strategies(true, false, func(strategy Strategy) error {
				explanation := "Record dialogue, effects, and ambience as separate tracks so each can be replaced and mixed independently."
				if strategy.Layout == integratedLayout {
					explanation = "Generate each complete scene as one performance with dialogue, effects, and ambience together."
				}
				choices = append(choices, WorkStrategyChoice{strategy.Ref, explanation})
				return nil
			})
			if err != nil {
				return WorkStep{}, 0, nil, err
			}
		}
		steps = append(steps, step)
	} else if len(s.scenes) == 0 && s.scope.kind == "" {
		steps = append(steps, writeSceneWorkStep(s))
	}
	hasCast := s.voice != ""
	if s.scope.kind == "scene" {
		voices, err := r.Voices(true, false)
		if err != nil {
			return WorkStep{}, 0, nil, err
		}
		hasCast = len(voices) != 0
	}
	if s.question.Field == "" || len(s.scenes) != 0 {
		for _, scene := range s.scenes {
			if s.scope.kind == "issue" || s.scope.kind == "change" {
				break
			}
			if len(scene.blockers) != 0 {
				steps = append(steps, draftWorkStep(scene, hasCast))
				continue
			}
			for _, item := range scene.unfinished {
				if item.Kind == outdatedRecording {
					steps = append(steps, replaceOutdatedWorkTake(item))
				}
			}
			if len(scene.missing) != 0 && !scene.recovering || len(scene.jobs) == 0 && s.question.Field == "" {
				if len(steps) != 0 {
					steps = append(steps, WorkStep{})
					continue
				}
				step, err := r.recordingWorkStep(scene, rateAvailable)
				if err != nil {
					return WorkStep{}, 0, nil, err
				}
				steps = append(steps, step)
			}
		}
	}
	addOverload(programDependency)
	if s.scope.kind != "issue" && s.scope.kind != "change" && s.scope.kind != "order" {
		for _, window := range s.unheardTasks() {
			steps = append(steps, workStep("Listen to the unheard passage in "+window.Ref+".",
				"Record a heard report after listening to the whole passage.", "agent", "listen", workListenArgs(window)...))
		}
	}
	if s.scope.kind == "" || s.scope.kind == "scene" {
		ready := len(s.scenes) != 0 && len(s.Production.Missing) == 0 && len(s.Unfinished) == 0
		for _, scene := range s.scenes {
			if len(scene.flags) != 0 {
				ready = false
			}
		}
		if ready && s.currentRender == "" {
			target := s.scope.ref
			if target == "" {
				target = "program"
			}
			steps = append(steps, workStep("Render "+target+".",
				"The production has no current playable render for this target.", "agent", "render", "render", target))
		}
		steps = append(steps, r.approvalSteps(s)...)
		if s.scope.kind == "" && len(s.Unfinished) == 0 && s.currentRender != "" && s.currentDelivery == "" && s.Approvals.Pending == 0 && len(s.issueDetails) == 0 {
			expr := fmt.Sprintf("report(project.publish([r for r in project.renders if r.ref == %q][0]))", s.currentRender)
			steps = append(steps, scriptStep("Publish the current program render.", "The retained program is ready to publish.", "agent", "project.publish", expr))
		}
	}
	if s.scope.kind == "voice" {
		steps = append(steps, r.approvalSteps(s)...)
	}
	if len(steps) == 0 {
		return s.finishedWorkStep(), 0, nil, nil
	}
	return steps[0], len(steps) - 1, choices, nil
}

func intakeWorkStep(question Question) WorkStep {
	switch question.Field {
	case "story":
		return scriptStep(question.Question, "The source gives the adaptation a story to work from.", "producer", "project.add_source",
			`project.add_source("story", files["story"].text)`, "story")
	case "strategy":
		return scriptStep("Choose a recording strategy.", question.Question, "producer", "project.set_strategy",
			`project.set_strategy(args["strategy"])`, "strategy")
	default:
		code := fmt.Sprintf("project.brief.update(%s=args[%q])", question.Field, question.Field)
		return scriptStep(question.Question, "This is the first unanswered question in the production brief.", "producer", "project.brief.update", code, question.Field)
	}
}

func writeSceneWorkStep(s WorkStatus) WorkStep {
	fill := []string{"scene_id", "title", "beat", "line"}
	code := ""
	voice := "project.voice(" + scriptQuote(s.voice) + ")"
	if s.voice == "" {
		code = "voice = project.add_voice(args[\"voice_id\"], args[\"voice_name\"], direction=args[\"direction\"])\n"
		voice = "voice"
		fill = append(fill, "voice_id", "voice_name", "direction")
	}
	code += "scene = project.add_scene(args[\"scene_id\"], args[\"title\"], project.source(" + scriptQuote(s.source) + "))\n"
	code += "scene.set_beat(args[\"beat\"])\nscene.say(" + voice + ", args[\"line\"], id=\"opening\")"
	return scriptStep("Write the first scene.", "The story, brief, and strategy are ready to adapt.", "agent", "project.add_scene", code, fill...)
}

func draftWorkStep(scene workScene, hasCast bool) WorkStep {
	expr := sceneWorkExpr(scene.Ref)
	field := scene.blockers[0]
	reason := "The draft needs " + field + " before recording."
	var suffix, example string
	switch field {
	case "title", "beat":
		suffix = fmt.Sprintf(".set_%s(args[%q])", field, field)
		example = "scene.set_" + field
	case "source":
		suffix = `.set_source(project.source(args["source_id"]))`
		return scriptStep("Cite the story for "+scene.Ref+".", reason, "agent", "scene.set_source", expr+suffix, "source_id")
	case "spoken line":
		if !hasCast {
			code := `voice = project.add_voice(args["voice_id"], args["voice_name"], direction=args["voice_direction"])` + "\n" +
				expr + `.say(voice, args["line"], id=args["cue_id"], direction=args["direction"])`
			return scriptStep("Cast a voice and write dialogue for "+scene.Ref+".", reason, "agent", "project.add_voice", code,
				"voice_id", "voice_name", "voice_direction", "line", "cue_id", "direction")
		}
		return scriptStep("Write dialogue for "+scene.Ref+".", reason, "agent", "scene.say",
			expr+`.say(project.voice(args["voice_id"]), args["line"], id=args["cue_id"], direction=args["direction"])`,
			"voice_id", "line", "cue_id", "direction")
	default:
		// A screenplay can fill dialogue, direction, and casting together
		// while keeping the current cue IDs where the revision calls for it.
		return scriptStep("Complete "+field+" in "+scene.Ref+".", reason, "agent", "scene.set_script",
			expr+`.set_script(files["screenplay"].text)`, "screenplay")
	}
	return scriptStep("Fill in the "+field+" for "+scene.Ref+".", reason, "agent", example, expr+suffix, field)
}

func sceneWorkExpr(ref string) string {
	return "project.scene(" + scriptQuote(programSceneID(ref)) + ")"
}

func placementWorkStep(scene workScene, item UnfinishedSceneWork) WorkStep {
	task := fmt.Sprintf("Place sound cue %s in %s.", item.Job, item.Scene)
	expr := sceneWorkExpr(item.Scene)
	if !scene.hasMix {
		return scriptStep(task, item.Reason, "agent", "scene.suggest_mix", "report("+expr+".suggest_mix())")
	}
	if item.placement != "" {
		code := fmt.Sprintf(`%s.placement(%q).set_position(at_ms=int(args["at_ms"]))`, expr, item.placement)
		return scriptStep(task, item.Reason, "agent", "placement.set_position", code, "at_ms")
	}
	code := fmt.Sprintf(`scene = %s
scene.place(scene.track(%q), id=args["placement_id"], at_ms=int(args["at_ms"]))`, expr, item.Job)
	return scriptStep(task, item.Reason, "agent", "scene.place", code, "placement_id", "at_ms")
}

func replaceOutdatedWorkTake(item UnfinishedSceneWork) WorkStep {
	step := importWorkTake(item.Scene, item.Job, "")
	step.Task = fmt.Sprintf("Record the current script for %s (%s).", item.Scene, item.Job)
	step.Reason = fmt.Sprintf("%s Supply a new recording, or approve %s for the current script to keep it.", item.Reason, item.Take)
	expr := sceneWorkExpr(item.Scene)
	step.Script = fmt.Sprintf("scene = %s\ntake = scene.add_take(%q, files[\"recording\"].audio, id=args[\"take_id\"])\nscene.select_take(%q, take)", expr, item.Job, item.Job)
	return step
}

func (r *ChangeRun) recordingWorkStep(scene workScene, rateAvailable func(string, string) bool) (WorkStep, error) {
	expr := sceneWorkExpr(scene.Ref)
	if len(scene.missing) == 0 {
		return inspectWork("Review recording jobs for "+scene.Ref+".", "The scene needs a usable recording job.",
			"production.compile", "production.compile("+expr+")"), nil
	}
	reuseJob, source, err := r.reusableWorkTake(scene)
	if err != nil {
		return WorkStep{}, err
	}
	if source != "" {
		code := fmt.Sprintf(`%s.reuse_take(%q, %q, id=args["take_id"])`, expr, reuseJob, source)
		task := fmt.Sprintf("Reuse %s for %s (%s).", source, scene.Ref, reuseJob)
		return scriptStep(task, "The verified recording matches this job. Supply a new take ID and review the proposed change.",
			"agent", "scene.reuse_take", code, "take_id"), nil
	}
	need := scene.missing[0]
	if need.Take != "" {
		return r.recoverWorkTake(need)
	}
	return r.planRecordingWork(scene, rateAvailable)
}

func (r *ChangeRun) recoverWorkTake(need WorkItem) (WorkStep, error) {
	alternative, err := r.usableWorkAlternative(need)
	if err != nil {
		return WorkStep{}, err
	}
	reason := "The selected recording is unavailable. Use cue storage --verify to find where to restore its exact original bytes from a backup. "
	if alternative == "" {
		step := importWorkTake(need.Ref, need.Job, "")
		step.Task = fmt.Sprintf("Add a replacement for %s in %s (%s).", need.Take, need.Ref, need.Job)
		step.Reason = reason + "To replace it, supply a WAV or MP3 and a new take ID. Apply the import, then run cue next to select a take."
		return step, nil
	}
	code := fmt.Sprintf(`%s.select_take(%q, project.take(args["take_id"]))`, sceneWorkExpr(need.Ref), need.Job)
	task := fmt.Sprintf("Choose a replacement for %s in %s (%s).", need.Take, need.Ref, need.Job)
	return scriptStep(task, reason+"To replace it, supply an intact take ID for this job, such as "+alternative+".",
		"agent", "scene.select_take", code, "take_id"), nil
}

func (r *ChangeRun) usableWorkAlternative(need WorkItem) (string, error) {
	rows, err := r.base.tx.Query(`SELECT id, digest, format FROM recording_takes
		WHERE scene_id = ? AND job = ? AND id <> ? ORDER BY rowid`,
		programSceneID(need.Ref), need.Job, strings.TrimPrefix(need.Take, TakePrefix))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var take Take
		if err := rows.Scan(&id, &take.Digest, &take.Format); err != nil {
			return "", err
		}
		take.Ref = TakePrefix + id
		if r.storage.verifyOriginal(take) == nil {
			return take.Ref, nil
		}
	}
	return "", rows.Err()
}

func importWorkTake(scene, job, issue string) WorkStep {
	expr := sceneWorkExpr(scene)
	code := fmt.Sprintf("%s.add_take(%q, files[\"recording\"].audio, id=args[\"take_id\"]", expr, job)
	if issue != "" {
		code += ", issue=" + scriptQuote(issue)
	}
	code += ")"
	task := "Add a recording for " + scene + " (" + job + ")."
	if issue != "" {
		task = "Add a replacement recording for issue " + issue + "."
	}
	return scriptStep(task, "This recording job needs a take. Supply a WAV or MP3 and a new take ID.", "agent", "scene.add_take", code, "recording", "take_id")
}

func changeWorkStep(change ChangeDetails, displayedNeeds []string, scope workScope) WorkStep {
	description := change.ID
	if scope.kind == "scene" || scope.kind == "voice" {
		description += " for " + scope.ref
	}
	for _, need := range change.Needs {
		if strings.HasPrefix(need, "Producer choice") {
			return withFill(workStep("Get the producer's choice for "+description+".", "This saved change needs a reported producer decision.",
				"producer", "attest decision", "attest", "decision", change.ID, "choose", "--reason", "<reason>", "--revision", change.BaseRevision), "reason")
		}
	}
	args := []string{"apply", change.ID, "--reason", "<reason>"}
	for _, need := range change.Needs {
		if strings.HasPrefix(need, VoicePrefix) {
			if !slices.Contains(displayedNeeds, need) {
				return workStep("Review the whole change "+change.ID+".",
					"Applying this change requires generation permissions beyond this view.", "agent", "next", "next", change.ID)
			}
			args = append(args, "--permit-generation", strings.TrimPrefix(need, VoicePrefix))
		}
	}
	return withFill(workStep("Review permission for "+description+".",
		"Apply only after the producer permits each named voice to be used for generation.", "producer", "apply", args...), "reason")
}

func flaggedWorkStep(item WorkItem) WorkStep {
	if item.Kind == "program_placement" {
		expr := fmt.Sprintf("project.program.placement(%q).summary()", item.ID)
		return inspectWork("Resolve the flagged program placement "+item.ID+".",
			"Its timing needs a new anchor or confirmation against the current program.", "program.placement", expr)
	}
	expr := fmt.Sprintf("%s.%s(%q)", sceneWorkExpr(item.Scene), item.Kind, item.ID)
	return inspectWork("Resolve the flagged "+item.Kind+" "+item.ID+" in "+item.Scene+".",
		"Its timing needs a new anchor or confirmation against the current audio.", item.Kind, expr+".summary()")
}

func (r *ChangeRun) approvalSteps(s WorkStatus) []WorkStep {
	var steps []WorkStep
	seen := make(map[string]bool)
	for _, verdict := range s.verdicts {
		if verdict.State != ApprovalRevisionRequested || verdict.verdictActor != "agent" || verdict.retired {
			continue
		}
		if step := r.agentRevisionWorkStep(verdict.Target); step.Task != "" {
			steps = append(steps, step)
			seen[verdict.Target] = true
		}
	}
	for _, ref := range s.Approvals.Blocking {
		var picked ApprovalStatus
		for _, verdict := range s.verdicts {
			if verdict.Target != ref {
				continue
			}
			picked = verdict
			break
		}
		// Surface the earliest prerequisite that can be approved now.
		if len(picked.Blockers) != 0 {
			for _, verdict := range s.verdicts {
				if verdict.State != ApprovalPending && verdict.State != ApprovalStale || len(verdict.Blockers) != 0 {
					continue
				}
				if slices.ContainsFunc(picked.Blockers, func(blocker string) bool { return strings.Contains(blocker, verdict.Target) }) {
					picked = verdict
					break
				}
			}
		}
		if picked.Target == "" || picked.State == ApprovalRevisionRequested || seen[picked.Target] {
			continue
		}
		seen[picked.Target] = true
		actor := "agent"
		if s.Policy.Policy == "consultative" || strings.HasPrefix(picked.Target, DeliveryPrefix) {
			actor = "producer"
		}
		task := "Review " + picked.Target + " for approval."
		if len(picked.Blockers) > 0 {
			steps = append(steps, inspectWork(task, "The current inputs still block approval.", "project.status", `project.status()["approvals"]`))
		} else if actor == "producer" {
			step := workStep(task, "The producer can report an approval after reviewing the current material.", actor,
				"attest decision", "attest", "decision", picked.Target, "approve", "--reason", "<reason>", "--revision", r.base.Revision)
			steps = append(steps, withFill(step, "reason"))
		} else {
			code := fmt.Sprintf("project.decide(%q, \"approve\", reason=args[\"reason\"])", picked.Target)
			steps = append(steps, scriptStep(task, "Record the approval after reviewing the current material.", actor, "project.decide", code, "reason"))
		}
	}
	return steps
}

func (r *ChangeRun) agentRevisionWorkStep(ref string) WorkStep {
	prefix, id, _ := strings.Cut(ref, ":")
	task := "Revise " + ref + " as requested by the agent."
	reason := "Review the saved decision and supply the requested revision."
	decision := fmt.Sprintf("report([d for d in project.decisions if d[\"target\"] == %q and d[\"actor\"] == \"agent\" and d[\"action\"] == \"revise\"][-1])\n", ref)
	switch prefix {
	case "voice":
		code := fmt.Sprintf(`project.voice(%q).set_direction(args["direction"])`, id)
		return scriptStep(task, reason, "agent", "voice.set_direction", decision+code, "direction")
	case "scene", "script":
		code := fmt.Sprintf(`%s.set_script(args["screenplay"])`, sceneWorkExpr(id))
		return scriptStep(task, reason, "agent", "scene.set_script", decision+code, "screenplay")
	case "take":
		take, err := r.Take(ref, true)
		if err == nil && take.Scene != "" {
			step := replaceOutdatedWorkTake(UnfinishedSceneWork{Scene: take.Scene, Job: take.Job, Take: take.Ref})
			step.Task, step.Reason, step.Script = task, reason, decision+step.Script
			return step
		}
	}
	return WorkStep{}
}

func (s WorkStatus) finishedWorkStep() WorkStep {
	ref := s.scope.ref
	if s.Production.Order != nil {
		return inspectWork("Review "+ref+".", "Read the order's current parts and spending requirements.", "project.order",
			"project.order("+scriptQuote(ref)+")")
	}
	if s.readyChange {
		return withFill(workStep("Apply "+ref+".", "This saved change is ready to apply.", "agent", "apply",
			"apply", ref, "--reason", "<reason>"), "reason")
	}
	if ref == "" && s.playable != nil {
		return workStep("Play the latest delivery.", "There is no outstanding production work.", "agent", "listen", s.playable.PlayArgs...)
	}
	expr := "project.status()"
	task := "Review the production status."
	if ref != "" {
		expr = "project.status(ref=" + scriptQuote(ref) + ")"
		task = "Review " + ref + "."
	}
	return inspectWork(task, "There is no outstanding action for this scope.", "project.status", expr)
}
