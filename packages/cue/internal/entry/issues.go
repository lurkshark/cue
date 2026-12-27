package entry

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	issueUsage  = "cue [--project DIR] issue SCENE FILE"
	issuesUsage = "cue [--project DIR] issues [ID]"
	verifyUsage = "cue [--project DIR] verify ISSUE VERSION pass|fail REF START_MS END_MS --evidence TEXT"
)

type issueReport struct {
	Scene         string   `json:"scene,omitempty"`
	Ref           string   `json:"ref,omitempty"`
	AudioSHA256   string   `json:"audio_sha256,omitempty"`
	Stage         string   `json:"stage,omitempty"`
	IssueArgs     []string `json:"issue_args"`
	MissingInputs []string `json:"missing_inputs"`
	Guidance      string   `json:"guidance"`
}

func newIssueReport(root, scene, ref, digest string) *issueReport {
	report := &issueReport{
		Scene: scene, Ref: ref, AudioSHA256: digest,
		MissingInputs: []string{"id", "start_ms", "end_ms", "expected", "observed", "evidence", "remedies", "recommendation", "tradeoffs"},
	}
	clock := "the cited take's source clock"
	if ref == "" {
		report.MissingInputs = append(report.MissingInputs, "ref", "audio_sha256", "stage")
	} else if strings.HasPrefix(ref, project.PlacementMixPrefix) {
		report.Stage = project.MixReviewStage
		clock = "the cited scene mix's clock"
	} else if strings.HasPrefix(ref, project.EditPrefix) {
		report.Stage = project.EditReviewStage
		clock = "the cited committed edit's clock"
	} else {
		report.Stage = project.RawReviewStage
	}
	report.Guidance = "Replace <file> with a JSON report. Copy the citation and supply a bare id, half-open start_ms and end_ms on " + clock +
		", plus expected, observed, and listening evidence."
	if ref == "" {
		report.Guidance += " Identify the retained take and use its ref, audio_sha256, and raw stage."
	}
	if scene == "" {
		scene = "<scene>"
		report.Guidance += " Replace <scene> with the scene of the cited take."
	}
	report.Guidance += " Compare an edit, regeneration with revised direction, and acceptance where appropriate. Supply at least two remedies as objects with action and rationale, and add significant or additional_spend as true where applicable." +
		" Set recommendation to one offered action. Key tradeoffs by action, each with quality, continuity, performance_risk, and cost. Weigh the performance risk of losing a good reading." +
		" Run issue_args to file, use listen_args to replay the evidence, and record the choice with cue decide issue:ID using the returned issue_version as --revision and a reason under the current editorial policy."
	report.IssueArgs = scopedArgs(root, "issue", scene, "<file>")
	return report
}

type issuePlayback struct {
	project.Issue
	ListenArgs []string `json:"listen_args"`
}

type verificationWindow struct {
	Clock      string `json:"clock,omitempty"`
	Issue      string `json:"issue,omitempty"`
	Version    string `json:"issue_version,omitempty"`
	Ref        string `json:"ref"`
	SampleRate int    `json:"sample_rate"`
	project.ReviewSpan
}

func issueWithPlayback(root, projectID string, issue project.Issue) issuePlayback {
	if issue.UnavailableEvidence == issue.Ref {
		return issuePlayback{Issue: issue}
	}
	return issuePlayback{issue, cliargs.IssuePlayback(issue.Ref, issue.StartMS, issue.EndMS, projectID, root)}
}

