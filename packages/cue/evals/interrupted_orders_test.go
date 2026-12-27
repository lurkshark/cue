package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
	"modernc.org/sqlite"
)

func Test_CUE_195_LostResponseKeepsOneUncertainOrder(t *testing.T) {
	relay := openRouterRelay(t)
	tests := []struct {
		name, code string
		httpStatus int
		response   func() (*http.Response, error)
	}{
		{"timeout", "OPENROUTER_TIMEOUT", 0, func() (*http.Response, error) { return nil, context.DeadlineExceeded }},
		{"connection failure", "OPENROUTER_UNAVAILABLE", 0, func() (*http.Response, error) { return nil, io.ErrUnexpectedEOF }},
		{"lost body", "OPENROUTER_INTERRUPTED", http.StatusOK, func() (*http.Response, error) {
			response := openRouterAudioResponse(relay, reservationGeneration)
			response.Body = io.NopCloser(io.MultiReader(bytes.NewReader(relay), openRouterInterruptedReader{}))
			return response, nil
		}},
		{"invalid MP3", "OPENROUTER_INVALID_AUDIO", http.StatusOK, func() (*http.Response, error) {
			return openRouterAudioResponse([]byte("undecodable speech"), reservationGeneration), nil
		}},
		{"HTTP rejection", "OPENROUTER_RESPONSE_FAILED", http.StatusServiceUnavailable, func() (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			host, current, orders := matchingReservationOrders(t)
			var calls atomic.Int64
			transport := priceTransport(func(req *http.Request) (*http.Response, error) {
				if n := calls.Add(1); n != 1 || req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
					t.Errorf("unexpected exchange %d: %s %s", n, req.Method, req.URL)
					return nil, errors.New("unexpected exchange")
				}
				return tc.response()
			})
			submit := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", orders[0].args()...)
			assertPlaybackFailure(t, submit, tc.code)
			assertSubmitRecovery(t, submit, `(?i)\brecover\b`)

			read := func(args ...string) commandResult {
				return host.playback.reopen(t, host.root, host.at, args...)
			}
			ledger := read("jobs")
			job := interruptedJob(t, ledger, current, orders[0])
			assertSceneErrorSubject(t, submit, job.Ref)
			wantStatus := "uncertain"
			if tc.httpStatus == http.StatusServiceUnavailable {
				wantStatus = "failed"
			}
			if job.Status != wantStatus {
				t.Errorf("%s must retain status %q, got %s", tc.name, wantStatus, ledger.body)
			}
			failures := editorialField[[]struct {
				Code       string `json:"failure_code"`
				HTTPStatus int    `json:"http_status"`
			}](t, ledger.body, "jobs")
			if got := failures[0]; got.Code != tc.code || got.HTTPStatus != tc.httpStatus {
				t.Errorf("reopened attempt must retain failure %s and observed HTTP status %d, got %s", tc.code, tc.httpStatus, ledger.body)
			}
			if tc.httpStatus != http.StatusServiceUnavailable {
				assertInterruptedNext(t, read("next"), current, job.Ref)
			}
			assertInterruptedBudget(t, read("budget"), current, orders[0])
			assertInterruptedRecoveryRefused(t, callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "recover", job.Ref), job.Ref)
			assertInterruptedUnplayable(t, read("check", "01"), current)
			// Reopen the exact request with both the original grant and a different
			// grant for the same fingerprint, both independently affordable.
			assertSameReservation(t, readSubmitJob(t, read(orders[0].args()...), current), job)
			assertSameReservation(t, readSubmitJob(t, callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", orders[1].args()...), current), job)
			assertEquivalentWorkflowResults(t, ledger, read("jobs"))
			assertInterruptedBudget(t, read("budget"), current, orders[0])
			if n := calls.Load(); n != 1 {
				t.Errorf("lost delivery and all recovery/replay attempts made %d exchanges, want 1", n)
			}
		})
	}
}

func Test_CUE_196_StoppedOrderRecoversFromVerifiedLocalDelivery(t *testing.T) {
	fixture := stopOrderBeforeReady(t, openRouterRelay(t), reservationGeneration)
	fixture.assertRecovers(t)
}

