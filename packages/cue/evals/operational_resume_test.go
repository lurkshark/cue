package evals_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

type operationalNext struct {
	deliveryHandoffView
	Actor          string       `json:"actor"`
	Reason         string       `json:"reason"`
	OpenCategories []string     `json:"open_categories"`
	Learn          []string     `json:"learn"`
	Uncovered      reviewFrames `json:"uncovered"`
	Billing        struct {
		Budget json.RawMessage `json:"budget"`
		Jobs   []settlementJob `json:"jobs"`
	} `json:"billing"`
}

func Test_CUE_207_CompetingWorkKeepsTheDeliveryPlayable(t *testing.T) {
	relay := openRouterRelay(t)
	f := newProgramFixture(t, "integrated-scene@1")
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.take = f.scenes[0].take
	offline := newQuoteHost(t, f.root)
	offline.at = host.now
	fundSpendProject(t, offline, host.current)
	quoted := offline.call(t, "", "cast", "01", "answer", "Read softly from far across the harbor.")
	assertLedgerSuccess(t, quoted, host.current)
	var quote recordingQuoteJob
	requireOK(t, json.Unmarshal(quoted.body, &quote))
	job, hold := resumeOrder(t, offline, &host.current, quote, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	})
	if job.Status != "ready" || job.Take == "" {
		t.Fatalf("expected a playable audition with an outstanding bill, got %+v", job)
	}
	assertSubmitPlayback(t, offline, host.current, job.Take, voiceSampleDigest(relay))

	chosen := saveFrozenSelection(t, host)
	other := f.scenes[1].take
	report := bellIssue(other)
	report.ID = "continuity-choice"
	report.Recommendation = "regenerate"
	call := func(args ...string) commandResult { return host.call(t, args...) }
	editorial := fileEditorialIssue(t, reviewFixture{current: host.current, take: other}, call, report, "regenerate", true, true)
	assertLedgerSuccess(t, call(heardReviewArgs(host.take.Ref, host.take.Digest, "The opening phrase is clear.", 0, 700)...), host.current)

	f.current = host.current
	master := f.render(t, "render", "program")
	check := func(categories ...string) operationalNext {
		t.Helper()
		step := readOperationalNext(t, host.current, call("next"))
		assertHandoffMaster(t, step.Delivery, "", master.Digest, master.Manifest, false)
		playHandoffAction(t, host, step.Delivery.ListenArgs, master.Digest)
		for _, category := range categories {
			if !slices.Contains(step.OpenCategories, category) {
				t.Errorf("next must summarize the competing %s work, got %+v", category, step.OpenCategories)
			}
		}
		if !slices.ContainsFunc(step.Approvals, func(a approvalStatus) bool {
			return a.Target == "script:01" && a.State == "pending"
		}) {
			t.Error("the pending script decision disappeared from the handoff")
		}
		return step
	}

	step := check("editorial", "choice", "production", "approvals")
	if !resumeTargets(step.NextArgs, job.Ref, "charge", "sync-cost", "jobs", "show") &&
		!(slices.Contains(step.NextArgs, "sync-cost") && slices.Contains(step.NextArgs, "--pending")) {
		t.Errorf("unsettled billing must lead before an editorial choice, got %q", step.NextArgs)
	}
	assertResumeExposure(t, step, job, hold)
	assertResumeHelp(t, host, step.Learn, "charge", "budget", "sync-cost", "jobs")
	assertLedgerSuccess(t, call(manualChargeArgs(job.Ref, 431)...), host.current)
	assertSettlementBudget(t, offline, host.current, 431, 0, 0, 0)

	step = check("choice", "production", "approvals")
	if !resumeTargets(step.NextArgs, editorial.ID, "issues", "history", "decide") || step.Actor != "producer" {
		t.Errorf("producer authority must lead before local options and listening, got actor %q and %q", step.Actor, step.NextArgs)
	} else if slices.Contains(step.NextArgs, "issues") {
		got := readEditorialIssue(t, host.current, call(step.NextArgs...))
		if got.IssueVersion != editorial.IssueVersion || got.Scene != editorial.Scene {
			t.Errorf("editorial action opened the wrong issue version: %+v", got)
		}
	}
	editorial = host.choose(t, editorial, "accept", "producer", "delegated")

	step = check("production", "approvals")
	accepted := false
	// Choice and verification have equal priority. Either may come first.
	if resumeTargets(step.NextArgs, other.Ref, "listen", "review") {
		assertResumeVerification(t, host, step, other)
		resolveResumeAcceptance(t, host, editorial, other)
		accepted = true
		step = check("production", "approvals")
	}
	listing := slices.Contains(step.NextArgs, "proposals")
	if !listing &&
		!slices.ContainsFunc(chosen.options, func(option frozenSummary) bool {
			return resumeTargets(step.NextArgs, option.ID, "show", "listen")
		}) {
		t.Errorf("an applicable comparison must lead before production and approval, got %q", step.NextArgs)
	} else if listing {
		assertProposalCount(t, call(step.NextArgs...), host.current, len(chosen.options))
	} else {
		assertLedgerSuccess(t, call(step.NextArgs...), host.current)
	}

	host.applyChoice(t, chosen.options[1])
	edit := host.currentEdit(t)
	step = readOperationalNext(t, host.current, call("next"))
	assertHandoffMaster(t, step.Delivery, "", master.Digest, master.Manifest, true)
	playHandoffAction(t, host, step.Delivery.ListenArgs, master.Digest)
	if resumeTargets(step.NextArgs, other.Ref, "listen", "review") {
		assertResumeVerification(t, host, step, other)
		resolveResumeAcceptance(t, host, editorial, other)
		accepted = true
		step = readOperationalNext(t, host.current, call("next"))
	}
	if !resumeTargets(step.NextArgs, edit.Ref, "listen", "review") {
		t.Errorf("committed repair verification must lead before routine listening or approval, got %q", step.NextArgs)
	} else {
		result := call(step.NextArgs...)
		assertLedgerSuccess(t, result, host.current)
		var audio listenView
		requireOK(t, json.Unmarshal(result.body, &audio))
		if audio.Digest != edit.Digest || audio.SourceSampleRate != 48000 ||
			audio.StartFrame > 200*mixFramesPerMS || audio.EndFrame < 260*mixFramesPerMS {
			t.Errorf("recheck must open the current edit at the affected frames, got %+v", audio)
		}
	}
	issue := host.issue(t, chosen.chosenIssue.ID)
	assertLedgerSuccess(t, call(verifyIssueArgs(issue, "pass", edit.Ref, analysisSpan{180, 340},
		"The interruption leaves enough room for the reply.")...), host.current)
	if !accepted {
		step = readOperationalNext(t, host.current, call("next"))
		if !resumeTargets(step.NextArgs, other.Ref, "listen", "review") {
			t.Errorf("the remaining acceptance recheck must lead before routine listening, got %q", step.NextArgs)
		}
		resolveResumeAcceptance(t, host, editorial, other)
	}
	step = readOperationalNext(t, host.current, call("next"))
	if !slices.Contains(step.NextArgs, "review") ||
		!slices.ContainsFunc([]string{edit.Ref, host.take.Ref, other.Ref, f.scenes[2].take.Ref}, func(ref string) bool {
			return slices.Contains(step.NextArgs, ref)
		}) {
		t.Errorf("incomplete scene listening must lead before script approvals, got %q", step.NextArgs)
	}
	playHandoffAction(t, host, step.Delivery.ListenArgs, master.Digest)
	t.Logf("three saved choices, delivery %s (%d frames), audition hold %d settled to 431 micros",
		master.Digest, master.Manifest.Frames, hold)
}

