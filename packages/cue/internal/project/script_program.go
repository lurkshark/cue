package project

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

const programDependency = "program"

type scriptProgramPlan struct {
	DefaultGap int64
	Gaps       map[string]int64
	Joins      map[string]int64
	Placements []ScriptProgramPlacement
	Delivery   *MasterProfile `json:",omitempty"`
}

type ScriptProgramPosition struct {
	AtMS     *int64
	Scene    string
	After    bool
	OffsetMS int64
}

type ScriptProgramPlacement struct {
	ID, Sound, Pin         string
	Position               ScriptProgramPosition
	Input                  savedRecipe
	GainDB, Pan, DuckDB    float64
	FadeInMS, FadeOutMS    int64
	ReplaceMS, CrossfadeMS int64
	NormalizePeak          *float64
	UntilMS                *int64
	UntilEnd               bool
}

type ProgramPlacementView struct {
	ScriptProgramPlacement
	StartFrame, DirectEndFrame, EndFrame int64
	UnresolvedReason                     string
	HasTiming                            bool
}

type ScriptProgramScene struct {
	ID, Title            string
	StartFrame, EndFrame int64
	Mix                  scriptMixRecord
	Revision             string `json:",omitempty"`
	Draft                bool   `json:",omitempty"`
}

type ScriptProgram struct {
	Plan       scriptProgramPlan
	Scenes     []ScriptProgramScene
	Placements []ProgramPlacementView
	Frames     int64
	Revision   string `json:"-"`
	committed  bool
}

func programSceneID(id string) string { return strings.TrimPrefix(id, ScenePrefix) }
func joinKey(a, b string) string      { return a + ":" + b }

func (p ScriptProgram) Scene(id string) (ScriptProgramScene, error) {
	id = programSceneID(id)
	for _, s := range p.Scenes {
		if s.ID == id {
			return s, nil
		}
	}
	return ScriptProgramScene{}, sceneProblem(ErrSceneMissing, ScenePrefix+id, "choose a scene in this program")
}

func (p ScriptProgram) Placement(id string) (ProgramPlacementView, error) {
	for _, item := range p.Placements {
		if item.ID == id {
			return item, nil
		}
	}
	return ProgramPlacementView{}, InvalidPlacement(id, "use program.placements to list available placement IDs")
}

func (v *Inspection) scriptProgramPlan() (scriptProgramPlan, error) {
	if v.edits != nil && v.edits.scriptProgram != nil {
		return *v.edits.scriptProgram, nil
	}
	return v.tx.currentScriptProgramPlan()
}

func (r *ChangeRun) Program(base bool) (ScriptProgram, error) {
	if err := r.observe(programDependency); err != nil {
		return ScriptProgram{}, err
	}
	scenes, err := r.Scenes(base, true)
	if err != nil {
		return ScriptProgram{}, err
	}
	plan, err := r.view(base).scriptProgramPlan()
	if err != nil {
		return ScriptProgram{}, err
	}
	p := ScriptProgram{Plan: plan, Revision: r.base.Revision, committed: base}
	for _, scene := range scenes {
		id := programSceneID(scene.Ref)
		record, err := r.soundRecord(id, base)
		if err != nil {
			return p, err
		}
		p.Scenes = append(p.Scenes, ScriptProgramScene{ID: id, Title: scene.Title, Mix: record, Revision: scene.Revision, Draft: scene.Draft})
	}
	if !base {
		p.committed, err = r.programIsCommitted(p)
		if err != nil {
			return p, err
		}
	}
	if err := p.layout(); err != nil {
		return p, err
	}
	if p.committed {
		revision, err := r.base.tx.scriptProgramVersion()
		if err != nil {
			return p, err
		}
		if revision != "" && revision != p.Revision {
			prior, err := r.base.tx.scriptProgramAt(revision)
			if err != nil {
				return p, err
			}
			if prior.source().Digest == p.source().Digest {
				p.Revision = revision
			}
		}
	}
	return p, nil
}

