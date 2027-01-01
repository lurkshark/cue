package evals_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
	"github.com/lurkshark/cue/packages/mix"
)

const (
	keeperVoice         = `project.voice("keeper")`
	setKeeperReference  = keeperVoice + `.set_reference(files["reference"].audio)`
	keeperReferenceExpr = keeperVoice + `.generation_ref`
	keeperRequests      = `production.compile(project.scene("07"))`
)

type voiceReferenceFact struct {
	Digest       string
	SourceDigest string `json:"source_digest"`
	DurationMS   int64  `json:"duration_ms"`
}

func voiceReferenceFields(ref string) string {
	return fmt.Sprintf(`{"digest": %[1]s.digest, "source_digest": %[1]s.source_digest, "duration_ms": %[1]s.duration_ms}`, ref)
}

func stageKeeperReference(t *testing.T, root, path string) savedChange {
	t.Helper()
	return saveRecordingScript(t, root, "", setKeeperReference, "reference="+path)
}

func applyGenerationPermissions(t *testing.T, root, change, reason string, voices ...string) commandResult {
	t.Helper()
	args := []string{"apply", change, "--reason", reason}
	for _, voice := range voices {
		args = append(args, "--permit-generation", voice)
	}
	return callScript(t, root, "", previewTime, "", args...)
}

func requireNoKeeperReference(t *testing.T, root string) {
	t.Helper()
	if got := evalAt[*voiceReferenceFact](t, root, previewTime, keeperReferenceExpr); got != nil {
		t.Fatalf("keeper has an active generation reference: %+v", *got)
	}
}

func addKeeperSample(t *testing.T, root, path, label string) {
	t.Helper()
	change := saveRecordingScript(t, root, "", fmt.Sprintf(keeperVoice+`.add_sample(files["sample"].audio, label=%q)`, label), "sample="+path)
	if len(change.Needs) != 0 {
		t.Errorf("listening sample %q requires permission: %s", label, change.Needs)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the sample for listening"))
}

func Test_CUE_567_ListeningSamplesKeepInsertionOrder(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, `project.add_voice("keeper", name="Keeper", direction="Calm")`, "Add Keeper")
	for i, label := range []string{"Third reading", "First reading", "Fourth reading", "Second reading"} {
		path, _ := recordingWAV(t, t.TempDir(), "sample.wav", 2, 48*(50+i), 1100+100*i)
		addKeeperSample(t, root, path, label)
	}
	got := evalValue[[]struct{ Label string }](t, callInNewProcess(t, root, previewTime, "eval", keeperVoice+".samples"))
	want := []string{"Third reading", "First reading", "Fourth reading", "Second reading"}
	labels := make([]string, 0, len(got))
	for _, sample := range got {
		labels = append(labels, sample.Label)
	}
	if !slices.Equal(labels, want) {
		t.Errorf("sample labels in insertion order = %q, want %q", labels, want)
	}
	requireNoKeeperReference(t, root)
}

func Test_CUE_567_ListeningSamplesDoNotChangeCompiledRequests(t *testing.T) {
	requireScriptHelp(t, "", "production.compile", "plan-recordings")
	root := recordingProject(t, "integrated-scene@2", "")
	listeningCache(t)
	sample, _ := recordingWAV(t, t.TempDir(), "local-only.wav", 2, 48*2300, 3200)
	addKeeperSample(t, root, sample, "Local reference for comparison")
	review := passageReports(t, root, `for item in review.voice("keeper")["excerpts"]:
    listen(item["audio"], label="Local reference")`)
	if len(review.Audio) != 1 || len(review.Changes) != 0 {
		t.Fatalf("expected one listening sample from an unrecorded scene: %+v", review)
	}
	blocked := evalAt[[]voiceCompiledRequest](t, root, previewTime, keeperRequests)
	if len(blocked) != 1 || blocked[0].Action != "blocked" || len(blocked[0].References) != 0 {
		t.Fatalf("reviewing the listening sample supplied a generation reference: %+v", blocked)
	}
	path, _ := recordingWAV(t, t.TempDir(), "permitted.wav", 2, 48*2100, 2500)
	change := stageKeeperReference(t, root, path)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit this recording", "keeper"))
	before := compiledKeeperRequest(t, root)
	reference := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr))
	if len(before.References) != 1 || !containsExactValue(before.References[0], reference.Digest) {
		t.Fatalf("compiled request should contain the permitted recording: %+v", before)
	}
	for i, label := range []string{"Listen later", "Listen first"} {
		sample, original := recordingWAV(t, t.TempDir(), "sample.wav", 2, 48*(2200+i), 3100+100*i)
		addKeeperSample(t, root, sample, label)
		after := compiledKeeperRequest(t, root)
		if after.Digest != before.Digest || after.Prompt != before.Prompt ||
			len(after.References) != 1 || containsExactValue(after.References[0], bytesDigest(original)) {
			t.Fatalf("adding %q changed the request from %+v to %+v", label, before, after)
		}
		assertEqualJSON(t, after.References[0], before.References[0])
	}
}

