package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
	"github.com/lurkshark/cue/packages/providers"
)

const (
	chargeBudgetLimit  = 100000
	falPricingKey      = "offline-sync-fal-key-179520e2"
	openRouterPriceURL = "https://openrouter.ai/api/v1/models?output_modalities=speech"
	falPricingURL      = "https://api.fal.ai/v1/models/pricing"
)

type chargeReply struct {
	status int
	body   string
	err    error
}

func (reply chargeReply) response() (*http.Response, error) {
	if reply.err != nil {
		return nil, reply.err
	}
	return speechResponse(reply.status, "application/json", []byte(reply.body)), nil
}

func bill(id, usd string) chargeReply {
	return chargeReply{status: http.StatusOK, body: fmt.Sprintf(`{"data":{"id":%q,"total_cost":%s}}`, id, usd)}
}

func syncPriceCatalog() chargeReply {
	return chargeReply{status: http.StatusOK, body: fmt.Sprintf(
		`{"data":[{"id":%q,"pricing":{"completion":"0.031415"}},{"id":%q,"pricing":{"prompt":"0.000087"}}]}`,
		providers.OpenRouterSeedModel, providers.OpenRouterDramaModel)}
}

func syncFalCatalog() chargeReply {
	return chargeReply{status: http.StatusOK, body: fmt.Sprintf(
		`{"prices":[{"endpoint_id":%q,"unit_price":0.052,"unit":"second","currency":"USD"}]}`, providers.FalSeedModel)}
}

type syncTraffic struct {
	mutex  sync.Mutex
	bills  []string
	prices []string
}

func runChargeSync(t *testing.T, root, routerKey, falKey string, routerPrice, falPrice chargeReply, lookup func(string, int) chargeReply, args ...string) (commandResult, *syncTraffic) {
	t.Helper()
	traffic := &syncTraffic{}
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		traffic.mutex.Lock()
		defer traffic.mutex.Unlock()
		auth := req.Header.Get("Authorization")
		if req.Method != http.MethodGet || req.Body != nil || req.URL.User != nil {
			t.Errorf("sync sent a request other than a bodyless read: %s %s", req.Method, req.URL.Redacted())
			return nil, errors.New("unexpected sync request")
		}
		switch {
		case req.URL.String() == openRouterPriceURL && auth == "":
			traffic.prices = append(traffic.prices, "openrouter")
			if routerPrice.status == http.StatusFound {
				response, err := routerPrice.response()
				response.Header.Set("Location", "https://invalid.example/redirect/"+submitFixtureKey)
				return response, err
			}
			return routerPrice.response()
		case req.URL.Scheme+"://"+req.URL.Host+req.URL.Path == falPricingURL &&
			req.URL.Query().Get("endpoint_id") == providers.FalSeedModel && len(req.URL.Query()) == 1 &&
			falKey != "" && auth == "Key "+falKey:
			traffic.prices = append(traffic.prices, "fal")
			return falPrice.response()
		case req.URL.Scheme == "https" && req.URL.Host == "openrouter.ai" && req.URL.Path == "/api/v1/generation" &&
			routerKey != "" && auth == "Bearer "+routerKey && len(req.URL.Query()) == 1 && len(req.URL.Query()["id"]) == 1:
			id := req.URL.Query().Get("id")
			traffic.bills = append(traffic.bills, id)
			n := 0
			for _, seen := range traffic.bills {
				if seen == id {
					n++
				}
			}
			if lookup != nil {
				reply := lookup(id, n)
				if reply.status != 0 || reply.err != nil {
					return reply.response()
				}
			}
		}
		t.Errorf("unexpected sync request to %s%s", req.URL.Host, req.URL.Path)
		return nil, errors.New("unexpected offline sync read")
	})
	getenv := func(name string) string {
		switch name {
		case "OPENROUTER_API_KEY":
			return routerKey
		case "FAL_KEY":
			return falKey
		default:
			return ""
		}
	}
	var out, progress bytes.Buffer
	status := cue.RunWith(append([]string{"--project", root, "sync"}, args...), strings.NewReader(""), &out, &progress,
		getenv, time.Now, transport)
	for _, secret := range []string{submitFixtureKey, falPricingKey} {
		if strings.Contains(out.String(), secret) || strings.Contains(progress.String(), secret) {
			t.Error("sync output contains a provider key")
		}
	}
	return decodeCommand(t, status, out.Bytes(), progress.Bytes()), traffic
}

