package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests"
)

func Test_REQ_006_IntegratedCastTimelineAndDirection(t *testing.T) {
	scene := requests.Scene{
		ID: "gate", Beat: "The gates open", Location: "Service tunnel", Notes: "Keep the perspective close.",
		Cues: []requests.Cue{
			{ID: "draft", Kind: requests.Ambience, StartMS: millis(0), DurationMS: 6100, Description: "Tunnel draft under the gate"},
			{ID: "count", Kind: requests.Dialogue, Voice: "mara", Text: "Count to three.", Delivery: "[whispers] Count to three."},
			{ID: "latch", Kind: requests.Effect, StartMS: millis(875), DurationMS: 125, Description: "One metal latch clicks"},
			{ID: "wait", Kind: requests.Pause, StartMS: millis(1500), DurationMS: 335, Description: "Wait for the light"},
			{ID: "hold", Kind: requests.Dialogue, Voice: "noah", Text: "Hold the gate still.", Delivery: "as if steadying a ladder"},
			{ID: "score", Kind: requests.Music, StartMS: millis(10), DurationMS: 21000, Description: "An imported trumpet solo"},
			{ID: "return", Kind: requests.Dialogue, Voice: "mara", Text: "Élan is back.", Delivery: "with dry relief"},
		},
	}
	readings := requests.CompileReadings([]requests.Reading{{Term: "Élan", Reading: "Ay lahn"}})
	jobs := compile(t, scene, cast("noah", "mara", "unused"), readings, integratedStrategy("openrouter"))
	wantJobs(t, jobs, requests.PerformanceJob)
	job := jobs[0]
	requireReady(t, job)
	if job.Provider != "openrouter" || job.Model != providers.OpenRouterSeedModel || job.Supplier != "seed" {
		t.Errorf("provider/model/supplier = %s/%s/%s", job.Provider, job.Model, job.Supplier)
	}
	if len(job.Turns) != 0 {
		t.Errorf("integrated request has %d separate turns", len(job.Turns))
	}
	inOrder(t, job.Prompt,
		"@Audio1", "Mara", "Steady Mara",
		"@Audio2", "Noah", "Steady Noah",
		"Tunnel draft under the gate", "Count to three.", "One metal latch clicks",
		"Wait for the light", "Hold the gate still.", "Ay lahn is back.",
	)
	for _, line := range []struct {
		text      string
		fragments []string
	}{
		{"Tunnel draft under the gate", []string{"0 s", "6.1 s"}},
		{"Count to three.", []string{"@Audio1", "[whispers]"}},
		{"One metal latch clicks", []string{"0.875 s", "0.125 s"}},
		{"Wait for the light", []string{"1.5 s", "0.335 s"}},
		{"Hold the gate still.", []string{"@Audio2", "as if steadying a ladder"}},
		{"Ay lahn is back.", []string{"@Audio1", "with dry relief"}},
	} {
		got := promptLine(t, job.Prompt, line.text)
		for _, fragment := range line.fragments {
			if !strings.Contains(got, fragment) {
				t.Errorf("timeline entry %q lacks %q", got, fragment)
			}
		}
	}
	for _, text := range []string{"Count to three.", "Hold the gate still.", "Ay lahn is back."} {
		if strings.Count(job.Prompt, text) != 1 || strings.Contains(promptLine(t, job.Prompt, text), "at ") {
			t.Errorf("untimed line %q was repeated or assigned a start in %q", text, job.Prompt)
		}
	}
	for _, mustAppear := range []string{scene.Beat, scene.Location, scene.Notes} {
		if !strings.Contains(job.Prompt, mustAppear) {
			t.Errorf("prompt lacks scene direction %q", mustAppear)
		}
	}
	for _, excluded := range []string{"An imported trumpet solo", "Élan is back.", "Steady Unused"} {
		if strings.Contains(job.Prompt, excluded) {
			t.Errorf("prompt includes excluded text %q", excluded)
		}
	}
}

