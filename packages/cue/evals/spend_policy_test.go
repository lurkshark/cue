package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

type spendBudget struct {
	limit, confirmed, held, unreservedUnknowns, available, pending, overrun int64
}

func assertSpendBudget(t *testing.T, result commandResult, current projectIdentity, want spendBudget) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	read := func(name string) int64 {
		t.Helper()
		amount := editorialField[*int64](t, result.body, name)
		if amount == nil {
			t.Fatalf("budget field %q must be an integer, got %s", name, result.body)
		}
		return *amount
	}
	got := spendBudget{
		limit: read("limit_micros"), confirmed: read("confirmed_micros"), held: read("held_micros"),
		unreservedUnknowns: read("unreserved_unknowns"), available: read("available_micros"),
		pending: read("pending"), overrun: read("overrun_micros"),
	}
	if got != want {
		t.Errorf("budget = %+v, want %+v", got, want)
	}
}

func Test_CUE_188_ProjectBudgetPersistsExactIntegerMicros(t *testing.T) {
	root := t.TempDir()
	current := initProject(t, root)
	host := newQuoteHost(t, root)
	assertSpendBudget(t, host.call(t, "", "budget"), current, spendBudget{})

	// Use values beyond the exact integer range of a JSON float64.
	const large = int64(1<<53 + 1)
	for _, limit := range []int64{large, math.MaxInt64, 0} {
		want := spendBudget{limit: limit, available: limit}
		assertSpendBudget(t, host.call(t, "", "budget", "--set", strconv.FormatInt(limit, 10)), current, want)
		assertSpendBudget(t, host.playback.reopen(t, root, host.at, "budget"), current, want)
	}

	const funded = 478_021
	want := spendBudget{limit: funded, available: funded}
	assertSpendBudget(t, host.call(t, "", "budget", "--set", "478021"), current, want)
	other := t.TempDir()
	otherID := initProject(t, other)
	assertSpendBudget(t, host.playback.reopen(t, other, host.at, "budget"), otherID, spendBudget{})
	assertSpendBudget(t, host.playback.reopen(t, other, host.at, "--project", root, "budget"), current, want)
	for _, amount := range []string{"-1", "0.5", "12.0", "9223372036854775808"} {
		t.Run(amount, func(t *testing.T) {
			assertInterviewRejection(t, host.call(t, "", "budget", "--set", amount))
			assertSpendBudget(t, host.playback.reopen(t, root, host.at, "budget"), current, want)
		})
	}
}