func submitChargeFixture(t *testing.T, root, requests, generation, state string, hold int64) (orderEstimate, submittedPart) {
	t.Helper()
	order := createOrder(t, root, previewTime, requests, "Synthetic provider charge fixture")
	requirePlanAmount(t, "single-part order estimate", order.Estimate, hold)
	authorizeSubmit(t, root, order, hold)
	return order, submitChargeOrder(t, root, order, generation, state, hold)
}

func submitChargeOrder(t *testing.T, root string, order orderEstimate, generation, state string, hold int64) submittedPart {
	t.Helper()
	var response *http.Response
	switch state {
	case "recorded":
		response = speechResponse(http.StatusOK, "audio/mpeg", fixtureSpeech(t))
	case "failed":
		response = speechResponse(http.StatusBadRequest, "application/json", []byte(`{"error":{"message":"Synthetic input rejection"}}`))
	case "uncertain":
		response = speechResponse(http.StatusOK, "audio/mpeg", []byte("unusable synthetic audio"))
	default:
		t.Fatalf("unsupported submitted fixture state %q", state)
	}
	if generation != "" {
		response.Header.Set("X-Generation-Id", generation)
	}
	result := submitAt(t, root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		if _, err := speechRequest(req); err != nil {
			t.Error(err)
			return nil, err
		}
		return response, nil
	})
	orderSubmittedParts(t, result, state == "recorded")
	part := assertSubmitState(t, result, order.Parts[0], state)
	requirePlanAmount(t, "submitted part hold", part.Hold, hold)
	if generation != "" && !containsExactValue(result.body, generation) {
		t.Fatalf("submit must retain the generation ID %q for billing: %s", generation, result.body)
	}
	return part
}

func attestCharge(t *testing.T, root, target string, micros int64, reason string) commandResult {
	t.Helper()
	return callScript(t, root, "", previewTime, "", "attest", "charge", target, strconv.FormatInt(micros, 10), "--reason", reason)
}

func syncBudget(t *testing.T, result commandResult) orderBudget {
	t.Helper()
	var report struct{ Budget orderBudget }
	requireOK(t, json.Unmarshal(result.body, &report))
	return report.Budget
}

func Test_CUE_615_SyncMatchesGenerationAndRoundsUpWhileLeavingInvalidBillsOpen(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, authoringScene+`.effect("tap", description="A light tap on wood", id="tap", duration_ms=200)`, "Add one more independently billable effect")
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const (
		wrong  = "synthetic-wrong"
		bad    = "synthetic-amount"
		absent = "synthetic-absent"
		good   = "synthetic/good+id&one"
	)
	wrongOrder, wrongPart := submitChargeFixture(t, root, bellRequests, wrong, "recorded", 1000)
	badOrder, badPart := submitChargeFixture(t, root, `[r for r in `+keeperRequests+` if r.job == "steps"]`, bad, "recorded", 2000)
	absentOrder, absentPart := submitChargeFixture(t, root, `[r for r in `+keeperRequests+` if r.job == "tap"]`, absent, "recorded", 500)
	goodOrder, goodPart := submitChargeFixture(t, root, performanceRequests, good, "recorded", 460)
	lookup := func(id string, _ int) chargeReply {
		switch id {
		case wrong:
			return bill("a-different-generation", "0.020001")
		case bad:
			return bill(id, `"broken"`)
		case absent:
			return chargeReply{status: http.StatusNotFound, body: `{}`}
		case good:
			return bill(id, "0.0004601")
		}
		return chargeReply{}
	}
	result, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), lookup)
	if want := []string{wrong, bad, absent, good}; !slices.Equal(traffic.bills, want) {
		t.Errorf("sync billing reads = %q, want %q in ledger order: %s", traffic.bills, want, result.body)
	}
	for _, open := range []struct {
		order orderEstimate
		part  submittedPart
		hold  int64
	}{
		{wrongOrder, wrongPart, 1000}, {badOrder, badPart, 2000}, {absentOrder, absentPart, 500},
	} {
		part := viewOrder(t, root, previewTime, open.order.ID).Parts[0]
		if part.Charge != nil || !containsExactValue(result.body, open.part.reference()) {
			t.Errorf("sync must list %s as open and keep its charge unsettled: %+v, %s", open.part.reference(), part, result.body)
		}
		requirePlanAmount(t, "unsettled order hold", part.Hold, open.hold)
	}
	requirePlanAmount(t, "rounded settlement", viewOrder(t, root, previewTime, goodOrder.ID).Parts[0].Charge, 461)
	if !containsExactValue(result.body, goodPart.reference()) {
		t.Errorf("sync must identify the settled part %s: %s", goodPart.reference(), result.body)
	}
	assertOrderBudget(t, syncBudget(t, result), chargeBudgetLimit, 461, 3500, chargeBudgetLimit-3961, 1)
}