func Test_CUE_208_ColdResumeKeepsRetiredWorkAndBillingIndependent(t *testing.T) {
	relay := openRouterRelay(t)
	f := newWireScene(t, "integrated-scene@1")
	host := &stagePerformanceFixture{immutableClipFixture: immutableClipFixture{
		root: f.root, current: f.current, playbackFixture: newClipPlayback(t),
	}}
	f.host.at = host.now
	call := func(args ...string) commandResult { return host.call(t, args...) }
	caller := t.TempDir()
	initProject(t, caller)
	replayArgs := func(args ...string) commandResult { return host.reopen(t, caller, host.now, args...) }
	write := func(id string, doc sceneDocument, flags ...string) {
		t.Helper()
		args := append([]string{"import", "scene", sceneInput(t, doc), "--id", id}, flags...)
		host.current = assertSceneWrite(t, host.current, call(args...))
	}
	membership := func(action, id string) {
		t.Helper()
		host.current = assertSceneWrite(t, host.current, call(action, "scene:"+id,
			"--base", host.current.Revision, "--reason", "Adjust the current rehearsal roster."))
	}
	status := func(args ...string) commandResult {
		t.Helper()
		result := call(append([]string{"status"}, args...)...)
		assertLedgerSuccess(t, result, host.current)
		return result
	}

	write("01", f.doc, "--base", host.current.Revision)
	const unfinished = "late-watch"
	draft := f.doc
	draft.Cues = slices.Clone(f.doc.Cues)
	draft.Draft, draft.Title, draft.Cues[1].Voice = true, "The Late Watch", ""
	write(unfinished, draft)
	casting := readOperationalNext(t, host.current, call("next"))
	if !resumeTargets(casting.NextArgs, "scene:"+unfinished, "export", "context") {
		t.Errorf("a partially cast scene must lead to its working script, got %q", casting.NextArgs)
	}
	partialStatus := status(unfinished)
	assertWorkflowGuidance(t, partialStatus.body, `(?i)(cast|voice)`)
	draftContext := resumeContext(t, host, unfinished, "import scene")
	var missing struct {
		Inputs []string `json:"missing_inputs"`
	}
	requireOK(t, json.Unmarshal(draftContext.body, &missing))
	if !slices.ContainsFunc(missing.Inputs, func(input string) bool {
		return strings.Contains(input, "opening") && strings.Contains(strings.ToLower(input), "voice")
	}) {
		t.Errorf("partially cast context must identify the missing voice for the opening cue, got %q", missing.Inputs)
	}
	membership("retire", unfinished)
	assertResumeRoster(t, status(), []string{"scene:01"}, []string{"scene:" + unfinished})
	if next := readOperationalNext(t, host.current, call("next")); resumeTargets(next.NextArgs, "scene:"+unfinished) {
		t.Errorf("retired draft still leads the handoff: %q", next.NextArgs)
	}

	for i, voice := range []string{"pilot", "dispatcher"} {
		f.current = host.current
		f.permit(t, voice, (2+i)*reelRate, int16(2400+i*500))
		host.current = f.current
	}
	pcm := listenStereoSamples(43*reelRate + 1)
	path := programWAV(t, pcm)
	var first recordingView
	host.current, first = importRecording(t, host.current, path, "01", "performance", "late-watch-opening", "--project", f.root)
	requireOK(t, os.Remove(path))
	assertLedgerSuccess(t, call(heardReviewArgs(first.Ref, first.Digest, "Heard the first complete line and its pause.", 0, 22_000)...), host.current)
	const gap = 22 * reelRate
	listening := readOperationalNext(t, host.current, call("next"))
	assertResumeHelp(t, host, listening.Learn, "review", "listen")
	if listening.Uncovered != (reviewFrames{StartFrame: gap, EndFrame: first.Frames}) ||
		!resumeTargets(listening.NextArgs, first.Ref, "review") {
		t.Errorf("resume must target the first uncovered interval of %s, got %+v and %q", first.Ref, listening.Uncovered, listening.NextArgs)
	} else {
		read := replayArgs(listening.NextArgs...)
		page := readReviewPage(t, host.current, first, read)
		if page.StartFrame > gap || page.EndFrame <= gap || page.SourceSampleRate != reelRate {
			t.Errorf("resume page misses frame %d on the source clock: %+v", gap, page)
		}
	}
	assertReviewCoverageFields(t, status("01").body, first, "partial", gap)
	sceneContext := resumeContext(t, host, "01", "review")
	resumeContextCoverage(t, sceneContext, first, gap)
	captured := host.current

	// Reexecute the original argv after an intervening commit, from an unrelated
	// caller. An unguarded read returning the new content revision fails here.
	const charged = "crossing"
	second := f.doc
	second.Title, second.Beat = "The Crossing", "A second call breaks the silence"
	second.Cues = slices.Clone(second.Cues)
	second.Cues[1].Text = "A different voice carries over the water tonight."
	write(charged, second)
	if resumeTargets(listening.NextArgs, first.Ref, "review") {
		replay := replayArgs(listening.NextArgs...)
		if replay.status == 0 {
			if replay.projectIdentity != captured {
				t.Errorf("suggested read silently moved from %s to %s", captured.Revision, replay.Revision)
			} else {
				readReviewPage(t, captured, first, replay)
			}
		} else {
			assertLedgerRejection(t, replay)
			if replay.Error.Code == "USAGE" || replay.Error.Code == "NO_PROJECT" {
				t.Errorf("replay did not diagnose a revision conflict: %s", replay.body)
			}
			assertWorkflowGuidance(t, replay.body, `(?i)revision|stale|conflict`)
		}
	}

	fundSpendProject(t, f.host, host.current)
	estimate := readSceneQuote(t, host.current, call("estimate", charged))
	quote := indexQuoteJobs(t, estimate, "performance")["performance"]
	job, hold := resumeOrder(t, f.host, &host.current, quote, func() (*http.Response, error) {
		response := openRouterAudioResponse(relay, "")
		requireOK(t, response.Body.Close())
		response.Body = io.NopCloser(io.MultiReader(bytes.NewReader(relay), openRouterInterruptedReader{}))
		return response, nil
	})
	if job.Status != "uncertain" {
		t.Fatalf("fixture needs an interrupted performance, got %+v", job)
	}
	interrupted := readOperationalNext(t, host.current, call("next"))
	assertResumeExposure(t, interrupted, job, hold)
	if !resumeTargets(interrupted.NextArgs, job.Ref, "recover", "show", "charge") {
		t.Errorf("interrupted recording must lead to recovery or reconciliation of %s, got %q", job.Ref, interrupted.NextArgs)
	}
	assertInterruptedRecoveryRefused(t, call("recover", job.Ref), job.Ref)
	for _, result := range []commandResult{status(), resumeContext(t, host, charged, "recover")} {
		var cost operationalNext
		requireOK(t, json.Unmarshal(result.body, &cost))
		assertResumeExposure(t, cost, job, hold)
	}
	membership("retire", charged)
	assertResumeRoster(t, status(), []string{"scene:01"}, []string{"scene:" + unfinished, "scene:" + charged})
	retired := readOperationalNext(t, host.current, call("next"))
	assertResumeExposure(t, retired, job, hold)
	if resumeTargets(retired.NextArgs, job.Ref, "recover", "poll", "submit") ||
		resumeTargets(retired.NextArgs, "scene:"+charged, "import", "check", "context", "export") {
		t.Errorf("retired performance became the production task: %q", retired.NextArgs)
	}
	if !resumeTargets(retired.NextArgs, job.Ref, "charge", "show", "sync-cost") &&
		!slices.Contains(retired.NextArgs, "jobs") &&
		!(slices.Contains(retired.NextArgs, "sync-cost") && slices.Contains(retired.NextArgs, "--pending")) {
		t.Errorf("the retired scene's outstanding bill must lead to reconciliation, got %q", retired.NextArgs)
	}

	membership("restore", unfinished)
	if restored := status(unfinished); !reflect.DeepEqual(
		editorialField[[]string](t, restored.body, "blockers"), editorialField[[]string](t, partialStatus.body, "blockers")) {
		t.Errorf("restoring an unfinished scene lost its casting blockers: %s", restored.body)
	}
	if scene := showBookScene(t, host.current, "scene:"+unfinished, "--project", f.root); !reflect.DeepEqual(scene.sceneDocument, draft) {
		t.Errorf("restored draft differs from its saved document: %+v", scene.sceneDocument)
	}
	membership("retire", unfinished)
	membership("restore", charged)
	assertResumeRoster(t, status(), []string{"scene:01", "scene:" + charged}, []string{"scene:" + unfinished})
	assertResumeExposure(t, readOperationalNext(t, host.current, call("next")), job, hold)
	restoredJob := readSubmitJob(t, call("show", job.Ref), host.current)
	assertSameReservation(t, restoredJob, job)

	// A local performance lets the production proceed while the bill stays open.
	var take recordingView
	host.current, take = importRecording(t, host.current, programWAV(t, listenStereoSamples(2*reelRate+3)),
		charged, "performance", "crossing-local", "--project", f.root)
	assertLedgerSuccess(t, call(heardReviewArgs(take.Ref, take.Digest, "The crossing call begins clearly.", 0, 900)...), host.current)
	program := programFixture{immutableClipFixture: host.immutableClipFixture}
	original := program.render(t, "render", "program")
	self := readOperationalNext(t, host.current, call("next"))
	assertHandoffMaster(t, self.Delivery, "", original.Digest, original.Manifest, false)
	playHandoffAction(t, host, self.Delivery.ListenArgs, original.Digest)

	membership("retire", charged)
	retiredStatus := status()
	assertResumeRoster(t, retiredStatus, []string{first.Scene}, []string{"scene:" + unfinished, take.Scene})
	if approvals := editorialField[[]approvalStatus](t, retiredStatus.body, "approvals"); slices.ContainsFunc(approvals, func(a approvalStatus) bool {
		return a.Target == take.Ref || a.Target == "script:"+charged || a.Target == take.Scene
	}) {
		t.Error("status still asks for approvals on a retired chapter")
	}
	stale := readOperationalNext(t, host.current, call("next"))
	assertResumeExposure(t, stale, job, hold)
	assertHandoffMaster(t, stale.Delivery, self.Delivery.Ref, original.Digest, original.Manifest, true)
	if !slices.ContainsFunc(stale.Delivery.AffectedChapters, func(c handoffChapter) bool {
		return c.Scene == take.Scene && strings.TrimSpace(c.Reason) != ""
	}) {
		t.Errorf("stale delivery must identify its removed chapter, got %+v", stale.Delivery.AffectedChapters)
	}
	playHandoffAction(t, host, stale.Delivery.ListenArgs, original.Digest)

	program.current = host.current
	revised := program.render(t, "render", "program")
	if len(original.Manifest.Chapters) != 2 || original.Manifest.Frames != first.Frames+take.Frames ||
		len(revised.Manifest.Chapters) != 1 || revised.Manifest.Chapters[0].Scene != first.Scene ||
		revised.Manifest.Frames != first.Frames || revised.Digest == original.Digest {
		t.Fatalf("revised delivery must reflect the active roster, got original %+v and revised %+v", original.Manifest, revised.Manifest)
	}
	current := readDeliveryHandoff(t, host.current, status())
	assertHandoffMaster(t, current.Delivery, "", revised.Digest, revised.Manifest, false)
	playHandoffAction(t, host, current.Delivery.ListenArgs, revised.Digest)
	playHandoffAction(t, host, stale.Delivery.ListenArgs, original.Digest)

	membership("restore", charged)
	assertResumeRoster(t, status(), []string{first.Scene, take.Scene}, []string{"scene:" + unfinished})
	assertReviewCoverageFields(t, status(charged).body, take, "partial", 900*reelRate/1000)
	if latest := readOperationalNext(t, host.current, call("next")); latest.Delivery.Stale == nil || !*latest.Delivery.Stale {
		t.Errorf("restoring a chapter must also mark the shorter delivery stale: %+v", latest.Delivery)
	}
	assertSettlementBudget(t, f.host, host.current, 0, hold, 1, 0)
	t.Logf("reopened program %s (%d frames), revised %s (%d frames), outstanding hold %d micros",
		original.Digest, original.Manifest.Frames, revised.Digest, revised.Manifest.Frames, hold)
}

