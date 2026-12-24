package evals_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The compile export supplies the full model inputs for the offline receipt.
// Keep the exported job as JSON so the fixture doesn't reproduce Cue's hashing.
type reuseReceipt struct {
	Request     json.RawMessage `json:"request"`
	Provider    string          `json:"provider"`
	AudioDigest string          `json:"audio_sha256"`
}

type reuseJob struct {
	recordingCheckJob
	RequestDigest string `json:"request_digest"`
	RequestStatus string `json:"request_status"`
	RequestTake   string `json:"request_take"`
}

func Test_CUE_171_PlanAndCheckKeepPlaybackAndRequestReuseSeparate(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	external, _ := importReuseTake(t, &f.current, "01", "performance", "local-reading", 2700)
	before := snapshotTree(t, f.root)

	plan := readReuseJobs(t, f.current, runStrategyCommand(t, "", "plan", "01"))
	check := readReuseJobs(t, f.current, runStrategyCommand(t, "", "check", "01"))
	for _, jobs := range []map[string]reuseJob{plan, check} {
		assertReuseJob(t, jobs["performance"], "unassessed", "")
		assertReuseJob(t, jobs["ring"], "missing", "")
	}
	if check["performance"].Status != "usable" || check["performance"].Take != external.Ref || check["ring"].Status != "missing_selection" {
		t.Errorf("check must keep local playback and selection facts, got %+v", check)
	}
	assertReusePlayback(t, f.current, external)
	assertTree(t, f.root, before)
}

func Test_CUE_171_ReceiptMustMatchCanonicalRequestProviderAndAudio(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	requests := exportReuseRequests(t, f.current, "01")
	take, original := importReuseTake(t, &f.current, "01", "ring", "bell-recording", 3400)
	valid := receiptForRequest(t, requests["ring"], take)

	for _, tc := range []struct {
		name   string
		change func(*reuseReceipt)
	}{
		{"changed prompt with original fingerprint", func(r *reuseReceipt) {
			r.Request = replaceReceiptField(t, r.Request, "prompt", "An altered bell prompt.")
		}},
		{"changed fingerprint with original prompt", func(r *reuseReceipt) {
			r.Request = replaceReceiptField(t, r.Request, "request_digest", strings.Repeat("0", 64))
		}},
		{"valid request belonging to another job", func(r *reuseReceipt) { r.Request = requests["door"] }},
		{"provider mismatch", func(r *reuseReceipt) { r.Provider = "fal" }},
		{"audio mismatch", func(r *reuseReceipt) {
			r.AudioDigest = voiceSampleDigest(pcm16WAV(48000, 1, []int16{1000, -1000}))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := valid
			tc.change(&bad)
			before := snapshotTree(t, f.root)
			assertReuseReceiptRejected(t, bindReuseReceipt(t, take, bad), take)
			jobs := readReuseJobs(t, f.current, runStrategyCommand(t, "", "plan", "01"))
			assertReuseJob(t, jobs["ring"], "unassessed", "")
			assertTree(t, f.root, before)
		})
	}

	// A reserialized request object has the same model inputs as the export.
	valid.Request = replaceReceiptField(t, valid.Request, "via", valid.Provider)
	f.current = requireReuseReceipt(t, f.current, take, valid)
	for _, cmd := range []string{"plan", "check"} {
		jobs := readReuseJobs(t, f.current, runStrategyCommand(t, "", cmd, "01"))
		assertReuseJob(t, jobs["ring"], "matched", take.Ref)
	}
	stored := storedRecording(t, f.root, original)
	for _, tc := range []struct {
		name   string
		bytes  []byte
		status string
	}{
		{"decodable substituted bytes", pcm16WAV(48000, 1, []int16{4000, -4000}), "failed_digest"},
		{"undecodable bytes", []byte("RIFF\x10\x00\x00\x00WAVE"), "failed_decode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Replace the directory entry without writing through a read-only recording.
			backup := filepath.Join(t.TempDir(), "original.wav")
			requireOK(t, os.Rename(stored, backup))
			t.Cleanup(func() { requireOK(t, os.Rename(backup, stored)) })
			requireOK(t, os.WriteFile(stored, tc.bytes, 0o444))
			before := snapshotTree(t, f.root)
			for _, cmd := range []string{"plan", "check"} {
				jobs := readReuseJobs(t, f.current, runStrategyCommand(t, "", cmd, "01"))
				assertReuseJob(t, jobs["ring"], "invalid", "")
				if cmd == "check" && (jobs["ring"].Status != tc.status || jobs["ring"].Take != take.Ref) {
					t.Errorf("check must diagnose the selected damaged original, got %+v", jobs["ring"])
				}
			}
			assertTree(t, f.root, before)
		})
	}
	assertReuseJob(t, readReuseJobs(t, f.current, runStrategyCommand(t, "", "plan", "01"))["ring"], "matched", take.Ref)
}

