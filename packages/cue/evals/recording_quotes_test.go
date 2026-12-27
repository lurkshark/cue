package evals_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_177_SeedQuoteFreezesOrderedPermittedInputsAndReopens(t *testing.T) {
	f := newSeedScene(t)
	dispatcher := f.permit(t, "dispatcher")
	pilot := f.permit(t, "pilot")
	f.listening(t, "pilot")
	f.writeScene(t)
	pilot.Slot, dispatcher.Slot = "@Audio1", "@Audio2"

	host := newQuoteHost(t, f.root)
	estimate := readSceneQuote(t, f.current, host.call(t, "", "estimate", "scene:01"))
	if len(estimate.Jobs) != 1 {
		t.Fatalf("integrated estimate should contain only the performance job, got %+v", estimate.Jobs)
	}
	job := estimate.Jobs[0]
	// Thirteen spoken words, three turns, 375 ms of effect and 625 ms of pause.
	assertQuotePrice(t, job, "performance", strategySeedModel, "openrouter",
		"duration", 10_500, 26_250, 39_375)
	if got := job.RequestDigest; got != f.job(t, "plan", "01").RequestDigest || got == "" {
		t.Errorf("quote request digest = %q, want the compiled performance digest", got)
	}
	if want := []seedReference{pilot, dispatcher}; !slices.Equal(job.References, want) {
		t.Errorf("quote references = %+v, want ordered attachment summaries %+v", job.References, want)
	}
	assertNewQuoteSpend(t, estimate, 26_250, 39_375)
	host.assertIssued(t, job)

	// Reopen through the public facade in a fresh process with a competing
	// project in its caller directory.
	other := t.TempDir()
	initProject(t, other)
	reopened := host.playback.reopen(t, other, host.at.Add(time.Millisecond),
		"--project", f.root, "show", job.Quote)
	shown := readQuoteInspection(t, f.current, reopened)
	assertFrozenQuote(t, job, shown)
	if shown.Applicability != "applicable" {
		t.Errorf("unchanged quote should be applicable, got %s", reopened.body)
	}
	assertInterviewRejection(t, host.playback.reopen(t, other, host.at.Add(time.Millisecond), "show", job.Quote))

	// A local WAV without a receipt cannot zero the quote. Its exact verified
	// receipt makes the recording reusable while preserving the gross price.
	take, _ := importReuseTake(t, &f.current, "01", "performance", "lockside-reading", 4100)
	local := readSceneQuote(t, f.current, host.call(t, "", "estimate", "01"))
	assertNewQuoteSpend(t, local, 26_250, 39_375)
	request := exportReuseRequests(t, f.current, "01")["performance"]
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	reused := readSceneQuote(t, f.current, host.call(t, "", "estimate", "01"))
	if len(reused.Jobs) != 1 {
		t.Fatalf("reuse should preserve the performance row, got %+v", reused.Jobs)
	}
	row := reused.Jobs[0]
	assertQuotePrice(t, row, "performance", strategySeedModel, "openrouter",
		"duration", 10_500, 26_250, 39_375)
	if row.Action != "reuse" || row.RequestTake != take.Ref || row.Quote != "" {
		t.Errorf("expected verified reuse of %s without a purchase quote, got %+v", take.Ref, row)
	}
	assertNewQuoteSpend(t, reused, 0, 0)
}