func Test_CUE_189_GrantBindsOrderedWAVsAndIndependentPermissions(t *testing.T) {
	f, host := newSpendScene(t)
	before := host.issuePerformance(t, f.current)
	unissued := host.issuePerformance(t, f.current)
	withdrawn := host.issuePerformance(t, f.current)
	reserve := *before.ReserveMicros + 517
	expiry := host.at.Add(20 * time.Minute).Truncate(time.Second)
	jobs := host.call(t, "", "jobs")
	assertNoSpendJobs(t, jobs, f.current)
	first := readSpendGrant(t, host.call(t, "", spendGrantArgs(before.Quote, reserve, expiry)...), f.current, before, reserve, expiry)
	if len(first.References) != 2 || first.References[0].Voice != "pilot" || first.References[1].Voice != "dispatcher" {
		t.Fatalf("grant must bind the two speaking voices in cast order, got %+v", first.References)
	}

	// Listening evidence and a permission on a non-speaking voice leave both
	// permission pins valid, even though they change the project revision.
	f.listening(t, "pilot")
	f.permit(t, "reader")
	unrelated := host.issuePerformance(t, f.current)
	same := readSpendGrant(t, host.call(t, "", spendGrantArgs(unissued.Quote, reserve, expiry)...), f.current, unrelated, reserve, expiry)
	if unrelated.RequestDigest != before.RequestDigest || !slices.Equal(first.References, same.References) {
		t.Fatalf("an unrelated revision changed the grant inputs: before %+v, after %+v", first, same)
	}

	f.current = assertSceneWrite(t, f.current, host.call(t, "", "reference", "--voice", "pilot",
		"--withdraw-generation", "--base", f.current.Revision, "--reason", "Withdraw permission for the pilot's WAV."))
	rejectSpendGrant(t, host.call(t, "", spendGrantArgs(withdrawn.Quote, reserve, expiry)...))

	// Reattach the same local file. Audio identity stays fixed, so only the
	// permission revision can distinguish the two grants.
	f.permit(t, "pilot")
	fresh := host.issuePerformance(t, f.current)
	if fresh.RequestDigest != before.RequestDigest {
		t.Fatalf("same bytes yielded different audio request digests: %q and %q", before.RequestDigest, fresh.RequestDigest)
	}
	rejectSpendGrant(t, host.call(t, "", spendGrantArgs(withdrawn.Quote, reserve, expiry)...))
	replacement := readSpendGrant(t, host.call(t, "", spendGrantArgs(fresh.Quote, reserve, expiry)...), f.current, fresh, reserve, expiry)
	if replacement.ID == first.ID || replacement.References[0].seedReferenceIdentity != first.References[0].seedReferenceIdentity ||
		replacement.References[0].PermissionRevision == first.References[0].PermissionRevision ||
		replacement.References[1] != first.References[1] {
		t.Fatalf("reauthorizing the pilot must change only its permission pin and issue a distinct grant: before %+v, after %+v", first, replacement)
	}
	assertNoSpendJobs(t, host.playback.reopen(t, f.root, host.at, "jobs"), f.current)
	assertSpendBudget(t, host.playback.reopen(t, f.root, host.at, "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_189_GrantKeepsTheQuotedProvider(t *testing.T) {
	f := newWireScene(t, "integrated-fal@1")
	f.permit(t, "pilot", 3*reelRate, 4000)
	f.permit(t, "dispatcher", 3*reelRate, 5000)
	f.save(t)
	fundSpendProject(t, f.host, f.current)
	quote := f.host.issuePerformance(t, f.current)
	if quote.Provider != "fal" {
		t.Fatalf("the fixture must produce a fal quote, got %+v", quote)
	}
	expiry := f.host.at.Add(time.Minute).Truncate(time.Second)
	reserve := *quote.ReserveMicros
	readSpendGrant(t, f.call(t, spendGrantArgs(quote.Quote, reserve, expiry)...), f.current, quote, reserve, expiry)
	assertNoSpendJobs(t, f.call(t, "jobs"), f.current)
	assertSpendBudget(t, f.call(t, "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_189_GrantRejectsInvalidScopeFundsAndExpiry(t *testing.T) {
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	reserve := *quote.ReserveMicros
	expires := host.at.Add(15 * time.Minute).Truncate(time.Second)
	valid := spendGrantArgs(quote.Quote, reserve, expires)
	jobs := host.call(t, "", "jobs")
	assertNoSpendJobs(t, jobs, f.current)

	for _, trial := range []struct {
		name string
		args []string
	}{
		{"below even the estimate", spendGrantArgs(quote.Quote, *quote.EstimateMicros-1, expires)},
		{"expires now", spendGrantArgs(quote.Quote, reserve, host.at)},
		{"already expired", spendGrantArgs(quote.Quote, reserve, host.at.Add(-time.Minute))},
	} {
		t.Run(trial.name, func(t *testing.T) {
			rejectSpendGrant(t, host.call(t, "", trial.args...))
		})
	}
	t.Run("no rationale", func(t *testing.T) {
		blank := append([]string(nil), valid...)
		blank[len(blank)-1] = "   "
		assertInterviewRejection(t, host.call(t, "", blank...))
		assertInterviewRejection(t, host.call(t, "", valid[:len(valid)-2]...))
	})
	t.Run("foreign quote despite identical inputs", func(t *testing.T) {
		other, otherHost := newSpendScene(t)
		otherQuote := otherHost.issuePerformance(t, other.current)
		if otherQuote.RequestDigest != quote.RequestDigest {
			t.Fatal("the two projects must have the same request digest")
		}
		foreign := otherHost.call(t, "", valid...)
		assertPlaybackFailure(t, foreign, "QUOTE_NOT_FOUND")
		assertSceneErrorSubject(t, foreign, quote.Quote)
		readSpendGrant(t, otherHost.call(t, "", spendGrantArgs(otherQuote.Quote, reserve, expires)...),
			other.current, otherQuote, reserve, expires)
		assertSpendBudget(t, otherHost.call(t, "", "budget"), other.current, fundedSpendBudget())
	})

	readSpendGrant(t, host.call(t, "", valid...), f.current, quote, reserve, expires)
	stale := host.issuePerformance(t, f.current)
	expired := *host
	expired.at = time.UnixMilli(stale.ExpiresAt)
	rejectSpendGrant(t, expired.call(t, "", spendGrantArgs(stale.Quote, reserve, expired.at.Add(time.Minute))...))

	f.doc.Cues[6].Text = "The gate finally opened."
	f.writeScene(t)
	rejectSpendGrant(t, host.call(t, "", spendGrantArgs(stale.Quote, reserve, expires)...))
	current := host.issuePerformance(t, f.current)
	if current.RequestDigest == quote.RequestDigest {
		t.Fatal("the revised scene must change the exact request")
	}
	readSpendGrant(t, host.call(t, "", spendGrantArgs(current.Quote, *current.ReserveMicros, expires)...),
		f.current, current, *current.ReserveMicros, expires)
	assertNoSpendJobs(t, host.call(t, "", "jobs"), f.current)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_189_UnknownRatesRequireExplicitAcknowledgment(t *testing.T) {
	f, host := prepareSpendScene(t)
	known := host.issuePerformance(t, f.current)
	estimate := readSceneQuote(t, f.current, host.call(t, "", "estimate", "scene:01", "--unknown-rate"))
	unknown := indexQuoteJobs(t, estimate, "performance")["performance"]
	if unknown.Quote == "" || unknown.Quote == known.Quote || unknown.RequestDigest != known.RequestDigest ||
		unknown.Provider != known.Provider || unknown.EstimateMicros != nil || unknown.ReserveMicros != nil {
		t.Fatalf("the unknown-rate quote should pin the same inputs without treating the rate as zero: %+v", unknown)
	}
	fundSpendProject(t, host, f.current)

	const reserve = 71_023
	expiry := host.at.Add(20 * time.Minute).Truncate(time.Second)
	args := spendGrantArgs(unknown.Quote, reserve, expiry)
	rejectSpendGrant(t, host.call(t, "", args...))
	withoutReserve := spendGrantArgs(unknown.Quote, 0, expiry)
	rejectSpendGrant(t, host.call(t, "", append(withoutReserve, "--ack-unknown-rate")...))
	readSpendGrant(t, host.call(t, "", append(args, "--ack-unknown-rate")...), f.current, unknown, reserve, expiry)
	assertNoSpendJobs(t, host.call(t, "", "jobs"), f.current)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_189_HostedCodeHasNoSpendAuthority(t *testing.T) {
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	const inspect = `
request = production.compile(project.scene("01"))[0]
quoted = production.quote(request)
report([name for value in [project, production, request, quoted] for name in ["grant", "submit"] if hasattr(value, name)])
`
	result := host.call(t, inspect, "run", "--apply", "--key", "inspect-spend-capabilities",
		"--reason", "Inspect the funded project's hosted capabilities.", "-")
	assertLedgerSuccess(t, result, f.current)
	reports := editorialField[[]json.RawMessage](t, result.body, "reports")
	if len(reports) != 1 {
		t.Fatalf("expected one capability report, got %s", result.body)
	}
	var capabilities []string
	requireOK(t, json.Unmarshal(reports[0], &capabilities))
	if len(capabilities) != 0 {
		t.Errorf("hosted objects expose spend capabilities: %v", capabilities)
	}
	for _, action := range []string{"grant", "submit"} {
		script := fmt.Sprintf("production.%s(%q)\n", action, quote.Quote)
		failed := host.call(t, script, "run", "--apply", "--key", "try-spend-"+action,
			"--reason", "Try to use trusted spend authority from hosted code.", "-")
		assertInterviewRejection(t, failed)
		if failed.Error.Code == "USAGE" {
			t.Errorf("expected hosted capability rejection, got %s", failed.body)
		}
	}
	assertNoSpendJobs(t, host.call(t, "", "jobs"), f.current)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_189_SavedProjectStartsWithNoSpendAuthority(t *testing.T) {
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	reserve := *quote.ReserveMicros
	expiry := host.at.Add(20 * time.Minute).Truncate(time.Second)
	args := spendGrantArgs(quote.Quote, reserve, expiry)
	grant := readSpendGrant(t, host.call(t, "", args...), f.current, quote, reserve, expiry)

	const name = "spend-isolation"
	save := host.call(t, saveNoChanges, "run", "--save", name, "-")
	if save.status != 0 {
		t.Fatalf("could not save a copy of the funded project: %s", save.body)
	}
	saved := host.call(t, "", "show", "revision:"+name)
	assertLedgerSuccess(t, saved, f.current)
	child := newQuoteHost(t, editorialField[string](t, saved.body, "path"))
	reopened := child.playback.reopen(t, child.root, child.at, "budget")
	if reopened.Project == f.current.Project || reopened.Project == "" || reopened.projectIdentity != save.projectIdentity {
		t.Fatalf("saved project must reopen at its own identity, got %s after %s", reopened.body, save.body)
	}
	assertSpendBudget(t, reopened, reopened.projectIdentity, spendBudget{})
	assertNoSpendJobs(t, child.call(t, "", "jobs"), reopened.projectIdentity)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())

	// Funding the child independently isolates project scope from low funds.
	assertSpendBudget(t, child.call(t, "", "budget", "--set", strconv.FormatInt(spendFunds, 10)),
		reopened.projectIdentity, fundedSpendBudget())
	rejectSpendGrant(t, child.call(t, "", args...))
	childQuote := child.issuePerformance(t, reopened.projectIdentity)
	if childQuote.RequestDigest != quote.RequestDigest {
		t.Fatal("the saved copy must retain the original audio request")
	}
	t.Run("parent grant cannot authorize the child quote", func(t *testing.T) {
		requireSaveSpendCommand(t, "submit", childQuote.Quote, "--grant", grant.ID)
		child.openRouterKey = quoteEvalOpenRouterKey
		result := child.call(t, "", "submit", childQuote.Quote, "--grant", grant.ID)
		assertPlaybackFailure(t, result, "GRANT_NOT_FOUND")
		assertSceneErrorSubject(t, result, grant.ID)
		assertNoSpendJobs(t, child.call(t, "", "jobs"), reopened.projectIdentity)
		assertSpendBudget(t, child.call(t, "", "budget"), reopened.projectIdentity, fundedSpendBudget())
	})
}

func Test_CUE_189_SubmissionRejectsAnExpiredGrantWhileQuoteIsLive(t *testing.T) {
	requireSaveSpendCommand(t, "submit", "q_19cs", "--grant", "g_6k")
	f, host := newSpendScene(t)
	host.openRouterKey = quoteEvalOpenRouterKey
	quote := host.issuePerformance(t, f.current)
	expiry := host.at.Add(10 * time.Minute).Truncate(time.Second)
	reserve := *quote.ReserveMicros
	grant := readSpendGrant(t, host.call(t, "", spendGrantArgs(quote.Quote, reserve, expiry)...), f.current, quote, reserve, expiry)
	host.at = expiry
	if live := readQuoteInspection(t, f.current, host.call(t, "", "show", quote.Quote)); live.Applicability != "applicable" {
		t.Fatalf("the quote must still be live at the grant deadline, got %+v", live)
	}
	result := host.call(t, "", "submit", quote.Quote, "--grant", grant.ID)
	assertPlaybackFailure(t, result, "GRANT_EXPIRED")
	assertSceneErrorSubject(t, result, grant.ID)
	assertNoSpendJobs(t, host.call(t, "", "jobs"), f.current)
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, fundedSpendBudget())
}

func Test_CUE_188_ZeroLimitPreservesChargesAndUnsettledHolds(t *testing.T) {
	requireSaveSpendCommand(t, "submit", "q_19cs", "--grant", "g_6k")
	requireSaveSpendCommand(t, "charge", "job:example", "1", "--reason", "Fixture settlement.")
	audio, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	f := newCastingProject(t, castingLine)
	host := newQuoteHost(t, f.root)
	fundSpendProject(t, host, f.current)

	// Grant three distinct jobs while funded. An interrupted order and a
	// settled order leave different ledger facts. A third grant stays live.
	expiry := host.at.Add(20 * time.Minute).Truncate(time.Second)
	makeOrder := func(direction string) (recordingQuoteJob, spendGrant) {
		t.Helper()
		result := host.call(t, "", "cast", "01", castingCue, direction)
		quote := readQuoteInspection(t, f.current, result)
		host.assertIssued(t, quote)
		reserve := *quote.ReserveMicros
		grant := readSpendGrant(t, host.call(t, "", spendGrantArgs(quote.Quote, reserve, expiry)...), f.current, quote, reserve, expiry)
		return quote, grant
	}
	delivered, deliveryGrant := makeOrder("Dry and measured.")
	uncertain, uncertainGrant := makeOrder("Soft and urgent.")
	fresh, freshGrant := makeOrder("Bright and deliberate.")
	var posts int
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Host != "openrouter.ai" || req.URL.Path != "/api/v1/audio/speech" {
			t.Errorf("unexpected request to %s %s", req.Method, req.URL)
			return nil, errors.New("offline spend eval rejected unexpected traffic")
		}
		posts++
		if posts > 1 {
			return nil, errors.New("synthetic lost response after POST")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"audio/mpeg"}},
			Body:       io.NopCloser(bytes.NewReader(audio)),
		}, nil
	})
	var out, errOut bytes.Buffer
	status := cue.RunWith([]string{"--project", f.root, "submit", delivered.Quote, "--grant", deliveryGrant.ID},
		strings.NewReader(""), &out, &errOut, spendEvalEnv(host), func() time.Time { return host.at }, transport)
	result := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
	assertInterviewSuccess(t, result, f.current.Project)
	current := result.projectIdentity
	jobs := host.call(t, "", "jobs")
	assertLedgerSuccess(t, jobs, current)
	rows := editorialField[[]struct{ Ref string }](t, jobs.body, "jobs")
	if len(rows) != 1 || rows[0].Ref == "" {
		t.Fatalf("expected the delivered job to be listed with its reference: %s", jobs.body)
	}
	charge := deliveryGrant.ReserveMicros + 503
	settled := host.call(t, "", "charge", rows[0].Ref, strconv.FormatInt(charge, 10), "--reason", "Verified offline invoice.")
	assertLedgerSuccess(t, settled, current)

	out.Reset()
	errOut.Reset()
	cue.RunWith([]string{"--project", f.root, "submit", uncertain.Quote, "--grant", uncertainGrant.ID},
		strings.NewReader(""), &out, &errOut, spendEvalEnv(host), func() time.Time { return host.at }, transport)
	if posts != 2 {
		t.Fatalf("fixture must simulate two provider attempts, got %d", posts)
	}
	held := uncertainGrant.ReserveMicros
	want := spendBudget{limit: spendFunds, confirmed: charge, held: held,
		available: spendFunds - charge - held, pending: 1, overrun: 503}
	assertSpendBudget(t, host.playback.reopen(t, f.root, host.at, "budget"), current, want)
	beforeJobs := host.call(t, "", "jobs")
	want.limit, want.available = 0, 0
	assertSpendBudget(t, host.call(t, "", "budget", "--set", "0"), current, want)
	assertSpendBudget(t, host.playback.reopen(t, f.root, host.at, "budget"), current, want)
	host.openRouterKey = quoteEvalOpenRouterKey
	rejectSpendGrant(t, host.call(t, "", "submit", fresh.Quote, "--grant", freshGrant.ID))
	assertEquivalentWorkflowResults(t, beforeJobs, host.playback.reopen(t, f.root, host.at, "jobs"))
	assertSpendBudget(t, host.call(t, "", "budget"), current, want)
}

const (
	spendFunds  = 250_000
	spendReason = "Authorize this exact offline recording."
)

func fundedSpendBudget() spendBudget {
	return spendBudget{limit: spendFunds, available: spendFunds}
}

func newSpendScene(t *testing.T) (*seedSceneFixture, *quoteHost) {
	t.Helper()
	f, host := prepareSpendScene(t)
	fundSpendProject(t, host, f.current)
	return f, host
}

func prepareSpendScene(t *testing.T) (*seedSceneFixture, *quoteHost) {
	t.Helper()
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)
	return f, newQuoteHost(t, f.root)
}