func Test_CUE_208_ObsoletePreviewsAndMissingAudioOfferLocalRecovery(t *testing.T) {
	f := newFrozenSelection(t)
	active := readOperationalNext(t, f.current, f.call(t, "next"))
	if !slices.Contains(active.NextArgs, "proposals") &&
		!slices.ContainsFunc(f.options, func(option frozenSummary) bool {
			return resumeTargets(active.NextArgs, option.ID, "show", "listen")
		}) {
		t.Errorf("the comparison must be actionable before expiry, got %q", active.NextArgs)
	}

	f.now = time.UnixMilli(f.options[0].ExpiresAt)
	expired := readFrozenChoice(t, f.call(t, "show", f.options[0].ID), f.current)
	if expired.Applicability != "expired" {
		t.Fatalf("fixture needs an expired comparison, got %+v", expired)
	}
	recovery := f.call(t, "next")
	step := readOperationalNext(t, f.current, recovery)
	assertWorkflowGuidance(t, recovery.body, `(?i)(fresh|new|rerun|rebuild|recreate).*(audition|comparison|preview)|(expired|obsolete).*(run|propos)`)
	if slices.Contains(step.NextArgs, "proposals") ||
		slices.ContainsFunc(f.options, func(option frozenSummary) bool { return slices.Contains(step.NextArgs, option.ID) }) {
		t.Errorf("expired comparison still presented as the action to continue production: %q", step.NextArgs)
	}

	asset := storedRecording(t, f.root, pcm16WAV(reelRate, 2, f.pcm))
	parked := asset + ".offline"
	requireOK(t, os.Rename(asset, parked))
	t.Cleanup(func() { requireOK(t, os.Rename(parked, asset)) })
	missing := f.call(t, "next")
	step = readOperationalNext(t, f.current, missing)
	assertWorkflowGuidance(t, missing.body, `(?i)(restore|recover|replace|reimport|import)`)
	assertWorkflowGuidance(t, missing.body, regexp.QuoteMeta(f.take.Ref))
	if resumeTargets(step.NextArgs, f.take.Ref, "listen", "review") || slices.Contains(step.NextArgs, "apply") {
		t.Errorf("missing exact evidence cannot be listened to or applied: %q", step.NextArgs)
	}
	assertShownRecording(t, f.call(t, "show", f.take.Ref), f.take)
	assertNoSpendJobs(t, f.call(t, "jobs"), f.current)
}

