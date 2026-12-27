package evals_test

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_193_CompetingRequestsCanOnlyReserveOneBalance(t *testing.T) {
	relay := openRouterRelay(t)
	f, host := prepareSpendScene(t)
	performance := host.issuePerformance(t, f.current)
	audition := readQuoteInspection(t, f.current, host.call(t, "", "cast", "01", "open", castingDirection))
	host.assertIssued(t, audition)
	if performance.RequestDigest == audition.RequestDigest {
		t.Fatal("the fixture needs two different requests")
	}
	if performance.ReserveMicros == nil || audition.ReserveMicros == nil {
		t.Fatal("both requests must have a suggested reserve")
	}
	limit := max(*performance.ReserveMicros, *audition.ReserveMicros)
	assertSpendBudget(t, host.call(t, "", "budget", "--set", strconv.FormatInt(limit, 10)),
		f.current, spendBudget{limit: limit, available: limit})
	expiry := host.at.Add(30 * time.Minute)
	orders := [2]reservationOrder{
		{performance, grantOpenRouterQuote(t, host, f.current, performance, expiry)},
		{audition, grantOpenRouterQuote(t, host, f.current, audition, expiry)},
	}
	assertNoSpendJobs(t, host.call(t, "", "jobs"), f.current)
	raceSubmissions(t, host, f.current, relay, limit, orders, func(result commandResult, loser reservationOrder, _ submitJobView) {
		assertPlaybackFailure(t, result, "INSUFFICIENT_BUDGET")
		assertSceneErrorSubject(t, result, loser.grant.ID)
		assertSubmitRecovery(t, result, "(?i)budget")
	})
}

