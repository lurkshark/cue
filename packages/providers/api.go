package providers

import (
	"context"
	"net/http"

	"github.com/lurkshark/cue/packages/providers/internal/exchange"
)

const (
	OpenRouterSeedModel  = exchange.OpenRouterSeedModel
	OpenRouterDramaModel = exchange.OpenRouterDramaModel
	FalSeedModel         = exchange.FalSeedModel
)

// SpeechRequest selects a provider, model and supplier, then supplies input for that route.
type SpeechRequest = exchange.SpeechRequest

// Turn supplies the voice and text for one turn of Drama input.
type Turn = exchange.Turn

// Reference supplies WAV bytes and duration. Name identifies the reference in diagnostics.
type Reference = exchange.Reference

// Failure reports the provider diagnostic and any available exchange facts.
// Reason contains safe provider text for a rejected speech order when available.
// A zero HTTPStatus means no response status was available. An empty GenerationID means
// no valid generation ID was available. Hint may describe a provider's price catalog.
// ReferencePosition is the one-based position of the first fal reference that
// broke a limit, or zero when no individual reference is at fault.
type Failure = exchange.Failure

// Rate is a supported model's exact USD price per billing unit.
type Rate = exchange.Rate

// Client uses the caller's key and HTTP transport for one provider.
type Client struct {
	client *exchange.Client
}

// NewClient creates a client for "openrouter" or "fal". Calls report authentication failures.
func NewClient(provider, key string, transport http.RoundTripper) *Client {
	return &Client{client: exchange.NewClient(provider, key, transport)}
}

// OrderSpeech posts OpenRouter speech and returns the delivered bytes and optional generation ID.
func (c *Client) OrderSpeech(ctx context.Context, body []byte) (audio []byte, generationID string, failure *Failure) {
	return c.client.OrderSpeech(ctx, body)
}

// EnqueueFal posts to the fal queue path and returns the assigned request ID.
func (c *Client) EnqueueFal(ctx context.Context, path string, body []byte) (requestID string, failure *Failure) {
	return c.client.EnqueueFal(ctx, path, body)
}

// PollFal checks a fal job. Waiting is true for a pending job. A completed job yields audio.
func (c *Client) PollFal(ctx context.Context, requestID string) (audio []byte, waiting bool, failure *Failure) {
	return c.client.PollFal(ctx, requestID)
}

// LookupCharge returns the charge for an OpenRouter generation in whole millionths of a dollar.
func (c *Client) LookupCharge(ctx context.Context, generationID string) (micros int64, failure *Failure) {
	return c.client.LookupCharge(ctx, generationID)
}

// LookupPrices returns rates for the client's provider.
func (c *Client) LookupPrices(ctx context.Context) ([]Rate, *Failure) {
	return c.client.LookupPrices(ctx)
}

// BuildSpeechRequest returns JSON and the relative queue endpoint for fal.
func BuildSpeechRequest(request SpeechRequest) (body []byte, path string, failure *Failure) {
	return exchange.BuildSpeechRequest(request)
}

// ValidFalRequestID checks the syntax of a fal request ID.
func ValidFalRequestID(id string) bool {
	return exchange.ValidFalRequestID(id)
}

// MaxReferences returns the number of voice references accepted by a route,
// or zero if the route does not accept references or is unsupported.
func MaxReferences(provider, model string) int {
	return exchange.MaxReferences(provider, model)
}
