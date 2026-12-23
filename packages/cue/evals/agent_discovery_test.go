package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_209_WorkflowHelpRunsOfflineExamples(t *testing.T) {
	playback := newClipPlayback(t)
	outside := t.TempDir()
	workflows := playback.reopen(t, outside, playback.now, "help", "workflows")
	if workflows.status != 0 {
		t.Fatalf("workflow help must open without a project: %s", workflows.body)
	}
	rootHelp := playback.reopen(t, outside, playback.now, "help")
	assertWorkflowGuidance(t, rootHelp.body, `\bworkflows\b`)
	for _, pattern := range []string{
		`(?i)(editorial policy|brief).{0,140}(remedy|choos|decid)|(remedy|choos|decid).{0,140}(editorial policy|brief)`,
		`(?i)(persist|commit|apply).{0,140}(capabilit|execution mode)|(capabilit|execution mode).{0,140}(persist|commit|apply)`,
		`(?i)(spend|purchas).{0,140}(grant|budget)|(grant|budget).{0,140}(spend|purchas)`,
		`(?i)(approval|approv).{0,140}(separate|actor|revision)|(separate|actor|revision).{0,140}(approval|approv)`,
	} {
		assertWorkflowGuidance(t, workflows.body, pattern)
	}

	root, current, source := sceneBookProject(t, "layered-scene@1")
	doc := readyScene(source)
	doc.Cues[0].ID, doc.Cues[1].ID = "bell", "opening"
	doc.Cues[1].Text = "The river gate keeps the harbor dark until dawn."
	doc.Turns[0].Cue = "opening"
	current = writeBookScene(t, current, "01", doc)
	path := programWAV(t, recurringSignal(9, 4000))
	current, take := importRecording(t, current, path, "01", "performance", "local-01")
	current, bell := importRecording(t, current, programWAV(t, recurringSignal(12, 400)), "01", "bell", "bell-read")
	call := func(args ...string) commandResult {
		return playback.reopen(t, outside, playback.now, append([]string{"--project", root}, args...)...)
	}
	current = assertSceneWrite(t, current, call("reference", path, "--voice", "dispatcher",
		"--purpose", "generation", "--permit-generation"))
	host := stagePerformanceFixture{immutableClipFixture: immutableClipFixture{
		playbackFixture: playback, root: root, current: current, take: take,
	}}
	host.commit(t, "discovery-layered-fixture", setLayeredMix(t, layeredDraft{
		Version: 1, DialogueSHA256: take.Digest,
		Gaps:   []layeredGap{},
		Layers: map[string]layeredLayer{"bell": {AudioSHA256: bell.Digest, Anchor: "start", GainDB: -9}},
	}))
	current = host.current

	// Each pattern identifies an action from the example itself. The
	// fixture supplies the documented operands so it can run verbatim.
	for _, tc := range []struct{ workflow, topic, command string }{
		{"adaptation", "adapt", `^cue (context (scene:)?01|setup --preview)$`},
		{"casting", "cast", `^cue cast (scene:)?01 opening .+`},
		{"optional term quote", "test-line", `^cue test-line (scene:)?01 opening --term .+`},
		{"timing pair", "review", `^cue review (scene:)?01 --timing bell opening .+`},
		{"pre-retake preservation", "takes", `^cue takes (scene:)?01 --keep .+ current --reason .+`},
		{"issue choice", "issues", `^cue issues$`},
		{"correction", "proposals", `^cue proposals$`},
		{"layered assembly", "suggest", `^cue suggest (scene:)?01$`},
		{"publication readiness", "publish", `^cue program --check$`},
		{"billing recovery", "sync-cost", `^cue (jobs|budget|sync-cost --pending( --wait 0)?)$`},
	} {
		t.Run(tc.workflow, func(t *testing.T) {
			entry := playback.reopen(t, outside, playback.now, "help", tc.topic)
			if entry.status != 0 {
				t.Fatalf("help %s failed: %s", tc.topic, entry.body)
			}
			example := workflowExample(t, workflows, tc.command)
			args := discoveryExampleArgs(t, example)
			result := call(args...)
			assertLedgerSuccess(t, result, current)
			switch tc.topic {
			case "test-line":
				if !editorialField[bool](t, result.body, "optional") {
					t.Error("the pronunciation example must produce an optional quote")
				}
			case "review":
				if editorialField[string](t, result.body, "ref") != take.Ref {
					t.Error("the paired timing example must target the selected performance")
				}
				if offset := editorialField[*int](t, result.body, "line_minus_sound_ms"); offset == nil {
					t.Fatal("the timing example needs both positions to yield a paired offset")
				}
				plan := editorialField[json.RawMessage](t, result.body, "plan")
				listen := editorialField[[]string](t, result.body, "next_args")
				reel := runStrategyCommand(t, string(plan), listen...)
				assertLedgerSuccess(t, reel, current)
				if url := editorialField[string](t, reel.body, "audio_url"); !strings.HasPrefix(url, "data:audio/wav;base64,") {
					t.Error("the timing example's plan must produce a playable comparison")
				}
			case "takes":
				var saved listedPerformance
				requireOK(t, json.Unmarshal(result.body, &saved))
				if saved.Take != take.Ref || saved.Digest != take.Digest || saved.SceneRevision == "" ||
					!slices.ContainsFunc(saved.Names, func(name performanceName) bool { return name.Name == args[3] && name.Reason != "" }) {
					t.Fatalf("preservation example should pin the selected take and script: %+v", saved)
				}
				assertLedgerSuccess(t, call("takes", "01", "--compare", args[3]), current)
			case "suggest":
				if editorialField[map[string]any](t, result.body, "draft")["version"] != float64(1) {
					t.Error("the layered example must produce an editable draft")
				}
			}
		})
	}

	for _, tc := range []struct{ topic, operand, pattern string }{
		{"decide", "issue version", `(?i)issue_version.{0,120}(?:cue issues|--revision)|--revision.{0,120}issue_version`},
		{"publish", "render reference", `(?i)(master|render) ref(?:erence)? from cue render program`},
		{"sync-cost", "job reference", `(?i)(?:retained|unsettled) (?:openrouter )?job`},
	} {
		entry := playback.reopen(t, outside, playback.now, "help", tc.topic)
		t.Run(tc.operand, func(t *testing.T) {
			assertWorkflowGuidance(t, entry.body, tc.pattern)
		})
	}
	assertWorkflowGuidance(t, workflows.body, `(?i)\b(?:placeholder|substitut\w*|replac\w*)\b`)
	assertWorkflowGuidance(t, workflows.body, `\b(?:cue (?:help )?)?recover\b`)
	assertWorkflowGuidance(t, workflows.body, `\b(?:cue (?:help )?)?charge\b`)
	assertDecisions(t, current, call("history"))
	assertRecordingReport(t, current, "01", call("check", "01"),
		currentRecording("performance", take), currentRecording("bell", bell))
	assertSpendBudget(t, call("budget"), current, spendBudget{})
	if jobs := editorialField[[]json.RawMessage](t, call("jobs").body, "jobs"); len(jobs) != 0 {
		t.Errorf("workflow examples started paid work: %s", jobs)
	}
}

