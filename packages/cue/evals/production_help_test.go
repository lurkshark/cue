package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var productionHelpTopics = []string{
	"adapt", "cast", "pronounce", "record", "review", "repair", "mix", "layers", "assemble", "deliver", "money", "policy", "automate",
}

type productionHelpPage struct {
	Topic, Summary string
	Previous, Next []string
	Steps          []string
	Examples       []productionHelpExample
	Operations     []struct{ Name string }
}

type productionHelpExample struct {
	Title, Description, Project string
	Args                        []string
	Bind                        map[string]string
}

func productionHelp(t *testing.T, topic string) productionHelpPage {
	t.Helper()
	result := callScriptWithEnvironment(t, "", "", previewTime, productionHelpEnvironment, "help", topic)
	page := successJSON[productionHelpPage](t, result)
	if page.Topic != topic || strings.TrimSpace(page.Summary) == "" {
		t.Fatalf("help did not return the %q workflow page: %s", topic, result.body)
	}
	return page
}

func productionHelpEnvironment(name string) string {
	if name == "XDG_CACHE_HOME" {
		return os.Getenv(name)
	}
	return ""
}

func requireProductionGuidance(t *testing.T, guidance string, meanings ...string) {
	t.Helper()
	for _, meaning := range meanings {
		if !regexp.MustCompile(`(?i)` + meaning).MatchString(guidance) {
			t.Errorf("help lacks guidance matching %q in %q", meaning, guidance)
		}
	}
}

func (page productionHelpPage) guidance() string {
	prose := append([]string{page.Summary}, page.Steps...)
	for _, example := range page.Examples {
		prose = append(prose, example.Title, example.Description)
	}
	return strings.Join(prose, "\n")
}

func Test_CUE_644_AdaptationTakesVisualActionToSceneSound(t *testing.T) {
	t.Chdir(t.TempDir())
	page := productionHelp(t, "adapt")
	requireProductionGuidance(t, page.guidance(),
		`fidel|faithful|preserv`, `length|duration|runtime`, `voic|speaker|cast`,
		`recurr|motif|repeat`, `pronun|glossary`, `visual|visible|see|screen`, `hear|audib|sound`)
	walk := newProductionHelpWalk(t)
	walk.run(t, page)
	stories := evalAt[[]string](t, walk.root, previewTime, `[s.text for s in project.sources]`)
	scripts := evalAt[[]string](t, walk.root, previewTime, `[s.script.text for s in project.scenes]`)
	if len(stories) == 0 || !slices.ContainsFunc(scripts, func(script string) bool { return strings.Contains(script, "[effect ") }) {
		t.Errorf("the adaptation must turn the example story into a scene with a scripted sound, got stories %v and scripts %v", stories, scripts)
	}
}

func Test_CUE_645_RecordUsesStrategyAndKeepsHelpOutOfRequests(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	permittedPlanningReference(t, root)
	const compiled = `production.compile(project.scene("07"))`
	before := evalAt[[]explicitRequest](t, root, previewTime, requestFields(compiled))
	if len(before) == 0 || before[0].Prompt == "" || before[0].Digest == "" {
		t.Fatalf("fixture did not produce a model request: %+v", before)
	}
	t.Chdir(root)
	page := productionHelp(t, "record")
	requireProductionGuidance(t, page.guidance(),
		`strateg`, `timing|pause|duration`, `effect|sfx`, `acting|direction|delivery`,
		`forbid|never|cannot|can.t|don.t|do not|not allow|avoid`, `correct|fix|revis|instead`)
	var scripts []string
	for _, example := range page.Examples {
		if i := slices.Index(example.Args, "-e"); i >= 0 && i+1 < len(example.Args) && example.Args[0] == "run" {
			scripts = append(scripts, example.Args[i+1])
		}
	}
	if len(scripts) < 2 || !slices.ContainsFunc(scripts[1:], func(script string) bool { return script != scripts[0] }) {
		t.Errorf("record help must show a correct script and a distinct corrected script: %v", scripts)
	}
	after := evalAt[[]explicitRequest](t, root, previewTime, requestFields(compiled))
	want, err := json.Marshal(before)
	requireOK(t, err)
	got, err := json.Marshal(after)
	requireOK(t, err)
	assertEqualJSON(t, got, want)
}

