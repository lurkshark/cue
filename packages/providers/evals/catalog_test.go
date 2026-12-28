package providers_test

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
	"testing"

	"github.com/lurkshark/cue/packages/providers"
)

func Test_PRV_013_OpenRouterChargeInWholeMicros(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		want  int64
		valid bool
	}{
		{"number zero", `0`, 0, true},
		{"string zero", `"0.0000"`, 0, true},
		{"already whole micros", `0.000005`, 5, true},
		{"fraction rounds up", `0.000005000001`, 6, true},
		{"string exponent", `"2.181e-5"`, 22, true},
		{"small nonzero number", `1e-1000`, 1, true},
		{"positive exponent", `"1.5E+0"`, 1_500_000, true},
		{"int64 maximum", `"9223372036854.775807"`, math.MaxInt64, true},
		{"overflow while rounding", `"9223372036854.7758071"`, 0, false},
		{"overflow before rounding", `9223372036854.775808`, 0, false},
		{"negative number", `-0.000001`, 0, false},
		{"negative string", `"-1e-2"`, 0, false},
		{"leading plus is not JSON number syntax", `"+1.0"`, 0, false},
		{"leading zero is not JSON number syntax", `"01"`, 0, false},
		{"blank string", `""`, 0, false},
		{"nonnumeric string", `"NaN"`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "gen+test/with&separator=1"
			body := fmt.Sprintf(`{"data":{"total_cost":%s,"id":%q}}`, tc.value, id)
			client := chargeClient(t, id, response(http.StatusOK, body))
			micros, failure := client.LookupCharge(context.Background(), id)
			if tc.valid {
				if micros != tc.want || failure != nil {
					t.Errorf("charge = %d, failure %+v; want %d micros and no failure", micros, failure, tc.want)
				}
				return
			}
			requireCode(t, failure, "OPENROUTER_INVALID_COST")
			if micros != 0 {
				t.Errorf("invalid charge returned %d micros", micros)
			}
		})
	}
}

func Test_PRV_014_ChargeRetryAndNoCostAreIndependent(t *testing.T) {
	const invalid = "OPENROUTER_INVALID_COST"
	const unavailable = "OPENROUTER_BILLING_UNAVAILABLE"
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		code      string
		retryable bool
		noCost    bool
	}{
		{"HTTP 404", 404, `{}`, unavailable, true, true},
		{"HTTP 429", 429, `{}`, unavailable, true, false},
		{"HTTP 500", 500, `{}`, unavailable, true, false},
		{"HTTP 502", 502, `{}`, unavailable, true, false},
		{"HTTP 503", 503, `{}`, unavailable, true, false},
		{"HTTP 504", 504, `{}`, unavailable, true, false},
		{"HTTP 422", 422, `{}`, unavailable, false, false},
		{"HTTP 501", 501, `{}`, unavailable, false, false},
		{"no record member", 200, `{}`, invalid, false, true},
		{"null record", 200, `{"data":null}`, invalid, false, true},
		{"missing cost", 200, `{"data":{"id":"` + generation + `"}}`, invalid, true, true},
		{"null cost", 200, `{"data":{"total_cost":null,"id":"` + generation + `"}}`, invalid, true, true},
		{"unusable charge syntax", 200, `{"data":{"id":"` + generation + `","total_cost":"free"}}`, invalid, false, true},
		{"negative charge", 200, `{"data":{"id":"` + generation + `","total_cost":-1}}`, invalid, false, true},
		{"overlarge charge", 200, `{"data":{"id":"` + generation + `","total_cost":1e80}}`, invalid, false, true},
		{"mismatched ID with pending cost", 200, `{"data":{"id":"gen-other","total_cost":null}}`, "OPENROUTER_BILLING_ID_MISMATCH", false, false},
		{"duplicate cost", 200, `{"data":{"id":"` + generation + `","total_cost":null,"total_cost":null}}`, invalid, false, false},
		{"duplicate ID", 200, `{"data":{"id":"` + generation + `","id":"` + generation + `"}}`, invalid, false, false},
		{"duplicate extra record field", 200, `{"data":{"id":"` + generation + `","provider_name":"one","provider_name":"two"}}`, invalid, false, false},
		{"duplicate record", 200, `{"data":null,"data":{"id":"` + generation + `"}}`, invalid, false, false},
		{"malformed JSON", 200, `{"data":{"id":"` + generation + `","total_cost":1}`, invalid, false, false},
		{"JSON followed by another value", 200, `{"data":null} {}`, invalid, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := chargeClient(t, generation, response(tc.status, tc.body))
			_, failure := client.LookupCharge(context.Background(), generation)
			requireCode(t, failure, tc.code)
			if failure.Retryable != tc.retryable || failure.NoUsableCost != tc.noCost {
				t.Errorf("retryable = %t, no usable cost = %t; want %t, %t",
					failure.Retryable, failure.NoUsableCost, tc.retryable, tc.noCost)
			}
		})
	}
}

