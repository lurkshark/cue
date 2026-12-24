package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type handoffChapter struct {
	Scene  string `json:"scene"`
	Reason string `json:"reason"`
}

type handoffDelivery struct {
	programArtifact
	InputRevision    string           `json:"input_revision"`
	DurationMS       int              `json:"duration_ms"`
	Stale            *bool            `json:"stale"`
	AffectedChapters []handoffChapter `json:"affected_chapters"`
	ListenArgs       []string         `json:"listen_args"`
}

type deliveryHandoffView struct {
	issueHandoff
	Delivery           handoffDelivery `json:"delivery"`
	DeliveryDiagnostic *struct {
		Code    string `json:"code"`
		Subject string `json:"subject"`
		Hint    string `json:"hint"`
	} `json:"delivery_diagnostic"`
	Approvals          []approvalStatus    `json:"approvals"`
	ReusableRecordings []listedPerformance `json:"reusable_recordings"`
	Review             []reviewCoverage    `json:"review"`
}

func Test_CUE_141_PlayableMasterLeadsWithPendingScriptsAndEditorialWork(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	first := f.scenes[0].take
	chosen := host.choose(t, host.fileIssue(t, first, "shorten-noise", 220, 250), "edit", "agent", "delegated")
	host.commit(t, "delivery-repair", stagedScene+stagedLinkedRepair(chosen.ID))
	edit := host.currentEdit(t)
	chosen = host.issue(t, chosen.ID)
	window := analysisSpan{190, 240}
	assertLedgerSuccess(t, host.call(t, verifyIssueArgs(chosen, "pass", edit.Ref, window,
		"The reply is clear through both joins.")...), host.current)
	open := host.fileIssue(t, f.scenes[2].take, "check-ending", 720, 840)

	const saved = "quiet-opening"
	assertLedgerSuccess(t, host.call(t, "takes", first.Scene, "--keep", saved, "current",
		"--reason", "Preserve the opening for comparison."), host.current)
	f.current = host.current
	rendered := f.render(t, "render", "program")
	assertDeliveryHistory(t, f)
	priorProgram := f.call(t, "show", "program")

	for _, verb := range []string{"next", "status"} {
		t.Run(verb, func(t *testing.T) {
			before := snapshotTree(t, f.root)
			view := readDeliveryHandoff(t, f.current, f.call(t, verb))
			assertTree(t, f.root, before)
			assertHandoffMaster(t, view.Delivery, "", rendered.Digest, rendered.Manifest, false)
			for _, chapter := range f.scenes {
				target := "script:" + chapter.id
				if !slices.ContainsFunc(view.Approvals, func(a approvalStatus) bool {
					return a.Target == target && a.State == "pending"
				}) {
					t.Errorf("%s must retain pending decision %s", verb, target)
				}
			}
			if !slices.ContainsFunc(view.OpenIssues, func(i issueReceipt) bool {
				return i.ID == open.ID && i.Scene == open.Scene && i.Recommendation == open.Recommendation
			}) {
				t.Errorf("%s did not retain the open issue and its recommended remedy", verb)
			}
			if !slices.ContainsFunc(view.IssueOutcomes, func(i issueOutcome) bool {
				v := i.Verification
				return i.ID == chosen.ID && v.Ref == edit.Ref && v.AudioSHA256 == edit.Digest &&
					v.Stage == edit.Stage && v.Outcome == "pass" && v.analysisSpan == window
			}) {
				t.Errorf("%s did not retain the passing check on the committed edit", verb)
			}
			if !slices.ContainsFunc(view.ReusableRecordings, func(r listedPerformance) bool {
				return r.Take == first.Ref && r.Digest == first.Digest && r.Available != nil && *r.Available &&
					slices.ContainsFunc(r.Names, func(n performanceName) bool { return n.Name == saved })
			}) {
				t.Errorf("%s did not identify the intact named recording for reuse", verb)
			}
			playHandoffAction(t, host, view.Delivery.ListenArgs, rendered.Digest)
			if verb == "next" {
				playHandoffAction(t, host, view.NextArgs, rendered.Digest)
			}
		})
	}
	assertEquivalentWorkflowResults(t, priorProgram, f.call(t, "show", "program"))
	assertDeliveryHistory(t, f)
}

