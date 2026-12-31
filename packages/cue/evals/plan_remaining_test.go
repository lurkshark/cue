package evals_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type remainingPlan struct {
	Scenes []struct {
		Scene string              `json:"scene"`
		Jobs  []recordingQuoteJob `json:"jobs"`
	} `json:"scenes"`
	Counts       map[string]int   `json:"counts"`
	NewEstimate  *int64           `json:"new_estimate_micros"`
	NewReserve   *int64           `json:"new_reserve_micros"`
	UnpricedJobs *int             `json:"unpriced_jobs"`
	Blockers     []remainingBlock `json:"blockers"`
	Budget       json.RawMessage  `json:"budget"`
	FitsBudget   *bool            `json:"fits_budget"`
	NextArgs     []string         `json:"next_args"`
}

type remainingJobRef struct {
	Scene string `json:"scene"`
	Job   string `json:"job"`
}

type remainingBlock struct {
	Reason string            `json:"reason"`
	Jobs   []remainingJobRef `json:"jobs"`
}

type remainingFixture struct {
	*seedSceneFixture
	host *quoteHost
}

func newRemainingFixture(t *testing.T) remainingFixture {
	t.Helper()
	f := newSeedScene(t)
	f.permit(t, "pilot")
	// Give the opening scene a permitted cast and its own recordable request.
	f.doc = dialogueScene(f.doc.Source, spokenCue("reading", "pilot", "The jetty lights came on at dusk."))
	f.writeScene(t)
	host := newQuoteHost(t, f.root)
	fundSpendProject(t, host, f.current)
	return remainingFixture{f, host}
}

func (f remainingFixture) add(t *testing.T, id, voice, line string, draft bool) {
	t.Helper()
	doc := dialogueScene(f.doc.Source, spokenCue("reading", voice, line))
	doc.Draft = draft
	f.current = writeBookScene(t, f.current, id, doc)
}

func (f remainingFixture) addUnpriced(t *testing.T) {
	t.Helper()
	doc := dialogueScene(f.doc.Source, spokenCue("reading", "pilot", "Listening in the dark."))
	line, err := json.Marshal(doc.Cues[0])
	requireOK(t, err)
	// A valid untimed effect whose price is too large for USD micros.
	path := sceneInput(t, struct {
		sceneDocument
		Cues []json.RawMessage `json:"cues"`
	}{doc, []json.RawMessage{
		line, json.RawMessage(`{"id":"long-effect","kind":"sfx","description":"Distant surf","duration_ms":4000000000000000000}`),
	}})
	f.current = assertSceneWrite(t, f.current, f.host.call(t, "", "import", "scene", path, "--id", "unpriced"))
}

func (f remainingFixture) retainOpening(t *testing.T) (recordingView, []byte) {
	t.Helper()
	request := exportReuseRequests(t, f.current, "01")["performance"]
	take, wav := importReuseTake(t, &f.current, "01", "performance", "production-reading", 5300)
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	return take, wav
}

func (f remainingFixture) single(t *testing.T, scene string) recordingQuoteJob {
	t.Helper()
	result := readSceneQuote(t, f.current, f.host.call(t, "", "estimate", scene))
	return indexQuoteJobs(t, result, "performance")["performance"]
}

func (f remainingFixture) leavePending(t *testing.T, scene string) (submitJobView, int64) {
	t.Helper()
	quote := f.single(t, scene)
	f.host.assertIssued(t, quote)
	grant := grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(30*time.Minute))
	calls := 0
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			t.Errorf("unexpected simulated provider request %s %s", req.Method, req.URL)
		}
		return nil, errors.New("synthetic lost response")
	})
	result := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, transport, "", "submit", quote.Quote, "--grant", grant.ID)
	assertInterviewRejection(t, result)
	if calls != 1 {
		t.Fatalf("fixture made %d simulated provider calls, want one", calls)
	}
	for _, job := range readSubmitJobs(t, f.host.call(t, "", "jobs"), f.current) {
		if job.Quote == quote.Quote && job.Take == "" && job.Status != "ready" &&
			job.HoldMicros != nil && *job.HoldMicros == grant.ReserveMicros {
			return job, grant.ReserveMicros
		}
	}
	t.Fatal("fixture did not save an outstanding attempt with a hold")
	return submitJobView{}, 0
}