func Test_CUE_616_WaitRetriesOnlyTemporaryBillsAndSkipsSettledParts(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, authoringScene+`.effect("tap", description="A light tap on wood", id="tap", duration_ms=200)`, "Add one more independently billable effect")
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const permanent, temporary, paid, outstanding = "permanent-id", "temporary-id", "paid-id", "still-open-id"
	submitChargeFixture(t, root, bellRequests, permanent, "recorded", 1000)
	retry, _ := submitChargeFixture(t, root, `[r for r in `+keeperRequests+` if r.job == "steps"]`, temporary, "recorded", 2000)
	submitChargeFixture(t, root, performanceRequests, paid, "recorded", 460)
	submitChargeFixture(t, root, `[r for r in `+keeperRequests+` if r.job == "tap"]`, outstanding, "recorded", 500)
	unsent := createOrder(t, root, previewTime, "["+auditionExpression(keeperVoice, `"Read this only when a submit command runs."`, "")+"]", "An authorized order unrelated to sync")
	authorizeSubmit(t, root, unsent, *unsent.Estimate)
	before := viewOrder(t, root, previewTime, unsent.ID).Parts[0]
	requirePlanAmount(t, "unsent part's grant allocation", before.Hold, *unsent.Estimate)
	waited := time.Now()
	result, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(id string, n int) chargeReply {
		switch id {
		case permanent:
			return bill("wrong-generation", "0.0007")
		case paid:
			return bill(id, "0.0004")
		case temporary:
			if n == 1 {
				return chargeReply{status: http.StatusBadGateway, body: `{}`}
			}
			return bill(id, "0.0019")
		case outstanding:
			return chargeReply{status: http.StatusServiceUnavailable, body: `{}`}
		}
		return chargeReply{}
	}, "--wait", "1")
	wantPrefix := []string{permanent, temporary, paid, outstanding, temporary, outstanding}
	if len(traffic.bills) < len(wantPrefix) || !slices.Equal(traffic.bills[:len(wantPrefix)], wantPrefix) {
		t.Errorf("sync wait reads = %q, want prefix %q: %s", traffic.bills, wantPrefix, result.body)
	} else if rest := traffic.bills[len(wantPrefix):]; slices.ContainsFunc(rest, func(id string) bool { return id != outstanding }) {
		t.Errorf("only the still-retryable generation may remain in later rounds: %q", traffic.bills)
	}
	if elapsed := time.Since(waited); elapsed < 900*time.Millisecond || elapsed > 4*time.Second {
		t.Errorf("sync --wait 1 returned in %v with a retryable part still open", elapsed)
	}
	requirePlanAmount(t, "retried settlement", viewOrder(t, root, previewTime, retry.ID).Parts[0].Charge, 1900)
	result, traffic = runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(id string, _ int) chargeReply {
		return chargeReply{status: http.StatusNotFound, body: `{}`}
	})
	if want := []string{permanent, outstanding}; !slices.Equal(traffic.bills, want) {
		t.Errorf("later sync should only read open generations %q, got %q: %s", want, traffic.bills, result.body)
	}
	if part := viewOrder(t, root, previewTime, unsent.ID).Parts[0]; part.State != before.State || part.Charge != nil {
		t.Errorf("sync changed unsent part %s from %q or charged it: %+v", part.reference(), before.State, part)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 2300, 1500, chargeBudgetLimit-3800, 0)
}

