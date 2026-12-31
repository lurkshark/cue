package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/providers"
	"github.com/lurkshark/cue/packages/requests"
	"github.com/lurkshark/cue/packages/store"
)

const (
	StrategyPrefix   = "strategy:"
	integratedLayout = "integrated"
	layeredLayout    = "layered"
)

var (
	ErrInvalidStrategy  = errors.New("invalid production strategy")
	ErrStrategyMissing  = fmt.Errorf("%w: strategy was not found", ErrInvalidStrategy)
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

var builtinStrategies = bundledStrategies()

func bundledStrategies() []Strategy {
	definitions := requests.BuiltinStrategies()
	bundled := make([]Strategy, 0, len(definitions))
	for _, definition := range definitions {
		bundled = append(bundled, Strategy{
			StrategySummary: StrategySummary{
				Ref: StrategyPrefix + definition.ID, Layout: definition.Layout,
				CostBasis: definition.CostBasis, ReferenceRequirements: definition.ReferenceRequirements,
				Limitations: definition.Limitations, Guidance: definition.Guidance,
			},
			Version: definition.Version, Performance: *catalogRoute(&definition.Performance),
			SFX: catalogRoute(definition.SFX), Ambience: catalogRoute(definition.Ambience),
		})
	}
	return bundled
}

func catalogRoute(route *requests.Route) *strategyRoute {
	if route == nil {
		return nil
	}
	return &strategyRoute{Adapter: route.Adapter, Via: route.Provider, Model: route.Model, Supplier: route.Supplier, Template: route.Template}
}

func requestRoute(route *strategyRoute) *requests.Route {
	if route == nil {
		return nil
	}
	return &requests.Route{Adapter: route.Adapter, Provider: route.Via, Model: route.Model, Supplier: route.Supplier, Template: route.Template}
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

func (s Strategy) id() string { return strings.TrimPrefix(s.Ref, StrategyPrefix) }

func (s Strategy) equal(other Strategy) bool { return reflect.DeepEqual(s, other) }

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
	baseline, _ := builtinStrategy(strings.TrimSuffix(layout, "@1") + "@2")
	historicalRoute := baseline.route(cues, job)
	if historicalRoute.Via == openRouter && historicalRoute.Model == seedModel {
		historicalRoute.Supplier = byteDance
	}
	route := s.route(cues, job)
	if route == historicalRoute {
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
		return Strategy{}, errors.New("definition must be UTF-8")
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
	route, err := readStrategyRoute(performance)
	if err != nil {
		return Strategy{}, fmt.Errorf("performance: %w", err)
	}
	s.Performance = *route
	if s.SFX, err = readStrategyRoute(sfx); err != nil {
		return Strategy{}, fmt.Errorf("sfx: %w", err)
	}
	if s.Ambience, err = readStrategyRoute(ambience); err != nil {
		return Strategy{}, fmt.Errorf("ambience: %w", err)
	}
	return s, s.validate()
}

func readStrategyRoute(body json.RawMessage) (*strategyRoute, error) {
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
	return &route, nil
}

func (s Strategy) validate() error {
	definition := requests.Strategy{
		ID: s.id(), Version: s.Version, Layout: s.Layout,
		Guidance: s.Guidance, CostBasis: s.CostBasis, ReferenceRequirements: s.ReferenceRequirements, Limitations: s.Limitations,
		Performance: *requestRoute(&s.Performance), SFX: requestRoute(s.SFX), Ambience: requestRoute(s.Ambience),
	}
	if err := requests.ValidateStrategy(definition); err != nil {
		return err
	}
	// The request compiler accepts historical pinned routes, but newly
	// registered OpenRouter Seed routes must use the available supplier.
	for _, route := range []struct {
		field string
		value *strategyRoute
	}{{"performance", &s.Performance}, {"sfx", s.SFX}, {"ambience", s.Ambience}} {
		if route.value != nil && route.value.supplierWarning() != "" {
			return &requests.StrategyError{Field: route.field + ".supplier", Message: "OpenRouter Seed requires the seed supplier"}
		}
	}
	return nil
}

func (r strategyRoute) Summary() map[string]any {
	return map[string]any{"adapter": r.Adapter, "via": r.Via, "model": r.Model, "supplier": r.Supplier}
}

func (v *Inspection) strategy(id string) (Strategy, error) {
	if v.edits != nil {
		for _, s := range v.edits.strategies {
			if s.id() == id {
				return s, nil
			}
		}
	}
	return v.tx.strategy(id)
}

func (v *Inspection) selectedStrategyID() (string, error) {
	if v.edits != nil && v.edits.strategy != "" {
		return v.edits.strategy, nil
	}
	return v.tx.authoringStrategy()
}

func (w *WorkingCopy) AddStrategy(id string, body []byte) (Strategy, error) {
	if !validStrategyID(id) {
		return Strategy{}, sceneProblem(ErrInvalidStrategy, id, "use a bare NAME@N with a positive version number")
	}
	if id == integratedSceneID || id == layeredSceneID {
		return Strategy{}, sceneProblem(ErrInvalidStrategy, id, "this version was withdrawn; choose a different versioned ID")
	}
	definition, err := readStrategy(body, id)
	if err != nil {
		var invalid *requests.StrategyError
		if errors.As(err, &invalid) {
			return Strategy{}, sceneProblem(ErrInvalidStrategy, invalid.Field, invalid.Message)
		}
		return Strategy{}, sceneProblem(ErrInvalidStrategy, id, err.Error())
	}
	return definition, w.stageStrategyDefinition(definition)
}

func (w *WorkingCopy) stageStrategyDefinition(definition Strategy) error {
	id := definition.id()
	existing, err := w.strategy(id)
	switch {
	case errors.Is(err, ErrStrategyMissing):
		w.edits.strategies = append(w.edits.strategies, definition)
		return nil
	case err != nil:
		return err
	case existing.equal(definition):
		return nil
	default:
		return sceneProblem(ErrStrategyConflict, id, "choose a new versioned ID")
	}
}

func (c *catalogTx) writeStrategyDefinitions(definitions []Strategy) error {
	if len(definitions) == 0 {
		return nil
	}
	if !c.hasStrategies {
		if _, err := c.Exec(strategySchema); err != nil {
			return err
		}
		c.hasStrategies = true
	}
	for _, definition := range definitions {
		body, err := json.Marshal(definition)
		if err != nil {
			return err
		}
		if _, err := c.Exec(`INSERT INTO strategy_definitions (id, body) VALUES (?, ?)`, definition.id(), string(body)); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) strategyDefinitionVersion(ref string) (string, error) {
	id := strings.TrimPrefix(ref, StrategyPrefix)
	if _, ok := builtinStrategy(id); ok {
		return id, nil
	}
	if c == nil || !c.hasStrategies {
		return "", nil
	}
	var body string
	err := c.QueryRow(`SELECT body FROM strategy_definitions WHERE id = ?`, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fingerprint(body), nil
}

func (c *catalogTx) strategyCollectionVersion() (string, error) {
	if c == nil || !c.hasStrategies {
		return "0", nil
	}
	var version string
	err := c.QueryRow(`SELECT coalesce(max(position), 0) FROM strategy_definitions`).Scan(&version)
	return version, err
}

func (c *catalogTx) selectedStrategyVersion() (string, error) {
	if c != nil && c.hasStrategyChanges {
		var revision string
		err := c.QueryRow(`SELECT revision FROM strategy_changes ORDER BY position DESC LIMIT 1`).Scan(&revision)
		if !errors.Is(err, sql.ErrNoRows) {
			return revision, err
		}
	}
	return c.authoringStrategy()
}

func validateSceneStrategy(scene Scene, strategy Strategy) error {
	if _, err := recordingJobs(scene, strategy); err != nil {
		return err
	}
	if strategy.Layout != integratedLayout {
		return nil
	}
	seen := make(map[string]bool)
	voices := []string{}
	for _, cue := range scene.Cues {
		if cue.Kind == "dialogue" && cue.Voice != "" && !seen[cue.Voice] {
			seen[cue.Voice] = true
			voices = append(voices, cue.Voice)
		}
	}
	if reason := strategy.Performance.voiceBlocker(voices); reason != "" {
		return sceneProblem(ErrInvalidStrategy, scene.Ref, reason)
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
	return Strategy{}, sceneProblem(ErrStrategyMissing, id, "choose a stored strategy version or supply its definition")
}

func (c *catalogTx) visitStrategies(add func(Strategy) error) error {
	for _, s := range builtinStrategies {
		if err := add(s); err != nil {
			return err
		}
	}
	if c == nil || !c.hasStrategies {
		return nil
	}
	rows, err := c.Query(`SELECT body FROM strategy_definitions ORDER BY position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return err
		}
		var strategy Strategy
		if err := json.Unmarshal([]byte(body), &strategy); err != nil {
			return err
		}
		if err := add(strategy); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (c *catalogTx) strategies() ([]StrategySummary, error) {
	summaries := []StrategySummary{}
	err := c.visitStrategies(func(s Strategy) error {
		summaries = append(summaries, s.StrategySummary)
		return nil
	})
	return summaries, err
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