func (f remainingFixture) call(t *testing.T, scenes ...string) commandResult {
	t.Helper()
	return f.host.call(t, "", append([]string{"estimate", "--remaining"}, scenes...)...)
}

func readRemainingPlan(t *testing.T, current projectIdentity, result commandResult) remainingPlan {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var plan remainingPlan
	requireOK(t, json.Unmarshal(result.body, &plan))
	return plan
}

func assertRemainingScenes(t *testing.T, plan remainingPlan, want ...string) {
	t.Helper()
	got := make([]string, 0, len(plan.Scenes))
	for _, scene := range plan.Scenes {
		got = append(got, scene.Scene)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("planned scenes = %v, want program order %v", got, want)
	}
}

func assertRemainingCounts(t *testing.T, plan remainingPlan, want map[string]int) {
	t.Helper()
	for action, count := range want {
		if plan.Counts[action] != count {
			t.Errorf("count for %s = %d, want %d", action, plan.Counts[action], count)
		}
	}
	for action, count := range plan.Counts {
		if count != want[action] {
			t.Errorf("unexpected count %s = %d, want %d", action, count, want[action])
		}
	}
}

func Test_CUE_336_RemainingMatchesSingleSceneJobsAndDeduplicatesCoveredRequests(t *testing.T) {
	f := newRemainingFixture(t)
	take, _ := f.retainOpening(t)
	f.add(t, "z-new", "pilot", "The last ferry has arrived.", false)
	f.add(t, "spare", "pilot", "Keep this retired scene out of the plan.", false)
	f.current = assertSceneWrite(t, f.current, f.host.call(t, "", "retire", "scene:spare",
		"--base", f.current.Revision, "--reason", "Remove the unused scene."))
	f.add(t, "00-repeat", "pilot", "The last ferry has arrived.", false)
	f.add(t, "request-pending", "pilot", "Do you see the sails?", false)
	attempt, _ := f.leavePending(t, "request-pending")
	f.add(t, "needs-cast", "dispatcher", "No permits yet.", false)
	f.add(t, "draft", "pilot", "Something for the next chapter.", true)
	f.addUnpriced(t)

	ids := []string{"01", "z-new", "00-repeat", "request-pending", "needs-cast", "draft", "unpriced"}
	singleActions := []string{"reuse", "record", "record", "pending", "blocked", "blocked", "unpriced"}
	singles := make([]recordingQuoteJob, len(ids))
	for i, id := range ids {
		singles[i] = f.single(t, id)
		if singles[i].Action != singleActions[i] {
			t.Fatalf("fixture estimate for %s = %+v, want %s", id, singles[i], singleActions[i])
		}
	}
	if singles[0].RequestTake != take.Ref || singles[3].Attempt != attempt.Ref ||
		singles[1].RequestDigest == "" || singles[1].RequestDigest != singles[2].RequestDigest {
		t.Fatalf("fixture did not produce reuse, an outstanding job and an exact duplicate: %+v", singles)
	}

	plan := readRemainingPlan(t, f.current, f.call(t))
	assertRemainingScenes(t, plan, "scene:01", "scene:z-new", "scene:00-repeat", "scene:request-pending",
		"scene:needs-cast", "scene:draft", "scene:unpriced")
	for i, scene := range plan.Scenes {
		job := indexQuoteJobs(t, sceneQuoteView{Jobs: scene.Jobs}, "performance")["performance"]
		want := singles[i]
		if scene.Scene == "scene:00-repeat" {
			want.Action = "duplicate"
		}
		// Guidance can refer to the plan, and quote metadata is checked separately.
		want.Quote, want.ExpiresAt, want.Applicability = "", 0, ""
		want.Reason, want.Guidance, want.NextArgs = job.Reason, job.Guidance, job.NextArgs
		if !reflect.DeepEqual(job, want) {
			t.Errorf("%s job = %+v, want the single-scene result %+v", scene.Scene, job, want)
		}
	}
	assertRemainingCounts(t, plan, map[string]int{"reuse": 1, "record": 1, "duplicate": 1, "pending": 1, "blocked": 2, "unpriced": 1})
	assertRemainingSpend(t, f, plan, *singles[1].EstimateMicros, *singles[1].ReserveMicros, 1, false)

	onlyRepeat := readRemainingPlan(t, f.current, f.call(t, "00-repeat"))
	assertRemainingScenes(t, onlyRepeat, "scene:00-repeat")
	if job := indexQuoteJobs(t, sceneQuoteView{Jobs: onlyRepeat.Scenes[0].Jobs}, "performance")["performance"]; job.Action != "record" {
		t.Errorf("an exact request must be planned as new work when its earlier scene is outside the selection, got %+v", job)
	}
}

