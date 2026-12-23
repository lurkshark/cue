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

func showRecordingQuoteCommand(p *project.Project, override, id string, now time.Time) (any, *commandError) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, projectCommandError(err)
	}
	defer view.Close()
	sceneID, summary, err := view.InspectRecordingQuote(id, now)
	if err != nil {
		return nil, projectCommandError(err)
	}
	scene := project.ScenePrefix + sceneID
	next := scopedArgs(override, "status", scene)
	if summary.Applicability != "applicable" {
		next = scopedArgs(override, "estimate", scene)
	}
	return struct {
		projectResult
		Scene string `json:"scene"`
		project.RecordingQuoteSummary
	}{projectResult{view.Identity, next}, scene, summary}, nil
}
