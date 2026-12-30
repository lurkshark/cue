package evals_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func crowd(t *testing.T, preset string, n int, attach bool) *wireSceneFixture {
	f := newWireScene(t, preset)
	for i := 3; i <= n; i++ {
		id := fmt.Sprintf("crew-%d", i)
		f.addVoice(t, id, "fish-"+id)
		f.doc.Cues = append(f.doc.Cues, spokenCue(id, id, "All clear."))
		f.doc.Turns = append(f.doc.Turns, sceneTurn{Cue: id, Delivery: "Softly."})
	}
	if attach {
		permitCrowd(t, f, n)
	}
	f.save(t)
	return f
}
func permitCrowd(t *testing.T, f *wireSceneFixture, n int) {
	f.permit(t, "pilot", 2*reelRate, 2000)
	f.permit(t, "dispatcher", 2*reelRate, 2100)
	for i := 3; i <= n; i++ {
		f.permit(t, fmt.Sprintf("crew-%d", i), 2*reelRate, int16(2200+i*100))
	}
}
func hostedCrowd(t *testing.T, f *wireSceneFixture) recordingQuoteJob {
	result := f.host.call(t, `report(production.quote(production.compile(project.scene("01"))[0]).summary())`, "run", "-")
	assertLedgerSuccess(t, result, f.current)
	var row recordingQuoteJob
	requireOK(t, json.Unmarshal(authoringReports(t, result, 1)[0], &row))
	return row
}
func checkCrowdFacts(t *testing.T, reason, provider string, limit int) {
	t.Helper()
	for _, n := range []int{limit, limit + 1} {
		if !regexp.MustCompile(`(^|\s)` + strconv.Itoa(n) + `\b`).MatchString(reason) {
			t.Errorf("missing count %d in %q", n, reason)
		}
	}
	want := []string{provider, "pilot", "dispatcher"}
	for i := 3; i <= limit+1; i++ {
		want = append(want, fmt.Sprintf("crew-%d", i))
	}
	for _, part := range want {
		if !strings.Contains(strings.ToLower(reason), part) {
			t.Errorf("missing %q in %q", part, reason)
			break
		}
	}
}
func Test_CUE_277_RefuseExcessCast(t *testing.T) {
	f := crowd(t, "integrated-scene@2", 4, false)
	check := func(row recordingQuoteJob) {
		if row.Action != "blocked" || row.Quote != "" {
			t.Errorf("should block before quote: %+v", row)
		}
		checkCrowdFacts(t, row.Reason, "openrouter", 3)
	}
	for _, attach := range []bool{false, true} {
		if attach {
			permitCrowd(t, f, 4)
		}
		q := readSceneQuote(t, f.current, f.call(t, "estimate", "01"))
		assertNewQuoteSpend(t, q, 0, 0)
		check(q.Jobs[0])
	}
	check(hostedCrowd(t, f))
}
func Test_CUE_278_ForecastCrowdedDrafts(t *testing.T) {
	f := crowd(t, "integrated-fal@1", 7, false)
	f.doc.Draft = true
	f.current = writeBookScene(t, f.current, "02", f.doc)
	s := (&scriptForecastFixture{root: f.root, current: f.current}).estimate(t)
	if s.TotalMicros != nil || s.UnknownJobs == nil || *s.UnknownJobs != 2 || len(s.BlockedScenes) != 2 || s.BlockedScenes[0].Scene != "scene:01" || s.BlockedScenes[1].Scene != "scene:02" {
		t.Fatalf("forecast: %+v", s)
	}
	for _, b := range s.BlockedScenes {
		checkCrowdFacts(t, b.Reason, "fal", 6)
	}
}
func Test_CUE_279_CountDistinctSpeakingVoices(t *testing.T) {
	for preset, limit := range map[string]int{"integrated-scene@2": 3, "integrated-fal@1": 6} {
		f := crowd(t, preset, limit, true)
		q := f.host.issuePerformance(t, f.current)
		if len(q.References) != limit || q.References[0].Voice != "pilot" || q.References[1].Voice != "dispatcher" {
			t.Fatal(q.References)
		}
		for i := 3; i <= limit; i++ {
			if q.References[i-1].Voice != fmt.Sprintf("crew-%d", i) {
				t.Fatal(q.References)
			}
		}
		f.addSpeaker(t, limit+1)
		f.save(t)
		row := readSceneQuote(t, f.current, f.call(t, "estimate", "01")).Jobs[0]
		if row.Action != "blocked" {
			t.Errorf("accepted %d voices", limit+1)
		}
		checkCrowdFacts(t, row.Reason, q.Provider, limit)
	}
	f := crowd(t, "layered-scene@2", 7, false)
	if q := readSceneQuote(t, f.current, f.call(t, "estimate", "01")).Jobs[0]; q.Action != "record" || q.Quote == "" {
		t.Fatal(q)
	}
}
func Test_CUE_280_ExistingWork(t *testing.T) {
	f := crowd(t, "integrated-scene@1", 4, true)
	f.creativeJobs(t, "performance")
	request := exportReuseRequests(t, f.current, "01")["performance"]
	take, _ := importReuseTake(t, &f.current, "01", "performance", "outside", 2400)
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	check := func(action string) {
		for _, q := range []recordingQuoteJob{readSceneQuote(t, f.current, f.call(t, "estimate", "01")).Jobs[0], hostedCrowd(t, f)} {
			if q.Action != action || q.Quote != "" {
				t.Errorf("want %s, got %+v", action, q)
			}
		}
	}
	check("reuse")
	f, order := olderCrowdQuote(t)
	db := catalogVersionDB(t, f.root)
	_, err := db.Exec(`INSERT INTO spend_attempts(ref,project_id,quote_id,grant_id,hold_micros)
 SELECT 'job:prior',project_id,quote_id,id,reserve_micros FROM spend_grants WHERE id=?`, order.grant.ID)
	requireOK(t, err)
	_, err = db.Exec(`INSERT INTO spend_submissions(ref,job,provider,request_digest,status) VALUES ('job:prior','performance','openrouter',?,'reserved')`, order.quote.RequestDigest)
	requireOK(t, err)
	requireOK(t, db.Close())
	check("pending")
}