func Test_CUE_646_HelpTopicsLinkStoryToDelivery(t *testing.T) {
	t.Chdir(t.TempDir())
	overview := successJSON[struct{ Topics []string }](t, callScriptWithEnvironment(t, "", "", previewTime, productionHelpEnvironment, "help"))
	pages := make(map[string]productionHelpPage, len(productionHelpTopics))
	for _, topic := range productionHelpTopics {
		t.Run(topic, func(t *testing.T) {
			if !slices.Contains(overview.Topics, topic) {
				t.Errorf("overview help omits %q", topic)
			}
			page := productionHelp(t, topic)
			pages[topic] = page
			if len(page.Previous) == 0 || len(page.Next) == 0 || len(page.Examples) == 0 {
				t.Fatalf("%s needs previous and next steps and a runnable example: %+v", topic, page)
			}
			for _, link := range slices.Concat(page.Previous, page.Next) {
				if link == topic || strings.TrimSpace(link) == "" {
					t.Errorf("%s has an invalid workflow link %q", topic, link)
					continue
				}
				successJSON[json.RawMessage](t, callScriptWithEnvironment(t, "", "", previewTime, productionHelpEnvironment, "help", link))
			}
		})
	}
	if path := productionHelpPath(pages, "adapt", "deliver"); len(path) == 0 {
		t.Error("following next topics from adapt never reaches deliver")
	}
	for _, stage := range []string{"cast", "pronounce", "record", "review", "repair", "assemble"} {
		if len(productionHelpPath(pages, "adapt", stage)) == 0 || len(productionHelpPath(pages, stage, "deliver")) == 0 {
			t.Errorf("%s is missing from the linked story-to-delivery workflow", stage)
		}
	}
}

func productionHelpPath(pages map[string]productionHelpPage, from, to string) []string {
	paths := [][]string{{from}}
	seen := map[string]bool{from: true}
	for len(paths) > 0 {
		path := paths[0]
		paths = paths[1:]
		topic := path[len(path)-1]
		if topic == to {
			return path
		}
		for _, next := range pages[topic].Next {
			if !seen[next] {
				paths = append(paths, append(slices.Clone(path), next))
				seen[next] = true
			}
		}
	}
	return nil
}

func Test_CUE_649_ReviewDistinguishesPlaybackFromOtherEffects(t *testing.T) {
	t.Chdir(t.TempDir())
	page := productionHelp(t, "review")
	requireProductionGuidance(t, page.guidance(),
		`only[^.\n]*(play|hear|heard)|(play|hear|heard)[^.\n]*only`,
		`(?:check|render|export)[^.\n]*(?:not|never|doesn.t)[^.\n]*(?:listen|hear)|(?:not|never|doesn.t)[^.\n]*(?:listen|hear)[^.\n]*(?:check|render|export)`,
		`\bplay(?:ed|back)?\b`, `\bhear(?:d|ing)?\b|\bheard\b`, `withdraw|retract`)
	if !slices.ContainsFunc(page.Operations, func(operation struct{ Name string }) bool { return operation.Name == "review.compare" }) {
		t.Error("the review workflow must preserve discovery of review namespace operations")
	}
	for _, verb := range []string{"check", "render", "export"} {
		requireProductionGuidance(t, page.guidance(), `\b`+verb+`\b`)
	}
	for _, example := range page.Examples {
		if len(example.Args) > 3 && slices.Equal(example.Args[:2], []string{"attest", "heard"}) && slices.Contains(example.Args, "--withdraw") {
			return
		}
	}
	t.Error("review help lacks a runnable heard-report withdrawal")
}

