package entry

import (
	"context"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func compileCommand(p *project.Project, override string, args []string) (any, *commandError) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return nil, projectCommandError(err)
	}
	defer view.Close()
	id := strings.TrimPrefix(args[1], project.ScenePrefix)
	result := projectResult{view.Identity, scopedArgs(override, "next")}
	if args[0] == "compile" {
		path := args[len(args)-1]
		var jobs []project.RequestSummary
		if args[2] == "--wire" {
			jobs, err = view.ExportWire(args[1], path)
		} else {
			jobs, err = view.ExportCompiledScene(id, path)
		}
		if err != nil {
			return nil, projectCommandError(err)
		}
		return struct {
			projectResult
			Path string                   `json:"path"`
			Jobs []project.RequestSummary `json:"jobs"`
		}{result, path, jobs}, nil
	}
	if args[0] == "plan" {
		jobs, err := view.PlanRecordings(id)
		if err != nil {
			return nil, projectCommandError(err)
		}
		result.NextArgs = scopedArgs(override, "prompts", args[1])
		return struct {
			projectResult
			Jobs []project.PlannedRecording `json:"jobs"`
		}{result, jobs}, nil
	}
	requests, err := view.CompileScene(id, project.CompileOptions{})
	if err != nil {
		return nil, projectCommandError(err)
	}
	prompts := make([]project.RequestPrompt, 0, len(requests))
	for _, request := range requests {
		prompts = append(prompts, request.PromptView())
	}
	return struct {
		projectResult
		Jobs []project.RequestPrompt `json:"jobs"`
	}{result, prompts}, nil
}
