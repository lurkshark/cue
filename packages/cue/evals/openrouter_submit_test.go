package evals_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_190_SubmissionRevalidatesBeforeCreatingAnAttempt(t *testing.T) {
	for _, name := range []string{"credentials", "budget", "quote expiry", "grant scope", "policy", "committed edit"} {
		t.Run(name, func(t *testing.T) {
			f, host := newSpendScene(t)
			quote := host.issuePerformance(t, f.current)
			expiry := time.UnixMilli(quote.ExpiresAt).Add(time.Minute)
			grant := grantOpenRouterQuote(t, host, f.current, quote, expiry)
			key := quoteEvalOpenRouterKey
			var code, subject, recovery string
			switch name {
			case "credentials":
				key = ""
				recovery = `OPENROUTER_API_KEY`
			case "budget":
				// Enough for the estimate, but one micro short of the actual grant.
				limit := grant.ReserveMicros - 1
				assertSpendBudget(t, host.call(t, "", "budget", "--set", strconv.FormatInt(limit, 10)), f.current,
					spendBudget{limit: limit, available: limit})
				code, recovery = "INSUFFICIENT_BUDGET", `(?i)budget`
			case "quote expiry":
				host.at = time.UnixMilli(quote.ExpiresAt)
				code, subject, recovery = "QUOTE_EXPIRED", quote.Quote, `(?i)refresh|estimate`
			case "grant scope":
				other := readQuoteInspection(t, f.current, host.call(t, "", "cast", "01", "open", castingDirection))
				if other.RequestDigest == quote.RequestDigest {
					t.Fatal("the audition and performance need distinct fingerprints")
				}
				grant = grantOpenRouterQuote(t, host, f.current, other, expiry)
				recovery = `(?i)grant|authoriz`
			case "policy":
				f.current = assertSceneWrite(t, f.current, host.call(t, "", "answer", "editorial_policy", "consultative",
					"--reason", "The producer will reaffirm authorizations under the new policy."))
				recovery = `(?i)policy|producer`
			case "committed edit":
				budget, jobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
				transport := &saveSpendTransport{}
				edit := callOpenRouter(t, host, key, transport, `project.scene("01").line("close").set_text("The gate finally opened.")`,
					"run", "--apply", "--key", "openrouter-revise-final-line", "--reason", "Clarify the last line.", "-")
				f.current = assertSceneWrite(t, f.current, edit)
				if calls := transport.calls.Load(); calls != 0 {
					t.Errorf("committing a local script edit made %d provider requests", calls)
				}
				assertSubmitSnapshot(t, budget, host.call(t, "", "budget"))
				assertSubmitSnapshot(t, jobs, host.call(t, "", "jobs"))
				if fresh := host.issuePerformance(t, f.current); fresh.RequestDigest == quote.RequestDigest {
					t.Fatal("the committed edit must change the effective request fingerprint")
				}
				code, subject, recovery = "QUOTE_STALE", quote.Quote, `(?i)refresh|estimate`
			}
			rejected := assertSubmitPreflight(t, host, f.current, key, quote, grant)
			if code != "" {
				assertPlaybackFailure(t, rejected, code)
			}
			if subject != "" {
				assertSceneErrorSubject(t, rejected, subject)
			}
			assertSubmitRecovery(t, rejected, recovery)
		})
	}
}

