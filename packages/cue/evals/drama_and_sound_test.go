package evals_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	dramaTerm         = "glass harbor"
	dramaReading      = "glahs har-ber"
	dramaOpening      = "At the glass harbor, wait—don’t move."
	dramaDirected     = "At the [whisper] glass harbor[softly], wait—don’t move."
	dramaReply        = "Can you see me?"
	dramaReplyActing  = "Ask quietly."
	dramaClosing      = "Yes, I can."
	dramaPilotID      = "synthetic-fish-pilot"
	dramaDispatcherID = "synthetic-fish-dispatcher"
)

func Test_CUE_167_DramaCompilesOrderedDirectedSpeech(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	// The turn index and cast registration disagree with playback order.
	slices.Reverse(f.doc.Turns)
	f.writeScene(t)
	f.applyReading(t)
	before := snapshotTree(t, f.root)

	plan := f.plan(t)
	prompts := readLayeredJobs(t, runStrategyCommand(t, "", "prompts", "scene:01"), f.current)
	export := f.export(t)
	if plan["performance"] == "" || export["performance"].RequestDigest != plan["performance"] {
		t.Fatalf("export performance fingerprint = %q, plan = %q", export["performance"].RequestDigest, plan["performance"])
	}
	performance := export["performance"]
	if performance.Model != strategyDramaModel || performance.Via != "openrouter" || len(performance.References) != 0 {
		t.Errorf("expected a Fish Drama performance using voice IDs, got %+v", performance)
	}
	if !slices.Equal(prompts["performance"].Turns, performance.Turns) {
		t.Errorf("inspected turns %+v differ from exported turns %+v", prompts["performance"].Turns, performance.Turns)
	}
	want := []dramaTurn{
		{dramaPilotID, strings.ReplaceAll(dramaOpening, dramaTerm, dramaReading)},
		{dramaDispatcherID, dramaReply},
		{dramaPilotID, dramaClosing},
	}
	var spoken []dramaTurn
	for _, turn := range performance.Turns {
		spoken = append(spoken, dramaTurn{turn.Voice, dramaSpokenText(turn.Text)})
	}
	if !slices.Equal(spoken, want) {
		t.Fatalf("spoken voice/text pairs = %+v, want %+v", spoken, want)
	}
	adjacent := regexp.MustCompile(`\[whisper\]\s*` + regexp.QuoteMeta(dramaReading) + `\s*\[softly\]`)
	if !adjacent.MatchString(performance.Turns[0].Text) {
		t.Errorf("expected acting tags adjacent to the substituted phrase, got %q", performance.Turns[0].Text)
	}
	if !strings.Contains(performance.Turns[1].Text, "["+dramaReplyActing+"]") {
		t.Errorf("plain delivery should become bracketed direction, got %q", performance.Turns[1].Text)
	}
	assertBookDocument(t, f.current, "scene:01", f.doc)
	assertTree(t, f.root, before)
}

func Test_CUE_167_DramaRejectsInvalidTurnsAndMissingVoice(t *testing.T) {
	for _, tc := range []struct {
		name, code, subject string
		edit                func(*sceneDocument)
	}{
		{"changed word", "INVALID_DRAMA_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Turns[0].Delivery = strings.Replace(dramaDirected, "wait", "run", 1)
		}},
		{"changed punctuation", "INVALID_DRAMA_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Turns[0].Delivery = strings.Replace(dramaDirected, "wait—", "wait, ", 1)
		}},
		{"nested acting tags", "INVALID_DRAMA_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Turns[0].Delivery = strings.Replace(dramaDirected, "[whisper]", "[speak [low]]", 1)
		}},
		{"ambiguous foreground beats", "INVALID_DRAMA_DIRECTION", "hold", func(doc *sceneDocument) {
			early := 1500
			doc.Cues[3].StartMS = &early
		}},
		{"tag inside a reading", "INVALID_DRAMA_DIRECTION", "open", func(doc *sceneDocument) {
			doc.Turns[0].Delivery = "At the glass [whisper] harbor, wait—don’t move."
		}},
		{"missing Fish binding", "FISH_ID_REQUIRED", "dispatcher", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fishID := dramaDispatcherID
			if tc.edit == nil {
				fishID = ""
			}
			f := newDramaScene(t, fishID)
			f.writeScene(t)
			f.applyReading(t)
			if tc.edit != nil {
				tc.edit(&f.doc)
				f.writeScene(t)
			}
			before := snapshotTree(t, f.root)
			destination := filepath.Join(t.TempDir(), "rejected.json")
			result := runStrategyCommand(t, "", "compile", "01", "--out", destination)
			assertPlaybackFailure(t, result, tc.code)
			assertSceneErrorSubject(t, result, tc.subject)
			assertPlaybackFileAbsent(t, destination)
			assertTree(t, f.root, before)
		})
	}
}

