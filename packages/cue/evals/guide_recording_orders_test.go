package evals_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func recordingOrderNext(t *testing.T, root string, at time.Time, scope ...string) nextGuidance {
	t.Helper()
	return successJSON[nextGuidance](t, callInNewProcess(t, root, at, append([]string{"next"}, scope...)...))
}

func followRecordingOrderNext(t *testing.T, root string, at time.Time, next nextGuidance, answer func(string) string, file, traffic string) commandResult {
	t.Helper()
	args, input := nextStepInputs(t, next, answer, file, true)
	if slices.Contains(args, "--project") {
		root = ""
	}
	child := newScriptProcess(t, root, at, args...)
	child.command.Stdin = strings.NewReader(input)
	if traffic != "" {
		child.command.Env = append(child.command.Environ(), submitProcessDir+"="+traffic)
		return startSubmitChild(t, child).await(t)
	}
	requireOK(t, child.command.Start())
	return child.result(t)
}

func requireRecordingOrderCommand(t *testing.T, next nextGuidance, command, order string) {
	t.Helper()
	args := generationNextArgs(next)
	if len(args) == 0 || args[0] != command || order != "" && (len(args) < 2 || args[1] != order) {
		t.Fatalf("next should lead to %s %s, got %q (%s)", command, order, next.NextArgs, next.Task)
	}
}

func requireOrderGuidanceAmounts(t *testing.T, next nextGuidance, amounts ...int64) {
	t.Helper()
	text := next.Task + " " + next.Reason
	for _, amount := range amounts {
		whole := strconv.FormatInt(amount, 10)
		dollars := strings.TrimRight(strconv.FormatFloat(float64(amount)/1e6, 'f', 6, 64), "0")
		dollars = regexp.QuoteMeta(strings.TrimSuffix(dollars, "."))
		pattern := `(?:^|[^0-9.,])(?:` + whole + `|` + dollars + `0*)(?:$|[^0-9.,]|[.,](?:$|[^0-9]))`
		if !regexp.MustCompile(pattern).MatchString(text) {
			t.Errorf("guidance omits %d USD micros: %s", amount, text)
		}
	}
	if !strings.Contains(text+" "+string(next.Learn), "scene.add_take") {
		t.Errorf("guidance omits the option to add a recording using scene.add_take: %s", text)
	}
}

func persistedGuidedOrders(t *testing.T, root string, at time.Time) []orderEstimate {
	t.Helper()
	return evalValue[[]orderEstimate](t, callInNewProcess(t, root, at, "eval", `[order.summary() for order in project.orders]`))
}

func guidedOrderProducerAnswer(root string, reserve int64) func(string) string {
	return func(field string) string {
		switch {
		case field == "project":
			return root
		case strings.Contains(field, "reason"):
			return "Authorize these synthetic recordings after reviewing their costs"
		case strings.Contains(field, "unpriced"):
			return strconv.Itoa(unpricedPartAmount)
		default:
			return strconv.FormatInt(reserve, 10)
		}
	}
}

