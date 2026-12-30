package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/store"
)

const (
	StrategyPrefix   = "strategy:"
	integratedLayout = "integrated"
	layeredLayout    = "layered"
)

var (
	ErrInvalidStrategy  = errors.New("invalid production strategy")
	ErrStrategyConflict = errors.New("strategy version is already registered with different content")
)

type StrategySummary struct {
	Ref                   string `json:"ref"`
	Layout                string `json:"layout"`
	CostBasis             string `json:"cost_basis"`
	ReferenceRequirements string `json:"reference_requirements"`
	Limitations           string `json:"limitations"`
	Guidance              string `json:"guidance"`
}

type Strategy struct {
	StrategySummary
	Version     int            `json:"version"`
	Performance strategyRoute  `json:"performance"`
	SFX         *strategyRoute `json:"sfx,omitempty"`
	Ambience    *strategyRoute `json:"ambience,omitempty"`
}

type strategyRoute struct {
	Adapter  string `json:"adapter"`
	Via      string `json:"via"`
	Model    string `json:"model"`
	Supplier string `json:"supplier"`
	Template string `json:"template"`
}

const (
	seedScene = "seed-scene"
	drama     = "drama"
	seedSound = "seed-sound"

	openRouter   = "openrouter"
	fal          = "fal"
	seedModel    = providers.OpenRouterSeedModel
	falModel     = providers.FalSeedModel
	dramaModel   = providers.OpenRouterDramaModel
	seedCompany  = "seed"
	byteDance    = "bytedance"
	dramaCompany = "fish-audio"

	integratedSceneID = "integrated-scene@1"
	layeredSceneID    = "layered-scene@1"
)

var builtinStrategies = []Strategy{
	integratedPreset("integrated-scene@2", openRouter, seedModel, seedCompany),
	layeredPreset("layered-scene@2", openRouter, seedModel, seedCompany),
	integratedPreset("integrated-fal@1", fal, falModel, byteDance),
	layeredPreset("layered-fal@1", fal, falModel, byteDance),
	integratedPreset(integratedSceneID, openRouter, seedModel, byteDance),
	layeredPreset(layeredSceneID, openRouter, seedModel, byteDance),
}

func (r strategyRoute) supplierWarning() string {
	if r.Via != openRouter || r.Model != seedModel || r.Supplier != byteDance {
		return ""
	}
	var replacement string
	switch r.Adapter {
	case seedScene:
		replacement = "integrated-scene@2"
	case seedSound:
		replacement = "layered-scene@2"
	default:
		return ""
	}
	return "OpenRouter no longer accepts the bytedance supplier for Seed. Use " + replacement + " for new orders."
}

func integratedPreset(id, via, model, supplier string) Strategy {
	references := "Use a permitted WAV generation reference for each speaking voice in cast order."
	if via == fal {
		references += " Supply clips of 2–30 seconds and at most 15 MB."
	}
	s := Strategy{
		StrategySummary: StrategySummary{
			Ref: StrategyPrefix + id, Layout: integratedLayout,
			CostBasis:             "Seed audio generation through " + via + " is based on generated audio duration.",
			ReferenceRequirements: references,
			Limitations:           "Dialogue, effects, and ambience share one recording. Changing a sound can require a new scene performance.",
			Guidance:              "Direct the full scene as a single performance. Use the sound cues to describe what should happen around the dialogue.",
		},
		Version: 1,
		Performance: strategyRoute{
			Adapter: seedScene, Via: via, Model: model, Supplier: supplier,
			Template: "Cast and references:\n{{cast}}\nTimed sound cues:\n{{sounds}}\nScene direction:\n{{notes}}",
		},
	}
	s.ReferenceRequirements += " " + s.Performance.voiceLimit()
	s.Limitations = strings.TrimSpace(s.Limitations + " " + s.Performance.supplierWarning())
	return s
}

func layeredPreset(id, via, model, supplier string) Strategy {
	sfx := strategyRoute{Adapter: seedSound, Via: via, Model: model, Supplier: supplier,
		Template: "Create an isolated effect lasting {{seconds}} seconds. {{description}}"}
	ambience := sfx
	ambience.Template = "Create a continuous ambience bed for {{seconds}} seconds. {{description}}"
	s := Strategy{
		StrategySummary: StrategySummary{
			Ref: StrategyPrefix + id, Layout: layeredLayout,
			CostBasis:             "Drama dialogue uses directed UTF-8 bytes. Seed sounds through " + via + " use generated audio duration.",
			ReferenceRequirements: "Assign a Fish voice ID to each speaking voice. Isolated Seed sounds require no cast recordings.",
			Limitations:           "Separate recordings require assembling the mix. Import music separately.",
			Guidance:              "Direct separate dialogue, effects, ambience, and music layers. Use the timed cues to guide assembly of the mix.",
		},
		Version: 1,
		Performance: strategyRoute{Adapter: drama, Via: openRouter, Model: dramaModel, Supplier: dramaCompany,
			Template: "{{direction}}\n{{delivery}}\n{{reading}}"},
		SFX: &sfx, Ambience: &ambience,
	}
	s.Limitations = strings.TrimSpace(s.Limitations + " " + sfx.supplierWarning())
	return s
}

