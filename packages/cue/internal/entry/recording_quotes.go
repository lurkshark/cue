package entry

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func estimateRemainingCommand(override string, refs []string) (any, *commandError) {
	// Plan on a private snapshot even when the live catalog needs an upgrade.
	p, diagnostic := resolveProjectMarker(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	identity, plan, err := p.PlanRemainingRecordings(context.Background(), refs)
	if err != nil {
		diagnostic := projectCommandError(err)
		if errors.Is(err, project.ErrScriptForecastRange) {
			diagnostic.Hint = "Shorten the priced recording jobs or select fewer scenes for cue estimate --remaining."
		}
		return nil, diagnostic
	}
	return struct {
		projectResult
		project.RemainingRecordingPlan
	}{projectResult{identity, nextRemainingRecording(p.RootPath(), plan)}, plan}, nil
}

func nextRemainingRecording(root string, plan project.RemainingRecordingPlan) []string {
	var pending string
	for _, scene := range plan.Scenes {
		for _, row := range scene.Jobs {
			if row.Action == "record" {
				return scopedArgs(root, "estimate", scene.Scene)
			}
			if row.Action == "pending" && pending == "" {
				pending = row.Attempt
			}
		}
	}
	if pending != "" {
		return scopedArgs(root, "show", pending)
	}
	return scopedArgs(root, "next")
}

func estimateRecordingsCommand(p *project.Project, override, ref string, now time.Time, unknownRate bool) (any, *commandError) {
	ctx := context.Background()
	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, projectCommandError(err)
	}
	estimate, quotes, err := view.EstimateRecordings(strings.TrimPrefix(ref, project.ScenePrefix), now, unknownRate)
	if err != nil {
		view.Close()
		diagnostic := projectCommandError(err)
		if errors.Is(err, project.ErrScriptForecastRange) {
			diagnostic.Hint = "Shorten the priced recording jobs and rerun cue estimate SCENE."
		}
		return nil, diagnostic
	}
	checks, err := view.PronunciationChecks(estimate.Scene)
	view.Close()
	if err != nil {
		return nil, projectCommandError(err)
	}
	if err := p.SaveRecordingQuotes(ctx, quotes); err != nil {
		return nil, projectCommandError(err)
	}
	next := scopedArgs(override, "status", estimate.Scene)
	if len(quotes) != 0 {
		next = scopedArgs(override, "show", quotes[0].Summary().Quote)
	} else {
		for _, row := range estimate.Jobs {
			if row.Attempt != "" {
				next = scopedArgs(override, "show", row.Attempt)
				break
			}
		}
	}
	return struct {
		projectResult
		project.RecordingEstimate
		PronunciationChecks []project.PronunciationCheck `json:"pronunciation_checks"`
	}{projectResult{view.Identity, next}, estimate, checks}, nil
}

func castCommand(p *project.Project, override, scene, cue, direction string, now time.Time) (any, *commandError) {
	ctx := context.Background()
	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, projectCommandError(err)
	}
	id := strings.TrimPrefix(scene, project.ScenePrefix)
	request, err := view.CompileAudition(id, project.AuditionSource{Cue: cue, Direction: direction})
	if err != nil {
		view.Close()
		return nil, projectCommandError(err)
	}
	quote, err := view.PrepareRecordingQuote(id, request, project.CompileOptions{}, now)
	view.Close()
	if err != nil {
		return nil, projectCommandError(err)
	}
	return saveSampleQuote(p, ctx, view.Identity, override, quote)
}

func roleCastCommand(p *project.Project, override string, args []string, now time.Time) (any, *commandError) {
	ctx := context.Background()
	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, projectCommandError(err)
	}
	defer view.Close()
	voice := strings.TrimPrefix(args[0], project.VoicePrefix)
	if len(args) == 1 {
		return listRoleAuditions(view, p.RootPath(), voice)
	}
	var direction *string
	if len(args) == 5 {
		direction = &args[4]
	}
	request, err := view.CompileRoleAudition(voice, args[2], direction)
	if err != nil {
		return nil, projectCommandError(err)
	}
	quote, err := view.PrepareRecordingQuote("", request, project.CompileOptions{}, now)
	if err != nil {
		return nil, projectCommandError(err)
	}
	view.Close()
	return saveSampleQuote(p, ctx, view.Identity, override, quote)
}

