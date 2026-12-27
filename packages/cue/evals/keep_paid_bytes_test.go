package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func Test_CUE_213_RecoverKeepsThePaidResponseAcrossProcesses(t *testing.T) {
	for _, generationID := range []string{reservationGeneration, ""} {
		name := "with generation ID"
		if generationID == "" {
			name = "without generation ID"
		}
		t.Run(name, func(t *testing.T) {
			f := refuseDeliveryReceipt(t, generationID)
			f.assertPending(t)
			current, ready := f.assertRecovers(t)

			// Once recorded, the catalog receipt is required evidence. Losing or
			// altering it must not cause recovery to adopt the response again.
			if generationID == "" {
				f.editCatalog(t, `DELETE FROM spend_delivery_receipts WHERE ref = ?`, ready.Ref)
			} else {
				f.editCatalog(t, `UPDATE spend_delivery_receipts SET generation_id = NULL WHERE ref = ?`, ready.Ref)
			}
			assertInterruptedRecoveryRefused(t, f.reopen(t, "recover", ready.Ref), ready.Ref)
			assertInterruptedBudget(t, f.reopen(t, "budget"), current, f.order)
		})
	}
}

func Test_CUE_214_KeptDeliveryMustAgreeWithTheOriginalResponseAndJob(t *testing.T) {
	for _, name := range []string{"substituted audio", "different job", "different generation ID", "invented generation ID"} {
		t.Run(name, func(t *testing.T) {
			generationID := reservationGeneration
			if name == "invented generation ID" {
				generationID = ""
			}
			f := refuseDeliveryReceipt(t, generationID)
			f.assertPending(t)
			var restore func()
			switch name {
			case "substituted audio":
				paths := keptAudioCopies(t, f.host.root, f.relay)
				// A different byte sequence that still decodes as the same MP3.
				tag := make([]byte, 128)
				copy(tag, "TAG")
				different := append(bytes.Clone(f.relay), tag...)
				for _, path := range paths {
					requireOK(t, os.WriteFile(path, different, 0o600))
				}
				if probe := f.reopen(t, "probe", paths[0]); probe.status != 0 || editorialField[float64](t, probe.body, "peak") <= 0 {
					t.Fatalf("the substitute must decode as nonsilent audio, got %s", probe.body)
				}
				restore = func() {
					for _, path := range paths {
						requireOK(t, os.WriteFile(path, f.relay, 0o600))
					}
				}
			case "different job":
				const update = `UPDATE spend_submissions SET job = ? WHERE ref = ?`
				f.editCatalog(t, update, "different-performance", f.job.Ref)
				restore = func() { f.editCatalog(t, update, f.order.quote.Job, f.job.Ref) }
			case "different generation ID", "invented generation ID":
				var before sql.NullString
				err := f.db.QueryRow(`SELECT generation_id FROM spend_submissions WHERE ref = ?`, f.job.Ref).Scan(&before)
				requireOK(t, err)
				const update = `UPDATE spend_submissions SET generation_id = ? WHERE ref = ?`
				f.editCatalog(t, update, "fixture-other-generation", f.job.Ref)
				restore = func() { f.editCatalog(t, update, before, f.job.Ref) }
			}

			budget := f.reopen(t, "budget")
			assertInterruptedRecoveryRefused(t, f.reopen(t, "recover", f.job.Ref), f.job.Ref)
			assertEquivalentWorkflowResults(t, budget, f.reopen(t, "budget"))
			assertInterruptedUnplayable(t, f.reopen(t, "check", "01"), f.current)
			restore()
			// The same attempt must recover once its original evidence agrees.
			f.assertPending(t)
			f.assertRecovers(t)
		})
	}
}

func Test_CUE_215_CatalogWriterRefusesContentionAndCanBeRetried(t *testing.T) {
	f, host := newSpendScene(t)
	db := openDeliveryCatalog(t, host.root)
	before := snapshotTree(t, host.root)
	release := holdCatalogWriteLock(t, db)
	const newLimit = spendFunds + 123
	args := []string{"budget", "--set", strconv.FormatInt(newLimit, 10)}
	// The write transaction lives here while a different process runs Cue.
	refused := host.playback.reopen(t, host.root, host.at, args...)
	assertPlaybackFailure(t, refused, "CATALOG_BUSY", `(?i)\bretry\b`)
	release()
	assertTree(t, host.root, before)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())
	assertSpendBudget(t, host.playback.reopen(t, host.root, host.at, args...), f.current,
		spendBudget{limit: newLimit, available: newLimit})
}

