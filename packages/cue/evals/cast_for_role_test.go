package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const roleVoice = "reader"

type roleCastingFixture struct {
	*quoteHost
	current projectIdentity
	source  string
}

type roleAuditionText struct {
	Voice      string `json:"voice"`
	Line       string `json:"line"`
	SpokenLine string `json:"spoken_line"`
	Direction  string `json:"direction"`
}

type roleQuoteView struct {
	recordingQuoteJob
	roleAuditionText
	Request json.RawMessage `json:"request"`
}

type roleAuditionRow struct {
	roleAuditionText
	Job      string   `json:"job"`
	Take     string   `json:"take"`
	State    string   `json:"state"`
	Status   string   `json:"status"`
	NextArgs []string `json:"next_args"`
}

func Test_CUE_329_RoleQuoteMatchesSceneAuditionWithoutAStoredScene(t *testing.T) {
	for _, tc := range []struct{ strategy, provider string }{
		{"integrated-scene@1", "openrouter"},
		{"integrated-fal@1", "fal"},
	} {
		t.Run(tc.strategy, func(t *testing.T) {
			f := newRoleCastingFixture(t, tc.strategy)
			f.card(t, roleVoice, castingDirection, false)
			f.setReading(t, "Iz-a-bet")
			f.assertNoScenes(t)

			lines := []struct{ id, canonical, spoken string }{
				{"exact", "  Quietly, Ysabet checks the tide,\n grips the rope, then calls.  ", "  Quietly, Iz-a-bet checks the tide,\n grips the rope, then calls.  "},
				{"short", "Wait.", "Wait."},
				{"limit", strings.Repeat("anchor ", 24) + "settles.", strings.Repeat("anchor ", 24) + "settles."},
			}
			var quoted []roleQuoteView
			for _, line := range lines {
				quote := f.quote(t, roleVoice, line.canonical)
				assertRoleText(t, quote.roleAuditionText, roleVoice, line.canonical, line.spoken, castingDirection)
				if quote.Provider != tc.provider || quote.ExpiresAt != f.at.Add(time.Hour).UnixMilli() {
					t.Errorf("wrong strategy routing or hour-long expiry for %s: %+v", line.id, quote)
				}
				quoted = append(quoted, quote)
			}
			tooLong := strings.Repeat("anchor ", 25) + "settles."
			expanded := strings.Repeat("anchor ", 24) + "Ysabet"
			f.setReading(t, "I za bet")
			for _, line := range []string{tooLong, expanded} {
				assertPlaybackFailure(t, f.call(t, "", "cast", "--voice", roleVoice, "--line", line), "INVALID_AUDITION_LINE")
			}
			f.setReading(t, "Iz-a-bet")
			f.assertNoScenes(t)

			// Establish the scene control only after quoting and inspecting every role line.
			f.update(t, f.call(t, "", "setup"))
			doc := sceneDocument{Title: "Scene control", Source: f.source, Draft: true}
			for _, line := range lines {
				doc.Cues = append(doc.Cues, sceneCue{ID: line.id, Kind: "dialogue", Voice: roleVoice, Text: line.canonical})
			}
			doc.Cues = append(doc.Cues, sceneCue{ID: "too-long", Kind: "dialogue", Text: tooLong})
			f.writeDraft(t, doc)
			for i, line := range lines {
				result := f.call(t, "", "cast", "01", line.id, castingDirection)
				assertLedgerSuccess(t, result, f.current)
				var scene roleQuoteView
				requireOK(t, json.Unmarshal(result.body, &scene))
				shown := f.call(t, "", "show", scene.Quote)
				assertLedgerSuccess(t, shown, f.current)
				scene.Request = editorialField[json.RawMessage](t, shown.body, "request")
				assertQuoteSummary(t, scene.recordingQuoteJob, quoted[i].recordingQuoteJob)
				assertRoleJSONEqual(t, scene.Request, quoted[i].Request)
				if scene.ExpiresAt != quoted[i].ExpiresAt || scene.Guidance == "" || scene.Guidance != quoted[i].Guidance {
					t.Errorf("role and scene should share duration guidance and expiry for %s, got %+v and %+v", line.id, quoted[i], scene)
				}
			}
			assertPlaybackFailure(t, f.call(t, "", "cast", "01", "too-long", castingDirection), "INVALID_AUDITION_LINE")

			f.at = f.at.Add(time.Hour + time.Millisecond)
			expired := readQuoteInspection(t, f.current, f.call(t, "", "show", quoted[0].Quote))
			if expired.Applicability != "expired" {
				t.Errorf("role quote after one hour = %+v, want expired", expired)
			}
		})
	}
}