func Test_CUE_208_ResumeHelpExamplesRunFromAnotherDirectory(t *testing.T) {
	f := newStagePerformance(t)
	absent := filepath.Join(t.TempDir(), "absent")
	help := f.call(t, "--project", absent, "help", "next")
	assertEquivalentWorkflowResults(t, help, f.call(t, "--project", absent, "next", "--help"))
	if help.status != 0 {
		t.Fatalf("help next must run outside any project: %s", help.body)
	}
	for _, topic := range []string{"status", "context", "review"} {
		assertWorkflowGuidance(t, help.body, `\b`+topic+`\b`)
	}
	for _, subject := range []string{`(?i)billing|charge`, `(?i)producer|authority`, `(?i)revision|conflict`} {
		assertWorkflowGuidance(t, help.body, subject)
	}

	for _, args := range [][]string{{"next"}, {"status", "01"}, {"context", "01"}} {
		topic := args[0]
		entry := f.call(t, "help", topic)
		examples := editorialField[[]string](t, entry.body, "examples")
		want := strings.Join(args, " ")
		if !slices.ContainsFunc(examples, func(example string) bool {
			return strings.HasSuffix(example, " "+want)
		}) {
			t.Errorf("help %s did not provide a concrete %q example: %q", topic, want, examples)
		}
		assertLedgerSuccess(t, f.call(t, args...), f.current)
	}
}

