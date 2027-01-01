package evals_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	recoveryGeneration     = "eval-recording-generation-a27"
	recoverySyncBillingEnv = "CUE_EVAL_RECOVERY_SYNC_BILLING"
)

type recoveryOrderPart struct {
	submittedPart
	GenerationID *string `json:"generation_id"`
}

type recoveryFixture struct {
	root  string
	order orderEstimate
	audio []byte
	db    *sql.DB
}

func newRecoveryFixture(t *testing.T) recoveryFixture {
	t.Helper()
	root := pricedOrderProject(t)
	order := createOrder(t, root, previewTime, bellRequests, "Keep the paid bell recording")
	setOrderBudget(t, root, previewTime, 10000)
	authorizeSubmit(t, root, order, 1000)
	return recoveryFixture{root, order, fixtureSpeech(t), openCatalogFixture(t, root)}
}

func (f recoveryFixture) part() partEstimate {
	return f.order.Parts[0]
}

func (f recoveryFixture) fault(t *testing.T, sql string) {
	t.Helper()
	_, err := f.db.Exec(sql)
	requireOK(t, err)
}

func (f recoveryFixture) refuseReceiptWrites(t *testing.T) {
	t.Helper()
	f.fault(t, `CREATE TRIGGER eval_pause_delivery BEFORE INSERT ON spend_delivery_receipts
		BEGIN SELECT RAISE(ABORT, 'eval: cannot record the provider response'); END`)
}

func (f recoveryFixture) allowReceiptWrites(t *testing.T) {
	t.Helper()
	f.fault(t, `DROP TRIGGER eval_pause_delivery`)
}

func (f recoveryFixture) submitArrival(t *testing.T, order orderEstimate, audio []byte, generation string) string {
	t.Helper()
	count := 0
	respond := checkedSpeech(t, http.StatusOK, "audio/mpeg", audio)
	result := submitAt(t, f.root, order, previewTime, func(req *http.Request) (*http.Response, error) {
		count++
		response, err := respond(req)
		if generation != "" && response != nil {
			response.Header.Set("X-Generation-Id", generation)
		}
		return response, err
	})
	if count != 1 || result.status == 0 || !containsExactValue(result.body, order.Parts[0].reference()) {
		t.Fatalf("submit must receive one response and report the part whose recording it could not finish, got %d responses and %s", count, result.body)
	}
	part, raw := submitResultPart(t, result, order.Parts[0])
	var details struct{ Attempt string }
	requireOK(t, json.Unmarshal(raw, &details))
	if part.Take != "" || details.Attempt == "" {
		t.Fatalf("failed recording must report its existing attempt without publishing a take: %s", result.body)
	}
	return details.Attempt
}

func (f recoveryFixture) readPart(t *testing.T) recoveryOrderPart {
	t.Helper()
	expr := orderLookup(f.order.ID) + ".parts[0].summary()"
	part := evalValue[recoveryOrderPart](t, callInNewProcess(t, f.root, previewTime, "eval", expr))
	if part.reference() != f.part().reference() {
		t.Fatalf("reopened order returned part %q, want %q", part.reference(), f.part().reference())
	}
	return part
}

func (f recoveryFixture) assertUnpublished(t *testing.T) {
	t.Helper()
	if part := f.readPart(t); part.Take != "" || part.State == "recorded" {
		t.Errorf("unrecovered part exposed a take: %+v", part)
	}
	expr := `{"takes": project.takes, "selected": ` + authoringScene + `.take("bell")}`
	state := evalValue[struct {
		Takes    []json.RawMessage
		Selected json.RawMessage
	}](t, callInNewProcess(t, f.root, previewTime, "eval", expr))
	if len(state.Takes) != 0 || string(state.Selected) != "null" {
		t.Errorf("unrecovered audio was available to select or play: %+v", state)
	}
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 10000, 0, 1000, 9000, 0)
}

