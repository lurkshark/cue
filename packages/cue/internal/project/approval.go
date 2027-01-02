package project

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const scriptPrefix = "script:"

// A view derives approval inputs and verdicts from one committed catalog snapshot.
type approvalView struct {
	project           *Project
	tx                *catalogTx
	strategy          Strategy
	selections        map[string]map[string]string
	readings          readingMatcher
	scenes            map[string]approvalScene
	statuses          map[string]ApprovalStatus
	voiceEdits        map[string]Voice
	sceneEdits        map[string]InspectionScene
	performanceEdits  map[string]stagedPerformance
	placementEdits    map[string]stagedPlacements
	generation        *generationChange
	policy            string
	pending           []DecisionPreview
	takeEdits         map[string]Take
	stagedMixSettings map[string]SceneMixSettings
	stagedTrackEdits  map[string]stagedScriptEdit
	voiceAssets       *ChangeRun
}

type approvalScene struct {
	Scene
	revision   string
	voices     []string
	spoken     []string
	jobs       []string
	jobBlocker string
}

func (p *Project) approvalView(tx *catalogTx) (*approvalView, error) {
	view := &approvalView{project: p, tx: tx, scenes: make(map[string]approvalScene), statuses: make(map[string]ApprovalStatus)}
	if tx == nil {
		return view, nil
	}
	var err error
	view.strategy, view.selections, err = tx.recordingState()
	if err != nil {
		return nil, err
	}
	readings, err := tx.pronunciations()
	if err != nil {
		return nil, err
	}
	view.readings = compileReadings(readings)
	interview, err := tx.interview()
	view.policy = interview.Policy().Policy
	return view, err
}

func (v *approvalView) withEdits(scenes map[string]InspectionScene, voices map[string]Voice) *approvalView {
	next := *v
	next.scenes = make(map[string]approvalScene)
	next.statuses = make(map[string]ApprovalStatus)
	next.sceneEdits = scenes
	next.voiceEdits = voices
	return &next
}

func (v *approvalView) scene(id string) (approvalScene, error) {
	if scene, found := v.scenes[id]; found {
		return scene, nil
	}
	doc, edited := v.sceneEdits[id]
	if !edited {
		stored, err := v.tx.scene(id)
		if err != nil {
			return approvalScene{}, err
		}
		doc, err = stored.inspectionScene()
		if err != nil {
			return approvalScene{}, err
		}
	}
	scene := v.describeScene(doc.Scene, doc.Revision)
	v.scenes[id] = scene
	return scene, nil
}

func (v *approvalView) describeScene(doc Scene, revision string) approvalScene {
	scene := approvalScene{Scene: doc, revision: revision, spoken: spokenScript(doc, v.readings)}
	for _, cue := range doc.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		if cue.Voice != "" && !slices.Contains(scene.voices, cue.Voice) {
			scene.voices = append(scene.voices, cue.Voice)
		}
	}
	if v.strategy.Layout == "" {
		scene.jobBlocker = "Freeze the production brief to establish the required recording jobs."
	} else {
		var err error
		scene.jobs, err = recordingJobs(doc, v.strategy)
		if err != nil {
			scene.jobBlocker = err.Error()
		}
	}
	return scene
}

func (v *approvalView) status(target string) (ApprovalStatus, error) {
	if status, found := v.statuses[target]; found {
		return status, nil
	}
	status := ApprovalStatus{Target: target, Blockers: []string{}}
	kind, id, err := decisionTarget(target)
	if err != nil {
		return status, err
	}
	switch kind {
	case "voice":
		err = v.voiceInputs(id, &status)
	case "take":
		err = v.takeInputs(target, &status)
	case "script", "scene":
		err = v.sceneInputs(id, kind == "script", &status)
	}
	if err != nil {
		return status, err
	}
	if err := v.tx.applyDecisions(v.project.initial.Project, &status, v.policy == "consultative"); err != nil {
		return status, err
	}
	for _, event := range v.pending {
		if event.Target != target || event.Version != status.inputs {
			continue
		}
		switch event.Verdict {
		case "approve":
			status.State, status.staleApproval = ApprovalApproved, false
		case "revise":
			status.State = ApprovalRevisionRequested
		}
	}
	v.statuses[target] = status
	return status, nil
}