func Test_REQ_007_LayeredTurnsAndIsolatedSounds(t *testing.T) {
	scene := layeredScene()
	strategy := layeredStrategy()
	cast := cast("noah", "mara")
	readings := requests.CompileReadings([]requests.Reading{{Term: "Élan", Reading: "Ay lahn"}})
	jobs := compile(t, scene, cast, readings, strategy)
	wantJobs(t, jobs, requests.PerformanceJob, "rain", "bell", "chain")
	performance := jobs[0]
	if performance.Provider != "openrouter" || performance.Model != providers.OpenRouterDramaModel || performance.Supplier != "fish-audio" {
		t.Errorf("Drama route = %s/%s/%s", performance.Provider, performance.Model, performance.Supplier)
	}
	if performance.Prompt != "" || len(performance.Turns) != 3 {
		t.Fatalf("dialogue prompt = %q, turns = %+v", performance.Prompt, performance.Turns)
	}
	wantTurns := []providers.Turn{
		{Voice: "fish-mara", Text: "[Steady Mara]\n[without hurrying]\nAy lahn goes first."},
		{Voice: "fish-noah", Text: "[Steady Noah]\n\nI [quietly] will wait."},
		{Voice: "fish-mara", Text: "[Steady Mara]\n\nAll clear."},
	}
	if !slices.Equal(performance.Turns, wantTurns) {
		t.Errorf("turns = %+v, want %+v", performance.Turns, wantTurns)
	}
	for _, job := range jobs {
		requireReady(t, job)
		if len(job.References) != 0 {
			t.Errorf("%s unexpectedly has %d references", job.Job, len(job.References))
		}
	}
	for _, want := range []struct {
		index           int
		provider, model string
		supplier, text  string
	}{
		{1, "fal", providers.FalSeedModel, "bytedance", "Bed (4.625 s): Rain on the skylight"},
		{2, "openrouter", providers.OpenRouterSeedModel, "seed", "Effect (0.275 s): Bell through a wall"},
		{3, "openrouter", providers.OpenRouterSeedModel, "seed", "Effect (1 s): Chain hits a post"},
	} {
		job := jobs[want.index]
		if job.Provider != want.provider || job.Model != want.model || job.Supplier != want.supplier ||
			job.Prompt != want.text || len(job.Turns) != 0 {
			t.Errorf("%s = %s/%s/%s, %q, %d turns; want %s/%s/%s, %q, 0 turns",
				job.Job, job.Provider, job.Model, job.Supplier, job.Prompt, len(job.Turns),
				want.provider, want.model, want.supplier, want.text)
		}
	}

	strategy.SFX = nil
	wantJobs(t, compile(t, scene, cast, readings, strategy), requests.PerformanceJob, "rain")
	strategy.Ambience = nil
	wantJobs(t, compile(t, scene, cast, readings, strategy), requests.PerformanceJob)

	strategy = layeredStrategy()
	cast[0].ProviderVoiceID = ""
	jobs = compile(t, scene, cast, readings, strategy)
	wantJobs(t, jobs, requests.PerformanceJob, "rain", "bell", "chain")
	requireBlocker(t, jobs[0], requests.MissingProviderVoiceID, "noah")
	for _, job := range jobs[1:] {
		requireReady(t, job)
	}
}

func Test_REQ_008_ReferencesInFirstSpeakingOrderAndMissingPermission(t *testing.T) {
	scene := spokenScene("mara", "noah", "mara")
	voices := cast("noah", "unused", "mara")
	r := onlyJob(t, scene, voices, requests.Readings{}, integratedStrategy("openrouter"))
	requireReady(t, r)
	if len(r.References) != 2 {
		t.Fatalf("reference count = %d, want 2", len(r.References))
	}
	for i, want := range []requests.Voice{voices[2], voices[0]} {
		ref := r.References[i]
		digest := fmt.Sprintf("%x", sha256.Sum256(want.Generation.WAV))
		if ref.Slot != fmt.Sprintf("@Audio%d", i+1) || ref.Voice != want.ID ||
			!bytes.Equal(ref.WAV, want.Generation.WAV) || ref.Digest != digest || ref.Duration != want.Generation.Duration {
			t.Errorf("reference %d = %s, voice %q, digest %q, %d bytes, duration %s", i+1, ref.Slot, ref.Voice, ref.Digest, len(ref.WAV), ref.Duration)
		}
	}

	// The caller has a listening sample for Mara but has not permitted it.
	// Only Generation is supplied to the request compiler.
	listeningSample := voices[2].Generation.WAV
	voices[2].Generation = nil
	blocked := onlyJob(t, scene, voices, requests.Readings{}, integratedStrategy("openrouter"))
	requireBlocker(t, blocked, requests.MissingGenerationClip, "mara")
	if blocked.Prompt != r.Prompt || blocked.Estimate == nil || r.Estimate == nil || *blocked.Estimate != *r.Estimate {
		t.Errorf("blocked request changed the available prompt or estimate: prompt = %q, estimate = %+v", blocked.Prompt, blocked.Estimate)
	}
	if len(blocked.References) != 1 || blocked.References[0].Voice != "noah" || blocked.References[0].Slot != "@Audio2" {
		t.Errorf("remaining reference did not preserve Noah's slot: %+v", referenceSlots(blocked))
	}
	for _, ref := range blocked.References {
		if bytes.Equal(ref.WAV, listeningSample) {
			t.Error("unpermitted listening sample was attached")
		}
	}
}