func Test_CUE_141_StaleDeliverySurvivesAnEditAndDamagedMasterOffersRecovery(t *testing.T) {
	f := newApprovedDeliveryFixture(t)
	firstRender := f.render(t, "render", "program")
	first := publishDelivery(t, f, firstRender.Ref)
	latestRender := f.render(t, "render", "program", "--gain-db", "-4")
	latest := publishDelivery(t, f, latestRender.Ref)
	master := f.exportArtifact(t, latestRender.programArtifact)
	if latest.Digest == first.Digest {
		t.Fatal("the fallback fixture needs two distinct retained WAVs")
	}
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	t.Run("damaged current master", func(t *testing.T) {
		beforeProgram := f.call(t, "show", "program")
		restore := damageRetainedRecording(t, f.root, master)
		defer restore()
		before := snapshotTree(t, f.root)
		recovery := readDeliveryHandoff(t, f.current, f.call(t, "next"))
		assertTree(t, f.root, before)
		diagnostic := recovery.DeliveryDiagnostic
		if diagnostic == nil || diagnostic.Subject != latest.Ref || diagnostic.Code == "" || strings.TrimSpace(diagnostic.Hint) == "" {
			t.Fatalf("expected a diagnosed failure for %s and recovery guidance, got %+v", latest.Ref, recovery)
		}
		if recovery.Delivery.Digest != "" {
			assertHandoffMaster(t, recovery.Delivery, first.Ref, first.Digest, firstRender.Manifest, false)
			playHandoffAction(t, host, recovery.Delivery.ListenArgs, first.Digest)
		} else if args := deliveryActionArgs(recovery.NextArgs); len(args) < 2 || args[0] != "render" || args[1] != "program" {
			t.Errorf("expected an intact alternative or an explicit program rebuild action, got %q", recovery.NextArgs)
		}
		assertEquivalentWorkflowResults(t, beforeProgram, f.call(t, "show", "program"))
		assertDeliveryHistory(t, f, first.Ref, latest.Ref)
	})

	host.commit(t, "edit-one-chapter", stagedScene+`scene.line("answer").set_text("The lighthouse is still lit.")`)
	f.current = host.current
	priorProgram := f.call(t, "show", "program")
	before := snapshotTree(t, f.root)
	stale := readDeliveryHandoff(t, f.current, f.call(t, "next"))
	assertTree(t, f.root, before)
	assertHandoffMaster(t, stale.Delivery, latest.Ref, latest.Digest, latestRender.Manifest, true)
	if chapters := stale.Delivery.AffectedChapters; len(chapters) != 1 ||
		chapters[0].Scene != "scene:01" || strings.TrimSpace(chapters[0].Reason) == "" {
		t.Errorf("expected a reason for the changed opening chapter only, got %+v", chapters)
	}
	playHandoffAction(t, host, stale.Delivery.ListenArgs, latest.Digest)
	assertEquivalentWorkflowResults(t, priorProgram, f.call(t, "show", "program"))
	assertDeliveryHistory(t, f, first.Ref, latest.Ref)
}

