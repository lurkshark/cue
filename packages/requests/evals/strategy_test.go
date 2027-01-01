package evals_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests"
)

func Test_REQ_014_FourBundledStrategiesAndPublishedRoutes(t *testing.T) {
	type route struct {
		provider, model, supplier string
	}
	seed := route{"openrouter", providers.OpenRouterSeedModel, "seed"}
	fal := route{"fal", providers.FalSeedModel, "bytedance"}
	drama := route{"openrouter", providers.OpenRouterDramaModel, "fish-audio"}
	want := map[string]struct {
		layout      string
		performance route
		sound       route
	}{
		"integrated-scene@2": {requests.Integrated, seed, route{}},
		"layered-scene@2":    {requests.Layered, drama, seed},
		"integrated-fal@1":   {requests.Integrated, fal, route{}},
		"layered-fal@1":      {requests.Layered, drama, fal},
	}
	list := requests.BuiltinStrategies()
	if len(list) != len(want) {
		t.Fatalf("bundled strategy count = %d, want %d", len(list), len(want))
	}
	for _, strategy := range list {
		t.Run(strategy.ID, func(t *testing.T) {
			preset, exists := want[strategy.ID]
			delete(want, strategy.ID)
			if !exists {
				t.Fatalf("unexpected or duplicate preset %q", strategy.ID)
			}
			if err := requests.ValidateStrategy(strategy); err != nil {
				t.Fatalf("bundled strategy invalid: %v", err)
			}
			if strategy.Layout != preset.layout {
				t.Errorf("layout = %s, want %s", strategy.Layout, preset.layout)
			}
			if strings.TrimSpace(strategy.Guidance) == "" || strings.TrimSpace(strategy.CostBasis) == "" ||
				strings.TrimSpace(strategy.ReferenceRequirements) == "" || strings.TrimSpace(strategy.Limitations) == "" {
				t.Errorf("preset %s has an incomplete summary", strategy.ID)
			}
			got := route{strategy.Performance.Provider, strategy.Performance.Model, strategy.Performance.Supplier}
			if got != preset.performance {
				t.Errorf("performance route = %+v, want %+v", got, preset.performance)
			}
			for _, sound := range []*requests.Route{strategy.SFX, strategy.Ambience} {
				got := route{}
				if sound != nil {
					got = route{sound.Provider, sound.Model, sound.Supplier}
				}
				if got != preset.sound {
					t.Errorf("sound route = %+v, want %+v", got, preset.sound)
				}
			}

			scene := spokenScene("mara")
			scene.Cues = append(scene.Cues, requests.Cue{ID: "rattle", Kind: requests.Effect, Description: "Latch rattle", DurationMS: 500})
			jobs := compile(t, scene, cast("mara"), requests.Readings{}, strategy)
			jobsWanted := []string{requests.PerformanceJob}
			if strategy.Layout == requests.Layered {
				jobsWanted = append(jobsWanted, "rattle")
			}
			wantJobs(t, jobs, jobsWanted...)
			for _, job := range jobs {
				requireReady(t, job)
			}
		})
	}
}

func Test_REQ_014_StrategyValidationIdentifiesFaultyField(t *testing.T) {
	for _, tc := range []struct {
		name, field, placeholder string
		make                     func() requests.Strategy
		change                   func(*requests.Strategy)
	}{
		{"missing Seed placeholder", "performance.template", "sounds", func() requests.Strategy { return integratedStrategy("openrouter") },
			func(s *requests.Strategy) { s.Performance.Template = "{{cast}}\n{{notes}}" }},
		{"repeated Drama placeholder", "performance.template", "reading", layeredStrategy,
			func(s *requests.Strategy) { s.Performance.Template += "{{reading}}" }},
		{"unsupported Seed sound placeholder", "sfx.template", "voice", layeredStrategy,
			func(s *requests.Strategy) { s.SFX.Template += "{{voice}}" }},
		{"unclosed ambience placeholder", "ambience.template", "", layeredStrategy,
			func(s *requests.Strategy) { s.Ambience.Template += "{{" }},
		{"sound route on integrated layout", "sfx", "", func() requests.Strategy { return integratedStrategy("openrouter") },
			func(s *requests.Strategy) { s.SFX = layeredStrategy().SFX }},
		{"Seed performance on layered layout", "performance.adapter", "", layeredStrategy,
			func(s *requests.Strategy) { s.Performance = integratedStrategy("openrouter").Performance }},
		{"unknown layout", "layout", "", layeredStrategy,
			func(s *requests.Strategy) { s.Layout = "parallel" }},
		{"unknown provider", "performance.provider", "", layeredStrategy,
			func(s *requests.Strategy) { s.Performance.Provider = "somewhere" }},
		{"Seed model supplied for Drama", "performance.model", "", layeredStrategy,
			func(s *requests.Strategy) { s.Performance.Model = providers.OpenRouterSeedModel }},
		{"Drama supplier supplied for Seed", "sfx.supplier", "", layeredStrategy,
			func(s *requests.Strategy) { s.SFX.Supplier = "fish-audio" }},
		{"OpenRouter model on fal route", "ambience.model", "", layeredStrategy,
			func(s *requests.Strategy) { s.Ambience.Model = providers.OpenRouterSeedModel }},
		{"OpenRouter supplier on fal route", "ambience.supplier", "", layeredStrategy,
			func(s *requests.Strategy) { s.Ambience.Supplier = "seed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			strategy := tc.make()
			tc.change(&strategy)
			var invalid *requests.StrategyError
			err := requests.ValidateStrategy(strategy)
			if !errors.As(err, &invalid) || invalid.Field != tc.field {
				t.Fatalf("validation = %v, want strategy error for %s", err, tc.field)
			}
			if tc.placeholder != "" && !strings.Contains(err.Error(), tc.placeholder) {
				t.Errorf("error %q doesn't name placeholder %q", err, tc.placeholder)
			}
			jobs, err := requests.CompileScene(spokenScene("mara"), cast("mara"), requests.Readings{}, strategy)
			if !errors.As(err, &invalid) || invalid.Field != tc.field || len(jobs) != 0 {
				t.Errorf("compilation with invalid strategy = %d jobs, %v, want no jobs and field %s", len(jobs), err, tc.field)
			}
		})
	}
}