func Test_REQ_009_ProviderVoiceLimitsAndUnlimitedLayering(t *testing.T) {
	ids := []string{"ada", "bob", "cy", "di", "eve", "fin", "gia"}
	voices := cast(ids...)
	for _, route := range []struct {
		provider string
		limit    int
	}{{"openrouter", 3}, {"fal", 6}} {
		t.Run(route.provider, func(t *testing.T) {
			strategy := integratedStrategy(route.provider)
			atLimit := spokenScene(append(slices.Clone(ids[:route.limit]), ids[0])...)
			allowed := onlyJob(t, atLimit, voices, requests.Readings{}, strategy)
			requireReady(t, allowed)
			if len(allowed.References) != route.limit {
				t.Errorf("%d references at limit %d", len(allowed.References), route.limit)
			}

			tooMany := ids[:route.limit+1]
			scene := spokenScene(tooMany...)
			blocked := onlyJob(t, scene, voices, requests.Readings{}, strategy)
			blocker := requireBlocker(t, blocked, requests.VoiceLimitExceeded, scene.ID)
			if blocker.Limit != route.limit || blocker.Count != len(tooMany) || !slices.Equal(blocker.Voices, tooMany) {
				t.Errorf("limit diagnostic = %+v, want limit %d, count %d and voices %v", blocker, route.limit, len(tooMany), tooMany)
			}
			if blocked.Estimate == nil || blocked.Estimate.Micros <= 0 {
				t.Errorf("blocked performance has no estimate: %+v", blocked.Estimate)
			}
			for _, cue := range scene.Cues {
				if strings.Count(blocked.Prompt, cue.Text) != 1 {
					t.Errorf("blocked prompt lost or repeated %q", cue.Text)
				}
			}
			slots := referenceSlots(blocked)
			if !slices.Equal(slots, tooMany) {
				t.Errorf("blocked request reference voices = %v, want %v", slots, tooMany)
			}
		})
	}

	job := onlyJob(t, spokenScene(ids...), voices, requests.Readings{}, layeredStrategy())
	requireReady(t, job)
	if len(job.Turns) != len(ids) {
		t.Fatalf("layered request has %d turns, want %d", len(job.Turns), len(ids))
	}
	for i, id := range ids {
		if job.Turns[i].Voice != "fish-"+id {
			t.Errorf("turn %d = %q, want fish-%s", i, job.Turns[i].Voice, id)
		}
	}
}