func workflowExample(t *testing.T, help commandResult, pattern string) string {
	t.Helper()
	examples := editorialField[[]string](t, help.body, "examples")
	match := regexp.MustCompile(pattern)
	for _, example := range examples {
		if match.MatchString(example) {
			return example
		}
	}
	t.Fatalf("workflow help has no concrete command matching %q in %q", pattern, examples)
	return ""
}

// The embedded CLI examples here are single commands with literal arguments.
// Decode their quoting as argv, without a shell or shell expansion.
func discoveryExampleArgs(t *testing.T, example string) []string {
	t.Helper()
	token := regexp.MustCompile(`^(?:"([^"$\\]*)"|'([^']*)'|([^\s"'<>$|\\;]+))(?:\s+|$)`)
	var args []string
	for remaining := example; remaining != ""; {
		parts := token.FindStringSubmatch(remaining)
		if parts == nil {
			t.Fatalf("expected literal CLI arguments, got %q in %q", remaining, example)
		}
		args = append(args, parts[1]+parts[2]+parts[3])
		remaining = strings.TrimSpace(strings.TrimPrefix(remaining, parts[0]))
	}
	if len(args) < 2 || args[0] != "cue" {
		t.Fatalf("expected a cue invocation, got %q", args)
	}
	return args[1:]
}