func Test_CUE_680_NextOrdersOneScenesMissingSoundsThenGrantsAndSubmits(t *testing.T) {
	root := pricedOrderProject(t)
	commitIntake(t, root, nextBrief+"\n"+addProgramScene("08", "07"), "Finish intake and add another scene that also needs recording")
	programRecording(t, root, "07", 400, layeredStereo(1400, 2000))
	const estimate, reserve int64 = 3000, 4500
	const scenePlan = `production.plan(scenes=[project.scene("07")])`
	plan := evalAt[recordingPlan](t, root, previewTime, scenePlan)
	requirePlanAmount(t, "fixture estimate", plan.PurchaseEstimate, estimate)
	requirePlanAmount(t, "fixture reserve", plan.PurchaseReserve, reserve)
	assertOrderBudget(t, readOrderBudget(t, root, previewTime), 0, 0, 0, 0, 0)
	answer := guidedOrderProducerAnswer(root, reserve)

	prepare := recordingOrderNext(t, root, previewTime)
	if !strings.Contains(prepare.Script, "production.order(") {
		t.Fatalf("next should prepare a recording order, got %q with script %q", prepare.Task, prepare.Script)
	}
	requireOrderGuidanceAmounts(t, prepare, estimate, reserve)
	if orders := persistedGuidedOrders(t, root, previewTime); len(orders) != 0 {
		t.Fatalf("reading next prepared an order before running the suggested script: %+v", orders)
	}
	successJSON[json.RawMessage](t, followRecordingOrderNext(t, root, previewTime, prepare, answer, "", ""))
	orders := persistedGuidedOrders(t, root, previewTime)
	if len(orders) != 1 || len(orders[0].Parts) != 2 {
		t.Fatalf("guidance should prepare one order with just the two missing sounds, got %+v", orders)
	}
	order := orders[0]
	orderPartForJob(t, order, "bell")
	orderPartForJob(t, order, "steps")
	requirePlanAmount(t, "prepared estimate", order.Estimate, estimate)
	requirePlanAmount(t, "prepared reserve", order.Reserve, reserve)

	budget := recordingOrderNext(t, root, previewTime)
	requireRecordingOrderCommand(t, budget, "budget", "")
	requireOrderGuidanceAmounts(t, budget, estimate, reserve)
	newBudget := successJSON[orderBudget](t, followRecordingOrderNext(t, root, previewTime, budget, answer, "", ""))
	if newBudget.Available == nil || *newBudget.Available < reserve {
		t.Fatalf("the suggested budget must make at least %d available for the order, got %+v", reserve, newBudget)
	}
	grant := recordingOrderNext(t, root, previewTime)
	requireRecordingOrderCommand(t, grant, "grant", order.ID)
	requireOrderGuidanceAmounts(t, grant, estimate, reserve)
	issued := successJSON[orderGrant](t, followRecordingOrderNext(t, root, previewTime, grant, answer, "", ""))
	requirePlanAmount(t, "granted reserve", issued.Reserve, reserve)

	submit := recordingOrderNext(t, root, previewTime)
	requireRecordingOrderCommand(t, submit, "submit", order.ID)
	requireOrderGuidanceAmounts(t, submit, estimate, reserve)
	traffic := t.TempDir()
	result := followRecordingOrderNext(t, root, previewTime, submit, answer, "", traffic)
	orderSubmittedParts(t, result, true)
	chosen := evalValue[[]string](t, callInNewProcess(t, root, previewTime, "eval", `[`+authoringScene+`.take("bell").ref, `+authoringScene+`.take("steps").ref]`))
	if len(chosen) != 2 {
		t.Fatalf("scene must expose both recorded sounds, got %q", chosen)
	}
	for i, job := range []string{"bell", "steps"} {
		recorded := assertSubmitState(t, result, orderPartForJob(t, order, job), "recorded")
		checkProviderTake(t, root, recorded, fixtureSpeech(t))
		if chosen[i] != recorded.Take {
			t.Errorf("scene did not select the stored recording for %s: %q", job, chosen[i])
		}
	}
	if len(submittedProcessBodies(t, traffic)) != 2 {
		t.Error("following the submission guidance must send exactly the two missing requests")
	}
	if after := persistedGuidedOrders(t, root, previewTime); len(after) != 1 || after[0].ID != order.ID {
		t.Errorf("following guidance prepared a duplicate order: %+v", after)
	}
}

