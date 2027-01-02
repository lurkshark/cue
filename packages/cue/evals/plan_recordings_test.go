package evals_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const planAll = "production.plan()"

type planJob struct {
	Job, Action, Reason string
	Digest              string
	Estimate            *int64 `json:"estimate_micros"`
	Reserve             *int64 `json:"reserve_micros"`
}

type planScene struct {
	Scene       string
	Jobs        []planJob
	EstimatedMS *int64 `json:"estimated_ms"`
	RecordedMS  *int64 `json:"recorded_ms"`
}

type planRuntime struct {
	EstimatedMS   *int64 `json:"estimated_ms"`
	CurrentMS     *int64 `json:"current_ms"`
	UnknownScenes int    `json:"unknown_scenes"`
}

type recordingPlan struct {
	Scenes             []planScene
	RatePreset         string `json:"rate_preset"`
	Exclusions         []string
	Forecast           *int64 `json:"forecast_micros"`
	ForecastIncomplete *bool  `json:"forecast_incomplete"`
	Incomplete         *bool
	PurchaseEstimate   *int64 `json:"new_estimate_micros"`
	PurchaseReserve    *int64 `json:"new_reserve_micros"`
	Total              *int64 `json:"total_micros"`
	Runtime            planRuntime
	Blockers           []struct {
		Reason string
		Scenes []string
		Jobs   []struct{ Scene, Job string }
	}
}

func reportedPlan(t *testing.T, output runPreview) recordingPlan {
	t.Helper()
	if len(output.Reports) != 1 {
		t.Fatalf("expected one plan report, got %s", output.Reports)
	}
	var plan recordingPlan
	requireOK(t, json.Unmarshal(output.Reports[0], &plan))
	return plan
}

func (p recordingPlan) scene(t *testing.T, ref string) planScene {
	t.Helper()
	i := slices.IndexFunc(p.Scenes, func(scene planScene) bool { return scene.Scene == ref })
	if i < 0 {
		t.Fatalf("plan omitted %s: %+v", ref, p.Scenes)
	}
	return p.Scenes[i]
}

func (s planScene) job(t *testing.T, name string) planJob {
	t.Helper()
	i := slices.IndexFunc(s.Jobs, func(job planJob) bool { return job.Job == name })
	if i < 0 {
		t.Fatalf("plan omitted job %s in %s: %+v", name, s.Scene, s.Jobs)
	}
	return s.Jobs[i]
}

func requirePlanAmount(t *testing.T, field string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s missing, want %d", field, want)
	} else if *got != want {
		t.Errorf("%s = %d, want %d", field, *got, want)
	}
}

func requirePlanFlag(t *testing.T, field string, got *bool, want bool) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s must be %t, got %v", field, want, got)
	}
}

type explicitRequest struct {
	Job, Prompt, Digest, Action string
	Estimate                    *int64 `json:"estimate_micros"`
	References                  []json.RawMessage
}

func requestFields(requests string) string {
	return `[{"job": r.job, "prompt": r.prompt, "digest": r.digest, "action": r.action, "estimate_micros": r.estimate_micros, "references": r.references} for r in ` + requests + `]`
}

func permittedPlanningReference(t *testing.T, root string) ([]byte, string) {
	t.Helper()
	path, original := recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*2100, 2200)
	change := stageKeeperReference(t, root, path)
	receiptOf(t, applyGenerationPermissions(t, root, change.ID, "Permit this exact synthetic WAV", "keeper"))
	_, prepared := preparedVoiceAudio(t, path, original)
	return prepared, bytesDigest(prepared)
}

type planningSeedInput struct {
	Model, Input   string
	ResponseFormat string `json:"response_format"`
	Provider       struct{ Only []string }
	References     []struct {
		Audio struct{ Data string } `json:"input_audio"`
	} `json:"input_references"`
}

func exportedSeedInput(t *testing.T, root, digest string) json.RawMessage {
	t.Helper()
	path := filepath.Join(t.TempDir(), "request.json")
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "export", "request:"+digest, path))
	payload, err := os.ReadFile(path)
	requireOK(t, err)
	var export struct {
		Body json.RawMessage
		Jobs []struct{ Body json.RawMessage }
	}
	requireOK(t, json.Unmarshal(payload, &export))
	if len(export.Jobs) == 1 {
		return export.Jobs[0].Body
	}
	if len(export.Body) != 0 {
		return export.Body
	}
	return payload
}

