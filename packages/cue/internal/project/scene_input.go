package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type sceneInput struct {
	SceneScript
	Source string `json:"source"`
	Draft  bool   `json:"draft"`
}

func (s Scene) Document() sceneInput {
	return sceneInput{SceneScript: s.SceneScript, Source: s.Source, Draft: s.Draft}
}

func decodeSceneInput(body []byte, subject string) (sceneInput, error) {
	if !utf8.Valid(body) {
		return sceneInput{}, sceneProblem(ErrInvalidScene, subject, "the file must be UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var doc *sceneInput
	if err := dec.Decode(&doc); err != nil {
		return sceneInput{}, sceneProblem(ErrInvalidScene, subject, err.Error())
	}
	if _, err := dec.Token(); doc == nil || err != io.EOF {
		return sceneInput{}, sceneProblem(ErrInvalidScene, subject, "expected a single JSON object")
	}
	// The stored script omits empty lists. Compare them the same way in previews.
	if len(doc.Cues) == 0 {
		doc.Cues = nil
	}
	if len(doc.Turns) == 0 {
		doc.Turns = nil
	}
	return *doc, nil
}

func (doc sceneInput) validate(c *catalogTx, ref string, imported bool) error {
	return doc.validateWithVoices(c, ref, imported, nil)
}

func (doc sceneInput) validateWithVoices(c *catalogTx, ref string, imported bool, staged map[string]Voice) error {
	if doc.Source != "" || !doc.Draft || !imported {
		if err := c.requireSceneSource(doc.Source); err != nil {
			return err
		}
	}
	if !doc.Draft && (strings.TrimSpace(doc.Title) == "" || strings.TrimSpace(doc.Beat) == "") {
		return sceneProblem(ErrInvalidScene, ref, "a ready scene needs a nonblank title and beat")
	}

	cueIDs := make(map[string]bool, len(doc.Cues))
	spoken := make(map[string]bool)
	voices := make(map[string]Voice)
	for _, cue := range doc.Cues {
		if cueIDs[cue.ID] {
			return sceneProblem(ErrInvalidScene, cue.ID, "duplicate cue ID")
		}
		cueIDs[cue.ID] = true
		if err := cue.validate(doc.Draft); err != nil {
			return err
		}
		if cue.Kind == "dialogue" {
			spoken[cue.ID] = true
			if _, known := voices[cue.Voice]; !known && cue.Voice != "" {
				voice, staged := staged[cue.Voice]
				if !staged {
					var err error
					voice, err = c.sceneVoice(cue.Voice)
					if err != nil {
						return err
					}
				}
				voices[cue.Voice] = voice
			}
		}
	}

	turns := make(map[string]bool, len(doc.Turns))
	for _, turn := range doc.Turns {
		if !spoken[turn.Cue] || turns[turn.Cue] {
			return sceneProblem(ErrInvalidScene, turn.Cue, "each turn must refer to a different dialogue cue")
		}
		turns[turn.Cue] = true
	}
	if doc.Draft {
		return nil
	}
	if len(spoken) == 0 {
		return sceneProblem(ErrInvalidScene, ref, "a ready scene needs at least one dialogue cue")
	}
	deliveries := doc.deliveries()
	for _, cue := range doc.Cues {
		if cue.Kind == "dialogue" && strings.TrimSpace(deliveries[cue.ID]) == "" && strings.TrimSpace(voices[cue.Voice].Direction) == "" {
			return sceneProblem(ErrInvalidScene, cue.ID, "supply direction on the line or its voice")
		}
	}
	return nil
}

func (cue Cue) validate(draft bool) error {
	if !catalogID.MatchString(cue.ID) {
		return sceneProblem(ErrInvalidScene, cue.ID, "use a cue ID starting with an ASCII letter or digit, followed by letters, digits, underscores or hyphens")
	}
	if cue.StartMS != nil && *cue.StartMS < 0 {
		return sceneProblem(ErrInvalidScene, cue.ID, "start_ms must be nonnegative")
	}
	switch cue.Kind {
	case "dialogue":
		if !draft && (cue.Voice == "" || strings.TrimSpace(cue.Text) == "") {
			return sceneProblem(ErrInvalidScene, cue.ID, "a dialogue cue needs a voice ID and nonblank canonical text")
		}
		if cue.DurationMS < 0 {
			return sceneProblem(ErrInvalidScene, cue.ID, "duration_ms must be nonnegative")
		}
	case "pause", "sfx", "ambience", "music":
		if strings.TrimSpace(cue.Description) == "" || cue.DurationMS <= 0 {
			return sceneProblem(ErrInvalidScene, cue.ID, "a timed cue needs a nonblank description and positive duration_ms")
		}
		if cue.Voice != "" || cue.Text != "" {
			return sceneProblem(ErrInvalidScene, cue.ID, "put voice and canonical text in a dialogue cue")
		}
	default:
		return sceneProblem(ErrInvalidScene, cue.ID, fmt.Sprintf("unknown cue kind %q", cue.Kind))
	}
	return nil
}

func (c *catalogTx) requireSceneSource(ref string) error {
	id, ok := strings.CutPrefix(ref, sourcePrefix)
	if !ok || !catalogID.MatchString(id) {
		return sceneProblem(ErrSourceID, ref, "use a source:ID reference")
	}
	if c != nil && c.hasSources {
		var found bool
		if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sources WHERE id = ?)`, id).Scan(&found); err != nil {
			return err
		}
		if found {
			return nil
		}
	}
	return sceneProblem(ErrSourceMissing, ref, "import the cited source or select an existing source")
}
