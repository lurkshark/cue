package entry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	syncCostUsage     = "cue [--project DIR] sync-cost JOB"
	syncPendingUsage  = "cue [--project DIR] sync-cost --pending [--wait SECONDS]"
	chargeUsage       = "cue [--project DIR] charge JOB MICROS --reason TEXT"
	openRouterBilling = "https://openrouter.ai/api/v1/generation"
	billingDeadline   = 5 * time.Second
	billingBodyLimit  = 1 << 20
)

func chargeCommand(p *project.Project, override string, args []string) (any, *commandError) {
	micros, err := strconv.ParseUint(args[1], 10, 63)
	if err != nil {
		return nil, projectCommandError(project.ErrSpendAmount)
	}
	identity, attempt, err := p.ChargeSpendAttempt(args[0], int64(micros), args[3])
	if err != nil {
		return nil, projectCommandError(err)
	}
	return providerJobResult(identity, attempt, scopedArgs(override, "budget")), nil
}

func syncCostCommand(override string, args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	if len(args) != 0 && args[0] == "--pending" {
		return syncPendingCommand(override, args[1:], getenv, transport)
	}
	if len(args) != 1 || !strings.HasPrefix(args[0], project.JobPrefix) {
		return nil, &commandError{Code: "USAGE", Message: "Supply one provider job reference or --pending.", Hint: syncCostUsage + " or " + syncPendingUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	ref := args[0]
	identity, attempt, err := p.ShowSpendAttempt(ref)
	if err != nil {
		return nil, projectCommandError(err)
	}
	next := scopedArgs(override, "budget")
	if attempt.ChargeMicros != nil {
		return providerJobResult(identity, attempt, next), nil
	}
	generationID := attempt.BillingGenerationID()
	if generationID == "" {
		diagnostic := &commandError{
			Code: "MANUAL_CHARGE_REQUIRED", Subject: ref,
			Message: "This job has no OpenRouter generation ID for billing lookup.",
			Hint:    "Verify the provider's actual charge in whole USD micros, then run cue charge " + ref + " MICROS --reason TEXT.",
		}
		return struct {
			Error    *commandError `json:"error"`
			NextArgs []string      `json:"next_args"`
		}{diagnostic, cliargs.BillingNextArgs(override, attempt)}, diagnostic
	}
	ctx, cancel := context.WithTimeout(context.Background(), billingDeadline)
	defer cancel()
	identity, attempt, _, failure := reconcileOpenRouterCost(ctx, p, transport, openRouterKey(getenv), ref, generationID)
	if failure != nil {
		return nil, failure.commandError
	}
	return providerJobResult(identity, attempt, next), nil
}

type billingLookupError struct {
	*commandError
	retryable    bool
	noUsableCost bool
}

func reconcileOpenRouterCost(ctx context.Context, p *project.Project, transport http.RoundTripper, key, ref, generationID string) (project.Identity, project.SpendAttempt, bool, *billingLookupError) {
	micros, failure := fetchOpenRouterCost(ctx, transport, key, ref, generationID)
	if failure != nil {
		if err := p.RecordOpenRouterLookupFailure(ref, generationID, failure.noUsableCost); err != nil {
			return project.Identity{}, project.SpendAttempt{}, false, &billingLookupError{commandError: projectCommandError(err)}
		}
		return project.Identity{}, project.SpendAttempt{}, false, failure
	}
	identity, attempt, recorded, err := p.ConfirmOpenRouterCost(ref, generationID, micros)
	if err != nil {
		return project.Identity{}, project.SpendAttempt{}, false, &billingLookupError{commandError: projectCommandError(err)}
	}
	return identity, attempt, recorded, nil
}

func fetchOpenRouterCost(ctx context.Context, transport http.RoundTripper, key, ref, generationID string) (int64, *billingLookupError) {
	retryHint := "Check the OpenRouter billing record and retry cue sync-cost " + ref + "."
	failure := func(code, message string, retryable bool) (int64, *billingLookupError) {
		return 0, &billingLookupError{
			commandError: &commandError{Code: code, Message: message, Subject: ref, Hint: retryHint},
			retryable:    retryable,
		}
	}
	noCost := func(code, message string, retryable bool) (int64, *billingLookupError) {
		_, outcome := failure(code, message, retryable)
		outcome.noUsableCost = true
		outcome.Hint += " If you can independently verify the actual charge, run cue charge " + ref + " MICROS --reason TEXT."
		return 0, outcome
	}
	if ctx.Err() != nil {
		return failure("OPENROUTER_BILLING_TIMEOUT", "The OpenRouter billing deadline expired.", false)
	}
	if key == "" {
		return 0, &billingLookupError{commandError: &commandError{
			Code: "OPENROUTER_AUTH_REQUIRED", Subject: ref, Message: "OpenRouter billing requires an API key.",
			Hint: "Set OPENROUTER_API_KEY in the environment and retry cue sync-cost " + ref + ".",
		}}
	}
	if transport == nil {
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "OpenRouter billing requires an HTTP transport.", false)
	}
	endpoint := openRouterBilling + "?" + url.Values{"id": {generationID}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not prepare the billing request.", false)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	// A direct exchange keeps authentication on the configured endpoint.
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_BILLING_TIMEOUT", "The OpenRouter billing request timed out.", false)
	case err != nil || resp == nil:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not reach the OpenRouter billing endpoint.", false)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return 0, &billingLookupError{commandError: &commandError{
			Code: "OPENROUTER_AUTH_REJECTED", Subject: ref, Message: "OpenRouter rejected billing authentication.",
			Hint: "Check OPENROUTER_API_KEY and retry cue sync-cost " + ref + ".",
		}}
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", fmt.Sprintf("The OpenRouter billing endpoint returned HTTP %d.", resp.StatusCode), retryableBillingStatus(resp.StatusCode))
	case resp.Body == nil:
		return failure("OPENROUTER_INVALID_COST", "OpenRouter returned an empty billing response.", false)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, billingBodyLimit+1))
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_BILLING_TIMEOUT", "Reading the OpenRouter billing response timed out.", false)
	case len(body) > billingBodyLimit:
		return failure("OPENROUTER_INVALID_COST", "The OpenRouter billing response exceeds 1 MiB.", false)
	case err != nil || resp.ContentLength > 0 && int64(len(body)) != resp.ContentLength:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not read the complete OpenRouter billing response.", false)
	}
	if resp.StatusCode == http.StatusNotFound {
		return noCost("OPENROUTER_BILLING_UNAVAILABLE", "The OpenRouter billing endpoint returned HTTP 404.", true)
	}
	var id string
	var amount json.Number
	data := map[string]json.RawMessage{"data": nil}
	record := map[string]json.RawMessage{"id": nil, "total_cost": nil}
	if !utf8.Valid(body) || !json.Valid(body) || !readBillingFields(body, data) {
		return failure("OPENROUTER_INVALID_COST", "OpenRouter did not return a complete billing record.", false)
	}
	if len(data["data"]) == 0 || bytes.Equal(data["data"], []byte("null")) {
		return noCost("OPENROUTER_INVALID_COST", "OpenRouter did not return a billing record for this lookup.", false)
	}
	if !readBillingFields(data["data"], record) || json.Unmarshal(record["id"], &id) != nil || id == "" {
		return failure("OPENROUTER_INVALID_COST", "OpenRouter did not return a complete billing record.", false)
	}
	if id != generationID {
		return failure("OPENROUTER_BILLING_ID_MISMATCH", "The OpenRouter billing record identifies a different generation.", false)
	}
	if len(record["total_cost"]) == 0 || bytes.Equal(record["total_cost"], []byte("null")) {
		return noCost("OPENROUTER_INVALID_COST", "OpenRouter has yet to report total_cost for this generation.", true)
	}
	if json.Unmarshal(record["total_cost"], &amount) != nil {
		return noCost("OPENROUTER_INVALID_COST", "OpenRouter returned an invalid total_cost.", false)
	}
	micros, ok := decimalCostMicros(amount)
	if !ok {
		return noCost("OPENROUTER_INVALID_COST", "OpenRouter returned an invalid or out-of-range total_cost.", false)
	}
	return micros, nil
}