func Test_CUE_573_CompileExposesTheExactLocalRequestAndExportsTheAttachment(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	prepared, digest := permittedPlanningReference(t, root)
	before := callScript(t, root, "", previewTime, "", "eval", "project.revision")
	result := callScript(t, root, "", previewTime, "", "eval", requestFields(keeperRequests))
	requests := evalValue[[]explicitRequest](t, result)
	if len(requests) != 1 {
		t.Fatalf("want one integrated request, got %+v", requests)
	}
	request := requests[0]
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(request.Digest) ||
		!strings.Contains(request.Prompt, "The lantern is moving.") || request.Action != "record" ||
		strings.TrimPrefix(request.Job, "job:") != "performance" {
		t.Fatalf("wrong integrated request: %+v", request)
	}
	requirePlanAmount(t, "request price", request.Estimate, 7500)
	if len(request.References) != 1 || !containsExactValue(request.References[0], digest) ||
		bytes.Contains(result.body, []byte(base64.StdEncoding.EncodeToString(prepared))) ||
		bytes.Contains(result.body, []byte("data:audio/")) {
		t.Fatalf("compiled view should expose the permitted digest without audio: %s", result.body)
	}

	payload := exportedSeedInput(t, root, request.Digest)
	var wire planningSeedInput
	requireOK(t, json.Unmarshal(payload, &wire))
	if wire.Model != "bytedance-seed/seed-audio-1-5" || wire.Input != request.Prompt || wire.ResponseFormat != "mp3" ||
		!slices.Equal(wire.Provider.Only, []string{"seed"}) || len(wire.References) != 1 {
		t.Fatalf("export must contain the complete routed model input, got %.500s", payload)
	}
	encoded, hasWAV := strings.CutPrefix(wire.References[0].Audio.Data, "data:audio/wav;base64,")
	attachment, err := base64.StdEncoding.DecodeString(encoded)
	requireOK(t, err)
	if !hasWAV || !bytes.Equal(attachment, prepared) || bytesDigest(attachment) != digest {
		t.Error("export did not contain the exact WAV identified by the compiled digest")
	}
	after := callScript(t, root, "", previewTime, "", "eval", "project.revision")
	if after.projectIdentity != before.projectIdentity {
		t.Errorf("compile and export changed the production revision from %+v to %+v", before.projectIdentity, after.projectIdentity)
	}
}

func preparePlanningOrder(t *testing.T, root string) string {
	t.Helper()
	_, output := preview(t, root, previewTime, `report(production.order(`+keeperRequests+`, label="Offline parity").summary())`)
	if len(output.Reports) != 1 {
		t.Fatalf("expected one order, got %+v", output.Reports)
	}
	var order struct{ ID string }
	requireOK(t, json.Unmarshal(output.Reports[0], &order))
	if order.ID == "" {
		t.Fatalf("expected an addressable order: %s", output.Reports[0])
	}
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "budget", "1000000"))
	successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "grant", order.ID,
		"--reserve", "1000000", "--reason", "Allow the synthetic offline request"))
	return order.ID
}