func Test_REQ_015_CueNamedWhenDirectionOrTimingBlocks(t *testing.T) {
	cases := []struct {
		name    string
		invalid requests.Cue
	}{
		{"bracket markup in speech", requests.Cue{Kind: requests.Dialogue, Text: "[quietly] Hold the gate."}},
		{"SSML in speech", requests.Cue{Kind: requests.Dialogue, Text: "<speak>Hold the gate.</speak>"}},
		{"nested tag", requests.Cue{Kind: requests.Dialogue, Text: "Hold the gate.", Delivery: "[calm [low]] Hold the gate."}},
		{"empty tag", requests.Cue{Kind: requests.Dialogue, Text: "Hold the gate.", Delivery: "[] Hold the gate."}},
		{"unbalanced tag", requests.Cue{Kind: requests.Dialogue, Text: "Hold the gate.", Delivery: "[quietly Hold the gate."}},
		{"changed spoken words", requests.Cue{Kind: requests.Dialogue, Text: "Hold the gate.", Delivery: "[quietly] Close the gate."}},
		{"zero length pause", requests.Cue{Kind: requests.Pause}},
		{"negative length pause", requests.Cue{Kind: requests.Pause, DurationMS: -1}},
		{"pause before timeline", requests.Cue{Kind: requests.Pause, StartMS: millis(-1), DurationMS: 250}},
		{"pause after timeline", requests.Cue{Kind: requests.Pause, StartMS: millis(math.MaxInt64 - 25), DurationMS: 30}},
		{"foreground starts in reverse", requests.Cue{Kind: requests.Pause, StartMS: millis(99), DurationMS: 250}},
	}
	for _, strategy := range []requests.Strategy{integratedStrategy("openrouter"), layeredStrategy()} {
		for _, tc := range cases {
			t.Run(strategy.Layout+"/"+tc.name, func(t *testing.T) {
				scene := spokenScene("mara")
				scene.Cues = append(scene.Cues, requests.Cue{
					ID: "rattle", Kind: requests.Effect, StartMS: millis(100), DurationMS: 25, Description: "Latch rattle",
				})
				tc.invalid.ID, tc.invalid.Voice = "offending-cue", "mara"
				scene.Cues = append(scene.Cues, tc.invalid)
				jobs := compile(t, scene, cast("mara"), requests.Readings{}, strategy)
				names := []string{requests.PerformanceJob}
				if strategy.Layout == requests.Layered {
					names = append(names, "rattle")
				}
				wantJobs(t, jobs, names...)
				requireBlocker(t, jobs[0], requests.InvalidDirection, tc.invalid.ID)
				if len(jobs) > 1 {
					requireReady(t, jobs[1])
				}
			})
		}
	}
}

func integratedStrategy(provider string) requests.Strategy {
	route := seedRoute(provider)
	route.Adapter = requests.SeedScene
	route.Template = "Cast:\n{{cast}}\nTimeline:\n{{sounds}}\nDirection:\n{{notes}}"
	return requests.Strategy{ID: "record-scene@1", Version: 1, Layout: requests.Integrated, Performance: route}
}

func layeredStrategy() requests.Strategy {
	sfx, ambience := seedRoute("openrouter"), seedRoute("fal")
	sfx.Template = "Effect ({{seconds}} s): {{description}}"
	ambience.Template = "Bed ({{seconds}} s): {{description}}"
	return requests.Strategy{
		ID: "record-layers@1", Version: 1, Layout: requests.Layered,
		Performance: requests.Route{
			Adapter: requests.Drama, Provider: "openrouter", Model: providers.OpenRouterDramaModel,
			Supplier: "fish-audio", Template: "{{direction}}\n{{delivery}}\n{{reading}}",
		},
		SFX: &sfx, Ambience: &ambience,
	}
}

func seedRoute(provider string) requests.Route {
	route := requests.Route{Adapter: requests.SeedSound, Provider: provider}
	if provider == "fal" {
		route.Model, route.Supplier = providers.FalSeedModel, "bytedance"
	} else {
		route.Model, route.Supplier = providers.OpenRouterSeedModel, "seed"
	}
	return route
}

func spokenScene(voices ...string) requests.Scene {
	scene := requests.Scene{ID: "gate", Beat: "Open the gate"}
	for i, voice := range voices {
		scene.Cues = append(scene.Cues, requests.Cue{
			ID: fmt.Sprintf("line-%d", i+1), Kind: requests.Dialogue, Voice: voice,
			Text: fmt.Sprintf("Gate %d is open.", i+1), Delivery: "matter of fact",
		})
	}
	return scene
}