func Test_CUE_680_NextRegrantsAMatchingOrderAfterItsGrantExpires(t *testing.T) {
	root := recoveryProject(t, "layered-scene@2", "")
	order := createOrder(t, root, previewTime, performanceRequests, "Prepare the opening dialogue")
	setOrderBudget(t, root, previewTime, 5000)
	deadline := previewTime.Add(time.Minute).Truncate(time.Second)
	first := requireOrderGrant(t, authorOrderGrant(t, root, previewTime, order.ID, *order.Reserve,
		"Authorize the initial recording", "--expires", deadline.Format(time.RFC3339)), order.ID, "Authorize the initial recording", *order.Reserve, deadline)
	at := deadline.Add(time.Second)
	next := recordingOrderNext(t, root, at, "scene:07")
	requireRecordingOrderCommand(t, next, "grant", order.ID)
	answer := guidedOrderProducerAnswer(root, *order.Reserve)
	replacement := successJSON[orderGrant](t, followRecordingOrderNext(t, root, at, next, answer, "", ""))
	if replacement.ID == first.ID || replacement.ExpiresAt <= at.UnixMilli() {
		t.Errorf("guidance should renew the expired grant for %s, got %+v", order.ID, replacement)
	}
	requireRecordingOrderCommand(t, recordingOrderNext(t, root, at, "scene:07"), "submit", order.ID)
	if orders := persistedGuidedOrders(t, root, at); len(orders) != 1 || orders[0].ID != order.ID {
		t.Errorf("renewal must preserve the matching order, got %+v", orders)
	}
}

func Test_CUE_680_NextMakesANewOrderWhenAnEditChangesTheRequest(t *testing.T) {
	root := recoveryProject(t, "layered-scene@2", "")
	order := createOrder(t, root, previewTime, performanceRequests, "Prepare the original dialogue")
	setOrderBudget(t, root, previewTime, 5000)
	authorizeSubmit(t, root, order, *order.Reserve)
	const digest = `.parts[0].request.digest`
	original := evalAt[string](t, root, previewTime, orderLookup(order.ID)+digest)
	commitIntake(t, root, editScene+`scene.set_script(scene.script.text.replace("The lantern is moving.", "The boat has turned back."))`, "Rewrite the dialogue in the unsent order")
	compiled := evalAt[[]explicitRequest](t, root, previewTime, requestFields(performanceRequests))
	if len(compiled) != 1 || compiled[0].Action != "record" || compiled[0].Digest == original {
		t.Fatalf("the edit should leave a distinct current recording to order, compiled %+v", compiled)
	}
	next := recordingOrderNext(t, root, previewTime, "scene:07")
	if !strings.Contains(next.Script, "production.order(") {
		t.Fatalf("next should offer to prepare an order for the changed request, got %q (%s)", next.NextArgs, next.Task)
	}
	successJSON[json.RawMessage](t, followRecordingOrderNext(t, root, previewTime, next, guidedOrderProducerAnswer(root, *order.Reserve), "", ""))
	orders := persistedGuidedOrders(t, root, previewTime)
	if len(orders) != 2 || orders[0].ID != order.ID || orders[1].ID == order.ID {
		t.Fatalf("guidance should keep the stale order and prepare a distinct one, got %+v", orders)
	}
	if got := evalAt[string](t, root, previewTime, orderLookup(orders[1].ID)+digest); got != compiled[0].Digest {
		t.Errorf("replacement order froze request %q, want %q", got, compiled[0].Digest)
	}
	requireRecordingOrderCommand(t, recordingOrderNext(t, root, previewTime, "scene:07"), "grant", orders[1].ID)
}