func readOperationalNext(t *testing.T, current projectIdentity, result commandResult) operationalNext {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var step operationalNext
	requireOK(t, json.Unmarshal(result.body, &step))
	if len(step.NextArgs) == 0 || strings.TrimSpace(step.Actor) == "" || strings.TrimSpace(step.Reason) == "" {
		t.Errorf("next needs one action, an actor and a rationale, got %q, %q, %q (stage %q)",
			step.NextArgs, step.Actor, step.Reason, result.Stage)
	}
	assertResumeDoesNotOfferPurchase(t, step.NextArgs)
	return step
}

func resumeTargets(args []string, target string, commands ...string) bool {
	if len(commands) != 0 && !slices.ContainsFunc(commands, func(command string) bool { return slices.Contains(args, command) }) {
		return false
	}
	bare, _ := strings.CutPrefix(target, "scene:")
	return slices.Contains(args, target) || slices.Contains(args, bare) || slices.Contains(args, "issue:"+target)
}

func assertResumeDoesNotOfferPurchase(t *testing.T, args []string) {
	t.Helper()
	if slices.Contains(args, "submit") || slices.Contains(args, "grant") {
		t.Errorf("resume offered a purchase or purchase authorization as its action: %q", args)
	}
}

func resumeOrder(t *testing.T, host *quoteHost, current *projectIdentity, quote recordingQuoteJob,
	response func() (*http.Response, error)) (submitJobView, int64) {
	t.Helper()
	grant := grantOpenRouterQuote(t, host, *current, quote, host.at.Add(30*time.Minute))
	calls := 0
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" ||
			req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey {
			t.Fatal("offline transport expected an authenticated speech POST")
		}
		return response()
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", (reservationOrder{quote, grant}).args()...)
	if calls != 1 {
		t.Fatalf("expected exactly one simulated speech request, got %d: %s", calls, result.body)
	}
	if result.status == 0 {
		assertInterviewSuccess(t, result, current.Project)
		*current = result.projectIdentity
	} else {
		assertPlaybackFailure(t, result, "OPENROUTER_INTERRUPTED")
	}
	for _, row := range settlementJobs(t, host, *current, 1) {
		assertUnsettledCharge(t, row, grant.ReserveMicros)
		return row.submitJobView, grant.ReserveMicros
	}
	t.Fatal("the simulated order did not leave a durable job")
	return submitJobView{}, 0
}