func readDeliveryHandoff(t *testing.T, current projectIdentity, result commandResult) deliveryHandoffView {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var view deliveryHandoffView
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertHandoffMaster(t *testing.T, got handoffDelivery, ref, digest string, manifest programManifest, stale bool) {
	t.Helper()
	if !strings.HasPrefix(got.Ref, "delivery:") || (ref != "" && got.Ref != ref) || got.Digest != digest ||
		got.InputRevision != manifest.InputRevision || got.DurationMS != manifest.DurationMS ||
		got.Stale == nil || *got.Stale != stale {
		t.Fatalf("handoff must identify playable master %q (%s), revision %s, %d ms, stale=%t, got %+v",
			ref, digest, manifest.InputRevision, manifest.DurationMS, stale, got)
	}
}

func deliveryActionArgs(args []string) []string {
	if len(args) >= 2 && args[0] == "--project" {
		return args[2:]
	}
	return args
}

func playHandoffAction(t *testing.T, host *stagePerformanceFixture, args []string, digest string) {
	t.Helper()
	command := deliveryActionArgs(args)
	if len(command) < 2 || (command[0] != "review" && command[0] != "listen") {
		t.Fatalf("expected a first listen action for %s, got %q", digest, args)
	}
	playDeliveryWindow(t, host, args, digest)
}

func playDeliveryWindow(t *testing.T, host *stagePerformanceFixture, args []string, digest string) (listenView, []byte) {
	t.Helper()
	if slices.ContainsFunc(args, isWorkflowPlaceholder) {
		path := filepath.Join(t.TempDir(), "audition.wav")
		view := readListenResult(t, host.call(t, fillWorkflowArgs(t, args, path)...))
		wav, err := os.ReadFile(path)
		requireOK(t, err)
		_, _, pcm := readListenWAV(t, wav)
		if view.Digest != digest || len(pcm) == 0 {
			t.Fatalf("playback must return nonempty audio from %s, got %+v", digest, view)
		}
		return view, wav
	}
	result := host.call(t, args...)
	view := readListenResult(t, result)
	if view.Digest != digest || view.EndFrame <= view.StartFrame {
		t.Fatalf("playback must resolve a nonempty interval of %s, got %s", digest, result.body)
	}
	if view.AudioURL != "" {
		wav := listenAudioURL(t, view.AudioURL)
		_, _, pcm := readListenWAV(t, wav)
		if len(pcm) == 0 {
			t.Fatal("playback returned an empty WAV")
		}
		return view, wav
	}
	var page reviewPage
	requireOK(t, json.Unmarshal(result.body, &page))
	if len(page.ListenArgs) == 0 || slices.Equal(page.ListenArgs, args) {
		t.Fatalf("expected a runnable listening action, got %s", result.body)
	}
	_, wav := playDeliveryWindow(t, host, page.ListenArgs, digest)
	return view, wav
}

type deliveryDecisionEvent struct {
	decisionEvent
	InputRevision string `json:"input_revision"`
	Digest        string `json:"digest"`
}

func Test_CUE_142_ProducerDecidesExactDeliveryAndCanReopenIt(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	call := func(args ...string) commandResult { return host.call(t, args...) }
	approveTarget(t, f.current, call, "voice:dispatcher")
	first := f.scenes[0]
	filed := host.fileIssue(t, first.take, "local-vowel", 720, 820)
	chosen := host.choose(t, filed, "accept", "agent", "delegated")
	rendered := f.render(t, "render", "program")
	prior := readDeliveryHandoff(t, f.current, call("status")).Delivery
	assertHandoffMaster(t, prior, "", rendered.Digest, rendered.Manifest, false)
	pending := readApproval(t, f.current, call("status"), prior.Ref, "pending")
	components := deliveryComponentApprovals(t, f.current, call("status"))
	readApproval(t, f.current, call("status"), "script:01", "pending")

	// An issue verification cannot accept a delivery or alter component approvals.
	assertLedgerSuccess(t, call(verifyIssueArgs(chosen, "pass", first.take.Ref, analysisSpan{720, 820},
		"The vowel is intelligible in the radio exchange.")...), f.current)
	pending = readApproval(t, f.current, call("status"), prior.Ref, "pending")
	assertDeliveryComponentApprovals(t, f.current, call("status"), components)

	for _, args := range [][]string{
		decideArgs(pending, "approve", "agent", "The director listened to the master."),
		decideArgs(pending, "approve", "human:producer", "Claim authenticated approval."),
		decideArgs(pending, "approve", "producer", "  "),
	} {
		rejected := call(args...)
		assertInterviewRejection(t, rejected)
		assertSceneErrorSubject(t, rejected, prior.Ref)
	}
	assertDecisions(t, f.current, call("history", prior.Ref))

	const accept = "The producer accepted this exact master."
	const revise = "The producer wants a longer pause before the opening."
	assertLedgerSuccess(t, call(decideArgs(pending, "approve", "producer", accept)...), f.current)
	approvedStatus := call("status")
	approved := readApproval(t, f.current, approvedStatus, prior.Ref, "approved")
	assertDeliveryComponentApprovals(t, f.current, approvedStatus, components)
	assertStaleDecision(t, call(decideArgs(pending, "revise", "producer", revise)...), prior.Ref)
	assertLedgerSuccess(t, call(decideArgs(approved, "revise", "producer", revise)...), f.current)
	readApproval(t, f.current, call("status"), prior.Ref, "revision_requested")
	assertDeliveryComponentApprovals(t, f.current, call("status"), components)

	// A result with new timing and a new content revision needs its own decision.
	host.commit(t, "add-opening-pause", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["gap_before_ms"] = {"01": 125}
p.set_edit(edit)
`, assemblyPins(t, first)))
	f.current = host.current
	updatedRender := f.render(t, "render", "program")
	updated := readDeliveryHandoff(t, f.current, call("status")).Delivery
	assertHandoffMaster(t, updated, "", updatedRender.Digest, updatedRender.Manifest, false)
	if updated.Ref == prior.Ref || updated.Digest == prior.Digest || updated.InputRevision == prior.InputRevision {
		t.Fatalf("changed timing must give the program a new target, digest and content revision, got %+v", updated)
	}
	successor := readApproval(t, f.current, call("status"), updated.Ref, "pending")
	assertStaleDecision(t, call(decideArgs(approvalStatus{Target: successor.Target, Token: approved.Token}, "approve", "producer", accept)...), updated.Ref)
	readApproval(t, f.current, call("status"), updated.Ref, "pending")
	assertDecisions(t, f.current, call("history", updated.Ref))

	history := call("history", prior.Ref)
	assertLedgerSuccess(t, history, f.current)
	var ledger struct{ Decisions []deliveryDecisionEvent }
	requireOK(t, json.Unmarshal(history.body, &ledger))
	want := []deliveryDecisionEvent{
		{decisionEvent{Target: prior.Ref, Token: pending.Token, Action: "approve", Actor: "producer", AttributionSource: "agent_reported", Reason: accept}, prior.InputRevision, prior.Digest},
		{decisionEvent{Target: prior.Ref, Token: approved.Token, Action: "revise", Actor: "producer", AttributionSource: "agent_reported", Reason: revise}, prior.InputRevision, prior.Digest},
	}
	if !slices.Equal(ledger.Decisions, want) {
		t.Errorf("history must preserve both decisions and the exact revision and media they cover, got %s", history.body)
	}
	assertDeliveryComponentApprovals(t, f.current, call("status"), components)
	assertDeliveryHistory(t, f)
}

func Test_CUE_142_RegisteredDeliveriesWithIdenticalPCMHaveSeparateDecisions(t *testing.T) {
	f := newApprovedDeliveryFixture(t)
	first := publishDelivery(t, f, f.render(t, "render", "program").Ref)
	call := func(args ...string) commandResult { return f.call(t, args...) }
	assertStaleDecision(t, call("decide", first.Ref, "wrong-token", "approve", "--actor", "producer",
		"--reason", "This token must not authorize acceptance."), first.Ref)
	approveTarget(t, f.current, call, first.Ref)

	second := publishDelivery(t, f, f.render(t, "render", "program", "--peak-limit", "-1").Ref)
	if second.Ref == first.Ref || second.Digest != first.Digest {
		t.Fatal("fixture needs separate delivery identities for identical media")
	}
	readApproval(t, f.current, call("status"), second.Ref, "pending")
	history := readDecisions(t, f.current, call("history", first.Ref))
	if len(history) != 1 || history[0].Target != first.Ref || history[0].Action != "approve" {
		t.Errorf("the newer delivery affected the earlier approval, got %+v", history)
	}
	assertDecisions(t, f.current, call("history", second.Ref))
}

func assertDeliveryComponentApprovals(t *testing.T, current projectIdentity, result commandResult, want []approvalStatus) {
	t.Helper()
	if got := deliveryComponentApprovals(t, current, result); !reflect.DeepEqual(got, want) {
		t.Errorf("program work changed component approvals, got %+v, want %+v", got, want)
	}
}

func deliveryComponentApprovals(t *testing.T, current projectIdentity, result commandResult) []approvalStatus {
	t.Helper()
	all := readDeliveryHandoff(t, current, result).Approvals
	return slices.DeleteFunc(all, func(a approvalStatus) bool { return strings.HasPrefix(a.Target, "delivery:") })
}

func Test_CUE_143_DeliveryReviewPagesCoverTransitionsAndTailWithIndependentCoverage(t *testing.T) {
	f := newDeliveryTimingFixture(t, 18101, 15400, 14300)
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, "long-master-transition", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "01", "to": "02", "overlap_ms": 150}]
p.set_edit(edit)
`, assemblyPins(t, f.scenes[:2]...)))
	f.current = host.current
	approveDeliveryComponents(t, f)
	master := readMasteredProgram(t, f, f.call(t, "render", "program"))
	delivery := publishDelivery(t, f, master.Ref)
	if len(master.Manifest.Transitions) != 1 || master.Manifest.DurationMS < 45000 ||
		master.Manifest.Frames%programFramesPerMS == 0 {
		t.Fatal("fixture needs a transition, a long master and a fractional final millisecond")
	}

	first := f.scenes[0].take
	assertLedgerSuccess(t, host.call(t, heardReviewArgs(first.Ref, first.Digest, "Heard the raw opening.", 0, 750)...), f.current)
	transition := master.Manifest.Transitions[0]
	_, _, masterPCM := readListenWAV(t, f.exportArtifact(t, master.programArtifact))
	var stage string
	var covered, pages int
	heardTransition := false
	args := []string{"review", delivery.Ref}
	for len(args) != 0 {
		result := host.call(t, args...)
		assertLedgerSuccess(t, result, f.current)
		var page struct {
			reviewPage
			Clock       string                   `json:"clock"`
			Transitions []assemblyTransitionSpan `json:"transitions"`
		}
		requireOK(t, json.Unmarshal(result.body, &page))
		pages++
		if pages == 1 {
			stage = page.Stage
		}
		if page.Ref != delivery.Ref || page.Digest != delivery.Digest || stage != "delivery" ||
			page.Stage != stage || page.Clock != "program" || page.SourceSampleRate != 48000 ||
			page.Page != pages || page.StartFrame < 0 || page.StartFrame > covered || page.EndFrame <= covered ||
			page.EndFrame > master.Manifest.Frames || page.Label == "" {
			t.Fatalf("page must advance on the delivery clock without a gap from frame %d, got %s", covered, result.body)
		}
		if page.StartFrame <= transition.StartFrame && page.EndFrame >= transition.EndFrame &&
			slices.Contains(page.Transitions, transition) {
			heardTransition = true
		}
		got, wav := playDeliveryWindow(t, host, page.ListenArgs, delivery.Digest)
		if got.StartFrame != page.StartFrame || got.EndFrame != page.EndFrame {
			t.Fatalf("playback interval [%d,%d) fell outside review page [%d,%d)",
				got.StartFrame, got.EndFrame, page.StartFrame, page.EndFrame)
		}
		// Use the ordinary compact bridge on the exact slice of the
		// exported master, including the fractional final millisecond.
		source := programWAV(t, masterPCM[2*page.StartFrame:2*page.EndFrame])
		wantAudio := readListenResult(t, host.call(t, "listen", source, "--compact"))
		rate, channels, samples := readListenWAV(t, wav)
		wantRate, wantChannels, wantSamples := readListenWAV(t, listenAudioURL(t, wantAudio.AudioURL))
		if rate != wantRate || channels != wantChannels || !slices.Equal(samples, wantSamples) {
			t.Errorf("review page %d did not play the corresponding master samples", pages)
		}
		covered, args = page.EndFrame, page.NextArgs
	}
	if pages < 3 || !heardTransition || covered != master.Manifest.Frames {
		t.Fatalf("review must reach the master tail and identify the playable transition, got %d pages through frame %d (transition %t)",
			pages, covered, heardTransition)
	}

	assertDeliveryCoverage(t, f, delivery, master.Manifest.Frames, "unknown", 0)
	wrong := host.call(t, heardReviewArgs(delivery.Ref, first.Digest, "Wrong clock and identity.", 0, 750)...)
	assertPlaybackFailure(t, wrong, "STALE_AUDIO_SOURCE")
	assertSceneErrorSubject(t, wrong, delivery.Ref)
	assertDeliveryCoverage(t, f, delivery, master.Manifest.Frames, "unknown", 0)
	for _, span := range []analysisSpan{{0, 22000}, {20000, master.Manifest.DurationMS}} {
		assertLedgerSuccess(t, host.call(t, heardReviewArgs(delivery.Ref, delivery.Digest, "Heard the exact delivery interval.", span.StartMS, span.EndMS)...), f.current)
	}
	assertDeliveryCoverage(t, f, delivery, master.Manifest.Frames, "complete", master.Manifest.Frames)
	raw := host.call(t, "status", first.Scene)
	assertLedgerSuccess(t, raw, f.current)
	assertReviewCoverageFields(t, raw.body, first, "partial", 750*programFramesPerMS)
	readApproval(t, f.current, host.call(t, "status"), delivery.Ref, "pending")

	// The ceiling differs but is compliant, so the WAV hash alone cannot key coverage.
	other := f.render(t, "render", "program", "--peak-limit", "-1")
	second := publishDelivery(t, f, other.Ref)
	if second.Ref == delivery.Ref || second.Digest != delivery.Digest {
		t.Fatal("same-PCM delivery fixture did not produce distinct identities")
	}
	assertDeliveryCoverage(t, f, second, master.Manifest.Frames, "unknown", 0)
	history := host.call(t, "history", delivery.Ref)
	assertLedgerSuccess(t, history, f.current)
	var ledger struct{ Observations []reviewObservation }
	requireOK(t, json.Unmarshal(history.body, &ledger))
	if len(ledger.Observations) != 2 || !slices.ContainsFunc(ledger.Observations, func(o reviewObservation) bool {
		return o.Ref == delivery.Ref && o.Digest == delivery.Digest && o.Stage == stage &&
			o.StartMS == 20000 && o.EndMS == master.Manifest.DurationMS
	}) {
		t.Errorf("historical coverage was lost or moved to a different identity, got %s", history.body)
	}
}

