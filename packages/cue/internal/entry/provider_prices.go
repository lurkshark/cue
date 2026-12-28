package entry

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

const pricesUsage = "cue prices openrouter|fal"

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
	var key string
	if provider == "fal" {
		key = providerKey(getenv, "FAL_KEY")
	}
	client := providers.NewClient(provider, key, transport)
	prices, failure := client.LookupPrices(context.Background())
	if failure != nil {
		return nil, priceLookupError(provider, key, transport, failure)
	}
	rates := make([]providerRate, 0, len(prices))
	for _, price := range prices {
		rate := providerRate{Currency: price.Currency, Unit: price.Unit, UnitPrice: price.UnitPrice}
		if provider == "fal" {
			rate.EndpointID = price.Model
		} else {
			rate.Model = price.Model
		}
		rates = append(rates, rate)
	}
	return struct {
		Provider string                    `json:"provider"`
		Rates    []providerRate            `json:"rates"`
		Offline  project.HistoricalPricing `json:"offline"`
	}{provider, rates, project.HistoricalPrices()}, nil
}

func priceLookupError(provider, key string, transport http.RoundTripper, failure *providers.Failure) *commandError {
	retry := "retry cue prices " + provider + "."
	hint := failure.Hint
	switch {
	case failure.Code == "PROVIDER_PRICE_AUTH_REQUIRED":
		if key == "" {
			hint = "Set FAL_KEY in the environment and " + retry
		} else {
			hint = "Check that FAL_KEY is valid for fal pricing and " + retry
		}
	case transport == nil:
		hint = "Supply the transport and " + retry
	case failure.Code == "PROVIDER_PRICE_REDIRECT":
		hint = "Check the provider's documented pricing endpoint."
	case hint == "Check the provider's pricing catalog.":
		hint = "Check the provider's pricing catalog and " + retry
	case hint == "":
		hint = "Check provider availability and " + retry
	}
	return &commandError{Subject: provider, Code: failure.Code, Message: failure.Message, Hint: hint}
}
