package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_210_APIAllIndexesTheEmbeddedExamples(t *testing.T) {
	playback := newClipPlayback(t)
	outside := t.TempDir()
	call := func(args ...string) commandResult {
		return playback.reopen(t, outside, playback.now, args...)
	}
	all := readHostedAPI(t, call("api", "all"))
	for _, name := range []string{
		"Scene.candidate", "review.reel", "production.quote", "Program.render", "report",
		"examples.repair", "examples.recurring_sound", "examples.voice_attachments",
	} {
		var found int
		for _, symbol := range all {
			if symbol.Name == name {
				found++
				detail := findHostedSymbol(t, readHostedAPI(t, call("api", name)), name)
				if detail.Signature != symbol.Signature || !slices.Equal(detail.Modes, symbol.Modes) {
					t.Errorf("api all and api %s disagree on signature or modes", name)
				}
			}
		}
		if found != 1 {
			t.Errorf("api all should index %s exactly once, got %d", name, found)
		}
	}
}

func Test_CUE_210_EmbeddedRepairAuditionsThreeOptionsWithoutSelectingOne(t *testing.T) {
	// Leave ample room around the synthetic defect for a short audition.
	f := newImmutableClipFixture(t, reelRate, 2, recurringSignal(17, 4000))
	call := discoveryExampleProject(t, f.playbackFixture, f.root)
	example := findDiscoveryExample(t, f.playbackFixture, "issue", "examples.repair", "01", "performance")
	before := discoveryState(t, call, "status", "history", "issues", "takes 01", "proposals", "budget", "jobs")
	result := runDiscoveryExample(t, f.playbackFixture, f.root, f.current, example)
	if len(result.Audio) < 3 || len(result.Audio) > 4 {
		t.Fatalf("repair example needs three option auditions and may include the original, got %d windows", len(result.Audio))
	}
	assertDiscoveryAuditions(t, call, result.Audio, f.now)
	report, err := json.Marshal(result.Reports)
	requireOK(t, err)
	options := 0
	for _, clip := range result.Audio {
		label := strings.ToLower(clip.Label)
		if strings.Contains(label, "original") || strings.Contains(label, "baseline") {
			continue
		}
		options++
		if !bytes.Contains(report, []byte(clip.Label)) {
			t.Errorf("summary does not identify repair option %q", clip.Label)
		}
	}
	if options != 3 {
		t.Errorf("expected three independent repair options, got %d", options)
	}
	assertDiscoveryState(t, call, before)
}

func Test_CUE_210_EmbeddedRecurringSoundUsesLocationInPreview(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	playback := newClipPlayback(t)
	call := discoveryExampleProject(t, playback, root)
	sameReading := programWAV(t, recurringSignal(23, 4000))
	for _, tc := range []struct {
		id, location string
		exterior     bool
	}{
		{"01", "Sorting Office", false},
		{"02", "Open Pier", true},
	} {
		doc := struct {
			sceneDocument
			Exterior bool `json:"exterior"`
		}{readyScene(source), tc.exterior}
		doc.Location = tc.location
		result := call("import", "scene", sceneInput(t, doc), "--id", tc.id)
		current = assertSceneWrite(t, current, result)
		current, _ = importRecording(t, current, sameReading, tc.id, "performance", "reading-"+tc.id, "--project", root)
	}
	bell := call("sound", "bell", programWAV(t, recurringSignal(13, 320)))
	current = assertSceneWrite(t, current, bell)
	soundDigest := editorialField[string](t, bell.body, "digest")

	example := findDiscoveryExample(t, playback, "reel", "examples.recurring_sound", "01", "02", "bell", "location")
	before := discoveryState(t, call, "status", "history", "show scene:01", "show scene:02", "show sound:bell", "proposals", "budget", "jobs")
	result := runDiscoveryExample(t, playback, root, current, example)
	if len(result.Audio) != 2 {
		t.Fatalf("recurring sound example needs an individually labeled audition for each of two locations, got %d", len(result.Audio))
	}
	assertDiscoveryAuditions(t, call, result.Audio, playback.now)
	for _, location := range []string{"Sorting Office", "Open Pier"} {
		if !slices.ContainsFunc(result.Audio, func(audio hostedAudition) bool { return strings.Contains(audio.Label, location) }) {
			t.Errorf("no audition identified location %q: %+v", location, result.Audio)
		}
	}
	reportBody, err := json.Marshal(result.Reports)
	requireOK(t, err)
	if !bytes.Contains(reportBody, []byte(soundDigest)) {
		t.Errorf("summary should identify the shared dry bell asset %s: %s", soundDigest, reportBody)
	}
	assertDiscoveryState(t, call, before)
}