func Test_CUE_680_NextDescribesUnpricedPartsAndAsksForAnAcknowledgment(t *testing.T) {
	root := recoveryProject(t, "layered-scene@2", `scene.effect("bell", description="A clear bell", id="bell", duration_ms=400)`)
	setOrderBudget(t, root, previewTime, 5000)
	result := runOrderWithRates(t, root, "report("+orderExpression(keeperRequests, "A bill with one unknown rate")+".summary())", func(provider, model string) bool {
		return provider != "openrouter" || model != orderOpenRouterDrama
	})
	order := reportOrder(t, decodePreview(t, result))
	if order.UnpricedParts == nil || *order.UnpricedParts != 1 || order.Estimate == nil || *order.Estimate != 1000 || order.Reserve == nil {
		t.Fatalf("fixture needs an order with one unpriced part and a known bell estimate, got %+v", order)
	}
	next := recordingOrderNext(t, root, previewTime, "scene:07")
	requireRecordingOrderCommand(t, next, "grant", order.ID)
	requireOrderGuidanceAmounts(t, next, *order.Estimate)
	if next.Actor != "producer" || !slices.Contains(next.NextArgs, "--unpriced") {
		t.Fatalf("the producer must be asked for an unpriced allowance: %+v", next)
	}
	reserve := *order.Reserve + unpricedPartAmount
	result = followRecordingOrderNext(t, root, previewTime, next, guidedOrderProducerAnswer(root, reserve), "", "")
	issued := successJSON[orderGrant](t, result)
	if issued.Reserve == nil || *issued.Reserve < *order.Estimate+unpricedPartAmount {
		t.Errorf("the suggested grant did not cover the known estimate and the producer's allowance: %s", result.body)
	}
	requireRecordingOrderCommand(t, recordingOrderNext(t, root, previewTime, "scene:07"), "submit", order.ID)
}

func Test_CUE_680_NextKeepsRecoveryAheadOfReadyOrders(t *testing.T) {
	t.Run("pending", func(t *testing.T) {
		root, order := falOrderFixture(t)
		commitIntake(t, root, nextBrief+"\n"+addProgramScene("08", "07"), "Finish intake and add another recording job")
		ready := createOrder(t, root, previewTime, `production.compile(project.scene("08"))`, "Prepare a second independent scene")
		authorizeSubmit(t, root, ready, *ready.Reserve)
		queueFalOrder(t, root, order, nil)
		next := recordingOrderNext(t, root, previewTime)
		requireRecordingOrderCommand(t, next, "sync", "")
		requireNextTask(t, next, regexp.QuoteMeta(order.ID)+"|"+regexp.QuoteMeta(order.Parts[0].reference()))
	})

	t.Run("uncertain", func(t *testing.T) {
		root := pricedOrderProject(t)
		commitIntake(t, root, nextBrief, "Complete intake before recovering the recording")
		order, part := nextOutstandingOrder(t, root)
		ready := createOrder(t, root, previewTime, `[r for r in `+keeperRequests+` if r.job == "steps"]`, "Prepare independent footsteps")
		authorizeSubmit(t, root, ready, *ready.Reserve)
		next := recordingOrderNext(t, root, previewTime)
		requireRecordingOrderCommand(t, next, "sync", "")
		requireNextTask(t, next, regexp.QuoteMeta(order.ID)+"|"+regexp.QuoteMeta(part.reference()))
	})
}

func Test_CUE_680_NextUsesAMatchingTakeAheadOfAGrantedOrder(t *testing.T) {
	root := matchingBellProject(t)
	setOrderBudget(t, root, previewTime, 5000)
	order := createOrder(t, root, previewTime, `[r for r in production.compile(project.scene("08")) if r.job == "echo"]`, "Prepare an echo before a verified take exists")
	authorizeSubmit(t, root, order, *order.Reserve)
	source := submitReusableRecording(t, root, bellRequests, "Record a matching source in the first scene")
	next := recordingOrderNext(t, root, previewTime, "scene:08")
	if !strings.Contains(next.Script, ".reuse_take(") || slices.Contains(next.NextArgs, "submit") {
		t.Fatalf("next should offer the verified matching take %s before submitting %s, got %+v", source.Take, order.ID, next)
	}
	result := followRecordingOrderNext(t, root, previewTime, next, func(string) string { return "guided-matching-echo" }, "", "")
	saveNextScript(t, root, next, result)
	if got := evalAt[string](t, root, previewTime, echoTake+".ref"); got != "take:guided-matching-echo" {
		t.Errorf("following the reuse guidance should select a local take, got %q", got)
	}
}