func (f recoveryFixture) assertRecovered(t *testing.T, generation string) submittedPart {
	t.Helper()
	part := f.readPart(t)
	if part.State != "recorded" || part.Charge != nil {
		t.Fatalf("recovered part must be recorded with its charge open: %+v", part)
	}
	requirePlanAmount(t, "recovered part hold", part.Hold, 1000)
	checkProviderTake(t, f.root, part.submittedPart, f.audio)
	requireRecordingMatch(t, plannedReuseJob(t, f.root, "07", "bell"), part.Take, "recorded", "matched")
	page := listenAt(t, f.root, previewTime, part.Take, "--stereo")
	if len(playbackWAV(t, page.Audio).PCM) == 0 {
		t.Errorf("recovered take %s did not play any audio", part.Take)
	}
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 10000, 0, 1000, 9000, 0)

	if generation == "" {
		if part.GenerationID != nil {
			t.Errorf("recovered part invented generation ID %q", *part.GenerationID)
		}
	} else if part.GenerationID == nil || *part.GenerationID != generation {
		t.Errorf("recovered part lost the original generation ID %q", generation)
	}
	return part.submittedPart
}

func recoverySync(t *testing.T, root string, generations ...string) (commandResult, bool) {
	t.Helper()
	settlement := submitChargeHelp(t)
	child := newScriptProcess(t, root, previewTime, "sync")
	if settlement {
		child.command.Env = append(os.Environ(), recoverySyncBillingEnv+"="+strings.Join(generations, ","))
	}
	requireOK(t, child.command.Start())
	return child.result(t), settlement
}

func requireLocalSync(t *testing.T, root string, generations ...string) commandResult {
	t.Helper()
	result, settlement := recoverySync(t, root, generations...)
	if result.status != 0 && !settlement {
		t.Fatalf("sync could not recover a complete local response: %s", result.body)
	}
	return result
}

func recoverySyncRead(req *http.Request) *http.Response {
	billing, enabled := os.LookupEnv(recoverySyncBillingEnv)
	if !enabled || req.Method != http.MethodGet || req.Body != nil || req.URL.Scheme != "https" || req.URL.Host != "openrouter.ai" {
		return nil
	}
	switch req.URL.Path {
	case "/api/v1/models":
		if req.URL.String() == openRouterPriceURL && req.Header.Get("Authorization") == "" {
			response, _ := syncPriceCatalog().response()
			return response
		}
	case "/api/v1/generation":
		if req.Header.Get("Authorization") != "Bearer "+scriptEnvironment("")("OPENROUTER_API_KEY") || len(req.URL.Query()) != 1 {
			return nil
		}
		id := req.URL.Query().Get("id")
		for _, allowed := range strings.Split(billing, ",") {
			if id != "" && id == allowed {
				// Leave the original hold open while enabling the later billing route.
				return speechResponse(http.StatusNotFound, "application/json", []byte(`{}`))
			}
		}
	}
	return nil
}

func Test_CUE_611_SyncRecoversExactProviderResponseAcrossProcesses(t *testing.T) {
	f := newRecoveryFixture(t)
	listeningCache(t)
	f.refuseReceiptWrites(t)
	f.submitArrival(t, f.order, f.audio, recoveryGeneration)
	f.allowReceiptWrites(t)
	f.assertUnpublished(t)
	for _, path := range findRetainedAudio(t, f.root, f.audio) {
		got, err := os.ReadFile(path)
		requireOK(t, err)
		if !bytes.Equal(got, f.audio) {
			t.Fatalf("kept recording %s did not preserve the exact response bytes", path)
		}
	}
	requireLocalSync(t, f.root, recoveryGeneration)
	f.assertRecovered(t, recoveryGeneration)
}

