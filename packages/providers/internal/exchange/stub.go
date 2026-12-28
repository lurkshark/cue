package exchange

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

const (
	OpenRouterSeedModel  = "bytedance-seed/seed-audio-1-5"
	OpenRouterDramaModel = "fish-audio/drama-3"
	FalSeedModel         = "bytedance/seed-audio-1.5/text-to-audio"
)

type SpeechRequest struct {
	Provider   string
	Model      string
	Supplier   string
	Prompt     string
	Turns      []Turn
	References []Reference
}

type Turn struct {
	Voice string
	Text  string
}

type Reference struct {
	Name     string
	WAV      []byte
	Duration time.Duration
}

type Failure struct {
	Code         string
	Message      string
	Hint         string
	HTTPStatus   int
	GenerationID string
	Rejected     bool
	Retryable    bool
	NoUsableCost bool
	JobCompleted bool
}

func (f *Failure) Error() string { return f.Message }

type Rate struct {
	Model     string
	Currency  string
	Unit      string
	UnitPrice json.Number
}

type Client struct{}

func NewClient(provider, key string, transport http.RoundTripper) *Client {
	return &Client{}
}

func BuildSpeechRequest(request SpeechRequest) (body []byte, path string, failure *Failure) {
	return nil, "", unimplemented()
}

func ValidFalRequestID(id string) bool { return false }

// OrderSpeech posts OpenRouter speech and returns the delivered bytes and optional generation ID.
func (c *Client) OrderSpeech(ctx context.Context, body []byte) (audio []byte, generationID string, failure *Failure) {
	return nil, "", unimplemented()
}

// EnqueueFal posts to the fal queue path and returns the assigned request ID.
func (c *Client) EnqueueFal(ctx context.Context, path string, body []byte) (requestID string, failure *Failure) {
	return "", unimplemented()
}

// PollFal checks a fal job. Waiting is true for a pending job. A completed job yields audio.
func (c *Client) PollFal(ctx context.Context, requestID string) (audio []byte, waiting bool, failure *Failure) {
	return nil, false, unimplemented()
}

// LookupCharge returns the charge for an OpenRouter generation in whole millionths of a dollar.
func (c *Client) LookupCharge(ctx context.Context, generationID string) (micros int64, failure *Failure) {
	return 0, unimplemented()
}

// LookupPrices returns rates for the client's provider.
func (c *Client) LookupPrices(ctx context.Context) ([]Rate, *Failure) {
	return nil, unimplemented()
}

func unimplemented() *Failure {
	return &Failure{Code: "UNIMPLEMENTED", Message: "Provider exchange has not been implemented."}
}
