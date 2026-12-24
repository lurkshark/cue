package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	priceSeedModel  = "bytedance-seed/seed-audio-1-5"
	priceDramaModel = "fish-audio/drama-3"
	priceFalModel   = "bytedance/seed-audio-1.5/text-to-audio"
	priceFalKey     = "synthetic-fal-key:eval-only"
	priceRouterKey  = "synthetic-openrouter-key-eval-only"
	priceBodyLimit  = 1 << 20
	priceWaitLimit  = 5 * time.Second
)

func Test_CUE_186_ProviderPricesUseOnlyCatalogGETs(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Run("openrouter", func(t *testing.T) {
		readProviderPrices(t, "openrouter", "", "", routerPriceCatalog(firstRouterRates),
			priceRate{Model: priceSeedModel, Currency: "USD", Unit: "second", Amount: "0.00375"},
			priceRate{Model: priceDramaModel, Currency: "USD", Unit: "character", Amount: "0.000017"})
	})
	t.Run("fal", func(t *testing.T) {
		readProviderPrices(t, "fal", "", priceFalKey, falPriceCatalog(priceFalModel, "0.213", "minute", "USD"),
			priceRate{Endpoint: priceFalModel, Currency: "USD", Unit: "minute", Amount: "0.213"})
	})
}

func Test_CUE_186_ProviderPricesLeaveScriptAndOfflineRatesPrivate(t *testing.T) {
	f := newWireScene(t, "layered-fal@1")
	f.addSpeaker(t, 1) // The project holds a permitted, nonsilent synthetic WAV.
	f.save(t)
	before := offlinePriceForecast(t, f)
	t.Cleanup(func() { assertEquivalentWorkflowResults(t, before, offlinePriceForecast(t, f)) })

	// Different provider values and a different row order must move only the
	// displayed remote rates. Drama still uses characters here and bytes offline.
	t.Run("openrouter", func(t *testing.T) {
		readProviderPrices(t, "openrouter", f.root, priceFalKey, routerPriceCatalog(secondRouterRates),
			priceRate{Model: priceSeedModel, Currency: "USD", Unit: "second", Amount: "0.0075"},
			priceRate{Model: priceDramaModel, Currency: "USD", Unit: "character", Amount: "0.000023"})
	})
	t.Run("fal", func(t *testing.T) {
		readProviderPrices(t, "fal", f.root, priceFalKey, falPriceCatalog(priceFalModel, "3.1e-3", "second", "USD"),
			priceRate{Endpoint: priceFalModel, Currency: "USD", Unit: "second", Amount: "0.0031"})
	})
}

func Test_CUE_186_PriceHelpUsesNoTransport(t *testing.T) {
	t.Chdir(t.TempDir())
	root := t.TempDir()
	initProject(t, root)
	writeStory(t, filepath.Join(root, projectMarker), "{broken")
	transport := priceTransport(func(*http.Request) (*http.Response, error) {
		t.Error("pricing help made a provider request")
		return nil, errors.New("unexpected request in pricing help")
	})
	topic := runPriceCommand(t, "", transport, "--project", root, "help", "prices")
	flag := runPriceCommand(t, "", transport, "--project", root, "prices", "--help")
	assertEquivalentWorkflowResults(t, topic, flag)
	for _, provider := range []string{"openrouter", "fal"} {
		assertWorkflowGuidance(t, topic.body, `\b`+provider+`\b`)
	}
}

