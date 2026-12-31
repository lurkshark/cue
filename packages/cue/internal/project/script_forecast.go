package project

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrScriptForecastRange = errors.New("script forecast exceeds the supported USD micros range")

const (
	seedMicrosPerSecond  = 2500
	dramaMicrosPerByte   = 10
	historicalRatePreset = "offline-historical-v1"
	// Limit the base price so its rounded 50 percent hold also fits.
	maxSeedForecastMS = (math.MaxInt64 * 2 / 3) * 1000 / seedMicrosPerSecond
)

type HistoricalPricing struct {
	RatePreset          string `json:"rate_preset"`
	SeedMicrosPerSecond int64  `json:"seed_micros_per_second"`
	DramaMicrosPerByte  int64  `json:"drama_micros_per_utf8_byte"`
}

func HistoricalPrices() HistoricalPricing {
	return HistoricalPricing{historicalRatePreset, seedMicrosPerSecond, dramaMicrosPerByte}
}

type ScriptForecast struct {
	RatePreset      string                `json:"rate_preset"`
	Scenes          []scriptForecastScene `json:"scenes"`
	KnownMicros     int64                 `json:"known_micros"`
	TotalMicros     *int64                `json:"total_micros,omitempty"`
	UnknownJobs     int                   `json:"unknown_jobs"`
	BlockedScenes   []scriptForecastBlock `json:"blocked_scenes"`
	MissingBindings []StrategyBinding     `json:"missing_bindings"`
	Exclusions      []string              `json:"exclusions"`
	Runtime         scriptForecastRuntime `json:"runtime"`
}

type scriptForecastScene struct {
	Scene       string              `json:"scene"`
	Draft       bool                `json:"draft"`
	KnownMicros int64               `json:"known_micros"`
	Jobs        []scriptForecastJob `json:"jobs"`
	EstimatedMS *int64              `json:"estimated_ms,omitempty"`
	RecordedMS  *int64              `json:"recorded_ms,omitempty"`
}

type scriptForecastRuntime struct {
	EstimatedMS     *int64 `json:"estimated_ms,omitempty"`
	CurrentMS       *int64 `json:"current_ms,omitempty"`
	RecordedScenes  int    `json:"recorded_scenes"`
	EstimatedScenes int    `json:"estimated_scenes"`
	DraftScenes     int    `json:"draft_scenes"`
	UnknownScenes   int    `json:"unknown_scenes"`
	GapsMS          int64  `json:"gaps_ms"`
}

