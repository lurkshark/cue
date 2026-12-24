package evals_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	forecastIntegrated = "integrated-scene@1"
	forecastLayered    = "layered-scene@1"
	forecastSecond     = "00" // This scene plays after 01 despite sorting before it.
)

func Test_CUE_174_SeedForecastUsesSpokenDurationAndTimedEnds(t *testing.T) {
	f := newScriptForecast(t, forecastIntegrated)
	tests := []struct {
		name                        string
		effectStart, ambienceStart  int
		duration, estimate, reserve int64
	}{
		// Five spoken words after pronunciation, two lines, 202 ms of pause,
		// and a 101 ms effect. The overlapping room bed adds no serial time.
		{"script duration", 451, 0, 4803, 12008, 18012},
		{"effect end", 6002, 0, 6103, 15258, 22887},
		{"ambience end", 6002, 7000, 7203, 18008, 27012},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if i > 0 {
				f.directed.Cues[0].StartMS = &tc.ambienceStart
				f.directed.Cues[2].StartMS = &tc.effectStart
				f.current = writeBookScene(t, f.current, "01", f.directed, "--base", f.current.Revision)
			}
			scene := f.estimate(t).scene(t, "scene:01")
			assertForecastJobs(t, scene, tc.estimate, durationForecastJob("performance", tc.duration, tc.estimate, tc.reserve))
		})
	}
}

func Test_CUE_174_IsolatedSeedForecastUsesOnlyRequestedDuration(t *testing.T) {
	f := newScriptForecast(t, forecastLayered)
	lateEffect, lateBed := 22001, 70001
	f.directed.Cues[0].StartMS = &lateBed
	f.directed.Cues[2].StartMS = &lateEffect
	f.current = writeBookScene(t, f.current, "01", f.directed, "--base", f.current.Revision)
	scene := f.estimate(t).scene(t, "scene:01")
	assertForecastJobs(t, scene, dramaForecastMicros()+761, dramaForecastJob(), roomForecastJob, bellForecastJob)
}

func Test_CUE_175_ForecastPricesDirectedDraftsWithoutCastBindings(t *testing.T) {
	for _, strategy := range []string{forecastIntegrated, forecastLayered} {
		t.Run(strategy, func(t *testing.T) {
			f := newScriptForecast(t, strategy)
			view := f.estimate(t)
			assertForecastSceneOrder(t, view)
			first := view.scene(t, "scene:01")
			if !first.Draft || !view.scene(t, "scene:"+forecastSecond).Draft {
				t.Fatalf("the estimate must flag both active drafts, got %+v", view.Scenes)
			}
			field := "generation_reference"
			if strategy == forecastLayered {
				field = "fish_id"
				assertForecastJobs(t, first, dramaForecastMicros()+761, dramaForecastJob(), roomForecastJob, bellForecastJob)
			} else {
				assertForecastJobs(t, first, 12008, durationForecastJob("performance", 4803, 12008, 18012))
			}
			want := strategyBinding{Scene: "scene:01", Job: "performance", Voice: "voice:dispatcher", Field: field}
			if !slices.Contains(view.MissingBindings, want) {
				t.Errorf("missing bindings = %+v, want an entry for %+v", view.MissingBindings, want)
			}
			for _, exclusion := range []string{"cast", "tests", "retakes"} {
				if !slices.Contains(view.Exclusions, exclusion) {
					t.Errorf("exclusions = %v, want %q", view.Exclusions, exclusion)
				}
			}
		})
	}
}

func Test_CUE_175_ForecastIncludesJobsWithVerifiedReusableAudio(t *testing.T) {
	f := newScriptForecast(t, forecastLayered)
	voice := dispatcherCard
	voice.FishID = "offline-forecast-voice"
	path := filepath.Join(t.TempDir(), "voice.json")
	writeVoiceCard(t, path, voice)
	f.current = assertSceneWrite(t, f.current, runCommand(t, "import", "voice", path,
		"--id", "dispatcher", "--base", f.current.Revision))
	f.directed.Draft = false
	for _, id := range []string{"01", forecastSecond} {
		f.current = writeBookScene(t, f.current, id, f.directed, "--base", f.current.Revision)
	}
	request := exportReuseRequests(t, f.current, "01")["bell"]
	take, _ := importReuseTake(t, &f.current, "01", "bell", "forecast-bell", 7300)
	f.current = requireReuseReceipt(t, f.current, take, receiptForRequest(t, request, take))
	plan := readReuseJobs(t, f.current, runRecordingCommand(t, "plan", forecastSecond))
	assertReuseJob(t, plan["bell"], "matched", take.Ref)

	view := f.estimate(t)
	assertForecastSceneOrder(t, view)
	wantTotal := 2 * (dramaForecastMicros() + 761)
	if view.TotalMicros == nil || *view.TotalMicros != wantTotal {
		t.Errorf("forecast with reusable audio = %+v, want %d micros for a full pass", view, wantTotal)
	}
	for _, scene := range view.Scenes {
		assertForecastJobs(t, scene, dramaForecastMicros()+761, dramaForecastJob(), roomForecastJob, bellForecastJob)
	}
}

