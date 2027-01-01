package command

import (
	"context"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const exportUsage = "cue export REF PATH [--scene ID | --stem NAME]"

func exportCommand(root string, args []string) (any, *diagnostic) {
	if len(args) != 2 && len(args) != 4 || args[0] == "" || args[1] == "" {
		return nil, usage("Use " + exportUsage + ".")
	}
	ref, path := args[0], args[1]
	var scene, stem string
	if len(args) == 4 {
		if !strings.HasPrefix(ref, project.RenderPrefix) || args[3] == "" || strings.HasPrefix(args[3], "--") {
			return nil, usage("Select one chapter or stem from a saved render.")
		}
		switch args[2] {
		case "--scene":
			scene = args[3]
		case "--stem":
			stem = args[3]
		default:
			return nil, usage("Use " + exportUsage + ".")
		}
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	result, err := p.Export(context.Background(), ref, path, scene, stem)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	next := []string{"help", "deliver"}
	if strings.HasPrefix(ref, project.RequestPrefix) {
		next = []string{"help", "plan-recordings"}
	} else if result.Format == "wav" || result.Format == "mp3" {
		next = []string{"listen", result.Path}
	}
	if root != "" {
		next = append([]string{"--project", root}, next...)
	}
	return struct {
		project.ExportResult
		NextArgs []string `json:"next_args"`
	}{result, next}, nil
}
