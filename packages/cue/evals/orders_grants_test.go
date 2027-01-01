package evals_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const orderPartRequests = `[r for r in ` + keeperRequests + ` if r.job in ["bell", "steps"]]`
const orderExpiry = 7 * 24 * time.Hour

type orderEstimate struct {
	ID, Ref, Label, State, Guidance string
	ExpiresAt                       int64  `json:"expires_at"`
	Estimate                        *int64 `json:"estimate_micros"`
	Reserve                         *int64 `json:"reserve_micros"`
	UnpricedParts                   *int   `json:"unpriced_parts"`
	Parts                           []partEstimate
	Grant                           *orderGrant
}

type partEstimate struct {
	ID, Ref, Job, State, Guidance, Attempt string
	Estimate                               *int64 `json:"estimate_micros"`
	Reserve                                *int64 `json:"reserve_micros"`
	Hold                                   *int64 `json:"hold_micros"`
	Charge                                 *int64 `json:"charge_micros"`
}

func (p partEstimate) reference() string {
	if p.Ref != "" {
		return p.Ref
	}
	if strings.HasPrefix(p.ID, "part:") {
		return p.ID
	}
	if p.ID != "" {
		return "part:" + p.ID
	}
	return ""
}

type orderGrant struct {
	ID, Reason string
	Reserve    *int64 `json:"reserve_micros"`
	ExpiresAt  int64  `json:"expires_at"`
}

type orderBudget struct {
	Limit     *int64 `json:"limit_micros"`
	Confirmed *int64 `json:"confirmed_micros"`
	Held      *int64 `json:"held_micros"`
	Available *int64 `json:"available_micros"`
	Overrun   *int64 `json:"overrun_micros"`
}