func assertResumeExposure(t *testing.T, step operationalNext, job submitJobView, hold int64) {
	t.Helper()
	if len(step.Billing.Jobs) != 1 || step.Billing.Jobs[0].Ref != job.Ref ||
		step.Billing.Jobs[0].RequestDigest != job.RequestDigest || step.Billing.Jobs[0].Status != job.Status {
		t.Errorf("next must show the outstanding job %s with its original request and status, got %+v", job.Ref, step.Billing.Jobs)
	} else {
		assertUnsettledCharge(t, step.Billing.Jobs[0], hold)
	}
	if len(step.Billing.Budget) == 0 {
		t.Error("next must show the project's exposure and available balance")
	} else {
		for field, want := range map[string]int64{"held_micros": hold, "pending": 1, "available_micros": spendFunds - hold} {
			if got := editorialField[int64](t, step.Billing.Budget, field); got != want {
				t.Errorf("billing %s = %d, want %d", field, got, want)
			}
		}
	}
}

func assertResumeVerification(t *testing.T, host *stagePerformanceFixture, step operationalNext, take recordingView) {
	t.Helper()
	result := host.call(t, step.NextArgs...)
	assertLedgerSuccess(t, result, host.current)
	var audio listenView
	requireOK(t, json.Unmarshal(result.body, &audio))
	if audio.Digest != take.Digest || audio.SourceSampleRate != take.SampleRate ||
		audio.StartFrame > 853*take.SampleRate/1000 || audio.EndFrame != take.Frames {
		t.Errorf("acceptance must recheck the cited original passage, got %+v", audio)
	}
}

