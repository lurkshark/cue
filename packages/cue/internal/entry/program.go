package entry

import (
	"strconv"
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

func parseProgramMasterArgs(args []string) ([]string, project.MasterProfile, *commandError) {
	var profile project.MasterProfile
	flags := map[string]string{
		"--gain-db": "gain_db", "--peak-limit": "peak_limit_dbfs",
		"--loudness": "loudness_lufs", "--true-peak": "true_peak_dbtp",
	}
	var plan []string
	for len(args) != 0 {
		arg := args[0]
		args = args[1:]
		if !strings.HasPrefix(arg, "--") {
			if len(plan) != 0 || arg == "" {
				return nil, profile, usageError()
			}
			plan = []string{arg}
			continue
		}
		setting, known := flags[arg]
		if !known || len(args) == 0 || strings.HasPrefix(args[0], "--") {
			return nil, profile, usageError()
		}
		value, err := strconv.ParseFloat(args[0], 64)
		if err != nil {
			return nil, profile, projectCommandError(project.InvalidMasterProfile(arg + " requires a finite number in decibels"))
		}
		if err := profile.Set(setting, value); err != nil {
			return nil, profile, projectCommandError(err)
		}
		delete(flags, arg)
		args = args[1:]
	}
	return plan, profile, nil
}

func programCommand(p *project.Project, override string, args []string, check bool, getenv func(string) string) (any, *commandError) {
	paths, profile, diagnostic := parseProgramMasterArgs(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	var plan *project.ProgramPlan
	if len(paths) == 1 {
		explicit, err := project.ReadProgramPlan(paths[0])
		if err != nil {
			diagnostic := projectCommandError(err)
			diagnostic.Hint = "A JSON program plan accepts only gap_ms and gap_before_ms. For scene levels, fades, music, and other mix edits, see cue help assemble."
			return nil, diagnostic
		}
		plan = &explicit
	}
	cache := project.ProgramCacheOptions{
		Bypass:          getenv("CUE_NO_CACHE") == "1",
		RendererVersion: getenv("CUE_RENDERER_VERSION"),
	}
	if check {
		identity, manifest, stats, err := p.CheckProgram(plan, profile, cache)
		if err != nil {
			return nil, projectCommandError(err)
		}
		next := scopedArgs(override, append([]string{"render", "program"}, args...)...)
		return struct {
			projectResult
			project.ProgramManifest
			Cache project.ProgramCacheStats `json:"cache"`
		}{projectResult{identity, next}, manifest, stats}, nil
	}
	identity, render, stats, err := p.RenderProgram(plan, profile, cache)
	if err != nil {
		return nil, projectCommandError(err)
	}
	return programRenderResult(identity, render, override, &stats), nil
}

func programRenderResult(identity project.Identity, render project.ProgramRender, override string, cache *project.ProgramCacheStats) any {
	return struct {
		projectResult
		project.ProgramRender
		Cache    *project.ProgramCacheStats `json:"cache,omitempty"`
		Guidance string                     `json:"guidance"`
	}{projectResult{identity, scopedArgs(override, "export", render.Ref, "<path>")}, render, cache,
		"Replace <path> with a fresh WAV path to export the program master. Use the refs in chapter_artifacts to export individual chapters."}
}

func deliveryResult(identity project.Identity, delivery project.Delivery, override string) any {
	return struct {
		projectResult
		project.Delivery
	}{projectResult{identity, scopedArgs(override, "history")}, delivery}
}