func Test_CUE_193_UnreservedUnknownCostBlocksAnOtherwiseFundedOrder(t *testing.T) {
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	unknown := unknownPerformanceQuote(t, host, f.current)
	expiry := host.at.Add(30 * time.Minute)
	const reserve = 71_023
	grant := readSpendGrant(t, host.call(t, "", append(spendGrantArgs(unknown.Quote, reserve, expiry), "--ack-unknown-rate")...),
		f.current, unknown, reserve, expiry)
	audition := readQuoteInspection(t, f.current, host.call(t, "", "cast", "01", "open", castingDirection))
	fresh := reservationOrder{audition, grantOpenRouterQuote(t, host, f.current, audition, expiry)}

	current, delivered := deliverReservationOrder(t, host, f.current, reservationOrder{unknown, grant}, relay)
	assertSpendBudget(t, host.call(t, "", "budget"), current,
		spendBudget{limit: spendFunds, available: spendFunds - reserve, held: reserve, pending: 1})
	// The CLI requires a positive hold for an unknown rate. Inject only the
	// missing reservation on a real unsettled attempt to model an existing debt.
	db, err := sql.Open("sqlite", filepath.Join(host.root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	defer db.Close()
	update, err := db.Exec("UPDATE spend_attempts SET hold_micros = NULL WHERE ref = ? AND charge_micros IS NULL", delivered.Ref)
	requireOK(t, err)
	rows, err := update.RowsAffected()
	requireOK(t, err)
	if rows != 1 {
		t.Fatalf("fixture must remove the hold from one unsettled job, changed %d rows", rows)
	}
	before := host.playback.reopen(t, host.root, host.at, "budget")
	assertSpendBudget(t, before, current,
		spendBudget{limit: spendFunds, available: spendFunds, pending: 1, unreservedUnknowns: 1})
	assertFailedReservation(t, host, current, fresh, func(result commandResult) {
		assertInterviewRejection(t, result)
		assertSubmitRecovery(t, result, "(?i)reconcil|settle|unknown|unreserved")
	})
}

func Test_CUE_194_ConcurrentMatchingRequestsReturnThePendingAttempt(t *testing.T) {
	relay := openRouterRelay(t)
	for _, separateGrant := range []bool{false, true} {
		name := "same quote and grant"
		if separateGrant {
			name = "same request under independently priced grants"
		}
		t.Run(name, func(t *testing.T) {
			host, current, orders := matchingReservationOrders(t)
			if !separateGrant {
				orders[1] = orders[0]
			}
			raceSubmissions(t, host, current, relay, spendFunds, orders, func(result commandResult, _ reservationOrder, pending submitJobView) {
				assertSameReservation(t, readSubmitJob(t, result, current), pending)
			})
		})
	}
}

func Test_CUE_194_ReadyReceiptSurvivesRestartWithoutNewSpending(t *testing.T) {
	relay := openRouterRelay(t)
	host, current, orders := matchingReservationOrders(t)
	current, delivered := deliverReservationOrder(t, host, current, orders[0], relay)
	assertSpendBudget(t, host.call(t, "", "budget", "--set", "0"), current,
		spendBudget{held: orders[0].grant.ReserveMicros, pending: 1})
	jobs := host.call(t, "", "jobs")
	budget := host.call(t, "", "budget")
	for i, name := range []string{"original authorization", "independent authorization"} {
		// The subprocess reopens the ledger with no provider credential.
		t.Run(name, func(t *testing.T) {
			retry := host.playback.reopen(t, host.root, host.at.Add(time.Second), orders[i].args()...)
			assertSameReservation(t, readSubmitJob(t, retry, current), delivered)
		})
	}
	t.Run("credential available, no budget", func(t *testing.T) {
		transport := &saveSpendTransport{}
		retry := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", orders[1].args()...)
		if calls := transport.calls.Load(); calls != 0 {
			t.Errorf("receipt replay contacted the provider %d times", calls)
		}
		assertSameReservation(t, readSubmitJob(t, retry, current), delivered)
	})
	estimate := readSceneQuote(t, current, host.playback.reopen(t, host.root, host.at, "estimate", "01"))
	row := indexQuoteJobs(t, estimate, "performance")["performance"]
	if row.Action != "reuse" || row.RequestTake != delivered.Take || row.RequestDigest != delivered.RequestDigest || row.Quote != "" {
		t.Errorf("estimate must identify the delivered recording without issuing a purchase quote, got %+v", row)
	}
	assertNewQuoteSpend(t, estimate, 0, 0)
	assertEquivalentWorkflowResults(t, jobs, host.call(t, "", "jobs"))
	assertEquivalentWorkflowResults(t, budget, host.call(t, "", "budget"))
	assertSubmitPlayback(t, host, current, delivered.Take, voiceSampleDigest(relay))
}

func Test_CUE_194_DamagedDeliveryRequiresRecoveryDespiteAvailableFunds(t *testing.T) {
	relay := openRouterRelay(t)
	host, current, orders := matchingReservationOrders(t)
	current, delivered := deliverReservationOrder(t, host, current, orders[0], relay)
	restore := damageRetainedRecording(t, host.root, relay)
	t.Cleanup(restore)
	assertPlaybackFailure(t, host.playback.reopen(t, host.root, host.at, "listen", delivered.Take), "STALE_AUDIO_SOURCE")
	for _, order := range orders {
		assertFailedReservation(t, host, current, order, func(result commandResult) {
			assertPlaybackFailure(t, result, "RECORDING_RECOVERY_REQUIRED")
			assertSceneErrorSubject(t, result, delivered.Ref)
			assertSubmitRecovery(t, result, "(?i)recover|restor|repair")
		})
	}
	assertPlaybackFailure(t, host.playback.reopen(t, host.root, host.at, "listen", delivered.Take), "STALE_AUDIO_SOURCE")
}

type reservationOrder struct {
	quote recordingQuoteJob
	grant spendGrant
}

func (o reservationOrder) args() []string {
	return []string{"submit", o.quote.Quote, "--grant", o.grant.ID}
}

func unknownPerformanceQuote(t *testing.T, host *quoteHost, current projectIdentity) recordingQuoteJob {
	t.Helper()
	estimate := readSceneQuote(t, current, host.call(t, "", "estimate", "01", "--unknown-rate"))
	quote := indexQuoteJobs(t, estimate, "performance")["performance"]
	host.assertIssued(t, quote)
	return quote
}

func matchingReservationOrders(t *testing.T) (*quoteHost, projectIdentity, [2]reservationOrder) {
	t.Helper()
	f, host := newSpendScene(t)
	known := host.issuePerformance(t, f.current)
	unknown := unknownPerformanceQuote(t, host, f.current)
	if known.Quote == unknown.Quote || known.RequestDigest != unknown.RequestDigest {
		t.Fatal("the fixture needs two quotes for the same exact request")
	}
	expiry := host.at.Add(30 * time.Minute)
	knownGrant := grantOpenRouterQuote(t, host, f.current, known, expiry)
	reserve := knownGrant.ReserveMicros + 733
	unknownGrant := readSpendGrant(t, host.call(t, "", append(spendGrantArgs(unknown.Quote, reserve, expiry), "--ack-unknown-rate")...),
		f.current, unknown, reserve, expiry)
	if knownGrant.ID == unknownGrant.ID || knownGrant.ReserveMicros+unknownGrant.ReserveMicros > spendFunds {
		t.Fatal("both independent grants must fit even if duplicate submission incorrectly holds both amounts")
	}
	return host, f.current, [2]reservationOrder{{known, knownGrant}, {unknown, unknownGrant}}
}

const reservationGeneration = "fixture-reservation-generation"

func deliverReservationOrder(t *testing.T, host *quoteHost, current projectIdentity, order reservationOrder, relay []byte) (projectIdentity, submitJobView) {
	t.Helper()
	var posts int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		posts++
		if posts != 1 || req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			return nil, errors.New("unexpected provider exchange")
		}
		return openRouterAudioResponse(relay, reservationGeneration), nil
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", order.args()...)
	assertInterviewSuccess(t, result, current.Project)
	if posts != 1 {
		t.Fatalf("expected one intercepted POST, got %d", posts)
	}
	ref := readSubmitJob(t, result, result.projectIdentity).Ref
	shown := host.playback.reopen(t, host.root, host.at, "show", ref)
	return result.projectIdentity, assertReadyOpenRouterJob(t, shown, result.projectIdentity, ref, order.quote, order.grant, reservationGeneration)
}

func assertFailedReservation(t *testing.T, host *quoteHost, current projectIdentity, order reservationOrder, check func(commandResult)) {
	t.Helper()
	beforeBudget, beforeJobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
	transport := &saveSpendTransport{}
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", order.args()...)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("blocked submission contacted the provider %d times", calls)
	}
	afterBudget, afterJobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
	assertLedgerSuccess(t, afterBudget, current)
	assertLedgerSuccess(t, afterJobs, current)
	assertEquivalentWorkflowResults(t, beforeBudget, afterBudget)
	assertEquivalentWorkflowResults(t, beforeJobs, afterJobs)
	check(result)
}

