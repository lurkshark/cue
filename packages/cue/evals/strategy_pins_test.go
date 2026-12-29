package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

type strategyRoute struct {
	Adapter  string `json:"adapter"`
	Via      string `json:"via"`
	Model    string `json:"model"`
	Supplier string `json:"supplier"`
	Template string `json:"template"`
}

type strategyDefinition struct {
	Version               int            `json:"version"`
	Layout                string         `json:"layout"`
	Guidance              string         `json:"guidance"`
	CostBasis             string         `json:"cost_basis,omitempty"`
	ReferenceRequirements string         `json:"reference_requirements,omitempty"`
	Limitations           string         `json:"limitations,omitempty"`
	Performance           strategyRoute  `json:"performance"`
	SFX                   *strategyRoute `json:"sfx,omitempty"`
	Ambience              *strategyRoute `json:"ambience,omitempty"`
}

type strategyView struct {
	Ref string `json:"ref"`
	strategyDefinition
}

const (
	strategySeedModel  = "bytedance-seed/seed-audio-1-5"
	strategyFalModel   = "bytedance/seed-audio-1.5/text-to-audio"
	strategyDramaModel = "fish-audio/drama-3"
)

func Test_CUE_161_StrategiesShowPresetsAndIntakeTradeoffs(t *testing.T) {
	t.Run("standalone discovery and inspection", func(t *testing.T) {
		t.Chdir(t.TempDir())
		listed := runStrategyCommand(t, "", "strategies")
		assertStrategyOptions(t, listed)

		for _, preset := range []struct {
			id, layout, seedVia string
		}{
			{"integrated-scene@2", "integrated", "openrouter"},
			{"layered-scene@2", "layered", "openrouter"},
			{"integrated-scene@1", "integrated", "openrouter"},
			{"layered-scene@1", "layered", "openrouter"},
			{"integrated-fal@1", "integrated", "fal"},
			{"layered-fal@1", "layered", "fal"},
		} {
			shown := showStrategy(t, preset.id)
			if shown.Version != 1 || shown.Layout != preset.layout {
				t.Errorf("%s has version %d and layout %q", preset.id, shown.Version, shown.Layout)
			}
			seedModel := strategySeedModel
			if preset.seedVia == "fal" {
				seedModel = strategyFalModel
			}
			if preset.layout == "integrated" {
				assertStrategyRoute(t, shown.Ref, &shown.Performance, "seed-scene", preset.seedVia, seedModel)
				if shown.SFX != nil || shown.Ambience != nil {
					t.Errorf("%s exposes isolated sound routes for integrated audio", shown.Ref)
				}
			} else {
				assertStrategyRoute(t, shown.Ref, &shown.Performance, "drama", "openrouter", strategyDramaModel)
				assertStrategyRoute(t, shown.Ref+" sfx", shown.SFX, "seed-sound", preset.seedVia, seedModel)
				assertStrategyRoute(t, shown.Ref+" ambience", shown.Ambience, "seed-sound", preset.seedVia, seedModel)
			}
		}
	})

	t.Run("intake at strategy choice", func(t *testing.T) {
		_, source := interviewProject(t)
		answers := interviewValues("")
		current, view := answerInterview(t, source.projectIdentity,
			"title", answers["title"], "treatment", answers["treatment"], "audience", answers["audience"],
			"narrator", answers["narrator"], "sound", answers["sound"])
		assertRemaining(t, view, "strategy")
		next := runStrategyCommand(t, "", "next")
		assertProjectResult(t, next, current)
		assertStrategyOptions(t, next)
	})
}

