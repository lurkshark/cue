package command

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/providers"
)

type syncRate struct {
	UnitPrice json.Number `json:"unit_price"`
	Unit      string      `json:"unit"`
}

type syncModelPrice struct {
	Model      string    `json:"model"`
	Currency   string    `json:"currency"`
	Live       syncRate  `json:"live"`
	Historical *syncRate `json:"historical"`
}

type syncProviderPrices struct {
	Provider string           `json:"provider"`
	Models   []syncModelPrice `json:"models"`
	Error    *diagnostic      `json:"error,omitempty"`
}

func syncPrices(models []project.BillingModel, router, fal *providers.Client, rateAvailable func(string, string) bool) []syncProviderPrices {
	prices := []syncProviderPrices{}
	for _, provider := range []struct {
		name   string
		client *providers.Client
	}{{"openrouter", router}, {"fal", fal}} {
		hasModel := func(model project.BillingModel) bool { return model.Provider == provider.name }
		if !slices.ContainsFunc(models, hasModel) {
			continue
		}
		rates, failure := provider.client.LookupPrices(context.Background())
		entry := syncProviderPrices{Provider: provider.name, Models: []syncModelPrice{}}
		if failure != nil {
			entry.Error = providerReadDiagnostic(failure, "Check the provider's pricing catalog and run cue sync again.")
		}
		for _, rate := range rates {
			if !slices.Contains(models, project.BillingModel{Provider: provider.name, Model: rate.Model}) {
				continue
			}
			row := syncModelPrice{Model: rate.Model, Currency: rate.Currency, Live: syncRate{rate.UnitPrice, rate.Unit}}
			if rateAvailable == nil || rateAvailable(provider.name, rate.Model) {
				row.Historical = historicalRate(rate.Model)
			}
			entry.Models = append(entry.Models, row)
		}
		prices = append(prices, entry)
	}
	return prices
}

func historicalRate(model string) *syncRate {
	prices := project.HistoricalPrices()
	var micros int64
	var unit string
	switch model {
	case providers.OpenRouterSeedModel, providers.FalSeedModel:
		micros, unit = prices.SeedMicrosPerSecond, "second"
	case providers.OpenRouterDramaModel:
		micros, unit = prices.DramaMicrosPerByte, "utf8_byte"
	default:
		return nil
	}
	return &syncRate{json.Number(fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000)), unit}
}
