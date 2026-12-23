package entry

import "github.com/lurkshark/cue/packages/cue/internal/project"

func storage(p *project.Project, args []string) (any, *commandError) {
	if len(args) < 2 {
		report, err := p.Storage(len(args) == 1)
		if err != nil {
			return nil, projectCommandError(err)
		}
		return report, nil
	}
	id, err := p.ExportStorage(args[1], args[3])
	if err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		project.Identity
		Object string `json:"object"`
		Path   string `json:"path"`
	}{id, args[1], args[3]}, nil
}
