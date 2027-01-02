package project

import (
	"errors"
	"maps"
	"reflect"
	"slices"
)

// WorkingCopy overlays private document edits on an open inspection snapshot.
type WorkingCopy struct {
	*Inspection
	base          *Inspection
	impactCompile CompileOptions
}

func (w *WorkingCopy) SetImpactCompileOptions(options CompileOptions) {
	w.impactCompile = options
}

func (w *WorkingCopy) snapshot() *WorkingCopy {
	view := *w.Inspection
	edits := *w.edits
	edits.scenes = maps.Clone(edits.scenes)
	edits.sceneCueNumbers = maps.Clone(edits.sceneCueNumbers)
	for id, scene := range edits.scenes {
		scene.Cues = slices.Clone(scene.Cues)
		scene.Turns = slices.Clone(scene.Turns)
		edits.scenes[id] = scene
	}
	edits.voices = maps.Clone(edits.voices)
	edits.references = slices.Clone(edits.references)
	edits.membership = maps.Clone(edits.membership)
	edits.newScenes = slices.Clone(edits.newScenes)
	edits.sceneAfter = maps.Clone(edits.sceneAfter)
	edits.newVoices = slices.Clone(edits.newVoices)
	edits.briefAnswers = maps.Clone(edits.briefAnswers)
	edits.strategies = slices.Clone(edits.strategies)
	edits.readings = maps.Clone(edits.readings)
	edits.glossaryNotes = slices.Clone(edits.glossaryNotes)
	edits.performance = maps.Clone(edits.performance)
	edits.scriptEdits = maps.Clone(edits.scriptEdits)
	edits.repairLinks = maps.Clone(edits.repairLinks)
	edits.issues = maps.Clone(edits.issues)
	edits.issueChanges = slices.Clone(edits.issueChanges)
	edits.sounds = maps.Clone(edits.sounds)
	edits.newSounds = slices.Clone(edits.newSounds)
	edits.scriptTakes = slices.Clone(edits.scriptTakes)
	edits.reusedRequests = maps.Clone(edits.reusedRequests)
	edits.scriptSounds = slices.Clone(edits.scriptSounds)
	edits.takeSelections = maps.Clone(edits.takeSelections)
	edits.takeMarks = maps.Clone(edits.takeMarks)
	for ref, marks := range edits.takeMarks {
		edits.takeMarks[ref] = maps.Clone(marks)
	}
	edits.takeTranscripts = slices.Clone(edits.takeTranscripts)
	edits.placements = maps.Clone(edits.placements)
	edits.placementMixes = maps.Clone(edits.placementMixes)
	view.edits, view.approval = &edits, nil
	return &WorkingCopy{Inspection: &view, base: w.base, impactCompile: w.impactCompile}
}

type workingEdits struct {
	sceneCueNumbers map[string]string

	scriptProgram    *scriptProgramPlan
	scriptSceneOrder []string

	scriptTakes    []Take
	reusedRequests map[string]compiledRequestInputs
	scriptSounds   []Sound
	takeSelections map[string]takeSelection
	references     []stagedVoiceReference
	program        *ProgramPlan
	programRepair  *programRepair
	scenes         map[string]InspectionScene
	voices         map[string]Voice
	membership     map[string]SceneEvent
	newScenes      []string
	sceneAfter     map[string]string
	newVoices      []string
	bible          *string
	briefAnswers   map[string]string
	strategy       string
	strategies     []Strategy
	readings       map[string]*string
	glossaryNotes  []PronunciationNote
	performance    map[string]stagedPerformance
	scriptEdits    map[string]stagedScriptEdit
	repairLinks    map[string]string
	issues         map[string]Issue
	issueChanges   []issueChange
	sounds         map[string]stagedSound
	newSounds      []string
	placements     map[string]stagedPlacements
	placementMixes map[string]stagedPlacementMix

	scriptMixSettings map[string]SceneMixSettings

	takeMarks       map[string]map[string]TakeMark
	takeTranscripts []stagedTranscript
}

func (v *Inspection) WorkingCopy() *WorkingCopy {
	view := *v
	view.edits = &workingEdits{
		scenes:         make(map[string]InspectionScene),
		sceneAfter:     make(map[string]string),
		voices:         make(map[string]Voice),
		membership:     make(map[string]SceneEvent),
		performance:    make(map[string]stagedPerformance),
		scriptEdits:    make(map[string]stagedScriptEdit),
		repairLinks:    make(map[string]string),
		issues:         make(map[string]Issue),
		sounds:         make(map[string]stagedSound),
		placements:     make(map[string]stagedPlacements),
		placementMixes: make(map[string]stagedPlacementMix),
		briefAnswers:   make(map[string]string),
		readings:       make(map[string]*string),
	}
	view.edits.scriptMixSettings = make(map[string]SceneMixSettings)
	view.approval = nil
	return &WorkingCopy{Inspection: &view, base: v}
}

func (v *Inspection) Line(sceneID, cueID string) (Cue, error) {
	scene, err := v.Scene(sceneID)
	if err != nil {
		return Cue{}, err
	}
	i, err := dialogueIndex(scene.Scene, cueID)
	if err != nil {
		return Cue{}, err
	}
	return scene.Cues[i], nil
}

func (w *WorkingCopy) SetLineText(sceneID, cueID, text string) error {
	scene, err := w.editableScene(sceneID)
	if err != nil {
		return err
	}
	i, err := dialogueIndex(scene.Scene, cueID)
	if err != nil {
		return err
	}
	if err := validateDialogueText(scene.Scene, cueID, text); err != nil {
		return err
	}
	if scene.Cues[i].Text == text {
		return nil
	}
	scene.Cues = slices.Clone(scene.Cues)
	scene.Cues[i].Text = text
	return w.stageScene(sceneID, scene)
}