func Test_CUE_210_EmbeddedAttachmentAuditSeparatesOutdatedAndUnassessedTakes(t *testing.T) {
	f := newSeedScene(t)
	old := f.permit(t, "pilot")
	source := f.doc.Source
	withPilot := func(text string) sceneDocument {
		return dialogueScene(source, spokenCue("opening", "pilot", text))
	}
	f.current = writeBookScene(t, f.current, "01", withPilot("The gate opens when the tide retreats."))
	previous, _ := importReuseTake(t, &f.current, "01", "performance", "old-reading", 3000)
	request := exportReuseRequests(t, f.current, "01")["performance"]
	f.current = requireReuseReceipt(t, f.current, previous, receiptForRequest(t, request, previous))

	f.inputs["pilot"] = filepath.Join(t.TempDir(), "new-pilot.wav")
	writeSeedWAV(t, f.inputs["pilot"], 1700)
	active := f.permit(t, "pilot")
	f.current = writeBookScene(t, f.current, "02", withPilot("Wait for the signal at the pier."))
	matching, _ := importReuseTake(t, &f.current, "02", "performance", "current-reading", 3600)
	request = exportReuseRequests(t, f.current, "02")["performance"]
	f.current = requireReuseReceipt(t, f.current, matching, receiptForRequest(t, request, matching))
	f.current = writeBookScene(t, f.current, "03", withPilot("Hold the rope until I call."))
	local, _ := importReuseTake(t, &f.current, "03", "performance", "local-reading", 4200)

	// This request goes stale because of a direction change while its
	// generation attachment stays current.
	directionScene := withPilot("The next boat leaves before noon.")
	f.current = writeBookScene(t, f.current, "04", directionScene)
	directed, _ := importReuseTake(t, &f.current, "04", "performance", "new-direction", 4800)
	request = exportReuseRequests(t, f.current, "04")["performance"]
	f.current = requireReuseReceipt(t, f.current, directed, receiptForRequest(t, request, directed))
	directionScene.Turns[0].Delivery = "Call quietly from the other side of the door."
	f.current = writeBookScene(t, f.current, "04", directionScene, "--base", f.current.Revision)
	f.listening(t, "pilot")

	playback := newClipPlayback(t)
	call := discoveryExampleProject(t, playback, f.root)
	example := findDiscoveryExample(t, playback, "reference", "examples.voice_attachments", "pilot", "receipt")
	before := discoveryState(t, call, "status", "history", "show voice:pilot", "issues", "budget", "jobs",
		"history "+previous.Ref, "history "+matching.Ref, "history "+local.Ref, "history "+directed.Ref)
	result := runDiscoveryExample(t, playback, f.root, f.current, example)
	var row struct {
		Voice    string
		Outdated []struct {
			Scene, Take   string
			UsedDigest    string `json:"used_digest"`
			CurrentDigest string `json:"current_digest"`
		}
		Unassessed []struct{ Scene, Take string }
	}
	if len(result.Reports) != 1 {
		t.Fatalf("voice audit should produce one bounded summary, got %d reports", len(result.Reports))
	}
	requireOK(t, json.Unmarshal(result.Reports[0], &row))
	if row.Voice != "pilot" || len(row.Outdated) != 1 || len(row.Unassessed) != 1 {
		t.Fatalf("voice audit should distinguish the old attachment from one local recording with no request: %s", result.Reports[0])
	}
	stale := row.Outdated[0]
	if stale.Scene != previous.Scene || stale.Take != previous.Ref ||
		stale.UsedDigest != old.Digest || stale.CurrentDigest != active.Digest || old.Digest == active.Digest {
		t.Errorf("audit should label the affected take with both attachment digests, got %+v", stale)
	}
	if unknown := row.Unassessed[0]; unknown.Scene != local.Scene || unknown.Take != local.Ref {
		t.Errorf("audit should identify the local take as unassessed, got %+v", unknown)
	}
	assertDiscoveryState(t, call, before)
}

type discoveryExample struct {
	Args     []string
	Stdin    string
	Requires string
}

