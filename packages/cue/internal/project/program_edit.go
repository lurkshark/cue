package project

import (
	"bytes"
	"context"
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

var (
	ErrUnresolvedProgramOverride = errors.New("a program override refers to a retired chapter")
	ErrProgramEditMissing        = errors.New("program edit was not found")
)

// ProgramPlacementError identifies invalid placements on the program timeline.
type ProgramPlacementError struct{ error }

func (e *ProgramPlacementError) Unwrap() error { return e.error }

func invalidProgramPlacement(id, detail string) error {
	return &ProgramPlacementError{InvalidPlacement(id, detail)}
}

const programEditHistorySchema = `CREATE TABLE IF NOT EXISTS program_edit_history (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	actor TEXT NOT NULL,
	reason TEXT NOT NULL,
	parent TEXT NOT NULL,
	changed_scenes TEXT NOT NULL,
	body TEXT NOT NULL
) STRICT`

type ProgramEditVersion struct {
	ID            string   `json:"id"`
	Actor         string   `json:"actor"`
	Reason        string   `json:"reason"`
	Active        bool     `json:"active"`
	Parent        string   `json:"parent"`
	ChangedScenes []string `json:"changed_scenes"`
}

type ProgramPlan struct {
	Order       []string            `json:"order"`
	GapMS       int64               `json:"gap_ms"`
	GapBeforeMS map[string]int64    `json:"gap_before_ms"`
	DryPins     map[string]string   `json:"dry_pins"`
	Transitions []programTransition `json:"transitions"`
	Placements  []programPlacement  `json:"placements"`
}

func (plan ProgramPlan) chapterGapMS(id string, first bool) int64 {
	if gap, overridden := plan.GapBeforeMS[id]; overridden {
		return gap
	}
	if first {
		return 0
	}
	return plan.GapMS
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
		gap := media.FrameAtMS(plan.chapterGapMS(chapter.id, i == 0), media.StereoRate)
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
	Anchor      *string         `json:"anchor,omitempty"`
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
			"id": &p.ID, "sound_id": &p.SoundID, "at_ms": &p.AtMS, "chapter": &p.Chapter, "anchor": &p.Anchor, "offset_ms": &p.OffsetMS,
			"trim_start_ms": &p.TrimStartMS, "trim_end_ms": &p.TrimEndMS, "fade_in_ms": &p.FadeInMS, "fade_out_ms": &p.FadeOutMS,
			"gain_db": &p.GainDB, "pan": &p.Pan, "acoustics": &p.Acoustics,
		}); err != nil {
			return plan, invalidProgramPlacement(p.ID, err.Error())
		}
		if !catalogID.MatchString(p.ID) || seen[p.ID] || !catalogID.MatchString(p.SoundID) {
			return plan, invalidProgramPlacement(p.ID, "use a unique bare placement ID and a bare sound ID")
		}
		switch {
		case p.AtMS != nil && (p.Chapter != nil || p.Anchor != nil || p.OffsetMS != nil || *p.AtMS < 0),
			p.AtMS == nil && (p.Chapter == nil || *p.Chapter == "" || p.OffsetMS == nil):
			return plan, invalidProgramPlacement(p.ID, "supply a nonnegative at_ms or a chapter with a signed offset_ms and optional anchor")
		}
		if p.Anchor != nil {
			switch *p.Anchor {
			case "start":
				p.Anchor = nil // Preserve the saved form of start-relative placements.
			case "finish":
			default:
				return plan, invalidProgramPlacement(p.ID, `use "start" or "finish" for anchor`)
			}
		}
		if p.Acoustics != nil {
			a, err := DecodeAcoustics(p.Acoustics)
			if err != nil {
				return plan, invalidProgramPlacement(p.ID, err.Error())
			}
			// Canonicalize nested dictionary key order for stable edit comparisons.
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(p.Acoustics, &fields); err != nil {
				return plan, invalidProgramPlacement(p.ID, err.Error())
			}
			if len(a.Reflections) != 0 {
				var taps []map[string]json.RawMessage
				if err := json.Unmarshal(fields["reflections"], &taps); err != nil {
					return plan, invalidProgramPlacement(p.ID, err.Error())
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
	exists, err := v.hasProgramEditHistory()
	if err != nil {
		return ProgramPlan{}, err
	}
	var body []byte
	if exists {
		err := v.tx.QueryRow(`SELECT body FROM program_edit_history ORDER BY position DESC LIMIT 1`).Scan(&body)
		if err == nil {
			return parseProgramEdit(body)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ProgramPlan{}, err
		}
	}
	// A catalog created before history kept only the currently saved plan.
	if v.tx == nil {
		return ProgramPlan{}, nil
	}
	if err := v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'program_edit')`).Scan(&exists); err != nil || !exists {
		return ProgramPlan{}, err
	}
	err = v.tx.QueryRow(`SELECT body FROM program_edit WHERE id = 1`).Scan(&body)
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

func (v *Inspection) hasProgramEditHistory() (bool, error) {
	if v.tx == nil {
		return false, nil
	}
	var exists bool
	err := v.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'program_edit_history')`).Scan(&exists)
	return exists, err
}

func (p *Project) ProgramHistory() (Identity, []ProgramEditVersion, error) {
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, nil, err
	}
	defer view.Close()
	history, err := view.ProgramHistory()
	return view.Identity, history, err
}