func Test_CUE_176_ForecastCompletesOnlyAfterAllJobsCanBePriced(t *testing.T) {
	for _, strategy := range []string{forecastIntegrated, forecastLayered} {
		t.Run(strategy, func(t *testing.T) {
			f := newScriptForecast(t, strategy)
			complete := int64(12008)
			completeJobs := []scriptForecastJob{durationForecastJob("performance", 4803, 12008, 18012)}
			var incomplete int64
			var incompleteJobs []scriptForecastJob
			if strategy == forecastLayered {
				incomplete = 761
				incompleteJobs = []scriptForecastJob{roomForecastJob, bellForecastJob}
				complete = dramaForecastMicros() + incomplete
				completeJobs = append([]scriptForecastJob{dramaForecastJob()}, incompleteJobs...)
			}

			partial := f.estimate(t)
			assertForecastSceneOrder(t, partial)
			assertForecastJobs(t, partial.Scenes[0], complete, completeJobs...)
			assertForecastJobs(t, partial.Scenes[1], incomplete, incompleteJobs...)
			if partial.KnownMicros != complete+incomplete || partial.TotalMicros != nil || partial.UnknownJobs == nil || *partial.UnknownJobs != 1 {
				t.Errorf("partial forecast = %+v, want %d known micros, one unknown job, and no complete total", partial, complete+incomplete)
			}
			blocked := partial.BlockedScenes
			if len(blocked) != 1 || blocked[0].Scene != "scene:"+forecastSecond || blocked[0].Job != "performance" ||
				blocked[0].Subject != "reply" || strings.TrimSpace(blocked[0].Reason) == "" {
				t.Errorf("blocked scenes = %+v, want a direction blocker for the reply in scene:%s", blocked, forecastSecond)
			}

			f.current = writeBookScene(t, f.current, forecastSecond, f.directed, "--base", f.current.Revision)
			updated := f.estimate(t)
			assertForecastSceneOrder(t, updated)
			for _, scene := range updated.Scenes {
				assertForecastJobs(t, scene, complete, completeJobs...)
			}
			want := 2 * complete
			if updated.KnownMicros != want || updated.TotalMicros == nil || *updated.TotalMicros != want ||
				updated.UnknownJobs == nil || *updated.UnknownJobs != 0 || len(updated.BlockedScenes) != 0 {
				t.Errorf("completed forecast = %+v, want %d known and total micros with no blockers or unknown jobs", updated, want)
			}
		})
	}
}

type scriptForecast struct {
	KnownMicros     int64                 `json:"known_micros"`
	TotalMicros     *int64                `json:"total_micros"`
	UnknownJobs     *int                  `json:"unknown_jobs"`
	RatePreset      string                `json:"rate_preset"`
	Exclusions      []string              `json:"exclusions"`
	Scenes          []scriptForecastScene `json:"scenes"`
	MissingBindings []strategyBinding     `json:"missing_bindings"`
	BlockedScenes   []struct {
		Scene   string `json:"scene"`
		Job     string `json:"job"`
		Subject string `json:"subject"`
		Reason  string `json:"reason"`
	} `json:"blocked_scenes"`
}

type scriptForecastScene struct {
	Scene       string              `json:"scene"`
	Draft       bool                `json:"draft"`
	KnownMicros int64               `json:"known_micros"`
	Jobs        []scriptForecastJob `json:"jobs"`
}

type scriptForecastJob struct {
	Job            string `json:"job"`
	Basis          string `json:"basis"`
	DurationMS     int64  `json:"duration_ms"`
	UTF8Bytes      int64  `json:"utf8_bytes"`
	EstimateMicros int64  `json:"estimate_micros"`
	ReserveMicros  int64  `json:"reserve_micros"`
	Quote          string `json:"quote"`
}

type scriptForecastFixture struct {
	root     string
	current  projectIdentity
	directed sceneDocument
}