func issueDetail(root string, identity project.Identity, issue project.Issue, policy project.EditorialPolicy) any {
	playback := issueWithPlayback(root, identity.Project, issue)
	var guidance string
	var next []string
	switch {
	case issue.SupersededBy != "":
		guidance = "Issue " + issue.SupersededBy + " superseded this outcome. Use cue history issue:" + issue.ID + " for its earlier evidence and decisions."
		next = scopedArgs(root, "issues", issue.SupersededBy)
	case issue.Verification != nil:
		guidance = "The recorded check passed and closed the issue. Approval requires a separate decision."
		next = scopedArgs(root, "history", project.IssuePrefix+issue.ID)
	case issue.Resolution != nil:
		step := selectedIssueStep(root, playback)
		guidance, next = step.Task, step.NextArgs
	case issue.UnavailableEvidence != "":
		step := unavailableAudioStep(root, issue.Scene, issue.UnavailableEvidence)
		guidance, next = step.Task, step.NextArgs
	default:
		guidance = issueGuidance(issue, policy.Policy)
	}
	return struct {
		project.Identity
		project.EditorialPolicy
		issuePlayback
		Guidance string   `json:"guidance"`
		NextArgs []string `json:"next_args,omitempty"`
	}{identity, policy, playback, guidance, next}
}

func issueGuidance(issue project.Issue, policy string) string {
	var producer, agent []string
	for _, remedy := range issue.Remedies {
		if remedy.RequiresProducer(policy) {
			producer = append(producer, remedy.Action)
		} else {
			agent = append(agent, remedy.Action)
		}
	}
	var authority string
	if len(agent) > 0 {
		authority += " The agent may choose " + strings.Join(agent, ", ") + "."
	}
	if len(producer) > 0 {
		authority += " The producer must choose " + strings.Join(producer, ", ") + ". Report the producer's choice with --actor producer."
	}
	return "Review the evidence for issue " + issue.ID + ". The recommendation is " + issue.Recommendation +
		". Compare the offered remedies on quality, continuity, performance risk, and cost." + authority +
		" Record the choice before acting with cue decide issue:" + issue.ID + " ACTION --revision " + issue.IssueVersion +
		" --reason TEXT. Replace ACTION with an offered remedy and TEXT with the rationale."
}

func selectedIssueStep(root string, issue issuePlayback) productionStep {
	step := productionStep{Stage: "issue", Scene: issue.Scene, MediaStage: issue.Stage,
		Clock: project.ReviewClock(issue.Stage), NextArgs: issue.ListenArgs}
	subject := " for issue " + issue.ID + " in " + issue.Scene
	if issue.UnavailableEvidence != "" {
		return unavailableAudioStep(root, issue.Scene, issue.UnavailableEvidence)
	}
	switch issue.Resolution.Action {
	case "edit":
		step.Task = "Audition the cited passage" + subject + " as a baseline. Use cue api examples.repair for a private comparison. After editing, audition the changed passage in context and verify it against the reported expectation."
		if issue.RepairRef != "" {
			const contextMS = 350
			window := issue.RepairWindow
			start := max(0, window.StartFrame*1000/media.StereoRate-contextMS)
			end := min(issue.RepairDurationMS, media.DurationMS(window.EndFrame, media.StereoRate)+contextMS)
			location := "committed edit"
			step.VerificationWindow = &verificationWindow{Ref: issue.RepairRef, SampleRate: media.StereoRate, ReviewSpan: window}
			if strings.HasPrefix(issue.RepairRef, project.MixArtifactPrefix) {
				location = "committed program clock"
				step.VerificationWindow.Clock = project.ProgramReviewStage
				step.VerificationWindow.Issue = issue.ID
				step.VerificationWindow.Version = issue.IssueVersion
			}
			step.MediaStage = project.EditReviewStage
			switch {
			case strings.HasPrefix(issue.RepairRef, project.MixArtifactPrefix):
				step.MediaStage = project.ProgramReviewStage
			case strings.HasPrefix(issue.RepairRef, project.PlacementMixPrefix):
				step.MediaStage = project.MixReviewStage
			}
			step.Clock = project.ReviewClock(step.MediaStage)
			step.SampleRate = media.StereoRate
			step.NextArgs = scopedArgs(root, "listen", issue.RepairRef, strconv.FormatInt(start, 10), strconv.FormatInt(end, 10), "--compact")
			step.Task = "Recheck the changed passage" + subject + " on the " + location + ", then use cue verify " +
				issue.ID + " " + issue.IssueVersion + " pass|fail " + issue.RepairRef +
				" START_MS END_MS --evidence TEXT. Supply the actual listening bounds and evidence."
		}
	case "regenerate":
		return regenerationStep(root, issue)
	case "accept":
		step.Task = "Recheck the cited passage" + subject + " by ear against the expected result and the recorded acceptance rationale."
		step.Task += " Then record what you heard with cue verify " + issue.ID + " " + issue.IssueVersion +
			" pass|fail " + issue.Ref + " START_MS END_MS --evidence TEXT. Supply the actual listening bounds and evidence."
	}
	return step
}