func Test_CUE_177_LayeredQuoteGroupsExactDuplicatesAndPricesDistinctJobs(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.useStrategy(t, "mixed-quotes@1", mixedLayerRoutes())
	bell := f.doc.Cues[2]
	duplicate := bell
	duplicate.ID = "second-ring"
	duplicate.StartMS = nil
	nearMatch := duplicate
	nearMatch.ID = "short-ring"
	nearMatch.DurationMS--
	f.doc.Cues = append(f.doc.Cues, duplicate, nearMatch)
	f.writeScene(t)
	compiled := f.export(t)

	// The matching hatch sound was recorded in another scene with a different
	// cue ID. Importing its receipt must not select it in the scene being quoted.
	donor := dialogueScene(f.doc.Source, spokenCue("return", "pilot", "Can you hear the hatch?"))
	hatch := f.doc.Cues[5]
	hatch.ID = "donor-hatch"
	donor.Cues = append(donor.Cues, hatch)
	f.current = writeBookScene(t, f.current, "donor", donor)
	request := exportReuseRequests(t, f.current, "donor")[hatch.ID]
	take, _ := importReuseTake(t, &f.current, "donor", hatch.ID, "hatch-reading", 6100)
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))

	host := newQuoteHost(t, f.root)
	estimate := readSceneQuote(t, f.current, host.call(t, "", "estimate", "01"))
	jobs := indexQuoteJobs(t, estimate, "performance", "tide", "ring", "door", "second-ring", "short-ring")
	var directedBytes int64
	for _, turn := range compiled["performance"].Turns {
		directedBytes += int64(len(turn.Text))
	}
	dramaMicros := directedBytes * 10
	assertQuotePrice(t, jobs["performance"], "performance", strategyDramaModel, "openrouter",
		"utf8_bytes", directedBytes, dramaMicros, dramaMicros)
	assertQuotePrice(t, jobs["tide"], "tide", strategyFalModel, "fal", "duration", 6250, 15_625, 23_438)
	assertQuotePrice(t, jobs["ring"], "ring", strategySeedModel, "openrouter", "duration", 375, 938, 1407)
	assertQuotePrice(t, jobs["door"], "door", strategySeedModel, "openrouter", "duration", 1001, 2503, 3755)
	assertQuotePrice(t, jobs["second-ring"], "second-ring", strategySeedModel, "openrouter", "duration", 375, 938, 1407)
	assertQuotePrice(t, jobs["short-ring"], "short-ring", strategySeedModel, "openrouter", "duration", 374, 935, 1403)
	for id, job := range jobs {
		if job.RequestDigest == "" || job.RequestDigest != compiled[id].RequestDigest || len(job.References) != 0 {
			t.Errorf("job %s should expose its compiled fingerprint without WAV references, got %+v", id, job)
		}
	}
	for _, id := range []string{"performance", "tide", "ring", "short-ring"} {
		host.assertIssued(t, jobs[id])
	}
	original, repeated := jobs["ring"], jobs["second-ring"]
	if repeated.Action != "duplicate" || repeated.RequestDigest != original.RequestDigest ||
		repeated.Quote != "" && repeated.Quote != original.Quote {
		t.Errorf("exact repeated bell should share the first bell's request and have no independent quote, got %+v", repeated)
	}
	if near := jobs["short-ring"]; near.RequestDigest == original.RequestDigest || near.Quote == original.Quote {
		t.Errorf("the one-millisecond change needs its own request and quote, got %+v", near)
	}
	if row := jobs["door"]; row.Action != "reuse" || row.RequestTake != take.Ref || row.Quote != "" {
		t.Errorf("expected the cross-scene hatch reuse without new work, got %+v", row)
	}
	assertNewQuoteSpend(t, estimate, dramaMicros+15_625+938+935, dramaMicros+23_438+1407+1403)
}

