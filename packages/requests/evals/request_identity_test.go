package evals_test

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/requests"
)

func Test_REQ_010_DigestUsesOnlyModelInputAndRoute(t *testing.T) {
	scene := spokenScene("mara", "noah", "mara")
	voices := cast("mara", "noah", "extra")
	strategy := integratedStrategy("openrouter")
	baseline := onlyJob(t, scene, voices, requests.Readings{}, strategy)
	requireReady(t, baseline)
	requireDigest(t, baseline)

	for _, tc := range []struct {
		name   string
		change func(*requests.Scene, []requests.Voice, *requests.Strategy)
	}{
		{"provider and model", func(_ *requests.Scene, _ []requests.Voice, strategy *requests.Strategy) {
			*strategy = integratedStrategy("fal")
		}},
		{"supplier alone", func(_ *requests.Scene, _ []requests.Voice, strategy *requests.Strategy) {
			strategy.Performance.Supplier = "bytedance"
		}},
		{"spoken text", func(scene *requests.Scene, _ []requests.Voice, _ *requests.Strategy) {
			scene.Cues[0].Text = "The left gate is open."
		}},
		{"prompt direction", func(scene *requests.Scene, _ []requests.Voice, _ *requests.Strategy) {
			scene.Cues[0].Delivery = "carefully and in a low voice"
		}},
		{"reference bytes", func(_ *requests.Scene, voices []requests.Voice, _ *requests.Strategy) {
			clip := *voices[0].Generation
			clip.WAV = wav(321)
			voices[0].Generation = &clip
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedScene := scene
			changedScene.Cues = slices.Clone(scene.Cues)
			changedVoices, changedStrategy := slices.Clone(voices), strategy
			tc.change(&changedScene, changedVoices, &changedStrategy)
			changed := onlyJob(t, changedScene, changedVoices, requests.Readings{}, changedStrategy)
			requireReady(t, changed)
			requireDigest(t, changed)
			if changed.Digest == baseline.Digest {
				t.Errorf("%s change kept digest %s", tc.name, changed.Digest)
			}
			if (tc.name == "reference bytes" || tc.name == "supplier alone" || tc.name == "provider and model") && changed.Prompt != baseline.Prompt {
				t.Errorf("%s change altered the text sent as well", tc.name)
			}
		})
	}

	t.Run("summary and guidance", func(t *testing.T) {
		changed := strategy
		changed.ID = "another-version@2"
		changed.Guidance = "LOCAL-ONLY guidance {{cast}}"
		changed.CostBasis = "Different wording of the historical cost"
		changed.ReferenceRequirements = "Different instructions for editors"
		changed.Limitations = "Different production note"
		listed := slices.Clone(voices)
		slices.Reverse(listed)
		got := onlyJob(t, scene, listed, requests.Readings{}, changed)
		if got.Digest != baseline.Digest || got.Prompt != baseline.Prompt {
			t.Errorf("summary or voice-list order changed digest or prompt: %s, %q", got.Digest, got.Prompt)
		}
	})

	t.Run("same attachment at other paths", func(t *testing.T) {
		for _, name := range []string{"producer-copy.wav", "retained-generation.wav"} {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, voices[0].Generation.WAV, 0600); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			changed := slices.Clone(voices)
			clip := *changed[0].Generation
			clip.WAV = data
			changed[0].Generation = &clip
			got := onlyJob(t, scene, changed, requests.Readings{}, strategy)
			if got.Digest != baseline.Digest {
				t.Errorf("same bytes read from %s yielded digest %s, want %s", name, got.Digest, baseline.Digest)
			}
		}
	})

	t.Run("verified digest without loading audio", func(t *testing.T) {
		known := slices.Clone(voices)
		for i, ref := range baseline.References {
			known[i].Generation = &requests.Clip{Digest: ref.Digest, Duration: ref.Duration}
		}
		got := onlyJob(t, scene, known, requests.Readings{}, strategy)
		requireReady(t, got)
		if got.Digest != baseline.Digest || len(got.References) != len(baseline.References) {
			t.Errorf("metadata-only planning = %s with %d attachments, want %s with %d",
				got.Digest, len(got.References), baseline.Digest, len(baseline.References))
		}
		for _, ref := range got.References {
			if len(ref.WAV) != 0 {
				t.Errorf("metadata-only request unexpectedly loaded %d bytes for %s", len(ref.WAV), ref.Voice)
			}
		}
	})

	t.Run("other scenes and unused voice", func(t *testing.T) {
		other := spokenScene("extra")
		other.ID, other.Cues[0].Text = "tower", "We left through the tower."
		onlyJob(t, other, voices, requests.Readings{}, strategy)
		changed := slices.Clone(voices)
		changed[2].Name, changed[2].Generation = "New elsewhere", nil
		got := onlyJob(t, scene, changed, requests.Readings{}, strategy)
		if got.Digest != baseline.Digest {
			t.Errorf("unrelated scene changed digest from %s to %s", baseline.Digest, got.Digest)
		}
	})
}