func Test_CUE_330_RoleAuditionAuthorizesOrdersRecoversAndSettles(t *testing.T) {
	f := newRoleCastingFixture(t, "integrated-scene@1")
	f.card(t, roleVoice, castingDirection, false)
	fundSpendProject(t, f.quoteHost, f.current)
	quote := f.quote(t, roleVoice, castingLine)
	rejected := assertSubmitPreflight(t, f.quoteHost, f.current, quoteEvalOpenRouterKey, quote.recordingQuoteJob, spendGrant{ID: "g_missing"})
	assertPlaybackFailure(t, rejected, "GRANT_NOT_FOUND")
	assertSceneErrorSubject(t, rejected, "g_missing")

	order := f.order(t, quote)
	noKey := assertSubmitPreflight(t, f.quoteHost, f.current, "", quote.recordingQuoteJob, order.grant)
	assertPlaybackFailure(t, noKey, "OPENROUTER_AUTH_REQUIRED")
	assertSceneErrorSubject(t, noKey, "openrouter")
	relay := openRouterRelay(t)
	// Refuse the receipt write after reservation and before delivery. The
	// injected transport supplies valid audio, so recover can finish offline.
	interrupted := keptDeliveryFixture{
		host: f.quoteHost, current: f.current, order: order, db: openDeliveryCatalog(t, f.root),
		relay: relay, generationID: reservationGeneration,
	}
	interrupted.submitWithRefusedReceipt(t)
	job := interrupted.job
	assertSettlementBudget(t, f.quoteHost, f.current, 0, order.grant.ReserveMicros, 1, 0)
	pending := settlementJobs(t, f.quoteHost, f.current, 1)[job.Ref]
	assertUnsettledCharge(t, pending, order.grant.ReserveMicros)
	if pending.Take != "" || pending.Status == "ready" {
		t.Fatalf("interrupted delivery became playable before recovery: %+v", pending)
	}

	// Reissue the same words after a clock change so reuse has to match the
	// request itself. Use a grant scoped to the fresh quote and omit the provider key.
	f.at = f.at.Add(time.Second)
	matching := f.quote(t, roleVoice, castingLine)
	if matching.Quote == quote.Quote || matching.RequestDigest != quote.RequestDigest {
		t.Fatalf("expected distinct quote for the same model request, got %+v", matching)
	}
	matchingOrder := f.order(t, matching)
	budget, jobs := f.call(t, "", "budget"), f.call(t, "", "jobs")
	repeat := f.reopen(t, matchingOrder.args()...)
	assertSameReservation(t, readSubmitJob(t, repeat, f.current), pending.submitJobView)
	assertEquivalentWorkflowResults(t, budget, f.call(t, "", "budget"))
	assertEquivalentWorkflowResults(t, jobs, f.call(t, "", "jobs"))

	restored := f.reopen(t, "recover", job.Ref)
	f.update(t, restored)
	ready := assertReadyOpenRouterJob(t, restored, f.current, job.Ref, order.quote, order.grant, reservationGeneration)
	f.assertPlayable(t, ready.Take, voiceSampleDigest(relay))
	f.assertReceipt(t, ready.Take, quote, voiceSampleDigest(relay))
	f.assertNoGenerationReference(t)
	assertSameReservation(t, readSubmitJob(t, f.reopen(t, "recover", job.Ref), f.current), ready)
	assertSameReservation(t, readSubmitJob(t, f.reopen(t, matchingOrder.args()...), f.current), ready)
	assertSettlementBudget(t, f.quoteHost, f.current, 0, order.grant.ReserveMicros, 1, 0)

	beforeCharge := settlementJobs(t, f.quoteHost, f.current, 1)[job.Ref]
	const charge = 1235
	assertLedgerSuccess(t, syncFixtureCharge(t, f.quoteHost, job.Ref, lookupCostJSON("0.0012341")), f.current)
	postCharge := settlementJobs(t, f.quoteHost, f.current, 1)[job.Ref]
	assertSettledCharge(t, postCharge, beforeCharge, charge, 0)
	assertSettlementBudget(t, f.quoteHost, f.current, charge, 0, 0, 0)
	assertLedgerSuccess(t, f.reopen(t, "sync-cost", job.Ref), f.current)

	importQuote := f.quote(t, roleVoice, "There is another lantern swinging slowly near the stairs.")
	input := newRoleAuditionInput(t, importQuote, 3*reelRate, 28)
	invalid := input.receipt
	invalid.AudioDigest = strings.Repeat("0", 64)
	assertPlaybackFailure(t, f.call(t, "", input.importArgs(t, invalid)...), "INVALID_RECORDING_RECEIPT")
	take := f.importTake(t, input)
	f.assertPlayable(t, take.Ref, input.receipt.AudioDigest)
	f.assertReceipt(t, take.Ref, importQuote, input.receipt.AudioDigest)
	assertSettlementBudget(t, f.quoteHost, f.current, charge, 0, 0, 0)
	f.assertNoScenes(t)
}

