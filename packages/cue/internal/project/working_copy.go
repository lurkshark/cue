package project

import "slices"

// WorkingCopy overlays private document edits on an open inspection snapshot.
type WorkingCopy struct {
	*Inspection
	base *Inspection
}

type workingEdits struct {
	scenes map[string]InspectionScene
	voices map[string]Voice
	bible  *string
}

func (v *Inspection) WorkingCopy() *WorkingCopy {
	view := *v
	view.edits = &workingEdits{
		scenes: make(map[string]InspectionScene),
		voices: make(map[string]Voice),
	}
	view.approval = nil
	return &WorkingCopy{Inspection: &view, base: v}
}

func (v *Inspection) Bible() (string, error) {
	if v.edits != nil && v.edits.bible != nil {
		return *v.edits.bible, nil
	}
	brief, err := v.tx.brief("")
	return brief.Text, err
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
	original, err := w.base.Scene(sceneID)
	if err != nil {
		return err
	}
	if original.Retired {
		return sceneProblem(ErrSceneRetired, original.Ref, "restore the scene before editing it")
	}
	scene, staged := w.edits.scenes[sceneID]
	if !staged {
		scene = original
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
	if slices.EqualFunc(scene.Cues, original.Cues, func(a, b Cue) bool { return a.Text == b.Text }) {
		delete(w.edits.scenes, sceneID)
	} else {
		w.edits.scenes[sceneID] = scene
	}
	w.approval = nil
	return nil
}

func (w *WorkingCopy) SetVoiceDirection(id, direction string) error {
	voice, err := w.base.Voice(id)
	if err != nil {
		return err
	}
	if err := validateDirection(voice, direction); err != nil {
		return err
	}
	if voice.Direction == direction {
		delete(w.edits.voices, id)
	} else {
		voice.Direction = direction
		w.edits.voices[id] = voice
	}
	w.approval = nil
	return nil
}

func (w *WorkingCopy) UpdateBrief(title, bible *string) error {
	if title != nil {
		if err := (Interview{}).validate([]Answer{{Field: "title", Value: *title}}, ""); err != nil {
			return sceneProblem(err, "title", "supply a nonblank UTF-8 working title")
		}
	}
	if bible != nil {
		original, err := w.base.Bible()
		if err != nil {
			return err
		}
		if !validBriefText(*bible) {
			return sceneProblem(ErrInvalidBrief, briefRef, "supply nonblank UTF-8 Markdown without NUL bytes")
		}
		w.edits.bible = nil
		if original != *bible {
			w.edits.bible = new(*bible)
		}
	}
	if title != nil {
		w.Title = *title
	}
	return nil
}

func (w *WorkingCopy) Impact() (ImpactSummary, error) {
	proposal := impactProposal{scenes: w.edits.scenes, voices: w.edits.voices}
	if w.Title != w.base.Title {
		proposal.fields = append(proposal.fields, "title")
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
	if len(proposal.fields) == 0 {
		return emptyImpact(), nil
	}
	ids, err := proposal.sceneIDs(w.tx)
	if err != nil {
		return ImpactSummary{}, err
	}
	return w.project.compareImpact(w.tx, proposal, ids)
}

func (w *WorkingCopy) changed() bool {
	return w.Title != w.base.Title || len(w.edits.scenes) != 0 || len(w.edits.voices) != 0 || w.edits.bible != nil
}