func (v *approvalView) voiceInputs(id string, status *ApprovalStatus) error {
	voice, edited := v.voiceEdits[id]
	if !edited {
		var err error
		voice, err = v.tx.requireVoice(id)
		if err != nil {
			return err
		}
	}
	key := []string{voice.VoiceRevision, voice.Name, voice.Direction, voice.Character, voice.FishID}
	if strings.TrimSpace(voice.Name) == "" || strings.TrimSpace(voice.Direction) == "" {
		status.Blockers = append(status.Blockers, "Complete the voice card's name and direction.")
	}
	samples, err := v.tx.listeningSamples(id)
	if err != nil {
		return err
	}
	if v.voiceAssets != nil {
		samples = v.voiceAssets.appendVoiceSamples(id, samples)
	}
	for _, sample := range samples {
		key = append(key, sample.SourceDigest)
		if err := v.project.verifyMedia(v.voiceAudioFilename(sample.filename()), sample.SourceDigest); err != nil {
			status.Blockers = append(status.Blockers, "Restore the damaged listening sample "+sample.SourceDigest+".")
		}
	}
	revision, err := v.tx.generationReferenceVersion(id, true)
	if err != nil {
		return err
	}
	ref, filename, err := v.tx.generationBinding(id, v.generation)
	if err != nil {
		return err
	}
	if v.generation != nil && v.generation.voice == id {
		revision = v.generation.revision
	}
	if v.voiceAssets != nil {
		if edit, ok := v.voiceAssets.voiceGeneration[id]; ok && !edit.Renewal {
			revision = fingerprint(revision, edit)
			ref, filename = nil, ""
			if edit.Grant.Digest != "" {
				ref, filename = &edit.Grant, edit.Grant.filename()
			}
		}
	}
	key = append(key, revision)
	if ref != nil {
		if v.project.verifyMedia(v.voiceAudioFilename(filename), ref.Digest) != nil {
			status.Blockers = append(status.Blockers, "Restore the damaged generation reference "+ref.Digest+".")
		}
		if ref.SourceFormat != "" {
			original := voiceSampleAsset(id, ref.SourceDigest, ref.SourceFormat)
			if v.project.verifyMedia(v.voiceAudioFilename(original.name()), original.Digest) != nil {
				status.Blockers = append(status.Blockers, "Restore the original generation recording "+ref.SourceDigest+".")
			}
		}
	}
	status.inputs = fingerprint(key, status.Blockers)
	return nil
}

func (v *approvalView) voiceAudioFilename(name string) string {
	if v.voiceAssets != nil {
		if stage := v.voiceAssets.audioStages[name]; stage != "" {
			return stage
		}
	}
	return name
}

func (v *approvalView) approvalTake(target string) (Take, error) {
	if take, staged := v.takeEdits[target]; staged {
		return take, nil
	}
	return v.tx.requireTake(target)
}

func (v *approvalView) takeInputs(target string, status *ApprovalStatus) error {
	take, err := v.approvalTake(target)
	if err != nil {
		return err
	}
	id := strings.TrimPrefix(take.Scene, ScenePrefix)
	scene, err := v.scene(id)
	if err != nil {
		return err
	}
	status.retired = scene.Retired
	if scene.Retired || scene.Draft {
		status.Blockers = append(status.Blockers, "Use a ready, active scene to approve this take.")
	}
	if !slices.Contains(scene.jobs, take.Job) {
		status.Blockers = append(status.Blockers, "The scene has no current recording job "+take.Job+".")
	}
	// Ingest decodes the entire original. Matching its digest also verifies
	// that approval is still evaluating those same usable bytes.
	if take.revision != "" {
		if err := v.project.verifyOriginal(take); err != nil {
			status.Blockers = append(status.Blockers, "Restore the intact original for "+target+" to verify its digest.")
		}
	}

	jobScript, spoken := scene.recordingScript(take.Job, v.strategy)
	snapshot := scene.scriptSnapshot(take.Job)
	status.takeScript = &snapshot
	status.inputs = fingerprint(take.Scene, take.Job, v.strategy.recordingDependency(scene.Cues, take.Job), take.Digest, scene.Source, jobScript, spoken, status.Blockers)
	return nil
}

