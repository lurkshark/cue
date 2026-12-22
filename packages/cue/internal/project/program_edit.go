package project

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrUnresolvedProgramOverride = errors.New("a program override refers to a retired chapter")

const programEditSchema = `CREATE TABLE IF NOT EXISTS program_edit (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	body TEXT NOT NULL
) STRICT`

type ProgramPlan struct {
	Order       []string            `json:"order"`
	GapMS       int64               `json:"gap_ms"`
	GapBeforeMS map[string]int64    `json:"gap_before_ms"`
	DryPins     map[string]string   `json:"dry_pins"`
	Transitions []programTransition `json:"transitions"`
	Placements  []programPlacement  `json:"placements"`
}

func ReadProgramPlan(path string) (ProgramPlan, error) {
	body, err := readRegularFile(path)
	if err != nil {
		return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
	}
	if !utf8.Valid(body) {
		return ProgramPlan{}, InvalidProgramPlan(path, "use a UTF-8 JSON plan")
	}
	var plan ProgramPlan
	var overrides json.RawMessage
	if err := decodeMixFields(body, map[string]any{"gap_ms": &plan.GapMS, "gap_before_ms": &overrides}); err != nil {
		return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
	}
	if overrides != nil {
		plan.GapBeforeMS = make(map[string]int64)
		err := visitMixFields(overrides, func(id string, raw json.RawMessage) error {
			var gap int64
			_, repeated := plan.GapBeforeMS[id]
			if repeated || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &gap) != nil {
				return fmt.Errorf("supply one whole millisecond gap for scene %q", id)
			}
			plan.GapBeforeMS[id] = gap
			return nil
		})
		if err != nil {
			return ProgramPlan{}, InvalidProgramPlan(path, err.Error())
		}
	}
	return plan, nil
}

func InvalidProgramPlan(subject, detail string) error {
	return sceneProblem(ErrInvalidProgramPlan, subject, detail)
}