func Test_CUE_196_IncompleteOrMismatchedLocalEvidenceKeepsTheHold(t *testing.T) {
	relay := openRouterRelay(t)
	for _, name := range []string{"missing receipt", "partial receipt", "missing audio", "partial audio", "wrong request", "wrong provider", "wrong digest", "undecodable bytes with matching digest"} {
		t.Run(name, func(t *testing.T) {
			f := stopOrderBeforeReady(t, relay, reservationGeneration)
			if !f.checkDurableDelivery(t) {
				t.FailNow()
			}
			path := f.audioPath(voiceSampleDigest(relay))
			switch name {
			case "missing receipt":
				f.changeReceipt(t, `DELETE FROM spend_delivery_receipts WHERE ref = ?`)
			case "partial receipt":
				f.changeReceipt(t, `UPDATE spend_delivery_receipts SET inputs = '{}' WHERE ref = ?`)
			case "missing audio":
				requireOK(t, os.Remove(path))
			case "partial audio":
				requireOK(t, os.Remove(path))
				requireOK(t, os.WriteFile(path, relay[:len(relay)/2], 0o600))
			case "wrong request":
				f.changeReceipt(t, `UPDATE spend_delivery_receipts SET inputs = json_set(inputs, '$.Request.prompt', 'A different directed line.') WHERE ref = ?`)
			case "wrong provider":
				f.changeReceipt(t, `UPDATE spend_delivery_receipts SET provider = 'fal' WHERE ref = ?`)
			case "wrong digest":
				// Replace the retained path with a different decodable MP3. A
				// decode-only recovery would accept it under the original digest.
				tag := make([]byte, 128)
				copy(tag, "TAG")
				different := append(bytes.Clone(relay), tag...)
				requireOK(t, os.Remove(path))
				requireOK(t, os.WriteFile(path, different, 0o600))
				if probe := f.reopen(t, "probe", path); probe.status != 0 || editorialField[float64](t, probe.body, "peak") <= 0 {
					t.Fatalf("the substitute must decode as nonsilent audio, got %s", probe.body)
				}
			case "undecodable bytes with matching digest":
				badAudio := []byte("retained but undecodable MP3")
				digest := voiceSampleDigest(badAudio)
				f.changeReceipt(t, `UPDATE spend_delivery_receipts SET audio_sha256 = ? WHERE ref = ?`, digest)
				requireOK(t, os.Remove(path))
				requireOK(t, os.WriteFile(f.audioPath(digest), badAudio, 0o600))
			}
			f.assertRejects(t)
		})
	}
}

func Test_CUE_197_ExplicitlyAbsentGenerationIDRecoversWithBillingUnsettled(t *testing.T) {
	fixture := stopOrderBeforeReady(t, openRouterRelay(t), "")
	fixture.assertRecovers(t)
}

func Test_CUE_197_ReceiptCannotLoseOrSubstituteTheObservedGenerationID(t *testing.T) {
	relay := openRouterRelay(t)
	t.Run("removed from receipt", func(t *testing.T) {
		f := stopOrderBeforeReady(t, relay, reservationGeneration)
		if !f.checkDurableDelivery(t) {
			t.FailNow()
		}
		f.changeReceipt(t, `UPDATE spend_delivery_receipts SET generation_id = NULL WHERE ref = ?`)
		f.assertRejects(t)
	})
	t.Run("conflicts with attempt", func(t *testing.T) {
		f := stopOrderBeforeReady(t, relay, reservationGeneration)
		if !f.checkDurableDelivery(t) {
			t.FailNow()
		}
		f.changeReceipt(t, `UPDATE spend_delivery_receipts SET generation_id = 'fixture-other-generation' WHERE ref = ?`)
		f.assertRejects(t)
	})
	t.Run("added despite observed absence", func(t *testing.T) {
		f := stopOrderBeforeReady(t, relay, "")
		if !f.checkDurableDelivery(t) {
			t.FailNow()
		}
		f.changeReceipt(t, `UPDATE spend_delivery_receipts SET generation_id = 'fixture-invented-generation' WHERE ref = ?`)
		f.assertRejects(t)
	})
}

type stoppedOrderFixture struct {
	host         *quoteHost
	db           *sql.DB
	current      projectIdentity
	orders       [2]reservationOrder
	job          submitJobView
	relay        []byte
	generationID string
}

