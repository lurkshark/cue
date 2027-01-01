package command

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	budgetUsage = "cue budget [MICROS]"
	grantUsage  = "cue grant ORDER --reserve MICROS --reason TEXT [--unpriced MICROS] [--expires TIME]"
)

func budgetCommand(root string, args []string) (any, *diagnostic) {
	if len(args) > 1 {
		return nil, usage("Use " + budgetUsage + ".")
	}
	var limit int64
	if len(args) == 1 {
		var err error
		limit, err = strconv.ParseInt(args[0], 10, 64)
		if err != nil || limit < 0 {
			return nil, problem("INVALID_AMOUNT", "The budget must be a nonnegative integer in whole USD micros.", "Use "+budgetUsage+".")
		}
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	var identity project.Identity
	var budget project.SpendBudget
	var err error
	if len(args) == 1 {
		identity, budget, err = p.SetBudget(limit)
	} else {
		identity, budget, err = p.Budget()
	}
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return struct {
		projectResult
		project.SpendBudget
	}{projectResult{identity, orderNextArgs(root, "eval", "project.orders")}, budget}, nil
}

func grantCommand(root string, args []string, now func() time.Time) (any, *diagnostic) {
	terms, issue := parseOrderGrant(args)
	if issue != nil {
		return nil, issue
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	identity, grant, err := p.IssueOrderGrant(args[0], terms, now)
	if err != nil {
		return nil, scriptDiagnostic(err)
	}
	return struct {
		projectResult
		project.OrderGrant
	}{projectResult{identity, orderNextArgs(root, "eval", "project.order("+strconv.Quote(grant.Order)+").summary()")}, grant}, nil
}

func orderNextArgs(root string, args ...string) []string {
	if root != "" {
		return append([]string{"--project", root}, args...)
	}
	return args
}

func parseOrderGrant(args []string) (project.OrderGrantTerms, *diagnostic) {
	var terms project.OrderGrantTerms
	instructions := "Use " + grantUsage + "."
	if len(args) == 0 || len(args)%2 == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return terms, usage(instructions)
	}
	flags := make(map[string]bool, 4)
	for i := 1; i < len(args); i += 2 {
		flag, value := args[i], args[i+1]
		if flags[flag] {
			return terms, usage("Supply " + flag + " once.")
		}
		flags[flag] = true
		switch flag {
		case "--reserve", "--unpriced":
			amount, err := strconv.ParseInt(value, 10, 64)
			if err != nil || amount < 0 || flag == "--unpriced" && amount == 0 {
				message := "--reserve requires a nonnegative integer in whole USD micros."
				if flag == "--unpriced" {
					message = "--unpriced requires a positive integer in whole USD micros."
				}
				return terms, problem("INVALID_AMOUNT", message, instructions)
			}
			if flag == "--reserve" {
				terms.ReserveMicros = amount
			} else {
				terms.UnpricedMicros = amount
			}
		case "--reason":
			terms.Reason = value
		case "--expires":
			deadline, err := time.Parse(time.RFC3339, value)
			if err != nil || deadline.IsZero() {
				return terms, problem("INVALID_DEADLINE", "--expires requires an RFC 3339 instant.", "Supply a future deadline, such as 2027-01-01T12:00:00Z.")
			}
			terms.ExpiresAt = deadline
		default:
			return terms, usage(instructions)
		}
	}
	if !flags["--reserve"] || !flags["--reason"] {
		return terms, usage(instructions)
	}
	return terms, nil
}

func orderDiagnostic(err error) *diagnostic {
	switch {
	case errors.Is(err, project.ErrOrderRequest), errors.Is(err, project.ErrOrderLabel):
		return problem("INVALID_ORDER", err.Error(), "Pass a list of usable requests from production.compile and an optional text label.")
	case errors.Is(err, project.ErrScriptForecastRange):
		return problem("ORDER_AMOUNT_RANGE", err.Error(), "Shorten the relevant requests or prepare orders with smaller totals.")
	case errors.Is(err, project.ErrOrderMissing):
		return problem("ORDER_NOT_FOUND", err.Error(), "Find orders in project.orders.")
	case errors.Is(err, project.ErrInheritedOrder):
		return problem("HISTORICAL_ORDER", err.Error(), "Prepare a new order here and obtain a new grant for it.")
	case errors.Is(err, project.ErrOrderExpired):
		return problem("ORDER_EXPIRED", err.Error(), "Prepare a new order with production.order in cue run.")
	case errors.Is(err, project.ErrOrderStale):
		return problem("ORDER_STALE", err.Error(), "Prepare a new order for the current recording requests.")
	case errors.Is(err, project.ErrOrderPermission):
		return problem("ORDER_PERMISSION_CHANGED", err.Error(), "Prepare a new order under the current generation permission.")
	case errors.Is(err, project.ErrGrantExpired):
		return problem("GRANT_EXPIRED", err.Error(), "Supply a future deadline.")
	case errors.Is(err, project.ErrGrantReason):
		return problem("REASON_REQUIRED", err.Error(), "Give the grant a nonblank reason.")
	case errors.Is(err, project.ErrGrantReservation):
		return problem("INSUFFICIENT_RESERVE", err.Error(), "Cover at least the estimated cost of all unsent parts and the amounts for parts without prices.")
	case errors.Is(err, project.ErrUnknownRate):
		return problem("UNPRICED_PART", err.Error(), "Give a positive amount in whole USD micros for each unpriced part using --unpriced.")
	case errors.Is(err, project.ErrBudgetUnavailable):
		return problem("BUDGET_UNAVAILABLE", err.Error(), "Use cue budget to check available funds.")
	case errors.Is(err, project.ErrUnreservedSpend):
		return problem("UNRESERVED_SPEND", err.Error(), "Resolve the unsettled provider cost before preparing an order.")
	case errors.Is(err, project.ErrChargeRange):
		return problem("SPEND_RANGE", err.Error(), "Check the confirmed charges recorded for the project.")
	}
	return nil
}
