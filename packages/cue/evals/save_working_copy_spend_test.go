package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_148_SaveDoesNotDuplicateSpendableBalance(t *testing.T) {
	requireSaveSpendCommand(t, "budget")
	parent := newStagePerformance(t)
	const limit = 250_000
	setSavedProjectBudget(t, parent, limit)
	before := readSavedProjectBudget(t, parent)
	if want := (savedProjectBudget{Limit: limit, Available: limit}); before != want {
		t.Fatalf("parent budget before saving = %+v, want %+v", before, want)
	}

	child := saveWorkingCopy(t, parent, "unfunded-copy", saveScript(t, saveNoChanges))
	if after := readSavedProjectBudget(t, parent); after != before {
		t.Errorf("saving changed the parent's budget from %+v to %+v", before, after)
	}
	if copied := readSavedProjectBudget(t, child); copied != (savedProjectBudget{}) {
		t.Errorf("the saved project must start with zero limit, available balance, and holds, got %+v", copied)
	}
}

func Test_CUE_148_FundedSaveRejectsLiveParentGrant(t *testing.T) {
	requireSaveSpendCommand(t, "submit", "q_19cs", "--grant", "g_6k")
	parent := newStagePerformance(t)
	// Quote a committed scene without a selected recording. Its only speaker
	// has an explicitly permitted, nonsilent reference of sufficient duration.
	const scene = "02"
	opening := showBookScene(t, parent.current, "scene:01", "--project", parent.root)
	doc := sceneDocument{
		Title: "A new call from the harbor", Source: opening.Source, Beat: "The dispatcher asks for a bearing.",
		Cues:  []sceneCue{{ID: "bearing", Kind: "dialogue", Voice: "dispatcher", Text: "Can you tell me where the harbor light is?"}},
		Turns: []sceneTurn{{Cue: "bearing", Delivery: "Ask calmly over the radio."}},
	}
	parent.current = assertSceneWrite(t, parent.current, parent.call(t, "import", "scene", sceneInput(t, doc), "--id", scene))
	reference := filepath.Join(t.TempDir(), "dispatcher.wav")
	const rate = 48_000
	requireOK(t, os.WriteFile(reference, pcm16WAV(rate, 2, listenStereoSamples(3*rate)), 0o644))
	parent.current = assertSceneWrite(t, parent.current, parent.call(t,
		"reference", reference, "--voice", "dispatcher", "--purpose", "generation", "--permit-generation"))

	const limit = 250_000
	setSavedProjectBudget(t, parent, limit)
	parentQuote := quoteSavedProjectScene(t, parent, scene)
	expires := parent.now.Add(30 * time.Minute)
	parentGrant := grantSavedProjectQuote(t, parent, parentQuote, expires)
	before := readSavedProjectBudget(t, parent)
	if want := (savedProjectBudget{Limit: limit, Available: limit}); before != want {
		t.Fatalf("issuing a grant must leave the funded parent's available balance and holds intact, got %+v", before)
	}

	child := saveWorkingCopy(t, parent, "funded-copy", saveScript(t, saveNoChanges))
	if after := readSavedProjectBudget(t, parent); after != before {
		t.Errorf("saving a project with a live grant changed its budget from %+v to %+v", before, after)
	}
	if copied := readSavedProjectBudget(t, child); copied != (savedProjectBudget{}) {
		t.Fatalf("the saved project inherited a budget: %+v", copied)
	}
	setSavedProjectBudget(t, child, limit)
	childQuote := quoteSavedProjectScene(t, child, scene)
	if childQuote.RequestDigest != parentQuote.RequestDigest {
		t.Fatalf("fresh child quote changed the parent grant's request inputs: parent %q, child %q",
			parentQuote.RequestDigest, childQuote.RequestDigest)
	}
	childBefore := readSavedProjectBudget(t, child)
	if childBefore.Available < childQuote.Reserve || childBefore.Held != 0 {
		t.Fatalf("child must be funded and hold-free before submit, got %+v for reserve %d", childBefore, childQuote.Reserve)
	}
	jobsBefore := child.call(t, "jobs")
	assertLedgerSuccess(t, jobsBefore, child.current)

	transport := &saveSpendTransport{}
	var out, errOut bytes.Buffer
	status := cue.RunWith([]string{"--project", child.root, "submit", childQuote.ID, "--grant", parentGrant},
		strings.NewReader(""), &out, &errOut, func(key string) string {
			if key == "OPENROUTER_API_KEY" {
				return "cue-eval-fake-openrouter-key"
			}
			return playbackEnv(child.cache)(key)
		}, func() time.Time { return child.now }, transport)
	rejected := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
	assertInterviewRejection(t, rejected)
	if rejected.Error.Code != "GRANT_NOT_FOUND" {
		t.Errorf("submit must reject the foreign grant, got %s", rejected.body)
	}
	assertSceneErrorSubject(t, rejected, parentGrant)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("rejected child submission made %d provider requests", calls)
	}
	if after := readSavedProjectBudget(t, child); after != childBefore {
		t.Errorf("rejected child submission changed its budget from %+v to %+v", childBefore, after)
	}
	assertEquivalentWorkflowResults(t, jobsBefore, child.call(t, "jobs"))
	if after := readSavedProjectBudget(t, parent); after != before {
		t.Errorf("rejected child submission changed the parent's budget from %+v to %+v", before, after)
	}

	// Issuance for the exact child quote confirms that it is eligible in
	// the child and that the rejected submission did not consume it.
	grantSavedProjectQuote(t, child, childQuote, expires)
}