func Test_CUE_573_ExportAgreesWithAnOfflineOrder(t *testing.T) {
	requireScriptHelp(t, "", "production.order", "orders-and-grants")
	requireScriptHelp(t, "", "submit", "submit-orders")
	root := recordingProject(t, "integrated-scene@2", "")
	permittedPlanningReference(t, root)
	request := compiledKeeperRequest(t, root)
	payload := exportedSeedInput(t, root, request.Digest)
	order := preparePlanningOrder(t, root)
	returnedAudio, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	var sent [][]byte
	var sentMu sync.Mutex
	transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" {
			return nil, fmt.Errorf("unexpected offline endpoint %s %s", req.Method, req.URL.Redacted())
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		sentMu.Lock()
		sent = append(sent, body)
		sentMu.Unlock()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			ContentLength: int64(len(returnedAudio)), Body: io.NopCloser(bytes.NewReader(returnedAudio))}, nil
	})
	var out, stderr bytes.Buffer
	status := cue.RunWith([]string{"--project", root, "submit", order}, strings.NewReader(""), &out, &stderr,
		scriptEnvironment(""), func() time.Time { return previewTime }, transport)
	successJSON[json.RawMessage](t, decodeCommand(t, status, out.Bytes(), stderr.Bytes()))
	if len(sent) != 1 {
		t.Fatalf("expected one submitted model input, got %d", len(sent))
	}
	if !json.Valid(payload) || !json.Valid(sent[0]) {
		t.Fatal("exported and submitted model inputs must be JSON")
	}
	var exported, submitted any
	requireOK(t, json.Unmarshal(payload, &exported))
	requireOK(t, json.Unmarshal(sent[0], &submitted))
	if !reflect.DeepEqual(exported, submitted) {
		t.Error("the exported model input differs from the submitted model input")
	}
}

func Test_CUE_575_CompileReturnsTextAndPriceForAMissingReference(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	requests := evalAt[[]explicitRequest](t, root, previewTime, requestFields(keeperRequests))
	if len(requests) != 1 || requests[0].Action != "blocked" || len(requests[0].References) != 0 ||
		!strings.Contains(requests[0].Prompt, "The lantern is moving.") || requests[0].Digest == "" {
		t.Fatalf("expected a blocked request with its directed text and identity, got %+v", requests)
	}
	requirePlanAmount(t, "missing-reference price", requests[0].Estimate, 7500)
}

func Test_CUE_575_BlockedRequestsRetainTheirForecastBeforeCasting(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	_, staged := preview(t, root, previewTime, `
story = project.source("story")
voice = project.voice("keeper")
pilot = project.add_voice("pilot", name="Pilot", direction="Dry")
caller = project.add_voice("caller", name="Caller", direction="Plain")
clerk = project.add_voice("clerk", name="Clerk", direction="Measured")
many = project.add_scene("08", title="The meeting", source=story)
many.say(voice, "Ready.", id="one")
many.say(pilot, "Waiting.", id="two")
many.say(caller, "Listening.", id="three")
many.say(clerk, "Proceed.", id="four")
many.set_beat("Four witnesses report.")
report(production.plan())`)
	plan := reportedPlan(t, staged)
	missing := plan.scene(t, "scene:07").job(t, "performance")
	many := plan.scene(t, "scene:08").job(t, "performance")
	if missing.Action != "blocked" || !strings.Contains(strings.ToLower(missing.Reason), "reference") ||
		!strings.Contains(strings.ToLower(missing.Reason), "keeper") {
		t.Errorf("missing-reference blocker should name the reference and voice, got %+v", missing)
	}
	if many.Action != "blocked" || !strings.Contains(many.Reason, "3") || !strings.Contains(many.Reason, "4") ||
		!strings.Contains(strings.ToLower(many.Reason), "voice") {
		t.Errorf("voice-limit blocker should name the provider limit, got %+v", many)
	}
	requirePlanAmount(t, "missing-reference price", missing.Estimate, 7500)
	requirePlanAmount(t, "four-voice price", many.Estimate, 15000)
	requirePlanAmount(t, "forecast", plan.Forecast, 22500)
	requirePlanFlag(t, "forecast completeness", plan.ForecastIncomplete, false)
	requirePlanAmount(t, "purchase subtotal", plan.PurchaseEstimate, 0)
	requirePlanFlag(t, "purchase completeness", plan.Incomplete, true)
	rate := strings.ToLower(plan.RatePreset)
	if !strings.Contains(rate, "offline") || !strings.Contains(rate, "historical") {
		t.Errorf("forecast rates should be labeled offline and historical, got %q", plan.RatePreset)
	}
	for _, group := range [][]string{{"cast", "casting"}, {"tests", "pronunciation tests"}, {"retakes"}} {
		if !slices.ContainsFunc(group, func(label string) bool { return slices.Contains(plan.Exclusions, label) }) {
			t.Errorf("forecast exclusions %v omit %v", plan.Exclusions, group)
		}
	}
}