func retryableBillingStatus(status int) bool {
	switch status {
	case http.StatusNotFound, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// readBillingFields collects exact fields from a validated JSON object and
// rejects repeated billing fields even if their values happen to agree.
func readBillingFields(body []byte, fields map[string]json.RawMessage) bool {
	decoder := json.NewDecoder(bytes.NewReader(body))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	var value json.RawMessage
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil || decoder.Decode(&value) != nil {
			return false
		}
		field := key.(string)
		if previous, relevant := fields[field]; relevant {
			if previous != nil {
				return false
			}
			fields[field] = bytes.Clone(value)
		}
	}
	return true
}

// decimalCostMicros shifts the validated decimal point six places, then
// rounds up if any discarded digit is nonzero.
func decimalCostMicros(amount json.Number) (int64, bool) {
	digits := amount.String()
	if digits == "" || digits[0] == '-' {
		return 0, false
	}
	var exponent int64
	if i := strings.IndexAny(digits, "eE"); i >= 0 {
		// JSON has validated the exponent's syntax. Clamp its magnitude
		// past any useful shift, including when ParseInt saturates.
		bound := int64(len(digits)) + 32
		exponent, _ = strconv.ParseInt(digits[i+1:], 10, 64)
		exponent = min(bound, max(-bound, exponent))
		digits = digits[:i]
	}
	whole, fraction, _ := strings.Cut(digits, ".")
	digits = strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, true
	}
	places := int64(len(digits)-len(fraction)) + exponent + 6
	if places <= 0 {
		return 1, true
	}
	const maxInt64Digits = 19
	if places > maxInt64Digits {
		return 0, false
	}
	split := min(len(digits), int(places))
	integer := digits[:split] + strings.Repeat("0", int(places)-split)
	micros, err := strconv.ParseInt(integer, 10, 64)
	if err != nil {
		return 0, false
	}
	if strings.Trim(digits[split:], "0") != "" {
		if micros == math.MaxInt64 {
			return 0, false
		}
		micros++
	}
	return micros, true
}