func Test_CUE_209_FirstPlaybackLeadsToARecordedRemedyUnderEachPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy, authority, remedy string
		producerRequired          bool
	}{
		{"delegated", `(?i)\b(agent|director)\b[^.!?]*\b(local|reversib\w*)\b`, "edit", false},
		{"consultative", `(?i)\bproducer\b[^.!?]*\b(choos\w*|decid\w*|decision|select\w*)\b`, "edit", true},
		{"autonomous", `(?i)\b(agent|director)\b[^.!?]*\b(brief|choos\w*|decid\w*)\b`, "regenerate", false},
	} {
		for _, first := range []string{"listen", "review"} {
			t.Run(tc.policy+"/"+first, func(t *testing.T) {
				f := newReviewFixture(t, reviewRate+1)
				if tc.policy != "delegated" {
					f.current, _ = answerInterview(t, f.current, "editorial_policy", tc.policy,
						"--reason", "The producer chose who can decide how to correct the recording.")
				}
				call := ledgerReopen(t, f)
				before := discoveryState(t, call, "status", "history", "takes 01", "jobs", "budget", "history "+f.take.Ref)
				if issues := readIssueList(t, f.current, call("issues")); len(issues) != 0 {
					t.Fatalf("fixture must begin with no issues, got %+v", issues)
				}
				readApproval(t, f.current, before["status"], f.take.Ref, "pending")

				// Follow the check-to-review handoff for a director who starts at next.
				args := []string{"--project", f.root, "listen", f.take.Ref}
				if first == "review" {
					step := call("next")
					assertLedgerSuccess(t, step, f.current)
					check := f.reopen(t, editorialField[[]string](t, step.body, "next_args")...)
					assertLedgerSuccess(t, check, f.current)
					args = editorialField[[]string](t, check.body, "next_args")
					if !slices.Contains(args, "review") || !slices.Contains(args, f.take.Ref) {
						t.Fatalf("recording check needs a first review action, got %q", args)
					}
				}
				page := f.reopen(t, args...)
				assertLedgerSuccess(t, page, f.current)
				view := assertListenInterval(t, page, f.take.Digest, f.take.SampleRate, 0, f.take.Frames)
				var wav []byte
				if view.AudioURL != "" {
					wav = listenAudioURL(t, view.AudioURL)
				} else {
					out := filepath.Join(t.TempDir(), "review.wav")
					play := editorialField[[]string](t, page.body, "listen_args")
					assertListenInterval(t, call(fillWorkflowArgs(t, play, out)...), f.take.Digest, f.take.SampleRate, 0, f.take.Frames)
					var err error
					wav, err = os.ReadFile(out)
					requireOK(t, err)
				}
				rate, channels, pcm := readListenWAV(t, wav)
				if rate != reviewRate || channels != 1 || !slices.Equal(pcm, f.pcm) {
					t.Fatal("first playback did not return the selected recording")
				}
				policy := readInterview(t, page)
				if policy.Policy != tc.policy || !regexp.MustCompile(tc.authority).MatchString(policy.Authority) {
					t.Errorf("first playback should explain who may choose a remedy under %s, got policy %q and authority %q",
						tc.policy, policy.Policy, policy.Authority)
				}
				report := readIssueReportAction(t, page, f.take.Scene)
				if report.Ref != f.take.Ref || report.AudioSHA256 != f.take.Digest || report.Stage != "raw" {
					t.Fatalf("first playback lost the issue's citation: %+v", report)
				}
				guidance := editorialField[string](t, page.body, "guidance") + " " +
					editorialField[struct{ Guidance string }](t, page.body, "issue_report").Guidance
				var missing []string
				for _, pattern := range []string{`(?i)\bedit\w*\b`, `(?i)\bregenerat\w*\b`, `(?i)\baccept\w*\b`,
					`(?i)\bquality\b`, `(?i)\bcontinuity\b`, `(?i)\b(cost|spend\w*)\b`,
					`(?i)\b(performance risk|risk of losing)\b`} {
					if !regexp.MustCompile(pattern).MatchString(guidance) {
						missing = append(missing, pattern)
					}
				}
				if len(missing) != 0 {
					t.Errorf("first playback must introduce the remedy comparison, missing %q in %q", missing, guidance)
				}
				assertDiscoveryState(t, call, before)
				if issues := readIssueList(t, f.current, call("issues")); len(issues) != 0 {
					t.Fatalf("playback filed an issue: %+v", issues)
				}

				// An unrecorded closing scene competes with the newly filed issue.
				source := showBookScene(t, f.current, f.take.Scene).Source
				f.current = writeBookScene(t, f.current, "closing", readyScene(source))
				normal := call("next")
				normalArgs := editorialField[[]string](t, normal.body, "next_args")
				if !slices.Contains(normalArgs, "closing") || !slices.Contains(normalArgs, "import") {
					t.Fatalf("expected competing recording work in the closing scene: %q", normalArgs)
				}
				before = discoveryState(t, call, "status", "history", "takes 01", "jobs", "budget", "history "+f.take.Ref)

				input := bellIssue(f.take)
				input.Ref, input.AudioSHA256, input.Stage = report.Ref, report.AudioSHA256, report.Stage
				path := "listener report.json"
				writeStory(t, filepath.Join(f.caller, path), string(discoveryIssueJSON(t, input)))
				filing := f.reopen(t, fillWorkflowArgs(t, report.IssueArgs, path)...)
				filed := readEditorialIssue(t, f.current, filing)
				assertIssueRecord(t, readIssue(t, f.current, filing), input, f.take.Scene)
				if filed.Resolution != nil {
					t.Fatal("filing the report selected its recommendation")
				}

				next := call("next")
				assertLedgerSuccess(t, next, f.current)
				step := editorialField[[]string](t, next.body, "next_args")
				if !slices.Contains(step, "issues") || !slices.Contains(step, filed.ID) {
					t.Fatalf("the unchosen remedy should lead competing production work, got %q", step)
				}
				wantActor := "agent"
				if tc.producerRequired {
					wantActor = "producer"
				}
				if actor := editorialField[string](t, next.body, "actor"); actor != wantActor {
					t.Errorf("resume assigns the recommended edit to %s under %s, want %s", actor, tc.policy, wantActor)
				}
				planned := editorialField[struct {
					NextArgs []string `json:"next_args"`
				}](t, next.body, "planned_work")
				if !slices.Equal(planned.NextArgs, normalArgs) {
					t.Errorf("competing recording work changed from %q to %q", normalArgs, planned.NextArgs)
				}
				detail := f.reopen(t, step...)
				shown := readEditorialIssue(t, f.current, detail)
				assertIssueRecord(t, readIssue(t, f.current, detail), input, f.take.Scene)
				assertPolicy(t, detail, tc.policy, "", "", tc.authority)
				assertWorkflowGuidance(t, detail.body, `\bdecide issue:`+regexp.QuoteMeta(filed.ID)+`\b`)
				assertWorkflowGuidance(t, detail.body, regexp.QuoteMeta(filed.IssueVersion))
				heard := playTranscriptWindow(t, func(args ...string) commandResult { return f.reopen(t, args...) },
					shown.ListenArgs, f.take, f.pcm)
				if heard.StartFrame != input.StartMS*reviewRate/1000 || heard.EndFrame != f.take.Frames {
					t.Errorf("issue playback did not cover the reported window: [%d,%d)", heard.StartFrame, heard.EndFrame)
				}
				assertOpenEditorialIssue(t, f.current, call, filed)

				// Filing a defect may change status guidance. It cannot change approvals or coverage.
				beforeStatus := before["status"]
				delete(before, "status")
				assertDiscoveryState(t, call, before)
				assertDiscoveryReviewState(t, beforeStatus, call("status"))
				const reason = "Preserve the dispatcher's delivery and make the reply intelligible."
				actor := "agent"
				if tc.producerRequired {
					rejected := call(issueDecisionArgs(shown, tc.remedy, actor, reason)...)
					assertIssueDecisionRejected(t, rejected)
					assertWorkflowGuidance(t, rejected.body, `(?i)\bproducer\b`)
					assertOpenEditorialIssue(t, f.current, call, filed)
					actor = "producer"
				} else if tc.policy == "delegated" {
					rejected := call(issueDecisionArgs(shown, "regenerate", actor, reason)...)
					assertIssueDecisionRejected(t, rejected)
					assertOpenEditorialIssue(t, f.current, call, filed)
				}
				chosen := assertIssueResolution(t, f.current, call(issueDecisionArgs(shown, tc.remedy, actor, reason)...),
					shown, tc.remedy, actor, reason, tc.policy)
				after := readEditorialIssue(t, f.current, call("issues", shown.ID))
				if after.IssueVersion != chosen.IssueVersion || !reflect.DeepEqual(after.Resolution, chosen.Resolution) {
					t.Fatal("reopen lost the explicitly recorded remedy choice")
				}
				followup := call("next")
				assertLedgerSuccess(t, followup, f.current)
				if tc.remedy == "regenerate" {
					assertWorkflowGuidance(t, followup.body, `(?i)\b(keep|preserv\w*|nam\w*)\b`)
					assertWorkflowGuidance(t, followup.body, `\btakes\b`)
				} else {
					assertWorkflowGuidance(t, followup.body, `(?i)\b(audition\w*|preview\w*|compar\w*)\b`)
				}
				assertDiscoveryState(t, call, before)
				assertDiscoveryReviewState(t, beforeStatus, call("status"))

				observed := call(heardReviewArgs(f.take.Ref, f.take.Digest, "Heard the cited passage.", input.StartMS, input.EndMS)...)
				assertLedgerSuccess(t, observed, f.current)
				coverage := call("status", "01")
				assertReviewCoverageFields(t, coverage.body, f.take, "partial", heard.EndFrame-heard.StartFrame)
				readApproval(t, f.current, coverage, f.take.Ref, "pending")
				approveTarget(t, f.current, call, f.take.Ref)
				readApproval(t, f.current, call("status"), f.take.Ref, "approved")
				if decisions := readDecisions(t, f.current, call("history")); len(decisions) != 1 || decisions[0].Target != f.take.Ref {
					t.Errorf("the explicit approval must record exactly one take decision, got %+v", decisions)
				}
				outcome := readEditorialIssue(t, f.current, call("issues", shown.ID))
				if outcome.IssueVersion != chosen.IssueVersion || !reflect.DeepEqual(outcome.Resolution, chosen.Resolution) {
					t.Error("reporting heard coverage and approving the take must preserve the pending remedy recheck")
				}
			})
		}
	}
}