func Test_CUE_215_DamagedAndInaccessibleCatalogsKeepTheirFailureCode(t *testing.T) {
	for _, name := range []string{"damaged file", "inaccessible path"} {
		t.Run(name, func(t *testing.T) {
			_, host := newSpendScene(t)
			path := filepath.Join(host.root, ".cue", "catalog.sqlite")
			if name == "damaged file" {
				requireOK(t, os.WriteFile(path, []byte("not a SQLite catalog"), 0o600))
			} else {
				requireOK(t, os.Remove(path))
				requireOK(t, os.Mkdir(path, 0o700))
			}
			before := snapshotTree(t, host.root)
			result := host.playback.reopen(t, host.root, host.at, "budget", "--set", "123")
			assertPlaybackFailure(t, result, "SOURCE_CATALOG_FAILED")
			assertTree(t, host.root, before)
		})
	}
}

func Test_CUE_215_ContentionAfterResponsePointsToRecovery(t *testing.T) {
	f := newKeptDelivery(t, reservationGeneration)
	var release func()
	result := f.submit(t, func() { release = holdCatalogWriteLock(t, f.db) })
	if release == nil {
		t.Fatal("the intercepted POST must acquire the catalog lock before returning audio")
	}
	release()
	f.assertDeliveryFailure(t, result)
	f.assertPending(t)
	f.assertRecovers(t)
}

type keptDeliveryFixture struct {
	host         *quoteHost
	current      projectIdentity
	order        reservationOrder
	db           *sql.DB
	relay        []byte
	generationID string
	job          submitJobView
}

func newKeptDelivery(t *testing.T, generationID string) keptDeliveryFixture {
	t.Helper()
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	grant := grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))
	return keptDeliveryFixture{
		host: host, current: f.current, order: reservationOrder{quote, grant}, db: openDeliveryCatalog(t, host.root),
		relay: relay, generationID: generationID,
	}
}

func refuseDeliveryReceipt(t *testing.T, generationID string) keptDeliveryFixture {
	t.Helper()
	f := newKeptDelivery(t, generationID)
	f.submitWithRefusedReceipt(t)
	return f
}

func (f *keptDeliveryFixture) submitWithRefusedReceipt(t *testing.T) {
	t.Helper()
	result := f.submit(t, func() {
		// Reservation has initialized the receipt table by the time Cue sends.
		_, err := f.db.Exec(`CREATE TRIGGER eval_refuse_delivery_receipt BEFORE INSERT ON spend_delivery_receipts
			BEGIN SELECT RAISE(ABORT, 'eval catalog refuses the delivery receipt'); END`)
		requireOK(t, err)
	})
	_, err := f.db.Exec(`DROP TRIGGER eval_refuse_delivery_receipt`)
	requireOK(t, err)
	f.assertDeliveryFailure(t, result)
}

func (f *keptDeliveryFixture) submit(t *testing.T, beforeResponse func()) commandResult {
	t.Helper()
	var posts int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		posts++
		if posts != 1 || req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			t.Errorf("unexpected provider exchange %d: %s %s", posts, req.Method, req.URL)
			return nil, errors.New("unexpected provider exchange")
		}
		f.job = interruptedJob(t, f.reopen(t, "jobs"), f.current, f.order)
		beforeResponse()
		return openRouterAudioResponse(f.relay, f.generationID), nil
	})
	result := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", f.order.args()...)
	if posts != 1 {
		t.Fatalf("expected one intercepted POST, got %d and %s", posts, result.body)
	}
	return result
}

func (f keptDeliveryFixture) assertDeliveryFailure(t *testing.T, result commandResult) {
	t.Helper()
	assertPlaybackFailure(t, result, "OPENROUTER_RECORDING_STORE_FAILED")
	assertSceneErrorSubject(t, result, f.job.Ref)
	args := editorialField[[]string](t, result.body, "next_args")
	if n := len(args); n < 2 || args[n-2] != "recover" || args[n-1] != f.job.Ref {
		t.Errorf("submit must point to recovery of the same job, got %s", result.body)
	}
}