func Test_CUE_190_WithdrawalRevokesTheOldGrantAcrossIdenticalReattachment(t *testing.T) {
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	local, _ := importReuseTake(t, &f.current, "01", "performance", "local-before-withdrawal", 3200)
	old := host.issuePerformance(t, f.current)
	expiry := host.at.Add(30 * time.Minute)
	grant := grantOpenRouterQuote(t, host, f.current, old, expiry)
	other := readQuoteInspection(t, f.current, host.call(t, "", "test-line", "01", "reply"))
	otherGrant := grantOpenRouterQuote(t, host, f.current, other, expiry)
	dispatcher := host.call(t, "", "show", "voice:dispatcher")
	localBefore := host.call(t, "", "show", local.Ref)
	withdraw := func() {
		t.Helper()
		f.current = assertSceneWrite(t, f.current, host.call(t, "", "reference", "--voice", "pilot",
			"--withdraw-generation", "--base", f.current.Revision, "--reason", "The pilot withdrew sample permission."))
	}
	assertLocal := func() {
		t.Helper()
		assertSubmitSnapshot(t, dispatcher, host.call(t, "", "show", "voice:dispatcher"))
		assertSubmitSnapshot(t, localBefore, host.call(t, "", "show", local.Ref))
		assertRecordingReport(t, f.current, "01", host.call(t, "", "check", "01"), currentRecording("performance", local))
		assertSubmitPlayback(t, host, f.current, local.Ref, local.Digest)
	}
	withdraw()
	rejected := assertSubmitPreflight(t, host, f.current, quoteEvalOpenRouterKey, old, grant)
	assertSubmitRecovery(t, rejected, `(?i)\brecast\b|\bcue\s+(?:cast|cast-reference|reference)\b|--permit-generation`)
	if !regexp.MustCompile(`\bpilot\b`).Match(rejected.body) {
		t.Errorf("withdrawal must name the affected pilot, got %s", rejected.body)
	}
	assertLocal()

	f.permit(t, "pilot") // Reattach the exact original PCM with fresh permission.
	fresh := host.issuePerformance(t, f.current)
	freshGrant := grantOpenRouterQuote(t, host, f.current, fresh, expiry)
	if fresh.RequestDigest != old.RequestDigest || fresh.Quote == old.Quote ||
		freshGrant.References[0].PermissionRevision == grant.References[0].PermissionRevision ||
		freshGrant.References[1] != grant.References[1] {
		t.Fatalf("reattachment must restore the same model inputs with a new pilot permission and the same dispatcher permission, got %+v and %+v", freshGrant, grant)
	}
	assertQuoteRefresh(t, readQuoteInspection(t, f.current, host.call(t, "", "show", old.Quote)), "stale")
	assertSubmitPreflight(t, host, f.current, quoteEvalOpenRouterKey, old, grant)
	assertSubmitPreflight(t, host, f.current, quoteEvalOpenRouterKey, fresh, grant)
	assertLocal()

	// The prior dispatcher-only grant is still usable. Its attempt and hold
	// survive another withdrawal and rejection of the pilot's old grant.
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, priceTransport(func(*http.Request) (*http.Response, error) {
		return openRouterAudioResponse(relay, ""), nil
	}), "", "submit", other.Quote, "--grant", otherGrant.ID)
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
	budget, jobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
	if len(readSubmitJobs(t, jobs, f.current)) != 1 {
		t.Fatalf("expected a durable, unrelated billing record, got %s", jobs.body)
	}
	withdraw()
	assertSubmitPreflight(t, host, f.current, quoteEvalOpenRouterKey, old, grant)
	assertSubmitSnapshot(t, budget, host.call(t, "", "budget"))
	assertSubmitSnapshot(t, jobs, host.call(t, "", "jobs"))
	assertLocal()
}

func Test_CUE_191_SubmitPostsOnlyTheCompiledBodyAfterDurableReservation(t *testing.T) {
	relay := openRouterRelay(t)
	for _, preset := range []string{"integrated-scene@1", "layered-scene@1"} {
		t.Run(preset, func(t *testing.T) {
			f := newWireScene(t, preset)
			f.permit(t, "pilot", 2*reelRate, 3700)
			f.permit(t, "dispatcher", 3*reelRate, 2400)
			f.save(t)
			fundSpendProject(t, f.host, f.current)
			estimate := readSceneQuote(t, f.current, f.call(t, "estimate", "01"))
			if preset == "integrated-scene@1" {
				jobs := indexQuoteJobs(t, estimate, "performance")
				submitCompiledOpenRouterJob(t, f, jobs["performance"], f.export(t, "01", "performance")[0], relay, "fixture-seed-generation")
				return
			}
			jobs := indexQuoteJobs(t, estimate, "performance", "room", "bell")
			wire := f.export(t, "01", "performance", "room", "bell")
			t.Run("dialogue", func(t *testing.T) {
				f.current, _ = submitCompiledOpenRouterJob(t, f, jobs["performance"], wire[0], relay, "")
			})
			t.Run("isolated sound", func(t *testing.T) {
				f.current, _ = submitCompiledOpenRouterJob(t, f, jobs["bell"], wire[2], relay, "fixture-sound-generation")
			})
		})
	}
}