func Test_PRV_014_OnlyCompleteNotFoundRepliesCount(t *testing.T) {
	const unavailable = "OPENROUTER_BILLING_UNAVAILABLE"
	const invalid = "OPENROUTER_INVALID_COST"
	for _, tc := range []struct {
		name     string
		body     io.Reader
		length   int64
		code     string
		complete bool
	}{
		{"empty", strings.NewReader(""), 0, unavailable, true},
		{"non JSON at limit", strings.NewReader(strings.Repeat("x", 1<<20)), -1, unavailable, true},
		{"truncated", strings.NewReader("part"), 7, unavailable, false},
		{"read error", readFunc(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }), -1, unavailable, false},
		{"late", readFunc(func([]byte) (int, error) { return 0, context.DeadlineExceeded }), -1, "OPENROUTER_BILLING_TIMEOUT", false},
		{"oversized", strings.NewReader(strings.Repeat("x", 1<<20+1)), -1, invalid, false},
		{"missing body", nil, 0, invalid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: http.StatusNotFound, ContentLength: tc.length}
			if tc.body != nil {
				resp.Body = io.NopCloser(tc.body)
			}
			_, failure := chargeClient(t, generation, resp).LookupCharge(context.Background(), generation)
			requireCode(t, failure, tc.code)
			if failure.HTTPStatus != http.StatusNotFound || failure.Retryable != tc.complete || failure.NoUsableCost != tc.complete {
				t.Errorf("status %d, retryable %t, no usable cost %t for complete=%t", failure.HTTPStatus, failure.Retryable, failure.NoUsableCost, tc.complete)
			}
			if tc.complete && failure.Message != "The OpenRouter billing endpoint returned HTTP 404." {
				t.Errorf("unexpected 404 message: %q", failure.Message)
			}
			assertReferencePosition(t, failure, 0)
		})
	}
}

func Test_PRV_015_ExactProviderPricesAndUnits(t *testing.T) {
	t.Run("OpenRouter selects the right fields from an unordered catalog", func(t *testing.T) {
		const body = `{"data":[
			{"pricing":{"completion":"999.90","prompt":1.2300e-7},"id":"` + openRouterDrama + `"},
			{"id":"unrelated/speech-model","pricing":{"completion":"0"}},
			{"id":"` + openRouterSeed + `","pricing":{"prompt":"321","completion":"0.00347000"}}
		]}`
		client := priceClient(t, "openrouter", orKey, response(http.StatusOK, body), nil)
		rates, failure := client.LookupPrices(context.Background())
		if failure != nil {
			t.Fatalf("pricing failed: %+v", failure)
		}
		assertRates(t, rates, map[string]providers.Rate{
			openRouterSeed:  {Model: openRouterSeed, Currency: "USD", Unit: "second", UnitPrice: json.Number("0.00347000")},
			openRouterDrama: {Model: openRouterDrama, Currency: "USD", Unit: "character", UnitPrice: json.Number("1.2300e-7")},
		})
	})

	for _, tc := range []struct{ unit, raw, exact string }{
		{"second", `0.021500`, "0.021500"},
		{"minute", `"7.50E-2"`, "7.50E-2"},
	} {
		t.Run("fal per "+tc.unit, func(t *testing.T) {
			body := `{"prices":[` + falPrice("unrelated/model", "second", "USD", `0`) + `,` + falPrice(falSeed, tc.unit, "USD", tc.raw) + `]}`
			client := priceClient(t, "fal", falKey, response(http.StatusOK, body), nil)
			rates, failure := client.LookupPrices(context.Background())
			if failure != nil {
				t.Fatalf("pricing failed: %+v", failure)
			}
			assertRates(t, rates, map[string]providers.Rate{
				falSeed: {Model: falSeed, Currency: "USD", Unit: tc.unit, UnitPrice: json.Number(tc.exact)},
			})
		})
	}
}