func (r *ChangeRun) programIsCommitted(p ScriptProgram) (bool, error) {
	if r.work.edits.scriptProgram != nil || r.work.edits.scriptSceneOrder != nil ||
		len(r.work.edits.membership)+len(r.work.edits.newScenes) != 0 {
		return false, nil
	}
	for _, s := range p.Scenes {
		staged, err := r.sceneAudioStaged(s.ID)
		if err != nil || staged {
			return false, err
		}
	}
	return true, nil
}

func (p *ScriptProgram) layout() error {
	p.Frames = 0
	p.Placements = nil
	var available int64
	for i := range p.Scenes {
		scene := &p.Scenes[i]
		gap := p.Plan.DefaultGap
		if i == 0 {
			gap = 0
		}
		if n, ok := p.Plan.Gaps[scene.ID]; ok {
			gap = n
		}
		overlap := p.overlap(i)
		if overlap != 0 {
			if p.Plan.Gaps[scene.ID] > 0 {
				return InvalidProgramPlan(scene.ID, "an explicit gap and an overlap cannot share a join")
			}
			if available < overlap || scene.Mix.Frames < overlap {
				return InvalidProgramPlan(scene.ID, "the overlap must fit both adjacent recordings")
			}
			gap = 0
		}
		start, err := advanceProgram(p.Frames, gap*mixFramesPerMS)
		if err != nil {
			return err
		}
		scene.StartFrame = start - overlap
		scene.EndFrame, err = advanceProgram(scene.StartFrame, scene.Mix.Frames)
		if err != nil {
			return err
		}
		p.Frames, available = scene.EndFrame, scene.Mix.Frames-overlap
	}
	for _, item := range p.Plan.Placements {
		view, err := p.locate(item)
		if err != nil {
			return err
		}
		p.Placements = append(p.Placements, view)
		p.Frames = max(p.Frames, view.EndFrame)
	}
	return nil
}

func (p ScriptProgram) overlap(i int) int64 {
	if i <= 0 || i >= len(p.Scenes) {
		return 0
	}
	return p.Plan.Joins[joinKey(p.Scenes[i-1].ID, p.Scenes[i].ID)] * mixFramesPerMS
}

func (s ScriptProgramScene) timingPin() string {
	return fingerprint(s.Mix.Dry, s.Mix.Settings)
}

func (p ScriptProgram) locate(item ScriptProgramPlacement) (ProgramPlacementView, error) {
	view := ProgramPlacementView{ScriptProgramPlacement: item}
	pos := item.Position
	var anchor int64
	if pos.AtMS != nil {
		anchor = *pos.AtMS * mixFramesPerMS
	} else {
		s, err := p.Scene(pos.Scene)
		if err != nil {
			view.UnresolvedReason = "The anchor scene is retired. Move or remove this placement."
			return view, nil
		}
		if len(s.Mix.Dry) == 0 {
			view.UnresolvedReason = "Select a recording for the anchor scene " + s.ID + "."
			return view, nil
		}
		anchor = s.StartFrame
		if pos.After {
			anchor = s.EndFrame
		}
		if item.Pin != s.timingPin() {
			view.UnresolvedReason = dryTimingReason
		}
	}
	offset := pos.OffsetMS * mixFramesPerMS
	if offset > 0 && anchor > math.MaxInt64-offset {
		return view, InvalidProgramPlan(item.ID, "position is outside the program clock")
	}
	view.StartFrame = anchor + offset
	if view.StartFrame < 0 {
		return view, InvalidProgramPlan(item.ID, "position starts before the program")
	}
	if len(item.Input) == 0 {
		return view, InvalidPlacement(item.ID, "use stored audio")
	}
	top := item.Input[len(item.Input)-1]
	direct, tail := top.Frames, int64(0)
	if top.Operation == "reflections" && len(top.Inputs) > 0 {
		direct = item.Input[top.Inputs[0]].Frames
		tail = top.Frames - direct
	}
	if item.UntilEnd {
		direct = p.chapterEnd() - view.StartFrame
	} else if item.UntilMS != nil {
		if !programMilliseconds(*item.UntilMS) {
			return view, InvalidPlacement(item.ID, "choose an end within the program clock")
		}
		direct = *item.UntilMS*mixFramesPerMS - view.StartFrame
	}
	var err error
	view.DirectEndFrame, err = advanceProgram(view.StartFrame, direct)
	if err != nil || direct <= 0 {
		return view, InvalidPlacement(item.ID, "place a nonempty sound within the program clock")
	}
	view.EndFrame, err = advanceProgram(view.DirectEndFrame, tail)
	if err != nil {
		return view, err
	}
	view.HasTiming = true
	return view, nil
}