func stopOrderBeforeReady(t *testing.T, relay []byte, generationID string) stoppedOrderFixture {
	t.Helper()
	host, current, orders := matchingReservationOrders(t)
	db, err := sql.Open("sqlite", filepath.Join(host.root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f := stoppedOrderFixture{host: host, db: db, current: current, orders: orders, relay: relay, generationID: generationID}
	interruptOrderAtReady(t, host, db, orders[0], relay, generationID, "")

	f.job = interruptedJob(t, f.reopen(t, "jobs"), current, orders[0])
	assertInterruptedBudget(t, f.reopen(t, "budget"), current, orders[0])
	assertInterruptedUnplayable(t, f.reopen(t, "check", "01"), current)
	return f
}

func interruptOrderAtReady(t *testing.T, host *quoteHost, db *sql.DB, order reservationOrder, relay []byte, generationID, capture string) {
	t.Helper()
	_, err := db.Exec(`CREATE TRIGGER eval_stop_before_ready BEFORE UPDATE OF status ON spend_submissions
		WHEN NEW.status = 'ready' BEGIN SELECT cue_eval_stop_before_ready(); END`)
	requireOK(t, err)

	responsePath := filepath.Join(t.TempDir(), "response.mp3")
	requireOK(t, os.WriteFile(responsePath, relay, 0o600))
	binary, err := os.Executable()
	requireOK(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	args := []string{"--cue-interrupted-submit", host.playback.cache, strconv.FormatInt(host.at.UnixMilli(), 10), responsePath, generationID, "--project", host.root}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, binary, append(args, order.args()...)...)
	cmd.Stderr = &stderr
	if capture != "" {
		cmd.Env = append(cmd.Environ(), "CUE_EVAL_INTERRUPTED_BODY="+capture)
	}
	stdout, err := cmd.Output()
	_, dropErr := db.Exec(`DROP TRIGGER eval_stop_before_ready`)
	requireOK(t, dropErr)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != stoppedOrderExit || string(stdout) != "POST\n" {
		t.Fatalf("expected one POST and an abrupt exit at the ready update, got stdout %q, stderr %q, err %v", stdout, stderr.String(), err)
	}
}

func (f stoppedOrderFixture) checkDurableDelivery(t *testing.T) bool {
	t.Helper()
	digest := voiceSampleDigest(f.relay)
	data, audioErr := os.ReadFile(f.audioPath(digest))
	hasAudio := audioErr == nil && bytes.Equal(data, f.relay)
	if !hasAudio {
		t.Error("the complete provider audio must already be durable at the ready update")
	}
	var receiptDigest string
	var receiptGeneration sql.NullString
	err := f.db.QueryRow(`SELECT audio_sha256, generation_id FROM spend_delivery_receipts WHERE ref = ?`, f.job.Ref).Scan(&receiptDigest, &receiptGeneration)
	if err != nil {
		t.Errorf("the receipt must already be durable at the ready update for %s: %v", f.job.Ref, err)
		return false
	}
	if receiptDigest != digest || receiptGeneration.String != f.generationID || receiptGeneration.Valid != (f.generationID != "") {
		t.Errorf("the durable receipt must pin the exact audio and observed generation ID, got %q and %+v", receiptDigest, receiptGeneration)
		return false
	}
	return hasAudio
}

const stoppedOrderExit = 73

// Only the eval subprocess registers the function used by the temporary trigger.
// Exiting inside the ready update bypasses all deferred cleanup in the submitter.
func runInterruptedSubmitProcess(args []string) {
	at, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	relay, err := os.ReadFile(args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	sqlite.MustRegisterScalarFunction("cue_eval_stop_before_ready", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		os.Exit(stoppedOrderExit)
		return nil, nil
	})
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" ||
			req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey {
			return nil, errors.New("unexpected exchange in interrupted submission")
		}
		if capture := os.Getenv("CUE_EVAL_INTERRUPTED_BODY"); capture != "" {
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(capture, body, 0o600); err != nil {
				return nil, err
			}
		}
		fmt.Fprintln(os.Stdout, "POST")
		return openRouterAudioResponse(relay, args[3]), nil
	})
	host := &quoteHost{playback: playbackFixture{cache: args[0]}}
	status := cue.RunWith(args[4:], strings.NewReader(""), os.Stdout, os.Stderr, spendEvalEnv(host), func() time.Time { return time.UnixMilli(at) }, transport)
	os.Exit(status)
}

func (f stoppedOrderFixture) audioPath(digest string) string {
	return filepath.Join(f.host.root, ".cue", "recording-"+digest+".mp3")
}

func (f stoppedOrderFixture) changeReceipt(t *testing.T, statement string, args ...any) {
	t.Helper()
	result, err := f.db.Exec(statement, append(args, f.job.Ref)...)
	requireOK(t, err)
	changed, err := result.RowsAffected()
	requireOK(t, err)
	if changed != 1 {
		t.Fatalf("expected to damage one receipt for %s, changed %d", f.job.Ref, changed)
	}
}

func (f stoppedOrderFixture) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.host.playback.reopen(t, f.host.root, f.host.at, args...)
}