func regenerationStep(root string, issue issuePlayback) productionStep {
	scene := strings.TrimPrefix(issue.Scene, project.ScenePrefix)
	step := productionStep{Stage: "issue", Scene: issue.Scene, NextArgs: scopedArgs(root, "context", scene),
		Task: "Draft revised direction for issue " + issue.ID + " using the evidence and scene context. Any purchase requires separate authorization."}
	if issue.Resolution.Policy == "consultative" {
		step.Task += " Ask for the direction change as well and report it with cue decide " + issue.Scene + " TOKEN revise --actor producer --reason TEXT."
	}
	task := issue.Regeneration
	if task == nil {
		return step
	}
	keep := " Preserve " + task.PriorTake + " by name with cue takes " + scene + " --keep NAME REF --reason TEXT."
	switch {
	case task.ReplacementDamaged:
		step.NextArgs = scopedArgs(root, "takes", scene)
		step.Task = "The delivered retake is unavailable. Restore the exact bytes for " + task.ReplacementTake + " before comparing both readings."
	case task.ReplacementTake != "":
		// Keep both excerpts short enough to play together. The replacement
		// clock can end before the original passage begins.
		const maxExcerptMS = 3500
		priorEnd := issue.StartMS + min(issue.EndMS-issue.StartMS, maxExcerptMS)
		replacementLength := min(priorEnd-issue.StartMS, task.ReplacementMS)
		replacementStart := min(issue.StartMS, task.ReplacementMS-replacementLength)
		selector := func(ref string, start, end int64) string {
			return fmt.Sprintf("%s:%d:%d", ref, start, end)
		}
		step.NextArgs = scopedArgs(root, "takes", scene, "--compare",
			selector(task.PriorSelector, issue.StartMS, priorEnd),
			selector(task.ReplacementSelector, replacementStart, replacementStart+replacementLength))
		if task.Adopted {
			step.Task = "Compare both readings and recheck the adopted retake. Record what you heard with cue verify " +
				issue.ID + " " + issue.IssueVersion + " pass|fail " + task.ReplacementTake + " START_MS END_MS --evidence TEXT."
		} else {
			step.Task = "Compare the retained prior reading and the delivered retake. To adopt the retake, use cue takes " +
				scene + " --select " + task.ReplacementTake + " --base REV --reason TEXT. To keep the original, report the producer's choice with cue decide issue:" +
				issue.ID + " accept --revision " + issue.IssueVersion + " --reason TEXT --actor producer. Then recheck the chosen reading and record the result with cue verify."
			if !task.Named {
				step.Task += keep
			}
		}
	case task.Attempt.Ref != "":
		action := "recover"
		if task.Attempt.Status == "queued" {
			action = "poll"
		}
		step.NextArgs = scopedArgs(root, action, task.Attempt.Ref)
		step.Task = "Inspect the retained retake order and follow the delivery recovery or polling instructions."
	case !task.Named:
		step.NextArgs = scopedArgs(root, "takes", scene)
		step.Task += keep
	case task.Grant != "":
		step.NextArgs = scopedArgs(root, "show", task.Quote)
		step.Task = "Review the revised quote and its separate authorization before ordering the retake."
	case task.RequestDigest != "":
		step.NextArgs = scopedArgs(root, "plan", scene)
		step.Task = "Inspect the revised recording plan, then use cue estimate for a fresh quote and obtain separate producer spending authorization."
	}
	if issue.Resolution.Policy == "delegated" && issue.Resolution.Actor == "agent" {
		step.Task += " The producer must confirm regeneration with cue decide issue:" + issue.ID +
			" regenerate --revision " + issue.IssueVersion + " --reason TEXT --actor producer before a paid order."
	}
	return step
}