func Test_CUE_161_CustomIntakePinsTheImportedDefinition(t *testing.T) {
	root, source := interviewProject(t)
	caller := t.TempDir()
	t.Chdir(caller)
	scope := []string{"--project", root}
	def := integratedStrategyFixture()
	path := writeStrategyFile(t, caller, def)
	// The relative file belongs to the caller, even with an explicit project.
	writeStory(t, filepath.Join(root, filepath.Base(path)), "{competing invalid strategy")
	const id = "studio-scene@1"
	imported := runStrategyCommand(t, "", append(scope, "import", "strategy", filepath.Base(path), "--id", id)...)
	assertInterviewSuccess(t, imported, source.Project)

	writeStory(t, path, "The imported source definition has since changed.")
	answers := interviewValues(id)
	answered := runStrategyCommand(t, "", append(scope, "answer",
		"title", answers["title"], "treatment", answers["treatment"], "audience", answers["audience"],
		"narrator", answers["narrator"], "sound", answers["sound"], "strategy", id)...)
	assertInterviewSuccess(t, answered, source.Project)
	setup := runStrategyCommand(t, "", append(scope, "setup")...)
	assertInterviewSuccess(t, setup, source.Project)

	newer := def
	newer.Guidance = "Leave a longer beat before the reply."
	newer.Performance.Template = "Space the reply. {{notes}}\n{{cast}}\n{{sounds}}"
	current := importStrategy(t, setup.projectIdentity, "studio-scene@2", newer, scope...)
	requireOK(t, os.Remove(path))
	t.Chdir(root)
	if shown := showStrategy(t, id); shown.Performance != def.Performance || shown.Guidance != def.Guidance {
		t.Errorf("pinned definition changed after editing its input file and importing a newer version: %+v", shown)
	}
	if shown := showStrategy(t, "studio-scene@2"); shown.Performance != newer.Performance {
		t.Errorf("new version lost its distinct template: %+v", shown)
	}
	assertStrategyContext(t, current, id, def.Guidance)
}

