package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/cue/internal/scripthost"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

func executeScript(ctx context.Context, root string, args []string, in io.Reader, getenv func(string) string, now func() time.Time, rateAvailable func(string, string) bool, captureAudio func(string, []byte)) (any, *diagnostic) {
	expression := args[0] == "eval"
	operands, issue := parseScriptOperands(args[1:], expression)
	if issue != nil {
		return nil, issue
	}
	limits, issue := hostLimits(getenv)
	if issue != nil {
		return nil, issue
	}
	if err := limits.CheckArguments(operands.cliInputs...); err != nil {
		return nil, scriptDiagnostic(err)
	}

	p, issue := resolveProject(root)
	if issue != nil && (root != "" || issue.Code != "NO_PROJECT") {
		return nil, issue
	}
	if p != nil {
		defer p.Close()
	}

	files, closeFiles, issue := readNamedFiles(operands.file)
	if issue != nil {
		return nil, issue
	}
	defer closeFiles()
	input := scripthost.Input{Source: operands.Source, Files: files, Arguments: operands.argument, Getenv: getenv, AudioStats: getenv("CUE_AUDIO_STATS") == "1", RateAvailable: rateAvailable}
	input.CaptureAudio = captureAudio
	var err error
	switch {
	case operands.inline:
		if int64(len(input.Source.Text)) > limits.ProgramBytes {
			return nil, scriptDiagnostic(scripthost.ProgramLimit)
		}
	case input.Source.Name == "-":
		input.Source.Name = ""
		input.Source.Text, err = readProgram(in, limits.ProgramBytes)
	case strings.HasPrefix(input.Source.Name, project.RecipePrefix), strings.HasPrefix(input.Source.Name, project.BuiltinRecipePrefix):
		input.Recipe = input.Source.Name
	default:
		var data []byte
		data, err = readBoundedFile(input.Source.Name, limits.ProgramBytes)
		if errors.Is(err, errFileTooLarge) {
			err = scripthost.ProgramLimit
		}
		input.Source.Text = string(data)
	}
	if err != nil {
		if errors.Is(err, scripthost.ProgramLimit) {
			return nil, scriptDiagnostic(err)
		}
		return nil, problem("SCRIPT_INPUT", err.Error(), "Supply a readable script file, standard input or -e CODE.")
	}

	run := scripthost.Run
	if expression {
		run = scripthost.Eval
	}
	result, err := run(ctx, p, input, now, limits)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return result, nil
}

func readProgram(in io.Reader, limit int64) (string, error) {
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if int64(len(data)) > limit {
		return "", scripthost.ProgramLimit
	}
	return string(data), err
}

var errFileTooLarge = errors.New("file exceeds the byte limit")

func readBoundedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("path %q must name a regular file", path)
	}
	if info.Size() > limit {
		return nil, errFileTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("file %q changed while opening it", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, errFileTooLarge
	}
	return data, err
}

func apply(root string, args []string, getenv func(string) string, now func() time.Time) (any, *diagnostic) {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") || len(args)%2 == 0 {
		return nil, usage("Use cue apply CHANGE --reason TEXT [--permit-generation VOICE].")
	}
	var reason string
	var reasonGiven bool
	permissions := make(map[string]bool)
	for i := 1; i < len(args); i += 2 {
		value := args[i+1]
		switch args[i] {
		case "--reason":
			if reasonGiven {
				return nil, usage("Supply --reason once.")
			}
			reason, reasonGiven = value, true
		case "--permit-generation":
			voice := strings.TrimPrefix(value, project.VoicePrefix)
			if voice == "" || permissions[voice] || strings.HasPrefix(voice, "--") || !utf8.ValidString(voice) {
				return nil, usage("Supply --permit-generation once for each voice named in needs.")
			}
			permissions[voice] = true
		default:
			return nil, usage("Use cue apply CHANGE --reason TEXT [--permit-generation VOICE].")
		}
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	result, err := p.ApplySavedChange(context.Background(), args[0], reason, permissions, now)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	if getenv("CUE_AUDIO_STATS") == "1" {
		result.AudioWork = &project.AudioWork{}
	}
	return result, nil
}