func Test_CUE_681_NextNamesTheProducerAndLeavesTheOrderAndBudgetUntouched(t *testing.T) {
	root := recoveryProject(t, "layered-scene@2", "")
	order := createOrder(t, root, previewTime, performanceRequests, "Prepare the opening dialogue")
	const shortfall int64 = 217
	setOrderBudget(t, root, previewTime, *order.Reserve-shortfall)
	readOnly := func(command string, id string) nextGuidance {
		t.Helper()
		const facts = `[project.revision, [order.summary() for order in project.orders], project.takes, project.changes]`
		before := evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", facts))
		budget := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
		next := recordingOrderNext(t, root, previewTime, "scene:07")
		requireRecordingOrderCommand(t, next, command, id)
		if command != "submit" && next.Actor != "producer" {
			t.Errorf("%s must be the producer's decision, got actor %q", command, next.Actor)
		}
		again := recordingOrderNext(t, root, previewTime, "scene:07")
		if again.Task != next.Task || !slices.Equal(again.NextArgs, next.NextArgs) {
			t.Errorf("reading again changed the guidance from %q to %q", next.NextArgs, again.NextArgs)
		}
		assertEqualJSON(t, evalValue[json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", facts)), before)
		after := successJSON[orderBudget](t, callInNewProcess(t, root, previewTime, "budget"))
		assertOrderBudget(t, after, *budget.Limit, *budget.Confirmed, *budget.Held, *budget.Available, *budget.Overrun)
		return next
	}
	budget := readOnly("budget", "")
	requireOrderGuidanceAmounts(t, budget, shortfall)
	setOrderBudget(t, root, previewTime, *order.Reserve)
	readOnly("grant", order.ID)
	authorizeSubmit(t, root, order, *order.Reserve)
	readOnly("submit", order.ID)
}

func Test_CUE_635_NextResolvesRecordingBlocksAndImportsUnsupportedSounds(t *testing.T) {
	t.Run("cast before ordering", func(t *testing.T) {
		root := recordingProject(t, "layered-scene@2", "")
		commitIntake(t, root, nextBrief, "Complete intake for the uncast scene")
		next := recordingOrderNext(t, root, previewTime, "scene:07")
		requireNextTask(t, next, "voice|cast")
		result := followRecordingOrderNext(t, root, previewTime, next, func(string) string { return "synthetic-ferry-voice" }, "", "")
		saveNextScript(t, root, next, result)
		if action := evalAt[[]explicitRequest](t, root, previewTime, requestFields(performanceRequests)); len(action) != 1 || action[0].Action != "record" {
			t.Fatalf("following the blocker task should make the recording orderable, got %+v", action)
		}
		next = recordingOrderNext(t, root, previewTime, "scene:07")
		if !strings.Contains(next.Script, "production.order(") {
			t.Errorf("the unblocked job should now be offered for ordering, got %q with %q", next.Task, next.Script)
		}
	})

	t.Run("import unsupported music", func(t *testing.T) {
		root := recoveryProject(t, "layered-scene@2", `scene.music("score", description="One short original chord", id="score", duration_ms=200)`)
		programRecording(t, root, "07", 400, layeredStereo(1400, 2000))
		plan := evalAt[recordingPlan](t, root, previewTime, `production.plan(scenes=[project.scene("07")])`)
		if job := plan.scene(t, "scene:07").job(t, "score"); job.Action != "import" {
			t.Fatalf("fixture must have a job the strategy cannot generate, got %+v", job)
		}
		next := recordingOrderNext(t, root, previewTime, "scene:07")
		path, original := recordingWAV(t, t.TempDir(), "score.wav", 2, 48*200, 1700)
		result := followRecordingOrderNext(t, root, previewTime, next, func(string) string { return "synthetic-score" }, path, "")
		saveNextScript(t, root, next, result)
		selected := evalValue[string](t, callInNewProcess(t, root, previewTime, "eval", authoringScene+`.take("score").digest`))
		if selected != bytesDigest(original) || len(persistedGuidedOrders(t, root, previewTime)) != 0 {
			t.Errorf("import guidance must store the supplied recording without preparing an order, got digest %q", selected)
		}
	})
}
