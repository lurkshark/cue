package recording

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	openRouter    = "openrouter"
	fal           = "fal"
	seedSupplier  = "seed"
	byteDance     = "bytedance"
	dramaSupplier = "fish-audio"
)

func (e *StrategyError) Error() string { return e.Field + ": " + e.Message }

func BuiltinStrategies() []Strategy {
	return []Strategy{
		integratedPreset("integrated-scene@2", defaultSeedRoute()),
		layeredPreset("layered-scene@2", defaultSeedRoute()),
		integratedPreset("integrated-fal@1", falSeedRoute()),
		layeredPreset("layered-fal@1", falSeedRoute()),
	}
}

func defaultSeedRoute() Route {
	return Route{Provider: openRouter, Model: providers.OpenRouterSeedModel, Supplier: seedSupplier}
}

func falSeedRoute() Route {
	return Route{Provider: fal, Model: providers.FalSeedModel, Supplier: byteDance}
}

func integratedPreset(id string, route Route) Strategy {
	route.Adapter = SeedScene
	route.Template = "Cast and references:\n{{cast}}\nTimed sound cues:\n{{sounds}}\nScene direction:\n{{notes}}"
	references := "Use a permitted WAV generation reference for each speaking voice in cast order."
	if route.Provider == fal {
		references += " Supply clips of 2–30 seconds and at most 15 MB."
	}
	return Strategy{
		ID: id, Version: 1, Layout: Integrated, Performance: route,
		CostBasis:             "Seed audio generation through " + route.Provider + " is based on generated audio duration.",
		ReferenceRequirements: references + " " + voiceLimitText(route),
		Limitations:           "Dialogue, effects, and ambience share one recording. Changing a sound can require a new scene performance.",
		Guidance:              "Direct the full scene as a single performance. Use the sound cues to describe what should happen around the dialogue.",
	}
}

func layeredPreset(id string, sfx Route) Strategy {
	sfx.Adapter = SeedSound
	sfx.Template = "Create an isolated effect lasting {{seconds}} seconds. {{description}}"
	ambience := sfx
	ambience.Template = "Create a continuous ambience bed for {{seconds}} seconds. {{description}}"
	return Strategy{
		ID: id, Version: 1, Layout: Layered,
		CostBasis:             "Drama dialogue uses directed UTF-8 bytes. Seed sounds through " + sfx.Provider + " use generated audio duration.",
		ReferenceRequirements: "Assign a Fish voice ID to each speaking voice. Isolated Seed sounds require no cast recordings.",
		Limitations:           "Separate recordings require assembling the mix. Import music separately.",
		Guidance:              "Direct separate dialogue, effects, ambience, and music layers. Use the timed cues to guide assembly of the mix.",
		Performance: Route{Adapter: Drama, Provider: openRouter, Model: providers.OpenRouterDramaModel, Supplier: dramaSupplier,
			Template: "{{direction}}\n{{delivery}}\n{{reading}}"},
		SFX: &sfx, Ambience: &ambience,
	}
}

func ValidateStrategy(strategy Strategy) error {
	if strategy.Version != 1 {
		return &StrategyError{"version", "strategy format version must be 1"}
	}
	for _, field := range []struct{ name, text string }{
		{"guidance", strategy.Guidance}, {"cost_basis", strategy.CostBasis},
		{"reference_requirements", strategy.ReferenceRequirements}, {"limitations", strategy.Limitations},
	} {
		if !plainUTF8(field.text) {
			return &StrategyError{field.name, "use UTF-8 text without NUL bytes"}
		}
	}
	switch strategy.Layout {
	case Integrated:
		if strategy.SFX != nil {
			return &StrategyError{"sfx", "integrated strategies cannot have a separate effects route"}
		}
		if strategy.Ambience != nil {
			return &StrategyError{"ambience", "integrated strategies cannot have a separate ambience route"}
		}
		return validateRoute("performance", strategy.Performance, SeedScene)
	case Layered:
		if err := validateRoute("performance", strategy.Performance, Drama); err != nil {
			return err
		}
		if strategy.SFX != nil {
			if err := validateRoute("sfx", *strategy.SFX, SeedSound); err != nil {
				return err
			}
		}
		if strategy.Ambience != nil {
			return validateRoute("ambience", *strategy.Ambience, SeedSound)
		}
		return nil
	default:
		return &StrategyError{"layout", "layout must be integrated or layered"}
	}
}

func validateRoute(field string, route Route, adapter string) error {
	if route.Adapter != adapter {
		return &StrategyError{field + ".adapter", "adapter must be " + adapter}
	}
	model, supplier := providers.OpenRouterDramaModel, dramaSupplier
	fields := []string{"direction", "delivery", "reading"}
	if adapter == Drama {
		if route.Provider != openRouter {
			return &StrategyError{field + ".provider", "Drama requires OpenRouter"}
		}
	} else {
		switch route.Provider {
		case openRouter:
			model, supplier = providers.OpenRouterSeedModel, seedSupplier
		case fal:
			model, supplier = providers.FalSeedModel, byteDance
		default:
			return &StrategyError{field + ".provider", "Seed requires OpenRouter or fal"}
		}
		fields = []string{"cast", "sounds", "notes"}
		if adapter == SeedSound {
			fields = []string{"seconds", "description"}
		}
	}
	if route.Model != model {
		return &StrategyError{field + ".model", "model must be " + model}
	}
	// The adapter still accepts the historical OpenRouter Seed supplier for
	// pinned custom strategies even though the bundled definitions use seed.
	historicalSeed := adapter != Drama && route.Provider == openRouter && route.Supplier == byteDance
	if route.Supplier != supplier && !historicalSeed {
		return &StrategyError{field + ".supplier", "supplier must be " + supplier}
	}
	if err := validateTemplate(route.Template, fields); err != nil {
		return &StrategyError{field + ".template", err.Error()}
	}
	return nil
}

func validateTemplate(template string, fields []string) error {
	if !plainUTF8(template) {
		return fmt.Errorf("use UTF-8 text without NUL bytes")
	}
	remaining := make(map[string]bool, len(fields))
	for _, field := range fields {
		remaining[field] = true
	}
	for {
		literal, rest, found := strings.Cut(template, "{{")
		if strings.Contains(literal, "}}") {
			return fmt.Errorf("unexpected closing delimiter in template")
		}
		if !found {
			break
		}
		field, tail, closed := strings.Cut(rest, "}}")
		if !closed {
			return fmt.Errorf("unclosed template field")
		}
		if !remaining[field] {
			return fmt.Errorf("unsupported or repeated template field %q", field)
		}
		delete(remaining, field)
		template = tail
	}
	for _, field := range fields {
		if remaining[field] {
			return fmt.Errorf("missing template field %q", field)
		}
	}
	return nil
}

func plainUTF8(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

func (s Strategy) soundRoute(kind string) *Route {
	switch kind {
	case Effect:
		return s.SFX
	case Ambience:
		return s.Ambience
	default:
		return nil
	}
}