func limitsHelp(getenv func(string) string) (any, *diagnostic) {
	limits, issue := hostLimits(getenv)
	if issue != nil {
		return nil, issue
	}
	return struct {
		Topic  string            `json:"topic"`
		Usage  []string          `json:"usage"`
		Limits scripthost.Limits `json:"limits"`
	}{"limits", []string{"cue help limits"}, limits}, nil
}

func hostLimits(getenv func(string) string) (scripthost.Limits, *diagnostic) {
	limits, err := scripthost.ReadLimits(getenv("CUE_HOST_LIMITS"))
	if err != nil {
		return limits, problem("USAGE", err.Error(), "Set positive integers for the ceilings listed by cue help limits when CUE_HOST_LIMITS is unset.")
	}
	return limits, nil
}

func scriptDiagnostic(err error) *diagnostic {
	var failure *script.Error
	var domain *project.SceneProblem
	var screenplay *project.ScreenplayError
	var input *scripthost.InputError
	var stale *project.StaleChange
	var limit scripthost.Limit
	var audioLimit *scripthost.AudioLimit
	var masteringLimit *scripthost.MasteringLimit
	var engineLimit script.Limit
	var suggestions interface{ Suggestions() []string }

	var result *diagnostic
	switch {
	case errors.As(err, &limit):
		result = limitDiagnostic(string(limit))
	case errors.As(err, &engineLimit):
		name := string(engineLimit)
		switch engineLimit {
		case script.SourceLimit:
			name = "program_bytes"
		case script.TimeLimit:
			name = "time_ms"
		}
		result = limitDiagnostic(name)
	case errors.Is(err, mix.ErrTooComplex):
		result = limitDiagnostic(string(script.MemoryLimit))
	case orderDiagnostic(err) != nil:
		result = orderDiagnostic(err)
	case listeningDiagnostic(err) != nil:
		result = listeningDiagnostic(err)
	case errors.Is(err, scripthost.ErrNoProject):
		result = problem("NO_PROJECT", err.Error(), "Run the script in a project or pass --project PATH.")
	case errors.Is(err, scripthost.ErrDamagedInputAudio):
		result = problem("DAMAGED_AUDIO", err.Error(), "Supply a readable and complete audio file.")
	case errors.Is(err, scripthost.ErrUnsupportedInputAudio):
		result = problem("UNSUPPORTED_AUDIO", err.Error(), "Supply a PCM16 WAV or MP3 file.")
	case errors.Is(err, mix.ErrMixOverload):
		result = problem("MIX_OVERLOAD", err.Error(), "Reduce the edit's level and check the scene again.")
	case errors.Is(err, project.ErrInvalidMasterProfile):
		result = problem("INVALID_DELIVERY", err.Error(), "Use cue help program.set_delivery to inspect the allowed settings.")
	case errors.Is(err, project.ErrMasterPeakLimit):
		result = problem("PEAK_LIMIT", err.Error(), "Set the indicated gain or lower the mix level and check the program again.")
	case errors.Is(err, project.ErrLoudnessUnreachable):
		result = problem("LOUDNESS_UNREACHABLE", err.Error(), "Set a reachable loudness target or revise the mix dynamics.")
	case errors.Is(err, project.ErrRenderNotPublishable):
		result = problem("RENDER_NOT_PUBLISHABLE", err.Error(), "Use cue render program and select its stored render from project.renders.")
	case errors.Is(err, project.ErrStaleProgramRender):
		result = problem("STALE_RENDER", err.Error(), "Render the current project before staging publication.")
	case errors.Is(err, project.ErrPublicationBlocked):
		result = problem("PUBLICATION_BLOCKED", err.Error(), "Resolve the listed issues and record current scene approvals.")
	case errors.Is(err, project.ErrDeliveryMissing):
		result = objectLookupProblem("DELIVERY_NOT_FOUND", err, "Find published references in project.deliveries.")
	case errors.Is(err, project.ErrMixArtifactStore):
		result = problem("STALE_AUDIO_SOURCE", err.Error(), "Restore the exact retained WAV or render the current program again.")
	case errors.Is(err, project.ErrProgramInputs):
		result = problem("PROGRAM_CHECK_FAILED", err.Error(), "Review the reported problems and restore or replace the affected audio.")
	case errors.Is(err, project.ErrProgramEmpty):
		result = problem("PROGRAM_EMPTY", err.Error(), "Add and record an active scene before mastering the program.")
	case errors.Is(err, project.ErrInvalidProgramPlan), errors.Is(err, project.ErrUnresolvedProgramOverride):
		result = problem("INVALID_PROGRAM", err.Error(), "Review the program order and placement timing.")
	case errors.Is(err, project.ErrInvalidPlacement):
		result = problem("INVALID_PLACEMENT", err.Error(), "Check the placement ID and settings.")
	case errors.Is(err, project.ErrInvalidEnvelope):
		result = problem("INVALID_ENVELOPE", err.Error(), "Check the envelope ID and interval.")
	case errors.Is(err, project.ErrMixTiming):
		result = problem("MIX_TIMING", err.Error(), "Confirm the timing or move the indicated edit.")
	case errors.Is(err, project.ErrInvalidPerformanceEdit):
		result = problem("INVALID_PERFORMANCE_EDIT", err.Error(), "Build the edit from the scene's selected take, project sounds and silence.")
	case errors.Is(err, project.ErrEditMissing):
		result = objectLookupProblem("EDIT_NOT_FOUND", err, "Use scene.edit.history() to find a committed edit revision.")
	case errors.Is(err, project.ErrEditMapSize):
		result = problem("EDIT_MAP_TOO_LARGE", err.Error(), "Inspect a shorter clip of the edit.")
	case errors.Is(err, project.ErrStaleExport):
		result = problem("STALE_EXPORT", err.Error(), "Export the current document and reapply your edits.")
	case errors.Is(err, project.ErrExportExists):
		result = problem("EXPORT_EXISTS", err.Error(), "Choose a new destination.")
	case errors.Is(err, project.ErrExportPath):
		result = problem("EXPORT_PATH", err.Error(), "Choose a writable destination outside project metadata.")
	case errors.Is(err, project.ErrDocumentRef):
		result = problem("EXPORT_REF", err.Error(), "See cue help export for supported references.")
	case errors.Is(err, project.ErrRequestMissing):
		result = objectLookupProblem("REQUEST_NOT_FOUND", err, "Use production.compile to look up the current request.")
	case errors.Is(err, project.ErrTranscriptMissing):
		result = problem("TRANSCRIPT_NOT_FOUND", err.Error(), "Add a transcript to the take and export it again.")
	case errors.Is(err, project.ErrStaleAudio), errors.Is(err, project.ErrReviewSource):
		result = problem("STALE_AUDIO_SOURCE", err.Error(), "Restore the exact retained audio or make a new preview.")
	case errors.Is(err, project.ErrGenerationPermission):
		result = problem("GENERATION_PERMISSION_REQUIRED", err.Error(), "Pass --permit-generation VOICE for every voice that needs permission.")
	case errors.Is(err, project.ErrUnusedGenerationPermission):
		result = problem("USAGE", err.Error(), "Permit only the voices named in the saved change's needs.")
	case errors.Is(err, project.ErrReferenceDuration):
		result = problem("REFERENCE_DURATION", err.Error(), "Choose a whole recording from 2 to 30 seconds.")
	case errors.Is(err, project.ErrInvalidGenerationReference):
		result = problem("INVALID_GENERATION_REFERENCE", err.Error(), "Choose an intact whole WAV or MP3 recording.")
	case errors.Is(err, project.ErrNoGenerationBinding), errors.Is(err, project.ErrGenerationReferenceRequired):
		result = problem("GENERATION_REFERENCE_REQUIRED", err.Error(), "Choose a voice with an active generation reference.")
	case errors.Is(err, project.ErrAuditionLine):
		result = problem("INVALID_AUDITION_LINE", err.Error(), "Choose a nonblank line or excerpt of at most 25 spoken words.")
	case errors.Is(err, project.ErrTestTermMissing):
		result = problem("TEST_TERM_MISSING", err.Error(), "Choose a term that appears in the dialogue line.")
	case errors.Is(err, project.ErrTestTermAmbiguous):
		result = problem("TEST_TERM_AMBIGUOUS", err.Error(), "Choose a phrase that identifies one use of the term.")
	case errors.Is(err, project.ErrRecordingReceipt):
		result = problem("INVALID_RECORDING_RECEIPT", err.Error(), "Restore the original request receipt.")
	case errors.Is(err, project.ErrRegenerationOrder):
		result = problem("REGENERATION_ORDER", err.Error(), "Check the current issue choice and its retake before submitting.")
	case errors.Is(err, project.ErrReferenceReason):
		result = problem("REASON_REQUIRED", err.Error(), "State why you are withdrawing permission.")
	case errors.Is(err, project.ErrVoiceSampleLabel):
		result = problem("INVALID_SAMPLE_LABEL", err.Error(), "Supply a nonblank UTF-8 label for the sample.")
	case errors.Is(err, project.ErrSilentAudio):
		result = problem("SILENT_AUDIO", err.Error(), "Supply audio containing a signal.")
	case errors.Is(err, project.ErrTakeMissing):
		result = objectLookupProblem("TAKE_NOT_FOUND", err, "Use project.takes to find retained takes.")
	case errors.Is(err, project.ErrSoundMissing):
		result = objectLookupProblem("SOUND_NOT_FOUND", err, "Use project.sounds to find retained sounds.")
	case errors.Is(err, project.ErrTakeConflict):
		result = problem("TAKE_EXISTS", err.Error(), "Choose an unused take ID.")
	case errors.Is(err, project.ErrSoundConflict):
		result = problem("SOUND_EXISTS", err.Error(), "Choose an unused sound ID.")
	case errors.Is(err, project.ErrTakeID):
		result = problem("TAKE_ID", err.Error(), "Supply a valid take ID.")
	case errors.Is(err, project.ErrSoundID):
		result = problem("SOUND_ID", err.Error(), "Supply a valid sound ID.")
	case errors.Is(err, project.ErrSceneDraft):
		result = problem("SCENE_DRAFT", err.Error(), "Finish writing the scene before checking recordings.")
	case errors.Is(err, scripthost.ErrFileEncoding):
		result = problem("FILE_ENCODING", err.Error(), "Supply a UTF-8 file for text access.")
	case errors.Is(err, scripthost.ErrFileJSON):
		result = problem("FILE_JSON", err.Error(), "Supply a valid UTF-8 JSON file or access it as text.")
	case errors.Is(err, project.ErrSourceID):
		result = problem("SOURCE_ID", err.Error(), "Use letters, digits, underscores or hyphens for the source ID.")
	case errors.Is(err, project.ErrSourceConflict):
		result = problem("SOURCE_EXISTS", err.Error(), "Use a different source ID for different text.")
	case errors.Is(err, project.ErrSourceEmpty):
		result = problem("SOURCE_EMPTY", err.Error(), "Supply nonempty source text.")
	case errors.Is(err, project.ErrSourceEncoding):
		result = problem("SOURCE_ENCODING", err.Error(), "Supply valid UTF-8 source text.")
	case errors.Is(err, project.ErrSourceMissing):
		hint := "Use project.sources to find the available source IDs."
		if errors.As(err, &suggestions) && len(suggestions.Suggestions()) > 0 {
			hint = "Did you mean " + strings.Join(suggestions.Suggestions(), ", ") + "? " + hint
		}
		result = problem("SOURCE_NOT_FOUND", err.Error(), hint)
	case errors.Is(err, project.ErrRecipeHeader):
		result = problem("RECIPE_HEADER", err.Error(), "Correct the # cue JSON header before using the recipe or library.")
	case errors.Is(err, project.ErrRecipeRef):
		result = problem("RECIPE_REF", err.Error(), "Use cue help recipes to find recipe names and cue help load for library imports.")
	case errors.Is(err, project.ErrRecipeMissing):
		result = problem("RECIPE_NOT_FOUND", err.Error(), "Save and apply the recipe or library before referring to it by name.")
	case errors.Is(err, project.ErrRecipeArgument):
		result = problem("RECIPE_ARGUMENT", err.Error(), "Use cue help RECIPE to inspect the declared argument types, defaults and bounds.")
	case errors.As(err, &stale):
		result = problem("STALE_CHANGE", stale.Error(), "Run the script again and review the new preview before applying.")
		result.Changed = stale.Changed
	case errors.Is(err, project.ErrReasonRequired):
		result = problem("REASON_REQUIRED", err.Error(), "Supply a reason with --reason TEXT.")
	case errors.Is(err, project.ErrChangeNotFound):
		hint := "Use cue eval 'project.changes' to find saved changes for this project."
		if errors.As(err, &suggestions) && len(suggestions.Suggestions()) > 0 {
			hint = "Did you mean " + strings.Join(suggestions.Suggestions(), ", ") + "? " + hint
		}
		result = problem("CHANGE_NOT_FOUND", err.Error(), hint)
	case errors.Is(err, project.ErrPageUnavailable):
		result = problem("PAGE_UNAVAILABLE", err.Error(), "Run the original query again to get a new page ID.")
	case errors.Is(err, project.ErrChangeRetired):
		result = problem("CHANGE_RETIRED", err.Error(), "Run a new preview to stage another change.")
	case errors.Is(err, project.ErrChangeExpired):
		result = problem("CHANGE_EXPIRED", err.Error(), "Run a new preview before applying.")
	case errors.Is(err, project.ErrInvalidAnswers):
		result = problem("INVALID_TITLE", err.Error(), "Supply a nonblank UTF-8 working title.")
	case errors.Is(err, project.ErrBriefAnswer):
		result = problem("INVALID_BRIEF_ANSWER", err.Error(), "See cue help brief.update for the supported brief fields.")
	case errors.Is(err, project.ErrInvalidBrief):
		result = problem("INVALID_BRIEF", err.Error(), "Supply nonblank UTF-8 Markdown without NUL bytes.")
	case errors.Is(err, project.ErrInvalidStrategy):
		hint := "Use project.strategies to find strategies or cue help project.add_strategy to see the definition format."
		if errors.As(err, &suggestions) && len(suggestions.Suggestions()) > 0 {
			hint = "Did you mean " + strings.Join(suggestions.Suggestions(), ", ") + "? " + hint
		}
		result = problem("INVALID_STRATEGY", err.Error(), hint)
	case errors.Is(err, project.ErrStrategyConflict):
		result = problem("STRATEGY_EXISTS", err.Error(), "Use a new versioned ID for a different definition.")
	case errors.As(err, &screenplay):
		result = problem("INVALID_SCRIPT", screenplay.Error(), "Correct the indicated screenplay lines and run the script again.")
	case errors.Is(err, project.ErrSceneMissing):
		result = objectLookupProblem("SCENE_NOT_FOUND", err, "Use project.scenes to find active scenes.")
	case errors.Is(err, project.ErrVoiceMissing):
		result = objectLookupProblem("VOICE_NOT_FOUND", err, "Use project.voices to find the available voices.")
	case errors.Is(err, project.ErrCueMissing):
		result = objectLookupProblem("CUE_NOT_FOUND", err, "Use scene.script to find the available cues.")
	case errors.Is(err, project.ErrSceneID):
		result = problem("SCENE_ID", err.Error(), "Use a bare scene ID.")
	case errors.Is(err, project.ErrSceneConflict):
		result = problem("SCENE_EXISTS", err.Error(), "Choose an unused scene ID.")
	case errors.Is(err, project.ErrSceneRetired):
		result = problem("SCENE_RETIRED", err.Error(), "Restore the scene before editing it.")
	case errors.Is(err, project.ErrSceneActive):
		result = problem("SCENE_ACTIVE", err.Error(), "Only retired scenes can be restored.")
	case errors.Is(err, project.ErrSceneReason):
		result = problem("SCENE_REASON", err.Error(), "Supply a nonblank membership reason.")
	case errors.Is(err, project.ErrVoiceConflict):
		result = problem("VOICE_EXISTS", err.Error(), "Choose an unused voice ID.")
	case errors.Is(err, project.ErrVoiceID):
		result = problem("VOICE_ID", err.Error(), "Use a bare voice ID.")
	case errors.Is(err, project.ErrInvalidVoice):
		result = problem("INVALID_VOICE", err.Error(), "Supply a nonblank UTF-8 name and direction.")
	case errors.Is(err, project.ErrInvalidScene):
		result = problem("INVALID_SCENE", err.Error(), "Check the indicated scene or cue field.")
	case errors.Is(err, project.ErrInvalidTerm):
		result = problem("INVALID_TERM", err.Error(), "Supply a nonblank exact term without acting tags.")
	case errors.Is(err, project.ErrInvalidMark):
		result = problem("INVALID_MARK", err.Error(), "Choose a time or range within this take.")
	case errors.Is(err, project.ErrInvalidTranscript):
		result = problem("INVALID_TRANSCRIPT", err.Error(), "Supply a segments list with start_ms, end_ms and text.")
	case errors.Is(err, project.ErrTranscriptRange):
		result = problem("TRANSCRIPT_RANGE", err.Error(), "Supply ordered, non-overlapping segments within this take.")
	case errors.Is(err, project.ErrTimingCue):
		result = problem("TIMING_CUE", err.Error(), "Choose a sound and a line from the same scene.")
	case errors.Is(err, project.ErrTermSelector), errors.Is(err, project.ErrComparisonRange):
		result = problem("COMPARISON_RANGE", err.Error(), "Use active scene and line IDs with ranges on their selected performances.")
	case errors.Is(err, project.ErrInvalidReading):
		result = problem("INVALID_READING", err.Error(), "Supply nonblank spoken text without markup.")
	case errors.Is(err, project.ErrReadingBlocked):
		result = problem("READING_BLOCKED", err.Error(), "Place acting directions before or after the whole phrase.")
	case errors.Is(err, project.ErrPronunciationNote):
		result = problem("INVALID_PRONUNCIATION_NOTE", err.Error(), "Explain why the voice uses this reading.")
	case errors.Is(err, project.ErrRecordingJob):
		result = problem("INVALID_RECORDING_JOB", err.Error(), "Correct the cue or choose a compatible strategy.")
	case errors.Is(err, project.ErrIssueOverlap):
		result = problem("ISSUE_REMEDY_REQUIRED", err.Error(), "Apply a choice for each affected issue first.")
	case errors.Is(err, project.ErrInvalidIssue), errors.Is(err, project.ErrIssueID):
		result = problem("INVALID_ISSUE", err.Error(), "Supply a valid ID and cite retained scene audio.")
	case errors.Is(err, project.ErrIssueMissing):
		result = problem("ISSUE_NOT_FOUND", err.Error(), "Choose an ID from project.issues.")
	case errors.Is(err, project.ErrIssueRange):
		result = problem("ISSUE_RANGE", err.Error(), "Choose a range within the cited audio.")
	case errors.Is(err, project.ErrIssueConflict):
		result = problem("ISSUE_CONFLICT", err.Error(), "File a new report under a new ID.")
	case errors.Is(err, project.ErrIssueSupersession):
		result = problem("ISSUE_SUPERSESSION", err.Error(), "Choose a closed issue without a successor.")
	case errors.Is(err, project.ErrIssueVersion):
		result = problem("ISSUE_VERSION", err.Error(), "Read the current issue and make a new change.")
	case errors.Is(err, project.ErrIssueAuthority):
		result = problem("ISSUE_AUTHORITY", err.Error(), "Record the producer's choice with cue attest decision.")
	case errors.Is(err, project.ErrIssueClosed):
		result = problem("ISSUE_CLOSED", err.Error(), "Use a new report for additional evidence.")
	case errors.Is(err, project.ErrIssueRemedy), errors.Is(err, project.ErrIssueResolved):
		result = problem("ISSUE_REMEDY", err.Error(), "Read the offered and selected remedies on the issue.")
	case errors.Is(err, project.ErrVerificationRemedy), errors.Is(err, project.ErrVerificationOutcome), errors.Is(err, project.ErrVerificationResult), errors.Is(err, project.ErrVerificationEvidence):
		result = problem("ISSUE_VERIFICATION", err.Error(), "Check the committed result over the issue's check range and describe what you heard.")
	case errors.Is(err, project.ErrStaleDecision):
		result = problem("STALE_DECISION", err.Error(), "Review the current target and its decisions before reporting a decision.")
	case errors.Is(err, project.ErrDecisionReason):
		result = problem("REASON_REQUIRED", err.Error(), "Give this decision its own nonblank reason.")
	case errors.Is(err, project.ErrDecisionTarget), errors.Is(err, project.ErrDecisionEdits):
		result = problem("INVALID_DECISION_TARGET", err.Error(), "Choose one target that this change does not edit.")
	case errors.Is(err, project.ErrDecisionAction), errors.Is(err, project.ErrDecisionActor):
		result = problem("INVALID_DECISION", err.Error(), "See cue help attest decision or cue help project.decide for the accepted decisions.")
	case errors.Is(err, project.ErrApprovalBlocked):
		result = problem("APPROVAL_BLOCKED", err.Error(), "Complete the listed prerequisites before approving.")
	case errors.Is(err, project.ErrRunAuthority):
		result = problem("RUN_AUTHORITY_REQUIRED", err.Error(), "Obtain the producer's choice before changing the recorded scene.")
	case errors.Is(err, project.ErrFormat), project.IsCatalogBusy(err):
		result = catalogDiagnostic(err)
	case errors.As(err, &failure):
		result = problem("SCRIPT_ERROR", failure.Message, "Check the indicated Starlark operation and try again.")
	default:
		return catalogDiagnostic(err)
	}
	if errors.As(err, &domain) {
		result.Subject = domain.Subject
	}
	if errors.As(err, &input) {
		result.Subject = input.Subject
	}
	if errors.As(err, &failure) {
		result.Line, result.Operation = failure.Line, failure.Operation
		if result.Subject == "" {
			result.Subject = failure.Argument
		}
	}
	if result.Code == "LIMIT_EXCEEDED" {
		if errors.As(err, &masteringLimit) {
			result.Hint += " Use cue render program to master the whole program."
		} else if errors.As(err, &audioLimit) {
			result.Hint += " Use cue check " + audioLimit.Scene + " to verify selected recordings."
		}
	}
	return result
}

func objectLookupProblem(code string, err error, hint string) *diagnostic {
	var suggestions interface{ Suggestions() []string }
	if errors.As(err, &suggestions) && len(suggestions.Suggestions()) > 0 {
		hint = "Did you mean " + strings.Join(suggestions.Suggestions(), ", ") + "? " + hint
	}
	return problem(code, err.Error(), hint)
}

func limitDiagnostic(name string) *diagnostic {
	result := problem("LIMIT_EXCEEDED", fmt.Sprintf("The %s limit was exceeded.", name), "Use cue help limits to inspect the effective ceilings and reduce the input, work or output.")
	result.Limit = name
	return result
}
