package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

func (r *ChangeRun) Scene(id string, base, observe bool) (InspectionScene, error) {
	id = strings.TrimPrefix(id, ScenePrefix)
	scene, err := r.view(base).Scene(id)
	if err == nil && observe {
		err = r.observe(scene.Ref)
	}
	return scene, err
}

func (r *ChangeRun) Scenes(base, observe bool) ([]InspectionScene, error) {
	if observe {
		if err := r.observe("scenes"); err != nil {
			return nil, err
		}
	}
	return r.view(base).Scenes()
}

func (r *ChangeRun) SceneIDs(base bool) ([]string, error) {
	stored, err := r.base.tx.orderedScenes(true, true)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(stored))
	for _, scene := range stored {
		ids = append(ids, strings.TrimPrefix(scene.Ref, ScenePrefix))
	}
	if !base {
		ids = append(ids, r.work.edits.newScenes...)
	}
	return ids, nil
}

func (r *ChangeRun) AddScene(id, title, source, revision, after string) error {
	if !catalogID.MatchString(id) {
		return invalidSceneID(id)
	}
	if strings.TrimSpace(title) == "" || !utf8.ValidString(title) {
		return sceneProblem(ErrInvalidScene, ScenePrefix+id, "supply a nonblank UTF-8 title")
	}
	if after != "" {
		anchor, err := r.Scene(after, false, false)
		if err != nil {
			return err
		}
		if anchor.Retired {
			return sceneProblem(ErrSceneRetired, anchor.Ref, "choose an active scene for after")
		}
		if err := r.observe(sceneMembershipPrefix + after); err != nil {
			return err
		}
	}
	scene := InspectionScene{
		Scene: Scene{
			SceneSummary: SceneSummary{Ref: ScenePrefix + id, Source: source, Draft: true},
			SceneScript:  SceneScript{Title: title, SourceRevision: revision},
		},
		Revision: r.work.Revision,
	}
	return r.work.addAuthoringScene(id, scene, after)
}

func (w *WorkingCopy) addAuthoringScene(id string, scene InspectionScene, after string) error {
	if old, err := w.Scene(id); !errors.Is(err, ErrSceneMissing) {
		if err != nil {
			return err
		}
		if old.Retired {
			return sceneProblem(ErrSceneRetired, old.Ref, "restore the scene before editing it")
		}
		return sceneProblem(ErrSceneConflict, old.Ref, "choose an unused scene ID")
	}
	if after != "" {
		if err := w.checkInsertionAgainstOverlaps(after); err != nil {
			return err
		}
	}
	if err := w.stageAuthoringScene(id, scene, true); err != nil {
		return err
	}
	w.edits.newScenes = append(w.edits.newScenes, id)
	if after != "" {
		w.edits.sceneAfter[id] = after
	}
	return nil
}

func (r *ChangeRun) SceneCitation(scene InspectionScene) (string, error) {
	if scene.SourceRevision != "" || scene.Source == "" {
		return scene.SourceRevision, nil
	}
	return r.base.tx.originalSourceRevision(scene.Source)
}

func (r *ChangeRun) SetSceneSource(id, ref, revision string) error {
	scene, err := r.work.editableScene(id)
	if err != nil {
		return err
	}
	current, err := r.SceneCitation(scene)
	if err != nil {
		return err
	}
	if scene.Source == ref && current == revision {
		return nil
	}
	scene.Source, scene.SourceRevision = ref, revision
	return r.work.stageAuthoringScene(id, scene, false)
}

func (r *ChangeRun) SetSceneField(id, field, value string) error {
	scene, err := r.work.editableScene(id)
	if err != nil {
		return err
	}
	if !utf8.ValidString(value) {
		return sceneProblem(ErrInvalidScene, scene.Ref, "supply UTF-8 "+field)
	}
	switch field {
	case "title":
		scene.Title = value
	case "beat":
		scene.Beat = value
	case "notes":
		scene.Notes = value
	}
	return r.work.stageAuthoringScene(id, scene, false)
}

func (r *ChangeRun) SetSceneLocation(id, name string, exterior bool) error {
	return r.work.SetSceneLocation(id, name, exterior)
}

func (r *ChangeRun) SetSceneRetired(id, reason string, retired bool) error {
	return r.work.SetSceneRetired(id, reason, retired)
}

