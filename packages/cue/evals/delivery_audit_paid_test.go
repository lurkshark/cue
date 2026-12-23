package evals_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func Test_CUE_211_PaidLayeredProductionRecoversAndReconciles(t *testing.T) {
	f := newAuditProduction(t, "layered-scene@1")
	host := &quoteHost{root: f.root, playback: f.playbackFixture, at: f.now}
	wire := func() *wireSceneFixture { return &wireSceneFixture{root: f.root, current: f.current, host: host} }
	const line = "The relay at Point Orra is calling us home."
	const reading = "The relay at Point OR-ah is calling us home."
	doc := f.addScene(t, "01", "The Last Signal", "Watch Room", line, true)
	fundSpendProject(t, host, f.current)
	relay := openRouterRelay(t)
	const castID, speechID = "cast-generation", "dialogue-generation"
	cast := (&castingFixture{quoteHost: host, current: f.current}).quote(t, "opening", castingDirection)
	assertCastingRequest(t, cast, line, castingDirection, "fixture-lina", doc.Cues[1].Description)
	castBody := wire().export(t, cast.Quote, "audition")[0]
	var audition submitJobView
	f.current, audition = submitCompiledOpenRouterJob(t, wire(), cast.recordingQuoteJob, castBody, relay, castID)
	sample := assertOpenRouterTake(t, host, f.current, audition, "01", relay)
	assertSettlementBudget(t, host, f.current, 0, *cast.ReserveMicros, 1, 0)
	f.write(t, "cast-reference", audition.Ref, "--voice", "lina", "--permit-generation")
	voice := f.read(t, "show", "voice:lina")
	ref := readVoiceSampleState(t, f.current, voice).GenerationReference
	if ref == nil || ref.SourceDigest != sample.Digest || ref.Digest == "" || ref.DurationMS != sample.DurationMS {
		t.Fatalf("permitted casting sample did not reopen on the voice: %s", voice.body)
	}
	f.write(t, "terms", "--set", "Orra", "OR-ah", "--apply", "--base", f.current.Revision)
	// Only the optional Seed line test should carry the cast WAV. The layered
	// performance uses a Fish voice ID, and the isolated effect has no cast.
	test := (&castingFixture{quoteHost: host, current: f.current}).inspectQuote(t, f.read(t, "test-line", "01", "opening"), false)
	var creative layeredJob
	requireOK(t, json.Unmarshal(test.Request, &creative))
	if !strings.Contains(creative.Prompt, reading) || len(test.References) != 1 || test.References[0].Digest != ref.Digest {
		t.Fatalf("line test lost the reading or the permitted sample: %+v", test.recordingQuoteJob)
	}
	assertWireJob(t, wire().export(t, test.Quote, "test-line")[0], creative, "openrouter", [][]byte{retainedVoiceWAV(t, f.root, ref.Digest)})
	inputs := wire().creativeJobs(t, "performance", "relay")
	turns := inputs[0].Turns
	if len(turns) != 1 || turns[0].Voice != "fixture-lina" || !strings.Contains(turns[0].Text, reading) ||
		!strings.Contains(turns[0].Text, "[With a held breath]") || !strings.Contains(turns[0].Text, "[Measured and close]") ||
		!strings.Contains(inputs[1].Prompt, doc.Cues[1].Description) {
		t.Fatalf("expected directed glossary-aware speech and separate sound: %+v", inputs)
	}
	bodies := wire().export(t, "01", "performance", "relay")
	for i, input := range inputs {
		assertWireJob(t, bodies[i], input, "openrouter", nil)
	}
	estimate := readSceneQuote(t, f.current, f.read(t, "estimate", "01"))
	jobs := indexQuoteJobs(t, estimate, "performance", "relay")
	speechQuote, soundQuote := jobs["performance"], jobs["relay"]
	size := int64(len(turns[0].Text))
	assertQuotePrice(t, speechQuote, "performance", strategyDramaModel, "openrouter", "utf8_bytes", size, size*10, size*10)
	assertQuotePrice(t, soundQuote, "relay", strategySeedModel, "openrouter", "duration", 800, 2000, 3000)
	assertNewQuoteSpend(t, estimate, size*10+2000, size*10+3000)

	// This synthetic 48 kHz MP3 has 288-byte frames. Give each job
	// a different number of complete frames so substitution is observable.
	dialogueBytes, effectBytes := relay[:100*288], relay[:45*288]
	var speech submitJobView
	f.current, speech = submitCompiledOpenRouterJob(t, wire(), speechQuote, bodies[0], dialogueBytes, speechID)
	dialogue := assertOpenRouterTake(t, host, f.current, speech, "01", dialogueBytes)
	assertSettlementBudget(t, host, f.current, 0, *cast.ReserveMicros+size*10, 2, 0)
	billing := newPendingBillingTransport(t, func(_ *http.Request, id string, _ int) (*http.Response, error) {
		switch id {
		case castID:
			return billingCost(id, "0.001234"), nil
		case speechID:
			return billingCost(id, "0.0003201"), nil
		default:
			return nil, fmt.Errorf("unexpected billing lookup for %q", id)
		}
	})
	syncPending := func() commandResult {
		return callOpenRouter(t, host, quoteEvalOpenRouterKey, billing, "", "sync-cost", "--pending")
	}
	assertBillingBatch(t, syncPending(), f.current, []string{audition.Ref, speech.Ref}, nil, nil)
	billing.assertCalls(t, map[string]int{castID: 1, speechID: 1})
	const remoteTotal = 1234 + 321
	assertSettlementBudget(t, host, f.current, remoteTotal, 0, 0, 0)
	noNetwork := &saveSpendTransport{}
	replay := func(job submitJobView) {
		t.Helper()
		result := callOpenRouter(t, host, quoteEvalOpenRouterKey, noNetwork, "", "submit", job.Quote, "--grant", job.Grant)
		assertSameReservation(t, readSubmitJob(t, result, f.current), job)
	}
	replay(speech)

	order := reservationOrder{soundQuote, grantOpenRouterQuote(t, host, f.current, soundQuote, host.at.Add(20*time.Minute))}
	interruptAuditSound(t, host, order, bodies[1], effectBytes)
	var stopped settlementJob
	for _, row := range settlementJobs(t, host, f.current, 3) {
		if row.Quote == soundQuote.Quote {
			stopped = row
		}
	}
	if stopped.Status == "" || stopped.Status == "ready" || stopped.Take != "" || stopped.RequestDigest != soundQuote.RequestDigest || stopped.Grant != order.grant.ID {
		t.Fatalf("expected an interrupted, unselected sound attempt: %+v", stopped)
	}
	assertUnsettledCharge(t, stopped, 3000)
	assertSettlementBudget(t, host, f.current, remoteTotal, 3000, 1, 0)
	assertInterruptedNext(t, f.read(t, "next"), f.current, stopped.Ref)
	recovery := f.write(t, "recover", stopped.Ref)
	sound := assertReadyOpenRouterJob(t, recovery, f.current, stopped.Ref, soundQuote, order.grant, "")
	effect := assertOpenRouterTake(t, host, f.current, sound, "01", effectBytes)
	replay(sound)
	repeated := callOpenRouter(t, host, quoteEvalOpenRouterKey, noNetwork, "", "recover", sound.Ref)
	assertSameReservation(t, readSubmitJob(t, repeated, f.current), sound)
	lookup := callOpenRouter(t, host, quoteEvalOpenRouterKey, noNetwork, "", "sync-cost", sound.Ref)
	assertSubmitRecovery(t, lookup, `(?i)\bcharge\s+`+regexp.QuoteMeta(sound.Ref)+`(?:\s|$)`)
	refs := []string{audition.Ref, speech.Ref, sound.Ref}
	assertBillingBatch(t, syncPending(), f.current, nil, refs, []string{sound.Ref})
	assertSettlementBudget(t, host, f.current, remoteTotal, 3000, 1, 0)
	ledger := settlementJobs(t, host, f.current, 3)
	assertUnsettledCharge(t, ledger[sound.Ref], 3000)
	assertSettledCharge(t, ledger[audition.Ref], settlementJob{submitJobView: audition}, 1234, 0)
	assertSettledCharge(t, ledger[speech.Ref], settlementJob{submitJobView: speech}, 321, 0)
	assertPaidReuse(t, f, speech, sound, false)

	f.commit(t, "layered-relay", setLayeredMix(t, layeredDraft{Version: 1, DialogueSHA256: dialogue.Digest, Gaps: []layeredGap{},
		Layers: map[string]layeredLayer{"relay": {AudioSHA256: effect.Digest, Anchor: "finish", GainDB: -3}}}))
	f.approve(t, dialogue, effect)
	render, delivery := f.publish(t, "-3")
	f.logDelivery(t, render)
	if render.Manifest.Frames != dialogue.Frames+effect.Frames {
		t.Fatalf("layered master lost the recovered sound tail: %d frames, want %d+%d", render.Manifest.Frames, dialogue.Frames, effect.Frames)
	}
	_, _, masterPCM := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	if listenPeak(masterPCM[2*dialogue.Frames:]) == 0 {
		t.Fatal("the recovered effect's entire interval in the published master is silent")
	}
	handoff := f.read(t, "next")
	next := readOperationalNext(t, f.current, handoff)
	exposure := editorialField[json.RawMessage](t, handoff.body, "billing")
	assertBillingJobSummary(t, editorialField[json.RawMessage](t, exposure, "jobs"),
		[]settlementJob{ledger[audition.Ref], ledger[speech.Ref], ledger[sound.Ref]})
	assertBillingBudgetFields(t, next.Billing.Budget, f.read(t, "budget").body)
	assertHandoffMaster(t, next.Delivery, delivery.Ref, delivery.Digest, render.Manifest.programManifest, false)
	if !resumeTargets(next.NextArgs, sound.Ref, "charge") {
		t.Errorf("missing-ID hold should lead the handoff: %q", next.NextArgs)
	}
	playHandoffAction(t, &f.stagePerformanceFixture, next.Delivery.ListenArgs, delivery.Digest)
	audit := func(t *testing.T, confirmed, held, pending int64) deliveryAudit {
		t.Helper()
		before := snapshotTree(t, f.root)
		result := f.audit(t, true)
		assertTree(t, f.root, before)
		report := readDeliveryAudit(t, f.current, result)
		assertAuditMaster(t, report, render, delivery, true)
		assertAuditTakes(t, report, dialogue, effect)
		for i, job := range []submitJobView{speech, sound} {
			take := report.Chapters[0].SelectedTakes[i]
			if take.RequestStatus != "matched" || take.RequestDigest != job.RequestDigest || take.RequestTake != job.Take {
				t.Errorf("audit lost matched request for %s: %+v", job.Ref, take)
			}
		}
		assertAuditBudget(t, report, spendFunds, confirmed, held, pending)
		assertAuditLedger(t, report, ledger)
		return report
	}
	t.Run("CUE_212_outstanding_sound_hold", func(t *testing.T) {
		report := audit(t, remoteTotal, 3000, 1)
		assertAuditFinding(t, report, "OUTSTANDING_HOLD", sound.Ref, "charge")
	})

	const manualCost = 1973
	f.read(t, manualChargeArgs(sound.Ref, manualCost)...)
	assertSettlementBudget(t, host, f.current, remoteTotal+manualCost, 0, 0, 0)
	charged := f.read(t, "jobs")
	f.read(t, manualChargeArgs(sound.Ref, manualCost)...)
	assertSubmitSnapshot(t, charged, f.read(t, "jobs"))
	beforeSettlement := ledger[sound.Ref]
	ledger = settlementJobs(t, host, f.current, 3)
	assertSettledCharge(t, ledger[sound.Ref], beforeSettlement, manualCost, 0)
	assertSettlementBudget(t, host, f.current, remoteTotal+manualCost, 0, 0, 0)
	assertBillingBatch(t, syncPending(), f.current, nil, refs, nil)
	replay(sound)
	assertSubmitPlayback(t, host, f.current, effect.Ref, effect.Digest)
	settled := readOperationalNext(t, f.current, f.read(t, "next"))
	assertHandoffMaster(t, settled.Delivery, delivery.Ref, delivery.Digest, render.Manifest.programManifest, false)
	playHandoffAction(t, &f.stagePerformanceFixture, settled.NextArgs, delivery.Digest)
	t.Run("settled_delivery", func(t *testing.T) {
		report := audit(t, remoteTotal+manualCost, 0, 0)
		for _, finding := range report.Findings {
			if finding.Code == "OUTSTANDING_HOLD" {
				t.Errorf("settled delivery still recommends a charge: %+v", finding)
			}
		}
	})
	doc.Cues[1].Description = "Two muted relay clicks under the floor"
	f.write(t, "import", "scene", sceneInput(t, doc), "--id", "01", "--base", f.current.Revision)
	assertPaidReuse(t, f, speech, sound, true)
	stale := readOperationalNext(t, f.current, f.read(t, "next"))
	assertHandoffMaster(t, stale.Delivery, delivery.Ref, delivery.Digest, render.Manifest.programManifest, true)
	playHandoffAction(t, &f.stagePerformanceFixture, stale.Delivery.ListenArgs, delivery.Digest)
	assertSettlementBudget(t, host, f.current, remoteTotal+manualCost, 0, 0, 0)
	billing.assertCalls(t, map[string]int{castID: 1, speechID: 1})
	if calls := noNetwork.calls.Load(); calls != 0 {
		t.Errorf("recovery or replay made %d additional requests", calls)
	}
}

