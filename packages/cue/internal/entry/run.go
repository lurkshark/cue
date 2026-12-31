package entry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type commandError struct {
	FailureReason string `json:"failure_reason,omitempty"`
	Code          string `json:"code"`
	Message       string `json:"message"`
	Hint          string `json:"hint"`
	Subject       string `json:"subject,omitempty"`
	Line          int    `json:"line,omitempty"`
	Operation     string `json:"operation,omitempty"`

	includeSubject bool
}

func (e commandError) MarshalJSON() ([]byte, error) {
	type diagnostic commandError
	if e.includeSubject && e.Subject == "" {
		return json.Marshal(struct {
			diagnostic
			Subject string `json:"subject"`
		}{diagnostic(e), e.Subject})
	}
	return json.Marshal(diagnostic(e))
}

func Run(args []string, in io.Reader, out, _ io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) int {
	handles := audioHandles{getenv: getenv, now: now}
	if len(args) == 1 && args[0] == "mcp" {
		return serveMCP(in, out, handles, transport)
	}
	result, err := dispatch(args, in, handles, transport)
	return writeResult(out, result, err)
}

func writeResult(out io.Writer, result any, err *commandError) int {
	status := 0
	if err != nil {
		if result == nil {
			result = struct {
				Error *commandError `json:"error"`
			}{err}
		}
		status = 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return 1
	}
	return status
}

func dispatch(args []string, in io.Reader, handles audioHandles, transport http.RoundTripper) (any, *commandError) {
	var override string
	if len(args) > 0 && args[0] == "--project" {
		if len(args) < 2 || args[1] == "" {
			return nil, usageError()
		}
		override, args = args[1], args[2:]
	}
	if len(args) == 0 || len(args) == 1 && isHelp(args[0]) {
		return help(nil)
	}
	if len(args) == 2 && isHelp(args[1]) && args[0] != "--version" {
		return help(args[:1])
	}
	if args[0] == "help" {
		return help(args[1:])
	}
	if len(args) == 3 && args[0] == "import" && isHelp(args[2]) {
		return help(args[:2])
	}
	if len(args) >= 4 && args[len(args)-3] == "--expect" && resumeReadCommand(args[:len(args)-3]) {
		return dispatchResumeRead(override, args, in, handles, transport)
	}
	switch args[0] {
	case "version", "--version":
		if len(args) != 1 || override != "" {
			return nil, usageError()
		}
		return executableVersion(), nil
	case "prices":
		return pricesCommand(args[1:], handles.getenv, transport)
	case "grant":
		return grantCommand(override, args[1:], handles.now)
	case "submit":
		return submitCommand(override, args[1:], handles.getenv, handles.now, transport)
	case "poll":
		return pollCommand(override, args[1:], handles.getenv, transport)
	case "sync-cost":
		return syncCostCommand(override, args[1:], handles.getenv, transport)
	case "api":
		if len(args) == 2 && (args[1] == "recipes" || args[1] == "libraries") {
			return recipeCommand(override, args[1], "", hosted.EffectiveLimits(handles.getenv("CUE_HOST_LIMITS")))
		}
		return scriptAPI(args[1:], handles.getenv)
	case "register":
		if len(args) != 2 {
			return nil, &commandError{Code: "USAGE", Message: "Register requires one project recipe reference.", Hint: registerRecipeUsage}
		}
		return recipeCommand(override, args[0], args[1], hosted.EffectiveLimits(handles.getenv("CUE_HOST_LIMITS")))
	case "strategies":
		if len(args) != 1 {
			return nil, usageError()
		}
		return strategyCommand(override, "")
	case "show":
		if len(args) == 2 && strings.HasPrefix(args[1], project.StrategyPrefix) {
			return strategyCommand(override, args[1])
		}
		if len(args) == 2 && namedRecipeRef(args[1]) {
			return recipeCommand(override, args[0], args[1], hosted.EffectiveLimits(handles.getenv("CUE_HOST_LIMITS")))
		}
	case "eval", "run":
		return inspectScript(override, args, in, reportPages(handles))
	case "treat":
		return treat(args[1:])
	case "reel":
		return handles.recurringReel(args[1:])
	case "audition":
		return auditionScene(override, args[1:], handles)
	}
	if (args[0] == "check" || args[0] == "render") && len(args) > 1 && args[1] == "--lines" {
		return lineAssembly(args[0], args[2:])
	}

	if args[0] == "init" {
		if override != "" || len(args) != 2 || args[1] == "" {
			return nil, usageError()
		}
		return initProject(args[1])
	}
	if args[0] == "probe" {
		if len(args) != 2 || args[1] == "" {
			return nil, &commandError{Code: "USAGE", Message: "Probe requires one file path.", Hint: "Run cue help probe for usage."}
		}
		return probe(args[1])
	}
	if args[0] == "listen" {
		if len(args) > 1 && args[1] == "--batch" {
			return handles.listenBatch(in, override, args[2:])
		}
		return listen(args[1:], override, handles)
	}
	if args[0] == "analyze" {
		return analyze(override, args[1:])
	}
	if args[0] == "windows" {
		return windows(override, args[1:])
	}
	if args[0] == "terms" {
		return terms(override, args[1:])
	}
	if args[0] == "compare" {
		if len(args) > 1 && args[1] == "--term" {
			return handles.compareTerm(override, args[2:])
		}
		req, diagnostic := parseCompare(args[1:])
		if diagnostic != nil {
			return nil, diagnostic
		}
		p, diagnostic := resolveProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		return handles.compareVoice(p, override, req)
	}
	if args[0] == "reference" || args[0] == "cast-reference" {
		operands := args[1:]
		casting := args[0] == "cast-reference"
		if casting {
			if len(operands) == 0 || strings.HasPrefix(operands[0], "--") {
				return nil, usageError()
			}
			operands = append(append([]string{}, operands...), "--purpose", project.GenerationPurpose)
		}
		request, diagnostic := parseReference(operands)
		request.casting = casting
		if diagnostic != nil {
			return nil, diagnostic
		}
		p, diagnostic := resolveProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		return reference(p, override, request)
	}
	if args[0] == "show" && len(args) > 1 && strings.HasPrefix(args[1], audioHandlePrefix) {
		if len(args) != 2 {
			return nil, usageError()
		}
		return handles.show(args[1], override)
	}
	if !validProjectArgs(args) {
		if args[0] == "apply" {
			return nil, &commandError{Code: "USAGE", Message: "Apply requires a proposal ID and a reason.", Hint: applyUsage}
		}
		if args[0] == "recover" {
			return nil, &commandError{Code: "USAGE", Message: "Recover requires one provider job reference.", Hint: recoverUsage}
		}
		if args[0] == "charge" {
			return nil, &commandError{Code: "USAGE", Message: "Charge requires a job or outside order, an amount, and a verification reason.", Hint: chargeUsage + " or " + externalChargeUsage}
		}
		return nil, usageError()
	}
	if args[0] == "estimate" && args[1] == "--remaining" {
		return estimateRemainingCommand(override, args[2:])
	}
	openProject := resolveProject
	if args[0] == "storage" && len(args) <= 2 {
		// Reports read the catalog as it stands, without triggering upgrades.
		openProject = resolveProjectMarker
	}
	p, diagnostic := openProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	return runProjectCommand(p, override, args, handles)
}

func dispatchResumeRead(root string, args []string, in io.Reader, handles audioHandles, transport http.RoundTripper) (any, *commandError) {
	want := project.Identity{Project: args[len(args)-2], Revision: args[len(args)-1]}
	read := args[:len(args)-3]
	conflict := func(message string) *commandError {
		return &commandError{Code: "STALE_RESUME_REVISION", Subject: want.Revision, Message: message,
			Hint: "Open the original project or run cue next again to get an action for its current revision."}
	}
	check := func() *commandError {
		p, diagnostic := resolveProjectMarker(root)
		if diagnostic != nil {
			return conflict("The project for this saved resume action is unavailable.")
		}
		defer p.Close()
		if err := p.PrepareCatalog(); err != nil {
			return projectError(err)
		}
		view, err := p.Inspect(context.Background())
		if err != nil {
			return projectError(err)
		}
		defer view.Close()
		if view.Identity != want {
			return conflict("The project or content revision changed since this action was suggested.")
		}
		return nil
	}
	if diagnostic := check(); diagnostic != nil {
		return nil, diagnostic
	}
	result, diagnostic := dispatch(scopedArgs(root, read...), in, handles, transport)
	if conflict := check(); conflict != nil {
		return nil, conflict
	}
	return result, diagnostic
}

func resumeReadCommand(args []string) bool {
	switch args[0] {
	case "review":
		return len(args) == 2 || len(args) == 4 && args[2] == "--page"
	case "listen", "takes":
		return !slices.Contains(args, "--out") && (args[0] == "listen" && len(args) > 1 && project.IsRetainedPlaybackRef(args[1]) ||
			args[0] == "takes" && (len(args) == 2 || len(args) > 2 && args[2] == "--compare"))
	case "check":
		return len(args) == 2 && args[1] != "--lines" || validAudit(args)
	case "context", "history", "issues", "plan", "proposals", "show", "status":
		return true
	default:
		return false
	}
}