func Test_CUE_162_ValidatesStrategyRoutesTemplatesAndPaths(t *testing.T) {
	_, current, _ := sceneBookProject(t, "integrated-scene@1")
	integrated, layered := integratedStrategyFixture(), layeredStrategyFixture()
	seed := integrated.Performance
	drama := layered.Performance
	sound := *layered.SFX
	mixed := integrated
	mixed.SFX = &sound
	wrongPerformance := layered
	wrongPerformance.Performance = seed
	invalid := []struct {
		name string
		edit func(string) string
	}{
		{"missing adapter", replaceStrategyJSON(`"adapter":"seed-scene",`, "")},
		{"unknown adapter", replaceStrategyJSON(`"seed-scene"`, `"raw-http"`)},
		{"unknown via", replaceStrategyJSON(`"via":"openrouter"`, `"via":"other-service"`)},
		{"missing model", replaceStrategyJSON(`"model":"`+seed.Model+`",`, "")},
		{"incompatible model", replaceStrategyJSON(seed.Model, drama.Model)},
		{"missing supplier", replaceStrategyJSON(`"supplier":"bytedance",`, "")},
		{"incompatible supplier", replaceStrategyJSON(`"supplier":"bytedance"`, `"supplier":"fish-audio"`)},
		{"unsafe model path", replaceStrategyJSON(seed.Model, "../../outside")},
		{"unsupported route field", replaceStrategyJSON(`"adapter":`, `"prompt_path":"../outside","adapter":`)},
		{"duplicated JSON field", replaceStrategyJSON(`"via":"openrouter"`, `"via":"other-service","via":"openrouter"`)},
		{"missing integrated cast", replaceStrategyJSON("{{cast}}", "")},
		{"missing integrated sounds", replaceStrategyJSON("{{sounds}}", "")},
		{"missing integrated notes", replaceStrategyJSON("{{notes}}", "")},
		{"duplicate integrated field", replaceStrategyJSON("{{sounds}}", "{{sounds}} {{sounds}}")},
		{"unsupported integrated field", replaceStrategyJSON("{{notes}}", "{{notes}} {{reading}}")},
		{"unknown format version", replaceStrategyJSON(`"version":1`, `"version":2`)},
	}
	assertInvalid := func(t *testing.T, name, id, body string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "strategy.json")
		writeStory(t, path, body)
		result := runStrategyCommand(t, "", "import", "strategy", path, "--id", id)
		assertInterviewRejection(t, result)
		if result.Error.Code != "INVALID_STRATEGY" {
			t.Errorf("%s: expected INVALID_STRATEGY, got %s", name, result.body)
		}
		assertProjectResult(t, runStrategyCommand(t, "", "status"), current)
	}
	integratedJSON := strategyJSON(t, integrated)
	t.Run("integrated routes and templates", func(t *testing.T) {
		for _, tc := range invalid {
			body := tc.edit(integratedJSON)
			if body == integratedJSON {
				t.Fatalf("%s: invalid fixture failed to alter the definition", tc.name)
			}
			assertInvalid(t, tc.name, "validation@1", body)
		}
	})

	layeredJSON := strategyJSON(t, layered)
	layeredInvalid := []struct{ name, body string }{
		{"integrated with isolated sound route", strategyJSON(t, mixed)},
		{"layered with integrated performance", strategyJSON(t, wrongPerformance)},
		{"fal used for Drama", strings.Replace(layeredJSON, `"via":"openrouter"`, `"via":"fal"`, 1)},
		{"missing Drama direction", strings.Replace(layeredJSON, "{{direction}}", "", 1)},
		{"missing Drama delivery", strings.Replace(layeredJSON, "{{delivery}}", "", 1)},
		{"missing Drama reading", strings.Replace(layeredJSON, "{{reading}}", "", 1)},
		{"duplicate Drama delivery", strings.Replace(layeredJSON, "{{delivery}}", "{{delivery}} {{delivery}}", 1)},
		{"unsupported Drama field", strings.Replace(layeredJSON, "{{direction}}", "{{direction}} {{sounds}}", 1)},
		{"missing Seed sound duration", strings.Replace(layeredJSON, "{{seconds}}", "", 1)},
		{"missing Seed sound description", strings.Replace(layeredJSON, "{{description}}", "", 1)},
		{"duplicate Seed sound description", strings.Replace(layeredJSON, "{{description}}", "{{description}} {{description}}", 1)},
		{"unsupported ambience field", replaceLastStrategyField(t, layeredJSON, "{{description}}", "{{description}} {{cast}}")},
		{"ambience missing sound duration", replaceLastStrategyField(t, layeredJSON, "{{seconds}}", "")},
		{"ambience missing sound description", replaceLastStrategyField(t, layeredJSON, "{{description}}", "")},
	}
	t.Run("layered routes and templates", func(t *testing.T) {
		for _, tc := range layeredInvalid {
			if tc.body == layeredJSON {
				t.Fatalf("%s: invalid fixture failed to alter the definition", tc.name)
			}
			assertInvalid(t, tc.name, "validation@1", tc.body)
		}
	})
	t.Run("unsafe and unversioned IDs", func(t *testing.T) {
		for _, id := range []string{"../validation@1", "/validation@1", "team/validation@1", "validation"} {
			assertInvalid(t, "invalid ID "+id, id, integratedJSON)
		}
	})

	// Reuse the rejected version ID to expose any partially registered invalid definition.
	current = importStrategy(t, current, "validation@1", layered)
	layered.SFX, layered.Ambience = nil, nil
	importStrategy(t, current, "dialogue-only@1", layered)
}

