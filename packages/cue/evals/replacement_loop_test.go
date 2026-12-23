package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	retakeScene          = "01"
	retakePriorName      = "quiet-warning"
	retakeKeepReason     = "Keep the quiet warning and its original pause for comparison."
	retakeDecisionReason = "The producer wants a clearer warning without raising the voice."
	retakeDirection      = "Keep the warning low and give each word its own beat."
	priorChargeMicros    = 5031
)

// The decision version identifies the producer's regeneration choice even
// after an acceptance or a verification advances the issue.
type regenerationView struct {
	Issue                 string `json:"issue"`
	IssueVersion          string `json:"issue_version"`
	PriorTake             string `json:"prior_take"`
	RequestDigest         string `json:"request_digest"`
	Grant                 string `json:"grant"`
	ReplacementTake       string `json:"replacement_take"`
	IncrementalCostMicros *int64 `json:"incremental_cost_micros"`
}

func Test_CUE_205_RegenerationBindsARevisedOrderToTheProducerChoice(t *testing.T) {
	relay := openRouterRelay(t)
	f := newRetakeProduction(t, relay)
	ledger, budget := f.reopen(t, "jobs"), f.reopen(t, "budget")
	denied := f.reopen(t, issueDecisionArgs(f.issue, "regenerate", "agent", retakeDecisionReason)...)
	assertPlaybackFailure(t, denied, "ISSUE_PRODUCER_REQUIRED", "(?i)producer")
	assertSceneErrorSubject(t, denied, "issue:"+f.issue.ID)
	assertOpenEditorialIssue(t, f.current, func(args ...string) commandResult { return f.reopen(t, args...) }, f.issue)
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))
	assertEquivalentWorkflowResults(t, budget, f.reopen(t, "budget"))

	f.chooseRegeneration(t)
	start := f.reopen(t, "next")
	f.assertRegeneration(t, start, regenerationView{})

	// The identical request is reuse of the original order. Returning that
	// historical receipt must neither deliver a retake nor authorize a new POST.
	estimate := readSceneQuote(t, f.current, f.reopen(t, "estimate", retakeScene))
	unchanged := indexQuoteJobs(t, estimate, "performance")["performance"]
	if unchanged.RequestDigest != f.original.quote.RequestDigest || unchanged.Action != "reuse" ||
		unchanged.RequestTake != f.prior.Ref || unchanged.Quote != "" {
		t.Errorf("unchanged direction must reuse the prior take without issuing a new quote: %+v", unchanged)
	}
	assertNewQuoteSpend(t, estimate, 0, 0)
	noProvider := &saveSpendTransport{}
	replay := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, noProvider, "", f.original.args()...)
	assertSameReservation(t, readSubmitJob(t, replay, f.current), f.firstJob)
	if calls := noProvider.calls.Load(); calls != 0 {
		t.Errorf("replaying the old order contacted the provider %d times", calls)
	}
	f.assertRegeneration(t, f.reopen(t, "next"), regenerationView{})
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))
	assertEquivalentWorkflowResults(t, budget, f.reopen(t, "budget"))

	f.reviseDirection(t)
	quote := f.quote(t)
	ledger, budget = f.reopen(t, "jobs"), f.reopen(t, "budget")
	// This grant is current, funded, and issued in the same project and scene
	// for a different request. Rejection should be due to scope, not expiry.
	other := readQuoteInspection(t, f.current, f.reopen(t, "cast", retakeScene, "reply", "Read dry for the audition."))
	otherGrant := grantOpenRouterQuote(t, f.host, f.current, other, f.host.at.Add(30*time.Minute))
	noProvider = &saveSpendTransport{}
	denied = callOpenRouter(t, f.host, quoteEvalOpenRouterKey, noProvider, "",
		"submit", quote.Quote, "--grant", otherGrant.ID)
	assertPlaybackFailure(t, denied, "GRANT_SCOPE_MISMATCH", "(?i)grant")
	assertSceneErrorSubject(t, denied, otherGrant.ID)
	if calls := noProvider.calls.Load(); calls != 0 {
		t.Errorf("submission with an unrelated grant contacted the provider %d times", calls)
	}
	assertEquivalentWorkflowResults(t, ledger, f.reopen(t, "jobs"))
	assertEquivalentWorkflowResults(t, budget, f.reopen(t, "budget"))

	order, job, replacement := f.deliverRetake(t, quote, retakeAudio(relay))
	f.assertRegeneration(t, f.reopen(t, "issues", f.issue.ID), regenerationView{
		RequestDigest: quote.RequestDigest, Grant: order.grant.ID, ReplacementTake: replacement.Ref,
	})
	f.assertPriorName(t, replacement)
	noProvider = &saveSpendTransport{}
	replay = callOpenRouter(t, f.host, quoteEvalOpenRouterKey, noProvider, "", order.args()...)
	assertSameReservation(t, readSubmitJob(t, replay, f.current), job)
	if calls := noProvider.calls.Load(); calls != 0 {
		t.Errorf("replaying the retake contacted the provider %d times", calls)
	}
	jobs := readSubmitJobs(t, f.reopen(t, "jobs"), f.current)
	if len(jobs) != 2 {
		t.Errorf("expected exactly the original and retake orders after restart, got %+v", jobs)
	}
}