func discoveryIssueJSON(t *testing.T, input issueInput) []byte {
	t.Helper()
	report := struct {
		issueInput
		Remedies []editorialRemedy `json:"remedies"`
	}{issueInput: input}
	for _, remedy := range input.Remedies {
		report.Remedies = append(report.Remedies, editorialRemedy{issueRemedy: remedy, AdditionalSpend: remedy.Action == "regenerate"})
	}
	body, err := json.Marshal(report)
	requireOK(t, err)
	return body
}

func discoveryState(t *testing.T, call func(...string) commandResult, commands ...string) map[string]commandResult {
	t.Helper()
	state := make(map[string]commandResult, len(commands))
	for _, command := range commands {
		result := call(strings.Fields(command)...)
		if result.status != 0 {
			t.Fatalf("could not capture %q: %s", command, result.body)
		}
		state[command] = result
	}
	return state
}

func assertDiscoveryState(t *testing.T, call func(...string) commandResult, before map[string]commandResult) {
	t.Helper()
	for command, want := range before {
		got := call(strings.Fields(command)...)
		if got.status != 0 {
			t.Errorf("could not reread %q: %s", command, got.body)
			continue
		}
		assertEditorialValue(t, command, got.body, want.body)
	}
}

func assertDiscoveryReviewState(t *testing.T, before, after commandResult) {
	t.Helper()
	assertEditorialFields(t, after.body, before.body, "approvals", "scenes")
}