func (scene approvalScene) recordingScript(job string, strategy Strategy) (SceneScript, []string) {
	// Layered sound takes depend on their own sound cue. Performances cover the
	// spoken lines and direction, plus the sounds when the strategy is integrated.
	jobScript := scene.SceneScript
	var spoken []string
	if job != performanceJob {
		jobScript = SceneScript{}
		for _, cue := range scene.Cues {
			if cue.ID == job && isTimingSound(cue) {
				jobScript.Cues = []Cue{cue}
				break
			}
		}
	} else {
		spoken = scene.spoken
		if strategy.Layout == layeredLayout {
			jobScript.Cues = slices.DeleteFunc(slices.Clone(jobScript.Cues), isTimingSound)
		}
	}
	return jobScript, spoken
}

func (v *approvalView) sceneInputs(id string, script bool, status *ApprovalStatus) error {
	scene, err := v.scene(id)
	if err != nil {
		return err
	}
	status.sceneRevision, status.retired = scene.revision, scene.Retired
	if script {
		if scene.Draft {
			status.Blockers = append(status.Blockers, draftStatus(scene.Scene).Blockers...)
		} else {
			doc := sceneInput{SceneScript: scene.SceneScript, Source: scene.Source}
			if err := doc.validateWithVoices(v.tx, scene.Ref, true, v.voiceEdits); err != nil {
				status.Blockers = append(status.Blockers, err.Error())
			}
		}
		if scene.Retired {
			status.Blockers = append(status.Blockers, "Restore the scene to return it to active work.")
		}
		status.inputs = fingerprint(scene.revision, scene.SceneSummary, scene.SceneScript, scene.spoken, status.Blockers)
		return nil
	}

	dependencies := []string{v.strategy.layoutKey(), scene.jobBlocker}
	if scene.jobBlocker != "" {
		status.Blockers = append(status.Blockers, scene.jobBlocker)
	}
	requireApproval := func(target string) error {
		input, err := v.status(target)
		if err != nil {
			return err
		}
		// An upstream verdict gates approval. Its event history belongs to
		// that target, so recording a decision there cannot consume this token.
		dependencies = append(dependencies, target, input.inputs)
		if input.State != ApprovalApproved {
			status.Blockers = append(status.Blockers, "Approve "+target+" for its current inputs.")
		}
		status.Blockers = append(status.Blockers, input.Blockers...)
		return nil
	}
	if err := requireApproval(scriptPrefix + id); err != nil {
		return err
	}
	for _, voice := range scene.voices {
		if err := requireApproval(VoicePrefix + voice); err != nil {
			return err
		}
	}
	for _, job := range scene.jobs {
		take := v.selections[id][job]
		dependencies = append(dependencies, job, take)
		if take == "" {
			status.Blockers = append(status.Blockers, "Select a usable recording for "+job+".")
			continue
		}
		if err := requireApproval(TakePrefix + take); err != nil {
			return err
		}
	}
	if v.strategy.Layout == integratedLayout {
		if staged, ok := v.performanceEdits[id]; ok {
			dependencies = append(dependencies, "staged edit", staged.audio.Metadata().Digest)
		} else {
			edit, err := v.tx.performanceEdit("scene_id", id)
			if err != nil {
				return err
			}
			if edit != nil {
				dependencies = append(dependencies, edit.Ref, edit.Digest)
				if err := v.project.verifyMedia(editWAVName(edit.Ref), edit.Digest); err != nil {
					status.Blockers = append(status.Blockers, "Restore the intact edited audio for "+edit.Ref+".")
					dependencies = append(dependencies, "unavailable edit")
				}
			}
		}
	}
	if staged, changed := v.placementEdits[id]; changed {
		dependencies = append(dependencies, "staged mix", fingerprint(staged.current))
	} else {
		mix, err := v.tx.placementMix("scene_id", id)
		if err != nil {
			return err
		}
		if mix != nil {
			dependencies = append(dependencies, mix.ref, mix.digest)
			if err := v.project.verifyMedia(placementMixWAV(mix.digest), mix.digest); err != nil {
				status.Blockers = append(status.Blockers, "Restore the intact scene mix for "+mix.ref+".")
				dependencies = append(dependencies, "unavailable scene mix")
			}
		}
	}
	record, err := v.tx.scriptMixRecord("scene_id", id)
	if err != nil {
		return err
	}
	currentMix := record
	if v.voiceAssets != nil {
		currentMix, err = v.voiceAssets.soundRecord(id, false)
		if err != nil {
			return err
		}
	}
	findings, err := v.unfinishedSceneAt(id, currentMix)
	if err != nil {
		return err
	}
	for _, item := range findings {
		status.Blockers = append(status.Blockers, fmt.Sprintf("%s (%s). %s", item.Job, item.Take, item.Reason))
	}
	dependencies = append(dependencies, record.Revision, record.Ref)
	edit, err := v.tx.scriptEditVersion(id)
	if err != nil {
		return err
	}
	dependencies = append(dependencies, edit)
	if staged, ok := v.stagedMixSettings[id]; ok {
		dependencies = append(dependencies, fingerprint(staged))
	}
	for _, job := range scene.jobs {
		if staged, ok := v.stagedTrackEdits[scriptEditKey(id, job)]; ok {
			dependencies = append(dependencies, fingerprint(staged.savedPerformanceEdit))
		}
	}
	// Accepting a take can clear a finding for the same scene inputs.
	status.inputs = fingerprint(dependencies)
	return nil
}

