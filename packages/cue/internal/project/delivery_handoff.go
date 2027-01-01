package project

import (
	"maps"
	"slices"
	"strings"
)

type DeliveryChapterChange struct {
	Scene  string `json:"scene"`
	Reason string `json:"reason"`
}

type DeliveryHandoff struct {
	MixArtifactRef
	InputRevision    string                  `json:"input_revision"`
	DurationMS       int64                   `json:"duration_ms"`
	Stale            bool                    `json:"stale"`
	AffectedChapters []DeliveryChapterChange `json:"affected_chapters,omitempty"`
}

type deliveryInputs struct {
	Chapters map[string]deliveryChapterInputs `json:"chapters"`
	Lines    map[string]map[string]ReviewSpan `json:"confirmed_lines,omitempty"`
}

type deliveryChapterInputs struct {
	Takes    map[string]string `json:"takes,omitempty"`
	Chapter  string            `json:"chapter"`
	Assembly string            `json:"assembly"`
}

// Capture the catalog dependencies needed to compare a saved delivery with
// current work. This snapshot needs neither source audio nor a fresh render.
func (v *Inspection) deliveryInputs(plan ProgramPlan) (deliveryInputs, error) {
	scenes, err := v.Scenes()
	if err != nil {
		return deliveryInputs{}, err
	}
	order := plan.Order
	if order == nil {
		for _, scene := range scenes {
			order = append(order, strings.TrimPrefix(scene.Ref, ScenePrefix))
		}
	}
	byChapter := make(map[string][]programPlacement)
	for _, placement := range plan.Placements {
		id := placement.anchorChapter()
		byChapter[id] = append(byChapter[id], placement)
	}
	transitions := make(map[string][]programTransition)
	incoming := make(map[string]bool)
	for _, transition := range plan.Transitions {
		transitions[transition.From] = append(transitions[transition.From], transition)
		transitions[transition.To] = append(transitions[transition.To], transition)
		incoming[transition.To] = true
	}
	view, err := v.approvals()
	if err != nil {
		return deliveryInputs{}, err
	}
	result := deliveryInputs{
		Chapters: make(map[string]deliveryChapterInputs, len(scenes)),
		Lines:    make(map[string]map[string]ReviewSpan),
	}
	for _, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		settings, err := v.placementSettings(id)
		if err != nil {
			return result, err
		}
		selected := view.selections[id]
		jobs := map[string]string{performanceJob: selected[performanceJob]}
		var editRef string
		if view.strategy.Layout == integratedLayout {
			edit, err := v.tx.performanceEdit("scene_id", id)
			if err != nil {
				return result, err
			}
			if edit != nil {
				editRef = edit.Ref
			}
		}
		if settings.Layered != nil && settings.Layered.Manifest.LayeredMixReport != nil {
			for job := range settings.Layered.Manifest.Layers {
				jobs[job] = selected[job]
			}
		}
		index := slices.Index(order, id)
		gap, explicit := plan.GapBeforeMS[id]
		if !explicit && index > 0 && !incoming[id] {
			gap = plan.GapMS
		}
		result.Chapters[scene.Ref] = deliveryChapterInputs{
			Takes:    jobs,
			Chapter:  fingerprint(view.strategy.layoutKey(), jobs, editRef, settings),
			Assembly: fingerprint(index, gap, plan.DryPins[id], transitions[id], byChapter[id], byChapter[""]),
		}
	}
	return result, nil
}

func (v *Inspection) deliveryChanges(saved savedProgramRender) ([]DeliveryChapterChange, error) {
	if saved.Manifest.InputRevision == v.Revision {
		return nil, nil
	}
	scenes, err := v.Scenes()
	if err != nil {
		return nil, err
	}
	current := make(map[string]InspectionScene, len(scenes))
	for _, scene := range scenes {
		current[scene.Ref] = scene
	}
	var inputs deliveryInputs
	if saved.Delivery != nil {
		plan, err := v.activeProgramPlan(saved.ExplicitPlan)
		if err != nil {
			return nil, err
		}
		inputs, err = v.deliveryInputs(plan)
		if err != nil {
			return nil, err
		}
	}
	var changes []DeliveryChapterChange
	for _, prior := range saved.Manifest.Chapters {
		scene, active := current[prior.Scene]
		delete(current, prior.Scene)
		before, after := deliveryChapterInputs{}, inputs.Chapters[prior.Scene]
		if saved.Delivery != nil {
			before = saved.Delivery.Chapters[prior.Scene]
		}
		var reason string
		switch {
		case !active:
			reason = "The chapter was retired from the program."
		case scene.Revision != prior.SceneRevision:
			reason = "The chapter script changed."
		case before.Chapter != after.Chapter:
			reason = "The chapter's recording or mix inputs changed."
		case before.Assembly != after.Assembly:
			reason = "The chapter's assembly settings changed."
		}
		if reason != "" {
			changes = append(changes, DeliveryChapterChange{prior.Scene, reason})
		}
	}
	for _, ref := range slices.Sorted(maps.Keys(current)) {
		changes = append(changes, DeliveryChapterChange{ref, "The chapter was added to the program."})
	}
	return changes, nil
}