func requirePlanActions(t *testing.T, plan recordingPlan, want map[string]map[string]string) {
	t.Helper()
	got := make(map[string]map[string]string)
	for _, scene := range plan.Scenes {
		if _, repeat := got[scene.Scene]; repeat {
			t.Errorf("plan repeats scene %s", scene.Scene)
		}
		jobs := make(map[string]string)
		got[scene.Scene] = jobs
		for _, job := range scene.Jobs {
			if _, repeat := jobs[job.Job]; repeat {
				t.Errorf("plan repeats %s in %s", job.Job, scene.Scene)
			}
			jobs[job.Job] = job.Action
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("jobs and actions = %v, want %v", got, want)
	}
}

func Test_CUE_576_PlanClassifiesEachJobAndUsesTheEarlierSceneForDuplicates(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="One distant bell", id="signal", duration_ms=400)
scene.music("score", description="A soft chord", id="score", duration_ms=900)
other = project.add_scene("08", title="The echo", source=story)
other.set_beat("The same bell rings again.")
other.say(voice, "A different line.", id="opening")
other.effect("bell", description="One distant bell", id="echo", duration_ms=400)
retired = project.add_scene("09", title="Cutaway", source=story)
retired.set_beat("Another sound.")
retired.say(voice, "Never played.", id="opening")
`)
	path, _ := recordingWAV(t, t.TempDir(), "keeper.wav", 2, 48*150, 900)
	commitRecording(t, root, "07", "performance", "keeper", path)
	commitIntake(t, root, `project.scene("09").retire("Cut this scene")`, "Retire the cutaway")
	want := map[string]map[string]string{
		"scene:07": {"performance": "kept", "signal": "record", "score": "import"},
		"scene:08": {"performance": "record", "echo": "duplicate"},
	}
	complete := evalAt[recordingPlan](t, root, previewTime, planAll)
	requirePlanActions(t, complete, want)
	requirePlanFlag(t, "purchase completeness with kept and import", complete.Incomplete, false)
	const bellPrice = int64(400 * 2500 / 1000)
	const keptDialogue = int64(len("[Quiet and deliberate]\n\nThe lantern is moving.") * 10)
	const newDialogue = int64(len("[Quiet and deliberate]\n\nA different line.") * 10)
	requirePlanAmount(t, "full forecast including both bells", complete.Forecast, keptDialogue+newDialogue+2*bellPrice)
	requirePlanFlag(t, "forecast completeness with kept and import", complete.ForecastIncomplete, false)
	requirePlanAmount(t, "full purchase subtotal", complete.PurchaseEstimate, newDialogue+bellPrice)
	requirePlanAmount(t, "full purchase total", complete.Total, newDialogue+bellPrice)
	requirePlanAmount(t, "full purchase reserve", complete.PurchaseReserve, newDialogue+bellPrice*3/2)
	soundOnly := evalAt[recordingPlan](t, root, previewTime, `production.plan(scenes=[project.scene("07")])`)
	requirePlanActions(t, soundOnly, map[string]map[string]string{"scene:07": want["scene:07"]})
	requirePlanAmount(t, "single scene purchase price", soundOnly.PurchaseEstimate, 1000)
	requirePlanAmount(t, "single scene total", soundOnly.Total, 1000)
	requirePlanAmount(t, "single scene reserve", soundOnly.PurchaseReserve, 1500)
	commitIntake(t, root, `project.add_scene("10", title="Unwritten scene", source=project.source("story"))`, "Leave an unwritten draft")
	want["scene:10"] = map[string]string{"performance": "blocked"}
	requirePlanActions(t, evalAt[recordingPlan](t, root, previewTime, planAll), want)
}

func Test_CUE_577_PurchaseSubtotalAndReserveUseOnlyRecordJobs(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A single knock", id="knock", duration_ms=401)
unknown = project.add_scene("08", title="The wait", source=story)
unknown.set_beat("The crowd continues.")
uncast = project.add_voice("uncast", name="Uncast", direction="Plain")
unknown.say(uncast, "Can anyone hear?", id="opening")
unknown.effect("step", description="A quick step", id="step", duration_ms=200)
unknown.ambience("crowd", description="A long crowd", id="crowd", duration_ms=4000000000000000000)
`)
	plan := evalAt[recordingPlan](t, root, previewTime, planAll)
	keeper := plan.scene(t, "scene:07").job(t, "performance")
	knock := plan.scene(t, "scene:07").job(t, "knock")
	other := plan.scene(t, "scene:08")
	step := other.job(t, "step")
	unknown := other.job(t, "crowd")
	blocked := other.job(t, "performance")
	if keeper.Action != "record" || knock.Action != "record" || step.Action != "record" || blocked.Action != "blocked" ||
		unknown.Action != "unpriced" || unknown.Estimate != nil {
		t.Fatalf("unexpected purchase actions and unknown price: %+v", plan.Scenes)
	}
	requirePlanAmount(t, "directed text price", keeper.Estimate, int64(len("[Quiet and deliberate]\n\nThe lantern is moving."))*10)
	if keeper.Estimate == nil || blocked.Estimate == nil {
		t.Fatal("both complete directed lines must have estimates")
	}
	requirePlanAmount(t, "text reserve", keeper.Reserve, *keeper.Estimate)
	requirePlanAmount(t, "401 ms price", knock.Estimate, 1003)
	requirePlanAmount(t, "401 ms reserve", knock.Reserve, 1505)
	requirePlanAmount(t, "same-scene priced job", step.Estimate, 500)
	requirePlanAmount(t, "same-scene priced job reserve", step.Reserve, 750)
	subtotal := *keeper.Estimate + 1003 + 500
	requirePlanAmount(t, "known purchase subtotal", plan.PurchaseEstimate, subtotal)
	requirePlanAmount(t, "purchase reserve", plan.PurchaseReserve, *keeper.Estimate+1505+750)
	requirePlanAmount(t, "all known forecasts", plan.Forecast, subtotal+*blocked.Estimate)
	requirePlanFlag(t, "forecast completeness", plan.ForecastIncomplete, true)
	requirePlanFlag(t, "purchase completeness", plan.Incomplete, true)
	if plan.Total != nil {
		t.Errorf("unpriced work must leave the total unknown, got %d", *plan.Total)
	}

	_, cast := preview(t, root, previewTime, `project.voice("uncast").set_provider_voice("offline-uncast")
report(production.plan())`)
	unpricedOnly := reportedPlan(t, cast)
	if len(unpricedOnly.Blockers) != 0 || unpricedOnly.scene(t, "scene:08").job(t, "crowd").Action != "unpriced" {
		t.Fatalf("cast fixture should have only unpriced work, got %+v", unpricedOnly)
	}
	requirePlanFlag(t, "purchase incomplete with only unpriced work", unpricedOnly.Incomplete, true)
	if unpricedOnly.Total != nil {
		t.Errorf("unpriced work without blockers must leave the total unknown, got %d", *unpricedOnly.Total)
	}
}