func listRoleAuditions(view *project.Inspection, override, voice string) (any, *commandError) {
	auditions, err := view.RoleAuditions(voice)
	if err != nil {
		return nil, projectCommandError(err)
	}
	type row struct {
		project.RoleAudition
		NextArgs []string `json:"next_args"`
	}
	list := make([]row, 0, len(auditions))
	for _, audition := range auditions {
		next := scopedArgs(override, "show", audition.Job)
		if audition.Take != "" {
			next = scopedArgs(override, "listen", audition.Take)
		}
		list = append(list, row{audition, next})
	}
	return struct {
		projectResult
		Voice     string `json:"voice"`
		Auditions []row  `json:"auditions"`
	}{projectResult{view.Identity, scopedArgs(override, "cast", "--voice", voice, "--line", "<line>")}, voice, list}, nil
}

func testLineCommand(p *project.Project, override string, args []string, now time.Time) (any, *commandError) {
	ctx := context.Background()
	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, projectCommandError(err)
	}
	term := ""
	if len(args) == 5 {
		term = args[4]
	}
	quote, err := view.PrepareLineTest(strings.TrimPrefix(args[1], project.ScenePrefix), args[2], term, now)
	view.Close()
	if err != nil {
		return nil, projectCommandError(err)
	}
	return saveSampleQuote(p, ctx, view.Identity, override, quote)
}

func saveSampleQuote(p *project.Project, ctx context.Context, identity project.Identity, override string, quote project.RecordingQuote) (any, *commandError) {
	if err := p.SaveRecordingQuotes(ctx, []project.RecordingQuote{quote}); err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		projectResult
		project.RecordingQuoteSummary
	}{projectResult{identity, scopedArgs(override, "show", quote.Summary().Quote)}, quote.Summary()}, nil
}

func showRecordingQuoteCommand(p *project.Project, override, id string, now time.Time) (any, *commandError) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, projectCommandError(err)
	}
	defer view.Close()
	quote, err := view.InspectRecordingQuote(id, now)
	if err != nil {
		return nil, projectCommandError(err)
	}
	scene := quote.SceneRef()
	summary := quote.Summary()
	request, requestErr := p.QuoteReceiptRequest(quote)
	if requestErr != nil {
		if summary.Applicability == "applicable" {
			summary.Applicability = "stale"
		}
		summary.Guidance += " Restore the frozen reference WAV to inspect the full request."
	}
	next := scopedArgs(override, "status", scene)
	if summary.RoleAuditionText != nil {
		if summary.Applicability == "applicable" {
			next = scopedArgs(override, "import", "audition", "<audio-path>", "--quote", id, "--receipt", "<receipt-path>")
			summary.Guidance += " Once audio and its exact receipt are available, substitute their paths in next_args."
		} else {
			source := quote.AuditionSource()
			next = scopedArgs(override, "cast", "--voice", source.Voice, "--line", source.Canonical)
			if source.Direction != "" {
				next = append(next, "--direction", source.Direction)
			}
		}
	} else if quote.IsLineTest() {
		source := quote.AuditionSource()
		if summary.Applicability == "applicable" {
			next = scopedArgs(override, "import", "audition", "<audio-path>", "--quote", id, "--receipt", "<receipt-path>")
			summary.Guidance += " Once audio and its exact receipt are available, substitute their paths in next_args."
		} else {
			next = scopedArgs(override, "test-line", scene, source.Cue)
			if source.Term != "" {
				next = append(next, "--term", source.Term)
			}
		}
	} else if request != nil {
		if summary.Applicability == "applicable" {
			summary.Guidance += " Once audio and its exact receipt are available, substitute their paths in next_args."
			next = scopedArgs(override, "import", "audition", "<audio-path>", "--quote", id, "--receipt", "<receipt-path>")
		} else {
			source := quote.AuditionSource()
			direction := source.Direction
			if source.Voice != "" {
				voice, err := view.Voice(source.Voice)
				if err != nil && !errors.Is(err, project.ErrVoiceMissing) {
					return nil, projectCommandError(err)
				}
				direction = voice.Direction
			}
			if direction == "" {
				direction = "<direction>"
			}
			next = scopedArgs(override, "cast", scene, source.Cue, direction)
		}
	} else if summary.Applicability != "applicable" {
		next = scopedArgs(override, "estimate", scene)
		if summary.UnknownRate {
			next = append(next, "--unknown-rate")
		}
	}
	return struct {
		projectResult
		Scene string `json:"scene,omitempty"`
		project.RecordingQuoteSummary
		Request *project.CompiledRequest `json:"request,omitempty"`
	}{projectResult{view.Identity, next}, scene, summary, request}, nil
}