func (v *Inspection) programScenes(plan ProgramPlan) ([]programScene, error) {
	if plan.GapMS < 0 {
		return nil, InvalidProgramPlan("program", "gap_ms must be nonnegative")
	}
	scenes, err := v.Scenes()
	if err != nil {
		return nil, err
	}
	chapters := make([]programScene, 0, len(scenes))
	index := make(map[string]int, len(scenes))
	for _, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		index[id] = len(chapters)
		chapters = append(chapters, programScene{scene: scene, id: id})
	}
	if plan.Order != nil {
		ordered := make([]programScene, 0, len(scenes))
		seen := make(map[string]bool, len(scenes))
		for _, id := range plan.Order {
			i, ok := index[id]
			if !ok || seen[id] {
				return nil, InvalidProgramPlan(id, "list each active chapter exactly once")
			}
			seen[id] = true
			ordered = append(ordered, chapters[i])
		}
		for _, chapter := range chapters {
			if !seen[chapter.id] {
				return nil, InvalidProgramPlan(chapter.id, "include this active chapter in order")
			}
		}
		chapters = ordered
		for i, chapter := range chapters {
			index[chapter.id] = i
		}
		orphans, err := v.programOrphans(plan)
		if err != nil {
			return nil, err
		}
		if len(orphans) != 0 {
			first := orphans[0]
			subject := first.Placement
			if subject == "" {
				subject = strings.TrimPrefix(first.Scene, ScenePrefix)
			}
			return nil, sceneProblem(ErrUnresolvedProgramOverride, subject, first.Reason)
		}
	}
	requirePin := func(id string) error {
		if plan.DryPins[id] == "" {
			return InvalidProgramPlan(id, "supply the current chapter dry_digest in dry_pins")
		}
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(plan.GapBeforeMS)) {
		if !catalogID.MatchString(id) {
			if plan.Order != nil {
				return nil, InvalidProgramPlan(id, "use a bare active chapter ID")
			}
			return nil, sceneProblem(ErrSceneMissing, id, "use a bare scene ID from this project")
		}
		if _, ok := index[id]; !ok {
			if plan.Order != nil {
				return nil, InvalidProgramPlan(id, "use a bare active chapter ID")
			}
			if _, err := v.Scene(id); err != nil {
				if errors.Is(err, ErrSceneMissing) {
					return nil, sceneProblem(ErrSceneMissing, id, "use a bare scene ID from this project")
				}
				return nil, err
			}
		}
		if plan.GapBeforeMS[id] < 0 {
			return nil, InvalidProgramPlan(id, "the gap override must be nonnegative")
		}
		if plan.Order != nil {
			if err := requirePin(id); err != nil {
				return nil, err
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(plan.DryPins)) {
		if _, ok := index[id]; !ok {
			return nil, InvalidProgramPlan(id, "pin only active chapters")
		}
	}
	for _, t := range plan.Transitions {
		from, fromOK := index[t.From]
		to, toOK := index[t.To]
		if !fromOK {
			return nil, InvalidProgramPlan(t.From, "use an active outgoing chapter")
		}
		if !toOK || to != from+1 || chapters[to].overlap != 0 || t.OverlapMS <= 0 {
			return nil, InvalidProgramPlan(t.To, "supply one positive overlap between adjacent chapters in program order")
		}
		if plan.GapBeforeMS[t.To] > 0 {
			return nil, InvalidProgramPlan(t.To, "an explicit gap and an overlap cannot share a join")
		}
		for _, id := range []string{t.From, t.To} {
			if err := requirePin(id); err != nil {
				return nil, err
			}
		}
		chapters[to].overlap = media.FrameAtMS(t.OverlapMS, media.StereoRate)
	}
	for _, p := range plan.Placements {
		if p.Chapter != nil {
			if _, ok := index[*p.Chapter]; !ok {
				return nil, InvalidProgramPlan(*p.Chapter, "anchor the placement to an active chapter")
			}
			if err := requirePin(*p.Chapter); err != nil {
				return nil, err
			}
		}
	}
	var gapFrames int64
	for i, chapter := range chapters {
		if chapter.overlap != 0 {
			continue
		}
		ms, overridden := plan.GapBeforeMS[chapter.id]
		if !overridden && i != 0 {
			ms = plan.GapMS
		}
		gap := media.FrameAtMS(ms, media.StereoRate)
		gapFrames, err = advanceProgram(gapFrames, gap)
		if err != nil {
			return nil, err
		}
		chapters[i].gap = gap
	}
	return chapters, nil
}

func (v *Inspection) activeProgramPlan(explicit *ProgramPlan) (ProgramPlan, error) {
	if explicit != nil {
		return *explicit, nil
	}
	if v.edits != nil && v.edits.program != nil {
		return *v.edits.program, nil
	}
	plan, err := v.ProgramEdit()
	if err != nil {
		return plan, err
	}
	// Unused pins for retired chapters do not anchor any material. Keep
	// them editable so a restoration can use the same saved binding.
	plan.DryPins = maps.Clone(plan.DryPins)
	for id := range plan.DryPins {
		if !slices.Contains(plan.Order, id) {
			delete(plan.DryPins, id)
		}
	}
	return plan, nil
}

type programTransition struct {
	From      string `json:"from"`
	To        string `json:"to"`
	OverlapMS int64  `json:"overlap_ms"`
}

type programPlacement struct {
	ID          string          `json:"id"`
	SoundID     string          `json:"sound_id"`
	AtMS        *int64          `json:"at_ms,omitempty"`
	Chapter     *string         `json:"chapter,omitempty"`
	OffsetMS    *int64          `json:"offset_ms,omitempty"`
	TrimStartMS int64           `json:"trim_start_ms,omitempty"`
	TrimEndMS   int64           `json:"trim_end_ms,omitempty"`
	FadeInMS    int64           `json:"fade_in_ms,omitempty"`
	FadeOutMS   int64           `json:"fade_out_ms,omitempty"`
	GainDB      float64         `json:"gain_db,omitempty"`
	Pan         float64         `json:"pan,omitempty"`
	Acoustics   json.RawMessage `json:"acoustics,omitempty"`
}

type unresolvedProgramOverride struct {
	Scene     string `json:"scene"`
	Reason    string `json:"reason"`
	Placement string `json:"placement,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

func (p programPlacement) anchorChapter() string {
	if p.Chapter == nil {
		return ""
	}
	return *p.Chapter
}

func parseProgramEdit(body []byte) (ProgramPlan, error) {
	plan := emptyProgramEdit()
	var gaps, pins json.RawMessage
	var transitions, placements []json.RawMessage
	var order []string
	if err := decodeMixFields(body, map[string]any{
		"order": &order, "gap_ms": &plan.GapMS, "gap_before_ms": &gaps, "dry_pins": &pins,
		"transitions": &transitions, "placements": &placements,
	}); err != nil {
		return plan, InvalidProgramPlan("program", err.Error())
	}
	if order == nil {
		return plan, InvalidProgramPlan("program", "supply the active chapter IDs in order")
	}
	plan.Order = order
	if gaps != nil {
		if err := readProgramMap(gaps, plan.GapBeforeMS); err != nil {
			return plan, err
		}
	}
	if pins != nil {
		if err := readProgramMap(pins, plan.DryPins); err != nil {
			return plan, err
		}
	}
	for _, raw := range transitions {
		var t programTransition
		_ = json.Unmarshal(raw, &t)
		if err := decodeMixFields(raw, map[string]any{"from": &t.From, "to": &t.To, "overlap_ms": &t.OverlapMS}); err != nil {
			return plan, InvalidProgramPlan(t.To, err.Error())
		}
		plan.Transitions = append(plan.Transitions, t)
	}
	seen := make(map[string]bool)
	for _, raw := range placements {
		var p programPlacement
		_ = json.Unmarshal(raw, &p)
		if err := decodeMixFields(raw, map[string]any{
			"id": &p.ID, "sound_id": &p.SoundID, "at_ms": &p.AtMS, "chapter": &p.Chapter, "offset_ms": &p.OffsetMS,
			"trim_start_ms": &p.TrimStartMS, "trim_end_ms": &p.TrimEndMS, "fade_in_ms": &p.FadeInMS, "fade_out_ms": &p.FadeOutMS,
			"gain_db": &p.GainDB, "pan": &p.Pan, "acoustics": &p.Acoustics,
		}); err != nil {
			return plan, InvalidPlacement(p.ID, err.Error())
		}
		if !catalogID.MatchString(p.ID) || seen[p.ID] || !catalogID.MatchString(p.SoundID) {
			return plan, InvalidPlacement(p.ID, "use a unique bare placement ID and a bare sound ID")
		}
		switch {
		case p.AtMS != nil && (p.Chapter != nil || p.OffsetMS != nil || *p.AtMS < 0),
			p.AtMS == nil && (p.Chapter == nil || *p.Chapter == "" || p.OffsetMS == nil):
			return plan, InvalidPlacement(p.ID, "supply a nonnegative at_ms or a chapter with a signed offset_ms")
		}
		if p.Acoustics != nil {
			a, err := DecodeAcoustics(p.Acoustics)
			if err != nil {
				return plan, InvalidPlacement(p.ID, err.Error())
			}
			// Canonicalize nested dictionary key order for stable edit comparisons.
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(p.Acoustics, &fields); err != nil {
				return plan, InvalidPlacement(p.ID, err.Error())
			}
			if len(a.Reflections) != 0 {
				var taps []map[string]json.RawMessage
				if err := json.Unmarshal(fields["reflections"], &taps); err != nil {
					return plan, InvalidPlacement(p.ID, err.Error())
				}
				fields["reflections"], err = json.Marshal(taps)
				if err != nil {
					return plan, err
				}
			}
			p.Acoustics, err = json.Marshal(fields)
			if err != nil {
				return plan, err
			}
		}
		seen[p.ID] = true
		plan.Placements = append(plan.Placements, p)
	}
	return plan, nil
}

func readProgramMap[T int64 | string](body []byte, entries map[string]T) error {
	return visitMixFields(body, func(id string, raw json.RawMessage) error {
		var value T
		if _, repeated := entries[id]; repeated || string(raw) == "null" || json.Unmarshal(raw, &value) != nil {
			return InvalidProgramPlan(id, "supply one valid value for this chapter")
		}
		entries[id] = value
		return nil
	})
}

func emptyProgramEdit() ProgramPlan {
	return ProgramPlan{Order: []string{}, GapBeforeMS: map[string]int64{}, DryPins: map[string]string{},
		Transitions: []programTransition{}, Placements: []programPlacement{}}
}

func (v *Inspection) savedProgramEdit() (ProgramPlan, error) {
	if v.edits != nil && v.edits.program != nil {
		return *v.edits.program, nil
	}
	if v.tx == nil {
		return ProgramPlan{}, nil
	}
	var exists bool
	if err := v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'program_edit')`).Scan(&exists); err != nil || !exists {
		return ProgramPlan{}, err
	}
	var body []byte
	err := v.tx.QueryRow(`SELECT body FROM program_edit WHERE id = 1`).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return ProgramPlan{}, nil
	}
	if err != nil {
		return ProgramPlan{}, err
	}
	return parseProgramEdit(body)
}