func Test_REQ_014_GuidanceIsVerbatimLocalText(t *testing.T) {
	scene, voices := spokenScene("mara"), cast("mara")
	for _, strategy := range []requests.Strategy{integratedStrategy("openrouter"), layeredStrategy()} {
		t.Run(strategy.Layout, func(t *testing.T) {
			const guidance = "LOCAL ONLY\r\nUse {{notes}}, {{fake}} or unmatched {{ in this guide."
			strategy.Guidance = guidance
			if err := requests.ValidateStrategy(strategy); err != nil {
				t.Fatalf("valid strategy with free-form guidance refused: %v", err)
			}
			job := onlyJob(t, scene, voices, requests.Readings{}, strategy)
			requireReady(t, job)
			if strategy.Guidance != guidance {
				t.Errorf("guidance = %q, want %q", strategy.Guidance, guidance)
			}
			if strings.Contains(job.Prompt, "LOCAL ONLY") {
				t.Errorf("guidance leaked into Seed prompt %q", job.Prompt)
			}
			for _, turn := range job.Turns {
				if strings.Contains(turn.Text, "LOCAL ONLY") {
					t.Errorf("guidance leaked into Drama turn %q", turn.Text)
				}
			}
		})
	}
}

func Test_REQ_006_IsolatedLineHasOnlyItsDirectionAndReading(t *testing.T) {
	scene, voices := layeredScene(), cast("mara", "noah")
	line := scene.Cues[0]
	readings := requests.CompileReadings([]requests.Reading{{Term: "Élan", Reading: "Ay lahn"}})
	soundAndAmbience := layeredStrategy()
	ambienceOnly := layeredStrategy()
	ambienceOnly.SFX = nil
	withoutSounds := layeredStrategy()
	withoutSounds.SFX, withoutSounds.Ambience = nil, nil
	for _, tc := range []struct {
		name     string
		strategy requests.Strategy
		route    requests.Route
	}{
		{"pinned integrated Seed", integratedStrategy("fal"), seedRoute("fal")},
		{"layered with two sound routes", soundAndAmbience, seedRoute("openrouter")},
		{"layered with ambience route", ambienceOnly, seedRoute("fal")},
		{"layered without Seed route", withoutSounds, seedRoute("openrouter")},
		{"no strategy selected", requests.Strategy{}, seedRoute("openrouter")},
	} {
		for _, mode := range []requests.LineMode{requests.Audition, requests.LineTest} {
			t.Run(tc.name+"/"+string(mode), func(t *testing.T) {
				job, err := requests.CompileLine(line, voices[0], readings, tc.strategy, mode)
				if err != nil {
					t.Fatal(err)
				}
				requireReady(t, job)
				if job.Job != string(mode) || job.Provider != tc.route.Provider ||
					job.Model != tc.route.Model || job.Supplier != tc.route.Supplier {
					t.Errorf("isolated job = %s on %s/%s/%s, want %s on %+v",
						job.Job, job.Provider, job.Model, job.Supplier, mode, tc.route)
				}
				if strings.Count(job.Prompt, "Ay lahn goes first.") != 1 ||
					!strings.Contains(job.Prompt, line.Delivery) || len(job.Turns) != 0 {
					t.Errorf("isolated Seed text = %q, turns = %+v", job.Prompt, job.Turns)
				}
				for _, excluded := range []string{scene.Beat, "Rain on the skylight", "Bell through a wall", "All clear.", "Élan goes first."} {
					if strings.Contains(job.Prompt, excluded) {
						t.Errorf("isolated prompt includes unrelated text %q", excluded)
					}
				}
				if mode == requests.Audition && len(job.References) != 0 {
					t.Errorf("audition has %d voice references", len(job.References))
				}
				if mode == requests.LineTest && (len(job.References) != 1 || job.References[0].Voice != voices[0].ID ||
					job.References[0].Slot != "@Audio1") {
					t.Errorf("line test references = %v, want Mara in @Audio1", referenceSlots(job))
				}
				assertEstimate(t, job, requests.DurationBasis, 3000, 0, 7500)
			})
		}
	}
}