func (p *Project) loadDeliveryHandoff(tx *catalogTx, state *Production) error {
	latest, err := tx.latestProgramRender()
	if err != nil || latest.Ref == "" {
		return err
	}
	saved := latest
	invalid := p.verifyProgramMaster(latest)
	if invalid != nil {
		ref := deliveryRef(state.Project, latest.Ref)
		state.DeliveryDiagnostic = sceneProblem(ErrMixArtifactStore, ref, invalid.Error())
		refs, err := tx.programRenderRefs("")
		if err != nil {
			return err
		}
		saved = savedProgramRender{}
		for _, ref := range refs {
			if ref == latest.Ref {
				continue
			}
			candidate, err := tx.programRender(ref)
			if err != nil {
				return err
			}
			if candidate.Digest != latest.Digest && p.verifyProgramMaster(candidate) == nil {
				saved = candidate
				break
			}
		}
	}
	view := &Inspection{Identity: state.Identity, tx: tx, project: p}
	if saved.Ref != "" {
		changes, err := view.deliveryChanges(saved)
		if err != nil {
			return err
		}
		stale := len(changes) != 0
		if saved.Delivery == nil && saved.Manifest.InputRevision != view.Revision && !stale {
			// Older renders lack dependency snapshots. Keep the saved
			// audio playable and flag the unverified revision.
			stale = true
			for _, chapter := range saved.Manifest.Chapters {
				changes = append(changes, DeliveryChapterChange{chapter.Scene, "The project changed since this chapter was saved."})
			}
		}
		delivery := saved.delivery(state.Project)
		state.Delivery = &DeliveryHandoff{
			MixArtifactRef: delivery.MixArtifactRef, InputRevision: saved.Manifest.InputRevision,
			DurationMS: saved.Manifest.DurationMS, Stale: stale, AffectedChapters: changes,
		}
		coverage, err := tx.reviewCoverage(delivery.reviewSource())
		if err != nil {
			return err
		}
		state.DeliveryReview = []ReviewCoverage{coverage}
	}
	latestDelivery := latest.delivery(state.Project)
	if invalid != nil {
		coverage, err := tx.reviewCoverage(latestDelivery.reviewSource())
		if err != nil {
			return err
		}
		state.DeliveryReview = append(state.DeliveryReview, coverage)
	}
	status, err := tx.deliveryApproval(latestDelivery, invalid)
	if err != nil {
		return err
	}
	state.Approvals = append(state.Approvals, status)
	if saved.Ref != "" && saved.Ref != latest.Ref {
		status, err = tx.deliveryApproval(saved.delivery(state.Project), nil)
		if err != nil {
			return err
		}
		state.Approvals = append(state.Approvals, status)
	}
	state.ReusableRecordings, err = p.namedDeliveryRecordings(tx, state)
	return err
}

func (p *Project) namedDeliveryRecordings(tx *catalogTx, state *Production) ([]Performance, error) {
	var recordings []Performance
	if !tx.hasPerformanceNames {
		return recordings, nil
	}
	for _, scenes := range [][]SceneStatus{state.Scenes, state.RetiredScenes} {
		for _, scene := range scenes {
			_, items, err := tx.sceneTakes(scene.Ref)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if len(item.names) == 0 {
					continue
				}
				take, err := tx.take(item.id)
				if err != nil {
					return nil, err
				}
				if p.verifyOriginal(take) == nil {
					recordings = append(recordings, item.summary(take, true))
				}
			}
		}
	}
	return recordings, nil
}
