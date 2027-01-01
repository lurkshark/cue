package project

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Inspection reads committed production data from one catalog transaction.
// Close releases the snapshot. Working views share its transaction.
type Inspection struct {
	Identity
	Title   string
	answers map[string]string

	tx         *catalogTx
	project    *Project
	approval   *approvalView
	edits      *workingEdits
	generation *generationChange
}

type InspectionScene struct {
	Scene
	Revision    string
	placeholder bool // Only add-scene creates a draft without a script.
}

type InspectionTake struct {
	Take
	Revision string
}

func (p *Project) Inspect(ctx context.Context) (*Inspection, error) {
	tx, err := p.beginCatalogContext(ctx, catalogRead)
	if err != nil {
		return nil, err
	}
	view, err := p.inspectCatalog(tx)
	if err != nil && tx != nil {
		tx.close()
	}
	return view, err
}

func (p *Project) inspectCatalog(tx *catalogTx) (*Inspection, error) {
	view := &Inspection{tx: tx, project: p}
	var err error
	view.Identity, err = tx.identity(p.initial)
	if err == nil && tx != nil {
		var interview Interview
		interview, err = tx.interview()
		view.Title = interview.Answers["title"]
		view.answers = interview.Answers
	}
	if err != nil {
		return nil, err
	}
	return view, nil
}

// ReadInspection keeps every observation in the invocation on one catalog snapshot.
func (p *Project) ReadInspection(read func(*Inspection) error) error {
	return p.readCatalog(func(tx *catalogTx) error {
		if tx == nil {
			return ErrMissingCatalog
		}
		view, err := p.inspectCatalog(tx)
		if err != nil {
			return err
		}
		return read(view)
	})
}

func (v *Inspection) Close() {
	if v.tx != nil {
		v.tx.close()
	}
}

func (v *Inspection) Budget() (SpendBudget, error) {
	return v.tx.spendBudget()
}

func (v *Inspection) SpendAttempts() ([]SpendAttempt, error) {
	return v.tx.spendAttempts()
}

func (v *Inspection) Scenes() ([]InspectionScene, error) {
	if v.edits != nil && v.edits.scriptSceneOrder != nil {
		scenes, err := v.programSceneRoster()
		return slices.DeleteFunc(scenes, func(s InspectionScene) bool { return s.Retired }), err
	}
	stored, err := v.tx.orderedScenes(true, v.edits != nil && (len(v.edits.membership) != 0 || len(v.edits.sceneAfter) != 0))
	if err != nil {
		return nil, err
	}
	scenes := make([]InspectionScene, 0, len(stored))
	for _, record := range stored {
		scene, err := v.inspectionScene(record)
		if err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	if v.edits != nil {
		for _, id := range v.edits.newScenes {
			scene := v.withMembership(id, v.edits.scenes[id])
			index := len(scenes)
			if after := v.edits.sceneAfter[id]; after != "" {
				index = slices.IndexFunc(scenes, func(s InspectionScene) bool { return s.Ref == ScenePrefix+after }) + 1
			}
			scenes = slices.Insert(scenes, index, scene)
		}
	}
	return slices.DeleteFunc(scenes, func(s InspectionScene) bool { return s.Retired }), nil
}

func (v *Inspection) Scene(id string) (InspectionScene, error) {
	if v.edits != nil {
		if scene, ok := v.edits.scenes[id]; ok {
			return v.withMembership(id, scene), nil
		}
	}
	stored, err := v.tx.scene(id)
	if err != nil {
		return InspectionScene{}, err
	}
	return v.inspectionScene(stored)
}

func (v *Inspection) inspectionScene(stored storedScene) (InspectionScene, error) {
	id := strings.TrimPrefix(stored.Ref, ScenePrefix)
	if v.edits != nil {
		if scene, ok := v.edits.scenes[id]; ok {
			return v.withMembership(id, scene), nil
		}
	}
	scene, err := stored.inspectionScene()
	return v.withMembership(id, scene), err
}

func (v *Inspection) withMembership(id string, scene InspectionScene) InspectionScene {
	if v.edits != nil {
		if event, ok := v.edits.membership[id]; ok {
			scene.Retired = event.Action == "retire"
		}
	}
	return scene
}

func (v *Inspection) proposedScenes() (map[string]InspectionScene, error) {
	if len(v.edits.membership) == 0 {
		return v.edits.scenes, nil
	}
	scenes := maps.Clone(v.edits.scenes)
	for id := range v.edits.membership {
		scene, err := v.Scene(id)
		if err != nil {
			return nil, err
		}
		scenes[id] = scene
	}
	return scenes, nil
}

func (s storedScene) inspectionScene() (InspectionScene, error) {
	doc, err := s.document()
	return InspectionScene{Scene: doc, Revision: s.revision}, err
}

func (v *Inspection) Voice(id string) (Voice, error) {
	if !catalogID.MatchString(id) {
		return Voice{}, fmt.Errorf("%w: %q", ErrVoiceMissing, id)
	}
	if v.edits != nil {
		if voice, ok := v.edits.voices[id]; ok {
			return voice, nil
		}
	}
	return v.tx.requireVoice(id)
}

func (v *Inspection) SourceRef(id string) (string, error) {
	ref := sourcePrefix + id
	if err := v.tx.requireSceneSource(ref); err != nil {
		return "", err
	}
	return ref, nil
}

func (v *Inspection) SceneStale(ref string) (bool, error) {
	if v.tx == nil || !v.tx.hasDecisions {
		return false, nil
	}
	view, err := v.approvals()
	if err != nil {
		return false, err
	}
	status, err := view.status(ref)
	return status.State == ApprovalStale, err
}

func (v *Inspection) SceneTake(scene InspectionScene, job string) (*InspectionTake, error) {
	view, err := v.approvals()
	if err != nil {
		return nil, err
	}
	jobs, err := recordingJobs(scene.Scene, view.strategy)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(jobs, job) {
		return nil, sceneProblem(ErrRecordingJob, job, "the scene has no current recording job with this ID")
	}
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	selected := view.selections[id][job]
	if selected == "" {
		return nil, nil
	}
	take, err := v.tx.take(selected)
	if err != nil {
		return nil, err
	}
	return &InspectionTake{Take: take, Revision: take.revision}, nil
}

func (v *Inspection) approvals() (*approvalView, error) {
	if v.approval == nil {
		view, err := v.project.approvalView(v.tx)
		if err != nil {
			return nil, err
		}
		if v.edits != nil {
			scenes, err := v.proposedScenes()
			if err != nil {
				return nil, err
			}
			view = view.withEdits(scenes, v.edits.voices)
			view.performanceEdits = v.edits.performance
			view.placementEdits = v.edits.placements
			if v.edits.strategy != "" {
				view.strategy, err = v.strategy(v.edits.strategy)
				if err != nil {
					return nil, err
				}
			}
		}
		v.approval = view
	}
	return v.approval, nil
}

func (v *Inspection) Take(id string) (InspectionTake, error) {
	take, err := v.tx.requireTake(TakePrefix + id)
	return InspectionTake{Take: take, Revision: take.revision}, err
}