func programMilliseconds(ms int64) bool { return ms >= 0 && ms <= math.MaxInt64/mixFramesPerMS/4 }

func (r *ChangeRun) SetProgramOrder(ids []string, issue string) error {
	if err := r.observe("scenes"); err != nil {
		return err
	}
	all, err := r.work.programSceneRoster()
	if err != nil {
		return err
	}
	active := make(map[string]bool, len(all))
	for _, scene := range all {
		if !scene.Retired {
			active[programSceneID(scene.Ref)] = true
		}
	}
	order := make([]string, 0, len(all))
	for _, id := range ids {
		id = programSceneID(id)
		if !active[id] {
			return InvalidProgramPlan(id, "list each active scene exactly once")
		}
		delete(active, id)
		order = append(order, id)
	}
	if len(active) != 0 {
		return InvalidProgramPlan(slices.Sorted(maps.Keys(active))[0], "include every active scene in the order")
	}
	activeOrder := slices.Clone(order)
	for i, scene := range all {
		if scene.Retired {
			order = slices.Insert(order, i, programSceneID(scene.Ref))
		}
	}
	if slices.EqualFunc(order, all, func(id string, scene InspectionScene) bool { return id == programSceneID(scene.Ref) }) {
		return nil
	}
	before, err := r.Program(false)
	if err != nil {
		return err
	}
	if err := validateProgramJoins(before.Plan, activeOrder); err != nil {
		return err
	}
	r.work.edits.scriptSceneOrder = order
	after, err := r.Program(false)
	if err != nil {
		return err
	}
	plain := *r.work.Inspection
	edits := *plain.edits
	edits.scriptSceneOrder = nil
	plain.edits = &edits
	original, err := plain.programSceneRoster()
	if err != nil {
		return err
	}
	if slices.EqualFunc(order, original, func(id string, scene InspectionScene) bool { return id == programSceneID(scene.Ref) }) {
		r.work.edits.scriptSceneOrder = nil
	}
	r.noteProgramOperation(before, after, issue)
	return nil
}

func validateProgramJoins(plan scriptProgramPlan, order []string) error {
	if len(plan.Joins) == 0 {
		return nil
	}
	positions := make(map[string]int, len(order))
	for i, id := range order {
		positions[id] = i
	}
	for _, key := range slices.Sorted(maps.Keys(plan.Joins)) {
		a, b, _ := strings.Cut(key, ":")
		first, hasFirst := positions[a]
		second, hasSecond := positions[b]
		if hasFirst && hasSecond && second != first+1 {
			return splitProgramOverlap(a, b)
		}
	}
	return nil
}

func splitProgramOverlap(a, b string) error {
	return InvalidProgramPlan(b, fmt.Sprintf("scenes %q and %q overlap. Run program.clear_join(%q, %q) first", a, b, a, b))
}

func (p ScriptProgram) checkNeighbors(a, b string) error {
	if _, err := p.Scene(a); err != nil {
		return err
	}
	if _, err := p.Scene(b); err != nil {
		return err
	}
	for i := 1; i < len(p.Scenes); i++ {
		if p.Scenes[i-1].ID == a && p.Scenes[i].ID == b {
			return nil
		}
	}
	return InvalidProgramPlan(b, "choose two adjacent scenes in program order after "+a)
}

func (r *ChangeRun) changeProgram(issue string, edit func(ScriptProgram, *scriptProgramPlan) error) error {
	return r.changeProgramPlan(issue, true, edit)
}

