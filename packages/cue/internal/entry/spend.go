package entry

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	budgetUsage = "cue [--project DIR] budget [--set MICROS]"
	grantUsage  = "cue [--project DIR] grant QUOTE --reserve MICROS --expires UTC --reason TEXT [--ack-unknown-rate]"
)

var utcDeadline = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|\+00:00)$`)

func budgetCommand(p *project.Project, override string, args []string) (any, *commandError) {
	var identity project.Identity
	var budget project.SpendBudget
	var err error
	if len(args) == 0 {
		identity, budget, err = p.Budget()
	} else {
		limit, parseErr := strconv.ParseUint(args[1], 10, 63)
		if parseErr != nil {
			return nil, projectCommandError(project.ErrSpendAmount)
		}
		identity, budget, err = p.SetBudget(int64(limit))
	}
	if err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		projectResult
		project.SpendBudget
	}{projectResult{identity, scopedArgs(override, "jobs")}, budget}, nil
}

func grantCommand(override string, args []string, now func() time.Time) (any, *commandError) {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return nil, &commandError{Code: "USAGE", Message: "Grant requires a recording quote ID.", Hint: grantUsage}
	}
	quote := args[0]
	terms, diagnostic := parseGrantTerms(args[1:])
	if diagnostic != nil {
		return nil, diagnostic
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	identity, grant, err := p.IssueSpendGrant(quote, terms, now)
	if err != nil {
		return nil, projectCommandError(err)
	}
	return struct {
		projectResult
		project.SpendGrant
	}{projectResult{identity, scopedArgs(override, "budget")}, grant}, nil
}

func parseGrantTerms(args []string) (project.GrantTerms, *commandError) {
	invalid := func(message string) (project.GrantTerms, *commandError) {
		return project.GrantTerms{}, &commandError{Code: "USAGE", Message: message, Hint: grantUsage}
	}
	var terms project.GrantTerms
	var reserve, expires string
	values := map[string]*string{"--reserve": &reserve, "--expires": &expires, "--reason": &terms.Reason}
	seen := make(map[string]bool, len(values)+1)
	for len(args) > 0 {
		flag := args[0]
		args = args[1:]
		if seen[flag] {
			return invalid("Supply each grant flag once.")
		}
		seen[flag] = true
		if flag == "--ack-unknown-rate" {
			terms.AckUnknownRate = true
			continue
		}
		dest, known := values[flag]
		if !known || len(args) == 0 {
			return invalid("Supply the grant reservation, deadline, and reason.")
		}
		*dest, args = args[0], args[1:]
	}
	if !seen["--reserve"] || !seen["--expires"] || !seen["--reason"] {
		return invalid("Supply --reserve, --expires, and --reason to issue a grant.")
	}
	amount, err := strconv.ParseUint(reserve, 10, 63)
	if err != nil {
		return project.GrantTerms{}, projectCommandError(project.ErrSpendAmount)
	}
	terms.ReserveMicros = int64(amount)
	deadline, err := time.Parse(time.RFC3339Nano, expires)
	if err != nil || !utcDeadline.MatchString(expires) {
		return project.GrantTerms{}, &commandError{Code: "INVALID_GRANT_EXPIRY", Message: "Grant deadlines must use RFC 3339 UTC.", Hint: "Pass --expires with a future UTC timestamp such as 2030-01-01T12:00:00Z."}
	}
	terms.ExpiresAt = deadline
	return terms, nil
}

func spendJobsCommand(p *project.Project) (any, *commandError) {
	identity, jobs, external, err := p.SpendLedger(true)
	if err != nil {
		return nil, projectCommandError(err)
	}
	next := scopedArgs(p.RootPath(), "budget")
	if len(jobs) > 0 {
		next = scopedArgs(p.RootPath(), "show", jobs[0].Ref)
	}
	return struct {
		projectResult
		Jobs            []project.SpendAttempt   `json:"jobs"`
		ExternalCharges []project.ExternalCharge `json:"external_charges"`
	}{projectResult{identity, next}, jobs, external}, nil
}