func Test_CUE_187_ProviderPriceFailuresPreserveOfflineForecast(t *testing.T) {
	f := newWireScene(t, "layered-fal@1")
	f.save(t)
	before := offlinePriceForecast(t, f)

	for _, tc := range []struct {
		name, provider, key, body, location, diagnostic string
		status                                          int
	}{
		{name: "missing-fal-key", provider: "fal", diagnostic: `(?i)FAL_KEY`},
		{name: "fal-currency", provider: "fal", key: priceFalKey, body: falPriceCatalog(priceFalModel, "0.014", "minute", "EUR"), diagnostic: `(?i)currency|USD`},
		{name: "fal-unit", provider: "fal", key: priceFalKey, body: falPriceCatalog(priceFalModel, "0.014", "image", "USD"), diagnostic: `(?i)unit`},
		{name: "fal-endpoint-absent", provider: "fal", key: priceFalKey, body: falPriceCatalog("synthetic/other-speech", "0.014", "minute", "USD"), diagnostic: `(?i)bytedance/seed-audio-1\.5/text-to-audio`},
		{name: "openrouter-model-absent", provider: "openrouter", body: routerPriceCatalog(firstRouterSeedRate), diagnostic: `(?i)fish-audio/drama-3`},
		{name: "fal-malformed-json", provider: "fal", key: priceFalKey, body: `{"prices":["` + priceFalKey, diagnostic: `(?i)json|malformed|invalid response`},
		{name: "openrouter-malformed-json", provider: "openrouter", body: routerPriceCatalog(firstRouterRates) + ` {`, diagnostic: `(?i)json|malformed|invalid response`},
		{name: "openrouter-missing-rate", provider: "openrouter", body: routerPriceCatalog(`{"id":"` + priceSeedModel + `","pricing":{"prompt":"0"}},{"id":"` + priceDramaModel + `","pricing":{"prompt":"0.000017","completion":"0"}}`), diagnostic: `(?i)price|pricing|rate|completion`},
		{name: "openrouter-nonfinite-rate", provider: "openrouter", body: routerPriceCatalog(strings.Replace(firstRouterRates, "0.000017", "NaN", 1)), diagnostic: `(?i)price|pricing|rate|amount`},
		{name: "fal-reflected-key", provider: "fal", key: priceFalKey, status: http.StatusUnauthorized, body: `{"error":"bad key ` + priceFalKey + `"}`, diagnostic: `(?i)FAL_KEY|auth|401`},
		{name: "fal-cross-origin-redirect", provider: "fal", key: priceFalKey, status: http.StatusTemporaryRedirect, location: "https://redirect.invalid/rates?token=" + priceFalKey, diagnostic: `(?i)redirect`},
		{name: "openrouter-same-origin-redirect", provider: "openrouter", status: http.StatusFound, location: "https://openrouter.ai/api/v1/models?output_modalities=text", diagnostic: `(?i)redirect`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() { assertEquivalentWorkflowResults(t, before, offlinePriceForecast(t, f)) }()
			var calls atomic.Int64
			transport := priceTransport(func(req *http.Request) (*http.Response, error) {
				if calls.Add(1) != 1 || tc.name == "missing-fal-key" {
					return nil, errors.New("unexpected request in pricing failure fixture")
				}
				assertPriceRequest(t, req, tc.provider, tc.key)
				status := tc.status
				if status == 0 {
					status = http.StatusOK
				}
				response := priceResponse(status, io.NopCloser(strings.NewReader(tc.body)))
				if tc.location != "" {
					response.Header.Set("Location", tc.location)
				}
				return response, nil
			})
			result := runPriceCommand(t, tc.key, transport, "--project", f.root, "prices", tc.provider)
			assertPriceFailure(t, result, tc.provider, tc.diagnostic)
			wantCalls := int64(1)
			if tc.name == "missing-fal-key" {
				wantCalls = 0
			}
			if got := calls.Load(); got != wantCalls {
				t.Errorf("provider calls = %d, want %d", got, wantCalls)
			}
		})
	}
}

func Test_CUE_187_ProviderPriceResponseReadIsBounded(t *testing.T) {
	t.Chdir(t.TempDir())
	// No Content-Length, with a valid JSON value before the oversized tail.
	payload := routerPriceCatalog(firstRouterRates) + strings.Repeat(" ", 2*priceBodyLimit)
	reader := strings.NewReader(payload)
	var calls atomic.Int64
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) != 1 {
			return nil, errors.New("unexpected repeat pricing request")
		}
		assertPriceRequest(t, req, "openrouter", "")
		return priceResponse(http.StatusOK, io.NopCloser(reader)), nil
	})
	result := runPriceCommand(t, "", transport, "prices", "openrouter")
	assertPriceFailure(t, result, "openrouter", `(?i)size|large|byte|limit`)
	if calls.Load() != 1 {
		t.Errorf("expected one provider request, got %d", calls.Load())
	}
	if read := len(payload) - reader.Len(); read > priceBodyLimit+1 {
		t.Errorf("oversized reply consumed %d bytes, want at most %d", read, priceBodyLimit+1)
	}
}