func Test_CUE_617_ManualChargeIsIdempotentAndKeepsUnrecordedStates(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	for _, test := range []struct {
		name, requests, state string
		hold, paid            int64
	}{
		{"zero", bellRequests, "failed", 1000, 0},
		{"positive", performanceRequests, "uncertain", 460, 170},
	} {
		t.Run(test.name, func(t *testing.T) {
			order, part := submitChargeFixture(t, root, test.requests, "", test.state, test.hold)
			reason := "Report the synthetic invoice"
			first := attestCharge(t, root, part.reference(), test.paid, reason)
			successJSON[json.RawMessage](t, first)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, test.paid, 0, chargeBudgetLimit-test.paid, 0)
			again := attestCharge(t, root, part.reference(), test.paid, "An idempotent replay with a different reason")
			successJSON[json.RawMessage](t, again)
			scriptFailure(t, attestCharge(t, root, part.reference(), test.paid+1, "Try to replace the recorded amount"), "")
			stored := viewOrder(t, root, previewTime, order.ID).Parts[0]
			requirePlanAmount(t, "reported charge", stored.Charge, test.paid)
			unchanged := submitAt(t, root, order, previewTime, rejectSubmitTraffic(t))
			part = assertSubmitState(t, unchanged, order.Parts[0], test.state)
			if part.Take != "" {
				t.Errorf("settling an unrecorded part produced take %s", part.Take)
			}
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, test.paid, 0, chargeBudgetLimit-test.paid, 0)
		})
	}
}

func Test_CUE_618_AttestationRequiresACompletedUnusableLookup(t *testing.T) {
	for _, test := range []struct {
		name     string
		unusable chargeReply
	}{
		{"no-record", chargeReply{status: http.StatusNotFound, body: `{}`}},
		{"no-cost", bill("manual-billing-id", "null")},
		{"invalid-cost", bill("manual-billing-id", `"invalid"`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := pricedOrderProject(t)
			setOrderBudget(t, root, previewTime, chargeBudgetLimit)
			const id = "manual-billing-id"
			_, part := submitChargeFixture(t, root, bellRequests, id, "recorded", 1000)
			refused := func() {
				t.Helper()
				result := attestCharge(t, root, part.reference(), 777, "Report a bill that Cue can still look up")
				diagnostic := scriptFailure(t, result, "")
				if !strings.Contains(diagnostic.Message, "cue sync") &&
					(!strings.Contains(diagnostic.Hint, "cue sync") || strings.Contains(diagnostic.Hint, "cue init PATH")) {
					t.Errorf("attestation refusal should direct the caller to cue sync: %s", result.body)
				}
				assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 0, 1000, chargeBudgetLimit-1000, 0)
			}
			refused()
			for _, reply := range []chargeReply{{status: http.StatusUnauthorized, body: `{}`}, {err: errors.New("synthetic offline disconnect")}, test.unusable} {
				_, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(generation string, _ int) chargeReply {
					if generation == id {
						return reply
					}
					return chargeReply{}
				})
				if !slices.Equal(traffic.bills, []string{id}) {
					t.Errorf("billing reads = %q, want %q", traffic.bills, id)
				}
				if reply != test.unusable {
					refused()
				}
			}
			successJSON[json.RawMessage](t, attestCharge(t, root, part.reference(), 777, "Report the cost the lookup could not supply"))
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 777, 0, chargeBudgetLimit-777, 0)
		})
	}
}

func Test_CUE_619_BudgetAgreesAfterSettlementAndAnInterruptedLookup(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	_, settled := submitChargeFixture(t, root, bellRequests, "", "failed", 1000)
	const id = "synthetic-interrupted-bill"
	submitChargeFixture(t, root, `[r for r in `+keeperRequests+` if r.job == "steps"]`, id, "recorded", 2000)
	attest := attestCharge(t, root, settled.reference(), 1300, "Report a confirmed cost above its original hold")
	successJSON[json.RawMessage](t, attest)
	result, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(generation string, _ int) chargeReply {
		if generation == id {
			return chargeReply{err: context.Canceled}
		}
		return chargeReply{}
	})
	if !slices.Equal(traffic.bills, []string{id}) {
		t.Errorf("billing interruption fixture was not exercised: %q", traffic.bills)
	}
	_, scripted := preview(t, root, previewTime, "report(project.budget())")
	if len(scripted.Reports) != 1 {
		t.Fatalf("script did not report the budget: %v", scripted.Reports)
	}
	var runBudget orderBudget
	requireOK(t, json.Unmarshal(scripted.Reports[0], &runBudget))
	for _, budget := range []orderBudget{
		syncBudget(t, attest), syncBudget(t, result), runBudget,
		evalValue[orderBudget](t, callInNewProcess(t, root, previewTime, "eval", "project.budget()")),
		successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget")),
	} {
		assertOrderBudget(t, budget, chargeBudgetLimit, 1300, 2000, chargeBudgetLimit-3300, 300)
	}
}
