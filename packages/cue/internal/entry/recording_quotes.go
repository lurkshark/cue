package entry

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func estimateRecordingsCommand(p *project.Project, override, ref string, now time.Time) (any, *commandError) {
	ctx := context.Background()
	view, err := p.Inspect(ctx)
	if err != nil {
		return nil, projectCommandError(err)
	}
	estimate, quotes, err := view.EstimateRecordings(strings.TrimPrefix(ref, project.ScenePrefix), now)
	view.Close()
	if err != nil {
		diagnostic := projectCommandError(err)
		if errors.Is(err, project.ErrScriptForecastRange) {
			diagnostic.Hint = "Shorten the priced recording jobs and rerun cue estimate SCENE."
		}
		return nil, diagnostic
	}
	if err := p.SaveRecordingQuotes(ctx, quotes); err != nil {
		return nil, projectCommandError(err)
	}
	next := scopedArgs(override, "status", estimate.Scene)
	if len(quotes) != 0 {
		next = scopedArgs(override, "show", quotes[0].Summary().Quote)
	}
	return struct {
		projectResult
		project.RecordingEstimate
	}{projectResult{view.Identity, next}, estimate}, nil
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
	if err := p.SaveRecordingQuotes(ctx, []project.RecordingQuote{quote}); err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		projectResult
		project.RecordingQuoteSummary
	}{projectResult{view.Identity, scopedArgs(override, "show", quote.Summary().Quote)}, quote.Summary()}, nil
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
	scene := project.ScenePrefix + quote.SceneID()
	summary := quote.Summary()
	request := quote.AuditionRequest()
	next := scopedArgs(override, "status", scene)
	if request != nil {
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
	}
	return struct {
		projectResult
		Scene string `json:"scene"`
		project.RecordingQuoteSummary
		Request *project.CompiledRequest `json:"request,omitempty"`
	}{projectResult{view.Identity, next}, scene, summary, request}, nil
}
