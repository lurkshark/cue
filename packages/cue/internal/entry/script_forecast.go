package entry

import (
	"context"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func scriptForecastCommand(p *project.Project, override string) (any, *commandError) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, projectCommandError(err)
	}
	defer view.Close()
	forecast, err := view.ScriptForecast()
	if err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		projectResult
		project.ScriptForecast
	}{projectResult{view.Identity, scopedArgs(override, "next")}, forecast}, nil
}
