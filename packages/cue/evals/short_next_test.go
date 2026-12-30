package evals_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"
)

func approvalBook(t *testing.T, n int) (string, projectIdentity, func(...string) commandResult) {
	root, current, source := sceneBookProject(t, "integrated-scene@2")
	for i := 1; i <= n; i++ {
		current = writeBookScene(t, current, fmt.Sprintf("%02d", i), readyScene(source))
	}
	h := newQuoteHost(t, root)
	return source, current, func(args ...string) commandResult { return h.call(t, "", args...) }
}
func Test_CUE_293_ApprovalLimit(t *testing.T) {
	for _, n := range []int{1, 6} {
		_, current, call := approvalBook(t, n)
		full := editorialField[[]approvalStatus](t, call("status").body, "approvals")
		shown := readOperationalNext(t, current, call("next")).Approvals
		if (len(full) > 10) != (n == 6) || len(shown) != min(len(full), 10) {
			t.Errorf("got %d out of %d", len(shown), len(full))
		}
		if n == 1 && !reflect.DeepEqual(full, shown) {
			t.Error("small list changed")
		}
		for _, a := range shown {
			if !slices.ContainsFunc(full, func(b approvalStatus) bool { return reflect.DeepEqual(a, b) }) {
				t.Errorf("different entry: %+v", a)
			}
		}
	}
}
func Test_CUE_294_ApprovalCounts(t *testing.T) {
	for _, n := range []int{1, 7} {
		_, current, call := approvalBook(t, n)
		approveTarget(t, current, call, "script:01")
		full := editorialField[[]approvalStatus](t, call("status").body, "approvals")
		counts := map[string]int{}
		for _, s := range full {
			counts[s.State]++
		}
		var summary struct {
			Total   int
			Omitted *int
			States  map[string]int
			Show    []string `json:"show_args"`
		}
		requireOK(t, json.Unmarshal(editorialField[json.RawMessage](t, call("next").body, "approval_summary"), &summary))
		if summary.Total != len(full) || summary.Omitted == nil || *summary.Omitted != max(0, len(full)-10) || !reflect.DeepEqual(summary.States, counts) {
			t.Fatalf("wrong summary: %+v", summary)
		}
		if len(full) > 10 {
			t.Chdir(t.TempDir())
			got := runStrategyCommand(t, "", summary.Show...)
			assertLedgerSuccess(t, got, current)
			if !reflect.DeepEqual(editorialField[[]approvalStatus](t, got.body, "approvals"), full) {
				t.Error("show_args lost entries")
			}
		}
	}
}
func Test_CUE_295_PrioritizeRelevantApprovals(t *testing.T) {
	source, current, call := approvalBook(t, 5)
	approveTarget(t, current, call, "voice:dispatcher")
	approveTarget(t, current, call, "script:01")
	approveTarget(t, current, call, "script:02")
	doc := readyScene(source)
	doc.Cues[1].Text = "The ferry is late."
	current = writeBookScene(t, current, "01", doc, "--base", current.Revision)
	for _, target := range []string{"script:05", "script:03"} {
		a := readApproval(t, current, call("status"), target, "pending")
		assertLedgerSuccess(t, call(decideArgs(a, "revise", "producer", "Change the ending.")...), current)
	}
	full := editorialField[[]approvalStatus](t, call("status").body, "approvals")
	readApproval(t, current, call("status"), "script:01", "stale")
	step := readOperationalNext(t, current, call("next"))
	if !resumeTargets(step.NextArgs, "script:05", "history") {
		t.Fatalf("wrong action %v", step.NextArgs)
	}
	var groups [6][]approvalStatus
	for _, a := range full {
		rank := 5
		switch {
		case a.Target == "script:05":
			rank = 0
		case a.State == "revision_requested":
			rank = 1
		case a.State == "stale":
			rank = 2
		case a.State == "pending" && len(a.Blockers) == 0:
			rank = 3
		case a.State == "pending":
			rank = 4
		}
		groups[rank] = append(groups[rank], a)
	}
	for i, g := range groups {
		if len(g) == 0 {
			t.Fatalf("missing priority group %d: %+v", i, full)
		}
	}
	want := slices.Concat(groups[:]...)
	if len(full) <= 10 || !reflect.DeepEqual(step.Approvals, want[:10]) {
		t.Errorf("unexpected approval selection %+v", step.Approvals)
	}
}

func Test_CUE_296_CompactNextKeepsAdvice(t *testing.T) {
	relay := openRouterRelay(t)
	f := newProgramFixture(t, "integrated-scene@1")
	for _, id := range []string{"extra", "understudy"} {
		card := voiceCard{Name: id, Direction: "Whisper."}
		path := sceneInput(t, card)
		f.current, _ = importVoice(t, f.current, path, id, card, "--project", f.root)
	}
	h := newQuoteHost(t, f.root)
	h.at = f.now
	fundSpendProject(t, h, f.current)
	var q recordingQuoteJob
	requireOK(t, json.Unmarshal(h.call(t, "", "cast", "01", "answer", "Speak softly.").body, &q))
	job, hold := resumeOrder(t, h, &f.current, q, func() (*http.Response, error) { return openRouterAudioResponse(relay, ""), nil })
	call := func(args ...string) commandResult { return f.call(t, args...) }
	other := f.scenes[1].take
	report := bellIssue(other)
	report.ID = "echo"
	report.Recommendation = "regenerate"
	issue := fileEditorialIssue(t, reviewFixture{current: f.current, take: other}, call, report, "regenerate", true, true)
	master := f.render(t, "render", "program")
	step := readOperationalNext(t, f.current, call("next"))
	if len(step.Approvals) != 10 || step.Actor != "agent" || step.Reason == "" || !resumeTargets(step.NextArgs, job.Ref, "charge") || len(step.OpenIssues) != 1 || step.OpenIssues[0].ID != issue.ID {
		t.Errorf("incomplete advice: %+v", step)
	}
	for _, cat := range []string{"billing", "editorial", "production", "approvals"} {
		if !slices.Contains(step.OpenCategories, cat) {
			t.Error(cat)
		}
	}
	assertResumeExposure(t, step, job, hold)
	assertHandoffMaster(t, step.Delivery, "", master.Digest, master.Manifest, false)
}