func Test_CUE_578_TheSameBlockerGroupsEveryAffectedScene(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", addProgramScene("08", "")+`
other = project.add_voice("other", name="Other", direction="Plain")
separate = project.add_scene("09", title="The answer", source=story)
separate.set_beat("The other speaker answers.")
separate.say(other, "Clear.", id="opening")
`)
	plan := evalAt[recordingPlan](t, root, previewTime, planAll)
	if len(plan.Blockers) != 2 {
		t.Fatalf("expected two missing-reference blockers for distinct voices, got %+v", plan.Blockers)
	}
	want := map[string][]string{"keeper": {"scene:07", "scene:08"}, "other": {"scene:09"}}
	for _, blocker := range plan.Blockers {
		scenes := blocker.Scenes
		if len(scenes) == 0 {
			for _, job := range blocker.Jobs {
				scenes = append(scenes, job.Scene)
			}
		}
		voice := "keeper"
		if strings.Contains(strings.ToLower(blocker.Reason), "other") {
			voice = "other"
		} else if !strings.Contains(strings.ToLower(blocker.Reason), "keeper") {
			t.Errorf("blocker does not identify the common missing reference: %+v", blocker)
		}
		slices.Sort(scenes)
		if !slices.Equal(scenes, want[voice]) {
			t.Errorf("blocker for %s groups %v, want %v", voice, scenes, want[voice])
		}
		delete(want, voice)
	}
}

func Test_CUE_579_ProgramLengthUsesRecordedAndEstimatedScenesAndMarksUnknowns(t *testing.T) {
	root := programFixture(t, 2)
	programRecording(t, root, "07", 900, stereoTone(900, 3600, 4100))
	plan := evalAt[recordingPlan](t, root, previewTime, planAll)
	requirePlanAmount(t, "first scene estimate", plan.scene(t, "scene:07").EstimatedMS, 3000)
	requirePlanAmount(t, "first scene recording", plan.scene(t, "scene:07").RecordedMS, 900)
	requirePlanAmount(t, "second scene estimate", plan.scene(t, "scene:08").EstimatedMS, 3000)
	if plan.scene(t, "scene:08").RecordedMS != nil {
		t.Error("the unrecorded scene reports a recorded length")
	}
	requirePlanAmount(t, "estimated program length", plan.Runtime.EstimatedMS, 6000)
	requirePlanAmount(t, "current program length", plan.Runtime.CurrentMS, 3900)
	if plan.Runtime.UnknownScenes != 0 {
		t.Errorf("all scene lengths are known, got %+v", plan.Runtime)
	}

	_, staged := preview(t, root, previewTime, `project.add_scene("09", title="Unwritten", source=project.source("story"))
report(production.plan())`)
	unknown := reportedPlan(t, staged)
	if unknown.Runtime.UnknownScenes != 1 || unknown.Runtime.CurrentMS != nil || unknown.Runtime.EstimatedMS != nil {
		t.Errorf("an unwritten scene should make the full length unknown, got %+v", unknown.Runtime)
	}
	still := evalAt[recordingPlan](t, root, previewTime, planAll)
	requirePlanAmount(t, "saved plan's current duration", still.Runtime.CurrentMS, 3900)
}

func Test_CUE_580_RecordedLengthUsesTheCurrentEditAndSoundTailInsteadOfAnOlderMix(t *testing.T) {
	for _, strategy := range []string{"integrated-scene@2", "layered-scene@2"} {
		t.Run(strategy, func(t *testing.T) {
			listeningCache(t)
			root := recordingProject(t, strategy, "")
			programRecording(t, root, "07", 600, stereoTone(900, 3600, 4100))
			old := readDeliverySummary(t, renderProgram(t, root))
			if old.DurationMS != 600 {
				t.Fatalf("old render length should be 600 ms, got %d", old.DurationMS)
			}
			commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(0, 450))`, "Trim the recorded dialogue")
			t.Run("trimmed dialogue", func(t *testing.T) {
				trimmed := evalAt[recordingPlan](t, root, previewTime, planAll)
				requirePlanAmount(t, "edited recording length", trimmed.scene(t, "scene:07").RecordedMS, 450)
			})
			layeredSound(t, root, "tail", 180, stereoTone(625, 1800, 2100))
			commitIntake(t, root, editScene+`scene.place(project.sound("tail").audio, id="tail", at_ms=400)`, "Place a sound extending past the edit")
			checked := readDeliverySummary(t, checkProgram(t, root))
			if checked.DurationMS != 580 {
				t.Fatalf("current program should play for 580 ms, got %d", checked.DurationMS)
			}
			plan := evalAt[recordingPlan](t, root, previewTime, planAll)
			requirePlanAmount(t, "program scene length", plan.scene(t, "scene:07").RecordedMS, int64(checked.DurationMS))
			requirePlanAmount(t, "current program length", plan.Runtime.CurrentMS, int64(checked.DurationMS))
		})
	}
}