func Test_CUE_162_StrategyVersionsAreImmutableAndGuidanceIsLiteral(t *testing.T) {
	_, current, _ := sceneBookProject(t, "integrated-scene@1")
	const id = "literal-guide@1"
	def := integratedStrategyFixture()
	def.Guidance = "fail(\"Guidance ran as code\")\nproject.brief.update(title=\"Changed by strategy\")\n{{unexpanded}}"
	current = importStrategy(t, current, id, def)

	// Re-encode the same fields in a different order. Version identity is semantic.
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal([]byte(strategyJSON(t, def)), &fields))
	reordered, err := json.MarshalIndent(fields, "", "  ")
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "reordered.json")
	writeStory(t, path, string(reordered))
	assertProjectResult(t, runStrategyCommand(t, "", "import", "strategy", path, "--id", id), current)

	replacement := def
	replacement.Guidance = "A conflicting rewrite of the same version."
	for _, version := range []string{id, "integrated-scene@1"} {
		path := writeStrategyFile(t, t.TempDir(), replacement)
		result := runStrategyCommand(t, "", "import", "strategy", path, "--id", version)
		assertPlaybackFailure(t, result, "STRATEGY_VERSION_CONFLICT")
		assertSceneErrorSubject(t, result, version)
		assertProjectResult(t, runStrategyCommand(t, "", "status"), current)
	}

	if shown := showStrategy(t, id); shown.Guidance != def.Guidance || shown.Performance != def.Performance {
		t.Fatalf("rejected replacement changed the stored definition: %+v", shown)
	}
	const script = `project.set_strategy("literal-guide@1")
report(project.title)`
	args := workingApplyArgs("literal-guidance", "Use the imported model guidance.", "-")
	result := runStrategyCommand(t, script, args...)
	readWorkingCommit(t, result, current, "Use the imported model guidance.", true)
	var title string
	requireOK(t, json.Unmarshal(authoringReports(t, result, 1)[0], &title))
	if title != interviewValues(id)["title"] {
		t.Errorf("reading strategy guidance changed the title to %q", title)
	}
	assertStrategyContext(t, result.projectIdentity, id, def.Guidance)
}

func Test_CUE_163_StrategyImpactReportsMissingVoiceBindings(t *testing.T) {
	_, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	before := runStrategyCommand(t, "", "context", "01")
	cli := runStrategyCommand(t, "", "impact", "strategy", "layered-scene@1")
	hosted := runStrategyCommand(t, `project.set_strategy("layered-scene@1")`, "run", "-")
	want := []strategyBinding{{Scene: "scene:01", Job: "performance", Voice: "voice:dispatcher", Field: "fish_id"}}
	assertStrategyBindings(t, cli, current, want)
	assertStrategyBindings(t, hosted, current, want)
	assertEquivalentWorkflowResults(t, before, runStrategyCommand(t, "", "context", "01"))

	bound := dispatcherCard
	bound.FishID = "synthetic-fish-voice"
	path := filepath.Join(t.TempDir(), "bound.json")
	writeVoiceCard(t, path, bound)
	current = assertSceneWrite(t, current, runStrategyCommand(t, "", "import", "voice", path,
		"--id", "dispatcher", "--base", current.Revision))
	assertStrategyBindings(t, runStrategyCommand(t, "", "impact", "strategy", "layered-scene@1"), current, nil)
}