type scriptForecastJob struct {
	Job            string `json:"job"`
	Basis          string `json:"basis"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	UTF8Bytes      int64  `json:"utf8_bytes,omitempty"`
	EstimateMicros int64  `json:"estimate_micros"`
	ReserveMicros  int64  `json:"reserve_micros"`
}

type scriptForecastBlock struct {
	ImpactJob
	Subject string `json:"subject"`
	Reason  string `json:"reason"`
}

func (v *Inspection) ScriptForecast() (ScriptForecast, error) {
	strategy, err := v.compileStrategy()
	if err != nil {
		return ScriptForecast{}, err
	}
	entries, err := v.tx.pronunciations()
	if err != nil {
		return ScriptForecast{}, err
	}
	readings := compileReadings(entries)
	program, err := v.ProgramEdit()
	if err != nil {
		return ScriptForecast{}, err
	}
	selections, err := v.tx.rawSelections()
	if err != nil {
		return ScriptForecast{}, err
	}
	report := ScriptForecast{
		RatePreset:      historicalRatePreset,
		Scenes:          make([]scriptForecastScene, 0, len(program.Order)),
		BlockedScenes:   []scriptForecastBlock{},
		MissingBindings: []StrategyBinding{},
		Exclusions:      []string{"cast", "tests", "retakes"},
	}
	for _, id := range program.Order {
		scene, err := v.Scene(id)
		if err != nil {
			return ScriptForecast{}, err
		}
		if err := v.forecastScene(&report, scene.Scene, strategy, readings, selections[id][performanceJob]); err != nil {
			return ScriptForecast{}, err
		}
	}
	if report.UnknownJobs == 0 {
		total := report.KnownMicros
		report.TotalMicros = &total
	}
	report.Runtime = summarizeScriptRuntime(program, report.Scenes)
	return report, nil
}

func summarizeScriptRuntime(program ProgramPlan, scenes []scriptForecastScene) scriptForecastRuntime {
	var runtime scriptForecastRuntime
	var estimated, current int64
	allEstimated := true
	for _, scene := range scenes {
		if scene.Draft {
			runtime.DraftScenes++
		}
		if scene.EstimatedMS != nil {
			estimated += *scene.EstimatedMS
		} else {
			allEstimated = false
		}
		switch {
		case scene.RecordedMS != nil:
			current += *scene.RecordedMS
			runtime.RecordedScenes++
		case scene.EstimatedMS != nil:
			current += *scene.EstimatedMS
			runtime.EstimatedScenes++
		default:
			runtime.UnknownScenes++
		}
	}
	if allEstimated {
		runtime.EstimatedMS = &estimated
	}
	if runtime.UnknownScenes == 0 {
		runtime.CurrentMS = &current
	}
	overlapFrom := make(map[string]string, len(program.Transitions))
	for _, transition := range program.Transitions {
		overlapFrom[transition.To] = transition.From
	}
	for i, id := range program.Order {
		if i > 0 && overlapFrom[id] == program.Order[i-1] {
			continue
		}
		runtime.GapsMS += program.chapterGapMS(id, i == 0)
	}
	return runtime
}

func (v *Inspection) recordedSceneMS(id, selectedTake, layout string) (*int64, error) {
	if selectedTake == "" {
		return nil, nil
	}
	settings, err := v.placementSettings(id)
	if err != nil {
		return nil, err
	}
	if layout == layeredLayout {
		if settings.Layered == nil {
			return nil, nil
		}
		ms := media.DurationMS(settings.Layered.Manifest.Frames, media.StereoRate)
		return &ms, nil
	}

	// A saved integrated mix can predate the current take selection.
	take, err := v.tx.take(selectedTake)
	if err != nil {
		return nil, err
	}
	edit, err := v.tx.currentEdit(take)
	if err != nil {
		return nil, err
	}
	frames := media.StereoFrames(take.Frames, take.SampleRate)
	if edit != nil {
		frames = edit.Frames
	}
	placements, err := v.ResolvedPlacements(id, settings.Placements)
	if err != nil {
		return nil, err
	}
	for _, placement := range placements {
		if placement.UnresolvedReason == "" {
			frames = max(frames, placement.EndFrame)
		}
	}
	ms := media.DurationMS(frames, media.StereoRate)
	return &ms, nil
}

func (scene Scene) speakingVoices() []string {
	var voices []string
	for _, cue := range scene.Cues {
		if cue.Kind == "dialogue" && cue.Voice != "" && !slices.Contains(voices, cue.Voice) {
			voices = append(voices, cue.Voice)
		}
	}
	return voices
}

func (v *Inspection) forecastScene(report *ScriptForecast, scene Scene, strategy Strategy, readings readingMatcher, selectedTake string) error {
	row := scriptForecastScene{Scene: scene.Ref, Draft: scene.Draft, Jobs: []scriptForecastJob{}}
	performance, err := v.forecastPerformance(scene, strategy.Performance, readings)
	voices := scene.speakingVoices()
	if reason := strategy.Performance.voiceBlocker(voices); reason != "" {
		err = sceneProblem(ErrSeedDirection, scene.Ref, reason)
	}
	if err := report.addForecastJob(&row, performanceJob, performance, err); err != nil {
		return err
	}
	if err == nil && performance.Basis == "duration" {
		row.EstimatedMS = &performance.DurationMS
	}
	for _, cue := range scene.Cues {
		if strategy.soundRoute(cue.Kind).Adapter != seedSound {
			continue
		}
		job, err := forecastSeedDuration(cue.ID, cue.DurationMS)
		if cue.ID == performanceJob {
			err = sceneProblem(ErrRecordingJob, cue.ID, "rename this sound cue because performance identifies the dialogue job")
		}
		if err := report.addForecastJob(&row, cue.ID, job, err); err != nil {
			return err
		}
	}
	bindings, err := v.tx.missingStrategyBindings(strategy, scene.Ref, voices, nil)
	if err != nil {
		return err
	}
	row.RecordedMS, err = v.recordedSceneMS(strings.TrimPrefix(scene.Ref, ScenePrefix), selectedTake, strategy.Layout)
	if err != nil {
		return err
	}
	report.MissingBindings = append(report.MissingBindings, bindings...)
	report.Scenes = append(report.Scenes, row)
	return nil
}

func (r *ScriptForecast) addForecastJob(scene *scriptForecastScene, id string, job scriptForecastJob, err error) error {
	if err != nil {
		var problem *SceneProblem
		if !errors.As(err, &problem) || !(isCompileBlocker(err) || errors.Is(err, ErrScriptForecastRange) || errors.Is(err, ErrRecordingJob)) {
			return err
		}
		r.UnknownJobs++
		r.BlockedScenes = append(r.BlockedScenes, scriptForecastBlock{
			ImpactJob: ImpactJob{Scene: scene.Scene, Job: id}, Subject: problem.Subject, Reason: problem.detail,
		})
		return nil
	}
	if job.EstimateMicros > math.MaxInt64-r.KnownMicros {
		return sceneProblem(ErrScriptForecastRange, scene.Scene, "shorten the priced durations to bring the project subtotal into range")
	}
	r.KnownMicros += job.EstimateMicros
	scene.KnownMicros += job.EstimateMicros
	scene.Jobs = append(scene.Jobs, job)
	return nil
}

func (v *Inspection) forecastPerformance(scene Scene, route strategyRoute, readings readingMatcher) (scriptForecastJob, error) {
	directionErr := ErrSeedDirection
	if route.Adapter == drama {
		directionErr = ErrDramaDirection
	}
	deliveries := scene.deliveries()
	var lines int64
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		if strings.TrimSpace(cue.Text) == "" || strings.TrimSpace(deliveries[cue.ID]) == "" {
			return scriptForecastJob{}, sceneProblem(directionErr, cue.ID, "supply canonical dialogue and delivery direction for this cue")
		}
		lines++
	}
	if lines == 0 {
		return scriptForecastJob{}, sceneProblem(directionErr, scene.Ref, "write at least one directed dialogue cue")
	}
	switch route.Adapter {
	case seedScene:
		duration, err := forecastSeedPerformance(scene, deliveries, readings)
		if err != nil {
			return scriptForecastJob{}, err
		}
		return forecastSeedDuration(performanceJob, duration)
	case drama:
		turns, err := v.directDramaPerformance(scene, route.Template, readings, nil, false)
		if err != nil {
			return scriptForecastJob{}, err
		}
		return forecastDramaTurns(performanceJob, turns)
	default:
		return scriptForecastJob{}, sceneProblem(ErrCompileStrategy, scene.Ref, "select an integrated Seed or layered Drama strategy")
	}
}

func forecastSeedPerformance(scene Scene, deliveries map[string]string, readings readingMatcher) (int64, error) {
	var duration seedPerformanceDuration
	var foregroundStart int64
	for _, cue := range scene.Cues {
		if cue.Kind == "music" {
			continue
		}
		if err := validateCueTiming(cue, &foregroundStart, ErrSeedDirection); err != nil {
			return 0, err
		}
		var reading string
		if cue.Kind == "dialogue" {
			var err error
			reading, _, err = seedReading(cue, deliveries[cue.ID], readings)
			if err != nil {
				return 0, err
			}
		}
		duration.add(cue, reading)
		if duration.overflow || duration.spokenAndPauses > maxSeedForecastMS {
			return 0, sceneProblem(ErrScriptForecastRange, cue.ID, "shorten the cue durations to price this performance")
		}
		if duration.latestSoundEnd > maxSeedForecastMS {
			return 0, sceneProblem(ErrScriptForecastRange, cue.ID, "move the cue earlier or shorten it to price this performance")
		}
	}
	return duration.milliseconds(), nil
}

type seedPerformanceDuration struct {
	spokenAndPauses int64
	latestSoundEnd  int64
	overflow        bool
}

// Timing has already been validated. Count the actual reading outside acting tags.
func (d *seedPerformanceDuration) add(cue Cue, reading string) {
	var added int64
	switch cue.Kind {
	case "dialogue":
		words := len(transcriptWords(projectSpeech(reading).text, 0))
		added = 500*int64(words) + 1000
	case "pause", "sfx":
		added = cue.DurationMS
	}
	if added > math.MaxInt64-d.spokenAndPauses {
		d.overflow = true
	} else {
		d.spokenAndPauses += added
	}
	if cue.StartMS != nil && (cue.Kind == "sfx" || cue.Kind == "ambience") {
		d.latestSoundEnd = max(d.latestSoundEnd, *cue.StartMS+cue.DurationMS)
	}
}

func (d seedPerformanceDuration) milliseconds() int64 {
	if d.overflow {
		return -1
	}
	return max(d.spokenAndPauses, d.latestSoundEnd)
}

func forecastSeedDuration(id string, ms int64) (scriptForecastJob, error) {
	job := scriptForecastJob{Job: id, Basis: "duration", DurationMS: max(0, ms)}
	if ms < 0 || ms > maxSeedForecastMS {
		return job, sceneProblem(ErrScriptForecastRange, id, "shorten the requested duration to price this job")
	}
	estimate := ms/1000*seedMicrosPerSecond + (ms%1000*seedMicrosPerSecond+999)/1000
	job.EstimateMicros, job.ReserveMicros = estimate, estimate+(estimate+1)/2
	return job, nil
}

func forecastDramaTurns(id string, turns []DramaTurn) (scriptForecastJob, error) {
	job := scriptForecastJob{Job: id, Basis: "utf8_bytes"}
	for _, turn := range turns {
		if int64(len(turn.Text)) > math.MaxInt64-job.UTF8Bytes {
			job.UTF8Bytes = 0
			return job, sceneProblem(ErrScriptForecastRange, id, "shorten the directed text to price this job")
		}
		job.UTF8Bytes += int64(len(turn.Text))
	}
	if job.UTF8Bytes > math.MaxInt64/dramaMicrosPerByte {
		return job, sceneProblem(ErrScriptForecastRange, id, "shorten the directed text to price this job")
	}
	job.EstimateMicros = job.UTF8Bytes * dramaMicrosPerByte
	job.ReserveMicros = job.EstimateMicros
	return job, nil
}