type planningImpactJob struct {
	Scene, Job          string
	BeforeRequestDigest string `json:"before_request_digest"`
	AfterRequestDigest  string `json:"after_request_digest"`
}

type planningImpact struct {
	Recordings       []planningImpactJob
	ReusableRequests []planningImpactJob `json:"reusable_requests"`
	StaleDecisions   []string            `json:"stale_decisions"`
}

func planningRequestDigests(t *testing.T, root string) map[string]string {
	t.Helper()
	return evalAt[map[string]string](t, root, previewTime, `{r.job: r.digest for r in `+keeperRequests+`}`)
}

func reportPlanningChange(t *testing.T, root, edit string) (savedChange, planningImpact, map[string]string, recordingPlan) {
	t.Helper()
	_, staged := preview(t, root, previewTime, edit+"\n"+`report(project.impact())
report({r.job: r.digest for r in `+keeperRequests+`})
report(production.plan(scenes=[project.scene("07")]))`)
	if len(staged.Reports) != 3 {
		t.Fatalf("expected the staged impact, request digests and plan, got %s", staged.Reports)
	}
	var impact planningImpact
	var digests map[string]string
	var plan recordingPlan
	requireOK(t, json.Unmarshal(staged.Reports[0], &impact))
	requireOK(t, json.Unmarshal(staged.Reports[1], &digests))
	requireOK(t, json.Unmarshal(staged.Reports[2], &plan))
	return onlyChange(t, staged), impact, digests, plan
}

