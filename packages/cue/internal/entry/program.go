package entry

import (
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func validProgramArgs(args []string) bool {
	if len(args) > 0 && args[0] == "--check" {
		args = args[1:]
	}
	return validProgramPath(args)
}

func validProgramPath(args []string) bool {
	return len(args) == 0 || len(args) == 1 && args[0] != "" && !strings.HasPrefix(args[0], "--")
}

func programCommand(p *project.Project, override string, args []string) (any, error) {
	check := len(args) > 0 && args[0] == "--check"
	if check {
		args = args[1:]
	}
	var plan *project.ProgramPlan
	if len(args) == 1 {
		explicit, err := project.ReadProgramPlan(args[0])
		if err != nil {
			return nil, err
		}
		plan = &explicit
	}
	if check {
		identity, manifest, err := p.CheckProgram(plan)
		return struct {
			projectResult
			project.ProgramManifest
		}{projectResult{identity, scopedArgs(override, append([]string{"program"}, args...)...)}, manifest}, err
	}
	identity, render, err := p.RenderProgram(plan)
	return programRenderResult(identity, render, override), err
}

func programRenderResult(identity project.Identity, render project.ProgramRender, override string) any {
	return struct {
		projectResult
		project.ProgramRender
		Guidance string `json:"guidance"`
	}{projectResult{identity, scopedArgs(override, "export", render.Ref, "<path>")}, render,
		"Replace <path> with a fresh WAV path to export the program master. Use the refs in chapter_artifacts to export individual chapters."}
}