func (v *Inspection) SceneBlockers(scene Scene, observeVoice func(string) error) ([]string, error) {
	blockers := []string{}
	if strings.TrimSpace(scene.Title) == "" {
		blockers = append(blockers, "title")
	}
	if scene.Source == "" {
		blockers = append(blockers, "source")
	}
	if strings.TrimSpace(scene.Beat) == "" {
		blockers = append(blockers, "beat")
	}
	var hasLine bool
	deliveries := scene.deliveries()
	for _, cue := range scene.Cues {
		if cue.Kind != "dialogue" {
			continue
		}
		hasLine = true
		if strings.TrimSpace(cue.Text) == "" {
			blockers = append(blockers, "text for "+cue.ID)
		}
		if strings.TrimSpace(deliveries[cue.ID]) != "" {
			continue
		}
		if observeVoice != nil && cue.Voice != "" {
			if err := observeVoice(VoicePrefix + cue.Voice); err != nil {
				return nil, err
			}
		}
		voice, err := v.Voice(cue.Voice)
		if err != nil && !errors.Is(err, ErrVoiceMissing) {
			return nil, err
		}
		if strings.TrimSpace(voice.Direction) == "" {
			blockers = append(blockers, "direction for "+cue.ID)
		}
	}
	if !hasLine {
		blockers = append(blockers, "spoken line")
	}
	return blockers, nil
}

func (r *ChangeRun) SceneBlockers(scene Scene, base bool) ([]string, error) {
	return r.view(base).SceneBlockers(scene, r.observe)
}

func (w *WorkingCopy) stageAuthoringScene(id string, scene InspectionScene, checkScript bool) error {
	blockers, err := w.SceneBlockers(scene.Scene, nil)
	if err != nil {
		return err
	}
	scene.Draft = len(blockers) != 0
	if checkScript {
		if err := w.validateSceneJobs(scene.Scene); err != nil {
			return err
		}
	}
	return w.stageScene(id, scene)
}

func (r *ChangeRun) AddVoice(id, name, direction, character string) (Voice, error) {
	return r.work.AddVoice(id, name, direction, character)
}

func (r *ChangeRun) Voice(id string, base, observe bool) (Voice, error) {
	voice, err := r.view(base).Voice(id)
	if err == nil && observe {
		err = r.observe(voice.Ref)
	}
	return voice, err
}

func (r *ChangeRun) Voices(base, observe bool) ([]string, error) {
	if observe {
		if err := r.observe("voices"); err != nil {
			return nil, err
		}
	}
	voices, err := r.base.tx.voices()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(voices))
	for _, voice := range voices {
		ids = append(ids, strings.TrimPrefix(voice.Ref, VoicePrefix))
	}
	if !base {
		ids = append(ids, r.work.edits.newVoices...)
	}
	return ids, nil
}

func (r *ChangeRun) SetVoiceField(id, field, value string) error {
	return r.work.setVoiceField(id, field, value)
}

func (w *WorkingCopy) setVoiceField(id, field, value string) error {
	voice, err := w.Voice(id)
	if err != nil {
		return err
	}
	switch field {
	case "name":
		voice.Name = value
	case "direction":
		voice.Direction = value
	case "character":
		voice.Character = value
	case "provider_voice":
		voice.FishID = value
	}
	if err := voice.validate(); err != nil {
		return sceneProblem(err, voice.Ref, "check the "+field+" field")
	}
	original, err := w.base.Voice(id)
	switch {
	case err == nil && voice == original:
		delete(w.edits.voices, id)
		w.approval = nil
	case err == nil || errors.Is(err, ErrVoiceMissing):
		w.stageVoice(id, voice, false)
	default:
		return err
	}
	return nil
}

func CueIndex(scene Scene, id string, line bool) (int, error) {
	i := slices.IndexFunc(scene.Cues, func(c Cue) bool { return c.ID == id && (!line || c.Kind == "dialogue") })
	if i == -1 {
		return -1, sceneProblem(ErrCueMissing, id, "choose an existing cue from this scene")
	}
	return i, nil
}

var ErrCueMissing = errors.New("cue is not in the scene")

type CuePosition struct {
	Before string
	After  string
}