func interruptAuditSound(t *testing.T, host *quoteHost, order reservationOrder, wire wireExportJob, response []byte) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(host.root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	defer db.Close()
	capture := filepath.Join(t.TempDir(), "sound.json")
	interruptOrderAtReady(t, host, db, order, response, "", capture)
	raw, err := os.ReadFile(capture)
	requireOK(t, err)
	var got, want map[string]any
	requireOK(t, json.Unmarshal(raw, &got))
	requireOK(t, json.Unmarshal(wire.Body, &want))
	if order.quote.RequestDigest != wire.RequestDigest || !reflect.DeepEqual(got, want) {
		t.Fatalf("interrupted POST did not submit the quoted sound body: %s", raw)
	}
}

func assertPaidReuse(t *testing.T, f *auditProduction, speech, sound submitJobView, changed bool) {
	t.Helper()
	estimate := readSceneQuote(t, f.current, f.read(t, "estimate", "01"))
	jobs := indexQuoteJobs(t, estimate, "performance", "relay")
	check := readReuseJobs(t, f.current, f.read(t, "check", "01"))
	for _, job := range []submitJobView{speech, sound} {
		quote, row := jobs[job.Job], check[job.Job]
		if row.Take != job.Take || quote.RequestDigest != row.RequestDigest {
			t.Errorf("lost selected take or request identity for %s: %+v, %+v", job.Job, row, quote)
		}
		if changed && job.Ref == sound.Ref {
			assertReuseJob(t, row, "stale", "")
			if quote.Action != "record" || quote.RequestDigest == job.RequestDigest || quote.Quote == "" || quote.RequestTake != "" {
				t.Errorf("revised effect must require a fresh order: %+v", quote)
			}
		} else {
			assertReuseJob(t, row, "matched", job.Take)
			if quote.Action != "reuse" || quote.RequestDigest != job.RequestDigest || quote.Quote != "" || quote.RequestTake != job.Take {
				t.Errorf("exact receipt must avoid a second purchase: %+v", quote)
			}
		}
	}
	if changed {
		assertNewQuoteSpend(t, estimate, 2000, 3000)
	} else {
		assertNewQuoteSpend(t, estimate, 0, 0)
	}
}

func assertAuditLedger(t *testing.T, report deliveryAudit, want map[string]settlementJob) {
	t.Helper()
	got := make(map[string]settlementJob)
	for _, row := range report.Billing.Jobs {
		got[row.Ref] = row.settlementJob
		state := "settled"
		if row.ChargeMicros == nil {
			state = "missing_generation_id"
		}
		if row.BillingState != state {
			t.Errorf("billing state for %s = %q, want %q", row.Ref, row.BillingState, state)
		}
	}
	if len(report.Billing.Jobs) != len(want) || !reflect.DeepEqual(got, want) {
		t.Errorf("audit changed the job ledger: got %+v, want %+v", got, want)
	}
}