func (r *ChangeRun) changeProgramPlan(issue string, checkJoins bool, edit func(ScriptProgram, *scriptProgramPlan) error) error {
	before, err := r.Program(false)
	if err != nil {
		return err
	}
	plan := before.Plan
	plan.Gaps, plan.Joins, plan.Placements = maps.Clone(plan.Gaps), maps.Clone(plan.Joins), slices.Clone(plan.Placements)
	if plan.Gaps == nil {
		plan.Gaps = make(map[string]int64)
	}
	if plan.Joins == nil {
		plan.Joins = make(map[string]int64)
	}
	if err := edit(before, &plan); err != nil {
		return err
	}
	if equalProgramPlans(before.Plan, plan) {
		return nil
	}
	after := before
	after.Plan, after.Scenes = plan, slices.Clone(before.Scenes)
	if err := after.layout(); err != nil {
		return err
	}
	if checkJoins {
		if err := validateProgramJoins(after.Plan, programIDs(after)); err != nil {
			return err
		}
	}
	committed, err := r.base.tx.currentScriptProgramPlan()
	if err != nil {
		return err
	}
	r.work.edits.scriptProgram = &plan
	if equalProgramPlans(committed, plan) {
		r.work.edits.scriptProgram = nil
	}
	r.noteProgramOperation(before, after, issue)
	return nil
}

func equalProgramPlans(a, b scriptProgramPlan) bool {
	return a.DefaultGap == b.DefaultGap && maps.Equal(a.Gaps, b.Gaps) && maps.Equal(a.Joins, b.Joins) &&
		reflect.DeepEqual(a.Delivery, b.Delivery) &&
		slices.EqualFunc(a.Placements, b.Placements, func(a, b ScriptProgramPlacement) bool { return reflect.DeepEqual(a, b) })
}

func (r *ChangeRun) SetProgramGap(scene string, ms int64, issue string) error {
	if !programMilliseconds(ms) {
		return InvalidProgramPlan(scene, "use a nonnegative gap within the program clock")
	}
	return r.changeProgram(issue, func(p ScriptProgram, plan *scriptProgramPlan) error {
		if scene == "" {
			plan.DefaultGap = ms
			return nil
		}
		id := programSceneID(scene)
		if _, err := p.Scene(id); err != nil {
			return err
		}
		plan.Gaps[id] = ms
		return nil
	})
}

func (r *ChangeRun) SetProgramJoin(first, second string, ms int64, clear bool, issue string) error {
	a, b := programSceneID(first), programSceneID(second)
	if clear {
		return r.changeProgramPlan(issue, false, func(_ ScriptProgram, plan *scriptProgramPlan) error {
			delete(plan.Joins, joinKey(a, b))
			if _, ok := plan.Gaps[b]; ok && a != b {
				if _, err := r.work.Scene(a); err != nil {
					if errors.Is(err, ErrSceneMissing) {
						return nil
					}
					return err
				}
				delete(plan.Gaps, b)
			}
			return nil
		})
	}
	return r.changeProgram(issue, func(p ScriptProgram, plan *scriptProgramPlan) error {
		if err := p.checkNeighbors(a, b); err != nil {
			return err
		}
		if ms <= 0 || !programMilliseconds(ms) {
			return InvalidProgramPlan(b, "use a positive overlap")
		}
		for _, id := range []string{a, b} {
			s, _ := p.Scene(id)
			if len(s.Mix.Dry) == 0 {
				return sceneProblem(ErrTakeMissing, ScenePrefix+id, "select a recording before overlapping this scene")
			}
			if ms*mixFramesPerMS > s.Mix.Frames {
				return InvalidProgramPlan(id, "the overlap is longer than the recording")
			}
		}
		plan.Joins[joinKey(a, b)] = ms
		return nil
	})
}

