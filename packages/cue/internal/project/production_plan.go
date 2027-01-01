package project

import (
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/requests"
)

type ProductionJob struct {
	Job            string          `json:"job"`
	Action         string          `json:"action"`
	Digest         string          `json:"digest,omitempty"`
	Reason         string          `json:"reason,omitempty"`
	EstimateMicros *int64          `json:"estimate_micros,omitempty"`
	ReserveMicros  *int64          `json:"reserve_micros,omitempty"`
	Request        CompiledRequest `json:"-"`
	RequestStatus  string          `json:"request_status,omitempty"`
	RequestTake    string          `json:"request_take,omitempty"`
	Attempt        string          `json:"attempt,omitempty"`
	damaged        bool
}

type ProductionScene struct {
	Scene       string          `json:"scene"`
	Jobs        []ProductionJob `json:"jobs"`
	EstimatedMS *int64          `json:"estimated_ms,omitempty"`
	RecordedMS  *int64          `json:"recorded_ms,omitempty"`
}

type ProductionPlan struct {
	Scenes              []ProductionScene    `json:"scenes"`
	Blockers            []ProductionBlocker  `json:"blockers"`
	RatePreset          string               `json:"rate_preset"`
	Exclusions          []string             `json:"exclusions"`
	ForecastMicros      int64                `json:"forecast_micros"`
	ForecastIncomplete  bool                 `json:"forecast_incomplete"`
	NewEstimateMicros   int64                `json:"new_estimate_micros"`
	NewReserveMicros    int64                `json:"new_reserve_micros"`
	TotalMicros         *int64               `json:"total_micros,omitempty"`
	Incomplete          bool                 `json:"incomplete"`
	Runtime             productionRuntime    `json:"runtime"`
	PronunciationChecks []PronunciationCheck `json:"pronunciation_checks,omitempty"`
}

type ProductionBlocker struct {
	Reason string   `json:"reason"`
	Scenes []string `json:"scenes"`
}

type productionRuntime struct {
	EstimatedMS   *int64 `json:"estimated_ms,omitempty"`
	CurrentMS     *int64 `json:"current_ms,omitempty"`
	UnknownScenes int    `json:"unknown_scenes"`
}

type productionInputs struct {
	inspect         *Inspection
	strategy        Strategy
	readings        readingMatcher
	options         CompileOptions
	generationEdits map[string]stagedGenerationEdit
	integrity       map[string]string
}

func (r *ChangeRun) productionInputs(base, track bool, options CompileOptions) (productionInputs, error) {
	view := r.view(base)
	var strategy Strategy
	var err error
	if track {
		strategy, err = r.Strategy(base)
		if err == nil {
			err = r.observe(glossaryReadingsRef)
		}
		options.observeAudio = r.observeAudio
	} else if id, selectErr := view.selectedStrategyID(); selectErr != nil {
		err = selectErr
	} else if id != "" {
		strategy, err = view.strategy(id)
	}
	if err != nil {
		return productionInputs{}, err
	}
	entries, err := view.pronunciations()
	if options.references == nil {
		options.references = make(map[string]bool)
	}
	bindingEdits := r.voiceGeneration
	if base {
		bindingEdits = nil
	}
	return productionInputs{view, strategy, compileReadings(entries), options, bindingEdits, make(map[string]string)}, err
}