func newScriptForecast(t *testing.T, strategy string) *scriptForecastFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, strategy)
	roomStart, bellStart, scoreStart := 0, 451, 14000
	directed := sceneDocument{
		Title: "An early crossing", Source: source, Beat: "The ferry answers a call", Draft: true,
		Cues: []sceneCue{
			{ID: "room", Kind: "ambience", Description: "Quiet room tone", DurationMS: 203, StartMS: &roomStart},
			spokenCue("call", "dispatcher", "QF is here."),
			{ID: "bell", Kind: "sfx", Description: "Strike a small bell", DurationMS: 101, StartMS: &bellStart},
			{ID: "wait", Kind: "pause", Description: "A pause", DurationMS: 202},
			spokenCue("reply", "dispatcher", "Sí."),
			{ID: "theme", Kind: "music", Description: "A long closing theme", DurationMS: 15000, StartMS: &scoreStart},
		},
		Turns: []sceneTurn{{Cue: "call", Delivery: "[hushed] QF is here."}, {Cue: "reply", Delivery: "On the radio"}},
	}
	current = writeBookScene(t, current, "01", directed)
	retired := directed
	retired.Title = "A canceled crossing"
	current = writeBookScene(t, current, "middle", retired)
	incomplete := directed
	incomplete.Title = "Another crossing"
	incomplete.Turns = directed.Turns[:1]
	current = writeBookScene(t, current, forecastSecond, incomplete)
	current = assertSceneWrite(t, current, runCommand(t, "retire", "scene:middle", "--base", current.Revision, "--reason", "Remove this crossing from the program"))
	current = assertSceneWrite(t, current, runCommand(t, "terms", "--set", "QF", "quiet ferry", "--apply", "--base", current.Revision))
	return &scriptForecastFixture{root: root, current: current, directed: directed}
}

func (f *scriptForecastFixture) estimate(t *testing.T) scriptForecast {
	t.Helper()
	before := snapshotTree(t, f.root)
	result := runRecordingCommand(t, "--project", f.root, "estimate", "--script")
	assertTree(t, f.root, before)
	assertInterviewSuccess(t, result, f.current.Project)
	assertProjectResult(t, result, f.current)
	var view scriptForecast
	requireOK(t, json.Unmarshal(result.body, &view))
	label := strings.ToLower(view.RatePreset)
	if !strings.Contains(label, "historical") || !strings.Contains(label, "offline") {
		t.Errorf("rate preset must identify the offline historical rates, got %q", view.RatePreset)
	}
	return view
}

func (v scriptForecast) scene(t *testing.T, ref string) scriptForecastScene {
	t.Helper()
	for _, scene := range v.Scenes {
		if scene.Scene == ref {
			return scene
		}
	}
	t.Fatalf("forecast omitted %s from %+v", ref, v.Scenes)
	return scriptForecastScene{}
}

func assertForecastSceneOrder(t *testing.T, view scriptForecast) {
	t.Helper()
	var order []string
	for _, scene := range view.Scenes {
		order = append(order, scene.Scene)
	}
	want := []string{"scene:01", "scene:" + forecastSecond}
	if !slices.Equal(order, want) {
		t.Fatalf("forecast scene order = %v, want %v", order, want)
	}
}

func assertForecastJobs(t *testing.T, scene scriptForecastScene, known int64, jobs ...scriptForecastJob) {
	t.Helper()
	if scene.KnownMicros != known || !slices.Equal(scene.Jobs, jobs) {
		t.Errorf("%s forecast = %d known micros and %+v, want %d known micros and %+v", scene.Scene, scene.KnownMicros, scene.Jobs, known, jobs)
	}
}

func durationForecastJob(id string, duration, estimate, reserve int64) scriptForecastJob {
	return scriptForecastJob{Job: id, Basis: "duration", DurationMS: duration, EstimateMicros: estimate, ReserveMicros: reserve}
}

var (
	roomForecastJob = durationForecastJob("room", 203, 508, 762)
	bellForecastJob = durationForecastJob("bell", 101, 253, 380)
)

func dramaForecastJob() scriptForecastJob {
	// Count the actual template expansion, including the empty whole-turn
	// delivery field on the inline turn and the two-byte í on the second.
	const direction = "[Speak softly until the signal changes.]"
	const call = direction + "\n\n[hushed] quiet ferry is here."
	const reply = direction + "\n[On the radio]\nSí."
	const size = int64(len(call) + len(reply))
	return scriptForecastJob{Job: "performance", Basis: "utf8_bytes", UTF8Bytes: size, EstimateMicros: size * 10, ReserveMicros: size * 10}
}

func dramaForecastMicros() int64 { return dramaForecastJob().EstimateMicros }
