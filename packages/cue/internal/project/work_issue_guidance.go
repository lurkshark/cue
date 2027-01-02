package project

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

func (r *ChangeRun) issueWorkStep(issue Issue, policy string) (WorkStep, error) {
	expr := "project.issue(" + scriptQuote(issue.ID) + ")"
	guidance := r.issueGuidance(issue, policy)
	if r.base.project.verifyIssueEvidence(r.base.tx, issue.Scene, issue.issueInput) != nil {
		return inspectWork("Restore the exact audio for issue "+issue.ID+" or file a new report.",
			"The pinned listening evidence is unavailable.", "project.issue", expr), nil
	}
	switch guidance.State {
	case "open":
		for _, choice := range guidance.Choices {
			if choice.Remedy != issue.Recommendation {
				continue
			}
			task := "Review issue " + issue.ID + " and choose a remedy."
			if choice.Actor == "producer" {
				args := slices.Clone(choice.Args)
				args[len(args)-1] = "<reason>"
				return withFill(workStep(task, "The suggested remedy needs a reported producer decision.", choice.Actor,
					"attest decision", args...), "reason"), nil
			}
			code := fmt.Sprintf("%s.choose(%q, reason=args[\"reason\"])", expr, choice.Remedy)
			return scriptStep(task, "The issue's range and remedies are available through project.issue.", choice.Actor,
				"issue.choose", code, "reason"), nil
		}
	case "verify":
		return r.issueVerificationWorkStep(issue, *guidance.CheckRange, expr)
	case "chosen":
		if issue.Resolution.Action == "regenerate" {
			job, prior, replacement, err := r.issueWorkRetake(issue)
			if err != nil {
				return WorkStep{}, err
			}
			if prior != "" && replacement != "" {
				return r.issueRetakeWorkStep(issue, job, prior, replacement)
			}
			if job != "" {
				return importWorkTake(issue.Scene, job, issue.ID), nil
			}
		}
	}
	return inspectWork("Carry out the chosen remedy for issue "+issue.ID+".",
		"Read the committed choice and its listening evidence before editing.", "project.issue", expr), nil
}

func (r *ChangeRun) issueVerificationWorkStep(issue Issue, window PlaybackRange, expr string) (WorkStep, error) {
	task := "Check the committed audio for issue " + issue.ID + "."
	reason := "Listen over the indicated range before recording whether the remedy worked."
	audio := expr + ".audio"
	listenAudio := audio
	source := PlaybackSource{}
	if issue.Result == nil {
		if issue.ScriptEvidence != nil {
			source = issue.ScriptEvidence.Source
		}
	} else if issue.Result.Program != nil {
		if issue.Result.usesProgramMaster() {
			return r.masteredIssueWorkStep(issue, window, expr, task, reason)
		}
		source = issue.Result.Program.source()
		source.Stage = ProgramReviewStage
		audio = "project.program.render()"
		listenAudio = audio
	} else {
		id := programSceneID(issue.Scene)
		record, err := r.currentMixRecord(id, true)
		if err != nil {
			return WorkStep{}, err
		}
		audio = workMixExpression(issue.Scene)
		listenAudio = audio
		source = record.source()
		if record.Settings.empty() {
			// With no mix processing the same signal is available through
			// cue listen as the committed dry edit or the selected raw take.
			dry, err := r.SceneEditAudio(r.base.tx.ctx, id, "", true)
			if err != nil {
				return WorkStep{}, err
			}
			source = dry.playbackSource()
			listenAudio = sceneWorkExpr(issue.Scene) + ".edit.audio"
		} else if record.Ref == "" {
			source = record.snapshotSource(r.base.Revision)
		}
		if record.source().Digest != issue.Result.Mix.source().Digest {
			// Other passages can change while this check remains pinned.
			audio = ""
			if strings.HasPrefix(issue.Result.Ref, PlacementMixPrefix) {
				source = issue.Result.Mix.source()
				source.Ref, source.Stage = issue.Result.Ref, MixReviewStage
				listenAudio = ""
			}
		}
	}
	if source.SampleRate > 0 {
		remaining, err := r.unheardSourceRange(source, window.StartMS, window.EndMS)
		if err != nil {
			return WorkStep{}, err
		}
		if len(remaining) == 0 {
			return verifyIssueWorkStep(issue.ID, expr, audio, window), nil
		}
		start, end := remaining[0].StartMS, remaining[0].EndMS
		if listenAudio == "" {
			return workStep(task, reason, "agent", "issue.verify", workListenArgs(WorkRange{Ref: source.Ref, PlaybackRange: remaining[0]})...), nil
		}
		if issue.Result != nil {
			listenAudio += fmt.Sprintf(".clip(%d, %d)", start, end)
		} else if start > issue.StartMS || end < issue.EndMS {
			code := fmt.Sprintf("a = %s\nlisten(a.clip(%d, min(%d, a.duration_ms)))", listenAudio, max(0, start-issue.StartMS), end-issue.StartMS)
			return scriptStep(task, reason, "agent", "issue.verify", code), nil
		}
	}
	return scriptStep(task, reason, "agent", "issue.verify", "listen("+listenAudio+")"), nil
}

func verifyIssueWorkStep(id, expr, audio string, window PlaybackRange) WorkStep {
	code := fmt.Sprintf(`%s.verify(args["result"], start_ms=%d, end_ms=%d, evidence=args["reason"]`, expr, window.StartMS, window.EndMS)
	if audio != "" {
		code += ", audio=" + audio
	}
	return scriptStep("Record the verification result for issue "+id+".",
		"The check range has been heard. Record pass or fail and the reason.", "agent", "issue.verify", code+")", "result", "reason")
}