func fileIssue(p *project.Project, scene, path string) (any, *commandError) {
	identity, issue, policy, err := p.FileIssue(scene, path)
	if err != nil {
		return nil, issueError(err)
	}
	return issueDetail(p.RootPath(), identity, issue, policy), nil
}

func showIssues(p *project.Project, args []string, now time.Time) (any, *commandError) {
	var id string
	if len(args) == 1 {
		id = args[0]
	}
	identity, issues, policy, err := p.Issues(id, now)
	if err != nil {
		return nil, issueError(err)
	}
	if id != "" {
		return issueDetail(p.RootPath(), identity, issues[0], policy), nil
	}
	records := make([]issuePlayback, 0, len(issues))
	for _, issue := range issues {
		records = append(records, issueWithPlayback(p.RootPath(), identity.Project, issue))
	}
	return struct {
		project.Identity
		Issues []issuePlayback `json:"issues"`
	}{identity, records}, nil
}

func verifyIssue(p *project.Project, args []string) (any, *commandError) {
	id, version, outcome, ref := args[0], args[1], args[2], args[3]
	start, startErr := strconv.ParseInt(args[4], 10, 64)
	end, endErr := strconv.ParseInt(args[5], 10, 64)
	if startErr != nil || endErr != nil {
		return nil, invalidIssueRange(ref, "Use whole milliseconds for START_MS and END_MS.")
	}
	identity, newVersion, check, err := p.VerifyIssue(id, version, project.IssueVerification{
		Outcome: outcome, Ref: ref, StartMS: start, EndMS: end, Evidence: args[7],
	})
	if err != nil {
		return nil, issueError(err)
	}
	next := scopedArgs(p.RootPath(), "next")
	if check.Outcome == "fail" {
		next = scopedArgs(p.RootPath(), "issues", id)
	}
	return struct {
		projectResult
		project.IssueOutcome
		IssueVersion string `json:"issue_version"`
	}{projectResult{identity, next}, project.IssueOutcome{ID: id, Verification: check}, newVersion}, nil
}

func showIssueHistory(p *project.Project, id string) (any, *commandError) {
	identity, history, err := p.IssueHistory(id)
	if err != nil {
		return nil, issueError(err)
	}
	return struct {
		projectResult
		Ref     string               `json:"ref"`
		History []project.IssueEvent `json:"history"`
	}{projectResult{identity, scopedArgs(p.RootPath(), "issues", id)}, project.IssuePrefix + id, history}, nil
}

func invalidIssueRange(ref, message string) *commandError {
	return &commandError{Code: "INVALID_ISSUE_RANGE", Message: message, Subject: ref,
		Hint: "Check the cited take's duration with cue show take:ID and choose a playable half-open interval."}
}