func assertDeliveryCoverage(t *testing.T, f programFixture, delivery publishedDelivery, frames int, state string, covered int) {
	t.Helper()
	result := f.call(t, "status")
	view := readDeliveryHandoff(t, f.current, result)
	if !slices.ContainsFunc(view.Review, func(r reviewCoverage) bool {
		return r.Ref == delivery.Ref && r.Digest == delivery.Digest && r.Stage == "delivery" && r.Status == state &&
			r.TotalFrames == frames && r.CoveredFrames != nil && *r.CoveredFrames == covered
	}) {
		t.Fatalf("expected %s review coverage for %s with %d of %d frames, got %s", state, delivery.Ref, covered, frames, result.body)
	}
}

func Test_CUE_143_DeliveryTermPlaybackUsesConfirmedMappingsAndChapterOffsets(t *testing.T) {
	f := newDeliveryTimingFixture(t, 851, 1400)
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	first, second := f.scenes[0], f.scenes[1]
	// A raw transcript estimate for the first chapter is deliberately timed.
	transcript := filepath.Join(t.TempDir(), "opening-transcript.json")
	writeTranscript(t, transcript, first.take.Digest, transcriptSegment{310, 410, "Can you see the harbor light?"})
	imported := host.call(t, "import", "transcript", transcript, "--take", strings.TrimPrefix(first.take.Ref, "take:"))
	alignmentRef(t, host.current, imported)
	host.current = imported.projectIdentity
	markAnchor(t, host, second.take, "answer", 350, 450)
	const secondEdit = `
scene = project.scene("02")
a = scene.take("performance").audio
`
	host.commit(t, "trim-before-confirmed-line", secondEdit+"scene.set_edit(a.remove(0, 50))")
	f.current = host.current

	request := []string{"compare", "--term", "harbor light", "--delivery"}
	run := func(extra ...string) termReelView {
		return readTermReel(t, f.current, host.call(t, append(slices.Clone(request), extra...)...))
	}
	approveDeliveryComponents(t, f)
	mapped := f.render(t, "render", "program")
	published := publishDelivery(t, f, mapped.Ref)
	chapter := mapped.Manifest.Chapters[1]
	path := filepath.Join(t.TempDir(), "mapped.wav")
	reel := run("--out", path)
	assertTermReelSkip(t, reel, first.take.Scene, "answer")
	assertDeliveryTermMatch(t, reel, second.take.Scene, "confirmed", published.Ref, mapped.Digest)
	assertDeliveryTermWindow(t, f, mapped, reel, path,
		chapter.StartFrame+300*programFramesPerMS, chapter.StartFrame+400*programFramesPerMS)

	// This cut removes part of the confirmed range. Surviving pieces alone
	// cannot establish the term timing on the new chapter.
	host.commit(t, "cut-through-confirmation", secondEdit+"scene.set_edit(a.remove(395, 405).remove(0, 50))")
	f.current = host.current
	updated := f.render(t, "render", "program")
	chapter = updated.Manifest.Chapters[1]
	noAudio := filepath.Join(t.TempDir(), "unmapped.wav")
	untimed := run("--out", noAudio)
	if len(untimed.Matches) != 2 || len(untimed.Index) != 0 || untimed.AudioURL != "" || untimed.Path != "" {
		t.Fatalf("a cut term and an estimate must remain visible without playable inferred ranges, got %+v", untimed)
	}
	var skippedScenes []string
	for _, skip := range untimed.Skipped {
		if skip.Cue != "answer" || skip.Occurrence != 1 || strings.TrimSpace(skip.Reason) == "" {
			t.Errorf("skipped occurrence must identify its cue and reason, got %+v", skip)
		}
		skippedScenes = append(skippedScenes, skip.Scene)
	}
	assertImpactSet(t, "untimed chapters", skippedScenes, first.take.Scene, second.take.Scene)
	assertPlaybackFileAbsent(t, noAudio)
	if !strings.Contains(untimed.Guidance, "--at") {
		t.Errorf("missing guidance to give current chapter offsets, got %q", untimed.Guidance)
	}

	manualPath := filepath.Join(t.TempDir(), "chapter-offset.wav")
	manual := run("--at", "02:answer:245:340", "--out", manualPath)
	assertTermReelSkip(t, manual, first.take.Scene, "answer")
	assertDeliveryTermMatch(t, manual, second.take.Scene, "explicit", "", updated.Digest)
	assertDeliveryTermWindow(t, f, updated, manual, manualPath,
		chapter.StartFrame+245*programFramesPerMS, chapter.StartFrame+340*programFramesPerMS)
	assertDeliveryHistory(t, f, published.Ref)

	outside := filepath.Join(t.TempDir(), "outside-chapter.wav")
	result := host.call(t, append(slices.Clone(request), "--at", "01:answer:800:1000", "--out", outside)...)
	assertPlaybackFailure(t, result, "INVALID_TERM_SELECTOR")
	assertSceneErrorSubject(t, result, "answer")
	assertPlaybackFileAbsent(t, outside)
}