func assertPlanningRequestChange(t *testing.T, impact planningImpact, changed string, before, after map[string]string, reusable ...string) {
	t.Helper()
	if before[changed] == "" || after[changed] == "" || before[changed] == after[changed] {
		t.Errorf("staged request %s must change digest: %q -> %q", changed, before[changed], after[changed])
	}
	for _, job := range reusable {
		if before[job] == "" || before[job] != after[job] {
			t.Errorf("reusable request %s must keep its digest: %q -> %q", job, before[job], after[job])
		}
	}
	if len(impact.Recordings) != 1 {
		t.Errorf("expected one changed request, got %+v", impact.Recordings)
	} else {
		job := impact.Recordings[0]
		if job.Scene != "scene:07" || job.Job != changed ||
			job.BeforeRequestDigest != before[changed] || job.AfterRequestDigest != after[changed] {
			t.Errorf("impact recorded the wrong request change: %+v", job)
		}
	}
	got := make([]string, 0, len(impact.ReusableRequests))
	for _, job := range impact.ReusableRequests {
		got = append(got, job.Scene+"/"+job.Job)
	}
	want := make([]string, 0, len(reusable))
	for _, job := range reusable {
		want = append(want, "scene:07/"+job)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("reusable requests = %q, want %q", got, want)
	}
}

func Test_CUE_574_StagedTextChangeDistinguishesChangedAndReusableJobsAndApprovals(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="One distant strike", id="signal", duration_ms=400)
`)
	dir := t.TempDir()
	dialogue, _ := recordingWAV(t, dir, "dialogue.wav", 2, 48*220, 900)
	effect, _ := recordingWAV(t, dir, "effect.wav", 2, 48*400, 2000)
	commitRecording(t, root, "07", "performance", "keeper", dialogue)
	commitRecording(t, root, "07", "signal", "bell", effect)
	commitIntake(t, root, editScene+`scene.place(scene.track("signal"), id="placed-bell", at_ms=55)`, "Place the recorded bell before approving the scene")
	approveDecisionTargets(t, root, decisionVoice, decisionScript, decisionTake, "take:bell")
	approveDecisionTargets(t, root, decisionScene)
	before := planningRequestDigests(t, root)
	change, impact, after, _ := reportPlanningChange(t, root, decisionLineEdit)
	assertPlanningRequestChange(t, impact, "performance", before, after, "signal")
	stale := slices.Clone(impact.StaleDecisions)
	slices.Sort(stale)
	want := []string{decisionScene, decisionScript, decisionTake}
	slices.Sort(want)
	if !slices.Equal(stale, want) {
		t.Errorf("stale approvals = %q, want %q", stale, want)
	}
	var saved planningImpact
	requireOK(t, json.Unmarshal(change.Impact, &saved))
	if !reflect.DeepEqual(saved, impact) {
		t.Errorf("saved impact %+v differs from the impact reported by the script %+v", saved, impact)
	}
	requireApprovalState(t, root, decisionTake, "approved")
	if committed := planningRequestDigests(t, root); !reflect.DeepEqual(committed, before) {
		t.Errorf("preview changed committed requests, got %v, want %v", committed, before)
	}
	receiptOf(t, applyAt(t, root, previewTime, change.ID, "Accept the new spoken line"))
	requireApprovalState(t, root, decisionTake, "stale")
	requireApprovalState(t, root, "take:bell", "approved")
	if committed := planningRequestDigests(t, root); !reflect.DeepEqual(committed, after) {
		t.Errorf("applied request digests = %v, want staged %v", committed, after)
	}
}

func Test_CUE_581_StrategyChangesOnlyAffectedRequestsAndPreservesProductionInputs(t *testing.T) {
	root := recordingProject(t, "layered-scene@2", `