func findDiscoveryExample(t *testing.T, playback playbackFixture, command, topic string, requirements ...string) discoveryExample {
	t.Helper()
	caller := t.TempDir()
	call := func(args ...string) commandResult {
		return playback.reopen(t, caller, playback.now, args...)
	}
	help := call("help", command)
	if help.status != 0 {
		t.Fatalf("help %s failed: %s", command, help.body)
	}
	link := "cue api " + topic
	if !strings.Contains(string(help.body), link) {
		t.Fatalf("help %s needs a one-step lookup for the example with %s", command, link)
	}
	exampleHelp := call(strings.Fields(link)[1:]...)
	if exampleHelp.status != 0 {
		t.Fatalf("following %q failed: %s", link, exampleHelp.body)
	}
	var api struct {
		Symbols []struct {
			Name     string
			Examples []discoveryExample
		}
	}
	requireOK(t, json.Unmarshal(exampleHelp.body, &api))
	for _, symbol := range api.Symbols {
		if symbol.Name != topic {
			continue
		}
		for _, example := range symbol.Examples {
			if !slices.Equal(example.Args, []string{"run", "-"}) || strings.TrimSpace(example.Stdin) == "" {
				continue
			}
			for _, requirement := range requirements {
				if !strings.Contains(strings.ToLower(example.Requires), strings.ToLower(requirement)) {
					t.Errorf("example %q must document prerequisite %q, got %q", topic, requirement, example.Requires)
				}
			}
			return example
		}
	}
	t.Fatalf("lookup %q needs a self-contained stdin example in preview mode", topic)
	return discoveryExample{}
}

func discoveryExampleProject(t *testing.T, playback playbackFixture, root string) func(...string) commandResult {
	t.Helper()
	caller := t.TempDir()
	return func(args ...string) commandResult {
		return playback.reopen(t, caller, playback.now, append([]string{"--project", root}, args...)...)
	}
}

func runDiscoveryExample(t *testing.T, playback playbackFixture, root string, current projectIdentity, example discoveryExample) auditionRun {
	t.Helper()
	args := append([]string{"--project", root}, example.Args...)
	var stdout, stderr bytes.Buffer
	exit := cue.RunWith(args, strings.NewReader(example.Stdin), &stdout, &stderr,
		playbackEnv(playback.cache), func() time.Time { return playback.now }, recordingOfflineTransport{t})
	result := decodePlaybackResult(t, exit, stdout.Bytes(), stderr.Bytes())
	assertLedgerSuccess(t, result, current)
	if mode := editorialField[string](t, result.body, "mode"); mode != "preview" {
		t.Fatalf("embedded example must run privately, got mode %q", mode)
	}
	var receipt auditionRun
	requireOK(t, json.Unmarshal(result.body, &receipt))
	reports, err := json.Marshal(receipt.Reports)
	requireOK(t, err)
	if len(receipt.Reports) == 0 || len(reports) > 8192 ||
		bytes.Contains(result.body, []byte("data:audio/")) {
		t.Errorf("example must return a compact summary with no encoded audio, got %d reports and %d summary bytes",
			len(receipt.Reports), len(reports))
	}
	var persistence struct {
		Receipt    json.RawMessage
		Candidates []struct{ ID string }
	}
	requireOK(t, json.Unmarshal(result.body, &persistence))
	if len(persistence.Receipt) != 0 || slices.ContainsFunc(persistence.Candidates, func(candidate struct{ ID string }) bool {
		return candidate.ID != ""
	}) {
		t.Error("the example returned a durable receipt or an actionable candidate")
	}
	return receipt
}

func assertDiscoveryAuditions(t *testing.T, call func(...string) commandResult, audio []hostedAudition, now time.Time) {
	t.Helper()
	labels, digests := map[string]bool{}, map[string]bool{}
	for _, evidence := range audio {
		if strings.TrimSpace(evidence.Label) == "" || labels[evidence.Label] ||
			!strings.HasPrefix(evidence.Handle, "audio:") || evidence.ExpiresAt <= now.UnixMilli() ||
			evidence.DurationMS <= 0 || evidence.DurationMS > 3500 {
			t.Fatalf("expected distinct labeled bounded playback evidence, got %+v", evidence)
		}
		labels[evidence.Label] = true
		out := filepath.Join(t.TempDir(), "evidence.wav")
		readListenResult(t, call("listen", evidence.Handle, "--out", out))
		wav, err := os.ReadFile(out)
		requireOK(t, err)
		rate, channels, pcm := readListenWAV(t, wav)
		frames := len(pcm) / channels
		if rate != reelRate || channels != 2 || frames == 0 ||
			(frames+reelFramesPerMS-1)/reelFramesPerMS != evidence.DurationMS {
			t.Errorf("evidence %q replayed %d frames at %d Hz with %d channels, receipt duration %d ms",
				evidence.Label, frames, rate, channels, evidence.DurationMS)
		}
		digest := voiceSampleDigest(wav)
		if digests[digest] {
			t.Errorf("evidence %q replayed the same bytes as another option or location", evidence.Label)
		}
		digests[digest] = true
	}
}
