package evals_test

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const (
	orderOpenRouterDrama = "fish-audio/drama-3"
	orderOpenRouterSeed  = "bytedance-seed/seed-audio-1-5"
	unpricedPartAmount   = 417
	mixedOrderLimit      = 5000
)

func runOrderWithRates(t *testing.T, root, code string, rateAvailable func(provider, model string) bool) commandResult {
	t.Helper()
	var out, stderr bytes.Buffer
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("preparing an order contacted a provider at %s", req.URL.Redacted())
		return nil, errors.New("offline order eval")
	})
	status := cue.RunWithRates([]string{"--project", root, "run", "-e", code}, strings.NewReader(""), &out, &stderr,
		scriptEnvironment(""), func() time.Time { return previewTime }, transport, rateAvailable)
	return decodeCommand(t, status, out.Bytes(), stderr.Bytes())
}

func mixedRateOrder(t *testing.T) (string, orderEstimate) {
	t.Helper()
	root := pricedOrderProject(t)
	commitIntake(t, root, addProgramScene("08", "07"), "Write a second distinct dialogue request")
	const requests = keeperRequests + ` + production.compile(project.scene("08"))`
	const fields = `{"provider": r.summary()["provider"], "model": r.summary()["model"], "digest": r.digest, "estimate_micros": r.estimate_micros, "action": r.action}`
	compiled := evalAt[[]struct {
		Provider, Model, Digest, Action string
		Estimate                        *int64 `json:"estimate_micros"`
	}](t, root, previewTime, `[`+fields+` for r in `+requests+`]`)
	dramaDigests := make(map[string]bool)
	for _, request := range compiled {
		if request.Provider != "openrouter" || request.Estimate == nil || *request.Estimate <= 0 || request.Action != "record" || request.Digest == "" {
			t.Fatalf("fixture must compile orderable requests with built-in prices, got %+v", compiled)
		}
		if request.Model == orderOpenRouterDrama {
			dramaDigests[request.Digest] = true
		} else if request.Model != orderOpenRouterSeed {
			t.Fatalf("fixture compiled an unexpected model: %s", request.Model)
		}
	}
	if len(compiled) != 4 || len(dramaDigests) != 2 {
		t.Fatalf("fixture must have two distinct Drama requests and two Seed effects, got %+v", compiled)
	}
	const label = "Two lines with unavailable rates and two priced effects"
	result := runOrderWithRates(t, root, "report("+orderExpression(requests, label)+".summary())", func(provider, model string) bool {
		return provider != "openrouter" || model != orderOpenRouterDrama
	})
	preview := decodePreview(t, result)
	order := reportOrder(t, preview)
	if !strings.HasPrefix(order.ID, "order_") || len(preview.Changes) != 0 || order.Label != label {
		t.Fatalf("expected an addressable order without a staged change, got %s", result.body)
	}
	return root, order
}

func unpricedPerformanceParts(t *testing.T, order orderEstimate) []partEstimate {
	t.Helper()
	if len(order.Parts) != 4 {
		t.Fatalf("expected all four requests to be orderable, got %+v", order.Parts)
	}
	var performances []partEstimate
	for _, part := range order.Parts {
		if part.Job != "performance" && !strings.HasSuffix(part.Job, ":performance") {
			continue
		}
		if part.Estimate != nil || part.reference() == "" {
			t.Fatalf("expected an identifiable part with no price, got %+v", part)
		}
		performances = append(performances, part)
	}
	if len(performances) != 2 || performances[0].reference() == performances[1].reference() {
		t.Fatalf("expected two distinct unpriced parts, got %+v", performances)
	}
	requirePlanAmount(t, "known bell estimate", orderPartForJob(t, order, "bell").Estimate, 1000)
	requirePlanAmount(t, "known steps estimate", orderPartForJob(t, order, "steps").Estimate, 2000)
	return performances
}