func Test_CUE_611_SubmitRecoversOnlyItsOwnOrderWithoutCredentials(t *testing.T) {
	f := newRecoveryFixture(t)
	steps := createOrder(t, f.root, previewTime, `[r for r in `+keeperRequests+` if r.job == "steps"]`, "Keep the paid footsteps")
	authorizeSubmit(t, f.root, steps, 2000)
	_, otherAudio := recordingWAV(t, t.TempDir(), "other-response.wav", 2, 3600, 2100)
	f.refuseReceiptWrites(t)
	f.submitArrival(t, f.order, f.audio, recoveryGeneration)
	f.submitArrival(t, steps, otherAudio, "eval-independent-generation")
	f.allowReceiptWrites(t)
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 10000, 0, 3000, 7000, 0)

	result := callScriptWithEnvironment(t, f.root, "", previewTime, func(string) string { return "" }, "submit", f.order.ID)
	orderSubmittedParts(t, result, true)
	bell := assertSubmitState(t, result, f.part(), "recorded")
	checkProviderTake(t, f.root, bell, f.audio)
	expr := "[take.ref for take in project.takes]"
	takes := evalValue[[]string](t, callInNewProcess(t, f.root, previewTime, "eval", expr))
	if len(takes) != 1 || takes[0] != bell.Take {
		t.Fatalf("submitting the bell should only recover its own recording, got %v", takes)
	}
	requireLocalSync(t, f.root, recoveryGeneration, "eval-independent-generation")
	expr = orderLookup(steps.ID) + ".parts[0].summary()"
	recovered := evalValue[recoveryOrderPart](t, callInNewProcess(t, f.root, previewTime, "eval", expr))
	if recovered.State != "recorded" || recovered.reference() != steps.Parts[0].reference() {
		t.Fatalf("sync did not recover the remaining part: %+v", recovered)
	}
	if recovered.GenerationID == nil || *recovered.GenerationID != "eval-independent-generation" {
		t.Error("sync did not keep the independent recording's own generation ID")
	}
	checkProviderTake(t, f.root, recovered.submittedPart, otherAudio)
	assertOrderBudget(t, readOrderBudget(t, f.root, previewTime), 10000, 0, 3000, 7000, 0)
}

func Test_CUE_612_KeptRecordingWithChangedBytesOrIDStaysUnpublished(t *testing.T) {
	for _, target := range []string{"audio bytes", "generation ID"} {
		t.Run(target, func(t *testing.T) {
			f := newRecoveryFixture(t)
			_, f.audio = recordingWAV(t, t.TempDir(), "original.wav", 2, 3600, 1600)
			f.refuseReceiptWrites(t)
			attempt := f.submitArrival(t, f.order, f.audio, recoveryGeneration)
			f.allowReceiptWrites(t)
			f.assertUnpublished(t)
			for _, path := range findRetainedAudio(t, f.root, f.audio) {
				switch target {
				case "audio bytes":
					_, other := recordingWAV(t, t.TempDir(), "other.wav", 2, 3600, 2100)
					requireOK(t, os.WriteFile(path, other, 0o600))
				case "generation ID":
					receipt := filepath.Join(filepath.Dir(path), "response.json")
					data, err := os.ReadFile(receipt)
					requireOK(t, err)
					info, err := os.Stat(receipt)
					requireOK(t, err)
					if !containsExactValue(data, recoveryGeneration) {
						t.Fatalf("kept response for %s lost generation ID %q", f.part().reference(), recoveryGeneration)
					}
					data = bytes.Replace(data, []byte(recoveryGeneration), []byte("eval-incorrect-generation"), 1)
					requireOK(t, os.Chmod(receipt, 0o600))
					requireOK(t, os.WriteFile(receipt, data, 0o600))
					requireOK(t, os.Chmod(receipt, info.Mode().Perm()))
				}
			}
			result, _ := recoverySync(t, f.root, recoveryGeneration)
			assertRecoveryRefusal(t, result, f.part(), attempt)
			f.assertUnpublished(t)
		})
	}
}

func assertRecoveryRefusal(t *testing.T, result commandResult, expected partEstimate, attempt string) {
	t.Helper()
	namesPart := containsExactValue(result.body, expected.reference()) ||
		attempt != "" && containsExactValue(result.body, attempt)
	if result.status == 0 || !namesPart {
		t.Fatalf("sync must refuse the invalid recovery and identify %s: %s", expected.reference(), result.body)
	}
}