func Test_CUE_191_BuiltCueSubmitsThroughTheOpenRouterAdapter(t *testing.T) {
	dir := t.TempDir()
	binary := buildCueWithOpenRouterTransport(t, dir)
	capture := filepath.Join(dir, "requests.http")
	relayPath, err := filepath.Abs("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	relay, err := os.ReadFile(relayPath)
	requireOK(t, err)

	f := newWireScene(t, "integrated-scene@1")
	f.permit(t, "pilot", 2*reelRate, 3700)
	f.permit(t, "dispatcher", 3*reelRate, 2400)
	f.save(t)
	fundSpendProject(t, f.host, f.current)
	// The built executable uses the process clock. Issue the quote and grant on that clock.
	f.host.at = time.Now().UTC()
	quote := f.host.issuePerformance(t, f.current)
	wire := f.export(t, "01", "performance")[0]
	grant := grantOpenRouterQuote(t, f.host, f.current, quote, f.host.at.Add(30*time.Minute))
	call := func(args ...string) commandResult {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, append([]string{"--project", f.root}, args...)...)
		cmd.Env = []string{
			"OPENROUTER_API_KEY=" + quoteEvalOpenRouterKey,
			"XDG_CACHE_HOME=" + f.host.playback.cache,
			"CUE_EVAL_OPENROUTER_CAPTURE=" + capture,
			"CUE_EVAL_OPENROUTER_RELAY=" + relayPath,
			"HTTP_PROXY=http://127.0.0.1:0",
			"HTTPS_PROXY=http://127.0.0.1:0",
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		var exit *exec.ExitError
		status := 0
		if errors.As(err, &exit) {
			status = exit.ExitCode()
		} else {
			requireOK(t, err)
		}
		if bytes.Contains(stdout, []byte(quoteEvalOpenRouterKey)) || bytes.Contains(stderr.Bytes(), []byte(quoteEvalOpenRouterKey)) {
			t.Fatal("the built CLI disclosed the provider credential in command output")
		}
		return decodePlaybackResult(t, status, stdout, stderr.Bytes())
	}
	result := call("submit", quote.Quote, "--grant", grant.ID)
	assertInterviewSuccess(t, result, f.current.Project)
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("the built CLI must reach the intercepted transport: %v", err)
	}
	stream := bufio.NewReader(bytes.NewReader(raw))
	request, err := http.ReadRequest(stream)
	requireOK(t, err)
	assertOpenRouterPost(t, request, wire)
	if _, err := stream.Peek(1); err != io.EOF {
		t.Fatal("the built CLI must make exactly one provider exchange")
	}

	current := result.projectIdentity
	jobs := readSubmitJobs(t, call("jobs"), current)
	if len(jobs) != 1 || jobs[0].Ref == "" || jobs[0].Status != "ready" {
		t.Fatalf("the built CLI must reopen one ready job, got %+v", jobs)
	}
	job := assertReadyOpenRouterJob(t, call("show", jobs[0].Ref), current, jobs[0].Ref, quote, grant, "fixture-binary-generation")
	assertOpenRouterTake(t, f.host, current, job, "01", relay)
}

func buildCueWithOpenRouterTransport(t *testing.T, dir string) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	requireOK(t, err)
	fixture, err := filepath.Abs("testdata/openrouter_transport.go")
	requireOK(t, err)
	// Add the test transport at build time while compiling the production main and facade.
	overlay := struct{ Replace map[string]string }{
		Replace: map[string]string{filepath.Join(root, "openrouter_eval_transport.go"): fixture},
	}
	data, err := json.Marshal(overlay)
	requireOK(t, err)
	overlayPath := filepath.Join(dir, "overlay.json")
	requireOK(t, os.WriteFile(overlayPath, data, 0o600))
	binary := filepath.Join(dir, "cue")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlayPath, "-o", binary, ".")
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the offline Cue executable: %v\n%s", err, output)
	}
	return binary
}