func resolveResumeAcceptance(t *testing.T, host *stagePerformanceFixture, issue editorialIssue, take recordingView) {
	t.Helper()
	assertLedgerSuccess(t, host.call(t, verifyIssueArgs(issue, "pass", take.Ref, issue.analysisSpan,
		"The reply remains intelligible through the bell.")...), host.current)
}

func resumeContext(t *testing.T, host *stagePerformanceFixture, id, topic string) commandResult {
	t.Helper()
	result := host.call(t, "context", id)
	assertLedgerSuccess(t, result, host.current)
	if ref := editorialField[string](t, result.body, "ref"); ref != "scene:"+id {
		t.Errorf("context targeted %s, want scene:%s", ref, id)
	}
	var learn struct{ Learn []string }
	requireOK(t, json.Unmarshal(result.body, &learn))
	assertResumeHelp(t, host, learn.Learn, topic)
	return result
}

func assertResumeHelp(t *testing.T, host *stagePerformanceFixture, learn []string, topics ...string) {
	t.Helper()
	for _, topic := range topics {
		if slices.Contains(learn, topic) || slices.Contains(learn, "cue help "+topic) {
			if help := host.call(t, append([]string{"help"}, strings.Fields(topic)...)...); help.status != 0 {
				t.Errorf("targeted help %q did not open: %s", topic, help.body)
			}
			return
		}
	}
	t.Errorf("resume needs a targeted help topic from %q, got %q", topics, learn)
}