func (r *ChangeRun) ChangeProgramPlacement(id, operation, issue string, audio ScriptAudio, position *ScriptProgramPosition, update ScriptProgramPlacement) error {
	return r.changeProgram(issue, func(p ScriptProgram, plan *scriptProgramPlan) error {
		idx := slices.IndexFunc(plan.Placements, func(item ScriptProgramPlacement) bool { return item.ID == id })
		if operation == "add" {
			if idx >= 0 || !catalogID.MatchString(id) {
				return InvalidPlacement(id, "choose a unique bare placement ID")
			}
			plan.Placements = append(plan.Placements, update)
			idx = len(plan.Placements) - 1
		} else if idx < 0 {
			return InvalidPlacement(id, "use program.placements to list available placement IDs")
		}
		if operation == "add" || operation == "audio" {
			if audio.Recipe == nil {
				return InvalidPlacement(id, "place audio derived from retained sources")
			}
			var err error
			update.Input, err = audio.Recipe.saved()
			if err != nil {
				return err
			}
			for _, node := range update.Input {
				if node.Asset != nil && strings.HasPrefix(node.Asset.Ref, SoundPrefix) {
					if update.Sound == "" {
						update.Sound = node.Asset.Ref
					} else if update.Sound != node.Asset.Ref {
						update.Sound = ""
						break
					}
				}
			}
			plan.Placements[idx].Input, plan.Placements[idx].Sound = update.Input, update.Sound
		}
		if operation == "remove" {
			plan.Placements = slices.Delete(plan.Placements, idx, idx+1)
			return nil
		}
		item := &plan.Placements[idx]
		item.ID = id
		switch operation {
		case "gain":
			item.GainDB = update.GainDB
		case "adjust":
			item.GainDB += update.GainDB
		case "pan":
			item.Pan = update.Pan
		case "fades":
			item.FadeInMS, item.FadeOutMS = update.FadeInMS, update.FadeOutMS
		}
		if position != nil {
			item.Position = *position
		}
		if position != nil || operation == "confirm" {
			pos := item.Position
			if pos.AtMS != nil {
				if !programMilliseconds(*pos.AtMS) {
					return InvalidPlacement(id, "use a nonnegative position within the program clock")
				}
				item.Pin = ""
			} else {
				scene, err := p.Scene(pos.Scene)
				if err != nil {
					return err
				}
				if len(scene.Mix.Dry) == 0 {
					return sceneProblem(ErrTakeMissing, ScenePrefix+scene.ID, "select a recording before anchoring this placement")
				}
				item.Pin = scene.timingPin()
			}
		}
		view, err := p.locate(*item)
		if err != nil {
			return err
		}
		return view.validate()
	})
}

func (p ProgramPlacementView) validate() error {
	direct := p.DirectEndFrame - p.StartFrame
	if !programMilliseconds(p.FadeInMS) || !programMilliseconds(p.FadeOutMS) ||
		p.HasTiming && (p.FadeInMS+p.FadeOutMS)*mixFramesPerMS > direct ||
		math.IsNaN(p.GainDB) || math.IsInf(p.GainDB, 0) || p.GainDB < -120 || p.GainDB > 60 ||
		math.IsNaN(p.Pan) || p.Pan < -1 || p.Pan > 1 {
		return InvalidPlacement(p.ID, "supply finite gain, pan between -1 and 1, and fades within the direct sound")
	}
	if !programMilliseconds(p.ReplaceMS) || !programMilliseconds(p.CrossfadeMS) ||
		p.NormalizePeak != nil && (*p.NormalizePeak <= 0 || *p.NormalizePeak > 1 || math.IsNaN(*p.NormalizePeak)) ||
		p.UntilMS == nil && !p.UntilEnd && p.CrossfadeMS != 0 ||
		p.DuckDB > 0 || math.IsNaN(p.DuckDB) || math.IsInf(p.DuckDB, 0) {
		return InvalidPlacement(p.ID, "use valid replacement, repeat, and peak settings and finite nonpositive duck_db")
	}
	return nil
}

func (p ScriptProgram) source() PlaybackSource {
	stage := previewPlaybackStage
	if p.committed {
		stage = ProgramReviewStage
	}
	var mixKeys []string
	for _, s := range p.Scenes {
		mixKeys = append(mixKeys, s.ID, s.timingPin())
	}
	plan := p.Plan
	plan.Delivery = nil
	digest := fingerprint(plan, mixKeys)
	return PlaybackSource{Ref: programDependency, Revision: p.Revision, Stage: stage, Digest: digest, Frames: p.Frames, SampleRate: mix.WorkingRate}
}

func (r *ChangeRun) RenderProgram(ctx context.Context, p ScriptProgram, base bool) (ScriptAudio, error) {
	for _, scene := range p.Scenes {
		if len(scene.Mix.Dry) == 0 {
			return ScriptAudio{}, sceneProblem(ErrTakeMissing, ScenePrefix+scene.ID, "select a recording before rendering the program")
		}
	}
	positions := make(map[string]ReviewSpan, len(p.Placements))
	for _, item := range p.Placements {
		if !item.HasTiming {
			return ScriptAudio{}, sceneProblem(ErrUnresolvedProgramOverride, item.ID, item.UnresolvedReason)
		}
		positions[item.ID] = ReviewSpan{item.StartFrame, item.EndFrame}
	}
	return r.programAudio(ctx, p, base, positions)
}