func Test_CUE_177_QuoteDistinguishesBlockedWorkAndUnknownPrice(t *testing.T) {
	f := newDramaScene(t, "")
	// The dialogue is fully directed but lacks a provider voice binding.
	// This valid, untimed sound can compile but its price cannot fit USD micros.
	const unpricedDuration int64 = 4_000_000_000_000_000_000
	// Leave one unblocked priced sound to show a partial new-spend subtotal.
	cues := slices.DeleteFunc(f.doc.Cues, func(cue sceneCue) bool { return cue.ID == "tide" || cue.ID == "door" })
	doc := struct {
		sceneDocument
		Cues []json.RawMessage `json:"cues"`
	}{sceneDocument: f.doc}
	for _, cue := range cues {
		body, err := json.Marshal(cue)
		requireOK(t, err)
		doc.Cues = append(doc.Cues, body)
	}
	doc.Cues = append(doc.Cues, json.RawMessage(`{"id":"long-bed","kind":"ambience","description":"Distant rain","duration_ms":4000000000000000000}`))
	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, "", "import", "scene", sceneInput(t, doc), "--id", "01", "--base", f.current.Revision))
	host := newQuoteHost(t, f.root)
	estimate := readSceneQuote(t, f.current, host.call(t, "", "estimate", "01"))
	jobs := indexQuoteJobs(t, estimate, "performance", "ring", "long-bed")
	blocked, unknown := jobs["performance"], jobs["long-bed"]
	if blocked.Action != "blocked" || blocked.RequestDigest != "" || blocked.Quote != "" ||
		blocked.Model != strategyDramaModel || blocked.Provider != "openrouter" ||
		!strings.Contains(blocked.Reason, "fish_id") {
		t.Errorf("missing voice binding should be actionable blocked work without an exact request, got %+v", blocked)
	}
	if unknown.Action != "unpriced" || unknown.Quote != "" || unknown.RequestDigest == "" || unknown.DurationMS != unpricedDuration ||
		unknown.EstimateMicros != nil || unknown.ReserveMicros != nil || strings.TrimSpace(unknown.Reason) == "" {
		t.Errorf("a compiled but unpriceable duration must have an explicit unknown price and explanation, got %+v", unknown)
	}
	host.assertIssued(t, jobs["ring"])
	assertNewQuoteSpend(t, estimate, 938, 1407)
}

func Test_CUE_178_QuoteChecksTheCurrentPromptAndExpiresAtTheHostDeadline(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)
	host := newQuoteHost(t, f.root)
	job := host.issuePerformance(t, f.current)

	// Local listening-only bytes advance the project revision without affecting
	// the committed request or permitted generation attachments.
	f.listening(t, "pilot")
	host.at = time.UnixMilli(job.ExpiresAt - 1)
	unchanged := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
	assertFrozenQuote(t, job, unchanged)
	if unchanged.Applicability != "applicable" {
		t.Errorf("listening-only changes should leave the quote applicable through the last millisecond, got %+v", unchanged)
	}

	f.doc.Cues[6].Text = "The gate finally opened."
	f.writeScene(t)
	stale := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
	assertFrozenQuote(t, job, stale)
	assertQuoteRefresh(t, stale, "stale")
	refreshed := readSceneQuote(t, f.current, host.call(t, "", stale.NextArgs...))
	fresh := indexQuoteJobs(t, refreshed, "performance")["performance"]
	host.assertIssued(t, fresh)
	want := f.job(t, "plan", "01").RequestDigest
	if fresh.Quote == job.Quote || fresh.RequestDigest == job.RequestDigest || fresh.RequestDigest != want {
		t.Errorf("refresh should freeze the revised compiled prompt, got %+v, want digest %q", fresh, want)
	}

	host.at = time.UnixMilli(fresh.ExpiresAt)
	expired := readQuoteInspection(t, f.current, host.call(t, "", "show", fresh.Quote))
	assertFrozenQuote(t, fresh, expired)
	assertQuoteRefresh(t, expired, "expired")
	renewed := readSceneQuote(t, f.current, host.call(t, "", expired.NextArgs...))
	next := indexQuoteJobs(t, renewed, "performance")["performance"]
	host.assertIssued(t, next)
	if next.RequestDigest != fresh.RequestDigest {
		t.Errorf("refresh after expiry should preserve current request identity, got %+v", next)
	}
}