func Test_CUE_206_CompareAndKeepEitherReadingAfterRestart(t *testing.T) {
	relay := openRouterRelay(t)
	for _, choice := range []struct {
		name         string
		keepOriginal bool
		charge       int64
	}{
		{name: "adopt revised reading", charge: 1743},
		{name: "accept original reading", keepOriginal: true, charge: 0},
	} {
		t.Run(choice.name, func(t *testing.T) {
			f := newRetakeProduction(t, relay)
			f.chooseRegeneration(t)
			f.reviseDirection(t)
			quote := f.quote(t)
			order, job, replacement := f.deliverRetake(t, quote, retakeAudio(relay))
			wantTask := regenerationView{
				RequestDigest: quote.RequestDigest, Grant: order.grant.ID, ReplacementTake: replacement.Ref,
			}
			f.assertRegeneration(t, f.reopen(t, "next"), wantTask)

			f.settle(t, job, choice.charge)
			confirmed := int64(priorChargeMicros) + choice.charge
			assertSpendBudget(t, f.reopen(t, "budget"), f.current,
				spendBudget{limit: spendFunds, confirmed: confirmed, available: spendFunds - confirmed})
			next := f.reopen(t, "next")
			wantTask.IncrementalCostMicros = &choice.charge
			f.assertRegeneration(t, next, wantTask)
			priorRow, replacementRow := f.assertPriorName(t, replacement)
			assertRetakeHandoffReel(t, f, next, replacement)

			// Choose unequal source windows with different starts. The second
			// begins after the original's EOF, so a shared time range cannot work.
			originalWindow := f.issue.analysisSpan
			replacementWindow := analysisSpan{StartMS: f.prior.DurationMS + 1250, EndMS: f.prior.DurationMS + 1580}
			path := filepath.Join(t.TempDir(), "comparison.wav")
			result := f.reopen(t, "takes", retakeScene, "--compare",
				fmt.Sprintf("%s:%d:%d", retakePriorName, originalWindow.StartMS, originalWindow.EndMS),
				fmt.Sprintf("%s:%d:%d", replacementRow.Ref, replacementWindow.StartMS, replacementWindow.EndMS),
				"--out", path)
			f.assertComparison(t, result, path, replacement, originalWindow, replacementWindow)
			assertEquivalentWorkflowResults(t, next, f.reopen(t, "next"))
			if got := f.catalog(t).Current; got != priorRow.Ref {
				t.Errorf("comparison must leave %q selected, got %q", priorRow.Ref, got)
			}

			currentIssue := readEditorialIssue(t, f.current, f.reopen(t, "issues", f.issue.ID))
			f.rejectVerification(t, currentIssue, replacement, replacementWindow)
			f.rejectVerification(t, currentIssue, f.prior, originalWindow)
			adopted, discarded, window := replacement, f.prior, replacementWindow
			if choice.keepOriginal {
				adopted, discarded, window = f.prior, replacement, originalWindow
				const reason = "The producer heard both readings and prefers the original pause."
				accepted := f.reopen(t, issueDecisionArgs(currentIssue, "accept", "producer", reason)...)
				if accepted.status == 0 {
					originalResolution := *f.issue.Resolution
					currentIssue = assertIssueResolution(t, f.current, accepted, currentIssue, "accept", "producer", reason, "delegated")
					shown := readEditorialIssue(t, f.current, f.reopen(t, "issues", f.issue.ID))
					if !slices.Contains(shown.PriorResolutions, originalResolution) {
						t.Error("the acceptance must retain the producer's earlier regeneration decision")
					}
				} else {
					t.Errorf("producer could not accept the original after comparison: %s", accepted.body)
				}
			} else {
				selected := f.reopen(t, selectionArgs(retakeScene, replacement.Ref, f.current.Revision, "Keep the clearer warning.")...)
				f.current = assertSceneWrite(t, f.current, selected)
				currentIssue = readEditorialIssue(t, f.current, f.reopen(t, "issues", f.issue.ID))
			}
			f.rejectVerification(t, currentIssue, discarded, originalWindow)
			f.verify(t, currentIssue, adopted, window)

			selectedRef := replacementRow.Ref
			if adopted.Ref == f.prior.Ref {
				selectedRef = priorRow.Ref
			}
			if got := f.catalog(t).Current; got != selectedRef {
				t.Errorf("reopened selection = %q, want %q", got, selectedRef)
			}
			f.assertExtraction(t, discarded)
			assertSpendBudget(t, f.reopen(t, "budget"), f.current,
				spendBudget{limit: spendFunds, confirmed: confirmed, available: spendFunds - confirmed})
		})
	}
}