func Test_PRV_016_PriceFailures(t *testing.T) {
	const invalid = "INVALID_PROVIDER_PRICES"
	const auth = "PROVIDER_PRICE_AUTH_REQUIRED"
	const unavailable = "PROVIDER_PRICE_UNAVAILABLE"
	const notFound = "PROVIDER_PRICE_NOT_FOUND"
	const seedPrice = `{"id":"` + openRouterSeed + `","pricing":{"completion":"0.001"}}`
	const dramaPrice = `{"id":"` + openRouterDrama + `","pricing":{"prompt":"0.00001"}}`
	validFal := falPrice(falSeed, "second", "USD", `0.02`)

	t.Run("no fal key", func(t *testing.T) {
		client := providers.NewClient("fal", "", scriptedTransport(t))
		rates, failure := client.LookupPrices(context.Background())
		requireCode(t, failure, auth)
		if len(rates) != 0 {
			t.Errorf("unauthenticated lookup returned %v", rates)
		}
	})
	for _, tc := range []struct {
		name, provider, code string
		resp                 *http.Response
		err                  error
		catalogHint          bool
	}{
		{"fal rejected key", "fal", auth, response(401, falKey), nil, false},
		{"fal forbidden", "fal", auth, response(403, "forbidden"), nil, false},
		{"timeout", "openrouter", "PROVIDER_PRICE_TIMEOUT", nil, context.DeadlineExceeded, false},
		{"redirect", "fal", "PROVIDER_PRICE_REDIRECT", redirectResponse(), nil, false},
		{"unavailable HTTP", "openrouter", unavailable, response(503, "offline"), nil, false},
		{"unavailable network", "fal", unavailable, nil, errors.New("offline prices connection"), false},
		{"too large without declared length", "openrouter", "PROVIDER_PRICE_TOO_LARGE", streamingResponse(1<<20 + 1), nil, true},
		{"OpenRouter missing Drama", "openrouter", notFound, response(200, `{"data":[`+seedPrice+`]}`), nil, true},
		{"fal missing Seed", "fal", notFound, response(200, `{"prices":[]}`), nil, true},
		{"broken JSON", "openrouter", invalid, response(200, `{"data":[`), nil, false},
		{"OpenRouter repeated model", "openrouter", invalid, response(200, `{"data":[`+seedPrice+`,`+dramaPrice+`,`+dramaPrice+`]}`), nil, true},
		{"fal repeated model", "fal", invalid, response(200, `{"prices":[`+validFal+`,`+validFal+`]}`), nil, true},
		{"OpenRouter negative price", "openrouter", invalid, response(200, `{"data":[`+seedPrice+`,{"id":"`+openRouterDrama+`","pricing":{"prompt":"-0.02"}}]}`), nil, true},
		{"fal negative price", "fal", invalid, response(200, `{"prices":[`+falPrice(falSeed, "second", "USD", `-0.02`)+`]}`), nil, true},
		{"fal foreign currency", "fal", invalid, response(200, `{"prices":[`+falPrice(falSeed, "second", "EUR", `0.02`)+`]}`), nil, true},
		{"fal unsupported unit", "fal", invalid, response(200, `{"prices":[`+falPrice(falSeed, "character", "USD", `0.02`)+`]}`), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := orKey
			if tc.provider == "fal" {
				key = falKey
			}
			client := priceClient(t, tc.provider, key, tc.resp, tc.err)
			rates, failure := client.LookupPrices(context.Background())
			requireCode(t, failure, tc.code)
			if len(rates) != 0 {
				t.Errorf("failed price lookup returned rates: %v", rates)
			}
			if tc.catalogHint && failure.Hint == "" {
				t.Error("missing provider catalog hint")
			}
			checkSecretFailure(t, failure, key)
		})
	}
}

func chargeClient(t *testing.T, id string, resp *http.Response) *providers.Client {
	t.Helper()
	return providers.NewClient("openrouter", orKey, scriptedTransport(t, exchange{
		method: http.MethodGet, url: orChargeURL + "?id=" + url.QueryEscape(id), auth: "Bearer " + orKey, resp: resp,
	}))
}

func priceClient(t *testing.T, provider, key string, resp *http.Response, err error) *providers.Client {
	t.Helper()
	destination, auth := orPricesURL, ""
	if provider == "fal" {
		destination, auth = falPriceURL, "Key "+key
	}
	return providers.NewClient(provider, key, scriptedTransport(t, exchange{
		method: http.MethodGet, url: destination, auth: auth, resp: resp, err: err,
	}))
}

func falPrice(model, unit, currency, rawPrice string) string {
	return fmt.Sprintf(`{"endpoint_id":%q,"unit":%q,"currency":%q,"unit_price":%s}`, model, unit, currency, rawPrice)
}

func assertRates(t *testing.T, rates []providers.Rate, want map[string]providers.Rate) {
	t.Helper()
	if len(rates) != len(want) {
		t.Fatalf("rates = %+v; want one rate for each supported model %v", rates, want)
	}
	seen := make(map[string]bool)
	for _, rate := range rates {
		expected, ok := want[rate.Model]
		if !ok || seen[rate.Model] || rate != expected {
			t.Errorf("unexpected rate %+v; want %+v and one entry per model", rate, expected)
		}
		seen[rate.Model] = true
	}
}