func Test_CUE_178_SubmitRejectsRetainedStaleAndExpiredQuotes(t *testing.T) {
	// Submission lands after recording quotes. Use the same availability check
	// as the saved-copy spend evals so missing dispatch never counts as rejection.
	requireSaveSpendCommand(t, "submit", "q_19cs", "--grant", "g_6k")
	for _, applicability := range []string{"stale", "expired"} {
		t.Run(applicability, func(t *testing.T) {
			f := newSeedScene(t)
			f.permit(t, "pilot")
			f.permit(t, "dispatcher")
			f.writeScene(t)
			host := newQuoteHost(t, f.root)
			host.openRouterKey = quoteEvalOpenRouterKey
			job := host.issuePerformance(t, f.current)
			if job.ReserveMicros == nil || *job.ReserveMicros <= 0 {
				t.Fatalf("expected a positive reserve for %s, got %+v", job.Quote, job)
			}
			reserve := strconv.FormatInt(*job.ReserveMicros, 10)
			funded := host.call(t, "", "budget", "--set", reserve)
			assertInterviewSuccess(t, funded, f.current.Project)
			f.current = funded.projectIdentity
			// Keep the grant live through the quote deadline so the expiry case
			// isolates the quote check from grant expiry.
			deadline := time.UnixMilli(job.ExpiresAt).UTC()
			expires := deadline.Add(time.Second).Format(time.RFC3339)
			grant := host.call(t, "", "grant", job.Quote, "--reserve", reserve,
				"--expires", expires, "--reason", "Authorize this one offline recording.")
			assertLedgerSuccess(t, grant, f.current)
			grantID := editorialField[string](t, grant.body, "id")
			if grantID == "" {
				t.Fatalf("expected an issued grant for %s, got %s", job.Quote, grant.body)
			}
			if applicability == "stale" {
				f.doc.Cues[6].Text = "The gate finally opened."
				f.writeScene(t)
			} else {
				host.at = deadline
			}
			shown := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
			assertFrozenQuote(t, job, shown)
			assertQuoteRefresh(t, shown, applicability)

			budget := host.call(t, "", "budget")
			assertLedgerSuccess(t, budget, f.current)
			if available := editorialField[int64](t, budget.body, "available_micros"); available < *job.ReserveMicros {
				t.Fatalf("fixture must have funds for %s, got %s", job.Quote, budget.body)
			}
			jobs := host.call(t, "", "jobs")
			assertLedgerSuccess(t, jobs, f.current)
			rejected := host.call(t, "", "submit", job.Quote, "--grant", grantID)
			assertInterviewRejection(t, rejected)
			if rejected.Error.Code == "USAGE" {
				t.Errorf("submit must evaluate the retained %s quote, got %s", applicability, rejected.body)
			}
			assertEquivalentWorkflowResults(t, budget, host.call(t, "", "budget"))
			assertEquivalentWorkflowResults(t, jobs, host.call(t, "", "jobs"))
		})
	}
}

func Test_CUE_178_QuoteRechecksRetainedAttachmentBytesAndPermission(t *testing.T) {
	f := newSeedScene(t)
	pilot := f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)
	host := newQuoteHost(t, f.root)
	job := host.issuePerformance(t, f.current)

	// A different decodable WAV at the same retained path leaves the content
	// revision and attachment metadata intact, so a revision check cannot suffice.
	restore := damageRetainedRecording(t, f.root, retainedVoiceWAV(t, f.root, pilot.Digest))
	damaged := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
	assertFrozenQuote(t, job, damaged)
	assertQuoteRefresh(t, damaged, "stale")
	restore()

	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, "", "reference", "--voice", "pilot",
		"--withdraw-generation", "--base", f.current.Revision, "--reason", "Withdraw permission for new recordings."))
	withdrawn := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
	assertFrozenQuote(t, job, withdrawn)
	assertQuoteRefresh(t, withdrawn, "stale")
	blocked := readSceneQuote(t, f.current, host.call(t, "", withdrawn.NextArgs...))
	row := indexQuoteJobs(t, blocked, "performance")["performance"]
	if row.Action != "blocked" || row.Quote != "" || !strings.Contains(strings.ToLower(row.Reason), "pilot") {
		t.Errorf("refresh with withdrawn permission should identify the blocked speaker, got %+v", row)
	}
	assertNewQuoteSpend(t, blocked, 0, 0)

	writeSeedWAV(t, f.inputs["pilot"], 3500)
	replacement := f.permit(t, "pilot")
	if replacement.Digest == pilot.Digest {
		t.Fatal("fixture must replace the permitted WAV with different bytes")
	}
	changed := readQuoteInspection(t, f.current, host.call(t, "", "show", job.Quote))
	assertFrozenQuote(t, job, changed)
	assertQuoteRefresh(t, changed, "stale")
	fresh := host.issuePerformance(t, f.current)
	if fresh.RequestDigest == job.RequestDigest || fresh.Quote == job.Quote || len(job.References) != 2 || len(fresh.References) != 2 ||
		fresh.References[0].Digest != replacement.Digest || fresh.References[1] != job.References[1] {
		t.Errorf("the new quote should replace only the pilot reference and change the request fingerprint, got %+v", fresh)
	}
}