func (w *WorkingCopy) SetVoiceDirection(id, direction string) error {
	return w.setVoiceField(id, "direction", direction)
}

func (w *WorkingCopy) stageVoice(id string, voice Voice, added bool) {
	w.edits.voices[id] = voice
	if added {
		w.edits.newVoices = append(w.edits.newVoices, id)
	}
	w.approval = nil
}

func (w *WorkingCopy) stageScene(id string, scene InspectionScene) error {
	original, err := w.base.Scene(id)
	if err != nil && !errors.Is(err, ErrSceneMissing) {
		return err
	}
	for _, cue := range scene.Cues {
		w.rememberCueID(id, cue.ID)
	}
	// Membership is staged independently of document revisions.
	scene.Retired = original.Retired
	if err == nil && scene.SceneSummary == original.SceneSummary && reflect.DeepEqual(scene.SceneScript, original.SceneScript) {
		delete(w.edits.scenes, id)
	} else {
		w.edits.scenes[id] = scene
	}
	w.approval = nil
	return nil
}

func (w *WorkingCopy) Impact() (ImpactSummary, error) {
	scenes, err := w.proposedScenes()
	if err != nil {
		return ImpactSummary{}, err
	}
	proposal := impactProposal{
		scenes: scenes, voices: w.edits.voices, strategy: w.edits.strategy,
		newScenes: w.edits.newScenes, newVoices: w.edits.newVoices,
		performance: w.edits.performance, placements: w.edits.placements,
		compile: w.impactCompile,
	}
	if w.Title != w.base.Title {
		proposal.fields = append(proposal.fields, "title")
	}
	for _, field := range briefFields[1:] {
		if _, changed := w.edits.briefAnswers[field.key]; changed {
			proposal.fields = append(proposal.fields, field.key)
		}
	}
	if len(w.edits.scenes) != 0 {
		proposal.fields = append(proposal.fields, "text")
	}
	if len(w.edits.voices) != 0 {
		proposal.fields = append(proposal.fields, "direction")
	}
	if w.edits.bible != nil {
		proposal.fields = append(proposal.fields, "bible")
	}
	if len(w.edits.membership) != 0 {
		proposal.fields = append(proposal.fields, "membership")
	}
	if w.edits.strategy != "" {
		definition, err := w.strategy(w.edits.strategy)
		if err != nil {
			return ImpactSummary{}, err
		}
		proposal.definition = &definition
		proposal.fields = append(proposal.fields, "strategy")
	}
	if len(proposal.performance) != 0 {
		proposal.fields = append(proposal.fields, "edit")
	}
	var placementsChanged, envelopesChanged, layersChanged bool
	for _, settings := range w.edits.placements {
		placementsChanged = placementsChanged || settings.placementsChanged()
		envelopesChanged = envelopesChanged || settings.envelopesChanged()
		layersChanged = layersChanged || settings.layersChanged()
	}
	if placementsChanged {
		proposal.fields = append(proposal.fields, "placements")
	}
	if envelopesChanged {
		proposal.fields = append(proposal.fields, "envelopes")
	}
	if layersChanged {
		proposal.fields = append(proposal.fields, "layers")
	}
	summary := EmptyImpact()
	if len(proposal.fields) != 0 {
		ids, err := proposal.sceneIDs(w.tx)
		if err != nil {
			return ImpactSummary{}, err
		}
		summary, err = w.project.compareImpact(w.tx, proposal, ids)
		if err != nil {
			return ImpactSummary{}, err
		}
	}
	summary.AddedSounds = slices.Clone(w.edits.newSounds)
	if len(w.edits.strategies) != 0 {
		summary.ChangedFields = append(summary.ChangedFields, "strategies")
	}
	for _, reference := range w.edits.references {
		if !reference.changed {
			continue
		}
		field := "listening_sample"
		if reference.purpose == GenerationPurpose {
			field = "generation_reference"
		}
		if !slices.Contains(summary.ChangedFields, field) {
			summary.ChangedFields = append(summary.ChangedFields, field)
		}
		voice := VoicePrefix + reference.voice
		if !slices.Contains(summary.AffectedVoices, voice) {
			summary.AffectedVoices = append(summary.AffectedVoices, voice)
		}
	}
	summary.UnresolvedPlacements, err = w.UnresolvedPlacements()
	if err != nil {
		return summary, err
	}
	summary.UnresolvedProgramOverrides, err = w.unresolvedProgramOverrides()
	if w.HasProgramChanges() {
		summary.ChangedFields = append(summary.ChangedFields, "program")
	}
	return summary, err
}

func (w *WorkingCopy) changed() bool {
	return w.documentsChanged() || len(w.edits.performance) != 0 || w.HasSoundChanges() || w.HasMixSettingsChanges() || w.HasProgramChanges() ||
		w.referenceChanges()
}

func (w *WorkingCopy) documentsChanged() bool {
	return w.Title != w.base.Title || w.edits.documentsChanged()
}

func (edits *workingEdits) documentsChanged() bool {
	return len(edits.scenes) != 0 || len(edits.voices) != 0 || len(edits.membership) != 0 ||
		edits.bible != nil || len(edits.briefAnswers) != 0 || edits.strategy != "" || len(edits.strategies) != 0 ||
		len(edits.readings) != 0 || len(edits.glossaryNotes) != 0
}
