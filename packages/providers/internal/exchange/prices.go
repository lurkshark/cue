package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	openRouterPriceURL = "https://openrouter.ai/api/v1/models?output_modalities=speech"
	falPriceURL        = "https://api.fal.ai/v1/models/pricing"
)

func (c *Client) LookupPrices(ctx context.Context) ([]Rate, *Failure) {
	var endpoint, auth string
	switch c.provider {
	case openRouter:
		endpoint = openRouterPriceURL
	case fal:
		if !c.hasKeyFor(fal) {
			return nil, &Failure{Code: "PROVIDER_PRICE_AUTH_REQUIRED", Message: "fal pricing requires an API key."}
		}
		endpoint = falPriceURL + "?" + url.Values{"endpoint_id": {FalSeedModel}}.Encode()
		auth = "Key " + c.key
	default:
		return nil, &Failure{Code: "PROVIDER_PRICE_UNAVAILABLE", Message: "Pricing requires a supported provider."}
	}
	if c.transport == nil {
		return nil, &Failure{Code: "PROVIDER_PRICE_UNAVAILABLE", Message: "Pricing requires an HTTP transport."}
	}

	ctx, cancel := context.WithTimeout(ctx, lookupDeadline)
	defer cancel()
	body, failure := c.fetchPriceCatalog(ctx, endpoint, auth)
	if failure != nil {
		return nil, failure
	}
	var rates []Rate
	if c.provider == fal {
		rates, failure = falRates(body)
	} else {
		rates, failure = openRouterRates(body)
	}
	if failure != nil {
		failure.HTTPStatus = http.StatusOK
	}
	return rates, failure
}

func (c *Client) fetchPriceCatalog(ctx context.Context, endpoint, auth string) ([]byte, *Failure) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, &Failure{Code: "PROVIDER_PRICE_UNAVAILABLE", Message: "Cue could not prepare the pricing request."}
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.roundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	failure := func(code, message string) ([]byte, *Failure) {
		return nil, responseFailure(resp, code, message)
	}
	switch {
	case timedOut(ctx, err):
		return failure("PROVIDER_PRICE_TIMEOUT", "The pricing request timed out.")
	case err != nil || resp == nil:
		return failure("PROVIDER_PRICE_UNAVAILABLE", "Cue could not reach the pricing endpoint.")
	case redirect(resp.StatusCode):
		return failure("PROVIDER_PRICE_REDIRECT", "The pricing endpoint returned a redirect.")
	case c.provider == fal && authRejected(resp.StatusCode):
		return failure("PROVIDER_PRICE_AUTH_REQUIRED", "fal rejected pricing authentication.")
	case resp.StatusCode != http.StatusOK:
		return failure("PROVIDER_PRICE_UNAVAILABLE", fmt.Sprintf("The pricing endpoint returned HTTP %d.", resp.StatusCode))
	case resp.Body == nil:
		return failure("INVALID_PROVIDER_PRICES", "The pricing endpoint returned an empty response.")
	}
	body, err := readBoundedBody(ctx, resp, jsonBodyLimit)
	switch {
	case timedOut(ctx, err):
		return failure("PROVIDER_PRICE_TIMEOUT", "Reading the pricing response timed out.")
	case err == errBodyTooLarge:
		_, diagnostic := failure("PROVIDER_PRICE_TOO_LARGE", "The pricing response exceeds the 1 MiB limit.")
		diagnostic.Hint = "Check the size of the provider's pricing catalog before retrying."
		return nil, diagnostic
	case err != nil:
		return failure("PROVIDER_PRICE_UNAVAILABLE", "Cue could not read the pricing response.")
	}
	return body, nil
}