func Test_CUE_178_HostedQuoteUsesStagedRequestsWithoutMakingThemSubmittable(t *testing.T) {
	f := newSeedScene(t)
	f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)
	host := newQuoteHost(t, f.root)

	const revisedLine = "The gate finally opened after our long watch in the driving rain."
	const script = `scene = project.scene("01")
committed = production.quote(production.compile(scene)[0])
report(committed.summary())
scene.line("close").set_text("` + revisedLine + `")
staged = production.quote(production.compile(scene)[0])
report(staged.summary())
report([name for value in [production, committed, staged] for name in ["grant", "submit"] if hasattr(value, name)])`
	result := host.call(t, script, "run", "-")
	assertLedgerSuccess(t, result, f.current)
	reports := authoringReports(t, result, 3)
	var purchaseOperations []string
	requireOK(t, json.Unmarshal(reports[2], &purchaseOperations))
	if len(purchaseOperations) != 0 {
		t.Errorf("hosted production and quote values must expose no purchase authority, got %v", purchaseOperations)
	}
	var before, staged recordingQuoteJob
	requireOK(t, json.Unmarshal(reports[0], &before))
	requireOK(t, json.Unmarshal(reports[1], &staged))
	committed := host.issuePerformance(t, f.current)
	assertQuoteSummary(t, committed, before)
	host.assertIssued(t, before)
	if staged.Applicability != "preview_only" || staged.Quote != "" || staged.RequestDigest == "" ||
		staged.RequestDigest == committed.RequestDigest {
		t.Errorf("staged quotation should expose the proposed inputs without a submission ID, got %s", reports[1])
	}
	// Twelve words replace four, increasing spoken duration by 4000 ms.
	assertQuotePrice(t, staged, "performance", strategySeedModel, "openrouter",
		"duration", 14_500, 36_250, 54_375)
	hint := strings.ToLower(staged.Guidance)
	if !(strings.Contains(hint, "commit") || strings.Contains(hint, "apply")) ||
		!(strings.Contains(hint, "refresh") || strings.Contains(hint, "estimate") || strings.Contains(hint, "new quote")) {
		t.Errorf("preview-only quote should explain how to commit and refresh, got %q", staged.Guidance)
	}
	var receipt struct {
		Mode   string            `json:"mode"`
		Impact requestImpactView `json:"impact"`
	}
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if receipt.Mode != "preview" {
		t.Errorf("hosted quote must preserve run preview mode, got %s", result.body)
	}
	assertImpactSet(t, "staged quote's affected scenes", receipt.Impact.AffectedScenes, "scene:01")
	assertRequestDelta(t, receipt.Impact, "scene:01", "", "performance", committed.RequestDigest, staged.RequestDigest)
	assertBookDocument(t, f.current, "scene:01", f.doc, "--project", f.root)
	shown := readQuoteInspection(t, f.current, host.call(t, "", "show", before.Quote))
	assertFrozenQuote(t, before, shown)
	if shown.Applicability != "applicable" {
		t.Errorf("the preview affected the original committed quote, got %+v", shown)
	}
	t.Run("funded preview still requires an independent grant", func(t *testing.T) {
		requireSaveSpendCommand(t, "submit", "q_19cs", "--grant", "g_6k")
		fundedHost := *host
		fundedHost.openRouterKey = quoteEvalOpenRouterKey
		const funds = 250_000
		funded := fundedHost.call(t, "", "budget", "--set", strconv.Itoa(funds))
		assertInterviewSuccess(t, funded, f.current.Project)
		f.current = funded.projectIdentity
		budget, jobs := fundedHost.call(t, "", "budget"), fundedHost.call(t, "", "jobs")
		assertLedgerSuccess(t, budget, f.current)
		assertLedgerSuccess(t, jobs, f.current)
		if available := editorialField[int64](t, budget.body, "available_micros"); available != funds {
			t.Fatalf("expected the entire test budget to be available, got %s", budget.body)
		}
		preview := fundedHost.call(t, script, "run", "-")
		assertLedgerSuccess(t, preview, f.current)
		var quoted recordingQuoteJob
		requireOK(t, json.Unmarshal(authoringReports(t, preview, 3)[0], &quoted))
		host.assertIssued(t, quoted)
		assertEquivalentWorkflowResults(t, budget, fundedHost.call(t, "", "budget"))
		assertEquivalentWorkflowResults(t, jobs, fundedHost.call(t, "", "jobs"))
		assertInterviewRejection(t, fundedHost.call(t, "", "submit", quoted.Quote))
		assertEquivalentWorkflowResults(t, budget, fundedHost.call(t, "", "budget"))
		assertEquivalentWorkflowResults(t, jobs, fundedHost.call(t, "", "jobs"))
	})
	f.doc.Cues[6].Text = revisedLine
	f.writeScene(t)
	assertQuoteSummary(t, staged, host.issuePerformance(t, f.current))
}

