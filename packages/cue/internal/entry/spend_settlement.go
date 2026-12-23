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

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	syncCostUsage     = "cue [--project DIR] sync-cost JOB"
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
	if len(args) != 1 || !strings.HasPrefix(args[0], project.JobPrefix) {
		return nil, &commandError{Code: "USAGE", Message: "Sync-cost requires one provider job reference.", Hint: syncCostUsage}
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
		}{diagnostic, scopedArgs(override, "charge", ref, "<micros>", "--reason", "<verification reason>")}, diagnostic
	}
	key := openRouterKey(getenv)
	if key == "" {
		return nil, &commandError{Code: "OPENROUTER_AUTH_REQUIRED", Subject: ref, Message: "OpenRouter billing requires an API key.",
			Hint: "Set OPENROUTER_API_KEY in the environment and retry cue sync-cost " + ref + "."}
	}
	micros, diagnostic := fetchOpenRouterCost(transport, key, ref, generationID)
	if diagnostic != nil {
		return nil, diagnostic
	}
	identity, attempt, err = p.ConfirmOpenRouterCost(ref, generationID, micros)
	if err != nil {
		return nil, projectCommandError(err)
	}
	return providerJobResult(identity, attempt, next), nil
}

func fetchOpenRouterCost(transport http.RoundTripper, key, ref, generationID string) (int64, *commandError) {
	failure := func(code, message string) (int64, *commandError) {
		return 0, &commandError{Code: code, Message: message, Subject: ref,
			Hint: "Check the OpenRouter billing record and retry cue sync-cost " + ref + "."}
	}
	if transport == nil {
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "OpenRouter billing requires an HTTP transport.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), billingDeadline)
	defer cancel()
	endpoint := openRouterBilling + "?" + url.Values{"id": {generationID}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not prepare the billing request.")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	// A direct exchange keeps authentication on the configured endpoint.
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_BILLING_TIMEOUT", "The OpenRouter billing request timed out.")
	case err != nil || resp == nil:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not reach the OpenRouter billing endpoint.")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return 0, &commandError{Code: "OPENROUTER_AUTH_REJECTED", Subject: ref, Message: "OpenRouter rejected billing authentication.",
			Hint: "Check OPENROUTER_API_KEY and retry cue sync-cost " + ref + "."}
	case resp.StatusCode != http.StatusOK:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", fmt.Sprintf("The OpenRouter billing endpoint returned HTTP %d.", resp.StatusCode))
	case resp.Body == nil:
		return failure("OPENROUTER_INVALID_COST", "OpenRouter returned an empty billing response.")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, billingBodyLimit+1))
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failure("OPENROUTER_BILLING_TIMEOUT", "Reading the OpenRouter billing response timed out.")
	case len(body) > billingBodyLimit:
		return failure("OPENROUTER_INVALID_COST", "The OpenRouter billing response exceeds 1 MiB.")
	case err != nil || resp.ContentLength > 0 && int64(len(body)) != resp.ContentLength:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not read the complete OpenRouter billing response.")
	}
	var id string
	var amount json.Number
	data := map[string]json.RawMessage{"data": nil}
	record := map[string]json.RawMessage{"id": nil, "total_cost": nil}
	if !utf8.Valid(body) || !json.Valid(body) || !readBillingFields(body, data) ||
		!readBillingFields(data["data"], record) || json.Unmarshal(record["id"], &id) != nil || id == "" {
		return failure("OPENROUTER_INVALID_COST", "OpenRouter did not return a complete billing record.")
	}
	if id != generationID {
		return failure("OPENROUTER_BILLING_ID_MISMATCH", "The OpenRouter billing record identifies a different generation.")
	}
	if json.Unmarshal(record["total_cost"], &amount) != nil {
		return failure("OPENROUTER_INVALID_COST", "OpenRouter returned an invalid total_cost.")
	}
	micros, ok := decimalCostMicros(amount)
	if !ok {
		return failure("OPENROUTER_INVALID_COST", "OpenRouter returned an invalid or out-of-range total_cost.")
	}
	return micros, nil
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