func resolveProject(override string) (*project.Project, *commandError) {
	p, diagnostic := resolveProjectMarker(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if err := p.PrepareCatalog(); err != nil {
		p.Close()
		return nil, projectError(err)
	}
	return p, nil
}

func resolveProjectMarker(override string) (*project.Project, *commandError) {
	p, err := project.Resolve(override)
	switch {
	case errors.Is(err, project.ErrMissing):
		return nil, &commandError{Code: "NO_PROJECT", Message: "No Cue project marker was found.", Hint: "Try cue --project ./production next, replacing ./production with the project root."}
	case err != nil:
		return nil, &commandError{Code: "INVALID_PROJECT", Message: err.Error(), Hint: "Check marker permissions and remove symbolic links from the metadata path. Restore damaged metadata from a backup."}
	}
	return p, nil
}

type projectResult struct {
	project.Identity
	NextArgs []string `json:"next_args"`
}

func initProject(path string) (any, *commandError) {
	id, err := project.Init(path)
	switch {
	case errors.Is(err, project.ErrExists):
		return nil, &commandError{Code: "PROJECT_EXISTS", Message: err.Error(), Hint: "Choose a new or empty directory."}
	case err != nil:
		return nil, &commandError{Code: "PROJECT_INIT_FAILED", Message: err.Error(), Hint: "Check the destination path and write permissions, then retry cue init PATH."}
	}
	return projectResult{id, scopedArgs(path, "next")}, nil
}

func validProjectArgs(args []string) bool {
	switch args[0] {
	case "next", "proposals", "sounds", "jobs":
		return len(args) == 1
	case "recover":
		return len(args) == 2 && strings.HasPrefix(args[1], project.JobPrefix)
	case "charge":
		return len(args) == 5 && strings.HasPrefix(args[1], project.JobPrefix) && args[3] == "--reason" || len(args) == 7 && args[1] == "--external" && args[5] == "--reason"
	case "budget":
		return len(args) == 1 || len(args) == 3 && args[1] == "--set"
	case "cache":
		return len(args) == 1 || len(args) == 2 && (args[1] == "--verify" || args[1] == "--clear")
	case "storage":
		return len(args) == 1 || len(args) == 2 && args[1] == "--verify" ||
			len(args) == 5 && args[1] == "--export" && args[2] != "" && args[3] == "--out" && args[4] != ""
	case "sound":
		return (len(args) == 3 || len(args) == 5) && args[2] != ""
	case "apply":
		return len(args) == 4 && args[1] != "" && args[2] == "--reason"
	case "status", "history":
		return len(args) <= 2
	case "issue":
		return len(args) == 3 && args[1] != "" && args[2] != ""
	case "issues":
		return len(args) == 1 || len(args) == 2 && args[1] != ""
	case "verify":
		return len(args) == 9 && args[7] == "--evidence"
	case "decide":
		if len(args) >= 2 && strings.HasPrefix(args[1], project.IssuePrefix) {
			return len(args) >= 3
		}
		return len(args) >= 4
	case "mark":
		return len(args) == 7 && args[5] == "--sha"
	case "impact":
		if len(args) == 1 {
			return true
		}
		switch args[1] {
		case "line":
			return len(args) == 5
		case "voice":
			return len(args) == 4
		case "bible", "strategy":
			return len(args) == 3
		}
		return false
	case "import":
		if len(args) >= 2 && args[1] == "audition" {
			return len(args) == 7 && args[2] != "" && args[3] == "--quote" && args[4] != "" &&
				args[5] == "--receipt" && args[6] != ""
		}
		if len(args) >= 2 && args[1] == "take" {
			return len(args) == 9 && args[3] == "--scene" && args[5] == "--job" && args[7] == "--id" && args[2] != ""
		}
		if len(args) >= 2 && (args[1] == "transcript" || args[1] == "receipt") {
			return len(args) == 5 && args[3] == "--take" && args[2] != "" && args[4] != ""
		}
		if len(args) < 5 || args[3] != "--id" {
			return false
		}
		switch args[1] {
		case "source", "strategy":
			return len(args) == 5
		case "voice", "scene", "document":
			return len(args) == 5 || len(args) == 7 && args[5] == "--base" && args[6] != ""
		}
		return false
	case "add-scene", "export":
		return len(args) == 3
	case "show":
		return len(args) == 2 || len(args) == 4 && (args[1] == "brief" || strings.HasPrefix(args[1], project.ScenePrefix)) && args[2] == "--at" && args[3] != ""
	case "check":
		return len(args) == 2 || validAudit(args) || len(args) > 2 && args[1] == "program" && args[2] != "--audit"
	case "context", "publish":
		return len(args) == 2
	case "cast":
		if len(args) > 1 && args[1] == "--voice" {
			return len(args) >= 3 && args[2] != "" &&
				(len(args) == 3 || (len(args) == 5 || len(args) == 7 && args[5] == "--direction") && args[3] == "--line")
		}
		return len(args) == 4 && args[1] != "" && args[2] != ""
	case "test-line":
		return (len(args) == 3 || len(args) == 5 && args[3] == "--term" && args[4] != "") &&
			args[1] != "" && args[2] != ""
	case "plan", "prompts":
		return len(args) == 2 && args[1] != "" && !strings.HasPrefix(args[1], "--")
	case "estimate":
		if len(args) >= 2 && args[1] == "--remaining" {
			return !slices.ContainsFunc(args[2:], func(ref string) bool {
				return ref == "" || strings.HasPrefix(ref, "--")
			})
		}
		if len(args) == 2 && args[1] == "--script" {
			return true
		}
		return (len(args) == 2 || len(args) == 3 && args[2] == "--unknown-rate") &&
			args[1] != "" && !strings.HasPrefix(args[1], "--")
	case "compile":
		if len(args) < 2 || args[1] == "" || strings.HasPrefix(args[1], "--") {
			return false
		}
		options := args[2:]
		if len(options) > 0 && options[0] == "--wire" {
			options = options[1:]
		}
		return len(options) == 2 && options[0] == "--out" && options[1] != ""
	case "program":
		return validProgramArgs(args[1:])
	case "mix-check", "suggest", "render", "master":
		if args[0] == "render" && len(args) > 1 && args[1] == "program" {
			return true
		}
		return validMixArgs(args)
	case "review":
		return len(args) >= 2
	case "takes":
		return len(args) >= 2 && args[1] != "" && !strings.HasPrefix(args[1], "--")
	case "retire", "restore":
		return len(args) == 6 && args[2] == "--base" && args[4] == "--reason"
	case "answer":
		return len(args) >= 3 && len(args)%2 == 1
	case "setup":
		return len(args) == 1 || len(args) == 2 && args[1] == "--preview"
	default:
		return false
	}
}

func runProjectCommand(p *project.Project, override string, args []string, handles audioHandles) (any, *commandError) {
	next := scopedArgs(override, "next")
	var result any
	var err error
	switch args[0] {
	case "budget":
		return budgetCommand(p, override, args[1:])
	case "jobs":
		return spendJobsCommand(p)
	case "charge":
		return chargeCommand(p, override, args[1:])
	case "recover":
		identity, attempt, recoverErr := p.RecoverProviderDelivery(args[1])
		if recoverErr != nil {
			return nil, projectCommandError(recoverErr)
		}
		return providerJobDetail(p.RootPath(), identity, attempt, next), nil
	case "cast":
		if args[1] == "--voice" {
			return roleCastCommand(p, override, args[2:], handles.now())
		}
		return castCommand(p, override, args[1], args[2], args[3], handles.now())
	case "test-line":
		return testLineCommand(p, override, args, handles.now())
	case "plan", "prompts", "compile":
		return compileCommand(p, override, args)
	case "estimate":
		if args[1] == "--script" {
			return scriptForecastCommand(p, override)
		}
		return estimateRecordingsCommand(p, override, args[1], handles.now(), len(args) == 3)
	case "next":
		state, readErr := p.Resume(handles.now())
		if readErr != nil {
			return nil, projectError(readErr)
		}
		return resumeProduction(override, p.RootPath(), state), nil
	case "status":
		if len(args) == 2 {
			identity, status, statusErr := p.SceneStatus(strings.TrimPrefix(args[1], project.ScenePrefix))
			result, err = struct {
				projectResult
				project.SceneStatus
			}{projectResult{identity, next}, status}, statusErr
			break
		}
		state, readErr := p.Production(project.ProductionStatus)
		result, err = struct {
			projectResult
			Sources       []project.SourceSummary  `json:"sources"`
			Scenes        []project.SceneStatus    `json:"scenes"`
			RetiredScenes []project.SceneStatus    `json:"retired_scenes"`
			Voices        []project.VoiceSummary   `json:"voices"`
			Approvals     []project.ApprovalStatus `json:"approvals"`
			OpenIssues    []openIssue              `json:"open_issues,omitempty"`
			IssueOutcomes []project.IssueOutcome   `json:"issue_outcomes,omitempty"`
			Billing       *billingHandoff          `json:"billing,omitempty"`
			deliveryHandoff
		}{projectResult{state.Identity, next}, state.Sources, state.Scenes, state.RetiredScenes, state.Voices, state.Approvals,
			openIssueSummaries(state.OpenIssues), state.IssueOutcomes, productionBilling(p.RootPath(), state.Budget, state.SpendAttempts),
			productionDelivery(p.RootPath(), state)}, readErr
	case "decide":
		if id, ok := strings.CutPrefix(args[1], project.IssuePrefix); ok {
			return decideIssue(p, id, args[2:], handles.now())
		}
		return decide(p, override, args[1:], handles.now)
	case "mark":
		start, startErr := strconv.ParseInt(args[3], 10, 64)
		end, endErr := strconv.ParseInt(args[4], 10, 64)
		if startErr != nil || endErr != nil {
			return nil, &commandError{Code: "INVALID_MARK", Message: "Source mark bounds must be whole milliseconds.", Hint: "Run cue help mark for valid bounds.", Subject: args[2]}
		}
		mark := project.TakeMark{Take: project.TakePrefix + strings.TrimPrefix(args[1], project.TakePrefix), Name: args[2], Digest: args[6], StartMS: start, EndMS: end}
		identity, markErr := p.MarkTake(mark)
		result, err = struct {
			projectResult
			project.TakeMark
		}{projectResult{identity, scopedArgs(override, "impact")}, mark}, markErr
	case "impact":
		var edit project.ImpactEdit
		switch {
		case len(args) == 1:
		case args[1] == "line":
			edit = project.ImpactEdit{Field: "text", Target: args[2], Cue: args[3], Value: args[4]}
		case args[1] == "voice":
			edit = project.ImpactEdit{Field: "direction", Target: args[2], Value: args[3]}
		default:
			edit = project.ImpactEdit{Field: args[1], Value: args[2]}
		}
		identity, summary, impactErr := p.PreviewImpact(edit)
		result, err = struct {
			projectResult
			Impact project.ImpactSummary `json:"impact"`
		}{projectResult{identity, scopedArgs(override, "status")}, summary}, impactErr
	case "add-scene":
		identity, scene, sceneErr := p.AddScene(args[1], args[2])
		result, err = sceneResult{projectResult{identity, next}, scene}, sceneErr
	case "retire", "restore":
		identity, scene, sceneErr := p.SetSceneRetired(args[1], args[3], args[5], args[0] == "retire")
		result, err = sceneResult{projectResult{identity, next}, scene}, sceneErr
	case "context":
		identity, context, contextErr := p.SceneContext(strings.TrimPrefix(args[1], project.ScenePrefix))
		result, err = struct {
			projectResult
			project.SceneContext
			Billing *billingHandoff `json:"billing,omitempty"`
			Learn   []string        `json:"learn"`
		}{projectResult{identity, next}, context, productionBilling(p.RootPath(), context.Budget, context.SpendAttempts),
			sceneContextHelp(context)}, contextErr
	case "check":
		if validAudit(args) {
			return auditProgram(p, len(args) == 4)
		}
		if args[1] == "program" {
			return programCommand(p, override, args[2:], true, handles.getenv)
		}
		return checkRecordings(p, override, strings.TrimPrefix(args[1], project.ScenePrefix))
	case "program":
		if len(args) > 1 && args[1] == "--check" {
			return programCommand(p, override, args[2:], true, handles.getenv)
		}
		return programCommand(p, override, args[1:], false, handles.getenv)
	case "mix-check", "suggest", "render", "master":
		if args[0] == "render" && args[1] == "program" {
			return programCommand(p, override, args[2:], false, handles.getenv)
		}
		result, err = runMixCommand(p, override, args)
	case "takes":
		return handles.takes(p, args[1], args[2:])
	case "sound":
		return importSound(p, override, args)
	case "sounds":
		identity, sounds, listErr := p.Sounds()
		result, err = struct {
			projectResult
			Sounds []project.Sound `json:"sounds"`
		}{projectResult{identity, next}, sounds}, listErr
	case "review":
		return review(p, override, args[1:], handles)
	case "issue":
		return fileIssue(p, args[1], args[2])
	case "issues":
		return showIssues(p, args[1:], handles.now())
	case "verify":
		return verifyIssue(p, args[1:])
	case "import":
		result, err = importFile(p, override, args, next)
		var inputErr *project.AudioInputError
		if errors.As(err, &inputErr) {
			return nil, audioError(args[2], inputErr.Err)
		}
	case "storage":
		return storage(p, args[1:])
	case "cache":
		verify, clear := len(args) == 2 && args[1] == "--verify", len(args) == 2 && args[1] == "--clear"
		result, err = p.ProgramCacheReport(verify, clear)
	case "export":
		if strings.HasPrefix(args[1], project.TakePrefix) {
			identity, take, err := p.ExportTake(args[1], args[2])
			if err != nil {
				return nil, projectCommandError(err)
			}
			return struct {
				projectResult
				Ref    string `json:"ref"`
				Path   string `json:"path"`
				Format string `json:"format"`
				Digest string `json:"digest"`
			}{projectResult{identity, next}, take.Ref, args[2], take.Format, take.Digest}, nil
		}
		export := p.ExportDocument
		if strings.HasPrefix(args[1], project.MixArtifactPrefix) {
			export = p.ExportSceneMix
		} else if strings.HasPrefix(args[1], project.SoundPrefix) {
			export = p.ExportSound
		}
		identity, exportErr := export(args[1], args[2])
		result, err = struct {
			projectResult
			Ref  string `json:"ref"`
			Path string `json:"path"`
		}{projectResult{identity, next}, args[1], args[2]}, exportErr
	case "publish":
		identity, delivery, publishErr := p.PublishProgram(args[1])
		result, err = deliveryResult(identity, delivery, override), publishErr
	case "history":
		if len(args) == 2 {
			if id, ok := strings.CutPrefix(args[1], project.IssuePrefix); ok {
				return showIssueHistory(p, id)
			}
			if strings.HasPrefix(args[1], project.ProposalPrefix) {
				return proposalHistory(p, override, args[1])
			}
			if args[1] == "program" {
				identity, history, err := p.ProgramHistory()
				if err != nil {
					return nil, projectCommandError(err)
				}
				return struct {
					projectResult
					Ref     string                       `json:"ref"`
					History []project.ProgramEditVersion `json:"history"`
				}{projectResult{identity, next}, "program", history}, nil
			}
		}
		if len(args) == 2 && args[1] == "brief" {
			identity, history, historyErr := p.BriefHistory(args[1])
			result, err = struct {
				projectResult
				Ref     string                     `json:"ref"`
				History []project.BriefReplacement `json:"history"`
			}{projectResult{identity, next}, args[1], history}, historyErr
			break
		}
		var target string
		if len(args) == 2 {
			target = args[1]
			if target == "" {
				return nil, usageError()
			}
		}
		history, historyErr := p.DecisionHistory(target)
		result, err = struct {
			project.DecisionHistory
			NextArgs []string `json:"next_args"`
		}{history, next}, historyErr
	case "show":
		if strings.HasPrefix(args[1], project.RecordingQuotePrefix) {
			return showRecordingQuoteCommand(p, override, args[1], handles.now())
		}
		if strings.HasPrefix(args[1], project.DeliveryPrefix) {
			identity, delivery, showErr := p.ShowDelivery(args[1])
			result, err = deliveryResult(identity, delivery, override), showErr
			break
		}
		if args[1] == "program" {
			identity, render, showErr := p.ShowProgram()
			result, err = programRenderResult(identity, render, override, nil), showErr
			break
		}
		if strings.HasPrefix(args[1], reportPagePrefix) {
			return reportPages(handles).show(p, args[1], hosted.EffectiveLimits(handles.getenv("CUE_HOST_LIMITS")))
		}
		if strings.HasPrefix(args[1], project.ProposalPrefix) {
			identity, proposal, showErr := p.ShowProposal(args[1], handles.now())
			result, err = struct {
				project.Identity
				project.Proposal
				NextArgs []string `json:"next_args"`
			}{identity, proposal, scopedArgs(override, "listen", args[1])}, showErr
			break
		}
		result, err = show(p, args, next)
	case "apply":
		return applyProposal(p, override, args[1], args[3], handles.now)
	case "proposals":
		identity, proposals, listErr := p.Proposals(handles.now())
		next := []string{"help", "run"}
		if len(proposals) > 0 {
			next = scopedArgs(override, "show", proposals[0].ID)
		}
		result, err = struct {
			project.Identity
			Proposals []project.ProposalSummary `json:"proposals"`
			NextArgs  []string                  `json:"next_args"`
		}{identity, proposals, next}, listErr
	case "answer":
		answers, reason := parseAnswers(args[1:])
		state, answerErr := p.Answer(answers, reason)
		result, err = struct {
			projectResult
			Answers   map[string]string  `json:"answers"`
			Remaining []project.Question `json:"remaining"`
		}{projectResult{state.Identity, next}, state.Interview.Answers, state.Interview.Remaining(state.FirstSource())}, answerErr
	case "setup":
		if len(args) == 2 {
			state, readErr := p.Production(project.ProductionPreview)
			result, err = struct {
				projectResult
				Text      string             `json:"text"`
				Remaining []project.Question `json:"remaining"`
			}{projectResult{state.Identity, next}, state.Bible(), state.Interview.Remaining(state.FirstSource())}, readErr
		} else {
			identity, setupErr := p.Setup()
			result, err = projectResult{identity, next}, setupErr
		}
	}
	if err != nil {
		return nil, projectCommandError(err)
	}
	return result, nil
}

func projectCommandError(err error) *commandError {
	diagnostic := projectError(err)
	var problem *project.SceneProblem
	if errors.As(err, &problem) {
		diagnostic.Subject = problem.Subject
	}
	return diagnostic
}

type sceneResult struct {
	projectResult
	project.SceneSummary
}

type takeResult struct {
	projectResult
	project.Take
}

func checkRecordings(p *project.Project, override, scene string) (any, *commandError) {
	identity, report, err := p.CheckRecordings(scene)
	if err != nil {
		return nil, projectError(err)
	}
	for _, job := range report.Jobs {
		if pause := job.FinalPause; pause != nil {
			request := listenRequest{
				file: job.Take, projectOverride: p.RootPath(),
				startMS: pause.ListenStartMS, endMS: pause.ListenEndMS, originMS: pause.ListenStartMS,
			}
			pause.ListenArgs = request.args()
		}
	}
	var diagnostic *commandError
	for _, job := range report.Jobs {
		if job.Status != project.RecordingUsable {
			diagnostic = &commandError{
				Code: "RECORDING_CHECK_FAILED", Message: "One or more required recordings are missing or damaged.",
				Hint:    "Run cue next for missing recordings. For a damaged selection, restore its original bytes from an intact copy and rerun cue check.",
				Subject: report.Scene,
			}
			break
		}
	}
	next := scopedArgs(override, "next")
	if diagnostic == nil {
		for _, recording := range report.Review {
			if recording.Uncovered != nil {
				next = reviewPageArgs(override, recording.Ref, recording.ResumePage())
				break
			}
		}
	}
	return struct {
		projectResult
		project.RecordingCheck
		Error *commandError `json:"error,omitempty"`
	}{projectResult{identity, next}, report, diagnostic}, diagnostic
}

func importFile(p *project.Project, override string, args, next []string) (any, error) {
	var base string
	if len(args) == 7 {
		base = args[6]
	}
	switch args[1] {
	case "strategy":
		identity, strategy, err := p.ImportStrategy(args[2], args[4])
		return struct {
			projectResult
			Ref string `json:"ref"`
		}{projectResult{identity, scopedArgs(override, "show", strategy.Ref)}, strategy.Ref}, err
	case "transcript":
		identity, ref, err := p.ImportTranscript(args[2], args[4])
		return struct {
			projectResult
			Ref string `json:"ref"`
		}{projectResult{identity, scopedArgs(override, "show", ref)}, ref}, err
	case "audition":
		identity, take, err := p.ImportAudition(args[2], args[4], args[6])
		return takeResult{projectResult{identity, scopedArgs(override, "listen", take.Ref)}, take}, err
	case "take":
		identity, take, err := p.ImportTake(args[2], args[4], args[6], args[8])
		return takeResult{projectResult{identity, next}, take}, err
	case "receipt":
		ref := project.TakePrefix + strings.TrimPrefix(args[4], project.TakePrefix)
		identity, receipt, err := p.ImportRecordingReceipt(args[2], ref)
		return struct {
			projectResult
			Ref string `json:"ref"`
			project.RecordingReceipt
		}{projectResult{identity, scopedArgs(override, "history", ref)}, ref, receipt}, err
	case "document":
		identity, revision, err := p.ImportBrief(args[2], args[4], base)
		return struct {
			projectResult
			Ref           string `json:"ref"`
			BriefRevision string `json:"brief_revision"`
		}{projectResult{identity, next}, args[4], revision}, err
	case "scene":
		identity, scene, err := p.ImportScene(args[2], args[4], base)
		return sceneResult{projectResult{identity, next}, scene}, err
	case "voice":
		identity, voice, err := p.ImportVoice(args[2], args[4], base)
		return struct {
			projectResult
			project.VoiceSummary
		}{projectResult{identity, next}, voice}, err
	}
	identity, source, err := p.ImportSource(args[2], args[4])
	return struct {
		projectResult
		project.SourceSummary
	}{projectResult{identity, next}, source}, err
}

func parseAnswers(args []string) ([]project.Answer, string) {
	var reason string
	if len(args) > 2 && args[len(args)-2] == "--reason" {
		reason = args[len(args)-1]
		args = args[:len(args)-2]
	}
	answers := make([]project.Answer, 0, len(args)/2)
	for index := 0; index < len(args); index += 2 {
		answers = append(answers, project.Answer{Field: args[index], Value: args[index+1]})
	}
	return answers, reason
}

func show(p *project.Project, args, next []string) (any, error) {
	ref := args[1]
	var at string
	if len(args) == 4 {
		at = args[3]
	}
	switch {
	case strings.HasPrefix(ref, project.SavedCopyPrefix):
		identity, copy, err := p.ShowSavedCopy(ref)
		return struct {
			projectResult
			project.SavedCopy
		}{projectResult{identity, scopedArgs(copy.Path, "next")}, copy}, err
	case strings.HasPrefix(ref, project.SoundPrefix):
		identity, sound, err := p.ShowSound(ref)
		return soundResult{projectResult{identity, scopedArgs(p.RootPath(), "listen", ref)}, sound}, err
	case strings.HasPrefix(ref, project.AlignmentPrefix):
		identity, alignment, err := p.ShowAlignment(ref)
		return struct {
			projectResult
			project.Alignment
		}{projectResult{identity, next}, alignment}, err
	case strings.HasPrefix(ref, project.TakePrefix):
		identity, take, err := p.ShowTake(ref)
		return takeResult{projectResult{identity, next}, take}, err
	case strings.HasPrefix(ref, project.JobPrefix):
		identity, job, err := p.ShowSpendAttempt(ref)
		return providerJobDetail(p.RootPath(), identity, job, next), err
	case strings.HasPrefix(ref, project.EditPrefix):
		identity, edit, err := p.ShowPerformanceEdit(ref)
		return struct {
			projectResult
			Ref     string             `json:"ref"`
			Scene   string             `json:"scene"`
			Digest  string             `json:"digest"`
			Frames  int64              `json:"frames"`
			TimeMap project.EditTiming `json:"time_map"`
		}{projectResult{identity, scopedArgs(p.RootPath(), "listen", ref)}, edit.Ref, edit.Scene, edit.Digest, edit.Frames, edit.EditTiming}, err
	case ref == "brief":
		identity, brief, err := p.ShowBrief(at)
		return struct {
			projectResult
			project.Brief
		}{projectResult{identity, next}, brief}, err
	case strings.HasPrefix(ref, project.ScenePrefix):
		identity, scene, err := p.ShowScene(ref, at)
		return struct {
			projectResult
			project.Scene
			Placements []project.PlacementInfo `json:"placements"`
		}{projectResult{identity, next}, scene, scene.Placements}, err
	case strings.HasPrefix(ref, project.VoicePrefix):
		identity, voice, err := p.ShowVoice(ref)
		return struct {
			projectResult
			project.VoiceDetails
		}{projectResult{identity, next}, voice}, err
	default:
		identity, source, err := p.ShowSource(ref)
		return struct {
			projectResult
			project.Source
		}{projectResult{identity, next}, source}, err
	}
}

type playableDelivery struct {
	project.DeliveryHandoff
	ListenArgs []string `json:"listen_args"`
}

type deliveryHandoff struct {
	Delivery           *playableDelivery        `json:"delivery,omitempty"`
	DeliveryDiagnostic *commandError            `json:"delivery_diagnostic,omitempty"`
	ReusableRecordings []project.Performance    `json:"reusable_recordings,omitempty"`
	Review             []project.ReviewCoverage `json:"review,omitempty"`
}

func productionDelivery(root string, state project.Production) deliveryHandoff {
	result := deliveryHandoff{ReusableRecordings: state.ReusableRecordings, Review: state.DeliveryReview}
	if state.DeliveryDiagnostic != nil {
		result.DeliveryDiagnostic = projectCommandError(state.DeliveryDiagnostic)
		result.DeliveryDiagnostic.Hint = "Restore the exact retained WAV, review an intact saved delivery, or run cue render program to rebuild."
	}
	if state.Delivery != nil {
		page := int64(1)
		if len(state.DeliveryReview) != 0 && state.DeliveryReview[0].Uncovered != nil {
			page = state.DeliveryReview[0].ResumePage()
		}
		result.Delivery = &playableDelivery{*state.Delivery, reviewPageArgs(root, state.Delivery.Ref, page)}
	}
	return result
}

type intakeResult struct {
	ApprovalSummary *approvalSummary `json:"approval_summary,omitempty"`
	project.Identity
	project.EditorialPolicy
	productionStep
	deliveryHandoff
	Approvals       []project.ApprovalStatus  `json:"approvals,omitempty"`
	PolicyOptions   string                    `json:"policy_options"`
	OpenIssues      []openIssue               `json:"open_issues,omitempty"`
	PlannedWork     *productionStep           `json:"planned_work,omitempty"`
	IssueOutcomes   []project.IssueOutcome    `json:"issue_outcomes,omitempty"`
	PendingChoices  []project.ProposalSummary `json:"pending_choices,omitempty"`
	Regeneration    *project.Regeneration     `json:"regeneration,omitempty"`
	Billing         *billingHandoff           `json:"billing,omitempty"`
	Actor           string                    `json:"actor"`
	Reason          string                    `json:"reason"`
	OpenCategories  []string                  `json:"open_categories"`
	Learn           []string                  `json:"learn"`
	PreviewRecovery string                    `json:"preview_recovery,omitempty"`
}

type billingHandoff struct {
	Budget project.SpendBudget  `json:"budget"`
	Jobs   []cliargs.BillingJob `json:"jobs"`
}

type productionStep struct {
	Strategies         []project.StrategySummary `json:"strategies,omitempty"`
	Stage              string                    `json:"stage"`
	Scene              string                    `json:"scene,omitempty"`
	MediaStage         string                    `json:"media_stage,omitempty"`
	Clock              string                    `json:"clock,omitempty"`
	SourceSampleRate   int64                     `json:"source_sample_rate,omitempty"`
	SampleRate         int64                     `json:"sample_rate,omitempty"`
	Question           string                    `json:"question,omitempty"`
	Task               string                    `json:"task"`
	NextArgs           []string                  `json:"next_args"`
	Uncovered          *project.ReviewSpan       `json:"uncovered,omitempty"`
	VerificationWindow *verificationWindow       `json:"verification_window,omitempty"`
}

func nextIntake(override string, state project.Production) intakeResult {
	result := intakeResult{
		Identity:        state.Identity,
		EditorialPolicy: state.Interview.Policy(),
		PolicyOptions:   "Delegated is the default. To switch among delegated, consultative, and autonomous, use cue answer editorial_policy <mode> --reason <rationale> with the producer's mode and rationale.",
	}
	source := state.FirstSource()
	switch {
	case source == "":
		result.Stage = "source"
		result.Task = "The director chooses the story to adapt and imports it to begin intake. Replace <path> with the story file path and <id> with a source ID."
		result.NextArgs = scopedArgs(override, "import", "source", "<path>", "--id", "<id>")
	case state.HasBrief:
		result.Stage = "adaptation"
		for _, scene := range state.Scenes {
			if scene.Draft {
				result.Scene = scene.Ref
				result.Stage, result.Task, result.NextArgs = nextDraft(override, scene, len(state.Voices) > 0)
				return result
			}
		}
		if len(state.Scenes) == 0 {
			result.Task = "The director chooses a new scene to adapt from " + source + ". Replace <id> with an unused scene ID to add the draft."
			result.NextArgs = scopedArgs(override, "add-scene", "<id>", source)
		} else {
			for _, scene := range state.Scenes {
				id := strings.TrimPrefix(scene.Ref, project.ScenePrefix)
				if scene.Readiness == project.SceneNeedsRecordingJobs {
					result.Scene = scene.Ref
					result.Stage = scene.Readiness
					result.Task = "The director needs to give the sound cue a distinct job ID in " + scene.Ref + ". " + strings.Join(scene.Blockers, " ") + " Replace <path> with a fresh JSON file path and export the scene for editing."
					result.NextArgs = scopedArgs(override, "export", scene.Ref, "<path>")
					return result
				}
				if scene.MissingJob != "" {
					result.Scene = scene.Ref
					result.Stage = scene.Readiness
					if scene.QueuedJob != "" {
						result.Task = "The director checks the queued fal recording for " + scene.Ref + " job " + scene.MissingJob + ". Poll the retained job to see whether its audio is available."
						result.NextArgs = scopedArgs(override, "poll", scene.QueuedJob)
						return result
					}
					if scene.RecoveryJob != "" {
						result.Task = "The director checks the interrupted order for " + scene.Ref + " job " + scene.MissingJob + ". Run recovery against the retained local evidence and keep the hold pending provider reconciliation."
						result.NextArgs = scopedArgs(override, "recover", scene.RecoveryJob)
						return result
					}
					result.Task = "The director needs a recording for " + scene.Ref + " job " + scene.MissingJob + ". Replace <path> with a WAV or MP3 file path and <id> with an unused take ID."
					result.NextArgs = scopedArgs(override, "import", "take", "<path>", "--scene", id, "--job", scene.MissingJob, "--id", "<id>")
					return result
				}
			}
			nextRecordingReview(override, state.Scenes, &result)
		}
	default:
		result.Stage = "brief"
		remaining := state.Interview.Remaining(source)
		if len(remaining) == 0 {
			result.Task = "The director can review the producer's answers with cue setup --preview, then run setup to freeze the production bible and prepare the opening draft."
			result.NextArgs = scopedArgs(override, "setup")
			break
		}
		question := remaining[0]
		result.Question = question.Question
		result.Task = "Discuss the adaptation intent in the producer conversation and replace <answer> with the producer's answer."
		if question.Field == "strategy" {
			result.Strategies = state.Strategies
			result.Task = "Ask the producer to choose a versioned strategy. Integrated strategies record the full scene as one performance, so changing one element may require a new recording. Layered strategies keep dialogue, effects, and ambience separate for independent edits and require assembling the mix. Replace <answer> with the producer's chosen strategy ID."
		}
		result.NextArgs = scopedArgs(override, "answer", question.Field, "<answer>")
	}
	return result
}

func nextRecordingReview(override string, scenes []project.SceneStatus, result *intakeResult) {
	var started bool
	var firstGap project.ReviewCoverage
	var firstScene string
	for _, scene := range scenes {
		for _, recording := range scene.Review {
			if recording.Unavailable {
				result.productionStep = unavailableAudioStep(override, scene.Ref, recording.Ref)
				result.setReviewClock(recording)
				return
			}
			started = started || recording.HasReports
			if firstGap.Uncovered == nil && recording.Uncovered != nil {
				firstGap, firstScene = recording, scene.Ref
			}
		}
	}
	if !started {
		scene := scenes[0]
		result.Scene = scene.Ref
		result.Stage = scene.Readiness
		result.Task = "The director checks the selected recordings for " + scene.Ref + " before listening."
		selector := strings.TrimPrefix(scene.Ref, project.ScenePrefix)
		if selector == "program" {
			selector = scene.Ref
		}
		result.NextArgs = scopedArgs(override, "check", selector)
		return
	}
	result.Stage = "review"
	if firstGap.Uncovered == nil {
		result.Task = "The selected recordings have complete reported coverage. The director reviews their listening evidence and the producer's approval remains a separate decision."
		result.NextArgs = scopedArgs(override, "status")
		return
	}
	result.Task = "The listener resumes review of " + firstGap.Ref + " in " + firstScene + " at the first uncovered interval."
	result.Scene = firstScene
	result.setReviewClock(firstGap)
	result.Uncovered = firstGap.Uncovered
	result.NextArgs = reviewPageArgs(override, firstGap.Ref, firstGap.ResumePage())
}

func (step *productionStep) setReviewClock(coverage project.ReviewCoverage) {
	step.MediaStage, step.Clock = coverage.Stage, coverage.Clock
	step.SourceSampleRate, step.SampleRate = coverage.SourceSampleRate, coverage.SampleRate
}

func nextDraft(override string, scene project.SceneStatus, hasVoices bool) (stage, task string, args []string) {
	switch scene.Readiness {
	case project.SceneNeedsCasting:
		if !hasVoices {
			return "casting", "The director chooses the first voice for " + scene.Ref + ". Replace <path> with the JSON voice card file containing its name and direction, and <id> with an unused voice ID. Assign that ID to the dialogue cue in the scene document after import.",
				scopedArgs(override, "import", "voice", "<path>", "--id", "<id>")
		}
		return "casting", "The director chooses a voice card for each uncast cue in " + scene.Ref + ". Find imported voices in project status. Replace <path> with a fresh JSON file path, set the voice IDs in the exported scene, and use cue import scene with the revision returned by export as --base.",
			scopedArgs(override, "export", scene.Ref, "<path>")
	case project.SceneNeedsFinalization:
		return "adaptation", "The director reviews the draft of " + scene.Ref + " and marks it ready. Replace <path> with a fresh JSON file path, set draft to false in the exported scene, and use cue import scene with the revision returned by export as --base.",
			scopedArgs(override, "export", scene.Ref, "<path>")
	default:
		return "adaptation", "The director uses the brief and available source text in scene context to adapt " + scene.Ref + ". " + strings.Join(scene.Blockers, " ") + " See cue help import scene for the scene document format.",
			scopedArgs(override, "context", strings.TrimPrefix(scene.Ref, project.ScenePrefix))
	}
}

func scopedArgs(override string, args ...string) []string {
	if override == "" {
		return args
	}
	return append([]string{"--project", override}, args...)
}

func projectError(err error) *commandError {
	var wire *project.WireReferenceError
	var programPlacement *project.ProgramPlacementError
	message := err.Error()
	switch {
	case errors.Is(err, project.ErrCatalogTooNew):
		return &commandError{Code: "CATALOG_TOO_NEW", Message: message, Hint: "Update Cue to a version that supports this catalog."}
	case project.IsCatalogBusy(err):
		return &commandError{Code: "CATALOG_BUSY", Message: "Another operation is holding the project catalog.", Hint: "Retry the command once the catalog is available."}
	case errors.Is(err, project.ErrSaveName):
		return &commandError{Code: "INVALID_SAVE_NAME", Message: message, Hint: "Pass a bare name to cue run --save NAME FILE."}
	case errors.Is(err, project.ErrSaveExists):
		return &commandError{Code: "SAVE_NAME_EXISTS", Message: message, Hint: "Use cue show revision:NAME to open the existing copy, or choose another name."}
	case errors.Is(err, project.ErrSaveMissing):
		return &commandError{Code: "SAVED_COPY_NOT_FOUND", Message: message, Hint: "Use a name saved from this project with cue run --save."}
	case errors.Is(err, project.ErrSaveEvidence):
		return &commandError{Code: "SAVE_EVIDENCE_INVALID", Message: message, Hint: "Restore the referenced evidence to its original bytes and retry the save."}
	case errors.Is(err, project.ErrStorageNotListed):
		return &commandError{Code: "STORAGE_OBJECT_NOT_LISTED", Message: message, Hint: "Pass an exact object path from cue storage."}
	case errors.Is(err, project.ErrStorageUnavailable):
		return &commandError{Code: "STORAGE_RECOVERY_UNAVAILABLE", Message: message, Hint: "Open an attached family project with access to the recovery store."}
	case errors.Is(err, project.ErrStorageObject):
		return &commandError{Code: "STORAGE_OBJECT_INVALID", Message: message, Hint: "Run cue storage --verify and restore the recovery object from verified bytes before retrying."}
	case errors.Is(err, project.ErrProgramCache):
		return &commandError{Code: "CACHE_ACCESS_FAILED", Message: message, Hint: "Check the selected project's cache permissions and inspect linked or unexpected paths before retrying."}
	case errors.Is(err, project.ErrStaleRunBase):
		return &commandError{Code: "STALE_RUN_BASE", Message: message, Hint: "Run a fresh preview against the current revision before saving alternatives or applying."}
	case errors.Is(err, project.ErrProposalMissing):
		return &commandError{Code: "PROPOSAL_NOT_FOUND", Message: message, Hint: "Choose an ID from cue proposals in the originating project."}
	case errors.Is(err, project.ErrSceneChoice):
		var problem *project.SceneProblem
		if errors.As(err, &problem) {
			return &commandError{Code: "RUN_AUTHORITY_REQUIRED", Subject: problem.Subject, Message: message, Hint: "Ask the producer and use the current token from cue status to report the choice with cue decide " + problem.Subject + " TOKEN revise --actor producer --reason TEXT."}
		}
		return &commandError{Code: "RUN_AUTHORITY_REQUIRED", Message: message, Hint: "Ask the producer for a revision decision using cue decide."}
	case errors.Is(err, project.ErrRunAuthority):
		return &commandError{Code: "RUN_AUTHORITY_REQUIRED", Message: message, Hint: "Preview the edit and ask the producer to choose it under the current policy."}
	case errors.Is(err, project.ErrRepairLink):
		return &commandError{Code: "INVALID_REPAIR_LINK", Message: message, Hint: "Inspect the affected issues and link each current issue version in the script."}
	case errors.Is(err, project.ErrRepairDecision), errors.Is(err, project.ErrIssueAuthority), errors.Is(err, project.ErrIssueVersion),
		errors.Is(err, project.ErrIssueID), errors.Is(err, project.ErrIssueMissing), errors.Is(err, project.ErrInvalidIssue),
		errors.Is(err, project.ErrIssueConflict), errors.Is(err, project.ErrIssueRange), errors.Is(err, project.ErrIssueResolved),
		errors.Is(err, project.ErrIssueClosed), errors.Is(err, project.ErrIssueSupersession), errors.Is(err, project.ErrIssueRemedy),
		errors.Is(err, project.ErrVerificationRemedy), errors.Is(err, project.ErrVerificationEvidence),
		errors.Is(err, project.ErrVerificationOutcome), errors.Is(err, project.ErrVerificationResult):
		return issueError(err)
	case errors.Is(err, project.ErrRepairScope):
		return &commandError{Code: "AMBIGUOUS_REPAIR_SCOPE", Message: message, Hint: "Ask the listener which occurrence they heard before applying the repair."}
	case errors.Is(err, project.ErrProposalPlacements):
		return &commandError{Code: "RUN_MODE_CONFLICT", Message: message, Hint: "Apply the scene mix settings before saving the comparison."}
	case errors.Is(err, project.ErrInvalidMark):
		return &commandError{Code: "INVALID_MARK", Message: message, Hint: "Use cue help mark for line spans and named points."}
	case errors.Is(err, project.ErrPlacementMixLimit):
		return &commandError{Code: "LIMIT_EXCEEDED", Message: message, Hint: "Shorten the mix or reduce the number of simultaneous sounds."}
	case errors.Is(err, project.ErrUnresolvedPlacementAnchor):
		return &commandError{Code: "UNRESOLVED_PLACEMENT_ANCHOR", Message: message, Hint: "Run cue impact to find affected placements. Restore the retained material or remove and recreate each affected placement against a confirmed mark."}
	case errors.Is(err, project.ErrInvalidEnvelope):
		return &commandError{Code: "INVALID_GAIN_ENVELOPE", Message: message, Hint: "Use Scene.set_envelopes with the dry master digest, nonoverlapping in-bounds intervals, and valid targets and fades."}
	case errors.Is(err, project.ErrStaleDryTiming):
		return &commandError{Code: "STALE_DRY_TIMING", Message: message, Hint: "Audition the current dry master, recheck the affected timing, then bind the intervals or recreate the replacement."}
	case errors.As(err, &programPlacement):
		return &commandError{Code: "INVALID_PLACEMENT", Message: message, Hint: "Use a unique placement ID, a library sound ID, and valid program timing and treatment settings. See cue api Program.set_edit."}
	case errors.Is(err, project.ErrInvalidPlacement):
		return &commandError{Code: "INVALID_PLACEMENT", Message: message, Hint: "Use a unique placement ID, whole dry library audio and valid timeline and treatment settings. See cue api Scene.place."}
	case errors.Is(err, project.ErrPlacementMixMissing):
		return &commandError{Code: "MIX_NOT_FOUND", Message: message, Hint: "Use the mix reference in cue status SCENE."}
	case errors.Is(err, project.ErrInvalidPerformanceEdit):
		return &commandError{Code: "INVALID_PERFORMANCE_EDIT", Message: message, Hint: "Stage audio built from the scene's selected performance and any required silence."}
	case errors.Is(err, project.ErrEditMissing):
		return &commandError{Code: "EDIT_NOT_FOUND", Message: message, Hint: "Use an edit reference from cue takes SCENE in this project."}
	case errors.Is(err, project.ErrRunKeyConflict):
		return &commandError{Code: "RUN_KEY_CONFLICT", Message: message, Hint: "Retry with the original script and arguments, or choose a fresh key for the changed request."}
	case errors.Is(err, project.ErrSoundID):
		return &commandError{Code: "INVALID_SOUND_ID", Message: message, Hint: "Start the bare ID with an ASCII letter or digit and use letters, digits, underscores, or hyphens."}
	case errors.Is(err, project.ErrSoundMissing):
		return &commandError{Code: "SOUND_NOT_FOUND", Message: message, Hint: "List the saved references with cue sounds. Pass a bare ID to project.sound."}
	case errors.Is(err, project.ErrSoundConflict):
		return &commandError{Code: "SOUND_ID_CONFLICT", Message: message, Hint: "Choose an unused sound ID. Run cue sounds to see the existing IDs."}
	case errors.Is(err, project.ErrSoundRange):
		return &commandError{Code: "INVALID_SOUND_RANGE", Message: message, Hint: "Choose a nonempty interval in whole milliseconds within the recording's duration."}
	case errors.Is(err, media.ErrWAVTooLarge):
		return &commandError{Code: "SOUND_WAV_TOO_LARGE", Message: message, Hint: "Save a shorter sound excerpt."}
	case errors.Is(err, project.ErrSourceID):
		return &commandError{Code: "INVALID_SOURCE_ID", Message: message, Hint: "Use an ID starting with an ASCII letter or digit, followed by letters, digits, underscores or hyphens. Use source:ID with cue show."}
	case errors.Is(err, project.ErrSourceConflict):
		return &commandError{Code: "SOURCE_ID_CONFLICT", Message: message, Hint: "Choose another ID for the changed file or retry this ID with the original bytes."}
	case errors.Is(err, project.ErrSourceMissing):
		return &commandError{Code: "SOURCE_NOT_FOUND", Message: message, Hint: "Run cue status to find an imported source reference."}
	case errors.Is(err, project.ErrSourceFileAbsent):
		return &commandError{Code: "SOURCE_FILE_NOT_FOUND", Message: message, Hint: "Check the file path from your working directory or supply an absolute path."}
	case errors.Is(err, project.ErrSourceFile):
		return &commandError{Code: "SOURCE_READ_FAILED", Message: message, Hint: "Choose a readable, regular source file and retry the import."}
	case errors.Is(err, project.ErrSourceEncoding):
		return &commandError{Code: "INVALID_SOURCE_UTF8", Message: message, Hint: "Resave the source file in UTF-8 and retry the import."}
	case errors.Is(err, project.ErrSourceEmpty):
		return &commandError{Code: "EMPTY_SOURCE", Message: message, Hint: "Supply a file with nonempty story text."}
	case errors.Is(err, project.ErrInvalidAnswers):
		return &commandError{Code: "INVALID_ANSWERS", Message: message, Hint: "Run cue setup --preview for unanswered questions. Supply each field once with a nonblank answer and use --reason for a policy change."}
	case errors.Is(err, project.ErrSetupIncomplete):
		return &commandError{Code: "SETUP_INCOMPLETE", Message: message, Hint: "Run cue next for the next intake step or cue setup --preview to review the remaining questions."}
	case errors.Is(err, project.ErrBriefMissing):
		return &commandError{Code: "BRIEF_NOT_FOUND", Message: message, Hint: "Run cue setup --preview to review the interview, then run cue setup once intake is complete."}
	case errors.Is(err, project.ErrScriptForecastRange):
		return &commandError{Code: "SCRIPT_FORECAST_RANGE", Message: message, Hint: "Shorten the priced durations and rerun cue estimate --script."}
	case errors.Is(err, project.ErrBriefRevision):
		return &commandError{Code: "BRIEF_REVISION_NOT_FOUND", Message: message, Hint: "Run cue history brief for the revisions available to cue show brief --at REV."}
	case errors.Is(err, project.ErrDocumentRef):
		return &commandError{Code: "INVALID_DOCUMENT_REF", Message: message, Hint: "Use brief for document import or history. For export, use brief, voice:ID, or scene:ID."}
	case errors.Is(err, project.ErrBriefFile):
		return &commandError{Code: "BRIEF_READ_FAILED", Message: message, Hint: "Supply a readable Markdown file using a caller-relative or absolute path."}
	case errors.Is(err, project.ErrInvalidBrief):
		return &commandError{Code: "INVALID_BRIEF", Message: message, Hint: "Save the brief as nonblank UTF-8 Markdown without NUL bytes."}
	case errors.Is(err, project.ErrBriefBase):
		return &commandError{Code: "BRIEF_BASE_REQUIRED", Message: message, Hint: "Pass the project revision from cue export brief PATH with --base REV."}
	case errors.Is(err, project.ErrStaleBrief):
		return &commandError{Code: "STALE_BRIEF_BASE", Message: message, Hint: "Review cue show brief and reconcile your edits before retrying with the current project revision."}
	case errors.Is(err, project.ErrExportExists):
		return &commandError{Code: "EXPORT_EXISTS", Message: message, Hint: "Choose a fresh destination file path."}
	case errors.Is(err, project.ErrExportPath):
		return &commandError{Code: "INVALID_EXPORT_PATH", Message: message, Hint: "Choose a fresh file in an existing writable directory outside project metadata and use its direct path."}
	case errors.Is(err, project.ErrSceneMissing):
		return &commandError{Code: "SCENE_NOT_FOUND", Message: message, Hint: "Run cue status to find scene references or cue setup to create the opening draft."}
	case errors.Is(err, project.ErrSceneRevision):
		return &commandError{Code: "SCENE_REVISION_NOT_FOUND", Message: message, Hint: "Use scene_revision from cue history script:ID or cue history scene:ID."}
	case errors.Is(err, project.ErrDecisionTarget):
		return &commandError{Code: "INVALID_DECISION_TARGET", Message: message, Hint: "Run cue status for script, voice, take, and scene targets."}
	case errors.Is(err, project.ErrImpactCue):
		return &commandError{Code: "INVALID_IMPACT_CUE", Message: message, Hint: "Use cue show scene:ID to find dialogue cue IDs."}
	case errors.Is(err, project.ErrImpactText):
		return &commandError{Code: "INVALID_IMPACT_TEXT", Message: message, Hint: "Pass the proposed text as one UTF-8 argument. Ready scenes and voice directions require nonblank text."}
	case errors.Is(err, project.ErrInvalidStrategy):
		return &commandError{Code: "INVALID_STRATEGY", Message: message, Hint: "Run cue strategies to find valid IDs or cue help import strategy to check a custom definition."}
	case errors.Is(err, project.ErrStrategyConflict):
		return &commandError{Code: "STRATEGY_VERSION_CONFLICT", Message: message, Hint: "Import the changed definition under a new versioned ID."}
	case errors.Is(err, project.ErrSceneID):
		return &commandError{Code: "INVALID_SCENE_ID", Message: message, Hint: "Use an ID starting with an ASCII letter or digit, followed by letters, digits, underscores or hyphens. Use scene:ID with show, retire, or restore."}
	case errors.Is(err, project.ErrSceneConflict):
		return &commandError{Code: "SCENE_ID_CONFLICT", Message: message, Hint: "Run cue status to find active and retired IDs, then choose an unused ID."}
	case errors.Is(err, project.ErrSceneFile):
		return &commandError{Code: "SCENE_READ_FAILED", Message: message, Hint: "Supply a readable scene file using a caller-relative or absolute path."}
	case errors.Is(err, project.ErrInvalidScene):
		return &commandError{Code: "INVALID_SCENE", Message: message, Hint: "Correct the scene JSON and retry. Run cue help import scene for usage."}
	case errors.Is(err, project.ErrSceneBase):
		return &commandError{Code: "SCENE_BASE_REQUIRED", Message: message, Hint: "Run cue status for the current project revision and pass it with --base REV."}
	case errors.Is(err, project.ErrStaleScene):
		return &commandError{Code: "STALE_SCENE_BASE", Message: message, Hint: "Review the scene and current project revision before retrying with --base REV."}
	case errors.Is(err, project.ErrSceneRetired):
		return &commandError{Code: "SCENE_RETIRED", Message: message, Hint: "Use cue restore with the current revision and a reason to return the scene to active work."}
	case errors.Is(err, project.ErrSceneActive):
		return &commandError{Code: "SCENE_ALREADY_ACTIVE", Message: message, Hint: "Run cue status to choose a retired scene to restore."}
	case errors.Is(err, project.ErrSceneReason):
		return &commandError{Code: "SCENE_REASON_REQUIRED", Message: message, Hint: "Use --reason TEXT to record the director's reason for the change."}
	case errors.Is(err, project.ErrTakeID):
		return &commandError{Code: "INVALID_TAKE_ID", Message: message, Hint: "Use letters, digits, underscores, and hyphens in each colon-separated ID component. Start each component with a letter or digit."}
	case errors.Is(err, project.ErrTakeConflict):
		return &commandError{Code: "TAKE_ID_CONFLICT", Message: message, Hint: "Choose an unused take ID for a different recording, scene, or job."}
	case errors.Is(err, project.ErrTakeMissing):
		return &commandError{Code: "TAKE_NOT_FOUND", Message: message, Hint: "Use the take reference returned by cue import take or cue check in this project."}
	case errors.Is(err, project.ErrAuditionLine):
		return &commandError{Code: "INVALID_AUDITION_LINE", Message: message, Hint: "Choose a dialogue line that reads as 1–25 words. For cue test-line, use --term to select a shorter phrase."}
	case errors.Is(err, project.ErrTestTermMissing):
		return &commandError{Code: "TEST_TERM_NOT_FOUND", Message: message, Hint: "Use cue terms --find TERM to locate an exact, case-sensitive phrase."}
	case errors.Is(err, project.ErrTestTermAmbiguous):
		return &commandError{Code: "AMBIGUOUS_TEST_TERM", Message: message, Hint: "Add neighboring words to --term to identify a unique phrase in this cue."}
	case errors.Is(err, project.ErrAuditionJob):
		return &commandError{Code: "INVALID_AUDITION_JOB", Message: message, Hint: "Use a casting quote and its exact receipt with cue import audition, then use the returned job or take reference."}
	case errors.Is(err, project.ErrReferenceDuration):
		return &commandError{Code: "INVALID_REFERENCE_DURATION", Message: message, Hint: "Choose an intact audition whose actual duration is 2–30 seconds."}
	case errors.Is(err, project.ErrGenerationPermission):
		return &commandError{Code: "GENERATION_PERMISSION_REQUIRED", Message: message, Hint: "With the producer's permission, pass --permit-generation on cast-reference or --permit-generation VOICE=take:ID on run --apply."}
	case errors.Is(err, project.ErrReferencePurpose):
		return &commandError{Code: "INVALID_REFERENCE_PURPOSE", Message: message, Hint: "Use listening for local comparisons or generation with independent permission."}
	case errors.Is(err, project.ErrRecordingReceipt):
		return &commandError{Code: "INVALID_RECORDING_RECEIPT", Message: message, Hint: "Use the full job from cue compile and the original audio digest from cue show take:ID."}
	case errors.Is(err, project.ErrRecordingQuoteMissing):
		return &commandError{Code: "QUOTE_NOT_FOUND", Message: message, Hint: "Use a quote issued in this project or run cue estimate SCENE, cue cast, or cue test-line."}
	case errors.Is(err, project.ErrSpendAmount):
		return &commandError{Code: "INVALID_SPEND_AMOUNT", Message: message, Hint: "Use a whole number from 0 through 9223372036854775807."}
	case errors.Is(err, project.ErrExternalOrder):
		return &commandError{Code: "INVALID_EXTERNAL_ORDER", Message: message, Hint: externalChargeUsage}
	case errors.Is(err, project.ErrExternalConflict):
		return &commandError{Code: "CHARGE_CONFLICT", Message: message, Hint: "Inspect external_charges in cue jobs and verify the provider invoice."}
	case errors.Is(err, project.ErrChargeBelongsToJob):
		problem, _ := errors.AsType[*project.SceneProblem](err)
		return &commandError{Code: "CHARGE_BELONGS_TO_JOB", Message: message, Hint: "Inspect cue show " + problem.Subject + " and follow its sync-cost or charge guidance."}
	case errors.Is(err, project.ErrChargeReason):
		return &commandError{Code: "CHARGE_REASON_REQUIRED", Message: message, Hint: "Pass --reason TEXT describing how you verified the actual provider charge."}
	case errors.Is(err, project.ErrChargeConflict):
		return &commandError{Code: "CHARGE_CONFLICT", Message: message, Hint: "Inspect the confirmed amount with cue show JOB. For a manual retry, use the original amount and reason."}
	case errors.Is(err, project.ErrChargeRange):
		return &commandError{Code: "CHARGE_TOTAL_OUT_OF_RANGE", Message: message, Hint: "Compare the verified amount and the confirmed total in cue budget."}
	case errors.Is(err, project.ErrChargeLookup):
		return &commandError{Code: "OPENROUTER_BILLING_ID_CHANGED", Message: message, Hint: "Inspect the current job with cue show JOB and retry cue sync-cost JOB."}
	case errors.Is(err, project.ErrChargeUseLookup):
		return &commandError{Code: "BILLING_LOOKUP_REQUIRED", Message: message, Hint: "Run cue sync-cost JOB to verify the amount on OpenRouter."}
	case errors.Is(err, project.ErrGrantReason):
		return &commandError{Code: "GRANT_REASON_REQUIRED", Message: message, Hint: "Pass --reason TEXT with the producer's reason for authorizing this recording."}
	case errors.Is(err, project.ErrGrantMissing):
		return &commandError{Code: "GRANT_NOT_FOUND", Message: message, Hint: "Use cue grant to record authorization in this project for the exact quote."}
	case errors.Is(err, project.ErrGrantScope):
		return &commandError{Code: "GRANT_SCOPE_MISMATCH", Message: message, Hint: "Obtain a fresh grant for the quote and its exact permitted attachments."}
	case errors.Is(err, project.ErrIssueAuthority):
		return &commandError{Code: "ISSUE_PRODUCER_REQUIRED", Message: message, Hint: "Use cue issues ID to read the current version, then report the producer's choice with cue decide issue:ID regenerate --revision VERSION --reason TEXT --actor producer."}
	case errors.Is(err, project.ErrRegenerationOrder):
		return &commandError{Code: "REGENERATION_ORDER_BLOCKED", Message: message, Hint: "Use cue issues to review the current retake decision and its next action."}
	case errors.Is(err, project.ErrGrantPolicy):
		return &commandError{Code: "GRANT_POLICY_CHANGED", Message: message, Hint: "Record renewed producer authorization with cue grant under the current policy."}
	case errors.Is(err, project.ErrGrantExpired):
		return &commandError{Code: "GRANT_EXPIRED", Message: message, Hint: "Pass a future UTC deadline with --expires."}
	case errors.Is(err, project.ErrQuoteExpired):
		return &commandError{Code: "QUOTE_EXPIRED", Message: message, Hint: "Use cue show QUOTE for the command to refresh the expired quote."}
	case errors.Is(err, project.ErrQuoteStale):
		return &commandError{Code: "QUOTE_STALE", Message: message, Hint: "Use cue show QUOTE for guidance on refreshing the request and its generation permissions."}
	case errors.Is(err, project.ErrQuotePermission):
		return &commandError{Code: "QUOTE_PERMISSION_CHANGED", Message: message, Hint: "Recast the affected voice or use cue reference with fresh generation permission, then obtain a new quote and grant."}
	case errors.Is(err, project.ErrSubmissionRoute):
		return &commandError{Code: "UNSUPPORTED_SUBMISSION_PROVIDER", Message: message, Hint: "Use a quote routed through OpenRouter or fal for submission."}
	case errors.Is(err, project.ErrFalJobNotPollable):
		return &commandError{Code: "FAL_JOB_NOT_POLLABLE", Message: message, Hint: "Use a queued or ready fal job from cue jobs."}
	case errors.Is(err, project.ErrSubmissionReuse):
		return &commandError{Code: "RECORDING_ALREADY_AVAILABLE", Message: message, Hint: "Use cue listen with the matching take."}
	case errors.Is(err, project.ErrSubmissionRecovery):
		return &commandError{Code: "RECORDING_RECOVERY_REQUIRED", Message: message, Hint: "Restore the original receipt and MP3 from an intact copy, then retry cue recover JOB. If the delivery is unavailable, inspect cue jobs and reconcile the retained hold with the provider."}
	case errors.Is(err, project.ErrSubmissionAudio):
		return &commandError{Code: "OPENROUTER_INVALID_AUDIO", Message: message, Hint: "Inspect the job with cue show and reconcile its budget hold before ordering again."}
	case errors.Is(err, project.ErrGrantReservation):
		return &commandError{Code: "INSUFFICIENT_RESERVATION", Message: message, Hint: "Check cue show QUOTE and supply a sufficient --reserve amount."}
	case errors.Is(err, project.ErrUnknownRate):
		return &commandError{Code: "UNKNOWN_RATE_ACK_REQUIRED", Message: message, Hint: "With the producer's authorization, pass --ack-unknown-rate and a positive --reserve amount."}
	case errors.Is(err, project.ErrBudgetUnavailable):
		return &commandError{Code: "INSUFFICIENT_BUDGET", Message: message, Hint: "Review cue budget and use cue budget --set MICROS with the producer's approved limit."}
	case errors.Is(err, project.ErrUnreservedSpend):
		return &commandError{Code: "UNRESERVED_PROVIDER_COST", Message: message, Hint: "Use cue budget and cue jobs to inspect the ledger and reconcile unsettled costs before placing a new order."}
	case errors.Is(err, project.ErrJobMissing):
		return &commandError{Code: "JOB_NOT_FOUND", Message: message, Hint: "Use a job reference listed by cue jobs in this project."}
	case errors.Is(err, project.ErrArchivedJob):
		return &commandError{Code: "ARCHIVED_JOB", Message: message, Hint: "Open the project that ordered this audition to manage its live job."}
	case errors.Is(err, project.ErrWireQuoteType):
		return &commandError{Code: "INVALID_WIRE_QUOTE", Message: message, Hint: "Use a quote from cue cast or cue test-line, or compile the scene by its scene ID."}
	case errors.As(err, &wire):
		return &commandError{Code: "INVALID_WIRE_REFERENCES", Message: message, Hint: wire.Hint, Subject: wire.Subject}
	case errors.Is(err, project.ErrRecordingJob):
		return &commandError{Code: "INVALID_RECORDING_JOB", Message: message, Hint: "Use performance for the performance or dialogue recording. In a layered scene, use a distinct sound cue ID for each isolated recording."}
	case errors.Is(err, project.ErrSceneDraft):
		return &commandError{Code: "SCENE_DRAFT", Message: message, Hint: "Use cue status SCENE to see what the draft needs, then mark the scene ready."}
	case errors.Is(err, project.ErrSeedDirection):
		return &commandError{Code: "INVALID_SEED_DIRECTION", Message: message, Hint: "Use cue show scene:ID to inspect the cue, then correct its timing or delivery in the scene document."}
	case errors.Is(err, project.ErrDramaDirection):
		return &commandError{Code: "INVALID_DRAMA_DIRECTION", Message: message, Hint: "Check the cue's timing, delivery, glossary readings, and strategy template. Keep the canonical words and punctuation outside the acting tags."}
	case errors.Is(err, project.ErrFishIDRequired):
		return &commandError{Code: "FISH_ID_REQUIRED", Message: message, Hint: "Export the speaking voice card, set fish_id, and import it with the current base revision."}
	case errors.Is(err, project.ErrCompileStrategy):
		return &commandError{Code: "COMPILE_STRATEGY_UNSUPPORTED", Message: message, Hint: "Run cue strategies to find an integrated Seed or layered Drama strategy."}
	case errors.Is(err, project.ErrGenerationReferenceRequired):
		return &commandError{Code: "GENERATION_REFERENCE_REQUIRED", Message: message, Hint: "With the producer's permission, use cue reference FILE --voice ID --purpose generation --permit-generation."}
	case errors.Is(err, project.ErrInvalidGenerationReference):
		return &commandError{Code: "INVALID_GENERATION_REFERENCE", Message: message, Hint: "Restore the exact permitted WAV or attach a new nonsilent clip with explicit generation permission."}
	case errors.Is(err, media.ErrSilentAudio):
		return &commandError{Code: "SILENT_AUDIO", Message: media.ErrSilentAudio.Error(), Hint: "Choose a WAV or MP3 containing a signal. Use cue probe to check its peak."}
	case errors.Is(err, project.ErrTakeStore):
		return &commandError{Code: "RECORDING_STORE_FAILED", Message: message, Hint: "Check project storage permissions and restore any damaged original from an intact copy before retrying."}
	case errors.Is(err, project.ErrTranscriptFile):
		return &commandError{Code: "TRANSCRIPT_READ_FAILED", Message: message, Hint: "Supply a readable transcript JSON file using a caller-relative or absolute path."}
	case errors.Is(err, project.ErrInvalidTranscript):
		return &commandError{Code: "INVALID_TRANSCRIPT", Message: message, Hint: "Run cue help import transcript for the JSON fields and types."}
	case errors.Is(err, project.ErrTranscriptDigest):
		return &commandError{Code: "TRANSCRIPT_DIGEST_MISMATCH", Message: message, Hint: "Check cue show take:ID and import a transcript made from that exact audio."}
	case errors.Is(err, project.ErrTranscriptRange):
		return &commandError{Code: "INVALID_TRANSCRIPT_RANGE", Message: message, Hint: "Supply ordered, nonoverlapping ranges in whole milliseconds within the duration from cue show take:ID."}
	case errors.Is(err, project.ErrAlignmentMissing):
		return &commandError{Code: "ALIGNMENT_NOT_FOUND", Message: message, Hint: "Use the alignment reference from cue import transcript in this project."}
	case errors.Is(err, project.ErrReviewSource):
		var problem *project.SceneProblem
		if errors.As(err, &problem) && (strings.HasPrefix(problem.Subject, project.EditPrefix) || strings.HasPrefix(problem.Subject, project.SoundPrefix)) {
			return staleTakeSource(problem.Subject)
		}
		if problem != nil && strings.HasPrefix(problem.Subject, project.ProposalPrefix) {
			return &commandError{Code: "STALE_AUDIO_SOURCE", Message: message, Hint: "Restore the retained proposal WAV and its original recording from intact copies."}
		}
		return &commandError{Code: "STALE_AUDIO_SOURCE", Message: message, Hint: "Restore the original audio bytes for the take and run cue check on its scene."}
	case errors.Is(err, project.ErrProposalAltered):
		return &commandError{Code: "PROPOSAL_ALTERED", Message: message, Hint: "Choose an intact proposal or save a fresh preview with cue run --propose FILE."}
	case errors.Is(err, project.ErrMixDraftSource):
		return &commandError{Code: "STALE_AUDIO_SOURCE", Message: message, Hint: "Use the selected take's digest from cue show take:ID and recheck timing against that recording."}
	case errors.Is(err, project.ErrInvalidMixDraft):
		return &commandError{Code: "INVALID_MIX_DRAFT", Message: message, Hint: "Run cue help mix-check for the draft JSON fields and valid timing settings."}
	case errors.Is(err, project.ErrInvalidMixJoin):
		return &commandError{Code: "INVALID_MIX_JOIN", Message: message, Hint: "For a layered draft, use a sound cue ID. For an integrated draft, use an incoming cut name or omit JOIN for the first join."}
	case errors.Is(err, project.ErrMixOverload):
		return &commandError{Code: "MIX_OVERLOAD", Message: message, Hint: "Reduce gain or overlap in the overloaded mix. Check the mix again before rendering."}
	case errors.Is(err, project.ErrInvalidMasterProfile):
		return &commandError{Code: "INVALID_MASTER_PROFILE", Message: message, Hint: "Use a target from -40 to -5 LUFS with an optional ceiling from -9 to 0 dBTP, or use finite gain and sample peak settings with a ceiling of 0 dBFS or lower."}
	case errors.Is(err, project.ErrLoudnessUnreachable):
		return &commandError{Code: "LOUDNESS_UNREACHABLE", Message: message, Hint: "Choose a reachable target or check the duration and level of the selected audio before rendering again."}
	case errors.Is(err, project.ErrMasterPeakLimit):
		return &commandError{Code: "MASTER_PEAK_LIMIT", Message: message, Hint: "Reduce master gain until the encoded peak fits the requested ceiling, then render again."}
	case errors.Is(err, project.ErrMixSelection):
		return &commandError{Code: "RECORDING_CHECK_FAILED", Message: message, Hint: "Run cue next for the recording import command."}
	case errors.Is(err, project.ErrMixStrategy):
		return &commandError{Code: "INVALID_RECORDING_JOB", Message: message, Hint: "Use cue check to inspect the recording jobs for this scene."}
	case errors.Is(err, project.ErrUnresolvedProgramOverride):
		return &commandError{Code: "UNRESOLVED_PROGRAM_OVERRIDE", Message: message, Hint: "Use project.program.edit() to remove or remap the retired chapter's override, then stage it with project.program.set_edit(edit)."}
	case errors.Is(err, project.ErrProgramEditMissing):
		return &commandError{Code: "PROGRAM_EDIT_NOT_FOUND", Message: message, Hint: "Run cue history program to find a saved edit ID in this project."}
	case errors.Is(err, project.ErrInvalidProgramPlan):
		return &commandError{Code: "INVALID_PROGRAM_PLAN", Message: message, Hint: "Check the chapter order, gap or transition settings, and dry pins. Run cue help program and cue api Program for usage."}
	case errors.Is(err, project.ErrProgramEmpty):
		return &commandError{Code: "PROGRAM_EMPTY", Message: message, Hint: "Add or restore a scene before assembling the program."}
	case errors.Is(err, project.ErrProgramTooLarge):
		return &commandError{Code: "PROGRAM_TOO_LARGE", Message: message, Hint: "Shorten the gaps or assemble fewer scenes to fit a stereo RIFF WAV."}
	case errors.Is(err, project.ErrProgramMissing):
		return &commandError{Code: "RENDER_NOT_FOUND", Message: message, Hint: "Run cue program to assemble the current active scenes."}
	case errors.Is(err, project.ErrRenderNotPublishable):
		return &commandError{Code: "RENDER_NOT_PUBLISHABLE", Message: message, Hint: "Run cue render program and publish the returned master reference."}
	case errors.Is(err, project.ErrStaleProgramRender):
		return &commandError{Code: "STALE_PROGRAM_RENDER", Message: message, Hint: "Render the current program with the intended master settings before publishing."}
	case errors.Is(err, project.ErrPublicationBlocked):
		return &commandError{Code: "PUBLICATION_BLOCKED", Message: message, Hint: "Use cue issues to find outstanding checks and cue status for current approval tokens before retrying."}
	case errors.Is(err, project.ErrDeliveryMissing):
		return &commandError{Code: "DELIVERY_NOT_FOUND", Message: message, Hint: "Find the current delivery in cue status and published deliveries in cue history."}
	case errors.Is(err, project.ErrMixArtifactMissing):
		return &commandError{Code: "RENDER_NOT_FOUND", Message: message, Hint: "Use a ref returned by cue render or cue master in this project."}
	case errors.Is(err, project.ErrMixArtifactStore):
		return &commandError{Code: "RENDER_STORE_FAILED", Message: message, Hint: "Check project storage and restore any damaged render from an intact copy."}
	case errors.Is(err, project.ErrVoiceID):
		return &commandError{Code: "INVALID_VOICE_ID", Message: message, Hint: "Use an ID starting with an ASCII letter or digit, followed by letters, digits, underscores or hyphens. Use voice:ID with cue show."}
	case errors.Is(err, project.ErrVoiceMissing):
		return &commandError{Code: "VOICE_NOT_FOUND", Message: message, Hint: "Run cue status to find imported voice references."}
	case errors.Is(err, project.ErrVoiceConflict):
		return &commandError{Code: "VOICE_ID_CONFLICT", Message: message, Hint: "Run cue status to see which voice IDs are in use, then choose another ID."}
	case errors.Is(err, project.ErrVoiceFile):
		return &commandError{Code: "VOICE_READ_FAILED", Message: message, Hint: "Supply a readable voice card file using a caller-relative or absolute path."}
	case errors.Is(err, project.ErrInvalidVoice):
		return &commandError{Code: "INVALID_VOICE_CARD", Message: message, Hint: "Use one UTF-8 JSON object with nonblank name and direction strings and optional character and fish_id strings."}
	case errors.Is(err, project.ErrVoiceBase):
		return &commandError{Code: "VOICE_BASE_REQUIRED", Message: message, Hint: "Run cue show voice:ID and pass its project revision with --base REV."}
	case errors.Is(err, project.ErrStaleVoice):
		return &commandError{Code: "STALE_VOICE_BASE", Message: message, Hint: "Run cue status for the current revision and review the existing card before retrying with --base REV."}
	case errors.Is(err, project.ErrStaleReference):
		return &commandError{Code: "STALE_REFERENCE_BASE", Message: message, Hint: "Run cue show voice:ID to review the active reference and get the current project revision for --base REV."}
	case errors.Is(err, project.ErrReferenceReason):
		return &commandError{Code: "REFERENCE_REASON_REQUIRED", Message: message, Hint: "Use --reason TEXT to record the producer's reason for withdrawing permission."}
	case errors.Is(err, project.ErrNoGenerationBinding):
		return &commandError{Code: "NO_GENERATION_REFERENCE", Message: message, Hint: "Run cue show voice:ID to inspect the voice's current eligibility and withdrawal history."}
	case errors.Is(err, project.ErrVoiceSampleStore):
		return &commandError{Code: "VOICE_SAMPLE_STORE_FAILED", Message: message, Hint: "Check project storage permissions and restore damaged retained media from an intact backup."}
	default:
		return &commandError{Code: "SOURCE_CATALOG_FAILED", Message: message, Hint: "Check access to the project metadata and retry. If the catalog is damaged, restore it from a backup."}
	}
}

func isHelp(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func usageError() *commandError {
	return &commandError{Code: "USAGE", Message: "Invalid Cue arguments.", Hint: "Run cue help for command usage."}
}