func assertSameReservation(t *testing.T, got, want submitJobView) {
	t.Helper()
	if got.Ref != want.Ref || got.Status != want.Status || got.RequestDigest != want.RequestDigest ||
		got.Take != want.Take || !bytes.Equal(got.GenerationID, want.GenerationID) {
		t.Errorf("submit must return the original attempt or receipt, got %+v, want %+v", got, want)
	}
}

func raceSubmissions(t *testing.T, host *quoteHost, current projectIdentity, relay []byte, limit int64, orders [2]reservationOrder,
	checkCompetingResult func(commandResult, reservationOrder, submitJobView)) {
	t.Helper()
	type commandOutput struct {
		order, status  int
		stdout, stderr []byte
	}
	start, release := make(chan struct{}), make(chan struct{})
	releasePOST := sync.OnceFunc(func() { close(release) })
	defer releasePOST()
	firstPOST, completed := make(chan int, 1), make(chan commandOutput, len(orders))
	var posts atomic.Int64
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for index, order := range orders {
		go func() {
			<-start
			transport := priceTransport(func(req *http.Request) (*http.Response, error) {
				if posts.Add(1) != 1 || req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
					return nil, errors.New("unexpected provider exchange")
				}
				firstPOST <- index
				select {
				case <-release:
					return openRouterAudioResponse(relay, reservationGeneration), nil
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			})
			var out, stderr bytes.Buffer
			status := cue.RunWith(append([]string{"--project", host.root}, order.args()...), strings.NewReader(""), &out, &stderr,
				spendEvalEnv(host), func() time.Time { return host.at }, transport)
			completed <- commandOutput{index, status, out.Bytes(), stderr.Bytes()}
		}()
	}
	close(start)
	var winner int
	select {
	case winner = <-firstPOST:
	case <-deadline.C:
		t.Fatal("no submission reached the POST barrier")
	}
	waitCommand := func() (int, commandResult) {
		t.Helper()
		select {
		case output := <-completed:
			return output.order, decodePlaybackResult(t, output.status, output.stdout, output.stderr)
		case <-deadline.C:
			t.Fatal("a submit invocation did not return while the expected outcome was observable")
			return -1, commandResult{}
		}
	}

	winningOrder := orders[winner]
	hold := winningOrder.grant.ReserveMicros
	wantBudget := spendBudget{limit: limit, available: limit - hold, held: hold, pending: 1}
	read := func(args ...string) commandResult {
		return host.playback.reopen(t, host.root, host.at, args...)
	}
	assertSpendBudget(t, read("budget"), current, wantBudget)
	jobs := readSubmitJobs(t, read("jobs"), current)
	if len(jobs) != 1 || jobs[0].Ref == "" || jobs[0].Status != "reserved" || jobs[0].Take != "" ||
		jobs[0].RequestDigest != winningOrder.quote.RequestDigest || jobs[0].Quote != winningOrder.quote.Quote ||
		jobs[0].Grant != winningOrder.grant.ID || jobs[0].HoldMicros == nil || *jobs[0].HoldMicros != hold {
		t.Fatalf("the first POST must see exactly one durable attempt and its full hold, got %+v", jobs)
	}
	loser, competing := waitCommand()
	if loser == winner {
		t.Fatalf("the POST returned before its simulated response was released: %s", competing.body)
	}
	releasePOST()
	finished, result := waitCommand()
	if finished != winner || posts.Load() != 1 {
		t.Fatalf("expected one POST and its original command to finish, got %d POSTs and %s", posts.Load(), result.body)
	}
	assertInterviewSuccess(t, result, current.Project)
	ready := assertReadyOpenRouterJob(t, result, result.projectIdentity, jobs[0].Ref, winningOrder.quote, winningOrder.grant, reservationGeneration)
	finalJobs := readSubmitJobs(t, read("jobs"), result.projectIdentity)
	if len(finalJobs) != 1 {
		t.Fatalf("expected one retained attempt, got %+v", finalJobs)
	}
	assertSameReservation(t, finalJobs[0], ready)
	assertSpendBudget(t, read("budget"), result.projectIdentity, wantBudget)
	checkCompetingResult(competing, orders[loser], jobs[0])
}