func Test_CUE_187_ProviderPriceDeadlineCoversBodyRead(t *testing.T) {
	t.Chdir(t.TempDir())
	const guard = priceWaitLimit + 2*time.Second
	var canceled atomic.Bool
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		assertPriceRequest(t, req, "fal", priceFalKey)
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) > priceWaitLimit {
			return nil, errors.New("pricing request is missing its bounded deadline")
		}
		return priceResponse(http.StatusOK, io.NopCloser(priceStalledBody{ctx: req.Context(), guard: guard, canceled: &canceled})), nil
	})
	start := time.Now()
	result := runPriceCommand(t, priceFalKey, transport, "prices", "fal")
	assertPriceFailure(t, result, "fal", `(?i)timeout|timed out|deadline`)
	if elapsed := time.Since(start); !canceled.Load() || elapsed >= guard {
		t.Errorf("expected cancellation while reading the provider body within %s, elapsed %s", guard, elapsed)
	}
}

const firstRouterSeedRate = `{"id":"` + priceSeedModel + `","pricing":{"prompt":"0","completion":"0.00375"}}`

const firstRouterRates = `
	{"id":"` + priceDramaModel + `","pricing":{"prompt":"0.000017","completion":"0"}},` + firstRouterSeedRate + `,
	{"id":"synthetic/unrelated-speech","pricing":{"prompt":"0.009","completion":"0"}}`

const secondRouterRates = `
	{"pricing":{"completion":"7.5e-3","prompt":"0"},"id":"` + priceSeedModel + `"},
	{"pricing":{"completion":"0","prompt":"2.3e-5"},"id":"` + priceDramaModel + `"}`

func routerPriceCatalog(rows string) string { return `{"data":[` + rows + `]}` }

func falPriceCatalog(endpoint, amount, unit, currency string) string {
	return fmt.Sprintf(`{"prices":[{"endpoint_id":%q,"unit_price":%s,"unit":%q,"currency":%q}],"next_cursor":null,"has_more":false}`,
		endpoint, amount, unit, currency)
}

type priceRate struct {
	Model    string      `json:"model"`
	Endpoint string      `json:"endpoint_id"`
	Currency string      `json:"currency"`
	Unit     string      `json:"unit"`
	Amount   json.Number `json:"unit_price"`
}

func readProviderPrices(t *testing.T, provider, root, key, payload string, wanted ...priceRate) {
	t.Helper()
	var calls atomic.Int64
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) != 1 {
			return nil, errors.New("unexpected repeat pricing request")
		}
		assertPriceRequest(t, req, provider, key)
		return priceResponse(http.StatusOK, io.NopCloser(strings.NewReader(payload))), nil
	})
	args := []string{"prices", provider}
	if root != "" {
		args = append([]string{"--project", root}, args...)
	}
	result := runPriceCommand(t, key, transport, args...)
	if got := calls.Load(); got != 1 {
		t.Errorf("%s lookup made %d requests, want 1", provider, got)
	}
	if result.status != 0 {
		t.Fatalf("%s lookup failed: %s", provider, result.body)
	}
	var view struct {
		Provider string
		Rates    []priceRate
		Offline  struct {
			RatePreset          string `json:"rate_preset"`
			SeedMicrosPerSecond int    `json:"seed_micros_per_second"`
			DramaMicrosPerByte  int    `json:"drama_micros_per_utf8_byte"`
		}
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Provider != provider || len(view.Rates) != len(wanted) {
		t.Fatalf("expected %d %s rates for Cue's configured models, got %s", len(wanted), provider, result.body)
	}
	byID := make(map[string]priceRate, len(view.Rates))
	for _, rate := range view.Rates {
		byID[rate.Model+rate.Endpoint] = rate
	}
	for _, want := range wanted {
		got := byID[want.Model+want.Endpoint]
		amount, err := got.Amount.Float64()
		wantAmount, _ := want.Amount.Float64()
		if err != nil || amount != wantAmount || got.Model != want.Model || got.Endpoint != want.Endpoint || got.Currency != want.Currency || got.Unit != want.Unit {
			t.Errorf("rate = %+v, want %+v", got, want)
		}
	}
	if view.Offline.SeedMicrosPerSecond != 2500 || view.Offline.DramaMicrosPerByte != 10 ||
		!strings.Contains(view.Offline.RatePreset, "offline") || !strings.Contains(view.Offline.RatePreset, "historical") {
		t.Errorf("offline historical assumptions must remain separate from provider rates: %s", result.body)
	}
}