func (r *ChangeRun) observeRequestScene(scene InspectionScene, strategy Strategy) error {
	if err := r.observe(scene.Ref); err != nil {
		return err
	}
	for _, voice := range scene.Scene.speakingVoices() {
		if err := r.observe(VoicePrefix + voice); err != nil {
			return err
		}
		if strategy.Performance.Adapter == seedScene {
			if err := r.observe(voiceReferencePrefix + voice); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) CompileProduction(id string, base bool, options CompileOptions) ([]ProductionJob, error) {
	scene, err := r.Scene(id, base, true)
	if err != nil {
		return nil, err
	}
	if scene.Retired {
		return nil, sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before compiling its recording jobs")
	}
	inputs, err := r.productionInputs(base, true, options)
	if err != nil {
		return nil, err
	}
	jobs, err := r.productionJobs(scene, inputs, base)
	var compiled []ProductionJob
	for _, job := range jobs {
		if job.Digest != "" || job.Job == performanceJob {
			compiled = append(compiled, job)
		}
	}
	return compiled, err
}

func (r *ChangeRun) productionJobs(scene InspectionScene, inputs productionInputs, base bool) ([]ProductionJob, error) {
	if err := r.observeRequestScene(scene, inputs.strategy); err != nil {
		return nil, err
	}
	names, err := recordingJobs(scene.Scene, inputs.strategy)
	if err != nil {
		return nil, err
	}
	var compiled []CompiledRequest
	if inputs.strategy.Layout != "" && (!scene.Draft || len(scene.Cues) > 0) {
		compiled, err = inputs.inspect.sceneRequests(scene.Scene, inputs.strategy, inputs.readings, inputs.options, inputs.generationEdits)
		if err != nil {
			return nil, err
		}
	}
	byJob := make(map[string]CompiledRequest, len(compiled))
	for _, request := range compiled {
		byJob[request.Job] = request
	}
	jobs := make([]ProductionJob, 0, len(names))
	id := strings.TrimPrefix(scene.Ref, ScenePrefix)
	for _, name := range names {
		request := byJob[name]
		request.Job = name
		job := ProductionJob{Job: name, Digest: request.RequestDigest, Request: request}
		selected, err := r.takeSelection(id, name, base)
		if err != nil {
			return nil, err
		}
		take := Take{}
		if selected != "" {
			take, err = r.Take(selected, base)
			if err != nil {
				return nil, err
			}
		}
		state, err := r.productionAvailability(id, selected, request, inputs.integrity, inputs.options)
		if err != nil {
			return nil, err
		}
		job.setAvailability(state)
		switch {
		case job.Action != "":
		case scene.Draft:
			job.Action, job.Reason = "blocked", "Finish adaptation and mark the draft ready."
		case selected != "" && (take.Origin == "imported" || request.RequestDigest == ""):
			job.Action = "kept"
		case inputs.strategy.Layout == "":
			job.Action, job.Reason = "blocked", "Select a recording strategy."
		case request.RequestDigest == "":
			job.Action = "import"
		case len(request.blockers) > 0:
			job.Action, job.Reason = "blocked", request.blockers[0].reason
		case request.estimate == nil:
			job.Action, job.Reason = "unpriced", "The job has no historical price."
		default:
			job.Action = "record"
			if _, reserve, valid := productionRequestPrice(request); valid {
				job.ReserveMicros = &reserve
			} else {
				job.Action, job.Reason = "unpriced", "The suggested reserve exceeds the supported price range."
			}
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func (r *ChangeRun) productionAvailability(scene, selected string, request CompiledRequest, integrity map[string]string, options CompileOptions) (requestAvailability, error) {
	if request.RequestDigest != "" {
		if err := r.observe(orderReuseDependency + request.RequestDigest); err != nil {
			return requestAvailability{}, err
		}
	}
	if scene != "" {
		if err := r.observe(localReceiptPrefix + scene + ":" + request.Job); err != nil {
			return requestAvailability{}, err
		}
	}
	return r.base.recordingAvailability(scene, selected, request, integrity, false, options)
}

func (job *ProductionJob) setAvailability(state requestAvailability) {
	job.RequestStatus, job.RequestTake = state.RequestStatus, state.RequestTake
	switch {
	case state.RequestStatus == requestMatched:
		job.Action = "reuse"
	case state.pending.Ref != "":
		job.Action, job.Attempt = "pending", state.pending.Ref
	case state.damagedTake.Ref != "":
		job.Action, job.Reason, job.damaged = "blocked", state.damageReason(), true
	default:
		if job.Request.estimate != nil {
			job.EstimateMicros = &job.Request.estimate.Micros
		}
	}
}

func productionRequestPrice(request CompiledRequest) (estimate, reserve int64, valid bool) {
	if request.estimate == nil {
		return 0, 0, false
	}
	estimate = request.estimate.Micros
	reserve = estimate
	if request.estimate.Basis == requests.DurationBasis {
		margin := estimate/2 + estimate%2
		if margin > math.MaxInt64-estimate {
			return estimate, 0, false
		}
		reserve += margin
	}
	return estimate, reserve, true
}

func (r *ChangeRun) PlanProduction(refs []string, base bool, options CompileOptions) (ProductionPlan, error) {
	plan := ProductionPlan{
		Scenes: []ProductionScene{}, Blockers: []ProductionBlocker{},
		RatePreset: historicalRatePreset, Exclusions: []string{"casting", "tests", "retakes"},
	}
	inputs, err := r.productionInputs(base, true, options)
	if err != nil {
		return plan, err
	}
	program, err := r.productionProgram(refs, base)
	if err != nil {
		return plan, err
	}
	seen := make(map[string]string)
	blockers := make(map[string]int)
	for _, chapter := range program.Scenes {
		scene, err := r.Scene(chapter.ID, base, true)
		if err != nil {
			return plan, err
		}
		jobs, err := r.productionJobs(scene, inputs, base)
		if err != nil {
			return plan, err
		}
		row := ProductionScene{Scene: scene.Ref, Jobs: jobs}
		if len(jobs) != 0 && !scene.Draft {
			row.EstimatedMS = estimateProductionLength(scene.Scene, jobs, inputs.strategy.Layout)
		}
		if chapter.Mix.Frames > 0 {
			ms := media.DurationMS(chapter.Mix.Frames, media.StereoRate)
			row.RecordedMS = &ms
		}
		for i := range row.Jobs {
			job := &row.Jobs[i]
			if job.Action == "record" {
				if prior, ok := seen[job.Digest]; ok && prior != scene.Ref {
					job.Action, job.ReserveMicros = "duplicate", nil
				} else {
					seen[job.Digest] = scene.Ref
				}
			}
			if err := plan.addJob(scene, *job, blockers); err != nil {
				return plan, err
			}
		}
		plan.Scenes = append(plan.Scenes, row)
	}
	plan.PronunciationChecks, err = r.productionPronunciationChecks(program, inputs, base)
	if err != nil {
		return plan, err
	}
	if !plan.Incomplete {
		plan.TotalMicros = &plan.NewEstimateMicros
	}
	plan.Runtime = productionLengths(program, plan.Scenes)
	return plan, nil
}

func (p *ProductionPlan) addJob(scene InspectionScene, job ProductionJob, blockers map[string]int) error {
	if job.Request.estimate != nil {
		if !addProductionAmount(&p.ForecastMicros, job.Request.estimate.Micros) {
			return ErrScriptForecastRange
		}
	} else if job.Action != "kept" && job.Action != "import" && job.Action != "reuse" && job.Action != "pending" {
		p.ForecastIncomplete = true
	}
	switch job.Action {
	case "blocked":
		p.Incomplete = true
		reasons := []string{job.Reason}
		if !scene.Draft && !job.damaged && len(job.Request.blockers) != 0 {
			reasons = nil
			for _, reason := range job.Request.blockers {
				reasons = append(reasons, reason.reason)
			}
		}
		for _, reason := range reasons {
			index, exists := blockers[reason]
			if !exists {
				index = len(p.Blockers)
				blockers[reason] = index
				p.Blockers = append(p.Blockers, ProductionBlocker{Reason: reason})
			}
			entry := &p.Blockers[index]
			if !slices.Contains(entry.Scenes, scene.Ref) {
				entry.Scenes = append(entry.Scenes, scene.Ref)
			}
		}
	case "unpriced":
		p.Incomplete = true
	case "record":
		if !addProductionAmount(&p.NewEstimateMicros, *job.EstimateMicros) || !addProductionAmount(&p.NewReserveMicros, *job.ReserveMicros) {
			return ErrScriptForecastRange
		}
	}
	return nil
}

func addProductionAmount(subtotal *int64, amount int64) bool {
	if amount > math.MaxInt64-*subtotal {
		return false
	}
	*subtotal += amount
	return true
}

func estimateProductionLength(scene Scene, jobs []ProductionJob, layout string) *int64 {
	performance := jobs[0].Request
	if performance.estimate == nil {
		return nil
	}
	if layout == integratedLayout {
		return &performance.estimate.DurationMS
	}
	var duration seedPerformanceDuration
	for _, turn := range performance.Turns {
		duration.add(Cue{Kind: "dialogue"}, turn.Text)
	}
	for _, cue := range scene.Cues {
		if cue.Kind == "pause" || cue.Kind == "sfx" || cue.Kind == "ambience" {
			duration.add(cue, "")
		}
	}
	ms := duration.milliseconds()
	if ms < 0 {
		return nil
	}
	return &ms
}

func productionLengths(program ScriptProgram, scenes []ProductionScene) productionRuntime {
	var runtime productionRuntime
	estimates, current := make(map[string]int64), make(map[string]int64)
	for _, scene := range scenes {
		id := programSceneID(scene.Scene)
		if scene.EstimatedMS != nil {
			estimates[id] = *scene.EstimatedMS
			current[id] = *scene.EstimatedMS
		}
		if scene.RecordedMS != nil {
			current[id] = *scene.RecordedMS
		}
		if _, known := current[id]; !known {
			runtime.UnknownScenes++
		}
	}
	if len(estimates) == len(scenes) {
		runtime.EstimatedMS = plannedProgramLength(program, estimates, false)
	}
	if runtime.UnknownScenes == 0 {
		runtime.CurrentMS = plannedProgramLength(program, current, true)
	}
	return runtime
}

func plannedProgramLength(program ScriptProgram, lengths map[string]int64, useRecorded bool) *int64 {
	chapters := make([]ScriptProgramScene, 0, len(lengths))
	for _, scene := range program.Scenes {
		length, included := lengths[scene.ID]
		if !included {
			continue
		}
		if !useRecorded || scene.Mix.Frames == 0 {
			if length > math.MaxInt64/mixFramesPerMS {
				return nil
			}
			scene.Mix.Frames = length * mixFramesPerMS
		}
		chapters = append(chapters, scene)
	}
	program.Scenes = chapters
	if err := program.layout(); err != nil {
		return nil
	}
	ms := media.DurationMS(program.Frames, media.StereoRate)
	return &ms
}

func (r *ChangeRun) productionProgram(refs []string, base bool) (ScriptProgram, error) {
	if refs == nil {
		return r.Program(base)
	}
	var program ScriptProgram
	if len(refs) == 0 {
		return program, nil
	}
	wanted := make(map[string]bool, len(refs))
	for _, ref := range refs {
		scene, err := r.Scene(ref, base, true)
		if err != nil {
			return program, err
		}
		wanted[scene.Ref] = true
	}
	scenes, err := r.Scenes(base, len(wanted) > 1)
	if err != nil {
		return program, err
	}
	for _, scene := range scenes {
		if !wanted[scene.Ref] {
			continue
		}
		id := programSceneID(scene.Ref)
		record, err := r.soundRecord(id, base)
		if err != nil {
			return program, err
		}
		program.Scenes = append(program.Scenes, ScriptProgramScene{ID: id, Mix: record})
	}
	return program, nil
}