type recordingQuoteJob struct {
	Job            string          `json:"job"`
	Model          string          `json:"model"`
	Provider       string          `json:"provider"`
	Basis          string          `json:"basis"`
	DurationMS     int64           `json:"duration_ms"`
	UTF8Bytes      int64           `json:"utf8_bytes"`
	References     []seedReference `json:"references"`
	RequestDigest  string          `json:"request_digest"`
	RequestTake    string          `json:"request_take"`
	Attempt        string          `json:"attempt"`
	EstimateMicros *int64          `json:"estimate_micros"`
	ReserveMicros  *int64          `json:"reserve_micros"`
	Action         string          `json:"action"`
	Quote          string          `json:"quote"`
	ExpiresAt      int64           `json:"expires_at"`
	Applicability  string          `json:"applicability"`
	Reason         string          `json:"reason"`
	Guidance       string          `json:"guidance"`
	NextArgs       []string        `json:"next_args"`
}

type sceneQuoteView struct {
	Jobs        []recordingQuoteJob `json:"jobs"`
	NewEstimate *int64              `json:"new_estimate_micros"`
	NewReserve  *int64              `json:"new_reserve_micros"`
}

type quoteHost struct {
	root          string
	playback      playbackFixture
	at            time.Time
	openRouterKey string
}

const quoteEvalOpenRouterKey = "cue-eval-fake-openrouter-key"

func newQuoteHost(t *testing.T, root string) *quoteHost {
	t.Helper()
	return &quoteHost{root: root, playback: playbackFixture{cache: t.TempDir()},
		at: time.Date(2037, 5, 2, 3, 4, 5, 617_000_000, time.UTC)}
}

