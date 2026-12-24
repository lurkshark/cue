package entry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	pricesUsage        = "cue prices openrouter|fal"
	openRouterPriceURL = "https://openrouter.ai/api/v1/models?output_modalities=speech"
	falPriceURL        = "https://api.fal.ai/v1/models/pricing"
	priceBodyLimit     = 1 << 20
	priceDeadline      = 5 * time.Second
)

type providerRate struct {
	Model      string      `json:"model,omitempty"`
	EndpointID string      `json:"endpoint_id,omitempty"`
	Currency   string      `json:"currency"`
	Unit       string      `json:"unit"`
	UnitPrice  json.Number `json:"unit_price"`
}

func pricesCommand(args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	if len(args) != 1 || (args[0] != "openrouter" && args[0] != "fal") {
		return nil, &commandError{Code: "USAGE", Message: "Choose openrouter or fal for the pricing lookup.", Hint: pricesUsage}
	}
	provider := args[0]
	seedModel, dramaModel, falEndpoint := project.SpeechPricingModels()
	endpoint := openRouterPriceURL
	var auth string
	if provider == "fal" {
		var key string
		if getenv != nil {
			key = strings.TrimSpace(getenv("FAL_KEY"))
		}
		if key == "" {
			return nil, priceError(provider, "PROVIDER_PRICE_AUTH_REQUIRED", "fal pricing requires an API key.", "Set FAL_KEY in the environment and retry cue prices fal.")
		}
		endpoint = falPriceURL + "?" + url.Values{"endpoint_id": {falEndpoint}}.Encode()
		auth = "Key " + key
	}
	body, diagnostic := fetchPriceCatalog(transport, provider, endpoint, auth)
	if diagnostic != nil {
		return nil, diagnostic
	}
	var rates []providerRate
	if provider == "openrouter" {
		rates, diagnostic = openRouterRates(body, seedModel, dramaModel)
	} else {
		rates, diagnostic = falRates(body, falEndpoint)
	}
	if diagnostic != nil {
		return nil, diagnostic
	}
	return struct {
		Provider string                    `json:"provider"`
		Rates    []providerRate            `json:"rates"`
		Offline  project.HistoricalPricing `json:"offline"`
	}{provider, rates, project.HistoricalPrices()}, nil
}

func fetchPriceCatalog(transport http.RoundTripper, provider, endpoint, auth string) ([]byte, *commandError) {
	retryHint := "Check provider availability and retry cue prices " + provider + "."
	if transport == nil {
		return nil, priceError(provider, "PROVIDER_PRICE_UNAVAILABLE", "Pricing requires an HTTP transport.", "Supply the transport and retry cue prices "+provider+".")
	}
	ctx, cancel := context.WithTimeout(context.Background(), priceDeadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, priceError(provider, "PROVIDER_PRICE_UNAVAILABLE", "Cue could not prepare the pricing request.", "Check Cue's configured pricing endpoint.")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	// RoundTrip performs one exchange without following redirects.
	resp, err := transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return nil, priceError(provider, "PROVIDER_PRICE_TIMEOUT", "The pricing request timed out.", retryHint)
	}
	if err != nil || resp == nil {
		return nil, priceError(provider, "PROVIDER_PRICE_UNAVAILABLE", "Cue could not reach the pricing endpoint.", retryHint)
	}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return nil, priceError(provider, "PROVIDER_PRICE_REDIRECT", "The pricing endpoint returned a redirect.", "Check the provider's documented pricing endpoint.")
	case provider == "fal" && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden):
		return nil, priceError(provider, "PROVIDER_PRICE_AUTH_REQUIRED", "fal rejected pricing authentication.", "Check that FAL_KEY is valid for fal pricing and retry cue prices fal.")
	case resp.StatusCode != http.StatusOK:
		return nil, priceError(provider, "PROVIDER_PRICE_UNAVAILABLE", fmt.Sprintf("The pricing endpoint returned HTTP %d.", resp.StatusCode), retryHint)
	case resp.Body == nil:
		return nil, priceError(provider, "INVALID_PROVIDER_PRICES", "The pricing endpoint returned an empty response.", retryHint)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, priceBodyLimit+1))
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return nil, priceError(provider, "PROVIDER_PRICE_TIMEOUT", "Reading the pricing response timed out.", retryHint)
	case len(body) > priceBodyLimit:
		return nil, priceError(provider, "PROVIDER_PRICE_TOO_LARGE", "The pricing response exceeds the 1 MiB limit.", "Check the size of the provider's pricing catalog before retrying.")
	case err != nil:
		return nil, priceError(provider, "PROVIDER_PRICE_UNAVAILABLE", "Cue could not read the pricing response.", retryHint)
	}
	return body, nil
}