type voiceCompiledRequest struct {
	Digest, Prompt, Action string
	References             []json.RawMessage
}

func compiledKeeperRequest(t *testing.T, root string) voiceCompiledRequest {
	t.Helper()
	requests := evalAt[[]voiceCompiledRequest](t, root, previewTime, requestFields(keeperRequests))
	if len(requests) != 1 || requests[0].Digest == "" || requests[0].Prompt == "" || requests[0].Action == "blocked" {
		t.Fatalf("expected a complete request for Keeper's scene, got %+v", requests)
	}
	return requests[0]
}

func Test_CUE_568_PermissionNamesEachVoiceAndBindsEachOriginal(t *testing.T) {
	root := authoringProject(t)
	commitIntake(t, root, `project.add_voice("keeper", name="Keeper", direction="Calm")
project.add_voice("caller", name="Caller", direction="Brisk")`, "Add the two voices")
	first, firstBytes := recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*2100, 2200)
	second, secondBytes := recordingWAV(t, t.TempDir(), "caller.wav", 2, 48*2300, 3700)
	const caller = `project.voice("caller")`
	change := saveRecordingScript(t, root, "", setKeeperReference+"\n"+
		caller+`.set_reference(files["caller"].audio)`, "reference="+first, "caller="+second)
	saved := evalAt[savedChange](t, root, previewTime, changeExpr(change.ID))
	for _, needs := range [][]json.RawMessage{change.Needs, saved.Needs} {
		for _, voice := range []string{"keeper", "caller"} {
			if !slices.ContainsFunc(needs, func(need json.RawMessage) bool {
				return containsExactValue(need, voice) || containsExactValue(need, "voice:"+voice)
			}) {
				t.Errorf("needs must name %s: %s", voice, needs)
			}
		}
	}
	before := callScript(t, root, "", previewTime, "", "eval", "project.revision")
	for _, permit := range [][]string{nil, {"keeper"}, {"caller"}} {
		failure := applyGenerationPermissions(t, root, change.ID, "Try an incomplete permission", permit...)
		diagnostic := scriptFailure(t, failure, "GENERATION_PERMISSION_REQUIRED")
		subject := strings.TrimPrefix(diagnostic.Subject, "voice:")
		if (subject != "keeper" && subject != "caller") || slices.Contains(permit, subject) {
			t.Errorf("permission %v should fail for an uncovered voice, got %+v", permit, diagnostic)
		}
		if after := callScript(t, root, "", previewTime, "", "eval", "project.revision"); after.projectIdentity != before.projectIdentity {
			t.Errorf("an incomplete permission changed the project identity")
		}
		requireNoKeeperReference(t, root)
		if got := evalAt[*voiceReferenceFact](t, root, previewTime, caller+".generation_ref"); got != nil {
			t.Errorf("an incomplete permission activated Caller's reference: %+v", got)
		}
	}

	const reason = "The producer permits both of these exact synthetic recordings"
	receipt, _ := receiptOf(t, applyGenerationPermissions(t, root, change.ID, reason, "keeper", "caller"))
	if receipt.Reason != reason {
		t.Errorf("approval receipt reason = %q, want %q", receipt.Reason, reason)
	}
	for _, item := range []struct {
		voice    string
		original []byte
	}{{keeperVoice, firstBytes}, {caller, secondBytes}} {
		got := evalValue[voiceReferenceFact](t, callInNewProcess(t, root, previewTime, "eval", voiceReferenceFields(item.voice+".generation_ref")))
		if got.SourceDigest != bytesDigest(item.original) {
			t.Errorf("%s was bound to %q, want %q", item.voice, got.SourceDigest, bytesDigest(item.original))
		}
		history := evalAt[json.RawMessage](t, root, previewTime, item.voice+".history()")
		if !containsExactValue(history, reason) {
			t.Errorf("%s history lost the permission reason: %s", item.voice, history)
		}
	}

	other, _ := recordingWAV(t, t.TempDir(), "another.wav", 2, 48*2100, 5500)
	replacement := stageKeeperReference(t, root, other)
	scriptFailure(t, applyGenerationPermissions(t, root, replacement.ID, "Try to reuse permission for a different recording"), "GENERATION_PERMISSION_REQUIRED")
	if got := evalAt[string](t, root, previewTime, keeperReferenceExpr+".source_digest"); got != bytesDigest(firstBytes) {
		t.Errorf("an unpermitted replacement changed the reference digest to %q", got)
	}
}