func (h *quoteHost) call(t *testing.T, stdin string, args ...string) commandResult {
	t.Helper()
	if len(args) == 0 || args[0] != "--project" {
		args = append([]string{"--project", h.root}, args...)
	}
	var out, errOut bytes.Buffer
	getenv := playbackEnv(h.playback.cache)
	status := cue.RunWith(args, strings.NewReader(stdin), &out, &errOut, func(key string) string {
		if key == "OPENROUTER_API_KEY" {
			return h.openRouterKey
		}
		return getenv(key)
	},
		func() time.Time { return h.at }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
}

func (h *quoteHost) issuePerformance(t *testing.T, current projectIdentity) recordingQuoteJob {
	t.Helper()
	estimate := readSceneQuote(t, current, h.call(t, "", "estimate", "01"))
	job := indexQuoteJobs(t, estimate, "performance")["performance"]
	h.assertIssued(t, job)
	return job
}

func (h *quoteHost) assertIssued(t *testing.T, job recordingQuoteJob) {
	t.Helper()
	if job.Action != "record" || job.Quote == "" || job.ExpiresAt <= h.at.UnixMilli() {
		t.Fatalf("expected a fresh recording quote expiring after host time %d, got %+v", h.at.UnixMilli(), job)
	}
}

func readSceneQuote(t *testing.T, current projectIdentity, result commandResult) sceneQuoteView {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var quote sceneQuoteView
	requireOK(t, json.Unmarshal(result.body, &quote))
	if len(quote.Jobs) == 0 {
		t.Fatalf("estimate must contain job summaries, got %s", result.body)
	}
	return quote
}

func readQuoteInspection(t *testing.T, current projectIdentity, result commandResult) recordingQuoteJob {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var quote recordingQuoteJob
	requireOK(t, json.Unmarshal(result.body, &quote))
	return quote
}

func indexQuoteJobs(t *testing.T, estimate sceneQuoteView, order ...string) map[string]recordingQuoteJob {
	t.Helper()
	jobs := make(map[string]recordingQuoteJob, len(estimate.Jobs))
	got := make([]string, 0, len(estimate.Jobs))
	for _, job := range estimate.Jobs {
		jobs[job.Job] = job
		got = append(got, job.Job)
	}
	if !slices.Equal(got, order) {
		t.Fatalf("quote job order = %v, want %v", got, order)
	}
	return jobs
}

func assertQuotePrice(t *testing.T, job recordingQuoteJob, id, model, provider, basis string, quantity, price, reserve int64) {
	t.Helper()
	duration, size := quantity, int64(0)
	if basis == "utf8_bytes" {
		duration, size = 0, quantity
	}
	if job.Job != id || job.Model != model || job.Provider != provider || job.Basis != basis ||
		job.DurationMS != duration || job.UTF8Bytes != size || job.EstimateMicros == nil ||
		*job.EstimateMicros != price || job.ReserveMicros == nil || *job.ReserveMicros != reserve {
		t.Errorf("%s quote = %+v, want %s via %s, %d %s, %d estimate and %d reserve in micros",
			id, job, model, provider, quantity, basis, price, reserve)
	}
}

func assertNewQuoteSpend(t *testing.T, estimate sceneQuoteView, wantEstimate, wantReserve int64) {
	t.Helper()
	if estimate.NewEstimate == nil || estimate.NewReserve == nil ||
		*estimate.NewEstimate != wantEstimate || *estimate.NewReserve != wantReserve {
		body, err := json.Marshal(estimate)
		requireOK(t, err)
		t.Errorf("expected %d estimated and %d proposed reserve micros for new priced work, got %s",
			wantEstimate, wantReserve, body)
	}
}

func assertQuoteSummary(t *testing.T, issued, shown recordingQuoteJob) {
	t.Helper()
	if shown.Job != issued.Job || shown.RequestDigest != issued.RequestDigest || shown.Provider != issued.Provider ||
		shown.Model != issued.Model || shown.Basis != issued.Basis || shown.DurationMS != issued.DurationMS ||
		shown.UTF8Bytes != issued.UTF8Bytes || !slices.Equal(shown.References, issued.References) ||
		!reflect.DeepEqual(shown.EstimateMicros, issued.EstimateMicros) || !reflect.DeepEqual(shown.ReserveMicros, issued.ReserveMicros) {
		t.Errorf("quote changed frozen inputs or estimate: issued %+v, shown %+v", issued, shown)
	}
}

func assertFrozenQuote(t *testing.T, issued, shown recordingQuoteJob) {
	t.Helper()
	assertQuoteSummary(t, issued, shown)
	if shown.Quote != issued.Quote || shown.ExpiresAt != issued.ExpiresAt {
		t.Errorf("inspection changed quote identity or expiry: issued %+v, shown %+v", issued, shown)
	}
}

func assertQuoteRefresh(t *testing.T, quote recordingQuoteJob, want string) {
	t.Helper()
	if quote.Applicability != want {
		t.Errorf("quote applicability = %q, want %q, got %+v", quote.Applicability, want, quote)
	}
	if !slices.Contains(quote.NextArgs, "estimate") || !slices.Contains(quote.NextArgs, "01") && !slices.Contains(quote.NextArgs, "scene:01") {
		t.Fatalf("%s quote needs a runnable estimate refresh for scene 01, got %+v", want, quote)
	}
}