func Test_CUE_163_ActivationKeepsSelectionsAndChangesOnlyEffectiveJobs(t *testing.T) {
	_, current, source := sceneBookProject(t, "layered-scene@1")
	def := layeredStrategyFixture()
	guidanceOnly := def
	guidanceOnly.Guidance = "Let each reply end before the next begins."
	rerouted := guidanceOnly
	falSound := *def.SFX
	falSound.Via, falSound.Model = "fal", strategyFalModel
	rerouted.SFX = &falSound
	retemplated := guidanceOnly
	newSound := *def.SFX
	newSound.Template = "In a dry room, make {{description}} last {{seconds}} seconds."
	retemplated.SFX = &newSound
	for i, version := range []strategyDefinition{def, guidanceOnly, rerouted, retemplated} {
		current = importStrategy(t, current, fmt.Sprintf("independent-layers@%d", i+1), version)
	}
	scene := readyScene(source)
	scene.Cues = append(scene.Cues, sceneCue{ID: "room", Kind: "ambience", Description: "Distant rain", DurationMS: 2500})
	current = writeBookScene(t, current, "01", scene)
	bound := dispatcherCard
	bound.FishID = "synthetic-fish-voice"
	card := filepath.Join(t.TempDir(), "voice.json")
	writeVoiceCard(t, card, bound)
	current = assertSceneWrite(t, current, runStrategyCommand(t, "", "import", "voice", card,
		"--id", "dispatcher", "--base", current.Revision))
	voice := voiceView{readVoiceSummary(t, runStrategyCommand(t, "", "show", "voice:dispatcher"), "voice:dispatcher"), bound}

	current = applyStrategy(t, current, "independent-layers@1")
	beforeSource := runStrategyCommand(t, "", "show", source)
	beforeBrief := readInterview(t, runStrategyCommand(t, "", "show", "brief"))
	var takes []recordingView
	media := t.TempDir()
	for i, job := range []string{"performance", "chime", "room"} {
		path := writeRecordingWAV(t, media, job+".wav", int16(2000+i*1000))
		var take recordingView
		current, take = importRecording(t, current, path, "01", job, "original-"+job)
		requireOK(t, os.Remove(path))
		takes = append(takes, take)
		assertLedgerSuccess(t, runStrategyCommand(t, "", heardReviewArgs(
			take.Ref, take.Digest, "Heard the full imported take.", 0, take.DurationMS)...), current)
	}
	call := func(args ...string) commandResult { return runStrategyCommand(t, "", args...) }
	for _, take := range takes {
		approveTarget(t, current, call, take.Ref)
	}
	beforePreview := call("status", "01")

	for _, proposal := range []struct {
		id, changedJob string
	}{
		{"independent-layers@2", ""},
		{"independent-layers@3", "chime"},
		{"independent-layers@4", "chime"},
	} {
		t.Run(proposal.id, func(t *testing.T) {
			result := call("impact", "strategy", proposal.id)
			preview := readImpact(t, current, result)
			assertStrategyBindings(t, result, current, nil)
			assertImpactSet(t, "changed fields", preview.ChangedFields, "strategy")
			var changed, listening []impactJob
			for _, row := range preview.Recordings {
				if row.Dependency != "unchanged" {
					changed = append(changed, row.impactJob)
					if row.Dependency != "changed" || row.Take != "take:original-"+proposal.changedJob || row.RequestIdentity != "unassessed" {
						t.Errorf("changed job lost its selected imported take or provenance: %+v", row)
					}
				}
			}
			for _, row := range preview.Listening {
				if row.Job != "" {
					listening = append(listening, row)
				}
			}
			if proposal.changedJob != "" {
				want := impactJob{Scene: "scene:01", Job: proposal.changedJob}
				assertImpactSet(t, "changed jobs", changed, want)
				assertImpactSet(t, "recording jobs requiring listening", listening, want)
			} else {
				assertImpactSet(t, "changed jobs", changed)
				assertImpactSet(t, "recording jobs requiring listening", listening)
			}
			hosted := runStrategyCommand(t, strategySelectionScript(proposal.id), "run", "-")
			if staged := readImpact(t, current, hosted); !reflect.DeepEqual(staged, preview) {
				t.Errorf("hosted preview differs from CLI preview:\n%+v\n%+v", staged, preview)
			}
			assertEquivalentWorkflowResults(t, beforePreview, call("status", "01"))
			assertStrategyContext(t, current, "independent-layers@1", def.Guidance)
		})
	}

	current = applyStrategy(t, current, "independent-layers@2")
	for _, take := range takes {
		readApproval(t, current, call("status", "01"), take.Ref, "approved")
	}
	assertStrategyContext(t, current, "independent-layers@2", guidanceOnly.Guidance)

	current = applyStrategy(t, current, "independent-layers@3")
	assertStrategyContext(t, current, "independent-layers@3", rerouted.Guidance)
	assertBookDocument(t, current, "scene:01", scene)
	assertVoice(t, current, voice)
	gotBrief := assertExchangeBrief(t, current, "", beforeBrief.Text)
	if gotBrief.BriefRevision != beforeBrief.BriefRevision {
		t.Errorf("strategy activation changed the frozen brief revision from %s to %s", beforeBrief.BriefRevision, gotBrief.BriefRevision)
	}
	afterSource := call("show", source)
	var retained, original storyResult
	requireOK(t, json.Unmarshal(afterSource.body, &retained))
	requireOK(t, json.Unmarshal(beforeSource.body, &original))
	assertProjectResult(t, afterSource, current)
	if retained.Ref != original.Ref || retained.Digest != original.Digest || retained.Text != original.Text {
		t.Errorf("strategy activation changed the source: got %s, before %s", afterSource.body, beforeSource.body)
	}
	selection := `[project.scene("01").take(job).id for job in ["performance", "chime", "room"]]`
	assertHostedValue(t, evalHosted(t, selection),
		[]string{"original-performance", "original-chime", "original-room"})
	for _, take := range takes {
		shown := call("show", take.Ref)
		assertProjectResult(t, shown, current)
		assertShownRecording(t, shown, take)
	}
	status := call("status", "01")
	readApproval(t, current, status, "take:original-performance", "approved")
	readApproval(t, current, status, "take:original-room", "approved")
	readApproval(t, current, status, "take:original-chime", "stale")
}

