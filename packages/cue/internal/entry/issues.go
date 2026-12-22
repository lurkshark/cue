package entry

import (
	"errors"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	issueUsage  = "cue [--project DIR] issue SCENE FILE"
	issuesUsage = "cue [--project DIR] issues [ID]"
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
		Guidance:      "Replace <file> with a JSON report. Use milliseconds on the cited take's source clock where you heard the defect. Supply what you expected, what you observed, and the listening evidence. See cue help issue for the remedy and tradeoff fields.",
	}
	if ref == "" {
		report.MissingInputs = append(report.MissingInputs, "ref", "audio_sha256", "stage")
		report.Guidance += " Identify the retained take you heard and use its digest and raw stage."
	} else {
		report.Stage = project.RawReviewStage
	}
	if scene == "" {
		scene = "<scene>"
		report.Guidance += " Replace <scene> with the scene of the cited take."
	}
	report.IssueArgs = scopedArgs(root, "issue", scene, "<file>")
	return report
}

type issuePlayback struct {
	project.Issue
	ListenArgs []string `json:"listen_args"`
}

func issueWithPlayback(root string, issue project.Issue) issuePlayback {
	return issuePlayback{issue, scopedArgs(root, "listen", issue.Ref,
		strconv.FormatInt(issue.StartMS, 10), strconv.FormatInt(issue.EndMS, 10), "--compact")}
}

func issueDetail(root string, identity project.Identity, issue project.Issue, policy project.EditorialPolicy) any {
	playback := issueWithPlayback(root, issue)
	guidance := issueGuidance(issue, policy.Policy)
	var next []string
	if issue.Resolution != nil {
		step := selectedIssueStep(root, playback)
		guidance, next = step.Task, step.NextArgs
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
	step := productionStep{Stage: "issue", NextArgs: issue.ListenArgs}
	subject := " for issue " + issue.ID + " in " + issue.Scene
	if issue.EvidenceUnavailable {
		step.Task = "Restore the exact retained audio" + subject + " and retry playback before resuming the selected remedy. For different audio, file a fresh report and record a new decision against its evidence."
		return step
	}
	switch issue.Resolution.Action {
	case "edit":
		step.Task = "Audition the cited passage" + subject + " as a baseline. After editing, audition the changed passage in context and verify it against the reported expectation."
	case "regenerate":
		step.Task = "Draft revised direction" + subject + " using the evidence and scene context. Any purchase requires separate authorization."
		step.NextArgs = scopedArgs(root, "context", strings.TrimPrefix(issue.Scene, project.ScenePrefix))
	case "accept":
		step.Task = "Recheck the cited passage" + subject + " by ear against the expected result and the recorded acceptance rationale."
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

func showIssues(p *project.Project, args []string) (any, *commandError) {
	var id string
	if len(args) == 1 {
		id = args[0]
	}
	identity, issues, policy, err := p.Issues(id)
	if err != nil {
		return nil, issueError(err)
	}
	if id != "" {
		return issueDetail(p.RootPath(), identity, issues[0], policy), nil
	}
	records := make([]issuePlayback, 0, len(issues))
	for _, issue := range issues {
		records = append(records, issueWithPlayback(p.RootPath(), issue))
	}
	return struct {
		project.Identity
		Issues []issuePlayback `json:"issues"`
	}{identity, records}, nil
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
		diagnostic.Code = "INVALID_ISSUE_RANGE"
		diagnostic.Hint = "Check the cited take's duration with cue show take:ID and choose a playable half-open interval."
	case errors.Is(err, project.ErrIssueVersion):
		diagnostic.Code = "STALE_ISSUE_VERSION"
		diagnostic.Hint = "Run cue issues ID, review the evidence and current authority, and pass its issue_version with --revision."
	case errors.Is(err, project.ErrIssueResolved):
		diagnostic.Code = "ISSUE_REMEDY_SELECTED"
		diagnostic.Hint = "Run cue issues ID to read the selected remedy and its follow-up task."
	case errors.Is(err, project.ErrIssueRemedy):
		diagnostic.Code = "ISSUE_REMEDY_UNAVAILABLE"
		diagnostic.Hint = "Run cue issues ID and choose one of its offered remedies."
	case errors.Is(err, project.ErrIssueAuthority):
		diagnostic.Code = "ISSUE_PRODUCER_REQUIRED"
		diagnostic.Hint = "Ask the producer to choose a remedy. Report their choice with --actor producer and their rationale with --reason."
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

func nextWithIssues(override, root string, state project.Production) intakeResult {
	result := nextIntake(override, state)
	if len(state.OpenIssues) == 0 && state.SelectedIssue == nil {
		return result
	}
	planned := result.productionStep
	result.PlannedWork = &planned
	if len(state.OpenIssues) == 0 {
		result.productionStep = selectedIssueStep(root, issueWithPlayback(root, *state.SelectedIssue))
		return result
	}
	result.OpenIssues = make([]openIssue, 0, len(state.OpenIssues))
	for _, issue := range state.OpenIssues {
		result.OpenIssues = append(result.OpenIssues, openIssue{
			ID: issue.ID, Scene: issue.Scene, Remedies: issue.Remedies, Recommendation: issue.Recommendation, Tradeoffs: issue.Tradeoffs,
		})
	}
	issue := state.OpenIssues[0]
	result.productionStep = productionStep{
		Stage: "issue", Task: issueGuidance(issue, result.Policy), NextArgs: scopedArgs(root, "issues", issue.ID),
	}
	return result
}