func openRouterRates(body []byte, seedModel, dramaModel string) ([]providerRate, *commandError) {
	const provider = "openrouter"
	var catalog struct {
		Data []struct {
			ID      string                     `json:"id"`
			Pricing map[string]json.RawMessage `json:"pricing"`
		} `json:"data"`
	}
	if !utf8.Valid(body) || json.Unmarshal(body, &catalog) != nil || catalog.Data == nil {
		return nil, invalidPriceCatalog(provider)
	}
	rates := make([]providerRate, 0, 2)
	for _, expected := range []struct{ model, field, unit string }{
		{seedModel, "completion", "second"},
		{dramaModel, "prompt", "character"},
	} {
		matches := 0
		var amount json.RawMessage
		for _, entry := range catalog.Data {
			if entry.ID == expected.model {
				matches++
				amount = entry.Pricing[expected.field]
			}
		}
		if diagnostic := priceMatchError(provider, expected.model, matches); diagnostic != nil {
			return nil, diagnostic
		}
		price, valid := parseUnitPrice(amount)
		if !valid {
			return nil, priceError(provider, "INVALID_PROVIDER_PRICES", "The catalog has an invalid pricing."+expected.field+" amount for "+expected.model+".", "Check that the model lists a finite nonnegative USD price per "+expected.unit+".")
		}
		rates = append(rates, providerRate{Model: expected.model, Currency: "USD", Unit: expected.unit, UnitPrice: price})
	}
	return rates, nil
}

func falRates(body []byte, endpoint string) ([]providerRate, *commandError) {
	const provider = "fal"
	type entry struct {
		EndpointID string          `json:"endpoint_id"`
		UnitPrice  json.RawMessage `json:"unit_price"`
		Unit       string          `json:"unit"`
		Currency   string          `json:"currency"`
	}
	var catalog struct {
		Prices []entry `json:"prices"`
	}
	if !utf8.Valid(body) || json.Unmarshal(body, &catalog) != nil || catalog.Prices == nil {
		return nil, invalidPriceCatalog(provider)
	}
	matches := 0
	var match entry
	for _, entry := range catalog.Prices {
		if entry.EndpointID == endpoint {
			matches++
			match = entry
		}
	}
	if diagnostic := priceMatchError(provider, endpoint, matches); diagnostic != nil {
		return nil, diagnostic
	}
	if match.Currency != "USD" {
		return nil, priceError(provider, "INVALID_PROVIDER_PRICES", "The fal catalog has an unsupported currency for "+endpoint+".", "Check that the endpoint lists a USD price.")
	}
	if match.Unit != "second" && match.Unit != "minute" {
		return nil, priceError(provider, "INVALID_PROVIDER_PRICES", "The fal catalog has an unsupported billing unit for "+endpoint+".", "Check that the endpoint bills per second or minute.")
	}
	price, valid := parseUnitPrice(match.UnitPrice)
	if !valid {
		return nil, priceError(provider, "INVALID_PROVIDER_PRICES", "The fal catalog has an invalid unit_price for "+endpoint+".", "Check that the endpoint lists a finite nonnegative USD price.")
	}
	return []providerRate{{EndpointID: endpoint, Currency: match.Currency, Unit: match.Unit, UnitPrice: price}}, nil
}

func parseUnitPrice(raw json.RawMessage) (json.Number, bool) {
	var amount json.Number
	if err := json.Unmarshal(raw, &amount); err != nil {
		return "", false
	}
	value, err := amount.Float64()
	return amount, err == nil && !math.Signbit(value) && !math.IsInf(value, 0) && !math.IsNaN(value)
}

func priceMatchError(provider, id string, matches int) *commandError {
	if matches == 0 {
		return priceError(provider, "PROVIDER_PRICE_NOT_FOUND", "The pricing catalog has no entry for "+id+".", "Check whether "+id+" is still listed by "+provider+".")
	}
	if matches > 1 {
		return priceError(provider, "INVALID_PROVIDER_PRICES", "The pricing catalog has multiple entries for "+id+".", "Check the current provider rate for "+id+" before retrying.")
	}
	return nil
}

func invalidPriceCatalog(provider string) *commandError {
	return priceError(provider, "INVALID_PROVIDER_PRICES", "The provider returned malformed pricing JSON.", "Check the provider's pricing catalog and retry cue prices "+provider+".")
}

func priceError(provider, code, message, hint string) *commandError {
	return &commandError{Subject: provider, Code: code, Message: message, Hint: hint}
}
