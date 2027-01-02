package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func nextInNewProcess(t *testing.T, root string, refs ...string) (commandResult, nextGuidance) {
	t.Helper()
	result := callInNewProcess(t, root, previewTime, append([]string{"next"}, refs...)...)
	return result, successJSON[nextGuidance](t, result)
}

func runGuidanceInNewProcess(t *testing.T, root string, next nextGuidance, answer func(string) string) commandResult {
	t.Helper()
	argv, input := nextStepInputs(t, next, answer, "", true)
	if slices.Contains(argv, "--project") {
		root = ""
	}
	process := newScriptProcess(t, root, previewTime, argv...)
	process.command.Stdin = strings.NewReader(input)
	requireOK(t, process.command.Start())
	return process.result(t)
}

func applyGuidanceInNewProcess(t *testing.T, root string, next nextGuidance, answer func(string) string) {
	t.Helper()
	change := onlyChange(t, decodePreview(t, runGuidanceInNewProcess(t, root, next, answer)))
	receiptOf(t, callInNewProcess(t, root, previewTime, "apply", change.ID, "--reason", "Apply the suggested review step"))
}

func hearInNewProcess(t *testing.T, root string, audio listeningAudio) {
	t.Helper()
	playbackWAV(t, audio)
	decodeHeardReport(t, callInNewProcess(t, root, previewTime, "attest", "heard", audio.ID, "--note", "Heard the suggested passage"))
}

func requireVerificationGuidance(t *testing.T, root, id string) {
	t.Helper()
	const evidence = "The repaired strike is clear in the committed audio"
	result, next := nextInNewProcess(t, root, "issue:"+id)
	if !strings.Contains(next.Script, ".verify(") {
		t.Fatalf("next must lead to recording verification of the heard passage: %s", result.body)
	}
	var fill []string
	requireOK(t, json.Unmarshal(next.Fill, &fill))
	if !slices.Contains(fill, "result") || !slices.Contains(fill, "reason") {
		t.Fatalf("verification guidance must ask for result and reason: %s", result.body)
	}
	applyGuidanceInNewProcess(t, root, next, func(name string) string {
		switch name {
		case "result":
			return "pass"
		case "reason":
			return evidence
		default:
			t.Fatalf("unexpected verification input %q", name)
			return ""
		}
	})
	issue := evalAt[json.RawMessage](t, root, previewTime, issueExpr(id))
	requireIssueText(t, issue, "closed", "pass", evidence)
	_, after := nextInNewProcess(t, root, "issue:"+id)
	if strings.Contains(after.Script, ".verify(") || strings.Contains(after.Script, "listen(") || slices.Contains(after.NextArgs, "listen") {
		t.Errorf("closed issue still offers a listening or verification step: %+v", after)
	}
}

func Test_CUE_682_NextVerifiesHeardRepairOnItsCommittedClock(t *testing.T) {
	root := shiftedIssueProject(t)
	commitIntake(t, root, nextBrief, "Complete intake")
	commitIntake(t, root, shiftedIssueRepair, "Commit the repair at 130–170 ms")

	const scope = "issue:strike"
	_, before := nextInNewProcess(t, root, scope)
	initial := guidanceAudioInNewProcess(t, root, before)
	if len(initial) != 1 {
		t.Fatalf("expected to hear one repaired scene passage, got %+v", initial)
	}
	whole := listenInStereo(t, root, initial[0])
	committed := scriptEditWAV(t, root, placementMix)
	assertSamples(t, whole.PCM, committed.PCM[130*layeredSamplesPerMS:170*layeredSamplesPerMS])

	// Playing the full check without an attestation leaves the step open.
	partial := decodeListeningPage(t, callInNewProcess(t, root, previewTime, "listen", "scene:07", "--start", "130", "--end", "150"))
	hearInNewProcess(t, root, partial.Audio)
	_, next := nextInNewProcess(t, root, scope)
	remaining := guidanceAudioInNewProcess(t, root, next)
	if len(remaining) != 1 {
		t.Fatalf("expected a listening step for the rest of the repair, got %+v", remaining)
	}
	rest := listenInStereo(t, root, remaining[0])
	assertSamples(t, rest.PCM, committed.PCM[150*layeredSamplesPerMS:170*layeredSamplesPerMS])
	hearInNewProcess(t, root, remaining[0])
	requireVerificationGuidance(t, root, "strike")
}