func Test_CUE_192_SubmitRetainsPlayableResultsWithoutReplacingSelectionsOrDecisions(t *testing.T) {
	relay := openRouterRelay(t)
	f := newWireScene(t, "integrated-scene@1")
	f.permit(t, "pilot", 2*reelRate, 3700)
	f.permit(t, "dispatcher", 3*reelRate, 2400)
	f.save(t)
	local, _ := importReuseTake(t, &f.current, "01", "performance", "prior-local-selection", 3900)
	newScene := f.doc
	newScene.Cues = append([]sceneCue(nil), f.doc.Cues...)
	newScene.Cues[1].Text = "Look across the pier and wait for the second bell."
	f.current = writeBookScene(t, f.current, "02", newScene)
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, target := range []string{"script:01", "voice:pilot", "voice:dispatcher", local.Ref, "scene:01"} {
		approveTarget(t, f.current, call, target)
	}
	decisions := readDecisions(t, f.current, call("history"))
	localBefore := call("show", local.Ref)
	fundSpendProject(t, f.host, f.current)
	for _, scene := range []string{"01", "02"} {
		t.Run("scene "+scene, func(t *testing.T) {
			quote := indexQuoteJobs(t, readSceneQuote(t, f.current, f.call(t, "estimate", scene)), "performance")["performance"]
			var job submitJobView
			f.current, job = submitCompiledOpenRouterJob(t, f, quote, f.export(t, scene, "performance")[0], relay, "")
			take := assertOpenRouterTake(t, f.host, f.current, job, scene, relay)
			selected := local
			if scene == "02" {
				selected = take
			} else if take.Ref == local.Ref {
				t.Fatal("the provider recording replaced the retained local take")
			}
			check := f.call(t, "check", scene)
			assertRecordingReport(t, f.current, scene, check, currentRecording("performance", selected))
			assertReuseJob(t, readReuseJobs(t, f.current, check)["performance"], "matched", take.Ref)
		})
	}
	for _, args := range [][]string{
		{"cast", "01", "opening", castingDirection},
		{"test-line", "01", "opening"},
	} {
		t.Run(args[0], func(t *testing.T) {
			quote := readQuoteInspection(t, f.current, f.call(t, args...))
			var job submitJobView
			f.current, job = submitCompiledOpenRouterJob(t, f, quote, f.export(t, quote.Quote, quote.Job)[0], relay, "fixture-"+quote.Job)
			take := assertOpenRouterTake(t, f.host, f.current, job, "01", relay)
			if take.Job != job.Ref {
				t.Errorf("%s take must reopen through its job reference, got %+v", quote.Job, take)
			}
		})
	}
	assertRecordingReport(t, f.current, "01", call("check", "01"), currentRecording("performance", local))
	assertSubmitSnapshot(t, localBefore, call("show", local.Ref))
	assertSubmitPlayback(t, f.host, f.current, local.Ref, local.Digest)
	assertDecisions(t, f.current, call("history"), decisions...)
	for _, event := range decisions {
		readApproval(t, f.current, call("status", "01"), event.Target, "approved")
	}
}