func (v *Inspection) ProgramEdit() (ProgramPlan, error) {
	plan, err := v.savedProgramEdit()
	if err != nil {
		return plan, err
	}
	active, err := v.Scenes()
	if err != nil {
		return plan, err
	}
	if plan.Order == nil {
		plan = emptyProgramEdit()
	}
	// Keep the saved relative order of surviving chapters. Newly active
	// chapters follow in source order until a director supplies their order.
	roster := make(map[string]bool, len(active))
	for _, scene := range active {
		roster[strings.TrimPrefix(scene.Ref, ScenePrefix)] = true
	}
	order := make([]string, 0, len(active))
	for _, id := range plan.Order {
		if roster[id] {
			order = append(order, id)
			delete(roster, id)
		}
	}
	for _, scene := range active {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		if roster[id] {
			order = append(order, id)
		}
	}
	plan.Order = order
	return plan, nil
}

func (w *WorkingCopy) SetProgramEdit(body []byte) error {
	plan, err := parseProgramEdit(body)
	if err != nil {
		return err
	}
	if _, err := w.programScenes(plan); err != nil {
		return err
	}
	original, err := w.base.ProgramEdit()
	if err != nil {
		return err
	}
	w.edits.program = nil
	if !reflect.DeepEqual(original, plan) {
		w.edits.program = &plan
	}
	return nil
}