func Test_CUE_172_PromptReversionFindsTheEarlierUnselectedRecording(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	const job = "performance"
	earlyRequest := exportReuseRequests(t, f.current, "01")[job]
	early, _ := importReuseTake(t, &f.current, "01", job, "earlier-reading", 5100)
	earlyReceipt := receiptForRequest(t, earlyRequest, early)
	f.current = requireReuseReceipt(t, f.current, early, earlyReceipt)

	change := `scene = project.scene("01")
scene.line("reply").set_text("Wait by the second beacon.")
report(project.impact().summary())`
	preview := runStrategyCommand(t, change, "run", "-")
	assertProjectResult(t, preview, f.current)
	var staged requestImpactView
	requireOK(t, json.Unmarshal(authoringReports(t, preview, 1)[0], &staged))
	before := f.plan(t)
	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, change,
		workingApplyArgs("second-beacon", "Change the line for the second reading.", "-")...))
	after := f.plan(t)
	assertLayeredDigestChanges(t, before, after, job)
	assertRequestDelta(t, staged, "scene:01", early.Ref, job, before[job], after[job])
	for _, cmd := range []string{"plan", "check"} {
		assertReuseJob(t, readReuseJobs(t, f.current, runStrategyCommand(t, "", cmd, "01"))[job], "stale", "")
	}

	laterRequest := exportReuseRequests(t, f.current, "01")[job]
	later, _ := importReuseTake(t, &f.current, "01", job, "second-reading", 6900)
	f.current = requireReuseReceipt(t, f.current, later, receiptForRequest(t, laterRequest, later))
	f.current = assertSceneWrite(t, f.current, runStrategyCommand(t, "", "takes", "01", "--select", later.Ref,
		"--base", f.current.Revision, "--reason", "Choose the second performance."))

	// Import the original scene again as a new document revision.
	f.writeScene(t)
	beforeReads := snapshotTree(t, f.root)
	for _, cmd := range []string{"plan", "check"} {
		row := readReuseJobs(t, f.current, runStrategyCommand(t, "", cmd, "01"))[job]
		assertReuseJob(t, row, "matched", early.Ref)
		if row.RequestDigest != before[job] || cmd == "check" && row.Take != later.Ref {
			t.Errorf("reversion must rediscover the earlier request and preserve raw selection, got %+v", row)
		}
	}
	assertReusePlayback(t, f.current, early)
	assertReusePlayback(t, f.current, later)
	assertTree(t, f.root, beforeReads)
}

func Test_CUE_172_IdenticalSoundJobsShareOneVerifiedRecordingAcrossScenes(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	second := dialogueScene(f.doc.Source, spokenCue("return", "pilot", "Listen from the opposite shore."))
	bell := f.doc.Cues[2]
	bell.ID = "echo-bell"
	second.Cues = append(second.Cues, bell)
	f.current = writeBookScene(t, f.current, "return", second)
	request := exportReuseRequests(t, f.current, "01")["ring"]
	take, _ := importReuseTake(t, &f.current, "01", "ring", "shared-bell", 7300)
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	first := readReuseJobs(t, f.current, runStrategyCommand(t, "", "plan", "01"))["ring"]
	before := snapshotTree(t, f.root)
	for _, cmd := range []string{"plan", "check"} {
		jobs := readReuseJobs(t, f.current, runStrategyCommand(t, "", cmd, "return"))
		row := jobs[bell.ID]
		assertReuseJob(t, row, "matched", take.Ref)
		if first.RequestDigest == "" || row.RequestDigest != first.RequestDigest {
			t.Errorf("identical sound jobs must share one request identity, got %+v and %+v", first, row)
		}
		if cmd == "check" && (row.Status != "missing_selection" || row.Take != "") {
			t.Errorf("reusing a request across scenes must not auto-select audio, got %+v", row)
		}
		assertReuseJob(t, jobs["performance"], "missing", "")
	}
	assertTree(t, f.root, before)
}