func Test_CUE_192_SubmitValidatesResponseBytesAndPreservesExistingAudio(t *testing.T) {
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	const limit = int64(1_000_000)
	assertSpendBudget(t, host.call(t, "", "budget", "--set", strconv.FormatInt(limit, 10)), f.current,
		spendBudget{limit: limit, available: limit})
	local, _ := importReuseTake(t, &f.current, "01", "performance", "local-safety-copy", 4100)
	before := host.call(t, "", "show", local.Ref)
	for i, name := range []string{"wrong content type", "missing content type", "WAV labeled MP3", "invalid bytes", "silent MP3", "redirect", "interrupted body"} {
		t.Run(name, func(t *testing.T) {
			// Keep each attempt distinguishable even when a prior response
			// left an outstanding hold for its own request.
			f.doc.Cues[6].Text = "The gate opened on signal " + strconv.Itoa(i+1) + "."
			f.writeScene(t)
			quote := host.issuePerformance(t, f.current)
			grant := grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))
			const generationID = "fixture-response-generation"
			var calls atomic.Int64
			transport := priceTransport(func(*http.Request) (*http.Response, error) {
				response := openRouterAudioResponse(relay, generationID)
				if calls.Add(1) > 1 {
					return response, nil
				}
				switch name {
				case "wrong content type":
					response.Header.Set("Content-Type", "application/json")
				case "missing content type":
					response.Header.Del("Content-Type")
				case "WAV labeled MP3":
					response.Body = io.NopCloser(bytes.NewReader(pcm16WAV(reelRate, 1, []int16{2000, -2000})))
				case "invalid bytes":
					response.Body = io.NopCloser(strings.NewReader("synthetic undecodable response"))
				case "silent MP3":
					response.Body = io.NopCloser(bytes.NewReader(bytes.Repeat(silentMP3Frame(false), 4)))
				case "redirect":
					response.StatusCode = http.StatusTemporaryRedirect
					response.Header.Set("Location", "https://openrouter.ai/elsewhere")
				case "interrupted body":
					// Even a complete decodable prefix isn't a successful response.
					response.Body = io.NopCloser(io.MultiReader(bytes.NewReader(relay), openRouterInterruptedReader{}))
				}
				return response, nil
			})
			result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "submit", quote.Quote, "--grant", grant.ID)
			valid := name == "wrong content type" || name == "missing content type"
			if calls.Load() != 1 {
				t.Errorf("expected exactly one exchange, got %d calls and %s", calls.Load(), result.body)
			}
			if valid {
				assertInterviewSuccess(t, result, f.current.Project)
				f.current = result.projectIdentity
			} else {
				assertInterviewRejection(t, result)
			}
			count := 0
			var requestTake string
			for _, job := range readSubmitJobs(t, host.call(t, "", "jobs"), f.current) {
				if job.Quote == quote.Quote {
					count++
					shown := host.playback.reopen(t, host.root, host.at, "show", job.Ref)
					if valid {
						ready := assertReadyOpenRouterJob(t, shown, f.current, job.Ref, quote, grant, generationID)
						requestTake = assertOpenRouterTake(t, host, f.current, ready, "01", relay).Ref
					} else if pending := readSubmitJob(t, shown, f.current); pending.Status == "" || pending.Status == "ready" || pending.Take != "" {
						t.Errorf("%s must have a nonready attempt with no published take, got %+v", name, pending)
					}
				}
			}
			if count != 1 {
				t.Errorf("expected one retained attempt for %s, got %d", name, count)
			}
			check := host.call(t, "", "check", "01")
			assertRecordingReport(t, f.current, "01", check, currentRecording("performance", local))
			row := readReuseJobs(t, f.current, check)["performance"]
			if valid {
				assertReuseJob(t, row, "matched", requestTake)
			} else if row.RequestTake != "" || row.RequestStatus == "matched" {
				t.Errorf("the failed response became reusable: %+v", row)
			}
			assertSubmitSnapshot(t, before, host.call(t, "", "show", local.Ref))
			assertSubmitPlayback(t, host, f.current, local.Ref, local.Digest)
		})
	}
}

type openRouterInterruptedReader struct{}

func (openRouterInterruptedReader) Read([]byte) (int, error) {
	return 0, errors.Join(io.ErrUnexpectedEOF, errors.New("synthetic transport detail with "+quoteEvalOpenRouterKey))
}

