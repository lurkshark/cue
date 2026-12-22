package entry

import (
	"errors"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const decideUsage = "cue [--project DIR] decide TARGET TOKEN approve|revise|note --reason TEXT --actor ACTOR"

func decide(p *project.Project, override string, args []string, now func() time.Time) (any, *commandError) {
	target, token, action := args[0], args[1], args[2]
	options := make(map[string]string, 2)
	for args = args[3:]; len(args) > 0; args = args[2:] {
		flag := args[0]
		_, repeated := options[flag]
		if len(args) < 2 || repeated || (flag != "--reason" && flag != "--actor") {
			return nil, &commandError{Code: "USAGE", Message: "Supply --reason and --actor once with their values.", Hint: "Use " + decideUsage + "."}
		}
		options[flag] = args[1]
	}

	identity, event, err := p.Decide(target, token, action, options["--actor"], options["--reason"], now)
	if err != nil {
		return nil, decisionError(target, err)
	}
	return struct {
		projectResult
		Decision project.DecisionEvent `json:"decision"`
	}{projectResult{identity, scopedArgs(override, "status")}, event}, nil
}

func decisionError(target string, err error) *commandError {
	diagnostic := &commandError{Message: err.Error(), Subject: target}
	switch {
	case errors.Is(err, project.ErrDecisionToken):
		diagnostic.Code = "STALE_DECISION_TOKEN"
		diagnostic.Hint = "Run cue status for a fresh token and review the current inputs and cue history for this target before retrying."
	case errors.Is(err, project.ErrDecisionActor):
		diagnostic.Code = "INVALID_DECISION_ACTOR"
		diagnostic.Hint = "Use --actor agent for your own decision or --actor producer to report the producer's choice."
	case errors.Is(err, project.ErrDecisionReason):
		diagnostic.Code = "DECISION_REASON_REQUIRED"
		diagnostic.Hint = "Use --reason TEXT to record a nonblank rationale."
	case errors.Is(err, project.ErrDecisionAction):
		diagnostic.Code = "INVALID_DECISION_ACTION"
		diagnostic.Hint = "Choose approve, revise, or note."
	case errors.Is(err, project.ErrApprovalBlocked):
		diagnostic.Code = "APPROVAL_BLOCKED"
		diagnostic.Hint = "Resolve the blockers in cue status and read the target's current token before approving."
	default:
		diagnostic = projectError(err)
		diagnostic.Subject = target
	}
	return diagnostic
}