func fundSpendProject(t *testing.T, host *quoteHost, current projectIdentity) {
	t.Helper()
	assertSpendBudget(t, host.call(t, "", "budget", "--set", strconv.FormatInt(spendFunds, 10)), current, fundedSpendBudget())
}

func assertNoSpendJobs(t *testing.T, result commandResult, current projectIdentity) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	if jobs := editorialField[[]json.RawMessage](t, result.body, "jobs"); len(jobs) != 0 {
		t.Errorf("grant activity must not create jobs, got %s", result.body)
	}
}

func rejectSpendGrant(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("expected a spend policy rejection for valid arguments, got %s", result.body)
	}
}

func spendGrantArgs(quote string, reserve int64, expiry time.Time) []string {
	return []string{"grant", quote, "--reserve", strconv.FormatInt(reserve, 10),
		"--expires", expiry.UTC().Format(time.RFC3339Nano), "--reason", spendReason}
}

type spendReference struct {
	seedReferenceIdentity
	PermissionRevision string `json:"permission_revision"`
}

type spendGrant struct {
	ID            string
	RequestDigest string           `json:"request_digest"`
	Provider      string           `json:"provider"`
	References    []spendReference `json:"references"`
	ReserveMicros int64            `json:"reserve_micros"`
	Reason        string           `json:"reason"`
	ExpiresAt     int64            `json:"expires_at"`
}

func readSpendGrant(t *testing.T, result commandResult, current projectIdentity, quote recordingQuoteJob, reserve int64, expiry time.Time) spendGrant {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var grant spendGrant
	requireOK(t, json.Unmarshal(result.body, &grant))
	if grant.ID == "" || grant.RequestDigest != quote.RequestDigest || grant.Provider != quote.Provider ||
		grant.ReserveMicros != reserve || grant.Reason != spendReason || grant.ExpiresAt != expiry.UnixMilli() ||
		len(grant.References) != len(quote.References) {
		t.Fatalf("grant must pin the quoted request, provider, reserve, reason and expiry, got %s", result.body)
	}
	for i, reference := range grant.References {
		if reference.seedReferenceIdentity != quote.References[i].seedReferenceIdentity || reference.PermissionRevision == "" {
			t.Errorf("grant reference %d must match the quoted reference and pin its permission, got %+v", i, reference)
		}
	}
	return grant
}

func spendEvalEnv(host *quoteHost) func(string) string {
	return func(key string) string {
		if key == "OPENROUTER_API_KEY" {
			return quoteEvalOpenRouterKey
		}
		return playbackEnv(host.playback.cache)(key)
	}
}