func (s Strategy) id() string { return strings.TrimPrefix(s.Ref, StrategyPrefix) }

// Layout keys preserve the identity of earlier approvals and local renders.
func (s Strategy) layoutKey() string {
	switch s.Layout {
	case integratedLayout:
		return integratedSceneID
	case layeredLayout:
		return layeredSceneID
	default:
		return ""
	}
}

func (s Strategy) route(cues []Cue, job string) strategyRoute {
	if job == performanceJob {
		return s.Performance
	}
	for _, cue := range cues {
		if cue.ID == job {
			return s.soundRoute(cue.Kind)
		}
	}
	return strategyRoute{}
}

func (s Strategy) soundRoute(kind string) strategyRoute {
	switch {
	case kind == "sfx" && s.SFX != nil:
		return *s.SFX
	case kind == "ambience" && s.Ambience != nil:
		return *s.Ambience
	}
	return strategyRoute{}
}

func (s Strategy) recordingDependency(cues []Cue, job string) string {
	layout := s.layoutKey()
	baseline, _ := builtinStrategy(layout)
	route := s.route(cues, job)
	if route == baseline.route(cues, job) {
		return layout
	}
	return fingerprint(layout, route)
}

func builtinStrategy(id string) (Strategy, bool) {
	for _, s := range builtinStrategies {
		if s.id() == id {
			return s, true
		}
	}
	return Strategy{}, false
}