func Test_REQ_010_ListeningSampleDoesNotChangeRequestDigest(t *testing.T) {
	scene, strategy := spokenScene("mara"), integratedStrategy("openrouter")
	// The caller retains the listening sample separately from the permitted clip.
	caller := struct {
		voice     requests.Voice
		listening requests.Clip
	}{voice: cast("mara")[0]}
	compileVoice := func(voice requests.Voice) requests.Request {
		t.Helper()
		job := onlyJob(t, scene, []requests.Voice{voice}, requests.Readings{}, strategy)
		requireReady(t, job)
		requireDigest(t, job)
		if len(job.References) != 1 {
			t.Fatalf("got %d references, want one permitted clip", len(job.References))
		}
		ref := job.References[0]
		if ref.Voice != voice.ID || !bytes.Equal(ref.WAV, voice.Generation.WAV) {
			t.Errorf("request did not attach the permitted WAV for %q", voice.ID)
		}
		return job
	}

	caller.listening = requests.Clip{WAV: wav(610), Duration: caller.voice.Generation.Duration}
	before := compileVoice(caller.voice)
	firstListening := caller.listening
	caller.listening.WAV = wav(940)
	after := compileVoice(caller.voice)
	if after.Digest != before.Digest {
		t.Errorf("changing the listening sample changed the digest from %s to %s", before.Digest, after.Digest)
	}

	// Both WAVs can affect identity when the caller permits them for generation.
	permitted := caller.voice
	permitted.Generation = &firstListening
	firstPermitted := compileVoice(permitted)
	permitted.Generation = &caller.listening
	secondPermitted := compileVoice(permitted)
	if firstPermitted.Digest == before.Digest || secondPermitted.Digest == before.Digest || firstPermitted.Digest == secondPermitted.Digest {
		t.Errorf("three distinct permitted WAVs should give three distinct digests, got %s, %s, %s", before.Digest, firstPermitted.Digest, secondPermitted.Digest)
	}
}

func Test_REQ_011_OnlyJobsWithChangedModelInputGetNewDigests(t *testing.T) {
	scene, voices, strategy := layeredScene(), cast("mara", "noah"), layeredStrategy()
	getJobs := func(scene requests.Scene, readings ...requests.Reading) []requests.Request {
		t.Helper()
		jobs := compile(t, scene, voices, requests.CompileReadings(readings), strategy)
		wantJobs(t, jobs, requests.PerformanceJob, "rain", "bell", "chain")
		for _, job := range jobs {
			requireReady(t, job)
			requireDigest(t, job)
		}
		return jobs
	}
	before := getJobs(scene)
	for _, tc := range []struct {
		name   string
		change func(*requests.Scene)
		want   []string
	}{
		{"dialogue edit", func(scene *requests.Scene) { scene.Cues[0].Text = "I will go first." }, []string{requests.PerformanceJob}},
		{"one sound description", func(scene *requests.Scene) { scene.Cues[3].Description = "Bell through a door" }, []string{"bell"}},
		{"one sound duration", func(scene *requests.Scene) { scene.Cues[1].DurationMS++ }, []string{"rain"}},
		{"music edit", func(scene *requests.Scene) { scene.Cues[5].Description = "Different imported track" }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := scene
			changed.Cues = slices.Clone(scene.Cues)
			tc.change(&changed)
			wantChangedJobs(t, before, getJobs(changed), tc.want...)
		})
	}
	wantChangedJobs(t, before, getJobs(scene, requests.Reading{Term: "Élan", Reading: "Ay lahn"}), requests.PerformanceJob)
	wantChangedJobs(t, before, getJobs(scene, requests.Reading{Term: "Élan", Reading: "Élan"}, requests.Reading{Term: "ÉLAN", Reading: "A lan"}))
}