func Test_CUE_331_DirectionIsEitherExplicitOrCheckedAgainstTheVoiceCard(t *testing.T) {
	f := newRoleCastingFixture(t, "integrated-scene@1")
	f.card(t, roleVoice, castingDirection, false)
	fundSpendProject(t, f.quoteHost, f.current)
	const explicit = "Project over the wind, then soften at the end."
	const revised = "Read in a whisper with deliberate pauses."
	normal := f.quote(t, roleVoice, castingLine)
	override := f.quote(t, roleVoice, castingLine, "--direction", explicit)
	assertRoleText(t, normal.roleAuditionText, roleVoice, castingLine, castingLine, castingDirection)
	assertRoleText(t, override.roleAuditionText, roleVoice, castingLine, castingLine, explicit)
	prompt := editorialField[string](t, override.Request, "prompt")
	if !strings.Contains(prompt, explicit) || strings.Contains(prompt, castingDirection) {
		t.Errorf("the model request must use the explicit direction, got %q", prompt)
	}
	if override.RequestDigest == normal.RequestDigest {
		t.Error("an explicit conflicting direction must change the request digest")
	}
	order := f.order(t, override)

	f.card(t, roleVoice, revised, true)
	stale := readQuoteInspection(t, f.current, f.call(t, "", "show", normal.Quote))
	if stale.Applicability != "stale" || !slices.Contains(stale.NextArgs, "cast") {
		t.Fatalf("a changed default direction must make the quote stale and offer a cast command, got %+v", stale)
	}
	fresh := f.readQuote(t, f.quoteHost.playback.run(t, f.at, stale.NextArgs...))
	assertRoleText(t, fresh.roleAuditionText, roleVoice, castingLine, castingLine, revised)
	if prompt := editorialField[string](t, fresh.Request, "prompt"); !strings.Contains(prompt, revised) || strings.Contains(prompt, castingDirection) {
		t.Errorf("the refreshed model request must use the card's revised direction, got %q", prompt)
	}
	if fresh.RequestDigest == normal.RequestDigest {
		t.Error("refresh did not recompile the line with the revised direction")
	}
	rejectedGrant := f.call(t, "", spendGrantArgs(normal.Quote, *normal.ReserveMicros, f.at.Add(20*time.Minute))...)
	assertPlaybackFailure(t, rejectedGrant, "QUOTE_STALE")
	assertSceneErrorSubject(t, rejectedGrant, normal.Quote)
	shown := f.call(t, "", "show", override.Quote)
	unchanged := readQuoteInspection(t, f.current, shown)
	if unchanged.Applicability != "applicable" {
		t.Fatalf("explicit direction quote changed applicability after the card edit: %s", shown.body)
	}
	assertFrozenQuote(t, override.recordingQuoteJob, unchanged)
	assertRoleJSONEqual(t, override.Request, editorialField[json.RawMessage](t, shown.body, "request"))

	relay := openRouterRelay(t)
	readyResult := f.post(t, order, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	})
	f.update(t, readyResult)
	ready := readSubmitJob(t, readyResult, f.current)
	f.assertPlayable(t, ready.Take, voiceSampleDigest(relay))

	for _, args := range [][]string{
		{"cast", "--voice", roleVoice, "--line", " \t\n"},
		{"cast", "--voice", roleVoice, "--line", castingLine, "--direction", ""},
		{"cast", "--voice", roleVoice, "--line", castingLine, "--direction", " \t\n"},
	} {
		assertPlaybackFailure(t, f.call(t, "", args...), "INVALID_AUDITION_LINE")
	}
	for _, args := range [][]string{
		{"cast", "--voice", "missing-role", "--line", castingLine},
		{"cast", "--voice", "missing-role"},
	} {
		result := f.call(t, "", args...)
		assertPlaybackFailure(t, result, "VOICE_NOT_FOUND")
	}
}