type submitJobView struct {
	Ref            string          `json:"ref"`
	Quote          string          `json:"quote"`
	Grant          string          `json:"grant"`
	Status         string          `json:"status"`
	Take           string          `json:"take"`
	Provider       string          `json:"provider"`
	Job            string          `json:"job"`
	RequestDigest  string          `json:"request_digest"`
	EstimateMicros *int64          `json:"estimate_micros"`
	HoldMicros     *int64          `json:"hold_micros"`
	GenerationID   json.RawMessage `json:"generation_id"`
}

func openRouterRelay(t *testing.T) []byte {
	t.Helper()
	relay, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	return relay
}

func openRouterAudioResponse(relay []byte, generationID string) *http.Response {
	header := make(http.Header)
	header.Set("Content-Type", "audio/mpeg")
	if generationID != "" {
		header.Set("X-Generation-Id", generationID)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(bytes.NewReader(relay)), ContentLength: -1}
}

func grantOpenRouterQuote(t *testing.T, host *quoteHost, current projectIdentity, quote recordingQuoteJob, expiry time.Time) spendGrant {
	t.Helper()
	host.assertIssued(t, quote)
	if quote.ReserveMicros == nil || *quote.ReserveMicros <= 0 || quote.EstimateMicros == nil {
		t.Fatalf("test requires a priced quote, got %+v", quote)
	}
	reserve := *quote.ReserveMicros
	return readSpendGrant(t, host.call(t, "", spendGrantArgs(quote.Quote, reserve, expiry)...), current, quote, reserve, expiry)
}

func callOpenRouter(t *testing.T, host *quoteHost, key string, transport http.RoundTripper, stdin string, args ...string) commandResult {
	t.Helper()
	var out, stderr bytes.Buffer
	status := cue.RunWith(append([]string{"--project", host.root}, args...), strings.NewReader(stdin), &out, &stderr,
		func(name string) string {
			if name == "OPENROUTER_API_KEY" {
				return key
			}
			return playbackEnv(host.playback.cache)(name)
		}, func() time.Time { return host.at }, transport)
	if bytes.Contains(out.Bytes(), []byte(quoteEvalOpenRouterKey)) || bytes.Contains(stderr.Bytes(), []byte(quoteEvalOpenRouterKey)) {
		t.Fatal("cue disclosed the provider credential in command output")
	}
	return decodePlaybackResult(t, status, out.Bytes(), stderr.Bytes())
}

func assertSubmitPreflight(t *testing.T, host *quoteHost, current projectIdentity, key string, quote recordingQuoteJob, grant spendGrant) commandResult {
	t.Helper()
	budget, jobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
	transport := &saveSpendTransport{}
	result := callOpenRouter(t, host, key, transport, "", "submit", quote.Quote, "--grant", grant.ID)
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("a valid submit invocation must reach preflight, got %s", result.body)
	}
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("a preflight rejection made %d provider calls", calls)
	}
	afterBudget, afterJobs := host.call(t, "", "budget"), host.call(t, "", "jobs")
	assertLedgerSuccess(t, afterBudget, current)
	assertLedgerSuccess(t, afterJobs, current)
	assertEquivalentWorkflowResults(t, budget, afterBudget)
	assertEquivalentWorkflowResults(t, jobs, afterJobs)
	return result
}

