package project

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrVoiceConflict = errors.New("voice ID is already in use")

func (w *WorkingCopy) SetStrategy(id string) error {
	strategy, err := w.strategy(id)
	if err != nil {
		return err
	}
	base, err := w.tx.authoringStrategy()
	if err != nil {
		return err
	}
	current := w.edits.strategy
	if current == "" {
		current = base
	}
	if id == current {
		return nil
	}
	scenes, err := w.Scenes()
	if err != nil {
		return err
	}
	for _, scene := range scenes {
		if err := validateSceneStrategy(scene.Scene, strategy); err != nil {
			return err
		}
	}
	w.edits.strategy = id
	if id == base {
		w.edits.strategy = ""
	}
	w.approval = nil
	return nil
}

func (w *WorkingCopy) AddVoice(id, name, direction, character string) (Voice, error) {
	if !catalogID.MatchString(id) {
		return Voice{}, sceneProblem(ErrVoiceID, id, "use a bare catalog ID")
	}
	if _, err := w.Voice(id); !errors.Is(err, ErrVoiceMissing) {
		if err == nil {
			err = sceneProblem(ErrVoiceConflict, id, "choose an unused voice ID")
		}
		return Voice{}, err
	}
	voice := Voice{
		VoiceSummary: VoiceSummary{Ref: VoicePrefix + id, Name: name, VoiceRevision: w.Revision},
		Direction:    direction, Character: character,
	}
	if err := voice.validate(); err != nil {
		return Voice{}, sceneProblem(err, id, "supply a name and direction")
	}
	w.stageVoice(id, voice, true)
	return voice, nil
}

func (w *WorkingCopy) editableScene(id string) (InspectionScene, error) {
	scene, err := w.Scene(id)
	if err == nil && scene.Retired {
		err = sceneProblem(ErrSceneRetired, scene.Ref, "restore the scene before editing it")
	}
	return scene, err
}

func (w *WorkingCopy) SetSceneLocation(id, name string, exterior bool) error {
	scene, err := w.editableScene(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" || !utf8.ValidString(name) {
		return sceneProblem(ErrInvalidScene, scene.Ref, "supply a nonblank UTF-8 location name")
	}
	scene.Location = name
	scene.Exterior = &exterior
	return w.stageScene(id, scene)
}

func (w *WorkingCopy) validateSceneJobs(scene Scene) error {
	id := w.edits.strategy
	if id == "" {
		var err error
		id, err = w.tx.authoringStrategy()
		if err != nil || id == "" {
			return err
		}
	}
	strategy, err := w.strategy(id)
	if err != nil {
		return err
	}
	return validateSceneStrategy(scene, strategy)
}

func (w *WorkingCopy) SetSceneRetired(id, reason string, retire bool) error {
	if !catalogID.MatchString(id) {
		return invalidSceneID(id)
	}
	if err := validateSceneReason(ScenePrefix+id, reason); err != nil {
		return err
	}
	scene, err := w.Scene(id)
	if err != nil {
		return err
	}
	action, err := sceneMembershipAction(scene.Ref, scene.Retired, retire)
	if err != nil {
		return err
	}
	if !retire {
		if err := w.validateRosterJoins(id); err != nil {
			return err
		}
		if err := w.validateSceneJobs(scene.Scene); err != nil {
			return err
		}
	}
	w.stageMembership(id, action, reason)
	return nil
}

func (w *WorkingCopy) stageMembership(id, action, reason string) {
	if _, staged := w.edits.membership[id]; staged {
		// Returning to the original membership cancels the staged transition.
		delete(w.edits.membership, id)
	} else {
		w.edits.membership[id] = SceneEvent{Action: action, Reason: reason}
	}
	w.approval = nil
}

type ScriptCueSummary struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type ScriptSummary struct {
	Cues     []ScriptCueSummary `json:"cues"`
	Roles    []string           `json:"roles"`
	Blockers []string           `json:"blockers"`
}

func (s Scene) ScriptSummary() ScriptSummary {
	summary := ScriptSummary{
		Cues: make([]ScriptCueSummary, 0, len(s.Cues)), Roles: []string{}, Blockers: []string{},
	}
	seen := make(map[string]bool)
	for _, cue := range s.Cues {
		summary.Cues = append(summary.Cues, ScriptCueSummary{ID: cue.ID, Kind: cue.Kind})
		if cue.Kind == "dialogue" && cue.Voice != "" && !seen[cue.Voice] {
			seen[cue.Voice] = true
			summary.Roles = append(summary.Roles, cue.Voice)
		}
	}
	if s.Draft {
		summary.Blockers = draftStatus(s).Blockers
	}
	return summary
}