func Test_CUE_332_FiveRolesKeepAPartialCastingAcrossRestartAndEdits(t *testing.T) {
	f := newRoleCastingFixture(t, "integrated-scene@1")
	voices := []string{roleVoice, "lookout", "captain", "engineer", "dispatch"}
	for _, voice := range voices {
		f.card(t, voice, castingDirection, false)
	}
	f.setReading(t, "Iz-a-bet")
	fundSpendProject(t, f.quoteHost, f.current)

	const first = "  Quietly, Ysabet watches the signal, then counts each flash.  "
	const spoken = "  Quietly, Iz-a-bet watches the signal, then counts each flash.  "
	const second = "He heard the final bell from the other side."
	const alternate = "Grow impatient without raising your voice."
	const failedLine = "Search the dark water for a trace of the light."
	const pendingLine = "Move the light further down before the next signal."
	planned := map[string][]roleAuditionRow{}
	recordImport := func(voice, line, reading, direction string, variant int, flags ...string) {
		t.Helper()
		f.at = f.at.Add(time.Second)
		quote := f.quote(t, voice, line, flags...)
		take := f.importTake(t, newRoleAuditionInput(t, quote, 2*reelRate, variant))
		planned[voice] = append(planned[voice], roleAuditionRow{
			roleAuditionText: roleAuditionText{voice, line, reading, direction},
			Job:              take.Job, Take: take.Ref, State: "playable",
		})
	}
	recordImport(roleVoice, first, spoken, castingDirection, 11)
	f.at = f.at.Add(time.Second)
	const lookoutLine = "A grey shape moved between the far buoys."
	lookoutQuote := f.quote(t, "lookout", lookoutLine)
	lookoutOrder := f.order(t, lookoutQuote)
	relay := openRouterRelay(t)
	lookoutResult := f.post(t, lookoutOrder, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	})
	f.update(t, lookoutResult)
	lookout := readSubmitJob(t, lookoutResult, f.current)
	planned["lookout"] = []roleAuditionRow{{
		roleAuditionText: roleAuditionText{"lookout", lookoutLine, lookoutLine, castingDirection},
		Job:              lookout.Ref, Take: lookout.Take, State: "playable",
	}}

	f.at = f.at.Add(time.Second)
	failedQuote := f.quote(t, "captain", failedLine)
	failedOrder := f.order(t, failedQuote)
	failed := f.post(t, failedOrder, func() (*http.Response, error) {
		return billingResponse(http.StatusBadRequest, `{"error":{"message":"Synthetic order rejected"}}`), nil
	})
	assertInterviewRejection(t, failed)
	failedJob := editorialField[struct{ Subject string }](t, failed.body, "error").Subject
	if !strings.HasPrefix(failedJob, "job:") {
		t.Fatalf("provider rejection did not identify its recorded job: %s", failed.body)
	}
	planned["captain"] = []roleAuditionRow{{
		roleAuditionText: roleAuditionText{"captain", failedLine, failedLine, castingDirection},
		Job:              failedJob, State: "failed",
	}}

	recordImport("engineer", "Stand back when the pump starts to turn.", "Stand back when the pump starts to turn.", castingDirection, 13)
	recordImport(roleVoice, second, second, alternate, 14, "--direction", alternate)
	f.at = f.at.Add(time.Second)
	pendingQuote := f.quote(t, "dispatch", pendingLine)
	pendingOrder := f.order(t, pendingQuote)
	pending := f.post(t, pendingOrder, func() (*http.Response, error) {
		return nil, errors.New("offline fixture lost the provider response")
	})
	assertInterviewRejection(t, pending)
	pendingJob := editorialField[struct{ Subject string }](t, pending.body, "error").Subject
	if !strings.HasPrefix(pendingJob, "job:") {
		t.Fatalf("lost response did not identify its recorded job: %s", pending.body)
	}
	planned["dispatch"] = []roleAuditionRow{{
		roleAuditionText: roleAuditionText{"dispatch", pendingLine, pendingLine, castingDirection},
		Job:              pendingJob, State: "pending",
	}}
	f.quote(t, roleVoice, "This quoted line never received an order.")
	f.assertNoScenes(t)

	before := make(map[string][]roleAuditionRow)
	for _, voice := range voices {
		before[voice] = f.readList(t, f.call(t, "", "cast", "--voice", voice))
		assertRoleRows(t, before[voice], planned[voice])
		reopened := f.readList(t, f.reopen(t, "cast", "--voice", voice))
		if !reflect.DeepEqual(before[voice], reopened) {
			t.Errorf("reopening changed %s's audition rows: %+v and %+v", voice, before[voice], reopened)
		}
	}

	f.card(t, roleVoice, "Let the last word trail off.", true)
	f.setReading(t, "Eye-zah-bet")
	f.update(t, f.call(t, "", "setup"))
	doc := sceneDocument{
		Title: "The working draft", Source: f.source, Draft: true,
		Cues: []sceneCue{{ID: castingCue, Kind: "dialogue", Voice: roleVoice, Text: castingLine}},
	}
	f.writeDraft(t, doc)
	// A verified scene audition for this speaker must stay outside the role list.
	scene := f.call(t, "", "cast", "01", castingCue, alternate)
	assertLedgerSuccess(t, scene, f.current)
	var sceneQuote roleQuoteView
	requireOK(t, json.Unmarshal(scene.body, &sceneQuote))
	shown := f.call(t, "", "show", sceneQuote.Quote)
	assertLedgerSuccess(t, shown, f.current)
	sceneQuote.Request = editorialField[json.RawMessage](t, shown.body, "request")
	f.importTake(t, newRoleAuditionInput(t, sceneQuote, 2*reelRate, 15))
	for _, voice := range voices {
		after := f.readList(t, f.reopen(t, "cast", "--voice", voice))
		assertRoleRows(t, after, planned[voice])
	}
}