func Test_CUE_569_WithdrawalRetainsAudioAndOldChangeCannotRestorePermission(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", "")
	path, original := recordingWAV(t, t.TempDir(), "reference.wav", 2, 48*2100, 1900)
	wantPCM := playbackWAV(t, listenAt(t, root, previewTime, path, "--stereo").Audio).PCM
	change := stageKeeperReference(t, root, path)
	const initialReason = "Permit the first use of the synthetic recording"
	_, firstReceipt := receiptOf(t, applyGenerationPermissions(t, root, change.ID, initialReason, "keeper"))
	active := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr))
	const withdrawal = "The speaker withdrew permission"
	const clear = keeperVoice + `.clear_reference("` + withdrawal + `")`
	_, preview := preview(t, root, previewTime, clear+"\nreport("+keeperReferenceExpr+")")
	if len(preview.Reports) != 1 || string(preview.Reports[0]) != "null" {
		t.Errorf("staged withdrawal still exposes a generation reference: %s", preview.Reports)
	}
	withdrawn := onlyChange(t, preview)
	receiptOf(t, applyAt(t, root, previewTime, withdrawn.ID, "Record the withdrawal"))
	requireNoKeeperReference(t, root)

	history := evalValue[[]json.RawMessage](t, callInNewProcess(t, root, previewTime, "eval", keeperVoice+".history()"))
	i := slices.IndexFunc(history, func(event json.RawMessage) bool { return containsExactValue(event, initialReason) })
	j := slices.IndexFunc(history, func(event json.RawMessage) bool { return containsExactValue(event, withdrawal) })
	if i < 0 || j <= i {
		t.Errorf("history must preserve permission followed by its withdrawal: %s", history)
	}
	findRetainedAudio(t, root, original)

	_, replay := receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Retry the original change", "keeper"))
	assertEqualJSON(t, replay, firstReceipt)
	requireNoKeeperReference(t, root)

	review := passageReports(t, root, `for item in review.voice("keeper")["excerpts"]:
    listen(item["audio"], label="Retained after permission withdrawal")`)
	if len(review.Audio) != 1 || len(review.Changes) != 0 {
		t.Fatalf("the withdrawn recording should still play as a listening sample: %+v", review)
	}
	var clip listeningAudio
	requireOK(t, json.Unmarshal(review.Audio[0], &clip))
	assertSamples(t, listenInStereo(t, root, clip).PCM, wantPCM)
	requireNoKeeperReference(t, root)

	renewal := stageKeeperReference(t, root, path)
	scriptFailure(t, applyGenerationPermissions(t, root, renewal.ID, "Try to reuse the withdrawn permission"), "GENERATION_PERMISSION_REQUIRED")
	requireNoKeeperReference(t, root)
	receiptOf(t, applyGenerationPermissions(t, root, renewal.ID, "Explicitly permit the recording again", "keeper"))
	if after := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr)); after != active {
		t.Errorf("new permission should cover the same recording, got %+v, want %+v", after, active)
	}
}

func Test_CUE_570_ReferenceMustBeWholeNonsilentAndWithinDurationLimits(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	for _, test := range []struct {
		name, code    string
		frames, level int
	}{
		{"one frame below two seconds", "", 48000*2 - 1, 2000},
		{"one frame over thirty seconds", "", 48000*30 + 1, 2000},
		{"silent", "SILENT_AUDIO", 48000 * 2, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			path, _ := recordingWAV(t, t.TempDir(), "invalid.wav", 2, test.frames, test.level)
			result := runRecordingScript(t, root, "", setKeeperReference, "reference="+path)
			scriptFailure(t, result, test.code)
			requireNoKeeperReference(t, root)
		})
	}
	path, original := recordingWAV(t, t.TempDir(), "whole.wav", 2, 48000*3, 2500)
	result := runRecordingScript(t, root, "", keeperVoice+`.set_reference(files["reference"].audio.clip(0, 2500))`, "reference="+path)
	scriptFailure(t, result, "")
	requireNoKeeperReference(t, root)

	for _, seconds := range []int{2, 30} {
		atLimit, raw := recordingWAV(t, t.TempDir(), "at-limit.wav", 2, 48000*seconds, 2800)
		change := stageKeeperReference(t, root, atLimit)
		receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the full recording at the duration limit", "keeper"))
		got := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr))
		if got.DurationMS != int64(seconds*1000) || got.SourceDigest != bytesDigest(raw) {
			t.Errorf("reference at the %d-second limit lost original audio: %+v", seconds, got)
		}
	}

	commitRecording(t, root, "07", "performance", "voice-original", path)
	change := saveRecordingScript(t, root, "", keeperVoice+`.set_reference(project.take("voice-original"))`)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the whole retained performance", "keeper"))
	reference := evalAt[voiceReferenceFact](t, root, previewTime, voiceReferenceFields(keeperReferenceExpr))
	if reference.SourceDigest != bytesDigest(original) || reference.DurationMS != 3000 {
		t.Errorf("reference from take must preserve the whole original: %+v", reference)
	}
}