func (f keptDeliveryFixture) assertPending(t *testing.T) {
	t.Helper()
	ledger := f.reopen(t, "jobs")
	job := interruptedJob(t, ledger, f.current, f.order)
	if job.Ref != f.job.Ref {
		t.Fatalf("failed delivery changed the reserved job identity, got %s", ledger.body)
	}
	assertInterruptedBudget(t, f.reopen(t, "budget"), f.current, f.order)
	assertInterruptedUnplayable(t, f.reopen(t, "check", "01"), f.current)
	takes := f.reopen(t, "takes", "01")
	assertLedgerSuccess(t, takes, f.current)
	var catalog performanceCatalog
	requireOK(t, json.Unmarshal(takes.body, &catalog))
	if catalog.Current != "" || len(catalog.Earlier)+len(catalog.Matching)+len(catalog.Sound)+len(catalog.Auditions) != 0 {
		t.Errorf("the kept delivery appeared in the take catalog before recovery: %s", takes.body)
	}
	transport := &saveSpendTransport{}
	replay := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", f.order.args()...)
	assertSameReservation(t, readSubmitJob(t, replay, f.current), job)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("pending receipt replay made %d provider calls", calls)
	}
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))

	// The delivery cannot be played by its job or its eventual take reference.
	take := "take:" + strings.TrimPrefix(job.Ref, "job:")
	for _, ref := range []string{job.Ref, take} {
		path := filepath.Join(t.TempDir(), "before-recovery.wav")
		assertInterviewRejection(t, f.reopen(t, "listen", ref, "--out", path))
		assertPlaybackFileAbsent(t, path)
	}
}

func (f keptDeliveryFixture) assertRecovers(t *testing.T) (projectIdentity, submitJobView) {
	t.Helper()
	recovery := f.host.playback.reopenProcess(t, f.host.root, f.host.at, "--cue-provider-guard-process", "recover", f.job.Ref)
	assertInterviewSuccess(t, recovery, f.current.Project)
	current := recovery.projectIdentity
	ready := assertReadyOpenRouterJob(t, recovery, current, f.job.Ref, f.order.quote, f.order.grant, f.generationID)
	take := assertOpenRouterTake(t, f.host, current, ready, "01", f.relay)
	check := f.reopen(t, "check", "01")
	assertRecordingReport(t, current, "01", check, currentRecording("performance", take))
	assertReuseJob(t, readReuseJobs(t, current, check)["performance"], "matched", take.Ref)
	assertSameReservation(t, readSubmitJob(t, f.reopen(t, "recover", f.job.Ref), current), ready)
	jobs := readSubmitJobs(t, f.reopen(t, "jobs"), current)
	if len(jobs) != 1 {
		t.Fatalf("recovery must keep exactly one job, got %+v", jobs)
	}
	assertSameReservation(t, jobs[0], ready)
	assertInterruptedBudget(t, f.reopen(t, "budget"), current, f.order)
	return current, ready
}

func (f keptDeliveryFixture) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.host.playback.reopen(t, f.host.root, f.host.at, args...)
}

func (f keptDeliveryFixture) editCatalog(t *testing.T, query string, args ...any) {
	t.Helper()
	result, err := f.db.Exec(query, args...)
	requireOK(t, err)
	changed, err := result.RowsAffected()
	requireOK(t, err)
	if changed != 1 {
		t.Fatalf("fault injection must change one row, changed %d", changed)
	}
}

// Locate the audio for fault injection without assuming a private filename.
func keptAudioCopies(t *testing.T, root string, audio []byte) []string {
	t.Helper()
	var paths []string
	for path, entry := range snapshotTree(t, filepath.Join(root, ".cue")) {
		if entry.mode.IsRegular() && entry.data == string(audio) {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		t.Fatal("receipt rejection discarded the complete MP3 before recovery could verify it")
	}
	return paths
}

func openDeliveryCatalog(t *testing.T, root string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func holdCatalogWriteLock(t *testing.T, db *sql.DB) func() {
	t.Helper()
	conn, err := db.Conn(t.Context())
	requireOK(t, err)
	locked := false
	release := func() {
		if locked {
			locked = false
			_, err := conn.ExecContext(context.Background(), `ROLLBACK`)
			requireOK(t, err)
		}
	}
	t.Cleanup(func() {
		release()
		_ = conn.Close()
	})
	_, err = conn.ExecContext(t.Context(), `BEGIN IMMEDIATE`)
	requireOK(t, err)
	locked = true
	return release
}