func Test_CUE_333_RoleAuditionsStayOutOfTheScriptProgramAndDelivery(t *testing.T) {
	p := newAuditProduction(t, "integrated-scene@1")
	p.addScene(t, "01", "The Watch", "Signal Room", "Is the north light still showing?", false)
	productionTake := p.takeIn(t, "01", "watch", wireReferenceWAV(70_001, 2000))
	p.approve(t, productionTake)
	render, delivery := p.publish(t, "-4")
	f := &roleCastingFixture{quoteHost: newQuoteHost(t, p.root), current: p.current, source: p.source}
	fundSpendProject(t, f.quoteHost, f.current)

	steps := [][]string{
		{"status", "01"},
		{"show", "scene:01"},
		{"history", "scene:01"},
		{"estimate", "--script"},
		{"program", "--check"},
		{"show", "program"},
		{"history", "program"},
		{"show", delivery.Ref},
	}
	snapshot := func() [][]byte {
		t.Helper()
		var views [][]byte
		for _, args := range steps {
			result := f.call(t, "", args...)
			assertLedgerSuccess(t, result, f.current)
			var fields map[string]json.RawMessage
			requireOK(t, json.Unmarshal(result.body, &fields))
			delete(fields, "revision")
			delete(fields, "next_args")
			body, err := json.Marshal(fields)
			requireOK(t, err)
			views = append(views, body)
		}
		return views
	}
	scenesBefore := editorialField[[]json.RawMessage](t, f.call(t, "", "status").body, "scenes")
	before := snapshot()
	auditBefore := readDeliveryAudit(t, f.current, f.call(t, "", "check", "program", "--audit", "--cold"))
	quote := f.quote(t, "lina", "There is no path around the cliffs until the tide falls.")
	order := f.order(t, quote)
	relay := openRouterRelay(t)
	submitted := f.post(t, order, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	})
	f.update(t, submitted)
	job := readSubmitJob(t, submitted, f.current)
	held := settlementJobs(t, f.quoteHost, f.current, 1)[job.Ref]
	assertUnsettledCharge(t, held, order.grant.ReserveMicros)
	assertSettlementBudget(t, f.quoteHost, f.current, 0, order.grant.ReserveMicros, 1, 0)
	const charge = 357
	assertLedgerSuccess(t, f.call(t, "", manualChargeArgs(job.Ref, charge)...), f.current)
	assertSettledCharge(t, settlementJobs(t, f.quoteHost, f.current, 1)[job.Ref], held, charge, 0)
	assertSettlementBudget(t, f.quoteHost, f.current, charge, 0, 0, 0)

	scenesAfter := editorialField[[]json.RawMessage](t, f.reopen(t, "status").body, "scenes")
	if !reflect.DeepEqual(scenesBefore, scenesAfter) {
		t.Errorf("casting changed the scene list or readiness: %s and %s", scenesBefore, scenesAfter)
	}
	for i, after := range snapshot() {
		if !bytes.Equal(before[i], after) {
			t.Errorf("casting affected %v, before %s and after %s", steps[i], before[i], after)
		}
	}
	auditAfter := readDeliveryAudit(t, f.current, f.reopen(t, "check", "program", "--audit", "--cold"))
	assertAuditMaster(t, auditAfter, render, delivery, true)
	if !reflect.DeepEqual(auditBefore.Chapters, auditAfter.Chapters) || !reflect.DeepEqual(auditBefore.Cold, auditAfter.Cold) {
		t.Errorf("a role take affected selected chapter sources or independently reproduced audio")
	}
}

func Test_CUE_334_RoleAuditionListeningAndGenerationPermissionStayIndependent(t *testing.T) {
	f := newRoleCastingFixture(t, "integrated-scene@1")
	card := f.card(t, roleVoice, castingDirection, false)
	quote := f.quote(t, roleVoice, castingLine)
	f.assertNoGenerationReference(t)
	input := newRoleAuditionInput(t, quote, 3*reelRate+1, 22)
	take := f.importTake(t, input)
	requireOK(t, os.Remove(input.path))
	f.readList(t, f.reopen(t, "cast", "--voice", roleVoice))
	f.assertPlayable(t, take.Ref, input.receipt.AudioDigest)
	f.assertNoGenerationReference(t)

	castReference := []string{"cast-reference", take.Job, "--voice", roleVoice}
	generation := []string{"reference", take.Ref, "--voice", roleVoice, "--purpose", "generation"}
	for _, args := range [][]string{castReference, generation} {
		assertPlaybackFailure(t, f.call(t, "", args...), "GENERATION_PERMISSION_REQUIRED", "--permit-generation")
		f.assertNoGenerationReference(t)
	}
	f.update(t, f.call(t, "", "reference", take.Ref, "--voice", roleVoice, "--purpose", "listening"))
	second := f.importTake(t, newRoleAuditionInput(t, f.quote(t, roleVoice, "Can you see the small lantern up by the doorway?"), 3*reelRate, 23))
	f.update(t, f.call(t, "", "reference", second.Ref, "--voice", roleVoice, "--purpose", "listening"))
	comparison := readVoiceComparison(t, f.current, f.call(t, "", "compare", roleVoice, "--level-match"), card, take.Digest, second.Digest)
	for _, clip := range comparison.Clips {
		_, _, pcm := readListenWAV(t, listenAudioURL(t, clip.AudioURL))
		if listenPeak(pcm) == 0 {
			t.Error("a role audition lost its audible signal in the comparison")
		}
	}
	f.assertNoGenerationReference(t)
	f.update(t, f.call(t, "", append(castReference, "--permit-generation")...))
	f.assertGenerationTake(t, take)

	f.update(t, f.call(t, "", "reference", "--voice", roleVoice, "--withdraw-generation", "--base", f.current.Revision, "--reason", "Withdraw the sample for this offline evaluation."))
	f.assertNoGenerationReference(t)
	assertPlaybackFailure(t, f.call(t, "", castReference...), "GENERATION_PERMISSION_REQUIRED", "--permit-generation")
	f.update(t, f.call(t, "", append(generation, "--permit-generation")...))
	f.assertGenerationTake(t, take)
}