func Test_CUE_570_RejectsChangedRetainedSource(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	path, original := recordingWAV(t, t.TempDir(), "take.wav", 2, 48*2500, 2300)
	commitRecording(t, root, "07", "performance", "changed-voice", path)
	const set = keeperVoice + `.set_reference(project.take("changed-voice"))`
	staged := saveRecordingScript(t, root, "", set)
	retained := findRetainedAudio(t, root, original)
	_, replacement := recordingWAV(t, t.TempDir(), "replacement.wav", 2, 48*2500, 5100)
	for _, path := range retained {
		requireOK(t, os.WriteFile(path, replacement, 0600))
	}
	scriptFailure(t, applyGenerationPermissions(t, root, staged.ID, "Permit the reference previewed before damage", "keeper"), "STALE_AUDIO_SOURCE")
	scriptFailure(t, runRecordingScript(t, root, "", set), "STALE_AUDIO_SOURCE")
	requireNoKeeperReference(t, root)
}

func Test_CUE_571_ComparisonPlaysSamplesBeforeSelectedPerformances(t *testing.T) {
	listeningCache(t)
	root := comparisonPassageProject(t)
	attachComparisonTranscripts(t, root)
	commitIntake(t, root, `project.take("reading-07").set_mark("opening", start_ms=460, end_ms=565)`, "Confirm the passage in the first scene")
	alternate, _ := recordingWAV(t, t.TempDir(), "unselected.wav", 2, 48*1800, 1250)
	commitRecording(t, root, "07", "performance", "unselected", alternate)
	commitIntake(t, root, `project.take("unselected").set_mark("opening", start_ms=80, end_ms=175)`, "Mark a competing take that remains unselected")

	samplePCM := make([][]int16, 0, 2)
	for i, label := range []string{"Second idea", "First idea"} {
		path, _ := recordingWAV(t, t.TempDir(), label+".wav", 2, 48*(70+i*20), 3100+1000*i)
		samplePCM = append(samplePCM, playbackWAV(t, listenAt(t, root, previewTime, path, "--stereo").Audio).PCM)
		addKeeperSample(t, root, path, label)
	}
	requireNoKeeperReference(t, root)
	review := passageReports(t, root, `comparison = review.voice("keeper")
report(comparison)
for item in comparison["excerpts"]:
    listen(item["audio"], label="Voice comparison")`)
	comparison := passageReport[voicePassageResult](t, review, 0)
	if len(comparison.Excerpts) != 4 || len(review.Audio) != 4 || len(review.Changes) != 0 {
		t.Fatalf("expected two samples followed by two playable performances: %+v", review)
	}
	for i, pcm := range samplePCM {
		var item listeningAudio
		requireOK(t, json.Unmarshal(review.Audio[i], &item))
		assertSamples(t, listenInStereo(t, root, item).PCM, pcm)
	}
	for i, want := range []struct {
		scene, take string
		span        passageRange
	}{
		{"scene:07", "take:reading-07", passageRange{460, 565}},
		{"scene:03", "take:reading-03", passageRange{600, 840}},
	} {
		if actual := comparison.Excerpts[i+2].Scene; actual != want.scene {
			t.Errorf("performance %d = %s, want %s", i, actual, want.scene)
		}
		assertComparisonAudio(t, root, review.Audio[i+2], want.take, want.span)
	}
	requireNoKeeperReference(t, root)
}