func (v *approvalView) sceneTargets(id string) ([]string, error) {
	scene, err := v.scene(id)
	if err != nil {
		return nil, err
	}
	targets := []string{scriptPrefix + id}
	for _, voice := range scene.voices {
		targets = append(targets, VoicePrefix+voice)
	}
	selected := v.selections[id]
	for _, job := range scene.jobs {
		if take := selected[job]; take != "" {
			targets = append(targets, TakePrefix+take)
		}
	}
	for _, job := range slices.Sorted(maps.Keys(selected)) {
		if !slices.Contains(scene.jobs, job) {
			targets = append(targets, TakePrefix+selected[job])
		}
	}
	return append(targets, scene.Ref), nil
}

func (v *approvalView) statusesFor(targets []string) ([]ApprovalStatus, error) {
	statuses := make([]ApprovalStatus, 0, len(targets))
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if seen[target] {
			continue
		}
		seen[target] = true
		status, err := v.status(target)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func (v *approvalView) projectStatuses(state Production) ([]ApprovalStatus, error) {
	targets, err := v.projectTargets(state)
	if err != nil {
		return nil, err
	}
	return v.statusesFor(targets)
}

func (v *approvalView) projectTargets(state Production) ([]string, error) {
	var targets []string
	for _, voice := range state.Voices {
		targets = append(targets, voice.Ref)
	}
	active := make(map[string]bool, len(state.Scenes))
	for _, scene := range state.Scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		active[id] = true
		related, err := v.sceneTargets(id)
		if err != nil {
			return nil, err
		}
		targets = append(targets, related...)
	}
	if v.tx != nil && v.tx.hasRecordings {
		rows, err := v.tx.Query(`SELECT id, scene_id FROM recording_takes WHERE job NOT GLOB ? ORDER BY rowid`, JobPrefix+"*")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, scene string
			if err := rows.Scan(&id, &scene); err != nil {
				return nil, err
			}
			if active[scene] {
				targets = append(targets, TakePrefix+id)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

func fingerprint(values ...any) string {
	// Inputs are strings and typed catalog records. JSON frames the components
	// unambiguously even when supplied text contains delimiters or line endings.
	body, err := json.Marshal(values)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(body))
}