func (w *WorkingCopy) HasProgramChanges() bool { return w.edits.program != nil }

func (w *WorkingCopy) writeProgramEdit(tx *catalogTx) error {
	if !w.HasProgramChanges() {
		return nil
	}
	body, err := json.Marshal(w.edits.program)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(programEditSchema); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO program_edit (id, body) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET body = excluded.body`, string(body))
	return err
}

func (v *Inspection) programOrphans(plan ProgramPlan) ([]unresolvedProgramOverride, error) {
	var orphans []unresolvedProgramOverride
	record := func(id string, item unresolvedProgramOverride) error {
		scene, err := v.Scene(id)
		if errors.Is(err, ErrSceneMissing) {
			return nil // The ordinary plan validator reports unknown chapters.
		}
		if err == nil && scene.Retired {
			item.Scene, item.Reason = scene.Ref, "the chapter is retired. Remove or remap the override."
			orphans = append(orphans, item)
		}
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(plan.GapBeforeMS)) {
		if err := record(id, unresolvedProgramOverride{}); err != nil {
			return nil, err
		}
	}
	for _, t := range plan.Transitions {
		item := unresolvedProgramOverride{From: ScenePrefix + t.From, To: ScenePrefix + t.To}
		for _, id := range []string{t.From, t.To} {
			if err := record(id, item); err != nil {
				return nil, err
			}
		}
	}
	for _, p := range plan.Placements {
		if p.Chapter != nil {
			if err := record(*p.Chapter, unresolvedProgramOverride{Placement: p.ID}); err != nil {
				return nil, err
			}
		}
	}
	return orphans, nil
}

func (p programPlacement) resolve(v *Inspection, start int64) (Placement, error) {
	sound, err := v.Sound(p.SoundID)
	if err != nil {
		return Placement{}, err
	}
	var acoustics media.Acoustics
	if p.Acoustics != nil {
		acoustics, err = DecodeAcoustics(p.Acoustics)
		if err != nil {
			return Placement{}, InvalidPlacement(p.ID, err.Error())
		}
	}
	anchor := "timeline"
	if p.Chapter != nil {
		anchor = "chapter"
	}
	item := Placement{
		PlacementInfo: PlacementInfo{ID: p.ID, StartFrame: start, Anchor: anchor},
		TrimStartMS:   p.TrimStartMS, TrimEndMS: p.TrimEndMS,
		Treatment: media.Treatment{FadeInMS: p.FadeInMS, FadeOutMS: p.FadeOutMS, GainDB: p.GainDB, Pan: p.Pan, Acoustics: acoustics},
	}
	return resolvePlacementSound(item, sound, p.SoundID)
}

func (v *Inspection) unresolvedProgramOverrides() ([]unresolvedProgramOverride, error) {
	plan, err := v.savedProgramEdit()
	if err != nil {
		return nil, err
	}
	return v.programOrphans(plan)
}