func Test_CUE_336_RemainingIncludesAllLayeredJobsAndKeepsWithinSceneDuplicates(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	bell := f.doc.Cues[2]
	bell.ID, bell.StartMS = "another-ring", nil
	f.doc.Cues = append(f.doc.Cues, bell)
	f.writeScene(t)
	host := newQuoteHost(t, f.root)
	single := readSceneQuote(t, f.current, host.call(t, "", "estimate", "01"))
	want := indexQuoteJobs(t, single, "performance", "tide", "ring", "door", "another-ring")
	if want["another-ring"].Action != "duplicate" || want["ring"].Action != "record" {
		t.Fatalf("fixture did not produce an exact duplicate within a scene: %+v", single)
	}
	plan := readRemainingPlan(t, f.current, host.call(t, "", "estimate", "--remaining"))
	assertRemainingScenes(t, plan, "scene:01")
	got := indexQuoteJobs(t, sceneQuoteView{Jobs: plan.Scenes[0].Jobs}, "performance", "tide", "ring", "door", "another-ring")
	for id, row := range want {
		if got[id].Action != row.Action || got[id].RequestDigest != row.RequestDigest {
			t.Errorf("layered plan action or request for %s = %+v, want %+v", id, got[id], row)
		}
	}
}

func Test_CUE_337_RemainingUsesAvailableBudgetAndRejectsUnheldCosts(t *testing.T) {
	f := newRemainingFixture(t)
	attempt, hold := f.leavePending(t, "01")
	f.add(t, "new-work", "pilot", "The gates are closed for the night.", false)
	f.add(t, "no-cast", "dispatcher", "We have not cast the dispatcher.", false)
	newJob := f.single(t, "new-work")
	f.host.assertIssued(t, newJob)
	estimate, reserve := *newJob.EstimateMicros, *newJob.ReserveMicros
	blocked := f.single(t, "no-cast")
	if blocked.Action != "blocked" || blocked.EstimateMicros == nil || *blocked.EstimateMicros == 0 || reserve <= estimate {
		t.Fatalf("fixture needs a priced blocker and a reserve above the new estimate: blocked %+v, new %+v", blocked, newJob)
	}
	for _, trial := range []struct {
		name      string
		available int64
		fits      bool
	}{
		{"one micro below reserve", reserve - 1, false},
		{"exactly the reserve", reserve, true},
	} {
		t.Run(trial.name, func(t *testing.T) {
			limit := hold + trial.available
			assertSpendBudget(t, f.host.call(t, "", "budget", "--set", strconv.FormatInt(limit, 10)), f.current,
				spendBudget{limit: limit, held: hold, available: trial.available, pending: 1})
			plan := readRemainingPlan(t, f.current, f.call(t))
			assertRemainingSpend(t, f, plan, estimate, reserve, 0, trial.fits)
		})
	}
	f.addUnpriced(t)
	if row := f.single(t, "unpriced"); row.Action != "unpriced" || row.EstimateMicros != nil || row.ReserveMicros != nil {
		t.Fatalf("fixture must contain an unpriced request: %+v", row)
	}
	t.Run("unpriced work with enough for known reserve", func(t *testing.T) {
		plan := readRemainingPlan(t, f.current, f.call(t))
		assertRemainingSpend(t, f, plan, estimate, reserve, 1, false)
	})

	// Public orders require a hold. Model a legacy unsettled cost by clearing
	// only the hold on the real attempt, as in the reservation preflight eval.
	db, err := sql.Open("sqlite", filepath.Join(f.root, ".cue", "catalog.sqlite"))
	requireOK(t, err)
	t.Cleanup(func() { db.Close() })
	update, err := db.Exec("UPDATE spend_attempts SET hold_micros = NULL WHERE ref = ? AND charge_micros IS NULL", attempt.Ref)
	requireOK(t, err)
	rows, err := update.RowsAffected()
	requireOK(t, err)
	if rows != 1 {
		t.Fatalf("legacy fixture must clear exactly one hold, changed %d", rows)
	}
	limit := hold + reserve
	assertSpendBudget(t, f.host.call(t, "", "budget"), f.current,
		spendBudget{limit: limit, available: limit, pending: 1, unreservedUnknowns: 1})
	plan := readRemainingPlan(t, f.current, f.call(t, "01", "new-work", "no-cast"))
	assertRemainingSpend(t, f, plan, estimate, reserve, 0, false)
}

