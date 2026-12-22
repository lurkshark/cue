package project

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Inspection reads committed production data from one catalog transaction.
// Close releases the snapshot. There are no write operations on this view.
type Inspection struct {
	Identity
	Title string

	tx       *catalogTx
	project  *Project
	approval *approvalView
}

type InspectionScene struct {
	Scene
	Revision string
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
	view := &Inspection{tx: tx, project: p}
	view.Identity, err = tx.identity(p.initial)
	if err == nil && tx != nil {
		var interview Interview
		interview, err = tx.interview()
		view.Title = interview.Answers["title"]
	}
	if err != nil {
		view.Close()
		return nil, err
	}
	return view, nil
}

func (v *Inspection) Close() {
	if v.tx != nil {
		v.tx.close()
	}
}

func (v *Inspection) Scenes() ([]InspectionScene, error) {
	stored, err := v.tx.activeScenes(true)
	if err != nil {
		return nil, err
	}
	scenes := make([]InspectionScene, 0, len(stored))
	for _, record := range stored {
		scene, err := record.inspectionScene()
		if err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	return scenes, nil
}

func (v *Inspection) Scene(id string) (InspectionScene, error) {
	stored, err := v.tx.scene(id)
	if err != nil {
		return InspectionScene{}, err
	}
	return stored.inspectionScene()
}

func (s storedScene) inspectionScene() (InspectionScene, error) {
	doc, err := s.document()
	return InspectionScene{Scene: doc, Revision: s.revision}, err
}

func (v *Inspection) Voice(id string) (Voice, error) {
	if !catalogID.MatchString(id) {
		return Voice{}, fmt.Errorf("%w: %q", ErrVoiceMissing, id)
	}
	return v.tx.requireVoice(id)
}

func (v *Inspection) SceneStale(scene InspectionScene) (bool, error) {
	if v.tx == nil || !v.tx.hasDecisions {
		return false, nil
	}
	view, err := v.approvals()
	if err != nil {
		return false, err
	}
	status, err := view.status(scene.Ref)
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
		v.approval = view
	}
	return v.approval, nil
}
