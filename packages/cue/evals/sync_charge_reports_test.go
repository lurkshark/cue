package evals_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/providers"
)

func recordHasNumber(record map[string]any, want float64) bool {
	for _, value := range record {
		switch v := value.(type) {
		case float64:
			if v == want {
				return true
			}
		case string:
			if n, err := strconv.ParseFloat(v, 64); err == nil && n == want {
				return true
			}
		case map[string]any:
			if recordHasNumber(v, want) {
				return true
			}
		}
	}
	return false
}

func Test_CUE_620_SyncComparesLivePricesWithHistoricalRatesWithoutRepricingOrders(t *testing.T) {
	root := pricedOrderProject(t)
	before := evalAt[json.RawMessage](t, root, previewTime, planAll)
	order := createOrder(t, root, previewTime, orderPartRequests, "Freeze historical estimates before pricing")
	requirePlanAmount(t, "historical effects estimate", order.Estimate, 3000)
	router, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), nil)
	if !slices.Contains(traffic.prices, "openrouter") {
		t.Errorf("sync made no anonymous OpenRouter price read: %s", router.body)
	}
	for _, rate := range []struct {
		model            string
		live, historical float64
	}{
		{providers.OpenRouterSeedModel, 0.031415, 0.0025},
		{providers.OpenRouterDramaModel, 0.000087, 0.00001},
	} {
		if !containsDeliveryRecord(router.body, func(row map[string]any) bool {
			return row["model"] == rate.model &&
				(recordHasNumber(row, rate.live) || recordHasNumber(row, rate.live*1e6)) &&
				(recordHasNumber(row, rate.historical) || recordHasNumber(row, rate.historical*1e6))
		}) {
			t.Errorf("missing an adjacent live and historical rate for %s: %s", rate.model, router.body)
		}
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, planAll), before)
	requirePlanAmount(t, "existing order estimate after sync", viewOrder(t, root, previewTime, order.ID).Estimate, 3000)
	later := createOrder(t, root, previewTime, orderPartRequests, "Order prepared after reading current rates")
	requirePlanAmount(t, "new order estimate after sync", later.Estimate, 3000)

	falRoot := recordingProject(t, "integrated-fal@1", "")
	permittedPlanningReference(t, falRoot)
	falBefore := evalAt[json.RawMessage](t, falRoot, previewTime, planAll)
	fal, traffic := runChargeSync(t, falRoot, "", falPricingKey, syncPriceCatalog(), syncFalCatalog(), nil)
	if !slices.Contains(traffic.prices, "fal") || !containsDeliveryRecord(fal.body, func(row map[string]any) bool {
		return row["model"] == providers.FalSeedModel &&
			(recordHasNumber(row, 0.052) || recordHasNumber(row, 52000)) &&
			(recordHasNumber(row, 0.0025) || recordHasNumber(row, 2500))
	}) {
		t.Errorf("sync must report the live fal rate next to Cue's historical rate: %s", fal.body)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, falRoot, previewTime, planAll), falBefore)
}