func integratedStrategyFixture() strategyDefinition {
	return strategyDefinition{
		Version: 1, Layout: "integrated", Guidance: "Describe the sound in relation to the dialogue.",
		CostBasis: "Generated audio duration", ReferenceRequirements: "A permitted clip for each referenced speaker",
		Limitations: "Dialogue and sound share one recording",
		Performance: strategyRoute{
			Adapter: "seed-scene", Via: "openrouter", Model: strategySeedModel, Supplier: "bytedance",
			Template: "Cast:\n{{cast}}\nSounds:\n{{sounds}}\nNotes:\n{{notes}}",
		},
	}
}

func layeredStrategyFixture() strategyDefinition {
	sound := strategyRoute{
		Adapter: "seed-sound", Via: "openrouter", Model: strategySeedModel, Supplier: "bytedance",
		Template: "Make {{description}} last {{seconds}} seconds.",
	}
	bed := sound
	bed.Template = "For {{seconds}} seconds, sustain {{description}}."
	return strategyDefinition{
		Version: 1, Layout: "layered", Guidance: "Direct dialogue dry and keep room sound separate.",
		CostBasis: "Directed UTF-8 bytes and sound duration", ReferenceRequirements: "A Fish voice ID per speaker",
		Limitations: "Isolated recordings need assembly",
		Performance: strategyRoute{
			Adapter: "drama", Via: "openrouter", Model: strategyDramaModel, Supplier: "fish-audio",
			Template: "{{direction}}\n{{delivery}}\n{{reading}}",
		},
		SFX: &sound, Ambience: &bed,
	}
}

