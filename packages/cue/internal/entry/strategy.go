package entry

import (
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func strategyCommand(override, ref string) (any, *commandError) {
	p, diagnostic := resolveProject(override)
	if diagnostic != nil && (override != "" || diagnostic.Code != "NO_PROJECT") {
		return nil, diagnostic
	}
	if p != nil {
		defer p.Close()
	}
	if ref == "" {
		identity, options, err := p.Strategies()
		if err != nil {
			return nil, projectCommandError(err)
		}
		return struct {
			*project.Identity
			Strategies []project.StrategySummary `json:"strategies"`
			NextArgs   []string                  `json:"next_args"`
		}{strategyIdentity(identity), options, scopedArgs(override, "show", options[0].Ref)}, nil
	}
	identity, strategy, err := p.ShowStrategy(strings.TrimPrefix(ref, project.StrategyPrefix))
	if err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		*project.Identity
		project.Strategy
		NextArgs []string `json:"next_args"`
	}{strategyIdentity(identity), strategy, scopedArgs(override, "strategies")}, nil
}

func strategyIdentity(identity project.Identity) *project.Identity {
	if identity.Project == "" {
		return nil
	}
	return &identity
}