func Test_CUE_335_SavedCopyRetainsRoleAudioReceiptsAndConfirmedCharges(t *testing.T) {
	f := newRoleCastingFixture(t, "integrated-scene@1")
	f.card(t, roleVoice, castingDirection, false)
	fundSpendProject(t, f.quoteHost, f.current)
	f.update(t, f.call(t, "", "setup"))

	importQuote := f.quote(t, roleVoice, castingLine)
	input := newRoleAuditionInput(t, importQuote, 3*reelRate, 25)
	imported := f.importTake(t, input)
	requireOK(t, os.Remove(input.path))

	f.at = f.at.Add(time.Second)
	paid := f.quote(t, roleVoice, "Move the spare coil off the top step before dawn.")
	order := f.order(t, paid)
	relay := openRouterRelay(t)
	ready := f.post(t, order, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, reservationGeneration), nil
	})
	f.update(t, ready)
	job := readSubmitJob(t, ready, f.current)
	const charge = 721
	assertLedgerSuccess(t, syncFixtureCharge(t, f.quoteHost, job.Ref, lookupCostJSON("0.000721")), f.current)
	originalJob := f.readSpendJob(t, job.Ref)
	originalRows := f.readList(t, f.call(t, "", "cast", "--voice", roleVoice))
	if len(originalRows) != 2 {
		t.Fatalf("test requires one imported and one paid audition, got %+v", originalRows)
	}

	const name = "cast-copy"
	save := f.call(t, saveNoChanges, "run", "--save", name, "-")
	if save.status != 0 || save.Project == "" || save.Project == f.current.Project || save.Revision == "" {
		t.Fatalf("save must return a distinct project identity, got %s", save.body)
	}
	loc := f.call(t, "", "show", "revision:"+name)
	assertLedgerSuccess(t, loc, f.current)
	child := &roleCastingFixture{quoteHost: newQuoteHost(t, editorialField[string](t, loc.body, "path"))}
	child.at = f.at.Add(time.Minute)
	childStatus := child.reopen(t, "status")
	if childStatus.status != 0 || childStatus.projectIdentity != save.projectIdentity {
		t.Fatalf("saved casting copy did not reopen at its own identity: %s", childStatus.body)
	}
	child.current = childStatus.projectIdentity
	copiedRows := child.readList(t, child.reopen(t, "cast", "--voice", roleVoice))
	assertRoleRows(t, copiedRows, originalRows)

	for _, take := range []struct {
		ref, digest string
		quote       roleQuoteView
	}{
		{imported.Ref, input.receipt.AudioDigest, importQuote},
		{job.Take, voiceSampleDigest(relay), paid},
	} {
		child.assertPlayable(t, take.ref, take.digest)
		child.assertReceipt(t, take.ref, take.quote, take.digest)
		out := filepath.Join(t.TempDir(), "original.audio")
		assertLedgerSuccess(t, child.reopen(t, "export", take.ref, out), child.current)
		if digest := voiceSampleDigest(mustReadSavedFile(t, out)); digest != take.digest {
			t.Errorf("saved take %s exported original digest %s, want %s", take.ref, digest, take.digest)
		}
		// Attaching a take for listening validates both the exact receipt and
		// the retained audio through the public reference command.
		child.update(t, child.call(t, "", "reference", take.ref, "--voice", roleVoice, "--purpose", "listening"))
	}
	copiedJob := child.readSpendJob(t, job.Ref)
	assertSettledCharge(t, copiedJob, originalJob, charge, 0)
	assertSpendBudget(t, child.reopen(t, "budget"), child.current, spendBudget{confirmed: charge})
	child.assertNoGenerationReference(t)
	assertSettlementBudget(t, f.quoteHost, f.current, charge, 0, 0, 0)
}

func newRoleCastingFixture(t *testing.T, strategy string) *roleCastingFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "production")
	f := &roleCastingFixture{quoteHost: newQuoteHost(t, root), current: initProject(t, root)}
	source := filepath.Join(t.TempDir(), "story.txt")
	writeStory(t, source, castingLine+"\nThe watch waits for daylight.")
	imported := f.call(t, "", "import", "source", source, "--id", "story")
	f.update(t, imported)
	f.source = editorialField[string](t, imported.body, "ref")
	values := interviewValues(strategy)
	f.update(t, f.call(t, "", "answer", "title", values["title"], "audience", values["audience"],
		"treatment", values["treatment"], "narrator", values["narrator"], "sound", values["sound"], "strategy", strategy))
	return f
}

func (f *roleCastingFixture) update(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}

func (f *roleCastingFixture) card(t *testing.T, id, direction string, edit bool) voiceView {
	t.Helper()
	card := voiceCard{Name: "Role " + id, Direction: direction, Character: "Synthetic character notes", FishID: "fixture-fish-" + id}
	path := filepath.Join(t.TempDir(), "voice.json")
	writeVoiceCard(t, path, card)
	args := []string{"import", "voice", path, "--id", id}
	if edit {
		args = append(args, "--base", f.current.Revision)
	}
	result := f.call(t, "", args...)
	f.update(t, result)
	return voiceView{readVoiceSummary(t, result, "voice:"+id), card}
}