func assertPriceRequest(t *testing.T, req *http.Request, provider, key string) {
	t.Helper()
	wantURL := "https://openrouter.ai/api/v1/models?output_modalities=speech"
	urlMatches := req.URL.String() == wantURL
	wantAuth := ""
	if provider == "fal" {
		const endpoint = "https://api.fal.ai/v1/models/pricing"
		wantURL = endpoint + "?" + url.Values{"endpoint_id": {priceFalModel}}.Encode()
		base, _, _ := strings.Cut(req.URL.String(), "?")
		query, err := url.ParseQuery(req.URL.RawQuery)
		ids := query["endpoint_id"]
		urlMatches = base == endpoint && req.URL.Fragment == "" && err == nil && len(query) == 1 &&
			len(ids) == 1 && ids[0] == priceFalModel && !strings.Contains(req.URL.RawQuery, "/")
		wantAuth = "Key " + key
	}
	if req.Method != http.MethodGet || !urlMatches {
		t.Errorf("%s pricing must send GET %s", provider, wantURL)
	}
	auth := req.Header.Values("Authorization")
	if wantAuth == "" && len(auth) != 0 || wantAuth != "" && (len(auth) != 1 || auth[0] != wantAuth) {
		t.Errorf("unexpected authentication for %s pricing", provider)
	}
	if (req.Body != nil && req.Body != http.NoBody) || req.ContentLength > 0 || len(req.TransferEncoding) != 0 {
		t.Errorf("%s price lookup must have no request body", provider)
	}
	for header, values := range req.Header {
		for _, value := range values {
			if strings.Contains(value, strings.TrimSpace(firstSourceText)) || strings.Contains(value, "Keep a lookout for the signal.") ||
				strings.Contains(value, "UklGR") || strings.Contains(value, "data:audio/") {
				t.Errorf("request header %s exposed project text or samples", header)
			}
		}
	}
}

func assertPriceFailure(t *testing.T, result commandResult, provider, diagnostic string) {
	t.Helper()
	assertInterviewRejection(t, result)
	assertSceneErrorSubject(t, result, provider)
	assertWorkflowGuidance(t, result.body, diagnostic)
}

func offlinePriceForecast(t *testing.T, f *wireSceneFixture) commandResult {
	t.Helper()
	transport := priceTransport(func(*http.Request) (*http.Response, error) {
		t.Error("offline forecast made a provider request")
		return nil, errors.New("unexpected request during offline forecast")
	})
	result := runPriceCommand(t, "", transport, "--project", f.root, "estimate", "--script")
	assertLedgerSuccess(t, result, f.current)
	var forecast scriptForecast
	requireOK(t, json.Unmarshal(result.body, &forecast))
	if forecast.TotalMicros == nil || *forecast.TotalMicros <= 0 || len(forecast.Scenes) != 1 || len(forecast.Scenes[0].Jobs) < 2 {
		t.Fatalf("fixture needs a complete forecast with speech and sound pricing: %s", result.body)
	}
	return result
}

func runPriceCommand(t *testing.T, key string, transport http.RoundTripper, args ...string) commandResult {
	t.Helper()
	var out, errOut bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(""), &out, &errOut, func(name string) string {
		switch name {
		case "FAL_KEY":
			return key
		case "OPENROUTER_API_KEY":
			if key != "" {
				return priceRouterKey
			}
		}
		return ""
	}, func() time.Time { return time.Unix(1_800_000_000, 0) }, transport)
	for _, secret := range []string{priceFalKey, url.QueryEscape(priceFalKey), priceRouterKey} {
		if strings.Contains(out.String(), secret) || strings.Contains(errOut.String(), secret) {
			t.Fatal("price lookup disclosed a synthetic credential in its output")
		}
	}
	return decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
}

type priceTransport func(*http.Request) (*http.Response, error)

func (p priceTransport) RoundTrip(req *http.Request) (*http.Response, error) { return p(req) }

func priceResponse(status int, body io.ReadCloser) *http.Response {
	return &http.Response{
		Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), StatusCode: status,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: body, ContentLength: -1,
	}
}

type priceStalledBody struct {
	ctx      context.Context
	guard    time.Duration
	canceled *atomic.Bool
}

func (body priceStalledBody) Read([]byte) (int, error) {
	timer := time.NewTimer(body.guard)
	defer timer.Stop()
	select {
	case <-body.ctx.Done():
		body.canceled.Store(errors.Is(body.ctx.Err(), context.DeadlineExceeded))
		return 0, body.ctx.Err()
	case <-timer.C:
		return 0, errors.New("fixture stopped waiting for pricing response cancellation")
	}
}