func (f recoveryFixture) crashAfterReceipt(t *testing.T) string {
	t.Helper()
	// Stall the final status update long enough to interrupt the child at the
	// committed receipt boundary. The trigger's transaction rolls back on exit.
	f.fault(t, `CREATE TRIGGER eval_pause_ready BEFORE UPDATE OF status ON spend_submissions
		WHEN NEW.status = 'ready' BEGIN
		SELECT sum(step) FROM (WITH RECURSIVE wait(step) AS (
			VALUES(1) UNION ALL SELECT step+1 FROM wait WHERE step < 1000000000
		) SELECT step FROM wait); END`)
	traffic := t.TempDir()
	child := startSubmitProcess(t, f.root, f.order, previewTime, traffic, "", nil)
	child.awaitRequest(t, traffic)
	var attempt string
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		err := f.db.QueryRow(`SELECT ref FROM spend_delivery_receipts`).Scan(&attempt)
		if err == nil {
			break
		}
		if !errors.Is(err, sql.ErrNoRows) && !strings.Contains(err.Error(), "SQLITE_BUSY") {
			t.Fatal(err)
		}
		select {
		case err := <-child.done:
			t.Fatalf("submit stopped before its delivery checkpoint: %v %s", err, child.stdout.String())
		case <-deadline.C:
			t.Fatal("submit did not reach its durable delivery checkpoint")
		case <-tick.C:
		}
	}
	requireOK(t, child.command.Process.Kill())
	select {
	case err := <-child.done:
		if err == nil {
			t.Fatal("submit child returned normally after interruption")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("interrupted submit child did not exit")
	}
	f.fault(t, `DROP TRIGGER eval_pause_ready`)
	findRetainedAudio(t, f.root, f.audio)
	f.assertUnpublished(t)
	return attempt
}

func Test_CUE_613_CrashRecoveryVerifiesTheCommittedReceiptAndIsIdempotent(t *testing.T) {
	for _, target := range []string{"intact", "audio bytes", "request", "generation ID"} {
		t.Run(target, func(t *testing.T) {
			f := newRecoveryFixture(t)
			listeningCache(t)
			attempt := f.crashAfterReceipt(t)
			switch target {
			case "audio bytes":
				damageDeliveryOriginals(t, findRetainedAudio(t, f.root, f.audio), false)
			case "request":
				f.fault(t, `UPDATE spend_delivery_receipts SET inputs =
					json_set(inputs, '$.Request.request_digest', 'different-request')`)
			case "generation ID":
				f.fault(t, `UPDATE spend_delivery_receipts SET generation_id = 'different-generation'`)
			}
			if target != "intact" {
				result, _ := recoverySync(t, f.root)
				assertRecoveryRefusal(t, result, f.part(), attempt)
				f.assertUnpublished(t)
				return
			}
			first := requireLocalSync(t, f.root)
			part := f.assertRecovered(t, "")
			before := snapshotTree(t, f.root)
			second := requireLocalSync(t, f.root)
			assertTree(t, f.root, before)
			if again := f.assertRecovered(t, ""); again.Take != part.Take || second.projectIdentity != first.projectIdentity {
				t.Errorf("sync replay changed take %q to %q or revision %+v to %+v", part.Take, again.Take, first.projectIdentity, second.projectIdentity)
			}
		})
	}
}

func Test_CUE_614_SyncRecoversPlayableAudioWithNoInventedGenerationID(t *testing.T) {
	f := newRecoveryFixture(t)
	listeningCache(t)
	f.refuseReceiptWrites(t)
	f.submitArrival(t, f.order, f.audio, "")
	f.allowReceiptWrites(t)
	f.assertUnpublished(t)
	requireLocalSync(t, f.root)
	f.assertRecovered(t, "")
}