func (f *roleCastingFixture) setReading(t *testing.T, reading string) {
	t.Helper()
	f.update(t, f.call(t, "", "terms", "--set", "Ysabet", reading, "--apply", "--base", f.current.Revision))
}

func (f *roleCastingFixture) writeDraft(t *testing.T, doc sceneDocument) {
	t.Helper()
	f.update(t, f.call(t, "", "import", "scene", sceneInput(t, doc), "--id", "01", "--base", f.current.Revision))
}

func (f *roleCastingFixture) assertNoScenes(t *testing.T) {
	t.Helper()
	status := f.call(t, "", "status")
	assertLedgerSuccess(t, status, f.current)
	var state struct{ Scenes []json.RawMessage }
	requireOK(t, json.Unmarshal(status.body, &state))
	if len(state.Scenes) != 0 {
		t.Fatalf("expected a project with no scenes, got %s", status.body)
	}
}

func (f *roleCastingFixture) quote(t *testing.T, voice, line string, flags ...string) roleQuoteView {
	t.Helper()
	args := append([]string{"cast", "--voice", voice, "--line", line}, flags...)
	return f.readQuote(t, f.call(t, "", args...))
}

func (f *roleCastingFixture) readQuote(t *testing.T, result commandResult) roleQuoteView {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	assertNoRoleScene(t, result.body)
	var quote roleQuoteView
	requireOK(t, json.Unmarshal(result.body, &quote))
	f.assertIssued(t, quote.recordingQuoteJob)
	shown := f.call(t, "", "show", quote.Quote)
	assertLedgerSuccess(t, shown, f.current)
	assertNoRoleScene(t, shown.body)
	inspection := editorialField[json.RawMessage](t, shown.body, "request")
	if len(inspection) == 0 || !json.Valid(inspection) {
		t.Fatalf("role quote must retain a structured model request: %s", shown.body)
	}
	quote.Request = inspection
	return quote
}

func assertNoRoleScene(t *testing.T, body []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(body, &fields))
	if _, exists := fields["scene"]; exists {
		t.Errorf("a role audition has no scene field, got %s", body)
	}
}

func assertRoleText(t *testing.T, got roleAuditionText, voice, line, spoken, direction string) {
	t.Helper()
	got.Voice = strings.TrimPrefix(got.Voice, "voice:")
	if want := (roleAuditionText{voice, line, spoken, direction}); got != want {
		t.Errorf("audition text = %+v, want %+v", got, want)
	}
}

func assertRoleJSONEqual(t *testing.T, got, want []byte) {
	t.Helper()
	var a, b any
	requireOK(t, json.Unmarshal(got, &a))
	requireOK(t, json.Unmarshal(want, &b))
	if !reflect.DeepEqual(a, b) {
		t.Errorf("model request differs: got %s, want %s", got, want)
	}
}

func (f *roleCastingFixture) order(t *testing.T, quote roleQuoteView) reservationOrder {
	t.Helper()
	grant := grantOpenRouterQuote(t, f.quoteHost, f.current, quote.recordingQuoteJob, f.at.Add(20*time.Minute))
	return reservationOrder{quote.recordingQuoteJob, grant}
}

func (f *roleCastingFixture) post(t *testing.T, order reservationOrder, response func() (*http.Response, error)) commandResult {
	t.Helper()
	shown := f.call(t, "", "show", order.quote.Quote)
	assertLedgerSuccess(t, shown, f.current)
	request := editorialField[seedJob](t, shown.body, "request")
	if request.Prompt == "" || request.Model == "" {
		t.Fatalf("test requires a compiled Seed speech request: %s", shown.body)
	}
	var calls int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 || req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			t.Errorf("unexpected provider request %s %s", req.Method, req.URL)
			return nil, errors.New("offline transport rejected an unexpected request")
		}
		if req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey {
			t.Error("speech POST did not use the injected authorization")
		}
		data, err := io.ReadAll(req.Body)
		requireOK(t, err)
		var body map[string]json.RawMessage
		requireOK(t, json.Unmarshal(data, &body))
		assertWireKeys(t, body, "model", "input", "response_format", "provider")
		assertWireString(t, body, "model", request.Model)
		assertWireString(t, body, "input", request.Prompt)
		assertWireString(t, body, "response_format", "mp3")
		assertRoleJSONEqual(t, body["provider"], []byte(`{"only":["bytedance"]}`))
		return response()
	})
	result := callOpenRouter(t, f.quoteHost, quoteEvalOpenRouterKey, transport, "", order.args()...)
	if calls != 1 {
		t.Fatalf("authorized role order made %d POSTs, want one, got %s", calls, result.body)
	}
	return result
}

func (f *roleCastingFixture) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.playback.reopen(t, f.root, f.at, args...)
}

func newRoleAuditionInput(t *testing.T, quote roleQuoteView, frames, variant int) auditionInput {
	t.Helper()
	pcm := castingPCM(frames, variant)
	format, data := pcm16Chunks(reelRate, 2, pcm)
	wav := riffWAV(format, wavChunk{"JUNK", []byte{4, 6, 9}}, data)
	path := filepath.Join(t.TempDir(), "audition.wav")
	requireOK(t, os.WriteFile(path, wav, 0o600))
	return auditionInput{quote.Quote, path, reuseReceipt{quote.Request, quote.Provider, voiceSampleDigest(wav)}, pcm, wav}
}