func layeredScene() requests.Scene {
	return requests.Scene{ID: "gate", Beat: "Open the gate", Cues: []requests.Cue{
		{ID: "first", Kind: requests.Dialogue, Voice: "mara", Text: "Élan goes first.", Delivery: "without hurrying"},
		{ID: "rain", Kind: requests.Ambience, StartMS: millis(0), DurationMS: 4625, Description: "Rain on the skylight"},
		{ID: "second", Kind: requests.Dialogue, Voice: "noah", Text: "I will wait.", Delivery: "I [quietly] will wait."},
		{ID: "bell", Kind: requests.Effect, StartMS: millis(500), DurationMS: 275, Description: "Bell through a wall"},
		{ID: "rest", Kind: requests.Pause, DurationMS: 890, Description: "Wait in silence"},
		{ID: "import", Kind: requests.Music, DurationMS: 8900, Description: "Archived tuba music"},
		{ID: "chain", Kind: requests.Effect, Description: "Chain hits a post"},
		{ID: "third", Kind: requests.Dialogue, Voice: "mara", Text: "All clear."},
	}}
}

func cast(ids ...string) []requests.Voice {
	voices := make([]requests.Voice, 0, len(ids))
	for _, id := range ids {
		name := strings.ToUpper(id[:1]) + id[1:]
		voices = append(voices, requests.Voice{
			ID: id, Name: name, Direction: "Steady " + name,
			ProviderVoiceID: "fish-" + id,
			Generation:      &requests.Clip{WAV: wav(200 + uint16(id[0])), Duration: 2 * time.Second},
		})
	}
	return voices
}

// wav returns two seconds of 48 kHz stereo PCM16 with a single nonzero frame.
func wav(sample uint16) []byte {
	const rate, channels, sampleSize = 48000, 2, 2
	const block = channels * sampleSize
	const pcmBytes = 2 * rate * block
	data := make([]byte, 44+pcmBytes)
	copy(data[0:], "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], channels)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], rate*block)
	binary.LittleEndian.PutUint16(data[32:], block)
	binary.LittleEndian.PutUint16(data[34:], sampleSize*8)
	binary.LittleEndian.PutUint32(data[40:], pcmBytes)
	binary.LittleEndian.PutUint16(data[44:], sample)
	binary.LittleEndian.PutUint16(data[46:], sample)
	return data
}

func millis(n int64) *int64 { return &n }

func compile(t *testing.T, scene requests.Scene, voices []requests.Voice, readings requests.Readings, strategy requests.Strategy) []requests.Request {
	t.Helper()
	jobs, err := requests.CompileScene(scene, voices, readings, strategy)
	if err != nil {
		t.Fatalf("compile scene: %v", err)
	}
	return jobs
}

func onlyJob(t *testing.T, scene requests.Scene, voices []requests.Voice, readings requests.Readings, strategy requests.Strategy) requests.Request {
	t.Helper()
	jobs := compile(t, scene, voices, readings, strategy)
	wantJobs(t, jobs, requests.PerformanceJob)
	return jobs[0]
}

func wantJobs(t *testing.T, jobs []requests.Request, want ...string) {
	t.Helper()
	var names []string
	for _, job := range jobs {
		names = append(names, job.Job)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("jobs = %v, want %v", names, want)
	}
}

func requireReady(t *testing.T, request requests.Request) {
	t.Helper()
	if len(request.Blockers) != 0 {
		t.Fatalf("%s blockers = %+v", request.Job, request.Blockers)
	}
}

func requireBlocker(t *testing.T, request requests.Request, code, subject string) requests.Blocker {
	t.Helper()
	for _, blocker := range request.Blockers {
		if blocker.Code == code && blocker.Subject == subject {
			return blocker
		}
	}
	t.Fatalf("%s blockers = %+v, want %s for %q", request.Job, request.Blockers, code, subject)
	return requests.Blocker{}
}

func referenceSlots(request requests.Request) []string {
	var voices []string
	for _, ref := range request.References {
		voices = append(voices, ref.Voice)
	}
	return voices
}

func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, ok := strings.Cut(rest, part)
		if !ok {
			t.Fatalf("%q not in order after byte %d of %q", part, len(text)-len(rest), text)
		}
		rest = after
	}
}

func promptLine(t *testing.T, prompt, match string) string {
	t.Helper()
	for _, line := range strings.Split(prompt, "\n") {
		if strings.Contains(line, match) {
			return line
		}
	}
	t.Fatalf("no line contains %q in %q", match, prompt)
	return ""
}