func Test_CUE_586_UnpricedPartsRequireAcknowledgmentAndSufficientReserve(t *testing.T) {
	root, order := mixedRateOrder(t)
	unpricedPerformanceParts(t, order)
	setOrderBudget(t, root, previewTime, mixedOrderLimit)
	const minimumReserve = 3000 + 2*unpricedPartAmount
	amount := strconv.Itoa(unpricedPartAmount)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, 4500, "Authorize these four requests"), `unpriced|without a price|no (usable |historical )?(price|rate)`)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, minimumReserve-1, "Authorize these four requests", "--unpriced", amount), `estimate|insufficient|minimum|too (small|low)|below|at least`)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, mixedOrderLimit+1, "Authorize these four requests", "--unpriced", amount), `available|budget|limit`)
	if stored := viewOrder(t, root, previewTime, order.ID); stored.Grant != nil {
		t.Fatalf("refused requests left a grant: %+v", stored.Grant)
	}
	const reason = "Authorize the estimates and a separate amount for each missing rate"
	requireOrderGrant(t, authorOrderGrant(t, root, previewTime, order.ID, minimumReserve, reason, "--unpriced", amount),
		order.ID, reason, minimumReserve, previewTime.Add(orderExpiry))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), mixedOrderLimit, 0, 0, mixedOrderLimit, 0)
}

func Test_CUE_586_UnavailableRateDoesNotMakeOverflowOrderable(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, `project.scene("07").ambience("tide", description="A long synthetic tide", id="tide", duration_ms=3000000000000000000)`,
		"Write a cue with an out-of-range suggested reserve")
	const tide = `[r for r in ` + keeperRequests + ` if r.job == "tide"]`
	compiled := evalAt[[]explicitRequest](t, root, previewTime, requestFields(tide))
	if len(compiled) != 1 || compiled[0].Action != "unpriced" || compiled[0].Digest == "" {
		t.Fatalf("fixture must compile a request with an overflowing suggested reserve, got %+v", compiled)
	}
	requirePlanAmount(t, "representable estimate", compiled[0].Estimate, 7500000000000000000)
	result := runOrderWithRates(t, root, "report("+orderExpression(tide, "Overflow for an unavailable rate")+".summary())", func(provider, model string) bool {
		return provider != "openrouter" || model != orderOpenRouterSeed
	})
	requireOrderRefusal(t, result, `range|overflow`)
	if orders := evalAt[[]orderEstimate](t, root, previewTime, "project.orders"); len(orders) != 0 {
		t.Errorf("overflow left an addressable order: %+v", orders)
	}
}

func Test_CUE_589_UnpricedPartsKeepTheirOwnHoldsWithinTheMixedReserve(t *testing.T) {
	root, order := mixedRateOrder(t)
	unpricedPerformanceParts(t, order)
	setOrderBudget(t, root, previewTime, mixedOrderLimit)
	amount := strconv.Itoa(unpricedPartAmount)
	for _, holds := range []struct{ bell, steps int64 }{{1125, 2250}, {1250, 2500}} {
		reserve := holds.bell + holds.steps + 2*unpricedPartAmount
		t.Run(strconv.FormatInt(reserve, 10), func(t *testing.T) {
			const reason = "Assign fixed amounts for missing prices and share the rest between the effects"
			requireOrderGrant(t, authorOrderGrant(t, root, previewTime, order.ID, reserve, reason, "--unpriced", amount),
				order.ID, reason, reserve, previewTime.Add(orderExpiry))
			stored := viewOrder(t, root, previewTime, order.ID)
			for _, part := range unpricedPerformanceParts(t, stored) {
				requirePlanAmount(t, part.reference()+" hold", part.Hold, unpricedPartAmount)
			}
			requirePlanAmount(t, "bell hold", orderPartForJob(t, stored, "bell").Hold, holds.bell)
			requirePlanAmount(t, "steps hold", orderPartForJob(t, stored, "steps").Hold, holds.steps)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), mixedOrderLimit, 0, 0, mixedOrderLimit, 0)
		})
	}
}