func (r *ChangeRun) programAudio(ctx context.Context, p ScriptProgram, base bool, positions map[string]ReviewSpan) (ScriptAudio, error) {
	read := mix.ReadOptions{Context: ctx}
	value, err := p.programValue(r.mixAudioOpener(ctx, base), nil, read)
	if err != nil {
		return ScriptAudio{}, err
	}
	return ScriptAudio{Value: value, Origin: AudioOrigin{Kind: "edit"}, Playback: p.source(), scriptProgram: &p, PlacementPositions: positions,
		deferredValue: func(windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
			return p.programValue(r.mixAudioOpener(options.Context, base), windows, options)
		}}, nil
}

func (p ScriptProgram) programValue(open func(audioAsset) (ScriptAudio, error), windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
	return p.programValueWithDelivery(open, windows, options, nil)
}

func (p ScriptProgram) programValueWithDelivery(open func(audioAsset) (ScriptAudio, error), windows []ReviewSpan, options mix.ReadOptions, delivery *deliveryProgramAudio) (mix.Value, error) {
	var suppressed, ducked []ReviewSpan
	end := p.chapterEnd()
	for _, item := range p.Placements {
		if span := item.suppression(end); span != nil {
			suppressed = append(suppressed, ReviewSpan{span.Start, span.End})
		}
		if item.HasTiming && item.DuckDB != 0 {
			span := ReviewSpan{item.StartFrame, item.EndFrame}
			selected := intersectIssueSpans(windows, []ReviewSpan{span})
			if delivery != nil && len(selected) != 0 {
				selected = []ReviewSpan{span}
			}
			ducked = append(ducked, selected...)
		}
	}
	baseWindows := subtractIssueSpans(windows, mergeEditSpans(suppressed))
	base, err := p.programChapters(open, baseWindows, options, false, delivery)
	if err != nil {
		return mix.Value{}, err
	}
	var speech []mix.FrameInterval
	if delivery != nil {
		speech, err = delivery.speechFor(p, open, ducked, options)
		if err != nil {
			return mix.Value{}, err
		}
	} else if regions := speechRegions(ducked, end); len(regions) != 0 {
		dialogue, err := p.programChapters(open, regions, options, true, nil)
		if err != nil {
			return mix.Value{}, err
		}
		speech, err = measureSpeechRegions(dialogue, regions, options)
		if err != nil {
			return mix.Value{}, err
		}
	}
	var sounds []mix.PlacedSound
	for _, item := range p.Placements {
		if !item.HasTiming {
			continue
		}
		silent, err := mix.Silence(item.EndFrame - item.StartFrame)
		sound := mix.PlacedSound{Value: silent, Start: item.StartFrame, SuppressBase: item.suppression(end)}
		if len(intersectIssueSpans(windows, []ReviewSpan{{item.StartFrame, item.EndFrame}})) != 0 {
			sound, err = item.placedSound(open, end, speech)
		}
		if err != nil {
			return mix.Value{}, err
		}
		sounds = append(sounds, sound)
	}
	return mix.Mix(base, sounds)
}

func (p ScriptProgram) chapterEnd() int64 {
	if len(p.Scenes) == 0 {
		return 0
	}
	return p.Scenes[len(p.Scenes)-1].EndFrame
}