func validStrategyID(id string) bool {
	name, version, ok := strings.Cut(id, "@")
	if !ok || !catalogID.MatchString(name) || version == "" || version[0] == '0' {
		return false
	}
	for _, digit := range version {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func readStrategy(body []byte, id string) (Strategy, error) {
	s := Strategy{StrategySummary: StrategySummary{Ref: StrategyPrefix + id}}
	if !utf8.Valid(body) {
		return Strategy{}, errors.New("expected UTF-8 JSON")
	}
	var performance, sfx, ambience json.RawMessage
	err := decodeJSONFields(body, map[string]any{
		"version": &s.Version, "layout": &s.Layout, "guidance": &s.Guidance, "performance": &performance,
	}, map[string]any{
		"cost_basis": &s.CostBasis, "reference_requirements": &s.ReferenceRequirements, "limitations": &s.Limitations,
		"sfx": &sfx, "ambience": &ambience,
	})
	if err != nil {
		return Strategy{}, err
	}
	if s.Version != 1 {
		return Strategy{}, errors.New("strategy format version must be 1")
	}
	for _, value := range []string{s.Guidance, s.CostBasis, s.ReferenceRequirements, s.Limitations} {
		if strings.ContainsRune(value, 0) {
			return Strategy{}, errors.New("strategy text must not contain NUL bytes")
		}
	}
	adapter := seedScene
	switch s.Layout {
	case integratedLayout:
		if sfx != nil || ambience != nil {
			return Strategy{}, errors.New("integrated strategies cannot have sfx or ambience routes")
		}
	case layeredLayout:
		adapter = drama
	default:
		return Strategy{}, errors.New("layout must be integrated or layered")
	}
	route, err := readStrategyRoute(performance, adapter)
	if err != nil {
		return Strategy{}, fmt.Errorf("performance: %w", err)
	}
	s.Performance = *route
	if s.SFX, err = readStrategyRoute(sfx, seedSound); err != nil {
		return Strategy{}, fmt.Errorf("sfx: %w", err)
	}
	if s.Ambience, err = readStrategyRoute(ambience, seedSound); err != nil {
		return Strategy{}, fmt.Errorf("ambience: %w", err)
	}
	return s, nil
}

func readStrategyRoute(body json.RawMessage, adapter string) (*strategyRoute, error) {
	if body == nil {
		return nil, nil
	}
	var route strategyRoute
	if err := requiredJSONFields(body, map[string]any{
		"adapter": &route.Adapter, "via": &route.Via, "model": &route.Model,
		"supplier": &route.Supplier, "template": &route.Template,
	}); err != nil {
		return nil, err
	}
	if route.Adapter != adapter {
		return nil, fmt.Errorf("adapter must be %s for this route", adapter)
	}
	var required []string
	switch adapter {
	case drama:
		if route.Via != openRouter || route.Model != dramaModel || route.Supplier != dramaCompany {
			return nil, errors.New("Drama requires the Fish Audio Drama model through OpenRouter")
		}
		required = []string{"direction", "delivery", "reading"}
	case seedScene, seedSound:
		if !(route.Via == openRouter && route.Model == seedModel && (route.Supplier == seedCompany || route.Supplier == byteDance) ||
			route.Via == fal && route.Model == falModel && route.Supplier == byteDance) {
			return nil, errors.New("Seed requires the ByteDance Seed model ID for its OpenRouter or fal route")
		}
		required = []string{"cast", "sounds", "notes"}
		if adapter == seedSound {
			required = []string{"seconds", "description"}
		}
	}
	if err := validateStrategyTemplate(route.Template, required); err != nil {
		return nil, err
	}
	return &route, nil
}

func validateStrategyTemplate(template string, fields []string) error {
	remaining := make(map[string]bool, len(fields))
	for _, field := range fields {
		remaining[field] = true
	}
	if strings.ContainsRune(template, 0) {
		return errors.New("template must not contain NUL bytes")
	}
	for {
		literal, rest, found := strings.Cut(template, "{{")
		if strings.Contains(literal, "}}") {
			return errors.New("unexpected closing delimiter in template")
		}
		if !found {
			break
		}
		field, tail, closed := strings.Cut(rest, "}}")
		if !closed {
			return errors.New("unclosed template field")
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

const strategySchema = `
CREATE TABLE IF NOT EXISTS strategy_definitions (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL
) STRICT;`

func (c *catalogTx) strategy(id string) (Strategy, error) {
	if !validStrategyID(id) {
		return Strategy{}, sceneProblem(ErrInvalidStrategy, id, "use a bare NAME@N with a positive version number")
	}
	if s, ok := builtinStrategy(id); ok {
		return s, nil
	}
	if c != nil && c.hasStrategies {
		var body string
		err := c.QueryRow(`SELECT body FROM strategy_definitions WHERE id = ?`, id).Scan(&body)
		if err == nil {
			var s Strategy
			err = json.Unmarshal([]byte(body), &s)
			return s, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Strategy{}, err
		}
	}
	return Strategy{}, sceneProblem(ErrInvalidStrategy, id, "choose a version from cue strategies or import its definition")
}

func (c *catalogTx) strategies() ([]StrategySummary, error) {
	summaries := make([]StrategySummary, 0, len(builtinStrategies))
	for _, s := range builtinStrategies {
		summaries = append(summaries, s.StrategySummary)
	}
	if c == nil || !c.hasStrategies {
		return summaries, nil
	}
	rows, err := c.Query(`SELECT body FROM strategy_definitions ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var summary StrategySummary
		if err := json.Unmarshal([]byte(body), &summary); err != nil {
			return nil, err
		}
		summaries = append(summaries, summary)
	}
	return summaries, rows.Err()
}

// A nil project exposes only the bundled presets.
func (p *Project) Strategies() (Identity, []StrategySummary, error) {
	if p == nil {
		summaries, err := (*catalogTx)(nil).strategies()
		return Identity{}, summaries, err
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	summaries, err := tx.strategies()
	return identity, summaries, err
}

func (p *Project) ShowStrategy(id string) (Identity, Strategy, error) {
	if p == nil {
		s, err := (*catalogTx)(nil).strategy(id)
		return Identity{}, s, err
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Strategy{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Strategy{}, err
	}
	s, err := tx.strategy(id)
	return identity, s, err
}

func (p *Project) ImportStrategy(path, id string) (Identity, Strategy, error) {
	if !validStrategyID(id) {
		return Identity{}, Strategy{}, sceneProblem(ErrInvalidStrategy, id, "use a bare NAME@N with a positive version number")
	}
	body, err := readStrategyFile(path)
	if err != nil {
		return Identity{}, Strategy{}, sceneProblem(ErrInvalidStrategy, id, err.Error())
	}
	s, err := readStrategy(body, id)
	if err != nil {
		return Identity{}, Strategy{}, sceneProblem(ErrInvalidStrategy, id, err.Error())
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return Identity{}, Strategy{}, err
	}
	if preset, ok := builtinStrategy(id); ok {
		identity, _, err := p.ShowStrategy(id)
		if err != nil {
			return Identity{}, Strategy{}, err
		}
		existing, err := json.Marshal(preset)
		if err != nil {
			return Identity{}, Strategy{}, err
		}
		if string(encoded) != string(existing) {
			return Identity{}, Strategy{}, sceneProblem(ErrStrategyConflict, id, "choose a new versioned ID")
		}
		return identity, preset, nil
	}
	tx, err := p.beginCatalog(catalogCreate)
	if err != nil {
		return Identity{}, Strategy{}, err
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Strategy{}, err
	}
	if _, err := tx.Exec(strategySchema); err != nil {
		return Identity{}, Strategy{}, err
	}
	if _, err := tx.Exec(`INSERT INTO strategy_definitions (id, body) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`, id, string(encoded)); err != nil {
		return Identity{}, Strategy{}, err
	}
	var registered string
	if err := tx.QueryRow(`SELECT body FROM strategy_definitions WHERE id = ?`, id).Scan(&registered); err != nil {
		return Identity{}, Strategy{}, err
	}
	if registered != string(encoded) {
		return Identity{}, Strategy{}, sceneProblem(ErrStrategyConflict, id, "choose a new versioned ID")
	}
	return identity, s, tx.Commit()
}

// Use the unlinked caller-path resolver for strategy files as well as document
// exports. The imported definition is self-contained and never resolves paths.
func readStrategyFile(path string) ([]byte, error) {
	dir, name, err := openExportDestination(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	file, err := store.OpenFile(dir, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}