type retakeProduction struct {
	*wireSceneFixture
	caller          string
	original        reservationOrder
	firstJob        submitJobView
	prior           recordingView
	issue           editorialIssue
	decisionVersion string
}

func newRetakeProduction(t *testing.T, relay []byte) *retakeProduction {
	t.Helper()
	f := &retakeProduction{wireSceneFixture: newWireScene(t, "integrated-scene@1"), caller: t.TempDir()}
	f.permit(t, "pilot", 2*reelRate, 3700)
	f.permit(t, "dispatcher", 3*reelRate, 2400)
	f.save(t)
	fundSpendProject(t, f.host, f.current)
	quote := f.host.issuePerformance(t, f.current)
	f.original, f.firstJob, f.prior = f.deliver(t, quote, relay, "original-warning")
	f.settle(t, f.firstJob, priorChargeMicros)
	input := struct {
		issueInput
		Remedies []editorialRemedy `json:"remedies"`
	}{
		issueInput: issueInput{
			ID: "blurred-warning", Ref: f.prior.Ref, AudioSHA256: f.prior.Digest, Stage: "raw",
			analysisSpan:   analysisSpan{StartMS: 600, EndMS: 900},
			Expected:       "The dispatcher says “don’t move” clearly while keeping the warning low.",
			Observed:       "The words run together.",
			Evidence:       "The two words sound like one before the pause that follows.",
			Recommendation: "regenerate",
			Tradeoffs: map[string]issueTradeoff{
				"regenerate": {"Could clarify the words", "May alter the pause", "Could lose the quiet delivery", "Requires a new performance"},
				"accept":     {"Keeps the muffled warning", "Preserves the pause", "Keeps the quieter reading", "No further purchase"},
			},
		},
		Remedies: []editorialRemedy{
			{issueRemedy: issueRemedy{"regenerate", "Give the warning more space in a revised delivery."}, AdditionalSpend: true},
			{issueRemedy: issueRemedy{"accept", "Keep the earlier reading if the pause works better in context."}},
		},
	}
	f.issue = readEditorialIssue(t, f.current, f.reopen(t, "issue", retakeScene, sceneInput(t, input)))
	return f
}

func (f *retakeProduction) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	if len(args) == 0 || args[0] != "--project" {
		args = append([]string{"--project", f.root}, args...)
	}
	return f.host.playback.reopen(t, f.caller, f.host.at, args...)
}

func (f *retakeProduction) chooseRegeneration(t *testing.T) {
	t.Helper()
	choice := f.reopen(t, issueDecisionArgs(f.issue, "regenerate", "producer", retakeDecisionReason)...)
	f.issue = assertIssueResolution(t, f.current, choice, f.issue, "regenerate", "producer", retakeDecisionReason, "delegated")
	f.decisionVersion = f.issue.IssueVersion
}