func (p ScriptProgram) programChapters(open func(audioAsset) (ScriptAudio, error), windows []ReviewSpan, options mix.ReadOptions, dialogueOnly bool, delivery *deliveryProgramAudio) (mix.Value, error) {
	var end int64
	parts := make([]mix.JoinPart, 0, len(p.Scenes))
	for i, s := range p.Scenes {
		var local []ReviewSpan
		for _, span := range intersectIssueSpans(windows, []ReviewSpan{{s.StartFrame, s.EndFrame}}) {
			local = append(local, ReviewSpan{span.StartFrame - s.StartFrame, span.EndFrame - s.StartFrame})
		}
		// Keep the full chapter length so the neighbors' fades and all program
		// treatments stay on their original clocks.
		value, err := mix.Silence(s.Mix.Frames)
		switch {
		case len(local) != 0 && dialogueOnly:
			value, err = s.Mix.layeredDialogue(open, options, local)
			if err == nil && value.Frames() < s.Mix.Frames {
				tail, _ := mix.Silence(s.Mix.Frames - value.Frames())
				value, err = mix.Concat([]mix.JoinPart{{Value: value}, {Value: tail}})
			}
		case len(local) != 0 && delivery != nil && s.hasDeliveryDucking():
			value, err = delivery.duckedChapter(s, open, options)
		case len(local) != 0:
			value, err = s.Mix.valueForProgram(open, local, options)
		}
		if err != nil {
			return mix.Value{}, err
		}
		overlap := p.overlap(i)
		parts = append(parts, mix.JoinPart{Value: value, Gap: s.StartFrame - end + overlap, Overlap: overlap})
		end = s.EndFrame
	}
	if len(parts) != 0 {
		return mix.Concat(parts)
	}
	return mix.Silence(0)
}

func (p ProgramPlacementView) suppression(end int64) *mix.FrameInterval {
	if p.HasTiming && p.ReplaceMS > 0 && p.StartFrame < end {
		return &mix.FrameInterval{Start: p.StartFrame, End: min(end, p.StartFrame+p.ReplaceMS*mixFramesPerMS)}
	}
	return nil
}

func (p ProgramPlacementView) placedSound(open func(audioAsset) (ScriptAudio, error), end int64, speech []mix.FrameInterval) (mix.PlacedSound, error) {
	placement := ScenePlacement{Placement: Placement{PlacementInfo: PlacementInfo{ID: p.ID, StartFrame: p.StartFrame, DirectEndFrame: p.DirectEndFrame, EndFrame: p.EndFrame, GainDB: p.GainDB, Pan: p.Pan},
		Treatment: media.Treatment{GainDB: p.GainDB, Pan: p.Pan, FadeInMS: p.FadeInMS, FadeOutMS: p.FadeOutMS}},
		HasTiming: true, Layer: SceneLayer{Input: p.Input, NormalizePeak: p.NormalizePeak, CrossfadeMS: p.CrossfadeMS, DuckDB: p.DuckDB}}
	if p.UntilMS != nil || p.UntilEnd {
		placement.Layer.Until.Kind = "time"
	}
	recipe := p.Input
	top := recipe[len(recipe)-1]
	placement.SourceEnd = top.Frames
	if top.Operation == "reflections" && len(top.Inputs) > 0 {
		placement.SourceEnd = recipe[top.Inputs[0]].Frames
	}
	sound, err := placement.layerSound(open, end, speech)
	sound.SuppressBase = p.suppression(end)
	return sound, err
}

type ProgramOccurrence struct {
	Scene, Method                            string
	AtFrame, SceneStart, DirectEnd, EndFrame int64
	Approximate                              bool
	Score                                    *float64
	Treatment                                map[string]any
}

func programTreatment(gain, pan float64, in, out, replace int64, extra map[string]any) map[string]any {
	result := map[string]any{"gain_db": gain, "pan": pan, "fade_in_ms": in, "fade_out_ms": out, "replace_ms": replace}
	maps.Copy(result, extra)
	return result
}