func Test_CUE_650_PolicySeparatesFourKindsOfAuthority(t *testing.T) {
	t.Chdir(t.TempDir())
	page := productionHelp(t, "policy")
	guide := page.guidance()
	requireProductionGuidance(t, guide,
		`(?:choos|select)[^.\n]*(?:remedy|repair)|(?:remedy|repair)[^.\n]*(?:choos|select)`,
		`(?:apply|commit)[^.\n]*(?:edit|change|policy)|(?:edit|change|policy)[^.\n]*(?:apply|commit)`,
		`(?:spend|purchase|paid)[^.\n]*(?:grant|budget)|(?:grant|budget)[^.\n]*(?:spend|purchase|paid)`,
		`(?:accept|approv)[^.\n]*(?:result|revision|actor|producer)|(?:result|revision|actor|producer)[^.\n]*(?:accept|approv)`,
		`script[^.\n]*(?:never|cannot|can.t|doesn.t|may not)`)
	for _, forbidden := range []string{`grant|authoriz`, `commit|apply`, `authenticat|impersonat`, `spend|purchas`} {
		requireProductionGuidance(t, guide, `script[^.\n]*(?:never|cannot|can.t|doesn.t|may not)[^.\n]*(?:`+forbidden+`)`)
	}
}

type productionExampleResult struct {
	args []string
	commandResult
}

type productionHelpWalk struct {
	root     string
	bindings map[string]string
}

func (walk productionHelpWalk) run(t *testing.T, page productionHelpPage) []productionExampleResult {
	t.Helper()
	if len(page.Examples) == 0 {
		t.Fatalf("%s has no examples to run", page.Topic)
	}
	var results []productionExampleResult
	for i, example := range page.Examples {
		if len(example.Args) == 0 {
			t.Fatalf("%s example %d supplies no command", page.Topic, i+1)
		}
		if len(example.Project) != 0 && example.Project != "main" && example.Project != "layered" {
			t.Fatalf("%s example %d names an unknown synthetic project %q", page.Topic, i+1, example.Project)
		}
		root := walk.root
		if example.Project == "layered" {
			root = filepath.Join(walk.root, "layered")
		}
		t.Chdir(root)
		args := slices.Clone(example.Args)
		for j, arg := range args {
			args[j] = workflowBinding.ReplaceAllStringFunc(arg, func(slot string) string {
				value, ok := walk.bindings[slot[2:len(slot)-1]]
				if !ok {
					t.Fatalf("%s example %d uses %s before a printed command supplies it", page.Topic, i+1, slot)
				}
				return value
			})
		}
		result := callScriptWithEnvironment(t, "", "", previewTime, productionHelpEnvironment, args...)
		if result.status != 0 {
			t.Fatalf("%s example %d (%s): cue %q failed: %s", page.Topic, i+1, example.Title, args, result.body)
		}
		for slot, path := range example.Bind {
			walk.bindings[slot] = workflowResultSlot(t, result, path)
		}
		results = append(results, productionExampleResult{args, result})
	}
	return results
}