func assertRemainingSpend(t *testing.T, f remainingFixture, plan remainingPlan, estimate, reserve int64, unpriced int, fits bool) {
	t.Helper()
	if plan.NewEstimate == nil || *plan.NewEstimate != estimate || plan.NewReserve == nil || *plan.NewReserve != reserve ||
		plan.UnpricedJobs == nil || *plan.UnpricedJobs != unpriced || plan.FitsBudget == nil || *plan.FitsBudget != fits {
		t.Errorf("plan totals or budget fit = %+v, want %d estimate, %d reserve, %d unpriced and fits=%t", plan, estimate, reserve, unpriced, fits)
	}
	standalone := f.host.call(t, "", "budget")
	assertLedgerSuccess(t, standalone, f.current)
	var budget, want map[string]int64
	requireOK(t, json.Unmarshal(plan.Budget, &budget))
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(standalone.body, &fields))
	delete(fields, "project")
	delete(fields, "revision")
	delete(fields, "next_args")
	body, err := json.Marshal(fields)
	requireOK(t, err)
	requireOK(t, json.Unmarshal(body, &want))
	if !maps.Equal(budget, want) {
		t.Errorf("plan budget = %v, want cue budget values %v", budget, want)
	}
}

func Test_CUE_338_RemainingGroupsBlockersByVoiceInProgramOrder(t *testing.T) {
	f := newRemainingFixture(t)
	f.add(t, "z-dispatch", "dispatcher", "One blocked request.", false)
	f.add(t, "b-reader", "reader", "A different voice is blocked.", false)
	f.add(t, "a-dispatch", "dispatcher", "Another blocked request.", false)
	f.add(t, "a-draft", "pilot", "This scene is a draft.", true)
	for _, id := range []string{"z-dispatch", "b-reader", "a-dispatch", "a-draft"} {
		if row := f.single(t, id); row.Action != "blocked" || strings.TrimSpace(row.Reason) == "" {
			t.Fatalf("fixture did not produce a blocker for %s: %+v", id, row)
		}
	}
	plan := readRemainingPlan(t, f.current, f.call(t, "a-draft", "a-dispatch", "b-reader", "z-dispatch"))
	want := [][]remainingJobRef{
		{{"scene:z-dispatch", "performance"}, {"scene:a-dispatch", "performance"}},
		{{"scene:b-reader", "performance"}},
		{{"scene:a-draft", "performance"}},
	}
	if len(plan.Blockers) != len(want) {
		t.Fatalf("blockers = %+v, want these groups in program order: %v", plan.Blockers, want)
	}
	reasons := make(map[string]bool)
	for i, block := range plan.Blockers {
		if !slices.Equal(block.Jobs, want[i]) || strings.TrimSpace(block.Reason) == "" || reasons[block.Reason] {
			t.Errorf("blocker %d = %+v, want a distinct reason and jobs %v", i, block, want[i])
		}
		reasons[block.Reason] = true
	}
}

func Test_CUE_339_RemainingRequiresNoCredentialsAndLeavesProjectUntouched(t *testing.T) {
	f := newRemainingFixture(t)
	f.retainOpening(t)
	f.add(t, "new-work", "pilot", "The launch is on the hard.", false)
	beforeBudget := f.host.call(t, "", "budget")
	beforeJobs := f.host.call(t, "", "jobs")
	beforeTree := snapshotTree(t, f.root)
	result := f.call(t)
	assertTree(t, f.root, beforeTree)
	plan := readRemainingPlan(t, f.current, result)
	assertRemainingScenes(t, plan, "scene:01", "scene:new-work")
	assertRemainingCounts(t, plan, map[string]int{"reuse": 1, "record": 1})
	for _, scene := range plan.Scenes {
		for _, row := range scene.Jobs {
			if row.Quote != "" || row.ExpiresAt != 0 {
				t.Errorf("remaining plan issued quote metadata for %s/%s: %+v", scene.Scene, row.Job, row)
			}
		}
	}
	// An available credential must not trigger live pricing or submission.
	withKey := *f.host
	withKey.openRouterKey = quoteEvalOpenRouterKey
	assertEquivalentWorkflowResults(t, result, withKey.call(t, "", "estimate", "--remaining"))
	assertTree(t, f.root, beforeTree)
	assertEquivalentWorkflowResults(t, beforeBudget, f.host.call(t, "", "budget"))
	assertEquivalentWorkflowResults(t, beforeJobs, f.host.call(t, "", "jobs"))
}