func requireSaveSpendCommand(t *testing.T, command string, operands ...string) {
	t.Helper()
	help := runRecordingCommand(t, "help", command)
	if help.status == 0 {
		return
	}
	var diagnostic struct{ Error struct{ Message string } }
	requireOK(t, json.Unmarshal(help.body, &diagnostic))
	if help.Error.Code == "USAGE" && diagnostic.Error.Message == fmt.Sprintf("Unknown help topic %q.", command) {
		// Check dispatch too. A present command with missing help must fail
		// this eval. The exact project override cannot open any production.
		absent := filepath.Join(t.TempDir(), "absent")
		probe := runRecordingCommand(t, append([]string{"--project", absent, command}, operands...)...)
		unknown := runRecordingCommand(t, "--project", absent, "cue-eval-unknown-command")
		if probe.status != 0 && probe.status == unknown.status && bytes.Equal(probe.body, unknown.body) {
			t.Skipf("cue %s is not yet a public command", command)
		}
		t.Fatalf("cue %s dispatch differs from an unknown command but its help is missing: %s", command, probe.body)
	}
	t.Fatalf("cue help %s failed: %s", command, help.body)
}

type savedProjectBudget struct {
	Limit     int64
	Available int64
	Held      int64
}

func setSavedProjectBudget(t *testing.T, f *stagePerformanceFixture, limit int64) {
	t.Helper()
	result := f.call(t, "budget", "--set", strconv.FormatInt(limit, 10))
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}

func readSavedProjectBudget(t *testing.T, f *stagePerformanceFixture) savedProjectBudget {
	t.Helper()
	result := f.call(t, "budget")
	assertLedgerSuccess(t, result, f.current)
	var view struct {
		Limit     *int64 `json:"limit_micros"`
		Available *int64 `json:"available_micros"`
		Held      *int64 `json:"held_micros"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Limit == nil || view.Available == nil || view.Held == nil {
		t.Fatalf("budget must report its limit, available balance and holds in integer USD micros: %s", result.body)
	}
	return savedProjectBudget{Limit: *view.Limit, Available: *view.Available, Held: *view.Held}
}

type savedProjectQuote struct {
	ID            string `json:"quote"`
	Provider      string `json:"provider"`
	RequestDigest string `json:"request_digest"`
	Reserve       int64  `json:"reserve_micros"`
}

func quoteSavedProjectScene(t *testing.T, f *stagePerformanceFixture, scene string) savedProjectQuote {
	t.Helper()
	result := f.call(t, "estimate", scene)
	assertLedgerSuccess(t, result, f.current)
	var view struct{ Jobs []savedProjectQuote }
	requireOK(t, json.Unmarshal(result.body, &view))
	if len(view.Jobs) != 1 {
		t.Fatalf("expected a single integrated performance job: %s", result.body)
	}
	quote := view.Jobs[0]
	if quote.ID == "" || quote.Provider != "openrouter" || quote.RequestDigest == "" || quote.Reserve <= 0 {
		t.Fatalf("expected a priced OpenRouter quote on the committed scene: %s", result.body)
	}
	return quote
}

func grantSavedProjectQuote(t *testing.T, f *stagePerformanceFixture, quote savedProjectQuote, expires time.Time) string {
	t.Helper()
	result := f.call(t, "grant", quote.ID, "--reserve", strconv.FormatInt(quote.Reserve, 10),
		"--expires", expires.UTC().Format(time.RFC3339), "--reason", "Producer authorized this offline evaluation quote.")
	assertLedgerSuccess(t, result, f.current)
	var view struct{ ID string }
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.ID == "" {
		t.Fatalf("grant must return its ID: %s", result.body)
	}
	return view.ID
}

type saveSpendTransport struct{ calls atomic.Int64 }

func (s *saveSpendTransport) RoundTrip(*http.Request) (*http.Response, error) {
	s.calls.Add(1)
	return nil, errors.New("offline save eval rejected unexpected provider traffic")
}
