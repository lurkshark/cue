package entry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func inspectScript(override string, args []string, in io.Reader, pages reportPages) (any, *commandError) {
	mode := args[0]
	var request scriptRun
	var input string
	limits := hosted.EffectiveLimits(pages.getenv("CUE_HOST_LIMITS"))
	argumentBytes := len(override)
	if mode == "run" {
		var diagnostic *commandError
		request, diagnostic = parseScriptRun(args[1:])
		if diagnostic != nil {
			return nil, diagnostic
		}
		input = request.path
		argumentBytes += len(input) + len(request.key) + len(request.reason) + len(request.save)
		for _, operand := range request.arguments {
			argumentBytes += len(operand)
		}
		for voice, take := range request.generationPermissions {
			argumentBytes += len(voice) + 1 + len(take)
		}
	} else {
		if len(args) != 2 || args[1] == "" {
			return nil, &commandError{Code: "USAGE", Message: "Expected one expression for cue eval.", Hint: "Run cue help eval for usage."}
		}
		input = args[1]
		if len(input) > limits.ProgramBytes {
			return nil, scriptError(hosted.LimitError("program_bytes"))
		}
	}
	if argumentBytes > limits.ArgumentBytes {
		return nil, scriptError(hosted.LimitError("argument_bytes"))
	}
	caller, err := hosted.CallerCapabilities(pages.getenv("CUE_HOST_CAPABILITIES"))
	if err != nil {
		return nil, &commandError{Code: "INVALID_HOST_CAPABILITIES", Message: err.Error(),
			Hint: "Use a JSON array containing project.read, audio.render, and/or project.edit."}
	}

	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	var view *project.Inspection
	var executionErr error
	defer func() {
		hosted.CloseWhenIdle(executionErr, func() {
			if view != nil {
				view.Close()
			}
			p.Close()
		})
	}()

	if request.save != "" {
		if err := p.CheckSaveName(request.save); err != nil {
			return nil, projectCommandError(err)
		}
	}

	var source []byte
	named := mode == "run" && namedRecipeRef(input)
	if mode == "run" && !named {
		var err error
		source, err = readScript(input, in, limits.ProgramBytes)
		if err != nil {
			var limit hosted.LimitError
			if errors.As(err, &limit) {
				return nil, scriptError(err)
			}
			return nil, &commandError{Code: "SCRIPT_READ_FAILED", Message: err.Error(), Subject: input,
				Hint: "Supply a readable caller-relative or absolute script file, or use - to read stdin."}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(limits.TimeMS)*time.Millisecond)
	defer cancel()
	deadline, _ := ctx.Deadline()

	view, err = p.Inspect(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || hosted.CheckDeadline(deadline) != nil {
			return nil, scriptError(hosted.TimeLimit)
		}
		return nil, projectError(err)
	}

	editorial := hosted.EditorialContext{Root: p.RootPath(), Override: override, Now: pages.now}
	if mode == "eval" {
		value, err := hosted.Eval(view, input, caller, limits, deadline, editorial)
		if err != nil {
			executionErr = err
			return nil, scriptError(err)
		}
		result, diagnostic := pages.receipt(p.RootPath(), view.Identity, mode, []hosted.Report{value}, nil, nil, nil, nil, limits, deadline, hosted.ProgramUsage{})
		if diagnostic != nil {
			return nil, diagnostic
		}
		return result, nil
	}

	readModule := p.ReadRecipeModule
	var pin project.RecipePin
	if named {
		pin, source, err = loadNamedRecipe(view, input, limits.ProgramBytes)
		if err != nil {
			return nil, recipeCommandError(err, deadline)
		}
		if strings.HasPrefix(input, builtinRecipePrefix) && (request.apply || request.propose || request.save != "") {
			return nil, &commandError{Code: "RUN_MODE_CONFLICT", Subject: input, Message: "This built-in runs in preview mode.",
				Hint: "Run cue run @builtin/review-joins --arg scene=ID."}
		}
		readModule = func(module string, remaining int) ([]byte, error) {
			digest, ok := pin.Dependencies[module]
			if !ok {
				return nil, fmt.Errorf("%w: module %q is missing from the recipe pins", project.ErrRecipeSource, module)
			}
			return view.RecipeBytes(module, digest, remaining)
		}
	}
	header, err := project.ParseRecipeHeader(input, source, named)
	if err != nil {
		return nil, recipeCommandError(err, deadline)
	}
	arguments, err := header.BindArguments(request.arguments)
	if err != nil {
		return nil, recipeCommandError(err, deadline)
	}

	filename := input
	if input == "-" {
		filename = "<stdin>"
	}
	inputs := project.RunInputs{
		Key: request.key, Actor: "agent", Reason: request.reason,
		ScriptDigest: project.RecipeDigest(source), Arguments: arguments,
		CapabilityRestrictions: caller.Restrictions(header), GenerationPermissions: request.generationPermissions,
	}
	script, err := hosted.CompileRunScript(filename, source, readModule, limits, deadline)
	if err != nil {
		var limit hosted.LimitError
		if request.apply && !errors.As(err, &limit) && !errors.Is(err, project.ErrRecipeSize) {
			// An invalid changed file or dependency graph still conflicts with a used key.
			if _, retryErr := view.RunRetry(inputs); retryErr != nil {
				return nil, hostedRunError(retryErr, deadline)
			}
		}
		return nil, scriptError(err)
	}
	dependencies := script.Dependencies()
	if named && !maps.Equal(pin.Dependencies, dependencies) {
		diagnostic := recipeCommandError(project.ErrRecipeSource, deadline)
		diagnostic.Subject = input
		return nil, diagnostic
	}

	if len(dependencies) != 0 {
		inputs.Imports = dependencies
	}
	if request.apply {
		saved, err := view.RunRetry(inputs)
		if err != nil {
			return nil, hostedRunError(err, deadline)
		}
		if saved != nil {
			return savedRunResult(saved, limits, deadline)
		}
	}

	working := view.WorkingCopy()
	output, err := hosted.Run(view, working, script, header, arguments, caller, request.apply || request.save != "", limits, deadline, editorial, project.ProgramCacheOptions{
		Bypass: pages.getenv("CUE_NO_CACHE") == "1", RendererVersion: pages.getenv("CUE_RENDERER_VERSION"),
	})
	if err != nil {
		executionErr = err
		return nil, scriptError(err)
	}
	defer output.Close()
	if request.propose {
		if working.HasReferenceAssignments() {
			return nil, &commandError{Code: "RUN_MODE_CONFLICT", Message: "A comparison cannot save staged voice reference assignments.",
				Hint: "Use cue run --apply to commit reference assignments separately."}
		}
		if working.HasSoundChanges() {
			return nil, &commandError{Code: "RUN_MODE_CONFLICT",
				Message: "A comparison cannot save staged sound-library additions.",
				Hint:    "Use cue run --apply to save the sounds in a separate transaction."}
		}
		if working.HasIssueChanges() {
			return nil, &commandError{Code: "RUN_MODE_CONFLICT",
				Message: "Saving a comparison requires committed issue reports and remedy choices.",
				Hint:    "Apply the issue changes in a separate run before saving the comparison."}
		}
		view.Close()
		return saveProposals(ctx, p, view.Identity, output, source, pages, limits, deadline)
	}
	impact := project.EmptyImpact()
	if caller.CanReadProject(header) {
		impact, err = working.Impact()
		if err != nil {
			return nil, hostedRunError(err, deadline)
		}
	}
	view.Close()
	handles := audioHandles(pages)
	if !request.apply && request.save == "" {
		var audio []auditionReceipt
		if len(output.Auditions) != 0 {
			audio = auditionReceipts(output.Auditions, pages.now())
		}
		result, diagnostic := pages.receipt(p.RootPath(), view.Identity, "preview", output.Reports, audio, &impact, nil, nil, limits, deadline, output.Program)
		if diagnostic != nil {
			return nil, diagnostic
		}
		cleanup, diagnostic := handles.saveAuditions(p, view.Identity, audio, output.Auditions, deadline)
		if diagnostic != nil {
			return nil, diagnostic
		}
		if err := p.SaveRecordingQuotes(ctx, output.Quotes); err != nil {
			cleanup()
			return nil, hostedRunError(err, deadline)
		}
		return result, nil
	}

	if err := hosted.CheckDeadline(deadline); err != nil {
		return nil, scriptError(err)
	}
	now := pages.now()
	audio := auditionReceipts(output.Auditions, now)
	auditions := retainedRunAuditions(audio, output.Auditions)
	if request.save != "" {
		copy := working.PrepareSave(request.save, inputs, now.UnixMilli())
		receipt := copy.Receipt()
		encoded, diagnostic := pages.receipt(copy.Path, copy.ResultIdentity(), "save", output.Reports, audio, &impact, &receipt, nil, limits, deadline, output.Program)
		if diagnostic != nil {
			return nil, diagnostic
		}
		if err := copy.Commit(ctx, encoded, auditions, output.Quotes); err != nil {
			return nil, hostedRunError(err, deadline)
		}
		return encoded, nil
	}

	commit := working.PrepareCommit(inputs, now.UnixMilli())
	receipt := commit.Receipt()
	identity := commit.ResultIdentity()
	encoded, diagnostic := pages.receipt(p.RootPath(), identity, "apply", output.Reports, audio, &impact, &receipt, nil, limits, deadline, output.Program)
	if diagnostic != nil {
		return nil, diagnostic
	}
	result, err := commit.Commit(ctx, encoded, auditions, output.Quotes)
	if err != nil {
		return nil, hostedRunError(err, deadline)
	}
	// The transaction handles the deadline before publication. After a successful
	// commit, return its receipt even if encoding or scheduling used the last of the time budget.
	return resultWithinLimit(result, limits)
}

type scriptRun struct {
	path, key, reason, save string
	apply, propose          bool
	arguments               []string
	generationPermissions   map[string]string
}

func parseScriptRun(args []string) (scriptRun, *commandError) {
	var run scriptRun
	usage := func(message string) (scriptRun, *commandError) {
		return scriptRun{}, &commandError{Code: "USAGE", Message: message, Hint: "Use cue run [--save NAME | --propose | --apply --key KEY --reason TEXT [--permit-generation VOICE=take:ID]] FILE|-|@project/NAME [--arg KEY=VALUE]. Supply a nonblank key and reason to apply."}
	}
	var keySet, reasonSet bool
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; arg {
		case "--apply":
			if run.apply {
				return usage("Supply --apply once.")
			}
			run.apply = true
		case "--propose":
			if run.propose {
				return usage("Supply --propose once.")
			}
			run.propose = true
		case "--save":
			if run.save != "" || i+1 >= len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--") {
				return usage("Supply --save with one project-copy name.")
			}
			i++
			run.save = args[i]
		case "--permit-generation":
			if i+1 >= len(args) {
				return usage("Supply VOICE=take:ID after --permit-generation.")
			}
			i++
			voice, take, ok := strings.Cut(args[i], "=")
			takeID, prefixed := strings.CutPrefix(take, project.TakePrefix)
			if !ok || voice == "" || strings.HasPrefix(voice, "--") || !prefixed || takeID == "" {
				return usage("Supply VOICE=take:ID after --permit-generation.")
			}
			if run.generationPermissions == nil {
				run.generationPermissions = make(map[string]string)
			}
			if _, present := run.generationPermissions[voice]; present {
				return usage("Supply --permit-generation at most once per voice.")
			}
			run.generationPermissions[voice] = take
		case "--arg":
			if i+1 >= len(args) {
				diagnostic := recipeError(fmt.Errorf("%w: use --arg KEY=VALUE", project.ErrRecipeArgument))
				diagnostic.includeSubject = true
				return scriptRun{}, diagnostic
			}
			i++
			run.arguments = append(run.arguments, args[i])
		case "--key", "--reason":
			if i+1 >= len(args) {
				return usage("Supply a value for " + arg + ".")
			}
			i++
			if arg == "--key" && !keySet {
				run.key, keySet = args[i], true
			} else if arg == "--reason" && !reasonSet {
				run.reason, reasonSet = args[i], true
			} else {
				return usage("Supply " + arg + " once.")
			}
		default:
			if run.path != "" || arg == "" || strings.HasPrefix(arg, "--") {
				return usage("Expected one file path, registered recipe reference, or - for stdin.")
			}
			run.path = arg
		}
	}
	if run.path == "" {
		return usage("Expected one file path, registered recipe reference, or - for stdin.")
	}
	if run.apply && run.propose || run.save != "" && (run.apply || run.propose) {
		return usage("Choose one of --apply, --propose, or --save.")
	}
	if !run.apply && (keySet || reasonSet || len(run.generationPermissions) != 0) {
		return usage("--key, --reason, and --permit-generation require --apply.")
	}
	if run.apply {
		if strings.TrimSpace(run.key) == "" || !utf8.ValidString(run.key) {
			return usage("--apply requires a nonblank UTF-8 --key.")
		}
		if strings.TrimSpace(run.reason) == "" || !utf8.ValidString(run.reason) {
			return usage("--apply requires a nonblank UTF-8 --reason.")
		}
	}
	return run, nil
}