func assertDeliveryTermMatch(t *testing.T, reel termReelView, scene, timing, ref, digest string) {
	t.Helper()
	if !slices.ContainsFunc(reel.Matches, func(m termReelMatch) bool {
		return m.Scene == scene && m.Cue == "answer" && m.Voice == "dispatcher" &&
			m.Stage == "delivery" && m.Timing == timing && m.SourceDigest == digest &&
			strings.HasPrefix(m.Ref, "delivery:") && (ref == "" || m.Ref == ref)
	}) {
		t.Errorf("expected a %s delivery match for %s with digest %s, got %+v", timing, scene, digest, reel.Matches)
	}
}

func assertDeliveryTermWindow(t *testing.T, f programFixture, render programRender, reel termReelView, path string, start, end int) {
	t.Helper()
	if len(reel.Index) != 1 || reel.Path != path {
		t.Fatalf("expected one indexed delivery excerpt at %s, got %+v", path, reel)
	}
	entry := reel.Index[0]
	if entry.SourceDigest != render.Digest || entry.SourceSampleRate != 48000 ||
		entry.SourceStartFrame != start || entry.SourceEndFrame != end ||
		entry.ReelStartFrame != 0 || entry.ReelEndFrame != end-start || strings.TrimSpace(entry.Label) == "" {
		t.Errorf("reel index must map master frames [%d,%d) to the excerpt, got %+v", start, end, entry)
	}
	_, _, master := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	assertListenStereo(t, wav, master[2*start:2*end])
}