func assertSubmitRecovery(t *testing.T, result commandResult, pattern string) {
	t.Helper()
	var diagnostic struct {
		Error struct {
			Hint string
		}
		NextArgs []string `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if !regexp.MustCompile(pattern).MatchString(diagnostic.Error.Hint + " " + strings.Join(diagnostic.NextArgs, " ")) {
		t.Errorf("expected recovery matching %q, got %s", pattern, result.body)
	}
}

func assertSubmitSnapshot(t *testing.T, before, after commandResult) {
	t.Helper()
	var a, b map[string]any
	requireOK(t, json.Unmarshal(before.body, &a))
	requireOK(t, json.Unmarshal(after.body, &b))
	delete(a, "revision")
	delete(b, "revision")
	if before.status != 0 || after.status != 0 || !reflect.DeepEqual(a, b) {
		t.Errorf("expected the same retained state, got %s and %s", before.body, after.body)
	}
}

func submitCompiledOpenRouterJob(t *testing.T, f *wireSceneFixture, quote recordingQuoteJob, wire wireExportJob, relay []byte, generationID string) (projectIdentity, submitJobView) {
	t.Helper()
	host, current := f.host, f.current
	grant := grantOpenRouterQuote(t, host, current, quote, host.at.Add(30*time.Minute))
	if wire.Job != quote.Job || wire.Via != "openrouter" || wire.RequestDigest != quote.RequestDigest {
		t.Fatalf("quoted request and wire export disagree for %s", quote.Job)
	}
	before := host.call(t, "", "budget")
	assertLedgerSuccess(t, before, current)
	var calls atomic.Int64
	var inFlightBudget, inFlightJobs commandResult
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) != 1 {
			return nil, errors.New("the intercepted submission attempted another exchange")
		}
		assertOpenRouterPost(t, req, wire)
		// Separate processes must be able to read the hold and attempt before
		// the transport supplies any provider response.
		inFlightBudget = host.playback.reopen(t, host.root, host.at, "budget")
		inFlightJobs = host.playback.reopen(t, host.root, host.at, "jobs")
		return openRouterAudioResponse(relay, generationID), nil
	})
	result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", "submit", quote.Quote, "--grant", grant.ID)
	if calls.Load() != 1 {
		t.Errorf("expected exactly one provider POST for %s, got %d", quote.Job, calls.Load())
	}
	assertInterviewSuccess(t, result, current.Project)
	assertLedgerSuccess(t, inFlightBudget, current)
	for field, delta := range map[string]int64{"held_micros": grant.ReserveMicros, "available_micros": -grant.ReserveMicros, "pending": 1, "confirmed_micros": 0} {
		want := editorialField[int64](t, before.body, field) + delta
		if got := editorialField[int64](t, inFlightBudget.body, field); got != want {
			t.Errorf("before the POST response, %s = %d, want %d", field, got, want)
		}
	}
	var reserved submitJobView
	for _, row := range readSubmitJobs(t, inFlightJobs, current) {
		if row.Quote == quote.Quote {
			if reserved.Ref != "" {
				t.Fatalf("the quote created multiple attempts before delivery: %s", inFlightJobs.body)
			}
			reserved = row
		}
	}
	if reserved.Ref == "" || reserved.Grant != grant.ID || reserved.Status == "ready" || reserved.HoldMicros == nil || *reserved.HoldMicros != grant.ReserveMicros {
		t.Fatalf("expected a reserved, nonready job before response delivery, got %s", inFlightJobs.body)
	}
	current = result.projectIdentity
	listed := host.playback.reopen(t, host.root, host.at, "jobs")
	ready := false
	for _, row := range readSubmitJobs(t, listed, current) {
		ready = ready || row.Ref == reserved.Ref && row.Status == "ready"
	}
	if !ready {
		t.Errorf("the reserved job must reopen as ready after delivery, got %s", listed.body)
	}
	shown := host.playback.reopen(t, host.root, host.at, "show", reserved.Ref)
	return current, assertReadyOpenRouterJob(t, shown, current, reserved.Ref, quote, grant, generationID)
}

func assertOpenRouterPost(t *testing.T, req *http.Request, wire wireExportJob) {
	t.Helper()
	if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
		t.Errorf("expected a POST to the OpenRouter speech endpoint, got %s %s", req.Method, req.URL)
	}
	auth := req.Header.Values("Authorization")
	if len(auth) != 1 || auth[0] != "Bearer "+quoteEvalOpenRouterKey {
		t.Error("the request did not use the sole fake credential as Bearer authorization")
	}
	if req.Body == nil {
		t.Errorf("the POST omitted the compiled body for %s", wire.Job)
		return
	}
	defer req.Body.Close()
	data, err := io.ReadAll(req.Body)
	var expectedBody, body map[string]any
	if json.Unmarshal(wire.Body, &expectedBody) != nil || err != nil || json.Unmarshal(data, &body) != nil || !reflect.DeepEqual(expectedBody, body) {
		t.Errorf("the POST must contain only the compiled wire body for %s", wire.Job)
	}
}

func assertReadyOpenRouterJob(t *testing.T, shown commandResult, current projectIdentity, ref string, quote recordingQuoteJob, grant spendGrant, generationID string) submitJobView {
	t.Helper()
	job := readSubmitJob(t, shown, current)
	if job.Ref != ref || job.Quote != quote.Quote || job.Grant != grant.ID || job.Job != quote.Job ||
		job.Provider != quote.Provider || job.RequestDigest != quote.RequestDigest || !reflect.DeepEqual(job.EstimateMicros, quote.EstimateMicros) ||
		job.Status != "ready" || !strings.HasPrefix(job.Take, "take:") {
		t.Errorf("reopened job must preserve request, estimate and result identities, got %s", shown.body)
	}
	if generationID == "" {
		if string(job.GenerationID) != "null" {
			t.Errorf("the missing generation ID must be recorded explicitly, got %s", shown.body)
		}
	} else {
		var got string
		if json.Unmarshal(job.GenerationID, &got) != nil || got != generationID {
			t.Errorf("reopened generation ID = %q, want %q", got, generationID)
		}
	}
	return job
}

func readSubmitJob(t *testing.T, result commandResult, current projectIdentity) submitJobView {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	assertNoSubmitCredential(t, result)
	var job submitJobView
	requireOK(t, json.Unmarshal(result.body, &job))
	return job
}

func readSubmitJobs(t *testing.T, result commandResult, current projectIdentity) []submitJobView {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	assertNoSubmitCredential(t, result)
	return editorialField[[]submitJobView](t, result.body, "jobs")
}

func assertNoSubmitCredential(t *testing.T, result commandResult) {
	t.Helper()
	if bytes.Contains(result.body, []byte(quoteEvalOpenRouterKey)) {
		t.Fatal("the provider credential was exposed in retained state")
	}
}

func assertOpenRouterTake(t *testing.T, host *quoteHost, current projectIdentity, job submitJobView, scene string, relay []byte) recordingView {
	t.Helper()
	shown := host.playback.reopen(t, host.root, host.at, "show", job.Take)
	assertLedgerSuccess(t, shown, current)
	assertNoSubmitCredential(t, shown)
	var take recordingView
	requireOK(t, json.Unmarshal(shown.body, &take))
	digest := voiceSampleDigest(relay)
	if take.Ref != job.Take || take.Scene != "scene:"+scene || take.Digest != digest || take.Format != "mp3" ||
		take.Origin == "" || take.Origin == "imported" || take.Frames <= 0 || take.Peak == nil || *take.Peak <= 0 {
		t.Errorf("the take must retain a verified, nonsilent copy of the response with provider provenance, got %s", shown.body)
	}
	history := host.playback.reopen(t, host.root, host.at, "history", take.Ref)
	assertLedgerSuccess(t, history, current)
	assertNoSubmitCredential(t, history)
	receipts := editorialField[[]struct {
		Provider      string `json:"provider"`
		RequestDigest string `json:"request_digest"`
		AudioSHA256   string `json:"audio_sha256"`
	}](t, history.body, "receipts")
	if len(receipts) != 1 || receipts[0].Provider != job.Provider || receipts[0].RequestDigest != job.RequestDigest || receipts[0].AudioSHA256 != digest {
		t.Errorf("the reopened take must retain the receipt binding request to response bytes, got %s", history.body)
	}
	assertSubmitPlayback(t, host, current, take.Ref, digest)
	return take
}

func assertSubmitPlayback(t *testing.T, host *quoteHost, current projectIdentity, take, digest string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "playback.wav")
	played := host.playback.reopen(t, host.root, host.at, "listen", take, "--out", path)
	assertLedgerSuccess(t, played, current)
	if got := editorialField[string](t, played.body, "digest"); got != digest {
		t.Errorf("playback digest = %q, want %q", got, digest)
	}
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	_, _, pcm := readListenWAV(t, wav)
	if listenPeak(pcm) == 0 {
		t.Errorf("reopened take %s played as silence", take)
	}
}