func (r *ChangeRun) masteredIssueWorkStep(issue Issue, window PlaybackRange, expr, task, reason string) (WorkStep, error) {
	program, err := r.Program(true)
	if err != nil {
		return WorkStep{}, err
	}
	digest := issue.Result.programDigest()
	if program.deliveryFingerprint() == digest {
		source := program.source()
		source.Stage, source.Digest = previewPlaybackStage, digest
		remaining, err := r.unheardSourceRange(source, window.StartMS, window.EndMS)
		if err != nil {
			return WorkStep{}, err
		}
		if len(remaining) == 0 {
			return verifyIssueWorkStep(issue.ID, expr, "", window), nil
		}
		if program.deliveryProfile().LoudnessLUFS == nil {
			return workStep(task, reason, "agent", "issue.verify", workListenArgs(WorkRange{Ref: source.Ref, PlaybackRange: remaining[0]})...), nil
		}
	}
	tx := r.base.tx
	refs, err := tx.programRenderRefs("")
	if err != nil {
		return WorkStep{}, err
	}
	for _, ref := range refs {
		saved, err := tx.programRender(ref)
		if err != nil {
			return WorkStep{}, err
		}
		if saved.Arrangement == nil || saved.Arrangement.deliveryFingerprint() != digest {
			continue
		}
		if r.base.project.verifyProgramMaster(saved) != nil {
			continue
		}
		source := PlaybackSource{Ref: saved.MixArtifactRef.Ref, Digest: saved.MixArtifactRef.Digest, Stage: renderPlaybackStage, Frames: saved.Manifest.Frames, SampleRate: mix.WorkingRate}
		remaining, err := r.unheardSourceRange(source, window.StartMS, window.EndMS)
		if err != nil {
			return WorkStep{}, err
		}
		if len(remaining) == 0 {
			// The pinned committed master supplies the verification source.
			return verifyIssueWorkStep(issue.ID, expr, "", window), nil
		}
		return workStep(task, reason, "agent", "issue.verify", workListenArgs(WorkRange{Ref: ref, PlaybackRange: remaining[0]})...), nil
	}
	return workStep("Render the program to check issue "+issue.ID+".",
		"The check uses the program master with the saved delivery settings.", "agent", "issue.verify", "render", "program"), nil
}

func (r *ChangeRun) issueRetakeWorkStep(issue Issue, job, prior, replacement string) (WorkStep, error) {
	first, err := r.Take(prior, true)
	if err != nil {
		return WorkStep{}, err
	}
	second, err := r.Take(replacement, true)
	if err != nil {
		return WorkStep{}, err
	}
	end := min(issue.EndMS, first.DurationMS, second.DurationMS)
	start := min(issue.StartMS, max(0, end-1))
	before, err := r.unheardSourceRange(sourceForTake(first), start, end)
	if err != nil {
		return WorkStep{}, err
	}
	after, err := r.unheardSourceRange(sourceForTake(second), start, end)
	if err != nil {
		return WorkStep{}, err
	}
	if len(before)+len(after) == 0 {
		code := fmt.Sprintf("takes = {%q: %q, %q: %q}\n%s.select_take(%q, project.take(takes[args[\"take_id\"]]), issue=%q)",
			strings.TrimPrefix(prior, TakePrefix), prior, strings.TrimPrefix(replacement, TakePrefix), replacement, sceneWorkExpr(issue.Scene), job, issue.ID)
		return scriptStep("Select "+prior+" or "+replacement+" for issue "+issue.ID+".",
			"Both takes have been heard at the issue passage. Fill in the ID of the take to select.", "agent", "scene.select_take", code, "take_id"), nil
	}
	const reason = "Listen to the remaining audio before selecting a take for this issue."
	if len(before) == 1 && len(after) == 1 && before[0].StartMS == after[0].StartMS && before[0].EndMS == after[0].EndMS {
		code := fmt.Sprintf("listen(review.compare(project.take(%q).audio, project.take(%q).audio, start_ms=%d, end_ms=%d), label=%q)",
			prior, replacement, before[0].StartMS, before[0].EndMS, "Compare takes for "+issue.ID)
		return scriptStep("Compare the two takes for issue "+issue.ID+".", reason, "agent", "scene.select_take", code), nil
	}
	ref, spans := prior, before
	if len(spans) == 0 {
		ref, spans = replacement, after
	}
	return workStep("Listen to "+ref+" for issue "+issue.ID+".", reason, "agent", "listen",
		workListenArgs(WorkRange{Ref: ref, PlaybackRange: spans[0]})...), nil
}

func (r *ChangeRun) issueWorkRetake(issue Issue) (job, prior, replacement string, err error) {
	tx := r.base.tx
	job, prior, err = tx.issueRecording(issue)
	if err != nil {
		return
	}
	task, err := tx.regenerationForVersion(issue.resolutionVersion)
	if err != nil {
		return
	}
	if task != nil {
		replacement = task.ReplacementTake
	}
	if exists, lookup := tx.hasTable("script_issue_replacements"); lookup != nil {
		err = lookup
	} else if exists {
		var local string
		lookup := tx.QueryRow("SELECT take FROM script_issue_replacements WHERE version = ? ORDER BY rowid DESC LIMIT 1", issue.resolutionVersion).Scan(&local)
		if lookup == nil {
			replacement = local
		} else if !errors.Is(lookup, sql.ErrNoRows) {
			err = lookup
		}
	}
	return
}