func newDeliveryTimingFixture(t *testing.T, durations ...int) programFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	f := programFixture{immutableClipFixture: immutableClipFixture{root: root, current: current, playbackFixture: newClipPlayback(t)}}
	for i, ms := range durations {
		id := fmt.Sprintf("%02d", i+1)
		doc := readyScene(source)
		doc.Title = "Harbor report " + id
		f.current = writeBookScene(t, f.current, id, doc)
		revision := f.current.Revision
		pcm := listenStereoSamples(ms*programFramesPerMS + i + 1)
		for j := range pcm {
			pcm[j] = pcm[j]/4 + int16(i*600)
		}
		pcm[len(pcm)-1] = int16(-3000 - i)
		var take recordingView
		f.current, take = importRecording(t, f.current, programWAV(t, pcm), id, "performance", id+"-reading")
		f.scenes = append(f.scenes, programScene{id: id, revision: revision, dryDigest: take.Digest, take: take})
	}
	t.Chdir(t.TempDir())
	return f
}

func approveDeliveryComponents(t *testing.T, f programFixture) {
	t.Helper()
	call := func(args ...string) commandResult { return f.call(t, args...) }
	approveTarget(t, f.current, call, "voice:dispatcher")
	for _, scene := range f.scenes {
		for _, target := range []string{"script:" + scene.id, scene.take.Ref, scene.take.Scene} {
			approveTarget(t, f.current, call, target)
		}
	}
}