var workflowBinding = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z_0-9]*\}`)

func workflowResultSlot(t *testing.T, result commandResult, path string) string {
	t.Helper()
	var value any = successJSON[map[string]any](t, result)
	for _, part := range strings.Split(path, ".") {
		switch current := value.(type) {
		case map[string]any:
			value = current[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(current) {
				t.Fatalf("printed binding %q does not select an output value: %s", path, result.body)
			}
			value = current[i]
		default:
			t.Fatalf("printed binding %q does not select an output value: %s", path, result.body)
		}
	}
	if output, ok := value.(string); ok && output != "" {
		return output
	}
	t.Fatalf("printed binding %q needs a nonempty string, got %v in %s", path, value, result.body)
	return ""
}

func newProductionHelpWalk(t *testing.T) productionHelpWalk {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := t.TempDir()
	for _, project := range []string{root, filepath.Join(root, "layered")} {
		initProject(t, project)
		for _, sample := range []struct {
			name      string
			ms, level int
		}{
			{"scene-01.wav", 400, 1800}, {"scene-02.wav", 400, 2300},
			{"bell.wav", 120, 1100}, {"closing.wav", 80, 1300}, {"voice.wav", 2100, 1600},
		} {
			recordingWAV(t, project, sample.name, 2, 48*sample.ms, sample.level)
		}
	}
	return productionHelpWalk{root: root, bindings: make(map[string]string)}
}

func Test_CUE_647_PrintedExamplesRunOfflineFromStoryToDelivery(t *testing.T) {
	t.Chdir(t.TempDir())
	pages := make(map[string]productionHelpPage, len(productionHelpTopics))
	for _, topic := range productionHelpTopics {
		pages[topic] = productionHelp(t, topic)
	}
	path := productionHelpPath(pages, "adapt", "deliver")
	if len(path) == 0 {
		t.Fatal("the examples must be linked from adaptation to delivery")
	}
	for _, topic := range productionHelpTopics {
		if !slices.Contains(path, topic) {
			path = append(path, topic)
		}
	}
	walk := newProductionHelpWalk(t)
	for _, topic := range path {
		t.Run(topic, func(t *testing.T) {
			checkWorkflowFiles(t, pages[topic], pages["adapt"].guidance())
			results := walk.run(t, pages[topic])
			switch topic {
			case "review":
				checkWorkflowReview(t, results)
			case "deliver":
				requireWorkflowDelivery(t, results)
			}
		})
	}
}

func checkWorkflowFiles(t *testing.T, page productionHelpPage, setup string) {
	t.Helper()
	for _, example := range page.Examples {
		for i, arg := range example.Args {
			if arg != "--file" || i+1 == len(example.Args) {
				continue
			}
			_, path, ok := strings.Cut(example.Args[i+1], "=")
			if !ok || !strings.Contains(setup+"\n"+page.guidance(), path) {
				t.Errorf("help should describe where the synthetic input %q comes from", example.Args[i+1])
			}
		}
	}
}

func checkWorkflowReview(t *testing.T, results []productionExampleResult) {
	t.Helper()
	var played, reported []string
	var withdrew bool
	for _, result := range results {
		if result.args[0] == "listen" {
			page := decodeListeningPage(t, result.commandResult)
			if len(playbackWAV(t, page.Audio).PCM) == 0 {
				t.Error("printed listening step did not return playable audio")
			}
			played = append(played, page.Audio.ID)
		}
		if len(result.args) < 4 || !slices.Equal(result.args[:2], []string{"attest", "heard"}) {
			continue
		}
		report := decodeHeardReport(t, result.commandResult)
		if slices.Contains(result.args, "--withdraw") {
			if !slices.Contains(reported, result.args[2]) || report.ID != result.args[2] || report.WithdrawnReason == "" && report.Reason == "" {
				t.Errorf("withdrawal should refer to the printed listening report, got %s", result.body)
			}
			withdrew = true
		} else {
			if !slices.Contains(played, result.args[2]) || report.ID == "" || report.AudioID != result.args[2] {
				t.Errorf("attestation should refer to the audio supplied by the printed listen step, got %s", result.body)
			}
			reported = append(reported, report.ID)
		}
	}
	if !withdrew {
		t.Error("the printed review steps did not withdraw a mistaken listening report")
	}
}

func requireWorkflowDelivery(t *testing.T, results []productionExampleResult) {
	t.Helper()
	for _, result := range results {
		if result.args[0] == "export" {
			requireWorkflowExport(t, result.commandResult)
			return
		}
	}
	t.Error("the printed workflow reached deliver without exporting audio")
}

func requireWorkflowExport(t *testing.T, result commandResult) {
	t.Helper()
	output := successJSON[struct{ Path, Digest string }](t, result)
	data, err := os.ReadFile(output.Path)
	requireOK(t, err)
	if len(data) <= 44 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" || output.Digest != bytesDigest(data) {
		t.Errorf("workflow export must produce an intact, nonempty WAV, got %s", result.body)
	}
}

func workflowCommand(t *testing.T, root, verb, target string) commandResult {
	t.Helper()
	return callScriptWithEnvironment(t, root, "", previewTime, productionHelpEnvironment, verb, target)
}

func prepareAssembleWalk(t *testing.T) productionHelpWalk {
	t.Helper()
	walk := newProductionHelpWalk(t)
	root := walk.root
	const prepare = `story = project.add_source("story", "The keeper hears a bell, then turns toward the light.")
voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
project.set_strategy("integrated-scene@2")
for id in ["01", "02"]:
    scene = project.add_scene(id, title="Chapter " + id, source=story)
    scene.set_beat("A keeper listens for the recurring signal.")
    scene.say(voice, "I heard it again.", id="line")