func resumeContextCoverage(t *testing.T, result commandResult, take recordingView, covered int) {
	t.Helper()
	type clockedCoverage struct {
		reviewCoverage
		SourceSampleRate int    `json:"source_sample_rate"`
		Clock            string `json:"clock"`
	}
	var context struct {
		Review    []clockedCoverage `json:"review"`
		Approvals []approvalStatus  `json:"approvals"`
	}
	requireOK(t, json.Unmarshal(result.body, &context))
	if !slices.ContainsFunc(context.Review, func(r clockedCoverage) bool {
		return r.Ref == take.Ref && r.Digest == take.Digest && r.Stage == "raw" &&
			r.Clock == "source" && r.SourceSampleRate == take.SampleRate &&
			r.CoveredFrames != nil && *r.CoveredFrames == covered && r.TotalFrames == take.Frames
	}) {
		t.Errorf("context must show raw source-clock coverage for %s, got %+v", take.Ref, context.Review)
	}
	if !slices.ContainsFunc(context.Approvals, func(a approvalStatus) bool {
		return a.Target == take.Ref && a.State == "pending"
	}) {
		t.Errorf("context must keep the recording decision visible, got %+v", context.Approvals)
	}
}

func assertResumeRoster(t *testing.T, result commandResult, active, retired []string) {
	t.Helper()
	type scene struct {
		Ref    string
		Review []reviewCoverage
	}
	for _, group := range []struct {
		field string
		want  []string
	}{{"scenes", active}, {"retired_scenes", retired}} {
		got := editorialField[[]scene](t, result.body, group.field)
		var refs []string
		for _, entry := range got {
			refs = append(refs, entry.Ref)
			if group.field == "retired_scenes" && len(entry.Review) != 0 {
				t.Errorf("retired scene %s still lists active review work: %+v", entry.Ref, entry.Review)
			}
		}
		if !slices.Equal(refs, group.want) {
			t.Errorf("%s = %q, want %q", group.field, refs, group.want)
		}
	}
}