func (f *retakeProduction) reviseDirection(t *testing.T) {
	t.Helper()
	row := listedTake(t, f.catalog(t).Matching, f.prior, true)
	kept := f.reopen(t, "takes", retakeScene, "--keep", retakePriorName, row.Ref, "--reason", retakeKeepReason)
	assertLedgerSuccess(t, kept, f.current)
	for i := range f.doc.Turns {
		if f.doc.Turns[i].Cue == "reply" {
			f.doc.Turns[i].Delivery = retakeDirection
		}
	}
	f.current = assertSceneWrite(t, f.current, f.reopen(t, "import", "scene", sceneInput(t, f.doc),
		"--id", retakeScene, "--base", f.current.Revision))
}

func (f *retakeProduction) quote(t *testing.T) recordingQuoteJob {
	t.Helper()
	estimate := readSceneQuote(t, f.current, f.reopen(t, "estimate", retakeScene))
	quote := indexQuoteJobs(t, estimate, "performance")["performance"]
	f.host.assertIssued(t, quote)
	if quote.RequestDigest == f.original.quote.RequestDigest {
		t.Fatalf("changed delivery must yield a distinct request: %+v", quote)
	}
	return quote
}

func (f *retakeProduction) deliverRetake(t *testing.T, quote recordingQuoteJob, audio []byte) (reservationOrder, submitJobView, recordingView) {
	t.Helper()
	order, job, take := f.deliver(t, quote, audio, "revised-warning")
	if job.Ref == f.firstJob.Ref || take.Ref == f.prior.Ref || take.Digest == f.prior.Digest || take.DurationMS <= f.prior.DurationMS {
		t.Fatalf("test needs two independent orders and recordings: prior %+v, retake %+v", f.prior, take)
	}
	return order, job, take
}

func (f *retakeProduction) deliver(t *testing.T, quote recordingQuoteJob, audio []byte, generation string) (reservationOrder, submitJobView, recordingView) {
	t.Helper()
	grant := grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(30*time.Minute))
	order := reservationOrder{quote, grant}
	wire := f.export(t, retakeScene, "performance")[0]
	calls := 0
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		assertOpenRouterPost(t, req, wire)
		if generation == "revised-warning" && !bytes.Contains(wire.Body, []byte(retakeDirection)) {
			t.Error("the submitted retake did not contain the revised direction")
		}
		return openRouterAudioResponse(audio, generation), nil
	})
	submitted := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", order.args()...)
	assertInterviewSuccess(t, submitted, f.current.Project)
	f.current = submitted.projectIdentity
	if calls != 1 {
		t.Fatalf("expected one simulated POST, got %d", calls)
	}
	job := readSubmitJob(t, submitted, f.current)
	shown := assertReadyOpenRouterJob(t, f.reopen(t, "show", job.Ref), f.current, job.Ref, quote, grant, generation)
	take := assertOpenRouterTake(t, f.host, f.current, shown, retakeScene, audio)
	return order, shown, take
}

func (f *retakeProduction) settle(t *testing.T, job submitJobView, micros int64) {
	t.Helper()
	var generation string
	requireOK(t, json.Unmarshal(job.GenerationID, &generation))
	calls := 0
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "openrouter.ai" ||
			req.URL.Path != "/api/v1/generation" || req.URL.Query().Get("id") != generation ||
			req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey {
			return nil, fmt.Errorf("unexpected simulated billing request: %s %s", req.Method, req.URL)
		}
		body := fmt.Sprintf(`{"data":{"id":%q,"total_cost":0.%06d}}`, generation, micros)
		return priceResponse(http.StatusOK, io.NopCloser(strings.NewReader(body))), nil
	})
	result := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", "sync-cost", job.Ref)
	assertLedgerSuccess(t, result, f.current)
	if charge := editorialField[*int64](t, result.body, "charge_micros"); calls != 1 || charge == nil || *charge != micros {
		t.Fatalf("expected one simulated billing lookup settling %d micros, got %d calls and %s", micros, calls, result.body)
	}
}

func retakeAudio(relay []byte) []byte {
	// Repeating the fixture's complete MP3 stream gives the retake a distinct
	// digest and duration, with a second passage beyond the original's EOF.
	return bytes.Repeat(relay, 2)
}