project.program.set_gap(before="02", ms=80)`
	commitIntake(t, root, prepare, "Prepare the two-scene synthetic program with a gap to repair")
	for _, id := range []string{"01", "02"} {
		commitRecording(t, root, id, "performance", "take-"+id, filepath.Join(root, "scene-"+id+".wav"))
	}
	for _, id := range []string{"bell", "closing"} {
		code := fmt.Sprintf(`project.add_sound(%q, files["clip"].audio)`, id)
		change := saveRecordingScript(t, root, "", code, "clip="+filepath.Join(root, id+".wav"))
		receiptOf(t, applyAt(t, root, previewTime, change.ID, "Keep the synthetic clip for assembling the program"))
	}
	return walk
}

func Test_CUE_648_AssembleExampleRepairsJoinAndExportsProgram(t *testing.T) {
	t.Chdir(t.TempDir())
	page := productionHelp(t, "assemble")
	walk := prepareAssembleWalk(t)
	root := walk.root
	before := readDeliverySummary(t, workflowCommand(t, root, "check", "program"))
	beforeSettings := evalAt[map[string]any](t, root, previewTime, "project.program.delivery")
	const firstMix = `project.scene("01").mix.render()`
	const secondMix = `project.scene("02").mix.render()`
	beforeFirst := scriptEditWAV(t, root, firstMix)
	beforeSecond := scriptEditWAV(t, root, secondMix)
	results := walk.run(t, page)
	wantVerbs := []string{"run", "apply", "check", "render", "export"}
	var verbs []string
	for _, result := range results {
		if slices.Contains(wantVerbs, result.args[0]) {
			verbs = append(verbs, result.args[0])
		}
	}
	if !slices.Equal(verbs, wantVerbs) {
		t.Fatalf("assemble must preview one script and then apply, check, render and export it, got %v", verbs)
	}
	var checked, rendered commandResult
	for _, result := range results {
		switch result.args[0] {
		case "check":
			checked = result.commandResult
		case "render":
			rendered = result.commandResult
		case "export":
			requireWorkflowExport(t, result.commandResult)
			if result.args[1] != programRenderRef(t, rendered) {
				t.Errorf("assemble exported %q instead of its just-rendered program", result.args[1])
			}
		}
	}
	after := readDeliverySummary(t, checked)
	if len(before.Scenes) != 2 || len(after.Scenes) != 2 {
		t.Fatalf("the assembly fixture and example must use two scenes, before %v and after %v", before.Scenes, after.Scenes)
	}
	join := func(scenes []deliverySceneSummary) int { return scenes[1].StartFrame - scenes[0].EndFrame }
	if join(after.Scenes) == join(before.Scenes) {
		t.Error("the printed assembly left the original scene join unchanged")
	}
	manifest := successJSON[struct {
		Program struct {
			Placements []struct {
				SoundID    string `json:"sound_id"`
				StartFrame int    `json:"start_frame"`
				EndFrame   int    `json:"end_frame"`
			}
		}
	}](t, checked)
	var bell, across, closing int
	boundary := after.Scenes[1].StartFrame
	for _, place := range manifest.Program.Placements {
		switch place.SoundID {
		case "bell", "sound:bell":
			bell++
			if place.StartFrame < boundary && place.EndFrame > boundary {
				across++
			}
		case "closing", "sound:closing":
			if place.StartFrame >= after.Scenes[1].StartFrame && place.EndFrame >= after.Scenes[1].EndFrame && place.EndFrame == after.Frames {
				closing++
			}
		}
	}
	if bell != 2 || across != 1 || closing != 1 {
		t.Errorf("want two bell occurrences, exactly one across the chapter change, and one closing sound, got %+v", manifest.Program.Placements)
	}
	if slices.Equal(beforeFirst.PCM, scriptEditWAV(t, root, firstMix).PCM) && slices.Equal(beforeSecond.PCM, scriptEditWAV(t, root, secondMix).PCM) {
		t.Error("the printed assembly left both scene mixes at their original levels")
	}
	settings := evalAt[map[string]any](t, root, previewTime, "project.program.delivery")
	if reflect.DeepEqual(settings, beforeSettings) || len(settings) == 0 {
		t.Errorf("the printed assembly did not change delivery settings: %v", settings)
	}
	if stored := readDeliverySummary(t, rendered); stored.Digest != after.Digest {
		t.Errorf("the checked program and the stored program differ: %s and %s", after.Digest, stored.Digest)
	}
}
