package command

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const chargeUsage = "cue attest charge PART_OR_PROVIDER_ID MICROS --reason TEXT"

func attestCharge(root string, args []string, now time.Time) (any, *diagnostic) {
	if len(args) == 1 && helpFlag(args[0]) {
		page, _ := findHelp("attest charge")
		return page, nil
	}
	if len(args) != 4 || args[2] != "--reason" {
		return nil, usage("Use " + chargeUsage + ".")
	}
	prefix, id, found := strings.Cut(args[0], ":")
	if !found || id == "" || prefix != "part" && prefix != "openrouter" && prefix != "fal" {
		return nil, problem("INVALID_CHARGE_TARGET", "Supply part:ID, openrouter:GENERATION_ID or fal:REQUEST_ID.", "Use "+chargeUsage+".")
	}
	micros, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || micros < 0 {
		return nil, chargeDiagnostic(project.ErrSpendAmount)
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	reason := args[3]
	if prefix == "part" {
		report, err := p.AttestOrderCharge(args[0], micros, reason, now)
		if err != nil {
			return nil, chargeDiagnostic(err)
		}
		return report, nil
	}
	identity, report, err := p.RecordExternalCharge(project.ExternalCharge{Provider: prefix, GenerationID: id, ChargeMicros: micros, Reason: reason})
	if err != nil {
		return nil, chargeDiagnostic(err)
	}
	return struct {
		project.Identity
		project.ChargeReport
	}{identity, report}, nil
}

func chargeDiagnostic(err error) *diagnostic {
	switch {
	case errors.Is(err, project.ErrSpendAmount):
		return problem("INVALID_AMOUNT", err.Error(), "Supply a nonnegative integer amount in whole USD micros.")
	case errors.Is(err, project.ErrChargeReason):
		return problem("REASON_REQUIRED", err.Error(), "Supply a nonblank reason with --reason.")
	case errors.Is(err, project.ErrChargeConflict), errors.Is(err, project.ErrExternalConflict):
		return problem("CHARGE_CONFLICT", err.Error(), "Inspect the confirmed charge in the project budget or order.")
	case errors.Is(err, project.ErrChargeUseLookup), errors.Is(err, project.ErrChargeLookup):
		return problem("CHARGE_LOOKUP_REQUIRED", err.Error(), "Run cue sync to check the provider's billing record.")
	case errors.Is(err, project.ErrChargePending):
		return problem("CHARGE_PENDING", err.Error(), "Check cue submit for the part's outcome or wait for the response deadline.")
	case errors.Is(err, project.ErrChargeBelongsToJob):
		return problem("CHARGE_BELONGS_TO_PART", err.Error(), "Use the named part ID to reconcile this charge.")
	case errors.Is(err, project.ErrPartChargeMissing):
		return problem("PART_NOT_FOUND", err.Error(), "Use the ID of a part already submitted by this project.")
	case errors.Is(err, project.ErrExternalOrder):
		return problem("INVALID_CHARGE_TARGET", err.Error(), "Use "+chargeUsage+".")
	case errors.Is(err, project.ErrChargeRange):
		return orderDiagnostic(err)
	default:
		return recoveryDiagnostic(err)
	}
}