// Model the quote an earlier release could issue. Use real compiled inputs
// and permissions, replacing only the cast in a current, unexpired quote.
func olderCrowdQuote(t *testing.T) (*wireSceneFixture, reservationOrder) {
	t.Helper()
	f := crowd(t, "integrated-scene@1", 3, true)
	q := f.host.issuePerformance(t, f.current)
	f.addSpeaker(t, 4)
	f.save(t)
	var request seedJob
	requireOK(t, json.Unmarshal(exportReuseRequests(t, f.current, "01")["performance"], &request))
	q.RequestDigest, q.References = request.RequestDigest, request.References
	db := catalogVersionDB(t, f.root)
	var revisions []string
	for i, r := range request.References {
		request.References[i].Data = ""
		var rev string
		requireOK(t, db.QueryRow("SELECT revision FROM voice_generation_events WHERE voice_id=? ORDER BY position DESC LIMIT 1", r.Voice).Scan(&rev))
		revisions = append(revisions, rev)
	}
	payload, err := json.Marshal(request)
	requireOK(t, err)
	refs, err := json.Marshal(request.References)
	requireOK(t, err)
	perms, err := json.Marshal(revisions)
	requireOK(t, err)
	_, err = db.Exec(`UPDATE recording_quotes SET summary=json_set(summary,'$.request_digest',?,'$.references',json(?)),
 inputs=json_set(inputs,'$.Request',json(?),'$.PermissionRevisions',json(?)) WHERE id=?`, q.RequestDigest, string(refs), string(payload), string(perms), q.Quote)
	requireOK(t, err)
	requireOK(t, db.Close())
	assertLedgerSuccess(t, f.call(t, "budget", "--set", "1000000"), f.current)
	grant := grantOpenRouterQuote(t, f.host, f.current, q, f.host.at.Add(20*time.Minute))
	return f, reservationOrder{q, grant}
}

func Test_CUE_281_WireAndOldQuote(t *testing.T) {
	check := func(result commandResult, via, limit string) {
		assertPlaybackFailure(t, result, "INVALID_WIRE_REFERENCES")
		diag := editorialField[map[string]string](t, result.body, "error")
		for _, s := range []string{diag["message"], diag["hint"]} {
			lower := strings.ToLower(s)
			if !strings.Contains(lower, via) || !strings.Contains(lower, limit) || !strings.Contains(lower, "split") && !strings.Contains(lower, "strategy") {
				t.Errorf("missing %s limit and remedy: %q", via, s)
			}
		}
	}
	f, order := olderCrowdQuote(t)
	before := f.call(t, "budget")
	result := callOpenRouter(t, f.host, quoteEvalOpenRouterKey, priceTransport(func(*http.Request) (*http.Response, error) { t.Fatal("sent request"); return nil, nil }), "", order.args()...)
	check(result, "openrouter", "3")
	assertEquivalentWorkflowResults(t, before, f.call(t, "budget"))
	if len(readSubmitJobs(t, f.call(t, "jobs"), f.current)) != 0 {
		t.Fatal("reserved rejected job")
	}
	check(f.call(t, "compile", "01", "--wire", "--out", filepath.Join(t.TempDir(), "or.json")), "openrouter", "3")
	f = crowd(t, "integrated-fal@1", 7, true)
	check(f.call(t, "compile", "01", "--wire", "--out", filepath.Join(t.TempDir(), "fal.json")), "fal", "6")
}
func Test_CUE_282_IntegratedVoiceGuidance(t *testing.T) {
	for id, n := range map[string]string{"integrated-scene@1": "3", "integrated-scene@2": "3", "integrated-fal@1": "6"} {
		s := showStrategy(t, id).ReferenceRequirements
		if !strings.Contains(s, n) || !strings.Contains(s, "speaking voice") {
			t.Errorf("%s missing limit: %s", id, s)
		}
	}
}