func Test_CUE_572_ReferenceDigestMatchesTheWholePreparedMP3(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	original, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	path := writeScriptInput(t, t.TempDir(), "relay.mp3", original)
	facts, prepared := preparedVoiceAudio(t, path, original)
	if facts.Format != "mp3" || facts.Frames < facts.SampleRate*2 || facts.Frames > facts.SampleRate*30 ||
		!slices.ContainsFunc(prepared[44:], func(b byte) bool { return b != 0 }) {
		t.Fatalf("fixture must be a non-silent eligible MP3, got %+v", facts)
	}
	change := stageKeeperReference(t, root, path)
	requireOK(t, os.Remove(path))
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit the retained synthetic MP3", "keeper"))
	got := evalValue[voiceReferenceFact](t, callInNewProcess(t, root, previewTime, "eval", voiceReferenceFields(keeperReferenceExpr)))
	if got.Digest != bytesDigest(prepared) || got.SourceDigest != bytesDigest(original) || got.Digest == got.SourceDigest {
		t.Errorf("generation reference = %+v, want prepared WAV digest %s and original MP3 digest %s", got, bytesDigest(prepared), bytesDigest(original))
	}
	findRetainedAudio(t, root, original)
}

type referenceSourceReader struct{ *bytes.Reader }

func (referenceSourceReader) Close() error { return nil }

func preparedVoiceAudio(t *testing.T, name string, original []byte) (mix.Facts, []byte) {
	t.Helper()
	facts, value, err := mix.Open(mix.Source{Name: name, Open: func() (mix.SourceReader, int64, error) {
		return referenceSourceReader{bytes.NewReader(original)}, int64(len(original)), nil
	}}, mix.OpenOptions{})
	requireOK(t, err)
	var prepared bytes.Buffer
	requireOK(t, mix.WriteWAV(&prepared, value, mix.ReadOptions{}))
	return facts, prepared.Bytes()
}

func Test_CUE_572_SubmitSendsOnlyThePermittedPreparedAudio(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := recordingProject(t, "integrated-scene@2", "")
	original, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	path := writeScriptInput(t, t.TempDir(), "relay.mp3", original)
	_, prepared := preparedVoiceAudio(t, path, original)
	change := stageKeeperReference(t, root, path)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit this one recording for the offline order", "keeper"))
	reportedDigest := evalAt[string](t, root, previewTime, keeperReferenceExpr+".digest")
	sample, _ := recordingWAV(t, t.TempDir(), "local-only.wav", 2, 48*2400, 2600)
	addKeeperSample(t, root, sample, "Local pronunciation example")
	_, preview := preview(t, root, previewTime, `report(production.order(`+keeperRequests+`, label="Offline generation reference").summary())`)
	if len(preview.Reports) != 1 {
		t.Fatalf("expected a single order report, got %s", preview.Reports)
	}
	var order struct{ ID string }
	requireOK(t, json.Unmarshal(preview.Reports[0], &order))
	if order.ID == "" {
		t.Fatalf("expected a saved order, got %s", preview.Reports[0])
	}
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "budget", "1000000"))
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "",
		"grant", order.ID, "--reserve", "1000000", "--reason", "Authorize the one synthetic order"))

	var requests atomic.Int32
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			return nil, fmt.Errorf("unexpected offline request: %s %s", req.Method, req.URL.Redacted())
		}
		var body struct {
			References []struct {
				InputAudio struct{ Data string } `json:"input_audio"`
			} `json:"input_references"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		if len(body.References) != 1 {
			return nil, fmt.Errorf("expected only the permitted attachment, got %d", len(body.References))
		}
		data, found := strings.CutPrefix(body.References[0].InputAudio.Data, "data:audio/wav;base64,")
		if !found {
			return nil, fmt.Errorf("expected a WAV attachment")
		}
		attachment, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, err
		}
		if got := bytesDigest(attachment); got != reportedDigest || !bytes.Equal(attachment, prepared) {
			t.Errorf("wire reference digest = %s, want reported %s and prepared %s", got, reportedDigest, bytesDigest(prepared))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			ContentLength: int64(len(original)), Body: io.NopCloser(bytes.NewReader(original))}, nil
	})
	var out, stderr bytes.Buffer
	status := cue.RunWith([]string{"--project", root, "submit", order.ID}, strings.NewReader(""), &out, &stderr,
		scriptEnvironment(""), func() time.Time { return previewTime }, transport)
	result := successJSON[struct{ Parts []struct{ State string } }](t, decodeCommand(t, status, out.Bytes(), stderr.Bytes()))
	if requests.Load() != 1 || len(result.Parts) != 1 || result.Parts[0].State != "recorded" {
		t.Errorf("expected one offline request and one recorded part, got %d requests and %s", requests.Load(), out.Bytes())
	}
}