voice.set_provider_voice("offline-keeper")
scene.effect("bell", description="A distant strike", id="signal", duration_ms=400)
scene.ambience("room", description="Soft room tone", id="bed", duration_ms=800)
`)
	dialogue, _ := recordingWAV(t, t.TempDir(), "dialogue.wav", 2, 48*240, 900)
	commitRecording(t, root, "07", "performance", "keeper", dialogue)
	setup := "definition = " + layeredDefinition + "\n" + addStrategy("route-check@1", "definition") + "\n" + strategySelection("route-check@1")
	commitIntake(t, root, setup, "Use a custom strategy")
	const production = `[project.scene("07").script.text, [v.summary() for v in project.voices], project.scene("07").take("performance").ref, project.scene("07").take("performance").digest]`
	original := evalAt[json.RawMessage](t, root, previewTime, production)
	before := planningRequestDigests(t, root)
	priorPlan := evalAt[recordingPlan](t, root, previewTime, planAll)
	if priorPlan.scene(t, "scene:07").job(t, "signal").Action != "record" {
		t.Fatal("the sound should be eligible for recording before the strategy change")
	}

	switchEffects := "definition = " + layeredDefinition + "\n" + `definition["sfx"] = definition["ambience"]` + "\n" +
		addStrategy("route-check@2", "definition") + "\n" + strategySelection("route-check@2")
	newRoute, impact, after, stagedPlan := reportPlanningChange(t, root, switchEffects)
	assertPlanningRequestChange(t, impact, "signal", before, after, "performance", "bed")
	stagedSignal := stagedPlan.scene(t, "scene:07").job(t, "signal")
	if stagedSignal.Digest != after["signal"] {
		t.Errorf("staged plan should contain the staged request digest %s, got %+v", after["signal"], stagedSignal)
	}
	if committed := planningRequestDigests(t, root); !reflect.DeepEqual(committed, before) {
		t.Errorf("strategy preview changed saved request digests: %v", committed)
	}
	receiptOf(t, applyAt(t, root, previewTime, newRoute.ID, "Choose a different route for effects"))
	assertSelectedStrategy(t, root, "route-check@2")
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, production), original)
	if committed := planningRequestDigests(t, root); !reflect.DeepEqual(committed, after) {
		t.Errorf("committed route produces %v, want staged %v", committed, after)
	}

	guidanceOnly := "definition = " + layeredDefinition + "\n" + `definition["sfx"] = definition["ambience"]
definition["guidance"] = "Keep a separate production log."` + "\n" +
		addStrategy("route-check@3", "definition") + "\n" + strategySelection("route-check@3")
	newGuidance, guidanceImpact, unchanged, _ := reportPlanningChange(t, root, guidanceOnly)
	if len(guidanceImpact.Recordings) != 0 || !reflect.DeepEqual(unchanged, after) {
		t.Errorf("guidance-only edit changed model requests: %+v, %v -> %v", guidanceImpact, after, unchanged)
	}
	receiptOf(t, applyAt(t, root, previewTime, newGuidance.ID, "Update only the guidance"))
	if selected := assertSelectedStrategy(t, root, "route-check@3"); selected.Guidance != "Keep a separate production log." {
		t.Errorf("expected the amended guidance, got %+v", selected)
	}
	assertEqualJSON(t, evalAt[json.RawMessage](t, root, previewTime, production), original)
}
