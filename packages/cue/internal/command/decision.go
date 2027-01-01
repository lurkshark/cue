package command

import (
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func attestDecision(root string, args []string, now time.Time) (any, *diagnostic) {
	if len(args) == 1 && helpFlag(args[0]) {
		page, _ := findHelp("attest decision")
		return page, nil
	}
	if len(args) < 2 || len(args)%2 != 0 || args[0] == "" || args[1] == "" {
		return nil, usage("Use " + decisionUsage + ".")
	}
	flags := make(map[string]string)
	for i := 2; i < len(args); i += 2 {
		switch args[i] {
		case "--reason", "--revision":
			if _, duplicate := flags[args[i]]; duplicate {
				return nil, usage("Supply " + args[i] + " only once.")
			}
			flags[args[i]] = args[i+1]
		default:
			return nil, usage("Use " + decisionUsage + ".")
		}
	}
	if revision, supplied := flags["--revision"]; supplied && revision == "" {
		return nil, usage("Supply a project revision after --revision.")
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	id, event, err := p.AttestDecision(args[0], args[1], flags["--reason"], flags["--revision"], now)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	next := []string{"eval", "project.decisions"}
	if args[0] == "policy" {
		next = []string{"next"}
	} else if strings.HasPrefix(args[0], project.IssuePrefix) {
		next = []string{"eval", "project.issue(" + quote(strings.TrimPrefix(args[0], project.IssuePrefix)) + ")"}
	} else if args[1] == "choose" {
		next = []string{"apply", args[0], "--reason", "TEXT"}
	}
	if root != "" {
		next = append([]string{"--project", root}, next...)
	}
	return struct {
		project.Identity
		Decision project.DecisionEvent `json:"decision"`
		NextArgs []string              `json:"next_args"`
	}{id, event, next}, nil
}