func (v *Inspection) ProgramHistory() ([]ProgramEditVersion, error) {
	history := []ProgramEditVersion{}
	exists, err := v.hasProgramEditHistory()
	if err != nil || !exists {
		return history, err
	}
	rows, err := v.tx.Query(`SELECT id, actor, reason, parent, changed_scenes,
		position = (SELECT max(position) FROM program_edit_history)
		FROM program_edit_history ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var version ProgramEditVersion
		var scenes []byte
		if err := rows.Scan(&version.ID, &version.Actor, &version.Reason, &version.Parent, &scenes, &version.Active); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(scenes, &version.ChangedScenes); err != nil {
			return nil, err
		}
		history = append(history, version)
	}
	return history, rows.Err()
}

type programChapterOverrides struct {
	GapBeforeMS map[string]int64    `json:"gap_before_ms"`
	DryPins     map[string]string   `json:"dry_pins"`
	Transitions []programTransition `json:"transitions"`
	Placements  []programPlacement  `json:"placements"`
}

func (v *Inspection) ProgramEditAt(id string, chapter *string) (any, error) {
	missing := sceneProblem(ErrProgramEditMissing, id, "choose a saved edit from cue history program")
	exists, err := v.hasProgramEditHistory()
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, missing
	}
	var body []byte
	err = v.tx.QueryRow(`SELECT body FROM program_edit_history WHERE id = ?`, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	plan, err := parseProgramEdit(body)
	if err != nil || chapter == nil {
		return plan, err
	}
	if !slices.Contains(plan.Order, *chapter) {
		return nil, sceneProblem(ErrSceneMissing, *chapter, "use a bare chapter ID from the saved program's order")
	}
	overrides := programChapterOverrides{
		GapBeforeMS: map[string]int64{}, DryPins: map[string]string{},
		Transitions: []programTransition{}, Placements: []programPlacement{},
	}
	if gap, ok := plan.GapBeforeMS[*chapter]; ok {
		overrides.GapBeforeMS[*chapter] = gap
	}
	if pin, ok := plan.DryPins[*chapter]; ok {
		overrides.DryPins[*chapter] = pin
	}
	for _, t := range plan.Transitions {
		if t.To == *chapter {
			overrides.Transitions = append(overrides.Transitions, t)
		}
	}
	for _, p := range plan.Placements {
		if p.anchorChapter() == *chapter {
			overrides.Placements = append(overrides.Placements, p)
		}
	}
	return overrides, nil
}

func (w *WorkingCopy) writeProgramEdit(tx *catalogTx, receipt RunReceipt) error {
	if !w.HasProgramChanges() {
		return nil
	}
	live := &Inspection{tx: tx}
	before, err := live.ProgramEdit()
	if err != nil {
		return err
	}
	body, err := json.Marshal(w.edits.program)
	if err != nil {
		return err
	}
	scenes, err := json.Marshal(w.programChangedScenes(before, *w.edits.program))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(programEditHistorySchema); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO program_edit_history (id, actor, reason, parent, changed_scenes, body)
		VALUES (?, ?, ?, coalesce((SELECT id FROM program_edit_history ORDER BY position DESC LIMIT 1), ''), ?, ?)`,
		receipt.ID, receipt.Actor, receipt.Reason, string(scenes), string(body))
	return err
}

func (w *WorkingCopy) programChangedScenes(before, after ProgramPlan) []string {
	repair := w.edits.programRepair
	oldPlacements := before.chapterPlacements()
	newPlacements := after.chapterPlacements()
	previousOrder := make(map[string]int, len(before.Order))
	for i, id := range before.Order {
		previousOrder[id] = i
	}
	changed := []string{}
	for i, id := range after.Order {
		ref := ScenePrefix + id
		priorIndex, present := previousOrder[id]
		delete(previousOrder, id)
		oldGap, hadGap := before.GapBeforeMS[id]
		newGap, hasGap := after.GapBeforeMS[id]
		old := repair.before.chapters[ref].timing
		next := repair.after.chapters[ref].timing
		_, performanceChanged := w.edits.performance[id]
		_, mixChanged := w.edits.placements[id]
		if !present || i != priorIndex || hadGap != hasGap || oldGap != newGap ||
			before.DryPins[id] != after.DryPins[id] || old.SceneRevision != next.SceneRevision ||
			old.StartFrame != next.StartFrame || old.EndFrame != next.EndFrame || performanceChanged || mixChanged ||
			!reflect.DeepEqual(oldPlacements[id], newPlacements[id]) ||
			overlapsPlacement(ReviewSpan{old.StartFrame, old.EndFrame}, repair.changes) ||
			overlapsPlacement(ReviewSpan{next.StartFrame, next.EndFrame}, repair.changes) {
			changed = append(changed, ref)
		}
	}
	for _, id := range before.Order {
		if _, removed := previousOrder[id]; removed {
			changed = append(changed, ScenePrefix+id)
		}
	}
	return changed
}

func (p ProgramPlan) chapterPlacements() map[string][]programPlacement {
	placements := make(map[string][]programPlacement)
	for _, placement := range p.Placements {
		if chapter := placement.anchorChapter(); chapter != "" {
			placements[chapter] = append(placements[chapter], placement)
		}
	}
	return placements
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
			return Placement{}, invalidProgramPlacement(p.ID, err.Error())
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
	resolved, err := resolvePlacementSound(item, sound, p.SoundID)
	if errors.Is(err, ErrInvalidPlacement) {
		return Placement{}, &ProgramPlacementError{err}
	}
	return resolved, err
}

func (v *Inspection) unresolvedProgramOverrides() ([]unresolvedProgramOverride, error) {
	plan, err := v.savedProgramEdit()
	if err != nil {
		return nil, err
	}
	return v.programOrphans(plan)
}