func Test_CUE_621_SyncReportsSanitizedProviderErrorsAndContinues(t *testing.T) {
	for _, test := range []struct {
		name, falKey, provider string
		routerPrice, falPrice  chargeReply
	}{
		{"missing-key", "", "fal", syncPriceCatalog(), syncFalCatalog()},
		{"rejected-login", falPricingKey, "fal", syncPriceCatalog(), chargeReply{status: http.StatusUnauthorized, body: falPricingKey}},
		{"redirect", falPricingKey, "openrouter", chargeReply{status: http.StatusFound, body: submitFixtureKey}, syncFalCatalog()},
		{"malformed", falPricingKey, "openrouter", chargeReply{status: http.StatusOK, body: `{"data":"` + submitFixtureKey}, syncFalCatalog()},
		{"oversized", falPricingKey, "openrouter", chargeReply{status: http.StatusOK, body: syncPriceCatalog().body + strings.Repeat(" ", (1<<20)+1)}, syncFalCatalog()},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := recordingProject(t, "layered-fal@1", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)
`)
			setOrderBudget(t, root, previewTime, chargeBudgetLimit)
			const id = "generation-while-pricing-fails"
			order, _ := submitChargeFixture(t, root, performanceRequests, id, "recorded", 460)
			result, traffic := runChargeSync(t, root, submitFixtureKey, test.falKey, test.routerPrice, test.falPrice, func(generation string, _ int) chargeReply {
				if generation == id {
					return bill(id, "0.0008")
				}
				return chargeReply{}
			})
			if !containsDeliveryRecord(result.body, func(row map[string]any) bool {
				if row["provider"] != test.provider {
					return false
				}
				errorCode, _ := row["code"].(string)
				if issue, ok := row["error"].(map[string]any); ok {
					errorCode, _ = issue["code"].(string)
				}
				return errorCode != ""
			}) {
				t.Errorf("sync omitted the error for %s after %s: %s", test.provider, test.name, result.body)
			}
			if !slices.Equal(traffic.bills, []string{id}) {
				t.Errorf("sync must still read the bill after a %s pricing error, got %q: %s", test.name, traffic.bills, result.body)
			}
			other := "openrouter"
			if test.provider == "openrouter" {
				other = "fal"
			}
			if !slices.Contains(traffic.prices, other) || test.falKey == "" && slices.Contains(traffic.prices, "fal") {
				t.Errorf("price reads after %s = %q, should include %s", test.name, traffic.prices, other)
			}
			requirePlanAmount(t, "charge settled despite the pricing failure", viewOrder(t, root, previewTime, order.ID).Parts[0].Charge, 800)
		})
	}
}

func Test_CUE_622_SettledUnrecordedRequestCanOnlyBeSentWithANewOrderAndGrant(t *testing.T) {
	for _, state := range []string{"failed", "uncertain"} {
		t.Run(state, func(t *testing.T) {
			root := pricedOrderProject(t)
			setOrderBudget(t, root, previewTime, chargeBudgetLimit)
			first, part := submitChargeFixture(t, root, bellRequests, "", state, 1000)
			successJSON[json.RawMessage](t, attestCharge(t, root, part.reference(), 800, "Reconcile the unrecorded request"))
			old := submitAt(t, root, first, previewTime, rejectSubmitTraffic(t))
			orderSubmittedParts(t, old, false)
			assertSubmitState(t, old, first.Parts[0], state)

			later := createOrder(t, root, previewTime, bellRequests, "Order the same request after charge settlement")
			if first.ID == later.ID || first.Parts[0].reference() == later.Parts[0].reference() {
				t.Fatal("repeat purchase must use a new order and part")
			}
			refused := submitAt(t, root, later, previewTime, rejectSubmitTraffic(t))
			assertSubmitRefusal(t, refused, later.Parts[0], "grant")
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 800, 0, chargeBudgetLimit-800, 0)
			authorizeSubmit(t, root, later, 1000)
			audio := fixtureSpeech(t)
			recorded := submitAt(t, root, later, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", audio))
			orderSubmittedParts(t, recorded, true)
			checkProviderTake(t, root, assertSubmitState(t, recorded, later.Parts[0], "recorded"), audio)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 800, 1000, chargeBudgetLimit-1800, 0)
		})
	}
}

func Test_CUE_622_SettlementCannotReplaceAKeptRecording(t *testing.T) {
	f := newRecoveryFixture(t)
	later := createOrder(t, f.root, previewTime, bellRequests, "Different order for the same request")
	authorizeSubmit(t, f.root, later, 1000)
	f.refuseReceiptWrites(t)
	f.submitArrival(t, f.order, f.audio, "")
	successJSON[json.RawMessage](t, attestCharge(t, f.root, f.part().reference(), 800, "Reconcile the kept recording"))
	at := previewTime.Add(3 * time.Minute)
	refused := submitAt(t, f.root, later, at, rejectSubmitTraffic(t))
	assertDuplicateNamesPart(t, refused, later.Parts[0], f.part())
	f.allowReceiptWrites(t)
	recovered := submitAt(t, f.root, f.order, at, rejectSubmitTraffic(t))
	orderSubmittedParts(t, recovered, true)
	checkProviderTake(t, f.root, assertSubmitState(t, recovered, f.part(), "recorded"), f.audio)
	assertOrderBudget(t, readOrderBudget(t, f.root, at), 10000, 800, 0, 9200, 0)
}

type externalCharge struct {
	Provider     string
	GenerationID string `json:"generation_id"`
	Micros       *int64 `json:"charge_micros"`
}

type scriptChargeBudget struct {
	orderBudget
	External []externalCharge `json:"external_charges"`
}

func readScriptChargeBudget(t *testing.T, root string) scriptChargeBudget {
	t.Helper()
	return evalValue[scriptChargeBudget](t, callInNewProcess(t, root, previewTime, "eval", "project.budget()"))
}

func assertExternalCharges(t *testing.T, budget scriptChargeBudget, expected map[string]int64) {
	t.Helper()
	actual := make(map[string]int64, len(budget.External))
	for _, charge := range budget.External {
		id := charge.Provider + ":" + charge.GenerationID
		if charge.Micros == nil {
			t.Errorf("external charge %q omitted its amount", id)
			continue
		}
		if _, duplicate := actual[id]; duplicate {
			t.Errorf("external charge %q is listed twice", id)
		}
		actual[id] = *charge.Micros
	}
	if !maps.Equal(actual, expected) {
		t.Errorf("external ledger = %v, want %v", actual, expected)
	}
}

func Test_CUE_623_OutsideChargesReduceAvailabilityWithoutAnOrderAndAcceptZero(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	before := evalAt[json.RawMessage](t, root, previewTime, `{"orders": project.orders, "takes": `+authoringScene+`.selected_takes}`)
	const paid, zero = "openrouter:provider-playground", "fal:provider-zero"
	successJSON[json.RawMessage](t, attestCharge(t, root, paid, 3200, "Report a synthetic playground charge"))
	successJSON[json.RawMessage](t, attestCharge(t, root, zero, 0, "Report a free synthetic provider request"))
	budget := readScriptChargeBudget(t, root)
	assertExternalCharges(t, budget, map[string]int64{paid: 3200, zero: 0})
	assertOrderBudget(t, budget.orderBudget, chargeBudgetLimit, 3200, 0, chargeBudgetLimit-3200, 0)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 3200, 0, chargeBudgetLimit-3200, 0)
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, `{"orders": project.orders, "takes": `+authoringScene+`.selected_takes}`), before)
}

func Test_CUE_624_OutsideChargesAreUniqueByProviderAndGeneration(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const router, fal = "openrouter:shared-offline-id", "fal:shared-offline-id"
	first := attestCharge(t, root, router, 5, "First synthetic receipt")
	successJSON[json.RawMessage](t, first)
	successJSON[json.RawMessage](t, attestCharge(t, root, fal, 7, "Different provider with the same ID"))
	again := attestCharge(t, root, router, 5, "Replay the same reported amount")
	successJSON[json.RawMessage](t, again)
	if first.projectIdentity != again.projectIdentity {
		t.Errorf("replaying the same external charge changed the project identity: %+v to %+v", first.projectIdentity, again.projectIdentity)
	}
	scriptFailure(t, attestCharge(t, root, router, 7, "Try to replace the earlier amount"), "CHARGE_CONFLICT")
	budget := readScriptChargeBudget(t, root)
	assertExternalCharges(t, budget, map[string]int64{router: 5, fal: 7})
	assertOrderBudget(t, budget.orderBudget, chargeBudgetLimit, 12, 0, chargeBudgetLimit-12, 0)
}

func Test_CUE_625_OutsideChargeNamesTheExistingOwningPart(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const id = "already-owned-bill-id"
	_, part := submitChargeFixture(t, root, bellRequests, id, "recorded", 1000)
	conflict := attestCharge(t, root, "openrouter:"+id, 800, "Try to report a part bill as outside spending")
	scriptFailure(t, conflict, "CHARGE_BELONGS_TO_PART")
	if !strings.Contains(string(conflict.body), part.reference()) {
		t.Errorf("outside charge refusal must name %s: %s", part.reference(), conflict.body)
	}
	assertExternalCharges(t, readScriptChargeBudget(t, root), nil)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), chargeBudgetLimit, 0, 1000, chargeBudgetLimit-1000, 0)
}

func Test_CUE_626_LatePartOwnershipRemovesTheOutsideChargeBeforeBilling(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	const id, router, other = "later-linked", "openrouter:later-linked", "fal:later-linked"
	successJSON[json.RawMessage](t, attestCharge(t, root, router, 1777, "Report the initially unlinked provider receipt"))
	successJSON[json.RawMessage](t, attestCharge(t, root, other, 222, "Report an unrelated charge with the same ID at another provider"))
	before := readScriptChargeBudget(t, root)
	assertExternalCharges(t, before, map[string]int64{router: 1777, other: 222})
	assertOrderBudget(t, before.orderBudget, chargeBudgetLimit, 1999, 0, chargeBudgetLimit-1999, 0)

	order, part := submitChargeFixture(t, root, bellRequests, id, "recorded", 1000)
	linked := readScriptChargeBudget(t, root)
	assertExternalCharges(t, linked, map[string]int64{other: 222})
	assertOrderBudget(t, linked.orderBudget, chargeBudgetLimit, 222, 1000, chargeBudgetLimit-1222, 0)
	if part.Charge != nil {
		t.Errorf("later ownership must preserve the part's hold until provider billing completes: %+v", part)
	}
	result, traffic := runChargeSync(t, root, submitFixtureKey, falPricingKey, syncPriceCatalog(), syncFalCatalog(), func(generation string, _ int) chargeReply {
		if generation == id {
			return bill(id, "0.0008")
		}
		return chargeReply{}
	})
	if !slices.Equal(traffic.bills, []string{id}) {
		t.Errorf("linked part's billing reads = %q, want %q: %s", traffic.bills, id, result.body)
	}
	requirePlanAmount(t, "linked part's confirmed provider charge", viewOrder(t, root, previewTime, order.ID).Parts[0].Charge, 800)
	after := readScriptChargeBudget(t, root)
	assertExternalCharges(t, after, map[string]int64{other: 222})
	assertOrderBudget(t, after.orderBudget, chargeBudgetLimit, 1022, 0, chargeBudgetLimit-1022, 0)
}

func Test_CUE_627_DeliveryListsItsOwnChargesAndHoldsWithoutFailingIntactAudio(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)
`)
	setOrderBudget(t, root, previewTime, chargeBudgetLimit)
	_, narration := submitChargeFixture(t, root, performanceRequests, "", "recorded", 460)
	_, bell := submitChargeFixture(t, root, bellRequests, "", "recorded", 1000)
	audition := createOrder(t, root, previewTime, "["+auditionExpression(keeperVoice, `"This private voice audition is outside the program."`, "")+"]", "An unrelated audition")
	authorizeSubmit(t, root, audition, *audition.Estimate)
	unrelated := submitChargeOrder(t, root, audition, "", "failed", *audition.Estimate)
	commitIntake(t, root, editScene+`scene.place(scene.track("bell"), id="placed-bell", at_ms=140)`, "Place the recorded bell in the delivery")
	approveDecisionTargets(t, root, bell.Take)
	approveDeliveryScenes(t, root, "07")
	render := programRenderRef(t, renderProgram(t, root))
	ref := applyPublication(t, root, render)
	query := deliveryReport(ref)
	before := evalAt[json.RawMessage](t, root, previewTime, query)

	assertDeliveryMoney := func(report json.RawMessage, part submittedPart, field string, micros int64) {
		t.Helper()
		if !containsDeliveryRecord(report, func(row map[string]any) bool {
			return (containsValue(row, part.reference()) || containsValue(row, part.Take)) && row[field] == float64(micros)
		}) {
			t.Errorf("delivery must report %d in %s for %s (%s): %s", micros, field, part.reference(), part.Take, report)
		}
	}
	assertDeliveryMoney(before, narration, "hold_micros", 460)
	assertDeliveryMoney(before, bell, "hold_micros", 1000)
	successJSON[json.RawMessage](t, attestCharge(t, root, narration.reference(), 712, "Report the delivery recording's confirmed cost"))
	successJSON[json.RawMessage](t, attestCharge(t, root, unrelated.reference(), 1599, "Report a failed request outside the delivered audio"))
	after := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", query))
	assertDeliveryMoney(after, narration, "charge_micros", 712)
	assertDeliveryMoney(after, bell, "hold_micros", 1000)
	var media struct{ Media string }
	requireOK(t, json.Unmarshal(after, &media))
	if media.Media != "intact" || hasDeliveryFinding(after, []string{ref, narration.Take, bell.Take}, "damag") {
		t.Errorf("an open hold must leave intact delivery audio intact: %s", after)
	}
	if containsExactValue(after, unrelated.reference()) || containsDeliveryRecord(after, func(row map[string]any) bool {
		return row["charge_micros"] == float64(1599) || row["hold_micros"] == float64(*audition.Estimate)
	}) {
		t.Errorf("delivery must not include a failed request without a recording in the delivery: %s", after)
	}
}