func runStrategyCommand(t *testing.T, stdin string, args ...string) commandResult {
	t.Helper()
	var out, errOut bytes.Buffer
	env := func(key string) string {
		switch key {
		case "OPENROUTER_API_KEY", "FAL_KEY":
			return "synthetic-offline-credential"
		default:
			return ""
		}
	}
	status := cue.RunWith(args, strings.NewReader(stdin), &out, &errOut, env,
		func() time.Time { return time.UnixMilli(1900000000000) }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
}

func assertStrategyOptions(t *testing.T, result commandResult) {
	t.Helper()
	if result.status != 0 {
		t.Fatalf("expected available strategies, got %s", result.body)
	}
	var view struct{ Strategies []strategyView }
	requireOK(t, json.Unmarshal(result.body, &view))
	legacy := false
	for _, s := range view.Strategies {
		if s.Ref == "strategy:integrated-scene@1" || s.Ref == "strategy:layered-scene@1" {
			legacy = true
		} else if legacy {
			t.Errorf("current strategy %s follows legacy options", s.Ref)
		}
	}
	for ref, layout := range map[string]string{
		"strategy:integrated-scene@2": "integrated",
		"strategy:layered-scene@2":    "layered",
		"strategy:integrated-scene@1": "integrated",
		"strategy:layered-scene@1":    "layered",
		"strategy:integrated-fal@1":   "integrated",
		"strategy:layered-fal@1":      "layered",
	} {
		var matches []strategyView
		for _, strategy := range view.Strategies {
			if strategy.Ref == ref {
				matches = append(matches, strategy)
			}
		}
		if len(matches) != 1 {
			t.Errorf("expected one option for %s, got %s", ref, result.body)
			continue
		}
		got := matches[0]
		if got.Layout != layout {
			t.Errorf("%s layout = %q, want %q", ref, got.Layout, layout)
		}
		for field, content := range map[string]string{
			"cost basis": got.CostBasis, "reference requirements": got.ReferenceRequirements,
			"limitations": got.Limitations, "guidance": got.Guidance,
		} {
			if strings.TrimSpace(content) == "" {
				t.Errorf("%s must explain its %s", ref, field)
			}
		}
	}
}

func showStrategy(t *testing.T, id string) strategyView {
	t.Helper()
	result := runStrategyCommand(t, "", "show", "strategy:"+id)
	if result.status != 0 {
		t.Fatalf("show strategy %s failed: %s", id, result.body)
	}
	var strategy strategyView
	requireOK(t, json.Unmarshal(result.body, &strategy))
	if strategy.Ref != "strategy:"+id {
		t.Errorf("show strategy %s returned %q", id, strategy.Ref)
	}
	return strategy
}

func assertStrategyRoute(t *testing.T, subject string, route *strategyRoute, adapter, via, model string) {
	t.Helper()
	if route == nil || route.Adapter != adapter || route.Via != via || route.Model != model ||
		strings.TrimSpace(route.Supplier) == "" || strings.TrimSpace(route.Template) == "" {
		t.Errorf("%s route = %+v, want %s via %s using %s, with a supplier and template", subject, route, adapter, via, model)
	}
}

func strategyJSON(t *testing.T, def strategyDefinition) string {
	t.Helper()
	body, err := json.Marshal(def)
	requireOK(t, err)
	return string(body)
}

func writeStrategyFile(t *testing.T, dir string, def strategyDefinition) string {
	t.Helper()
	path := filepath.Join(dir, "strategy.json")
	writeStory(t, path, strategyJSON(t, def))
	return path
}

func importStrategy(t *testing.T, current projectIdentity, id string, def strategyDefinition, scope ...string) projectIdentity {
	t.Helper()
	path := writeStrategyFile(t, t.TempDir(), def)
	result := runStrategyCommand(t, "", append(scope, "import", "strategy", path, "--id", id)...)
	assertInterviewSuccess(t, result, current.Project)
	return result.projectIdentity
}

func replaceStrategyJSON(from, to string) func(string) string {
	return func(body string) string { return strings.Replace(body, from, to, 1) }
}

func replaceLastStrategyField(t *testing.T, body, from, to string) string {
	t.Helper()
	i := strings.LastIndex(body, from)
	if i < 0 {
		t.Fatalf("field %q not present in fixture", from)
	}
	return body[:i] + to + body[i+len(from):]
}

func assertStrategyContext(t *testing.T, current projectIdentity, id, guidance string) {
	t.Helper()
	result := runStrategyCommand(t, "", "context", "01")
	assertLedgerSuccess(t, result, current)
	var view struct{ Strategy, Guidance string }
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.Strategy != id || view.Guidance != guidance {
		t.Errorf("context strategy and guidance = %+v, want %q and %q", view, id, guidance)
	}
}

type strategyBinding struct {
	Scene string `json:"scene"`
	Job   string `json:"job"`
	Voice string `json:"voice"`
	Field string `json:"field"`
}

func assertStrategyBindings(t *testing.T, result commandResult, current projectIdentity, want []strategyBinding) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var view struct {
		Impact struct {
			MissingBindings []strategyBinding `json:"missing_bindings"`
		} `json:"impact"`
	}
	requireOK(t, json.Unmarshal(result.body, &view))
	assertImpactSet(t, "missing bindings", view.Impact.MissingBindings, want...)
}

func strategySelectionScript(id string) string {
	return fmt.Sprintf("project.set_strategy(%q)", id)
}

func applyStrategy(t *testing.T, current projectIdentity, id string) projectIdentity {
	t.Helper()
	const reason = "Use the selected version for subsequent direction."
	// Restoring the same strategy from a later revision is a new selection.
	key := "select-" + id + "-" + current.Revision
	result := runStrategyCommand(t, strategySelectionScript(id), workingApplyArgs(key, reason, "-")...)
	readWorkingCommit(t, result, current, reason, true)
	return result.projectIdentity
}