func issueError(err error) *commandError {
	var problem *project.SceneProblem
	var subject string
	if errors.As(err, &problem) {
		subject = problem.Subject
	}
	diagnostic := &commandError{Message: err.Error(), Subject: subject}
	switch {
	case errors.Is(err, project.ErrIssueFile):
		diagnostic.Code = "ISSUE_READ_FAILED"
		diagnostic.Hint = "Supply a readable JSON file using a caller-relative or absolute path."
	case errors.Is(err, project.ErrInvalidIssue):
		diagnostic.Code = "INVALID_ISSUE"
		diagnostic.Hint = "Run cue help issue for the report fields and cite a retained take from this scene."
	case errors.Is(err, project.ErrIssueID):
		diagnostic.Code = "INVALID_ISSUE_ID"
		diagnostic.Hint = "Use a bare ID starting with an ASCII letter or digit, followed by letters, digits, underscores, or hyphens."
	case errors.Is(err, project.ErrIssueConflict):
		diagnostic.Code = "ISSUE_ID_CONFLICT"
		diagnostic.Hint = "Use cue issues ID to read the saved report or choose an unused ID."
	case errors.Is(err, project.ErrIssueMissing):
		diagnostic.Code = "ISSUE_NOT_FOUND"
		diagnostic.Hint = "Run cue issues for the IDs filed in this project."
	case errors.Is(err, project.ErrIssueRange):
		return invalidIssueRange(subject, err.Error())
	case errors.Is(err, project.ErrIssueVersion):
		diagnostic.Code = "STALE_ISSUE_VERSION"
		diagnostic.Hint = "Run cue issues ID and review its evidence and current authority. Use its issue_version as VERSION for verify or with --revision for decide."
	case errors.Is(err, project.ErrRepairDecision):
		diagnostic.Code = "REPAIR_DECISION_REQUIRED"
		diagnostic.Hint = "Inspect the issue and record an edit choice under the current editorial policy."
	case errors.Is(err, project.ErrIssueResolved):
		diagnostic.Code = "ISSUE_REMEDY_SELECTED"
		diagnostic.Hint = "Run cue issues ID to read the selected remedy and its follow-up task."
	case errors.Is(err, project.ErrIssueClosed):
		diagnostic.Code = "ISSUE_CLOSED"
		diagnostic.Hint = "Read cue history issue:ID or file a successor with supersedes set to this issue's bare ID."
	case errors.Is(err, project.ErrIssueSupersession):
		diagnostic.Code = "INVALID_ISSUE_SUPERSESSION"
		diagnostic.Hint = "Use cue issues to find a resolved issue that has no successor, then supply its bare ID in supersedes."
	case errors.Is(err, project.ErrIssueRemedy):
		diagnostic.Code = "ISSUE_REMEDY_UNAVAILABLE"
		diagnostic.Hint = "Run cue issues ID and choose one of its offered remedies."
	case errors.Is(err, project.ErrIssueAuthority):
		diagnostic.Code = "ISSUE_PRODUCER_REQUIRED"
		diagnostic.Hint = "Ask the producer to choose a remedy. Report their choice with --actor producer and their rationale with --reason."
	case errors.Is(err, project.ErrVerificationRemedy):
		diagnostic.Code = "ISSUE_REMEDY_REQUIRED"
		diagnostic.Hint = "Run cue issues ID to read the evidence and use cue decide issue:ID to select a remedy."
	case errors.Is(err, project.ErrVerificationEvidence):
		diagnostic.Code = "VERIFICATION_EVIDENCE_REQUIRED"
		diagnostic.Hint = "Use --evidence TEXT to record what you heard in the verification window."
	case errors.Is(err, project.ErrVerificationOutcome):
		diagnostic.Code = "INVALID_VERIFICATION_OUTCOME"
		diagnostic.Hint = "Supply pass or fail based on the result you heard."
	case errors.Is(err, project.ErrVerificationResult):
		diagnostic.Code = "VERIFICATION_RESULT_UNAVAILABLE"
		diagnostic.Hint = "Run cue issues ID for the remedy and its follow-up. Audition the cited original for acceptance or the committed result of a repair or replacement."
	case errors.Is(err, project.ErrReviewSource):
		diagnostic.Code = "STALE_AUDIO_SOURCE"
		diagnostic.Hint = "Use the digest from cue show take:ID. If the retained original is damaged, restore its bytes and run cue check on its scene."
	default:
		diagnostic = projectError(err)
		diagnostic.Subject = subject
	}
	return diagnostic
}

type openIssue struct {
	ID             string                           `json:"id"`
	Scene          string                           `json:"scene"`
	Remedies       []project.IssueRemedy            `json:"remedies"`
	Recommendation string                           `json:"recommendation"`
	Tradeoffs      map[string]project.IssueTradeoff `json:"tradeoffs"`
}

func openIssueSummaries(issues []project.Issue) []openIssue {
	result := make([]openIssue, 0, len(issues))
	for _, issue := range issues {
		result = append(result, openIssue{
			ID: issue.ID, Scene: issue.Scene, Remedies: issue.Remedies, Recommendation: issue.Recommendation, Tradeoffs: issue.Tradeoffs,
		})
	}
	return result
}