func Test_CUE_167_GlossaryPreviewsDirectedTurnsAndBlocksSplitPhrases(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.doc.Cues[4].Text = "From the glass harbor?"
	f.doc.Turns[1].Delivery = "From the glass [tentatively] harbor?"
	f.writeScene(t)
	before := snapshotTree(t, f.root)

	result := runStrategyCommand(t, "", "terms", "--set", dramaTerm, dramaReading)
	assertProjectResult(t, result, f.current)
	preview := readGlossaryPreview(t, result)
	wantChange := glossaryLine{"scene:01", "open", "pilot"}
	if len(preview.Changes) != 1 || preview.Changes[0].glossaryLine != wantChange ||
		dramaSpokenText(preview.Changes[0].Before) != dramaOpening ||
		dramaSpokenText(preview.Changes[0].After) != strings.ReplaceAll(dramaOpening, dramaTerm, dramaReading) {
		t.Errorf("expected a preview of the eligible opening turn, got %+v", preview.Changes)
	}
	wantBlocked := glossaryLine{"scene:01", "reply", "dispatcher"}
	if len(preview.Blocked) != 1 || preview.Blocked[0].glossaryLine != wantBlocked || strings.TrimSpace(preview.Blocked[0].Reason) == "" {
		t.Errorf("expected a blocked reading on the reply turn, got %+v", preview.Blocked)
	}
	result = runStrategyCommand(t, "", "terms", "--set", dramaTerm, dramaReading, "--apply", "--base", f.current.Revision)
	assertPlaybackFailure(t, result, "READING_BLOCKED")
	assertTree(t, f.root, before)
}

func Test_CUE_168_SeedJobsUseEachCueDurationAndRoute(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	f.useStrategy(t, "mixed-layers@1", mixedLayerRoutes())
	f.applyReading(t)

	prompts := readLayeredJobs(t, runStrategyCommand(t, "", "prompts", "01"), f.current)
	export := f.export(t)
	plan := f.plan(t)
	assertLayeredSoundJobs(t, prompts)
	assertLayeredSoundJobs(t, export)
	assertLayeredSoundJobs(t, plan)
	for _, want := range []struct{ job, prompt, via, model string }{
		{"ring", "Make Strike the glass harbor bell last 0.375 seconds.", "openrouter", strategySeedModel},
		{"door", "Make A wooden hatch rattles last 1.001 seconds.", "openrouter", strategySeedModel},
		{"tide", "For 6.25 seconds, sustain Tide against the pilings.", "fal", strategyFalModel},
	} {
		if got := prompts[want.job]; got.Prompt != want.prompt {
			t.Errorf("prompt for %q = %q, want %q", want.job, got.Prompt, want.prompt)
		}
		job := export[want.job]
		if job.Via != want.via || job.Model != want.model || job.Prompt != want.prompt ||
			job.RequestDigest != plan[want.job] || len(job.References) != 0 || len(job.Turns) != 0 {
			t.Errorf("exported Seed job %q has incorrect model inputs or request identity: %+v", want.job, job)
		}
	}
}