func pricedOrderProject(t *testing.T) string {
	t.Helper()
	return recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A copper bell with a clear ring", id="bell", duration_ms=400)
scene.effect("steps", description="Two steps on a wooden floor", id="steps", duration_ms=800)
`)
}

func orderExpression(requests, label string) string {
	return "production.order(" + requests + ", label=" + strconv.Quote(label) + ")"
}

func orderLookup(id string) string {
	return "project.order(" + strconv.Quote(id) + ")"
}

func reportOrder(t *testing.T, output runPreview) orderEstimate {
	t.Helper()
	if len(output.Reports) != 1 {
		t.Fatalf("expected one order report, got %s", output.Reports)
	}
	var order orderEstimate
	requireOK(t, json.Unmarshal(output.Reports[0], &order))
	return order
}

func createOrder(t *testing.T, root string, now time.Time, requests, label string) orderEstimate {
	t.Helper()
	_, output := preview(t, root, now, "report("+orderExpression(requests, label)+".summary())")
	order := reportOrder(t, output)
	if !strings.HasPrefix(order.ID, "order_") || len(output.Changes) != 0 || len(order.Parts) == 0 || order.Label != label {
		t.Fatalf("expected an addressable order with parts and no staged change, got reports %s and changes %+v", output.Reports, output.Changes)
	}
	return order
}

func orderPartForJob(t *testing.T, order orderEstimate, job string) partEstimate {
	t.Helper()
	i := slices.IndexFunc(order.Parts, func(part partEstimate) bool {
		return part.Job == job || strings.HasSuffix(part.Job, ":"+job)
	})
	if i < 0 {
		t.Fatalf("order %s omitted part for %q: %+v", order.ID, job, order.Parts)
	}
	return order.Parts[i]
}

func viewOrder(t *testing.T, root string, now time.Time, id string) orderEstimate {
	t.Helper()
	return evalAt[orderEstimate](t, root, now, orderLookup(id)+".summary()")
}

func setOrderBudget(t *testing.T, root string, now time.Time, limit int64) orderBudget {
	t.Helper()
	return successJSON[orderBudget](t, callScript(t, root, "", now, "", "budget", strconv.FormatInt(limit, 10)))
}

func readOrderBudget(t *testing.T, root string, now time.Time) orderBudget {
	t.Helper()
	return successJSON[orderBudget](t, callScript(t, root, "", now, "", "budget"))
}

func assertOrderBudget(t *testing.T, got orderBudget, limit, confirmed, held, available, overrun int64) {
	t.Helper()
	requirePlanAmount(t, "budget limit", got.Limit, limit)
	requirePlanAmount(t, "budget confirmed charges", got.Confirmed, confirmed)
	requirePlanAmount(t, "budget holds", got.Held, held)
	requirePlanAmount(t, "budget available", got.Available, available)
	requirePlanAmount(t, "budget overrun", got.Overrun, overrun)
}

func authorOrderGrant(t *testing.T, root string, now time.Time, id string, reserve int64, reason string, flags ...string) commandResult {
	t.Helper()
	return callScript(t, root, "", now, "", append([]string{"grant", id, "--reserve", strconv.FormatInt(reserve, 10), "--reason", reason}, flags...)...)
}

func requireOrderGrant(t *testing.T, result commandResult, id, reason string, reserve int64, expiry time.Time) orderGrant {
	t.Helper()
	grant := successJSON[orderGrant](t, result)
	if grant.ID == "" || grant.Reason != reason || grant.ExpiresAt != expiry.UnixMilli() || !containsExactValue(result.body, id) {
		t.Errorf("grant must record its identity, order %q, reason %q and deadline %v, got %s", id, reason, expiry, result.body)
	}
	requirePlanAmount(t, "grant reserve", grant.Reserve, reserve)
	return grant
}

func requireOrderRefusal(t *testing.T, result commandResult, reason string) {
	t.Helper()
	diagnostic := scriptFailure(t, result, "")
	if !regexp.MustCompile("(?i)" + reason).MatchString(diagnostic.Code + " " + diagnostic.Message + " " + diagnostic.Hint) {
		t.Errorf("refusal should explain %s, got %s", reason, result.body)
	}
}

func Test_CUE_582_OrderFreezesRequestsAndDeduplicatesByDigest(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	_, reference := permittedPlanningReference(t, root)
	const facts = `{"model": r.summary()["model"], "provider": r.summary()["provider"], "prompt": r.prompt, "references": r.references}`
	want := evalAt[[]json.RawMessage](t, root, previewTime, `[`+facts+` for r in `+keeperRequests+`]`)
	if len(want) != 1 || !containsExactValue(want[0], reference) || !strings.Contains(string(want[0]), "The lantern is moving.") {
		t.Fatalf("fixture must compile a directed request with its permitted recording, got %s", want)
	}
	const sameRequest = keeperRequests + " + " + keeperRequests
	order := createOrder(t, root, previewTime, sameRequest, "Lantern performance")
	if len(order.Parts) != 1 || !regexp.MustCompile(`^part:p_[^:]+$`).MatchString(order.Parts[0].reference()) {
		t.Fatalf("repeated requests must produce one identifiable part, got %+v", order.Parts)
	}
	plan := evalAt[recordingPlan](t, root, previewTime, planAll)
	if plan.PurchaseEstimate == nil || plan.PurchaseReserve == nil {
		t.Fatalf("fixture must have exactly one priced purchase: %+v", plan)
	}
	requirePlanAmount(t, "one purchase estimate", order.Estimate, *plan.PurchaseEstimate)
	requirePlanAmount(t, "one purchase suggested reserve", order.Reserve, *plan.PurchaseReserve)
	const changedWords = `project.scene("07").line("opening").set_text("The lantern is still.\u00a0Wait!")`
	commitIntake(t, root, changedWords, "Change the performance after preparing the order")
	lookup := orderLookup(order.ID)
	expired := previewTime.Add(orderExpiry)
	stored := evalValue[orderEstimate](t, callInNewProcess(t, root, expired, "eval", lookup+".summary()"))
	if len(stored.Parts) != 1 || stored.Parts[0].reference() != order.Parts[0].reference() {
		t.Fatalf("frozen part identity changed: %+v -> %+v", order.Parts, stored.Parts)
	}
	got := evalAt[[]json.RawMessage](t, root, expired, `[`+facts+` for r in [p.request for p in `+lookup+`.parts]]`)
	if len(got) != 1 {
		t.Fatalf("expected one frozen request, got %s", got)
	}
	assertEqualJSON(t, got[0], want[0])
	changed := evalAt[[]json.RawMessage](t, root, previewTime, `[`+facts+` for r in `+keeperRequests+`]`)
	if len(changed) != 1 || !strings.Contains(string(changed[0]), "The lantern is still.") {
		t.Fatalf("expected the working request to change without rewriting the order, got %s", changed)
	}
}

func Test_CUE_582_CrossSceneDuplicateAddsOnlyOnePart(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, addProgramScene("08", "")+`scene.effect("echo", description="A copper bell with a clear ring", id="echo", duration_ms=400)`, "Create a request with the same digest in a separate scene")
	const bell = `[r for r in ` + keeperRequests + ` if r.job == "bell"]`
	const echo = `[r for r in production.compile(project.scene("08")) if r.job == "echo"]`
	if same := evalAt[bool](t, root, previewTime, bell+`[0].digest == `+echo+`[0].digest`); !same {
		t.Fatal("fixture must create distinct jobs with the same model input")
	}
	order := createOrder(t, root, previewTime, bell+" + "+echo, "One shared bell")
	if len(order.Parts) != 1 {
		t.Fatalf("expected one part for both bell requests, got %+v", order.Parts)
	}
	requirePlanAmount(t, "one shared bell estimate", order.Estimate, 1000)
	requirePlanAmount(t, "one shared bell reserve", order.Reserve, 1500)
}

func Test_CUE_583_ChangedWorkingRequestIsAnEstimateAndOrderExpiresAfterSevenDays(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Committed sound cues")
	deadline := previewTime.Add(orderExpiry)
	if order.ExpiresAt != deadline.UnixMilli() {
		t.Errorf("order deadline = %d, want %d", order.ExpiresAt, deadline.UnixMilli())
	}
	const edit = `project.scene("07").line("opening").set_text("A different performance.")`
	const label = "Unapplied dialogue"
	_, staged := preview(t, root, previewTime, edit+"\nreport("+orderExpression(keeperRequests, label)+".summary())")
	onlyChange(t, staged)
	proposal := reportOrder(t, staged)
	if proposal.ID != "" || proposal.Estimate == nil || *proposal.Estimate <= 0 || len(proposal.Parts) == 0 ||
		!regexp.MustCompile(`(?i)apply`).Match(staged.Reports[0]) {
		t.Errorf("staged request should return a priced estimate with guidance to apply and no ID, got %s", staged.Reports[0])
	}
	if orders := evalAt[[]orderEstimate](t, root, previewTime, "project.orders"); len(orders) != 1 || orders[0].ID != order.ID {
		t.Fatalf("an estimate must leave only the committed order, got %+v", orders)
	}
	setOrderBudget(t, root, previewTime, 10000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, deadline.Add(-time.Millisecond), order.ID, 3000, "Grant before the order deadline"))
	requireOrderRefusal(t, authorOrderGrant(t, root, deadline, order.ID, 3000, "Try to grant at expiry"), `expir|deadline`)
	if stored := viewOrder(t, root, deadline, order.ID); stored.ID != order.ID || len(stored.Parts) != 2 {
		t.Errorf("the expired order should still be inspectable, got %+v", stored)
	}
}

func Test_CUE_583_ChangedCachedRequestDoesNotPrepareReusedOrPendingParts(t *testing.T) {
	for _, state := range []string{"reused", "pending"} {
		t.Run(state, func(t *testing.T) {
			root := pricedOrderProject(t)
			original := createOrder(t, root, previewTime, performanceRequests, "Record the original dialogue")
			setOrderBudget(t, root, previewTime, 10000)
			authorizeSubmit(t, root, original, 2000)
			originalPart := orderPartForJob(t, original, "performance")
			var take, attempt string
			if state == "reused" {
				recorded := submitAt(t, root, original, previewTime, checkedSpeech(t, http.StatusOK, "audio/mpeg", fixtureSpeech(t)))
				orderSubmittedParts(t, recorded, true)
				take = assertSubmitState(t, recorded, originalPart, "recorded").Take
				if take == "" {
					t.Fatal("fixture must produce an identifiable recording")
				}
			} else {
				uncertain := submitAt(t, root, original, previewTime, func(req *http.Request) (*http.Response, error) {
					_, err := speechRequest(req)
					requireOK(t, err)
					return nil, context.DeadlineExceeded
				})
				orderSubmittedParts(t, uncertain, false)
				attempt = assertSubmitState(t, uncertain, originalPart, "uncertain").Attempt
				if attempt == "" {
					t.Fatal("fixture must produce an identifiable outstanding request")
				}
			}
			setOrderBudget(t, root, previewTime, 0)

			run := func(t *testing.T, code string) runPreview {
				t.Helper()
				return decodePreview(t, callScriptWithEnvironment(t, root, "", previewTime, func(string) string { return "" }, "run", "-e", code))
			}
			checkAvailability := func(t *testing.T, result runPreview, order orderEstimate) {
				t.Helper()
				part := orderPartForJob(t, order, "performance")
				if part.State != state || part.Estimate != nil || part.Reserve != nil {
					t.Errorf("performance must retain its %s status without a new cost, got %+v", state, part)
				}
				if state == "reused" && !containsExactValue(result.Reports[0], take) {
					t.Errorf("reuse must identify the verified take %q, got %s", take, result.Reports[0])
				}
				if state == "pending" && !strings.Contains(part.Guidance, attempt) {
					t.Errorf("pending part must identify the outstanding request %q, got %+v", attempt, part)
				}
			}
			const cached = "cached = " + performanceRequests + "\n"
			stable := run(t, cached+titleEdit("The pier at dusk")+"\nreport(production.order(cached))")
			onlyChange(t, stable)
			prepared := reportOrder(t, stable)
			checkAvailability(t, stable, prepared)
			if prepared.State != "prepared" || prepared.ID == "" || orderPartForJob(t, prepared, "performance").reference() == "" {
				t.Errorf("an unrelated edit must still allow an addressable order with no budget or credentials, got %s", stable.Reports[0])
			}

			listOrders := func(t *testing.T) []string {
				t.Helper()
				return evalValue[[]string](t, callInNewProcess(t, root, previewTime, "eval", "[order.id for order in project.orders]"))
			}
			before := listOrders(t)
			if !slices.Equal(before, []string{original.ID, prepared.ID}) {
				t.Errorf("the prepared orders must persist, got %v", before)
			}
			const opening = authoringScene + `.line("opening")`
			originalText := evalAt[string](t, root, previewTime, opening+".text")
			restore := opening + ".set_text(" + strconv.Quote(originalText) + ")\n"
			for _, scenario := range []struct {
				name, edit, requests string
				restoreCommitted     bool
				parts                int
				estimate, reserve    int64
			}{
				{"performance only", cached + decisionLineEdit, "cached", false, 1, 0, 0},
				{"with unaffected bell", cached + decisionLineEdit, "cached + " + bellRequests, false, 2, 1000, 1500},
				{"restored inputs only match working copy", restore + cached, "cached", true, 1, 0, 0},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					if scenario.restoreCommitted {
						commitIntake(t, root, decisionLineEdit, "Publish different dialogue before staging a restoration")
					}
					result := run(t, scenario.edit+"\nreport(production.order("+scenario.requests+"))")
					onlyChange(t, result)
					proposal := reportOrder(t, result)
					checkAvailability(t, result, proposal)
					if proposal.State != "preview_only" || proposal.ID != "" || proposal.Ref != "" ||
						!strings.Contains(strings.ToLower(proposal.Guidance), "apply") || len(proposal.Parts) != scenario.parts {
						t.Errorf("changed performance must yield an estimate with guidance to apply and no order ID, got %s", result.Reports[0])
					}
					for _, part := range proposal.Parts {
						if part.ID != "" || part.Ref != "" {
							t.Errorf("preview part %q must have no ID or ref, got %+v", part.Job, part)
						}
					}
					requirePlanAmount(t, "order estimate", proposal.Estimate, scenario.estimate)
					requirePlanAmount(t, "order reserve", proposal.Reserve, scenario.reserve)
					if proposal.UnpricedParts == nil || *proposal.UnpricedParts != 0 {
						t.Errorf("the preview must have no unpriced parts, got %s", result.Reports[0])
					}
					if scenario.parts == 2 {
						bell := orderPartForJob(t, proposal, "bell")
						requirePlanAmount(t, "bell estimate", bell.Estimate, scenario.estimate)
						requirePlanAmount(t, "bell reserve", bell.Reserve, scenario.reserve)
					}
					if after := listOrders(t); !slices.Equal(after, before) {
						t.Errorf("preview changed the saved order IDs from %v to %v", before, after)
					}
				})
			}
		})
	}
}

func Test_CUE_584_BudgetDisplaysZeroThenSetsAndDisablesSpending(t *testing.T) {
	root := pricedOrderProject(t)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 0, 0, 0, 0, 0)
	order := createOrder(t, root, previewTime, orderPartRequests, "Two effects")
	assertOrderBudget(t, setOrderBudget(t, root, previewTime, 4501), 4501, 0, 0, 4501, 0)
	assertOrderBudget(t, successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget")), 4501, 0, 0, 4501, 0)
	assertOrderBudget(t, setOrderBudget(t, root, previewTime, 0), 0, 0, 0, 0, 0)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Try with purchasing disabled"), `available|budget|limit`)
	for _, invalid := range []string{"-1", "0.5", "9223372036854775808"} {
		scriptFailure(t, callScript(t, root, "", previewTime, "", "budget", invalid), "")
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 0, 0, 0, 0, 0)
}

func Test_CUE_585_GrantIdentifiesExactOrderAndHasNoSpendingEffect(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	_, reference := permittedPlanningReference(t, root)
	order := createOrder(t, root, previewTime, keeperRequests, "Permit the lantern scene")
	setOrderBudget(t, root, previewTime, 20000)
	before := callScript(t, root, "", previewTime, "", "eval", `project.takes`)
	const reason = "The producer approved this exact recording and reference"
	deadline := previewTime.Add(2 * time.Hour).Truncate(time.Second)
	result := authorOrderGrant(t, root, previewTime, order.ID, 10000, reason, "--expires", deadline.Format(time.RFC3339))
	requireOrderGrant(t, result, order.ID, reason, 10000, deadline)
	if !containsExactValue(result.body, order.Parts[0].reference()) || !containsExactValue(result.body, reference) {
		t.Errorf("grant must identify the authorized part and exact reference, got %s", result.body)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 20000, 0, 0, 20000, 0)
	after := callScript(t, root, "", previewTime, "", "eval", `project.takes`)
	assertSameResult(t, before, after)
	const scriptTerms = `reserve=15000, reason="Try to grant from a script"`
	for _, expr := range []string{
		"production.grant(" + orderLookup(order.ID) + ", " + scriptTerms + ")",
		"project.grant(" + orderLookup(order.ID) + ", " + scriptTerms + ")",
		orderLookup(order.ID) + ".grant(" + scriptTerms + ")",
	} {
		scriptFailure(t, callScript(t, root, "", previewTime, "", "run", "-e", expr), "")
	}
	stored := viewOrder(t, root, previewTime, order.ID)
	if stored.Grant == nil || stored.Grant.Reason != reason {
		t.Errorf("script grant attempt must leave the reported grant unchanged, got %+v", stored.Grant)
	}
}

func Test_CUE_586_GrantRefusalsDistinguishPriceBudgetAndCurrentInputs(t *testing.T) {
	root := pricedOrderProject(t)
	const performance = `[r for r in ` + keeperRequests + ` if r.job == "performance"]`
	mixed := createOrder(t, root, previewTime, keeperRequests, "Dialogue and effects")
	stale := createOrder(t, root, previewTime, performance, "Dialogue only")
	setOrderBudget(t, root, previewTime, 10000)
	if mixed.Estimate == nil || *mixed.Estimate <= 3000 {
		t.Fatalf("fixture must price the dialogue as well as the 3000 micros for its effects: %+v", mixed)
	}
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, mixed.ID, *mixed.Estimate-1, "Try a reserve below the estimate"), `estimate|insufficient|minimum`)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, mixed.ID, 10001, "Try a reserve over available funds"), `available|budget|limit`)
	commitIntake(t, root, decisionLineEdit, "Change only the dialogue request")
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, stale.ID, 1000, "Try to cover an outdated request"), `stale|match|out.of.date|current`)
	requireOrderRefusal(t, authorOrderGrant(t, root, previewTime.Add(orderExpiry), mixed.ID, 10000, "Try to cover an expired order"), `expir|deadline`)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, mixed.ID, *mixed.Estimate, "Grant the order while the two effects still match"))
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)
}

func Test_CUE_586_UnpricedAcknowledgmentRequiresPositiveWholeMicros(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Only known prices")
	setOrderBudget(t, root, previewTime, 10000)
	for _, invalid := range []string{"0", "-1", "0.5", "9223372036854775808"} {
		result := authorOrderGrant(t, root, previewTime, order.ID, 3000, "Attempt an invalid per-part amount", "--unpriced", invalid)
		requireOrderRefusal(t, result, `unpriced|micros|positive|amount|integer`)
	}
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, 3000, "Provide a positive per-part amount", "--unpriced", "123"))
	stored := viewOrder(t, root, previewTime, order.ID)
	requirePlanAmount(t, "known bell hold", orderPartForJob(t, stored, "bell").Hold, 1000)
	requirePlanAmount(t, "known steps hold", orderPartForJob(t, stored, "steps").Hold, 2000)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)
}

func Test_CUE_586_OrderRejectsOutOfRangePriceAndSuggestedReserve(t *testing.T) {
	for _, fixture := range []struct {
		name, duration string
		price          *int64
	}{
		{"estimate overflow", "4000000000000000000", nil},
		{"suggested reserve overflow", "3000000000000000000", new(int64(7500000000000000000))},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := pricedOrderProject(t)
			commitIntake(t, root, `project.scene("07").ambience("tide", description="A long synthetic tide", id="tide", duration_ms=`+fixture.duration+`)`, "Write a cue whose cost is out of range")
			const tide = `[r for r in ` + keeperRequests + ` if r.job == "tide"]`
			request := evalAt[[]explicitRequest](t, root, previewTime, requestFields(tide))
			if len(request) != 1 || request[0].Action != "unpriced" {
				t.Fatalf("fixture must be an out-of-range request, got %+v", request)
			}
			if fixture.price == nil {
				if request[0].Estimate != nil {
					t.Fatalf("overflowing estimate should be absent, got %d", *request[0].Estimate)
				}
			} else {
				requirePlanAmount(t, fixture.name, request[0].Estimate, *fixture.price)
			}
			result := callScript(t, root, "", previewTime, "", "run", "-e", "report("+orderExpression(tide, fixture.name)+".summary())")
			requireOrderRefusal(t, result, `range|overflow|price|reserve`)
			if orders := evalAt[[]orderEstimate](t, root, previewTime, "project.orders"); len(orders) != 0 {
				t.Errorf("an out-of-range purchase left an order: %+v", orders)
			}
		})
	}
}

func Test_CUE_587_WithdrawalInvalidatesOrdersEvenWhenTheSameAudioIsPermittedAgain(t *testing.T) {
	root, path, affected, independent := referenceOrderFixture(t)
	second := createOrder(t, root, previewTime, keeperRequests, "A second order using the same permission")
	setOrderBudget(t, root, previewTime, 30000)
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, affected.ID, 8000, "Authorize while permission is active"))
	before := evalAt[string](t, root, previewTime, keeperReferenceExpr+".digest")
	commitIntake(t, root, keeperVoice+`.clear_reference("The speaker withdrew generation permission")`, "Record the withdrawal")
	for _, order := range []orderEstimate{affected, second} {
		requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, 8000, "Attempt to use withdrawn permission"), `permission|withdraw|reference`)
	}
	receiptOf(t, applyGenerationPermissions(t, root, stageKeeperReference(t, root, path).ID, "Explicitly permit the same audio again", "keeper"))
	if got := evalAt[string](t, root, previewTime, keeperReferenceExpr+".digest"); got != before {
		t.Fatalf("renewed permission should be for the same recording: %s != %s", got, before)
	}
	for _, order := range []orderEstimate{affected, second} {
		requireOrderRefusal(t, authorOrderGrant(t, root, previewTime, order.ID, 8000, "Try to reactivate the previous order"), `permission|withdraw|reference`)
	}
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, independent.ID, 15000, "The independent order still qualifies"))
	fresh := createOrder(t, root, previewTime, keeperRequests, "An order under the new permission")
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, fresh.ID, 15000, "Authorize the order under the new permission"))
}

func referenceOrderFixture(t *testing.T) (root, path string, affected, independent orderEstimate) {
	t.Helper()
	root = recordingProject(t, "integrated-scene@2", "")
	commitIntake(t, root, `caller = project.add_voice("caller", name="Caller", direction="Brisk")
scene = project.add_scene("08", title="A separate call", source=project.source("story"))
scene.set_beat("A different speaker gives the signal.")
scene.say(caller, "The channel is clear.", id="opening")`, "Write a scene with an independent voice permission")
	path, _ = recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*2100, 2000)
	other, _ := recordingWAV(t, t.TempDir(), "caller.wav", 2, 48*2100, 4000)
	change := saveRecordingScript(t, root, "", setKeeperReference+"\n"+`project.voice("caller").set_reference(files["caller"].audio)`,
		"reference="+path, "caller="+other)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the two synthetic recordings", "keeper", "caller"))
	affected = createOrder(t, root, previewTime, keeperRequests, "Keeper performance")
	independent = createOrder(t, root, previewTime, `production.compile(project.scene("08"))`, "Caller performance")
	return root, path, affected, independent
}

func Test_CUE_588_OrderIsRunOnlyAndFailedRunLeavesNoOrder(t *testing.T) {
	root := pricedOrderProject(t)
	setOrderBudget(t, root, previewTime, 10000)
	const state = `[project.revision, project.scene("07").script.text, project.takes, project.changes]`
	before := callScript(t, root, "", previewTime, "", "eval", state)
	expr := orderExpression(orderPartRequests, "Order must be transactional")
	order := createOrder(t, root, previewTime, orderPartRequests, "A successful run")
	result := callScript(t, root, "", previewTime, "", "eval", expr)
	requireOrderRefusal(t, result, `read.only|cue run|effect|\beval\b`)
	const sentinel = "abort after preparing orders"
	result = callScript(t, root, "", previewTime, "", "run", "-e", "report("+expr+")\n"+
		"report("+orderExpression(orderPartRequests, "Another order in the failed run")+")\n"+`fail("`+sentinel+`")`)
	diagnostic := scriptFailure(t, result, "")
	if !strings.Contains(diagnostic.Message, sentinel) || diagnostic.Line != 3 {
		t.Errorf("the run must reach the deliberate failure after making both orders, got %s", result.body)
	}
	if orders := evalAt[[]orderEstimate](t, root, previewTime, "project.orders"); len(orders) != 1 || orders[0].ID != order.ID {
		t.Errorf("only the successful run should leave an order, got %+v", orders)
	}
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)
	assertSameResult(t, before, callScript(t, root, "", previewTime, "", "eval", state))
}

func Test_CUE_589_PartHoldsSplitTheSameShareOfEachSuggestedMargin(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Different suggested margins")
	setOrderBudget(t, root, previewTime, 10000)
	requirePlanAmount(t, "total estimate", order.Estimate, 3000)
	requirePlanAmount(t, "total suggested reserve", order.Reserve, 4500)
	for _, fixture := range []struct{ reserve, bell, steps int64 }{
		{4500, 1500, 3000},
		{3375, 1125, 2250},
		{3000, 1000, 2000},
	} {
		t.Run(strconv.FormatInt(fixture.reserve, 10), func(t *testing.T) {
			successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, order.ID, fixture.reserve, "Allocate the reserve for both effects"))
			stored := viewOrder(t, root, previewTime, order.ID)
			requirePlanAmount(t, "bell hold", orderPartForJob(t, stored, "bell").Hold, fixture.bell)
			requirePlanAmount(t, "steps hold", orderPartForJob(t, stored, "steps").Hold, fixture.steps)
			assertOrderBudget(t, readOrderBudget(t, root, previewTime), 10000, 0, 0, 10000, 0)
		})
	}
}

func Test_CUE_590_ReplacementGrantSupersedesTermsAndDefaultsToOrderDeadline(t *testing.T) {
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, orderPartRequests, "Replace an authorization")
	setOrderBudget(t, root, previewTime, 10000)
	firstExpiry := previewTime.Add(time.Hour).Truncate(time.Second)
	requireOrderGrant(t, authorOrderGrant(t, root, previewTime, order.ID, 4500, "Approve the initially suggested reserve",
		"--expires", firstExpiry.Format(time.RFC3339)), order.ID, "Approve the initially suggested reserve", 4500, firstExpiry)
	const reason = "Replace this authorization with a smaller reserve"
	replacement := requireOrderGrant(t, authorOrderGrant(t, root, previewTime.Add(time.Minute), order.ID, 3375, reason),
		order.ID, reason, 3375, previewTime.Add(orderExpiry))
	stored := viewOrder(t, root, firstExpiry, order.ID)
	if stored.Grant == nil || stored.Grant.ID != replacement.ID || stored.Grant.Reason != reason || stored.Grant.ExpiresAt != replacement.ExpiresAt {
		t.Fatalf("the order should expose the replacement grant after the first deadline, got %+v", stored.Grant)
	}
	requirePlanAmount(t, "replacement reserve", stored.Grant.Reserve, 3375)
	other := createOrder(t, root, previewTime, orderPartRequests, "Another open authorization")
	successJSON[json.RawMessage](t, authorOrderGrant(t, root, previewTime, other.ID, 4500, "Grant a second order"))
	switchedAt := previewTime.Add(2 * time.Minute)
	successJSON[json.RawMessage](t, attestDecision(t, root, switchedAt, "policy", "consultative", "Record the producer’s policy decision"))
	for _, id := range []string{order.ID, other.ID} {
		if current := viewOrder(t, root, switchedAt, id).Grant; current != nil {
			t.Errorf("consultative policy must end open grant on %s, got %+v", id, current)
		}
	}
}