func (f *retakeProduction) assertRegeneration(t *testing.T, result commandResult, want regenerationView) {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var view struct {
		Regeneration *regenerationView `json:"regeneration"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	want.Issue, want.IssueVersion, want.PriorTake = f.issue.ID, f.decisionVersion, f.prior.Ref
	if view.Regeneration == nil {
		t.Errorf("reopened response lacks a regeneration task for %s at decision %s and prior take %s", want.Issue, want.IssueVersion, want.PriorTake)
		return
	}
	got := *view.Regeneration
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		t.Errorf("regeneration task = %s, want %s", gotJSON, wantJSON)
	}
}

func (f *retakeProduction) catalog(t *testing.T) performanceCatalog {
	t.Helper()
	result := f.reopen(t, "takes", retakeScene)
	assertLedgerSuccess(t, result, f.current)
	var catalog performanceCatalog
	requireOK(t, json.Unmarshal(result.body, &catalog))
	return catalog
}

func (f *retakeProduction) assertPriorName(t *testing.T, replacement recordingView) (listedPerformance, listedPerformance) {
	t.Helper()
	catalog := f.catalog(t)
	prior := listedTake(t, catalog.Earlier, f.prior, true)
	retake := listedTake(t, catalog.Matching, replacement, true)
	if !slices.Contains(prior.Names, performanceName{retakePriorName, retakeKeepReason}) ||
		prior.SceneRevision == "" || prior.SceneRevision == retake.SceneRevision || catalog.Current != prior.Ref {
		t.Errorf("delivery must preserve the prior selection, its saved name, and distinct matching scripts: %+v", catalog)
	}
	historical := f.reopen(t, "show", f.prior.Scene, "--at", prior.SceneRevision)
	assertLedgerSuccess(t, historical, f.current)
	for _, turn := range editorialField[[]sceneTurn](t, historical.body, "turns") {
		if turn.Cue == "reply" && turn.Delivery == "Keep the warning low." {
			return prior, retake
		}
	}
	t.Errorf("the saved name must retain the original delivery direction: %s", historical.body)
	return prior, retake
}

func assertRetakeHandoffReel(t *testing.T, f *retakeProduction, result commandResult, replacement recordingView) {
	t.Helper()
	args := editorialField[[]string](t, result.body, "next_args")
	command := args
	if len(args) >= 2 && args[0] == "--project" {
		command = args[2:]
	}
	if len(command) < 5 || command[0] != "takes" || command[2] != "--compare" {
		t.Errorf("replacement arrival must lead to a runnable two-take comparison, got %q", args)
		return
	}
	for _, selector := range command[3:5] {
		parts := strings.Split(selector, ":")
		if len(parts) != 3 {
			t.Errorf("handoff comparison selector %q needs its own start and end", selector)
			return
		}
	}
	reel := readBatchReel(t, f.reopen(t, args...))
	if len(reel.Index) != 2 || reel.Index[0].SourceDigest != f.prior.Digest ||
		reel.Index[1].SourceDigest != replacement.Digest || reel.AudioURL == "" {
		t.Errorf("handoff comparison must play both retained recordings in order: %+v", reel.Index)
	}
}

func (f *retakeProduction) assertComparison(t *testing.T, result commandResult, path string, replacement recordingView, priorSpan, retakeSpan analysisSpan) {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	reel := readBatchReel(t, result)
	if len(reel.Index) != 2 || reel.Path != path {
		t.Fatalf("expected a stereo export indexing two actual takes: %+v", reel.Index)
	}
	pcm := []int16{}
	index := []batchIndexEntry{}
	for i, clip := range []struct {
		take recordingView
		span analysisSpan
	}{{f.prior, priorSpan}, {replacement, retakeSpan}} {
		file := filepath.Join(t.TempDir(), "excerpt.wav")
		played := f.reopen(t, "listen", clip.take.Ref, strconv.Itoa(clip.span.StartMS), strconv.Itoa(clip.span.EndMS), "--stereo", "--out", file)
		assertLedgerSuccess(t, played, f.current)
		_, _, samples := readListenWAV(t, readPlaybackWAV(t, filepath.Dir(file), filepath.Base(file)))
		if listenPeak(samples) == 0 {
			t.Fatalf("fixture comparison window %+v on %s contains no audible samples", clip.span, clip.take.Ref)
		}
		label := reel.Index[i].Label
		pcm, index = appendStereoReelClip(pcm, index, label, clip.take.Digest, samples, 0, len(samples)/2)
		index[i].SourceSampleRate = clip.take.SampleRate
		index[i].SourceStartFrame = editorialField[int](t, played.body, "start_frame")
		index[i].SourceEndFrame = editorialField[int](t, played.body, "end_frame")
	}
	if reel.Index[0].Label == "" || reel.Index[1].Label == "" || reel.Index[0].Label == reel.Index[1].Label ||
		!slices.Equal(reel.Index, index) {
		t.Errorf("comparison must identify each distinct source window: got %+v, want %+v", reel.Index, index)
	}
	assertListenStereo(t, readPlaybackWAV(t, filepath.Dir(path), filepath.Base(path)), pcm)
}

func (f *retakeProduction) rejectVerification(t *testing.T, issue editorialIssue, take recordingView, window analysisSpan) {
	t.Helper()
	before := f.reopen(t, "issues", issue.ID)
	result := f.reopen(t, verifyIssueArgs(issue, "pass", take.Ref, window, "The warning is intelligible.")...)
	assertPlaybackFailure(t, result, "VERIFICATION_RESULT_UNAVAILABLE")
	assertSceneErrorSubject(t, result, take.Ref)
	assertEquivalentWorkflowResults(t, before, f.reopen(t, "issues", issue.ID))
}

func (f *retakeProduction) verify(t *testing.T, issue editorialIssue, take recordingView, window analysisSpan) {
	t.Helper()
	want := verificationEvidence(take, window, "pass", "After comparison, the warning and pause work in context.")
	result := f.reopen(t, verifyIssueArgs(issue, want.Outcome, want.Ref, want.analysisSpan, want.Evidence)...)
	if result.status != 0 {
		t.Errorf("verification of the adopted recording failed: %s", result.body)
		return
	}
	assertLedgerSuccess(t, result, f.current)
	shown := f.reopen(t, "issues", issue.ID)
	reopened := readEditorialIssue(t, f.current, shown)
	if got := editorialField[*issueVerification](t, shown.body, "verification"); got == nil || *got != want {
		t.Errorf("reopened verification = %+v, want %+v", got, want)
	}
	if reopened.IssueVersion == issue.IssueVersion {
		t.Error("a passing verification must advance the issue version")
	}
	next := f.reopen(t, "next")
	assertLedgerSuccess(t, next, f.current)
	outcomes := editorialField[[]issueOutcome](t, next.body, "issue_outcomes")
	if len(outcomes) != 1 || outcomes[0].ID != issue.ID ||
		outcomes[0].Verification.Ref != take.Ref || outcomes[0].Verification.AudioSHA256 != take.Digest {
		t.Errorf("handoff must expose the passing outcome for the adopted recording: %+v", outcomes)
	}
	assertReviewUnapproved(t, shown)
}

func (f *retakeProduction) assertExtraction(t *testing.T, discarded recordingView) {
	t.Helper()
	span := f.issue.analysisSpan
	result := f.reopen(t, "sound", "warning-excerpt", discarded.Ref, strconv.Itoa(span.StartMS), strconv.Itoa(span.EndMS))
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
	start := (span.StartMS*discarded.SampleRate + 999) / 1000
	end := (span.EndMS*discarded.SampleRate + 999) / 1000
	asset := readImportedSound(t, result, f.current.Project, "sound:warning-excerpt",
		discarded.Digest, discarded.SampleRate, start, end, (span.EndMS-span.StartMS)*reelFramesPerMS)
	out := filepath.Join(t.TempDir(), "warning.wav")
	exported := f.reopen(t, "export", asset.Ref, out)
	assertLedgerSuccess(t, exported, f.current)
	wav := readPlaybackWAV(t, filepath.Dir(out), filepath.Base(out))
	rate, channels, samples := readListenWAV(t, wav)
	if voiceSampleDigest(wav) != asset.Digest || rate != reelRate || channels != 2 || listenPeak(samples) == 0 {
		t.Errorf("discarded take's extraction is not the expected playable WAV: %+v", asset)
	}
}