func (a ScriptAudio) Occurrences(sound string, sample *ScriptAudio, options mix.ReadOptions) ([]ProgramOccurrence, error) {
	p := a.scriptProgram
	if p == nil {
		return nil, InvalidProgramPlan("audio", "render a program before searching occurrences")
	}
	if !strings.HasPrefix(sound, SoundPrefix) {
		sound = SoundPrefix + sound
	}
	hits := []ProgramOccurrence{}
	appendHit := func(hit ProgramOccurrence) {
		if hit.AtFrame >= a.PlaybackOffset && hit.AtFrame < a.PlaybackOffset+a.Value.Frames() {
			hits = append(hits, hit)
		}
	}
	for _, s := range p.Scenes {
		for _, item := range s.Mix.Settings.Placements {
			ref := item.Layer.AudioRef
			if ref == "" && item.SoundID != "" {
				ref = SoundPrefix + item.SoundID
			}
			if !item.HasTiming || ref != sound {
				continue
			}
			direct := item.DirectEndFrame
			if direct == 0 {
				direct = item.EndFrame
			}
			treatment := programTreatment(item.GainDB, item.Pan, item.Treatment.FadeInMS, item.Treatment.FadeOutMS, item.ReplaceMS,
				map[string]any{"trim_start_ms": item.TrimStartMS, "trim_end_ms": item.TrimEndMS, "duck_db": item.Layer.DuckDB, "crossfade_ms": item.Layer.CrossfadeMS, "normalize_peak": item.Layer.NormalizePeak})
			appendHit(ProgramOccurrence{Scene: s.ID, Method: "placement", AtFrame: s.StartFrame + item.StartFrame, SceneStart: s.StartFrame, DirectEnd: s.StartFrame + direct, EndFrame: s.StartFrame + item.EndFrame, Treatment: treatment})
		}
	}
	for _, item := range p.Placements {
		if !item.HasTiming || item.Sound != sound {
			continue
		}
		s := p.sceneAt(item.StartFrame)
		if item.Position.Scene != "" {
			s, _ = p.Scene(item.Position.Scene)
		}
		treatment := programTreatment(item.GainDB, item.Pan, item.FadeInMS, item.FadeOutMS, item.ReplaceMS,
			map[string]any{"crossfade_ms": item.CrossfadeMS, "normalize_peak": item.NormalizePeak, "duck_db": item.DuckDB})
		appendHit(ProgramOccurrence{Scene: s.ID, Method: "placement", AtFrame: item.StartFrame, SceneStart: s.StartFrame, DirectEnd: item.DirectEndFrame, EndFrame: item.EndFrame, Treatment: treatment})
	}
	if sample != nil {
		source, err := a.ValueForRead(0, a.Value.Frames(), options)
		if err != nil {
			return nil, err
		}
		input, err := sample.ValueForRead(0, sample.Value.Frames(), options)
		if err != nil {
			return nil, err
		}
		matches, err := mix.SearchSound(source, input, nil, options)
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			at := a.PlaybackOffset + m.Start
			if slices.ContainsFunc(hits, func(h ProgramOccurrence) bool { return !h.Approximate && at >= h.AtFrame && at < h.EndFrame }) {
				continue
			}
			s := p.sceneAt(at)
			appendHit(ProgramOccurrence{Scene: s.ID, Method: "embedded", Approximate: true, Score: new(m.Score), AtFrame: at, SceneStart: s.StartFrame, DirectEnd: a.PlaybackOffset + m.End, EndFrame: a.PlaybackOffset + m.End})
		}
	}
	slices.SortStableFunc(hits, func(a, b ProgramOccurrence) int { return cmp.Compare(a.AtFrame, b.AtFrame) })
	return hits, nil
}

func (p ScriptProgram) sceneAt(frame int64) ScriptProgramScene {
	for i := len(p.Scenes) - 1; i >= 0; i-- {
		s := p.Scenes[i]
		if s.StartFrame <= frame && frame < s.EndFrame {
			return s
		}
	}
	return ScriptProgramScene{}
}

func (a ScriptAudio) OccurrenceExcerpt(hit ProgramOccurrence, before, after int64, tail bool) (ScriptAudio, error) {
	if !programMilliseconds(before) || !programMilliseconds(after) {
		return ScriptAudio{}, ErrPlaybackRange
	}
	end := hit.DirectEnd
	if tail {
		end = hit.EndFrame
	}
	start := max(0, hit.AtFrame-a.PlaybackOffset-before*mixFramesPerMS)
	end = min(a.Value.Frames(), end-a.PlaybackOffset+after*mixFramesPerMS)
	value, err := a.Value.Clip(start, end)
	if err != nil {
		return ScriptAudio{}, err
	}
	return a.ClipForPlayback(value, start, end), nil
}

func (p ScriptProgram) String() string { return fmt.Sprintf("program (%d scenes)", len(p.Scenes)) }
