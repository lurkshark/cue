package entry

import (
	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func validAudit(args []string) bool {
	return (len(args) == 3 || len(args) == 4 && args[3] == "--cold") && args[1] == "program" && args[2] == "--audit"
}

func auditProgram(p *project.Project, cold bool) (any, *commandError) {
	identity, report, err := p.AuditDelivery(cold)
	if err != nil {
		return nil, projectError(err)
	}
	root := p.RootPath()
	next := scopedArgs(root, "next")
	billing := make(map[string][]string)
	for _, job := range report.Billing.Jobs {
		if job.ChargeMicros == nil {
			billing[job.Ref] = cliargs.BillingNextArgs(root, job.SpendAttempt)
		}
	}
	var diagnostic *commandError
	for i := range report.Findings {
		f := &report.Findings[i]
		switch f.Code {
		case "OUTSTANDING_HOLD":
			f.NextArgs = billing[f.Target]
			continue
		case "STALE_APPROVAL":
			f.NextArgs = scopedArgs(root, "history", f.Target)
			continue
		case "ALTERED_SOURCE":
			f.NextArgs = scopedArgs(root, "status")
		default:
			f.NextArgs = scopedArgs(root, "show", "program")
		}
		if diagnostic == nil {
			next = f.NextArgs
			diagnostic = &commandError{Code: f.Code, Subject: f.Target, Message: "The saved delivery needs attention. See findings for affected targets.", Hint: f.Hint}
		}
	}
	return struct {
		projectResult
		project.DeliveryAudit
		Error *commandError `json:"error,omitempty"`
	}{projectResult{identity, next}, report, diagnostic}, diagnostic
}
