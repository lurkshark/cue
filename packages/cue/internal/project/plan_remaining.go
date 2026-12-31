package project

import (
	"context"
	"errors"
	"slices"
	"strings"
)

type RemainingRecordingPlan struct {
	Scenes []remainingScene `json:"scenes"`
	Counts map[string]int   `json:"counts"`
	recordingCost
	UnpricedJobs int                `json:"unpriced_jobs"`
	Blockers     []remainingBlocker `json:"blockers"`
	Budget       SpendBudget        `json:"budget"`
	FitsBudget   bool               `json:"fits_budget"`
}

type remainingScene struct {
	Scene string                  `json:"scene"`
	Jobs  []RecordingQuoteSummary `json:"jobs"`
}

type remainingJobRef struct {
	Scene string `json:"scene"`
	Job   string `json:"job"`
}

type remainingBlocker struct {
	Reason string            `json:"reason"`
	Jobs   []remainingJobRef `json:"jobs"`
}

type recordingBlocker struct {
	cause           error
	subject, detail string
}

var errRecordingVoiceLimit = errors.New("speaking voice limit exceeded")

func identifyRecordingBlocker(err error) recordingBlocker {
	cause := err
	for next := errors.Unwrap(cause); next != nil; next = errors.Unwrap(cause) {
		cause = next
	}
	blocker := recordingBlocker{cause: cause}
	var problem *SceneProblem
	if errors.As(err, &problem) {
		blocker.subject, blocker.detail = problem.Subject, problem.detail
	}
	return blocker
}

func voiceLimitBlocker(route strategyRoute) recordingBlocker {
	return recordingBlocker{
		cause: errRecordingVoiceLimit, subject: route.Via,
		detail: route.voiceLimit() + " Split the scene or choose another strategy.",
	}
}

func (p *Project) PlanRemainingRecordings(ctx context.Context, refs []string) (Identity, RemainingRecordingPlan, error) {
	view, err := p.inspectProgram(ctx)
	if err != nil {
		return Identity{}, RemainingRecordingPlan{}, err
	}
	defer view.Close()
	plan, err := view.planRemainingRecordings(refs)
	return view.Identity, plan, err
}

func (v *Inspection) planRemainingRecordings(refs []string) (RemainingRecordingPlan, error) {
	scenes, err := v.remainingRecordingScenes(refs)
	if err != nil {
		return RemainingRecordingPlan{}, err
	}
	budget, err := v.Budget()
	if err != nil {
		return RemainingRecordingPlan{}, err
	}
	plan := RemainingRecordingPlan{
		Scenes: make([]remainingScene, 0, len(scenes)), Counts: make(map[string]int),
		Blockers: []remainingBlocker{}, Budget: budget,
	}
	if len(scenes) != 0 {
		if err := v.visitRemainingRecordings(scenes, &plan); err != nil {
			return RemainingRecordingPlan{}, err
		}
	}
	plan.FitsBudget = plan.UnpricedJobs == 0 && budget.UnreservedUnknowns == 0 && plan.NewReserveMicros <= budget.AvailableMicros
	return plan, nil
}

func (v *Inspection) remainingRecordingScenes(refs []string) ([]InspectionScene, error) {
	selected := make(map[string]InspectionScene, len(refs))
	for _, ref := range refs {
		id := strings.TrimPrefix(ref, ScenePrefix)
		if _, found := selected[id]; found {
			continue
		}
		scene, err := v.sceneForEstimate(id)
		if err != nil {
			return nil, err
		}
		selected[id] = scene
	}
	program, err := v.ProgramEdit()
	if err != nil {
		return nil, err
	}
	scenes := make([]InspectionScene, 0, len(program.Order))
	for _, id := range program.Order {
		if len(selected) == 0 {
			scene, err := v.Scene(id)
			if err != nil {
				return nil, err
			}
			scenes = append(scenes, scene)
		} else if scene, found := selected[id]; found {
			scenes = append(scenes, scene)
		}
	}
	return scenes, nil
}

func (v *Inspection) visitRemainingRecordings(scenes []InspectionScene, plan *RemainingRecordingPlan) error {
	estimator, err := v.recordingEstimator(CompileOptions{references: make(map[string]bool)})
	if err != nil {
		if !errors.Is(err, ErrBriefMissing) || slices.ContainsFunc(scenes, func(scene InspectionScene) bool { return !scene.Draft }) {
			return err
		}
		// Each draft has a performance job. Sound jobs depend on a frozen strategy.
		estimator = &recordingEstimator{view: v}
	}
	newRequests := make(map[string]bool)
	blockerIndex := make(map[recordingBlocker]int)
	for _, scene := range scenes {
		remaining := remainingScene{Scene: scene.Ref, Jobs: []RecordingQuoteSummary{}}
		err := estimator.visitScene(scene, func(job estimatedRecordingJob) error {
			row := job.summary
			if row.Action == "record" && newRequests[row.RequestDigest] {
				row.Action = "duplicate"
			}
			switch row.Action {
			case "record":
				if !plan.recordingCost.add(row) {
					return sceneProblem(ErrScriptForecastRange, scene.Ref, "shorten the new recording jobs to bring the plan subtotal into range")
				}
				newRequests[row.RequestDigest] = true
			case "unpriced":
				plan.UnpricedJobs++
			case "blocked":
				plan.addBlocker(blockerIndex, job.blocker, row.Reason, remainingJobRef{Scene: scene.Ref, Job: row.Job})
			}
			plan.Counts[row.Action]++
			remaining.Jobs = append(remaining.Jobs, row)
			return nil
		})
		if err != nil {
			return err
		}
		plan.Scenes = append(plan.Scenes, remaining)
	}
	return nil
}

func (plan *RemainingRecordingPlan) addBlocker(indices map[recordingBlocker]int, blocker recordingBlocker, reason string, job remainingJobRef) {
	index, found := indices[blocker]
	if !found {
		if blocker.cause == errRecordingVoiceLimit {
			reason = blocker.detail
		}
		index = len(plan.Blockers)
		indices[blocker] = index
		plan.Blockers = append(plan.Blockers, remainingBlocker{Reason: reason})
	}
	plan.Blockers[index].Jobs = append(plan.Blockers[index].Jobs, job)
}
