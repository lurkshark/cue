package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const openRouterBilling = "https://openrouter.ai/api/v1/generation"

func (c *Client) LookupCharge(ctx context.Context, generationID string) (int64, *Failure) {
	if !c.hasKeyFor(openRouter) {
		return 0, &Failure{Code: "OPENROUTER_AUTH_REQUIRED", Message: "OpenRouter billing requires an API key."}
	}
	ctx, cancel := context.WithTimeout(ctx, lookupDeadline)
	defer cancel()
	if ctx.Err() != nil {
		return 0, &Failure{Code: "OPENROUTER_BILLING_TIMEOUT", Message: "The OpenRouter billing deadline expired."}
	}
	if c.transport == nil {
		return 0, &Failure{Code: "OPENROUTER_BILLING_UNAVAILABLE", Message: "OpenRouter billing requires an HTTP transport."}
	}

	endpoint := openRouterBilling + "?" + url.Values{"id": {generationID}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, &Failure{Code: "OPENROUTER_BILLING_UNAVAILABLE", Message: "Cue could not prepare the billing request."}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.roundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	failure := func(code, message string) (int64, *Failure) {
		diagnostic := responseFailure(resp, code, message)
		diagnostic.Retryable = retryableBillingStatus(diagnostic.HTTPStatus)
		return 0, diagnostic
	}
	switch {
	case timedOut(ctx, err):
		return failure("OPENROUTER_BILLING_TIMEOUT", "The OpenRouter billing request timed out.")
	case err != nil || resp == nil:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not reach the OpenRouter billing endpoint.")
	case authRejected(resp.StatusCode):
		return failure("OPENROUTER_AUTH_REJECTED", "OpenRouter rejected billing authentication.")
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", fmt.Sprintf("The OpenRouter billing endpoint returned HTTP %d.", resp.StatusCode))
	case resp.Body == nil:
		return failure("OPENROUTER_INVALID_COST", "OpenRouter returned an empty billing response.")
	}
	body, err := readBoundedBody(ctx, resp, jsonBodyLimit)
	switch {
	case timedOut(ctx, err):
		return failure("OPENROUTER_BILLING_TIMEOUT", "Reading the OpenRouter billing response timed out.")
	case err == errBodyTooLarge:
		return failure("OPENROUTER_INVALID_COST", "The OpenRouter billing response exceeds 1 MiB.")
	case err != nil:
		return failure("OPENROUTER_BILLING_UNAVAILABLE", "Cue could not read the complete OpenRouter billing response.")
	}
	if resp.StatusCode == http.StatusNotFound {
		diagnostic := responseFailure(resp, "OPENROUTER_BILLING_UNAVAILABLE", "The OpenRouter billing endpoint returned HTTP 404.")
		diagnostic.Retryable = true
		diagnostic.NoUsableCost = true
		return 0, diagnostic
	}
	micros, diagnostic := parseCharge(body, generationID)
	if diagnostic != nil {
		diagnostic.HTTPStatus = resp.StatusCode
	}
	return micros, diagnostic
}

func parseCharge(body []byte, generationID string) (int64, *Failure) {
	invalid := func(message string, retryable, noUsableCost bool) (int64, *Failure) {
		return 0, &Failure{Code: "OPENROUTER_INVALID_COST", Message: message, Retryable: retryable, NoUsableCost: noUsableCost}
	}
	data, ok := decodeJSONObject(body, "")
	if !ok {
		return invalid("OpenRouter did not return a complete billing record.", false, false)
	}
	rawRecord := data["data"]
	if missingOrNull(rawRecord) {
		return invalid("OpenRouter did not return a billing record for this lookup.", false, true)
	}
	var record map[string]json.RawMessage
	if json.Unmarshal(rawRecord, &record) != nil {
		return invalid("OpenRouter did not return a complete billing record.", false, false)
	}
	id := jsonString(record["id"])
	if id == "" {
		return invalid("OpenRouter did not return a complete billing record.", false, false)
	}
	if id != generationID {
		return 0, &Failure{Code: "OPENROUTER_BILLING_ID_MISMATCH", Message: "The OpenRouter billing record identifies a different generation."}
	}
	rawCost := record["total_cost"]
	if missingOrNull(rawCost) {
		return invalid("OpenRouter has yet to report total_cost for this generation.", true, true)
	}
	var amount json.Number
	if json.Unmarshal(rawCost, &amount) != nil {
		return invalid("OpenRouter returned an invalid total_cost.", false, true)
	}
	micros, ok := decimalCostMicros(amount)
	if !ok {
		return invalid("OpenRouter returned an invalid or out-of-range total_cost.", false, true)
	}
	return micros, nil
}

func retryableBillingStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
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
		// Clamp past any useful shift, including when ParseInt saturates.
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