func Test_CUE_168_SeedRequestDigestsChangeOnlyWithTheirInputs(t *testing.T) {
	f := newDramaScene(t, dramaDispatcherID)
	f.writeScene(t)
	routes := mixedLayerRoutes()
	f.useStrategy(t, "mixed-layers@1", routes)
	baseline := f.plan(t)
	assertLayeredSoundJobs(t, baseline)
	assertLayeredDigestChanges(t, baseline, f.plan(t))

	t.Run("effect template changes only the effect jobs", func(t *testing.T) {
		revised := routes
		effects := *routes.SFX
		effects.Template = "Dry recording of {{description}} for {{seconds}} seconds."
		revised.SFX = &effects
		f.useStrategy(t, "mixed-layers@2", revised)
		assertLayeredDigestChanges(t, baseline, f.plan(t), "ring", "door")
	})
	t.Run("ambience route changes only the bed with identical prompt text", func(t *testing.T) {
		f.current = applyStrategy(t, f.current, "mixed-layers@1")
		before := readLayeredJobs(t, runStrategyCommand(t, "", "prompts", "01"), f.current)
		revised := routes
		ambience := *routes.Ambience
		ambience.Via, ambience.Model = "openrouter", strategySeedModel
		revised.Ambience = &ambience
		f.useStrategy(t, "mixed-layers@3", revised)
		assertLayeredDigestChanges(t, baseline, f.plan(t), "tide")
		after := readLayeredJobs(t, runStrategyCommand(t, "", "prompts", "01"), f.current)
		if before["tide"].Prompt == "" || before["tide"].Prompt != after["tide"].Prompt {
			t.Errorf("ambience routing changed the prompt from %q to %q", before["tide"].Prompt, after["tide"].Prompt)
		}
	})
	f.current = applyStrategy(t, f.current, "mixed-layers@1")
	assertLayeredDigestChanges(t, baseline, f.plan(t))

	t.Run("duration changes only the edited effect", func(t *testing.T) {
		f.doc.Cues[2].DurationMS = 567
		f.writeScene(t)
		assertLayeredDigestChanges(t, baseline, f.plan(t), "ring")
		prompts := readLayeredJobs(t, runStrategyCommand(t, "", "prompts", "01"), f.current)
		if got := prompts["ring"].Prompt; got != "Make Strike the glass harbor bell last 0.567 seconds." {
			t.Errorf("edited effect prompt = %q", got)
		}
	})
	t.Run("speech leaves all sound request identities reusable", func(t *testing.T) {
		before := f.plan(t)
		f.doc.Cues[4].Text = "Can you see the lantern?"
		f.writeScene(t)
		assertLayeredDigestChanges(t, before, f.plan(t), "performance")
	})
}

type dramaTurn struct {
	Voice string `json:"voice"`
	Text  string `json:"text"`
}

type layeredJob struct {
	seedJob
	Turns []dramaTurn `json:"turns"`
}

type dramaSceneFixture struct {
	root    string
	current projectIdentity
	doc     sceneDocument
}

func newDramaScene(t *testing.T, dispatcherID string) *dramaSceneFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "layered-scene@1")
	if dispatcherID != "" {
		card := dispatcherCard
		card.FishID = dispatcherID
		path := filepath.Join(t.TempDir(), "dispatcher.json")
		writeVoiceCard(t, path, card)
		current = assertSceneWrite(t, current, runStrategyCommand(t, "", "import", "voice", path,
			"--id", "dispatcher", "--base", current.Revision))
	}
	pilot := voiceCard{Name: "Harbor Pilot", Direction: "Speak with a dry alto.", FishID: dramaPilotID}
	path := filepath.Join(t.TempDir(), "pilot.json")
	writeVoiceCard(t, path, pilot)
	current, _ = importVoice(t, current, path, "pilot", pilot)

	tide, ring, hold := 125, 2250, 3125
	doc := sceneDocument{
		Title: "The Tide Gate", Source: source, Beat: "The harbor crew waits for the signal",
		Cues: []sceneCue{
			{ID: "tide", Kind: "ambience", Description: "Tide against the pilings", DurationMS: 6250, StartMS: &tide},
			spokenCue("open", "pilot", dramaOpening),
			{ID: "ring", Kind: "sfx", Description: "Strike the glass harbor bell", DurationMS: 375, StartMS: &ring},
			{ID: "hold", Kind: "pause", Description: "Wait in silence", DurationMS: 625, StartMS: &hold},
			spokenCue("reply", "dispatcher", dramaReply),
			{ID: "door", Kind: "sfx", Description: "A wooden hatch rattles", DurationMS: 1001},
			{ID: "score", Kind: "music", Description: "A cello theme", DurationMS: 2000},
			spokenCue("close", "pilot", dramaClosing),
		},
		Turns: []sceneTurn{
			{Cue: "open", Delivery: dramaDirected},
			{Cue: "reply", Delivery: dramaReplyActing},
			{Cue: "close", Delivery: "Let the last word settle."},
		},
	}
	return &dramaSceneFixture{root, current, doc}
}

func (f *dramaSceneFixture) writeScene(t *testing.T) {
	t.Helper()
	f.current = writeBookScene(t, f.current, "01", f.doc, "--base", f.current.Revision)
}

func (f *dramaSceneFixture) applyReading(t *testing.T) {
	t.Helper()
	result := runStrategyCommand(t, "", "terms", "--set", dramaTerm, dramaReading, "--apply", "--base", f.current.Revision)
	f.current = assertSceneWrite(t, f.current, result)
}