func (f stoppedOrderFixture) assertRecovers(t *testing.T) {
	t.Helper()
	f.checkDurableDelivery(t)
	assertInterruptedNext(t, f.reopen(t, "next"), f.current, f.job.Ref)
	transport := &saveSpendTransport{}
	recovery := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", "recover", f.job.Ref)
	assertInterviewSuccess(t, recovery, f.current.Project)
	current, order := recovery.projectIdentity, f.orders[0]
	ready := assertReadyOpenRouterJob(t, recovery, current, f.job.Ref, order.quote, order.grant, f.generationID)
	ledger := f.reopen(t, "jobs")
	jobs := readSubmitJobs(t, ledger, current)
	if len(jobs) != 1 {
		t.Fatalf("recovery must retain exactly one job, got %+v", jobs)
	}
	assertSameReservation(t, jobs[0], ready)
	take := assertOpenRouterTake(t, f.host, current, ready, "01", f.relay)
	assertRecordingReport(t, current, "01", f.reopen(t, "check", "01"), currentRecording("performance", take))
	assertInterruptedBudget(t, f.reopen(t, "budget"), current, order)
	assertSameReservation(t, readSubmitJob(t, f.reopen(t, "recover", f.job.Ref), current), ready)
	assertSameReservation(t, readSubmitJob(t, callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", f.orders[1].args()...), current), ready)
	assertSameReservation(t, readSubmitJob(t, f.reopen(t, order.args()...), current), ready)
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))
	assertInterruptedBudget(t, f.reopen(t, "budget"), current, order)
	assertOpenRouterTake(t, f.host, current, ready, "01", f.relay)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("recovery and replay made %d provider calls after the original POST", calls)
	}
}

func (f stoppedOrderFixture) assertRejects(t *testing.T) {
	t.Helper()
	transport := &saveSpendTransport{}
	assertInterruptedRecoveryRefused(t, callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", "recover", f.job.Ref), f.job.Ref)
	ledger := f.reopen(t, "jobs")
	job := interruptedJob(t, ledger, f.current, f.orders[0])
	if !bytes.Equal(job.GenerationID, f.job.GenerationID) {
		t.Errorf("refused recovery changed the attempt generation ID from %s to %s", f.job.GenerationID, job.GenerationID)
	}
	assertInterruptedRecoveryRefused(t, f.reopen(t, "recover", f.job.Ref), f.job.Ref)
	assertSameReservation(t, readSubmitJob(t, callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", f.orders[1].args()...), f.current), job)
	assertInterruptedUnplayable(t, f.reopen(t, "check", "01"), f.current)
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))
	assertInterruptedBudget(t, f.reopen(t, "budget"), f.current, f.orders[0])
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("rejected recovery and replay made %d provider calls after the original POST", calls)
	}
}

func interruptedJob(t *testing.T, result commandResult, current projectIdentity, order reservationOrder) submitJobView {
	t.Helper()
	jobs := readSubmitJobs(t, result, current)
	if len(jobs) != 1 {
		t.Fatalf("expected one durable attempt, got %s", result.body)
	}
	job := jobs[0]
	if !strings.HasPrefix(job.Ref, "job:") || job.Quote != order.quote.Quote || job.Grant != order.grant.ID ||
		job.RequestDigest != order.quote.RequestDigest || job.Status == "" || job.Status == "ready" || job.Take != "" ||
		job.HoldMicros == nil || *job.HoldMicros != order.grant.ReserveMicros {
		t.Fatalf("expected the original nonready attempt and exact hold, got %s", result.body)
	}
	return job
}

func assertInterruptedBudget(t *testing.T, result commandResult, current projectIdentity, order reservationOrder) {
	t.Helper()
	hold := order.grant.ReserveMicros
	assertSpendBudget(t, result, current, spendBudget{limit: spendFunds, available: spendFunds - hold, held: hold, pending: 1})
}

func assertInterruptedNext(t *testing.T, result commandResult, current projectIdentity, job string) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	args := editorialField[[]string](t, result.body, "next_args")
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	if !slices.Equal(args, []string{"recover", job}) {
		t.Errorf("resume must offer recovery for %s, got %s", job, result.body)
	}
}

func assertInterruptedRecoveryRefused(t *testing.T, result commandResult, job string) {
	t.Helper()
	assertPlaybackFailure(t, result, "RECORDING_RECOVERY_REQUIRED")
	assertSceneErrorSubject(t, result, job)
	assertInterviewRejection(t, result)
}

func assertInterruptedUnplayable(t *testing.T, check commandResult, current projectIdentity) {
	t.Helper()
	row := readReuseJobs(t, current, check)["performance"]
	if row.Status != "missing_selection" || row.Take != "" || row.RequestStatus == "matched" || row.RequestTake != "" {
		t.Errorf("incomplete delivery must stay out of selection and reuse, got %s", check.body)
	}
}