func openRouterRates(body []byte) ([]Rate, *Failure) {
	var catalog struct {
		Data []struct {
			ID      string                     `json:"id"`
			Pricing map[string]json.RawMessage `json:"pricing"`
		} `json:"data"`
	}
	if !uniqueJSON(body) || json.Unmarshal(body, &catalog) != nil || catalog.Data == nil {
		return nil, invalidPriceCatalog()
	}
	rates := make([]Rate, 0, 2)
	var missing *Failure
	for _, expected := range []struct{ model, field, unit string }{
		{OpenRouterSeedModel, "completion", "second"},
		{OpenRouterDramaModel, "prompt", "character"},
	} {
		matches := 0
		var amount json.RawMessage
		for _, entry := range catalog.Data {
			if entry.ID == expected.model {
				matches++
				amount = entry.Pricing[expected.field]
			}
		}
		if failure := priceMatchError(openRouter, expected.model, matches); failure != nil {
			if matches > 1 {
				return nil, failure
			}
			if missing == nil {
				missing = failure
			}
			continue
		}
		price, valid := parseUnitPrice(amount)
		if !valid {
			return nil, catalogFailure("The catalog has an invalid pricing."+expected.field+" amount for "+expected.model+".", "Check that the model lists a finite nonnegative USD price per "+expected.unit+".")
		}
		rates = append(rates, Rate{Model: expected.model, Currency: "USD", Unit: expected.unit, UnitPrice: price})
	}
	if missing != nil {
		return nil, missing
	}
	return rates, nil
}

func falRates(body []byte) ([]Rate, *Failure) {
	type entry struct {
		EndpointID string          `json:"endpoint_id"`
		UnitPrice  json.RawMessage `json:"unit_price"`
		Unit       string          `json:"unit"`
		Currency   string          `json:"currency"`
	}
	var catalog struct {
		Prices []entry `json:"prices"`
	}
	if !uniqueJSON(body) || json.Unmarshal(body, &catalog) != nil || catalog.Prices == nil {
		return nil, invalidPriceCatalog()
	}
	matches := 0
	var match entry
	for _, entry := range catalog.Prices {
		if entry.EndpointID == FalSeedModel {
			matches++
			match = entry
		}
	}
	if failure := priceMatchError(fal, FalSeedModel, matches); failure != nil {
		return nil, failure
	}
	if match.Currency != "USD" {
		return nil, catalogFailure("The fal catalog has an unsupported currency for "+FalSeedModel+".", "Check that the endpoint lists a USD price.")
	}
	if match.Unit != "second" && match.Unit != "minute" {
		return nil, catalogFailure("The fal catalog has an unsupported billing unit for "+FalSeedModel+".", "Check that the endpoint bills per second or minute.")
	}
	price, valid := parseUnitPrice(match.UnitPrice)
	if !valid {
		return nil, catalogFailure("The fal catalog has an invalid unit_price for "+FalSeedModel+".", "Check that the endpoint lists a finite nonnegative USD price.")
	}
	return []Rate{{Model: FalSeedModel, Currency: match.Currency, Unit: match.Unit, UnitPrice: price}}, nil
}

func parseUnitPrice(raw json.RawMessage) (json.Number, bool) {
	var amount json.Number
	err := json.Unmarshal(raw, &amount)
	return amount, err == nil && amount != "" && !strings.HasPrefix(amount.String(), "-")
}

func priceMatchError(provider, id string, matches int) *Failure {
	if matches == 0 {
		return &Failure{
			Code:    "PROVIDER_PRICE_NOT_FOUND",
			Message: "The pricing catalog has no entry for " + id + ".",
			Hint:    "Check whether " + id + " is still listed by " + provider + ".",
		}
	}
	if matches > 1 {
		return catalogFailure("The pricing catalog has multiple entries for "+id+".", "Check the current provider rate for "+id+" before retrying.")
	}
	return nil
}

func invalidPriceCatalog() *Failure {
	return catalogFailure("The provider returned malformed pricing JSON.", "Check the provider's pricing catalog.")
}

func catalogFailure(message, hint string) *Failure {
	return &Failure{Code: "INVALID_PROVIDER_PRICES", Message: message, Hint: hint}
}