func (f *dramaSceneFixture) useStrategy(t *testing.T, id string, def strategyDefinition) {
	t.Helper()
	f.current = importStrategy(t, f.current, id, def)
	f.current = applyStrategy(t, f.current, id)
}

func (f *dramaSceneFixture) plan(t *testing.T) map[string]string {
	t.Helper()
	result := runStrategyCommand(t, "", "plan", "01")
	assertProjectResult(t, result, f.current)
	var plan struct{ Jobs []layeredJob }
	requireOK(t, json.Unmarshal(result.body, &plan))
	digests := make(map[string]string, len(plan.Jobs))
	for id, job := range indexLayeredJobs(t, plan.Jobs) {
		if strings.TrimSpace(job.RequestDigest) == "" || job.Prompt != "" || len(job.Turns) != 0 {
			t.Errorf("plan should expose only summary inputs for %q, got %+v", id, job)
		}
		digests[id] = job.RequestDigest
	}
	const script = `report([request.summary() for request in production.compile(project.scene("01"))])`
	hosted := runStrategyCommand(t, script, "run", "-")
	assertInterviewSuccess(t, hosted, f.current.Project)
	assertProjectResult(t, hosted, f.current)
	var summaries []layeredJob
	requireOK(t, json.Unmarshal(authoringReports(t, hosted, 1)[0], &summaries))
	if len(summaries) != len(plan.Jobs) {
		t.Fatalf("hosted returned %d jobs, plan returned %d", len(summaries), len(plan.Jobs))
	}
	for i, job := range summaries {
		want := plan.Jobs[i]
		if job.Job != want.Job || job.RequestDigest != want.RequestDigest || job.Prompt != "" || len(job.Turns) != 0 {
			t.Errorf("hosted summary at %d = %+v, CLI summary = %+v", i, job, want)
		}
	}
	return digests
}

func (f *dramaSceneFixture) export(t *testing.T) map[string]layeredJob {
	t.Helper()
	path := filepath.Join(t.TempDir(), "layered.json")
	result := runStrategyCommand(t, "", "compile", "01", "--out", path)
	assertInterviewSuccess(t, result, f.current.Project)
	assertProjectResult(t, result, f.current)
	body, err := os.ReadFile(path)
	requireOK(t, err)
	var full struct{ Jobs []layeredJob }
	requireOK(t, json.Unmarshal(body, &full))
	return indexLayeredJobs(t, full.Jobs)
}

func readLayeredJobs(t *testing.T, result commandResult, current projectIdentity) map[string]layeredJob {
	t.Helper()
	assertProjectResult(t, result, current)
	var receipt struct{ Jobs []layeredJob }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	return indexLayeredJobs(t, receipt.Jobs)
}

func indexLayeredJobs(t *testing.T, jobs []layeredJob) map[string]layeredJob {
	t.Helper()
	indexed := make(map[string]layeredJob, len(jobs))
	for _, job := range jobs {
		if _, exists := indexed[job.Job]; exists {
			t.Fatalf("duplicate compiled job %q in %+v", job.Job, jobs)
		}
		indexed[job.Job] = job
	}
	return indexed
}

func assertLayeredSoundJobs[V any](t *testing.T, jobs map[string]V) {
	t.Helper()
	want := []string{"door", "performance", "ring", "tide"}
	if got := slices.Sorted(maps.Keys(jobs)); !slices.Equal(got, want) {
		t.Fatalf("compiled jobs = %v, want %v", got, want)
	}
}

func assertLayeredDigestChanges(t *testing.T, before, after map[string]string, want ...string) {
	t.Helper()
	assertLayeredSoundJobs(t, after)
	var changed []string
	for _, id := range slices.Sorted(maps.Keys(before)) {
		if before[id] != after[id] {
			changed = append(changed, id)
		}
	}
	if !slices.Equal(changed, slices.Sorted(slices.Values(want))) {
		t.Errorf("changed request digests = %v, want %v", changed, want)
	}
}

func mixedLayerRoutes() strategyDefinition {
	def := layeredStrategyFixture()
	def.Ambience.Via, def.Ambience.Model = "fal", strategyFalModel
	return def
}

var dramaActingTag = regexp.MustCompile(`\[[^\[\]\r\n]+\]`)

func dramaSpokenText(directed string) string {
	return strings.Join(strings.Fields(dramaActingTag.ReplaceAllString(directed, "")), " ")
}