func Test_CUE_340_RemainingNextArgsPrioritizeRecordThenPendingThenNext(t *testing.T) {
	f := newRemainingFixture(t)
	firstPending, _ := f.leavePending(t, "01")
	f.add(t, "a-pending", "pilot", "The check was left for later.", false)
	f.leavePending(t, "a-pending")
	f.add(t, "z-first", "pilot", "The night run begins here.", false)
	f.add(t, "a-last", "pilot", "The night run ends here.", false)
	f.add(t, "blocked", "reader", "A reply with no reference.", false)
	caller := t.TempDir()
	for _, trial := range []struct {
		name         string
		scenes, next []string
	}{
		{"first recordable scene", []string{"a-last", "z-first", "01", "a-pending"}, []string{"estimate", "z-first"}},
		{"first pending job", []string{"a-pending", "01", "blocked"}, []string{"show", firstPending.Ref}},
		{"workflow fallback", []string{"blocked"}, []string{"next"}},
	} {
		t.Run(trial.name, func(t *testing.T) {
			plan := readRemainingPlan(t, f.current, f.call(t, trial.scenes...))
			args := plan.NextArgs
			if len(args) >= 2 && args[0] == "--project" {
				if args[1] != f.root {
					t.Errorf("next_args scoped to %q, want %q", args[1], f.root)
				}
				args = args[2:]
			}
			if len(args) == 2 && args[0] == "estimate" {
				args = []string{args[0], strings.TrimPrefix(args[1], "scene:")}
			}
			if !slices.Equal(args, trial.next) {
				t.Fatalf("next_args = %v, want %v", plan.NextArgs, trial.next)
			}
			assertLedgerSuccess(t, f.host.playback.reopen(t, caller, f.host.at, plan.NextArgs...), f.current)
		})
	}
}

func Test_CUE_341_RemainingDeduplicatesSelectorsAndRejectsAnInvalidPlanAtomically(t *testing.T) {
	f := newRemainingFixture(t)
	f.add(t, "z-middle", "pilot", "This scene is retired.", false)
	f.current = assertSceneWrite(t, f.current, f.host.call(t, "", "retire", "scene:z-middle",
		"--base", f.current.Revision, "--reason", "Remove the middle scene."))
	f.add(t, "00", "pilot", "This scene plays last.", false)
	for _, trial := range []struct{ bad, code string }{
		{"scene:unknown", "SCENE_NOT_FOUND"}, {"scene:z-middle", "SCENE_RETIRED"},
	} {
		t.Run(trial.code, func(t *testing.T) {
			single := f.host.call(t, "", "estimate", trial.bad)
			assertPlaybackFailure(t, single, trial.code)
			assertSceneErrorSubject(t, single, strings.TrimPrefix(trial.bad, "scene:"))
			before := snapshotTree(t, f.root)
			batch := f.call(t, "01", "00", trial.bad)
			assertTree(t, f.root, before)
			assertPlaybackFailure(t, batch, trial.code)
			assertEditorialFields(t, batch.body, single.body, "error")
			var body map[string]json.RawMessage
			requireOK(t, json.Unmarshal(batch.body, &body))
			for _, field := range []string{"scenes", "jobs", "counts", "blockers", "budget", "fits_budget", "new_estimate_micros", "new_reserve_micros", "unpriced_jobs"} {
				if _, found := body[field]; found {
					t.Errorf("rejected batch includes partial plan field %q: %s", field, batch.body)
				}
			}
		})
	}
	plan := readRemainingPlan(t, f.current, f.call(t, "00", "scene:01", "scene:00", "01", "01"))
	assertRemainingScenes(t, plan, "scene:01", "scene:00")
	assertRemainingCounts(t, plan, map[string]int{"record": 2})
}