func Test_CUE_682_NextVerifiesAcceptOnTheOriginalAudioClock(t *testing.T) {
	root, _ := performanceEditProject(t)
	commitIntake(t, root, nextBrief, "Complete intake")
	const id = "accept-original"
	fileIssue(t, root, id, issueEvidenceAudio, 31, 67, `, remedies=["accept"], recommend="accept"`)
	chooseIssue(t, root, id, "accept", "Keep the original strike as part of the performance")
	_, next := nextInNewProcess(t, root, "issue:"+id)
	entries := guidanceAudioInNewProcess(t, root, next)
	if len(entries) != 1 {
		t.Fatalf("expected the original issue passage, got %+v", entries)
	}
	hearInNewProcess(t, root, entries[0])
	requireVerificationGuidance(t, root, id)
}

func guidanceAudioInNewProcess(t *testing.T, root string, next nextGuidance) []listeningAudio {
	t.Helper()
	return decodeNextAudio(t, next, runGuidanceInNewProcess(t, root, next, nil))
}

func Test_CUE_683_NextRepairsOverloadedSceneAndProgram(t *testing.T) {
	t.Run("scene", func(t *testing.T) {
		root := placementFixture(t, "integrated-scene@2", 19000, 11000)
		commitIntake(t, root, nextBrief, "Complete intake")
		attestNextScene(t, root, "take:keeper")
		commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="first", at_ms=90)`+"\n"+
			`scene.place(project.sound("bell").audio, id="second", at_ms=120)`, "Save the overlapping placements")
		requireOverloadGuidance(t, root, placementScene, 120, 150, 41000, []string{"check", placementScene}, placementScene)
	})

	t.Run("program", func(t *testing.T) {
		root := programFixture(t, 2)
		commitIntake(t, root, nextBrief, "Complete intake")
		programRecording(t, root, "07", 400, layeredStereo(19000, 19000))
		programRecording(t, root, "08", 400, layeredStereo(22000, 22000))
		layeredSound(t, root, "strike", 60, layeredStereo(19000, 19000))
		commitIntake(t, root, programScript+`program.place(project.sound("strike").audio, id="strike", at_ms=430)`, "Mix the strike into the program only")
		for _, scene := range []string{"scene:07", "scene:08"} {
			attestNextScene(t, root, scene)
		}
		requireOverloadGuidance(t, root, "program", 430, 490, 41000, []string{"check", "program"})
	})
}

func requireOverloadGuidance(t *testing.T, root, target string, start, end, peak int, check []string, scope ...string) {
	t.Helper()
	failure := scriptFailure(t, callInNewProcess(t, root, previewTime, check...), "MIX_OVERLOAD")
	if failure.Subject != "" && failure.Subject != target {
		t.Fatalf("the overloaded audio should be %s, got %+v", target, failure)
	}
	result, next := nextInNewProcess(t, root, scope...)
	if next.Script == "" {
		t.Fatalf("next must offer an editing script before listening, rendering or approval: %s", result.body)
	}
	requireNextTask(t, next, regexp.QuoteMeta(target)+`|scene\("07"\)`)
	if !overloadAtPosition(result, start, end) {
		t.Errorf("next must locate the overload in %d–%d ms: %s", start, end, result.body)
	}
	required := 20 * math.Log10(float64(peak)/32768)
	pattern := regexp.MustCompile(`(?i)"[a-z_]*(?:reduc|attenuat|gain_db|db_to_fit)[a-z_]*"\s*:\s*(-?\d+(?:\.\d+)?)|(-?\d+(?:\.\d+)?)\s*dB\b`)
	fits := slices.ContainsFunc(pattern.FindAllStringSubmatch(string(result.body), -1), func(match []string) bool {
		value, _ := strconv.ParseFloat(match[1]+match[2], 64)
		return math.Abs(math.Abs(value)-required) <= 0.2
	})
	if !fits {
		t.Errorf("next must give the reduction of about %.2f dB required to fit: %s", required, result.body)
	}
	applyGuidanceInNewProcess(t, root, next, func(name string) string {
		if name == "reason" {
			return "Bring the peak below full scale"
		}
		return fmt.Sprintf("%.3f", -required-0.01)
	})
	successJSON[json.RawMessage](t, callInNewProcess(t, root, previewTime, check...))
	successJSON[json.RawMessage](t, callInNewProcess(t, root, previewTime, "render", target))
}

func Test_CUE_684_NextFollowsAgentRevisionUntilChangedOrApproved(t *testing.T) {
	for _, finish := range []string{"edit", "approve"} {
		t.Run(finish, func(t *testing.T) {
			root := authoringProject(t)
			commitIntake(t, root, `project.add_voice("keeper", name="Keeper", direction="Quiet and steady")`, "Add the voice to review")
			const request = "Make the keeper's direction more urgent"
			commitIntake(t, root, stageDecision(decisionVoice, "revise", request), "Record the agent's revision request")
			requireApprovalState(t, root, decisionVoice, "revision_requested")
			version := approvalVersion(t, root, decisionVoice)
			result, next := nextInNewProcess(t, root, decisionVoice)
			if !strings.Contains(next.Script, "project.decisions") {
				t.Fatalf("next must offer a revision script that reads the agent's decision: %s", result.body)
			}
			requireNextTask(t, next, `voice:keeper|voice\("keeper"\)`)
			commitIntake(t, root, titleEdit("An unrelated title"), "Change the brief while the revision is pending")
			_, next = nextInNewProcess(t, root, decisionVoice)
			if !strings.Contains(next.Script, "project.decisions") {
				t.Fatalf("unrelated edits must preserve the revision task: %+v", next)
			}
			if finish == "edit" {
				applyGuidanceInNewProcess(t, root, next, func(string) string { return "Speak with greater urgency" })
				if got := approvalVersion(t, root, decisionVoice); got == version {
					t.Error("applying the suggested revision must change the version of the voice")
				}
				_, approval := nextInNewProcess(t, root, decisionVoice)
				applyGuidanceInNewProcess(t, root, approval, func(string) string { return "Approve the revised voice" })
			} else {
				approveDecisionTargets(t, root, decisionVoice)
				if got := approvalVersion(t, root, decisionVoice); got != version {
					t.Errorf("approval changed the version of the voice from %q to %q", version, got)
				}
			}
			requireApprovalState(t, root, decisionVoice, "approved")
			_, after := nextInNewProcess(t, root, decisionVoice)
			if strings.Contains(after.Script, "project.decisions") {
				t.Errorf("next still asks to revise the approved voice: %+v", after)
			}
		})
	}
}

func Test_CUE_636_NextRanksAgentRevisionWithApprovals(t *testing.T) {
	root := nextPriorityProject(t, 2)
	for _, ref := range []string{"take:chapter-07", "scene:07", "take:chapter-08", "scene:08"} {
		attestNextScene(t, root, ref)
	}
	approveDecisionTargets(t, root, decisionVoice, decisionScript, "take:chapter-07", "script:08", "take:chapter-08")
	commitIntake(t, root, stageDecision(decisionScene, "revise", "The agent asks to tighten the first chapter"), "Save the agent's revision request")
	_, next := nextInNewProcess(t, root)
	if !slices.Contains(next.NextArgs, "render") {
		t.Fatalf("render should rank above the agent's revision, got %+v", next)
	}
	render := programRenderRef(t, renderProgram(t, root))
	attestNextScene(t, root, render)
	producerArgs := attestDecisionArgs("scene:08", "revise", "The producer requests a clearer second chapter")
	successJSON[json.RawMessage](t, callInNewProcess(t, root, previewTime.Add(time.Second), producerArgs...))
	_, next = nextInNewProcess(t, root)
	requireNextTask(t, next, `scene:08|scene\("08"\)`)
	if !strings.Contains(strings.ToLower(next.Task), "revis") {
		t.Errorf("the producer's revision should rank above the agent's revision: %+v", next)
	}
	successJSON[json.RawMessage](t, attestDecision(t, root, previewTime.Add(2*time.Second), "scene:08", "approve", "The producer approves the second chapter"))
	_, next = nextInNewProcess(t, root)
	requireNextTask(t, next, `scene:07|scene\("07"\)`)
	if !strings.Contains(next.Script, "project.decisions") {
		t.Errorf("next should return to the agent's revision after the producer's is resolved: %+v", next)
	}
}
