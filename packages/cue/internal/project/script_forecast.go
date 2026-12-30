package project

import (
	"errors"
	"math"
	"slices"
	"strings"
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
}

type scriptForecastScene struct {
	Scene       string              `json:"scene"`
	Draft       bool                `json:"draft"`
	KnownMicros int64               `json:"known_micros"`
	Jobs        []scriptForecastJob `json:"jobs"`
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
		if err := v.forecastScene(&report, scene.Scene, strategy, readings); err != nil {
			return ScriptForecast{}, err
		}
	}
	if report.UnknownJobs == 0 {
		total := report.KnownMicros
		report.TotalMicros = &total
	}
	return report, nil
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

func (v *Inspection) forecastScene(report *ScriptForecast, scene Scene, strategy Strategy, readings readingMatcher) error {
	row := scriptForecastScene{Scene: scene.Ref, Draft: scene.Draft, Jobs: []scriptForecastJob{}}
	performance, err := v.forecastPerformance(scene, strategy.Performance, readings)
	voices := scene.speakingVoices()
	if reason := strategy.Performance.voiceBlocker(voices); reason != "" {
		err = sceneProblem(ErrSeedDirection, scene.Ref, reason)
	}
	if err := report.addForecastJob(&row, performanceJob, performance, err); err != nil {
		return err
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