func exportReuseRequests(t *testing.T, current projectIdentity, scene string) map[string]json.RawMessage {
	t.Helper()
	path := filepath.Join(t.TempDir(), "compiled.json")
	result := runStrategyCommand(t, "", "compile", scene, "--out", path)
	assertProjectResult(t, result, current)
	body, err := os.ReadFile(path)
	requireOK(t, err)
	var exported struct{ Jobs []json.RawMessage }
	requireOK(t, json.Unmarshal(body, &exported))
	requests := make(map[string]json.RawMessage, len(exported.Jobs))
	for _, raw := range exported.Jobs {
		var row reuseJob
		requireOK(t, json.Unmarshal(raw, &row))
		if row.Job == "" || row.RequestDigest == "" || requests[row.Job] != nil {
			t.Fatalf("compile export contains an incomplete or duplicate job: %+v", row)
		}
		requests[row.Job] = raw
	}
	return requests
}

func importReuseTake(t *testing.T, current *projectIdentity, scene, job, id string, amplitude int16) (recordingView, []byte) {
	t.Helper()
	path := writeRecordingWAV(t, t.TempDir(), id+".wav", amplitude)
	body, err := os.ReadFile(path)
	requireOK(t, err)
	updated, take := importRecording(t, *current, path, scene, job, id)
	*current = updated
	requireOK(t, os.Remove(path))
	return take, body
}

func receiptForRequest(t *testing.T, request json.RawMessage, take recordingView) reuseReceipt {
	t.Helper()
	var route seedRoute
	requireOK(t, json.Unmarshal(request, &route))
	if route.Via == "" || take.Digest == "" {
		t.Fatal("receipt fixture needs a compiled route and an imported audio digest")
	}
	return reuseReceipt{request, route.Via, take.Digest}
}

func replaceReceiptField(t *testing.T, raw json.RawMessage, field string, value any) json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	requireOK(t, json.Unmarshal(raw, &object))
	encoded, err := json.Marshal(value)
	requireOK(t, err)
	object[field] = encoded
	body, err := json.Marshal(object)
	requireOK(t, err)
	return body
}

func bindReuseReceipt(t *testing.T, take recordingView, receipt reuseReceipt) commandResult {
	t.Helper()
	path := filepath.Join(t.TempDir(), "receipt.json")
	body, err := json.Marshal(receipt)
	requireOK(t, err)
	requireOK(t, os.WriteFile(path, body, 0o644))
	return runStrategyCommand(t, "", "import", "receipt", path, "--take", strings.TrimPrefix(take.Ref, "take:"))
}

func requireReuseReceipt(t *testing.T, current projectIdentity, take recordingView, receipt reuseReceipt) projectIdentity {
	t.Helper()
	result := bindReuseReceipt(t, take, receipt)
	assertInterviewSuccess(t, result, current.Project)
	return result.projectIdentity
}

func assertReuseReceiptRejected(t *testing.T, result commandResult, take recordingView) {
	t.Helper()
	assertPlaybackFailure(t, result, "INVALID_RECORDING_RECEIPT")
	assertSceneErrorSubject(t, result, take.Ref)
}

func readReuseJobs(t *testing.T, current projectIdentity, result commandResult) map[string]reuseJob {
	t.Helper()
	var report struct{ Jobs []reuseJob }
	requireOK(t, json.Unmarshal(result.body, &report))
	// A check with missing or damaged raw selections still returns its jobs.
	if result.projectIdentity != current || len(report.Jobs) == 0 {
		t.Fatalf("expected per-job results at %+v, got %s", current, result.body)
	}
	jobs := make(map[string]reuseJob, len(report.Jobs))
	for _, row := range report.Jobs {
		if _, duplicate := jobs[row.Job]; row.Job == "" || duplicate {
			t.Fatalf("expected unique job identities, got %s", result.body)
		}
		jobs[row.Job] = row
	}
	return jobs
}

func assertReuseJob(t *testing.T, row reuseJob, state, take string) {
	t.Helper()
	if row.RequestDigest == "" || row.RequestStatus != state || row.RequestTake != take {
		t.Errorf("job %q want compiled digest, request status %q and matching take %q, got %+v", row.Job, state, take, row)
	}
}

func assertReusePlayback(t *testing.T, current projectIdentity, take recordingView) {
	t.Helper()
	result := runStrategyCommand(t, "", "listen", take.Ref)
	assertProjectResult(t, result, current)
	var playback struct {
		Digest   string `json:"digest"`
		AudioURL string `json:"audio_url"`
	}
	requireOK(t, json.Unmarshal(result.body, &playback))
	if playback.Digest != take.Digest || !strings.HasPrefix(playback.AudioURL, "data:audio/wav;base64,") {
		t.Errorf("expected playable original %s with digest %s, got digest %q", take.Ref, take.Digest, playback.Digest)
	}
}