func (f *roleCastingFixture) importTake(t *testing.T, input auditionInput) recordingView {
	t.Helper()
	result := f.call(t, "", input.importArgs(t, input.receipt)...)
	f.update(t, result)
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	if !strings.HasPrefix(take.Ref, "take:") || !strings.HasPrefix(take.Job, "job:") ||
		take.Digest != input.receipt.AudioDigest || take.Frames != len(input.pcm)/2 {
		t.Fatalf("expected an imported audition job with original audio, got %s", result.body)
	}
	return take
}

func (f *roleCastingFixture) assertPlayable(t *testing.T, ref, digest string) {
	t.Helper()
	if !strings.HasPrefix(ref, "take:") {
		t.Fatalf("a delivered role audition needs a take, got %q", ref)
	}
	assertSubmitPlayback(t, f.quoteHost, f.current, ref, digest)
}

func (f *roleCastingFixture) readList(t *testing.T, result commandResult) []roleAuditionRow {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	rows := editorialField[[]json.RawMessage](t, result.body, "auditions")
	parsed := make([]roleAuditionRow, len(rows))
	for i, row := range rows {
		assertNoRoleScene(t, row)
		requireOK(t, json.Unmarshal(row, &parsed[i]))
		if parsed[i].State == "" {
			parsed[i].State = parsed[i].Status
		}
	}
	return parsed
}

func assertRoleRows(t *testing.T, got, want []roleAuditionRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("role audition count = %d, want %d, got %+v", len(got), len(want), got)
	}
	for i, row := range got {
		expected := want[i]
		assertRoleText(t, row.roleAuditionText, strings.TrimPrefix(expected.Voice, "voice:"), expected.Line, expected.SpokenLine, expected.Direction)
		if row.Job != expected.Job || row.Take != expected.Take || roleState(row.State) != roleState(expected.State) {
			t.Errorf("role audition %d has job/state/take %+v, want %+v", i, row, expected)
		}
		if len(row.NextArgs) < 2 || slices.Contains(row.NextArgs, "") || row.NextArgs[0] == "cue" ||
			!slices.Contains(row.NextArgs, row.Job) && (row.Take == "" || !slices.Contains(row.NextArgs, row.Take)) {
			t.Errorf("role audition %d needs an actionable command for its own job or take, got %v", i, row.NextArgs)
		}
	}
}

func roleState(state string) string {
	switch state {
	case "reserved", "uncertain", "queued":
		return "pending"
	case "imported", "ready":
		return "playable"
	default:
		return state
	}
}

func (f *roleCastingFixture) assertNoGenerationReference(t *testing.T) {
	t.Helper()
	state := readVoiceSampleState(t, f.current, f.call(t, "", "show", "voice:"+roleVoice))
	if state.GenerationReference != nil {
		t.Errorf("an audition or listening attachment granted generation permission: %+v", state.GenerationReference)
	}
}

func (f *roleCastingFixture) assertGenerationTake(t *testing.T, take recordingView) {
	t.Helper()
	shown := f.call(t, "", "show", "voice:"+roleVoice)
	ref := assertGenerationReference(t, f.current, shown, take.SourcePath, take.Digest, (take.Frames+47)/48)
	source := editorialField[struct {
		SourceTake string `json:"source_take"`
		SourceJob  string `json:"source_job"`
	}](t, shown.body, "generation_reference")
	if source.SourceTake != take.Ref || source.SourceJob != take.Job {
		t.Errorf("generation reference has wrong audition provenance: %+v", source)
	}
	wav := retainedVoiceWAV(t, f.root, ref.Digest)
	assertListenStereo(t, wav, castingPCM(take.Frames, 22))
}

func (f *roleCastingFixture) assertReceipt(t *testing.T, take string, quote roleQuoteView, digest string) {
	t.Helper()
	history := f.reopen(t, "history", take)
	assertLedgerSuccess(t, history, f.current)
	receipts := editorialField[[]struct {
		Provider      string `json:"provider"`
		RequestDigest string `json:"request_digest"`
		AudioSHA256   string `json:"audio_sha256"`
	}](t, history.body, "receipts")
	if len(receipts) != 1 || receipts[0].Provider != quote.Provider ||
		receipts[0].RequestDigest != quote.RequestDigest || receipts[0].AudioSHA256 != digest {
		t.Errorf("receipt must bind the retained audio to the original quoted request, got %s", history.body)
	}
}

func (f *roleCastingFixture) readSpendJob(t *testing.T, ref string) settlementJob {
	t.Helper()
	result := f.reopen(t, "jobs")
	assertLedgerSuccess(t, result, f.current)
	for _, job := range editorialField[[]settlementJob](t, result.body, "jobs") {
		if job.Ref == ref {
			return job
		}
	}
	t.Fatalf("jobs did not retain %s: %s", ref, result.body)
	return settlementJob{}
}