func hostedRunError(err error, deadline time.Time) *commandError {
	if errors.Is(err, context.DeadlineExceeded) || hosted.CheckDeadline(deadline) != nil {
		return scriptError(hosted.TimeLimit)
	}
	diagnostic := projectError(err)
	var problem *project.SceneProblem
	if errors.As(err, &problem) {
		diagnostic.Subject = problem.Subject
		diagnostic.includeSubject = true
	}
	return diagnostic
}

func savedRunResult(result []byte, limits hosted.Limits, deadline time.Time) (any, *commandError) {
	if err := hosted.CheckDeadline(deadline); err != nil {
		return nil, scriptError(err)
	}
	return resultWithinLimit(result, limits)
}

func resultWithinLimit(result []byte, limits hosted.Limits) (any, *commandError) {
	if len(result)+1 > limits.ResultBytes {
		return nil, scriptError(hosted.LimitError("result_bytes"))
	}
	return json.RawMessage(result), nil
}

func readScript(path string, in io.Reader, maxBytes int) ([]byte, error) {
	if path != "-" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("expected a regular script file")
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		in = file
	}
	if in == nil {
		return []byte{}, nil
	}
	source, err := io.ReadAll(io.LimitReader(in, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(source) > maxBytes {
		return nil, hosted.LimitError("program_bytes")
	}
	return source, nil
}

func scriptError(err error) *commandError {
	diagnostic := &commandError{Code: "SCRIPT_FAILED", Message: err.Error(),
		Hint: "Correct the indicated Starlark operation and retry. Run cue api to see the available operations."}
	var limit hosted.LimitError
	recipeDiagnostic := recipeError(err)
	switch {
	case errors.As(err, &limit):
		diagnostic = &commandError{Code: "LIMIT_EXCEEDED", Message: limit.Error(),
			Hint: "Narrow the query or split the script into smaller runs. See cue api limits."}
	case recipeDiagnostic != nil:
		diagnostic = recipeDiagnostic
	case errors.Is(err, project.ErrSceneMissing):
		diagnostic = projectError(err)
		diagnostic.Hint = "Run cue status for scene references, then pass the bare ID to project.scene."
	case errors.Is(err, project.ErrVoiceMissing):
		diagnostic = projectError(err)
		diagnostic.Hint = "Run cue status for voice references, then pass the bare ID to project.voice."
	case errors.Is(err, project.ErrSoundID), errors.Is(err, project.ErrSoundMissing),
		errors.Is(err, project.ErrSoundConflict), errors.Is(err, project.ErrSoundRange), errors.Is(err, media.ErrSilentAudio):
		diagnostic = projectError(err)
	case errors.Is(err, media.ErrReelRangesRequired):
		diagnostic = &commandError{Code: "REEL_RANGES_REQUIRED", Message: err.Error(),
			Hint: "Pass explicit before_range=[start_ms, end_ms] and after_range=[start_ms, end_ms] on the respective audio values."}
	case errors.Is(err, media.ErrAnalysisRange):
		diagnostic = invalidAnalysisRange("Audio", err.Error())
	case errors.Is(err, project.ErrInvalidTerm):
		diagnostic = readingError("", err)
	case errors.Is(err, project.ErrDecisionReason):
		diagnostic = decisionError("", err)
	case errors.Is(err, project.ErrInvalidIssue), errors.Is(err, project.ErrIssueConflict), errors.Is(err, project.ErrIssueRange),
		errors.Is(err, project.ErrIssueVersion), errors.Is(err, project.ErrIssueResolved), errors.Is(err, project.ErrIssueClosed),
		errors.Is(err, project.ErrIssueSupersession), errors.Is(err, project.ErrIssueRemedy), errors.Is(err, project.ErrIssueAuthority),
		errors.Is(err, project.ErrVerificationRemedy), errors.Is(err, project.ErrVerificationEvidence),
		errors.Is(err, project.ErrVerificationOutcome), errors.Is(err, project.ErrVerificationResult):
		diagnostic = issueError(err)
	case errors.Is(err, project.ErrDecisionTarget), errors.Is(err, project.ErrRecordingJob), errors.Is(err, project.ErrReviewSource),
		errors.Is(err, project.ErrAuditionLine), errors.Is(err, project.ErrAuditionJob), errors.Is(err, project.ErrReferenceDuration),
		errors.Is(err, project.ErrReferencePurpose), errors.Is(err, project.ErrTakeMissing), errors.Is(err, project.ErrTakeID),
		errors.Is(err, project.ErrEditMissing), errors.Is(err, project.ErrProposalMissing), errors.Is(err, project.ErrProposalAltered),
		errors.Is(err, project.ErrMixOverload), errors.Is(err, project.ErrInvalidMasterProfile),
		errors.Is(err, project.ErrMasterPeakLimit), errors.Is(err, project.ErrLoudnessUnreachable), errors.Is(err, project.ErrRepairScope),
		errors.Is(err, project.ErrRepairLink), errors.Is(err, project.ErrUnresolvedPlacementAnchor), errors.Is(err, project.ErrInvalidPlacement), errors.Is(err, project.ErrInvalidPerformanceEdit), errors.Is(err, project.ErrIssueMissing), errors.Is(err, project.ErrIssueID),
		errors.Is(err, project.ErrMixSelection), errors.Is(err, project.ErrMixStrategy),
		errors.Is(err, project.ErrUnresolvedProgramOverride), errors.Is(err, project.ErrInvalidProgramPlan), errors.Is(err, project.ErrProgramEmpty),
		errors.Is(err, project.ErrProgramEditMissing),
		errors.Is(err, project.ErrProgramTooLarge), errors.Is(err, project.ErrSceneDraft), errors.Is(err, project.ErrMixDraftSource),
		errors.Is(err, project.ErrInvalidMixDraft),
		errors.Is(err, project.ErrInvalidEnvelope), errors.Is(err, project.ErrStaleDryTiming),
		errors.Is(err, project.ErrSourceMissing), errors.Is(err, project.ErrSourceID),
		errors.Is(err, project.ErrSceneID), errors.Is(err, project.ErrSceneConflict), errors.Is(err, project.ErrInvalidScene),
		errors.Is(err, project.ErrSceneActive), errors.Is(err, project.ErrSceneReason),
		errors.Is(err, project.ErrVoiceID), errors.Is(err, project.ErrVoiceConflict), errors.Is(err, project.ErrInvalidVoice),
		errors.Is(err, project.ErrInvalidStrategy), errors.Is(err, project.ErrCompileStrategy),
		errors.Is(err, project.ErrSeedDirection), errors.Is(err, project.ErrGenerationReferenceRequired),
		errors.Is(err, project.ErrDramaDirection), errors.Is(err, project.ErrFishIDRequired),
		errors.Is(err, project.ErrInvalidGenerationReference),
		errors.Is(err, project.ErrImpactCue), errors.Is(err, project.ErrImpactText),
		errors.Is(err, project.ErrInvalidBrief), errors.Is(err, project.ErrBriefMissing),
		errors.Is(err, project.ErrInvalidAnswers), errors.Is(err, project.ErrSceneRetired):
		diagnostic = projectError(err)
	}
	var problem *project.SceneProblem
	if errors.As(err, &problem) {
		diagnostic.Subject = problem.Subject
		diagnostic.includeSubject = true
	}
	var failure *hosted.Error
	if errors.As(err, &failure) {
		if failure.Subject != nil {
			diagnostic.Subject = *failure.Subject
			diagnostic.includeSubject = true
		}
		diagnostic.Line = failure.Line
		diagnostic.Operation = failure.Operation
	}
	return diagnostic
}

func scriptAPI(args []string, getenv func(string) string) (any, *commandError) {
	switch len(args) {
	case 0:
		return struct {
			Families []string `json:"families"`
		}{append(hosted.FamilyNames(), "recipes", "libraries")}, nil
	case 1:
		topic := args[0]
		if topic == "limits" {
			return struct {
				Topic         string        `json:"topic"`
				Limits        hosted.Limits `json:"limits"`
				SnapshotBytes int           `json:"snapshot_bytes"`
				ResultNesting int           `json:"result_nesting"`
				Guidance      string        `json:"guidance"`
			}{topic, hosted.EffectiveLimits(getenv("CUE_HOST_LIMITS")), hosted.SnapshotBytes, hosted.ResultNesting,
				"Set CUE_HOST_LIMITS to a JSON object to lower individual limits with positive integers. Program bytes cover the explicit source and every distinct imported library. Imported libraries are separately capped at 16 files and 256 KiB in total. Argument bytes cover separate run or eval operands, including recipe inputs, a script path, and any project override. Result bytes cover the complete run, eval, or report page receipt. Time limits measure computation after the program is read. Audio limits count decoded source frames, scratch allocations, and stereo audition frames across all listen calls. Program candidates release working audio between chapters and report peak_retained_audio_bytes for the run. Scratch bytes bound that peak. Temporary PCM for all program candidates in a run is bounded by one stereo RIFF extent."}, nil
		}
		if symbols := hosted.Symbols(topic); topic != "" && len(symbols) > 0 {
			return struct {
				Topic   string          `json:"topic"`
				Symbols []hosted.Symbol `json:"symbols"`
			}{topic, symbols}, nil
		}
		return nil, &commandError{Code: "API_SYMBOL_NOT_FOUND", Subject: topic, includeSubject: true,
			Message: fmt.Sprintf("Unknown Starlark API topic %q.", topic),
			Hint:    "Try cue api " + closestAPITopic(topic) + " or list families with cue api."}
	default:
		return nil, &commandError{Code: "USAGE", Message: "Expected at most one API topic.", Hint: "Run cue help api for usage."}
	}
}

func closestAPITopic(topic string) string {
	names := hosted.FamilyNames()
	for _, symbol := range hosted.Symbols("") {
		names = append(names, symbol.Name)
	}
	best, distance := names[0], editDistance(topic, names[0])
	for _, name := range names[1:] {
		if candidate := editDistance(topic, name); candidate < distance {
			best, distance = name, candidate
		}
	}
	return best
}