func (p CuePosition) index(scene Scene, id string) (int, error) {
	if p.Before != "" && p.After != "" {
		return 0, sceneProblem(ErrInvalidScene, id, "use either before or after")
	}
	anchor := p.Before + p.After
	if anchor == "" {
		return len(scene.Cues), nil
	}
	i, err := CueIndex(scene, anchor, false)
	if err != nil {
		return 0, sceneProblem(ErrCueMissing, id, fmt.Sprintf("cue %q is not a position in this scene", anchor))
	}
	if p.After != "" {
		i++
	}
	return i, nil
}

func (w *WorkingCopy) validateAuthoringCue(cue Cue, delivery string) error {
	if err := cue.validate(false); err != nil {
		return err
	}
	if !utf8.ValidString(cue.Text) || !utf8.ValidString(cue.Description) || !utf8.ValidString(cue.Sound) || !utf8.ValidString(delivery) {
		return sceneProblem(ErrInvalidScene, cue.ID, "supply UTF-8 cue text and direction")
	}
	switch cue.Kind {
	case "dialogue":
		if _, err := w.Voice(cue.Voice); err != nil {
			if errors.Is(err, ErrVoiceMissing) {
				return sceneProblem(err, cue.ID, fmt.Sprintf("voice %q is unavailable", cue.Voice))
			}
			return err
		}
	case "sfx", "ambience", "music":
		if strings.TrimSpace(cue.Sound) == "" {
			return sceneProblem(ErrInvalidScene, cue.ID, "supply a nonblank sound name")
		}
	}
	return nil
}

func (r *ChangeRun) AddCue(id string, cue Cue, direction string, position CuePosition) error {
	scene, err := r.work.editableScene(id)
	if err != nil {
		return err
	}
	if _, err := CueIndex(scene.Scene, cue.ID, false); err == nil {
		return sceneProblem(ErrInvalidScene, cue.ID, "duplicate cue ID")
	}
	if err := r.work.validateAuthoringCue(cue, direction); err != nil {
		return err
	}
	i, err := position.index(scene.Scene, cue.ID)
	if err != nil {
		return err
	}
	scene.Cues = slices.Insert(slices.Clone(scene.Cues), i, cue)
	directions := scene.deliveries()
	if cue.Kind == "dialogue" && direction != "" {
		directions[cue.ID] = direction
	}
	scene.rebuildTurns(directions)
	return r.work.stageAuthoringScene(id, scene, true)
}

func (s *InspectionScene) rebuildTurns(directions map[string]string) {
	s.Turns = nil
	for _, cue := range s.Cues {
		if direction := directions[cue.ID]; cue.Kind == "dialogue" && direction != "" {
			s.Turns = append(s.Turns, Turn{Cue: cue.ID, Delivery: direction})
		}
	}
	if len(s.Cues) == 0 {
		s.Cues = nil
	}
}

func (r *ChangeRun) ChangeCue(sceneID, cueID, field, value string, position CuePosition) error {
	scene, err := r.work.editableScene(sceneID)
	if err != nil {
		return err
	}
	i, err := CueIndex(scene.Scene, cueID, false)
	if err != nil {
		return err
	}
	cue := scene.Cues[i]
	cues := slices.Clone(scene.Cues)
	directions := scene.deliveries()
	switch field {
	case "text":
		if cue.Kind == "dialogue" {
			cue.Text = value
		} else if cue.Kind == "pause" {
			return sceneProblem(ErrInvalidScene, cue.ID, "a pause has no text or sound description")
		} else {
			cue.Description = value
		}
		if err := r.work.validateAuthoringCue(cue, directions[cueID]); err != nil {
			return err
		}
		cues[i] = cue
	case "direction":
		if cue.Kind != "dialogue" || !utf8.ValidString(value) {
			return sceneProblem(ErrInvalidScene, cue.ID, "supply UTF-8 direction for a spoken line")
		}
		directions[cueID] = value
	case "remove":
		cues = slices.Delete(cues, i, i+1)
	case "move":
		if position.Before == cueID || position.After == cueID {
			return sceneProblem(ErrInvalidScene, cueID, "choose a different cue for the position")
		}
		scene.Cues = slices.Delete(cues, i, i+1)
		next, err := position.index(scene.Scene, cueID)
		if err != nil {
			return err
		}
		cues = slices.Insert(scene.Cues, next, cue)
	}
	scene.Cues = cues
	scene.rebuildTurns(directions)
	return r.work.stageAuthoringScene(sceneID, scene, true)
}