func Test_REQ_012_SeedPricesRoundedFromWordsAndDurations(t *testing.T) {
	scene := requests.Scene{ID: "gate", Beat: "Check the latch", Cues: []requests.Cue{
		{ID: "first", Kind: requests.Dialogue, Voice: "mara", Text: "Élan checks don't-wait.", Delivery: "Élan [slow and very careful] checks don't-wait."},
		{ID: "bed", Kind: requests.Ambience, StartMS: millis(0), DurationMS: 1000, Description: "Brief tone"},
		{ID: "gap", Kind: requests.Pause, DurationMS: 101},
		{ID: "first-effect", Kind: requests.Effect, DurationMS: 150, Description: "Dry tick"},
		{ID: "untimed-effect", Kind: requests.Effect, Description: "Door catches"},
		{ID: "second", Kind: requests.Dialogue, Voice: "mara", Text: "Close it.", Delivery: "in a measured, unhurried tone"},
		{ID: "music", Kind: requests.Music, StartMS: millis(100000), DurationMS: 35000, Description: "Imported recording"},
	}}
	voices := cast("mara")
	readings := requests.CompileReadings([]requests.Reading{{Term: "Élan", Reading: "Ay lahn"}})
	for _, provider := range []string{"openrouter", "fal"} {
		t.Run(provider, func(t *testing.T) {
			strategy := integratedStrategy(provider)
			// Seven spoken words, two line allowances, a pause, and two effects.
			// The bed ends early and overlaps this performance.
			assertEstimate(t, onlyJob(t, scene, voices, readings, strategy), requests.DurationBasis, 6751, 0, 16878)

			later := scene
			later.Cues = slices.Clone(scene.Cues)
			later.Cues[1].StartMS, later.Cues[1].DurationMS = millis(13333), 760
			assertEstimate(t, onlyJob(t, later, voices, readings, strategy), requests.DurationBasis, 14093, 0, 35233)

			later.Cues[2].StartMS = millis(20000)
			assertEstimate(t, onlyJob(t, later, voices, readings, strategy), requests.DurationBasis, 20101, 0, 50253)
		})
	}

	sounds := layeredScene()
	sounds.Cues[3].DurationMS = 1
	jobs := compile(t, sounds, cast("mara", "noah"), readings, layeredStrategy())
	wantJobs(t, jobs, requests.PerformanceJob, "rain", "bell", "chain")
	assertEstimate(t, jobs[1], requests.DurationBasis, 4625, 0, 11563)
	assertEstimate(t, jobs[2], requests.DurationBasis, 1, 0, 3)
	assertEstimate(t, jobs[3], requests.DurationBasis, 1000, 0, 2500)
}

func Test_REQ_013_DramaPricesExactDirectedUTF8Bytes(t *testing.T) {
	scene := spokenScene("mara", "noah", "mara")
	scene.Cues[0].Text, scene.Cues[0].Delivery = "Check café.", "très bas"
	scene.Cues[1].Text, scene.Cues[1].Delivery = "Ça va, Renée?", "Ça va, [souriant] Renée?"
	// A draft line without a voice still has a directed text estimate.
	scene.Cues[2].Voice, scene.Cues[2].Text, scene.Cues[2].Delivery = "", "Encore.", "délicat"
	voices := cast("mara", "noah")
	voices[0].Direction = "Calme à l’aube"
	voices[1].Direction = "Étonné"
	strategy := layeredStrategy()
	strategy.Performance.Template = "{{direction}} {{reading}}\t{{delivery}}"
	r := onlyJob(t, scene, voices, requests.Readings{}, strategy)
	want := []string{
		"[Calme à l’aube] Check café.\t[très bas]",
		"[Étonné] Ça va, [souriant] Renée?\t",
		" Encore.\t[délicat]",
	}
	if len(r.Turns) != len(want) {
		t.Fatalf("got %d turns, want %d, including the unassigned draft line", len(r.Turns), len(want))
	}
	var utf8Bytes int64
	for i, text := range want {
		if r.Turns[i].Text != text {
			t.Errorf("turn %d text = %q, want %q", i, r.Turns[i].Text, text)
		}
		utf8Bytes += int64(len(text))
	}
	if r.Turns[2].Voice != "" {
		t.Errorf("unassigned line has provider voice %q", r.Turns[2].Voice)
	}
	requireBlocker(t, r, requests.MissingProviderVoiceID, scene.Cues[2].ID)
	assertEstimate(t, r, requests.UTF8BytesBasis, 0, utf8Bytes, utf8Bytes*10)
}

func requireDigest(t *testing.T, job requests.Request) {
	t.Helper()
	bytes, err := hex.DecodeString(job.Digest)
	if err != nil || len(bytes) != 32 || strings.ToLower(job.Digest) != job.Digest {
		t.Fatalf("%s digest %q is not lowercase SHA-256 hex", job.Job, job.Digest)
	}
}

func wantChangedJobs(t *testing.T, before, after []requests.Request, want ...string) {
	t.Helper()
	var changed []string
	for i := range before {
		if before[i].Digest != after[i].Digest {
			changed = append(changed, before[i].Job)
		}
	}
	if !slices.Equal(changed, want) {
		t.Errorf("changed jobs = %v, want %v", changed, want)
	}
}

func assertEstimate(t *testing.T, job requests.Request, basis string, durationMS, utf8Bytes, micros int64) {
	t.Helper()
	want := requests.Estimate{Basis: basis, DurationMS: durationMS, UTF8Bytes: utf8Bytes, Micros: micros}
	if job.Estimate == nil || *job.Estimate != want {
		t.Errorf("%s estimate = %+v, want %+v", job.Job, job.Estimate, want)
	}
}
