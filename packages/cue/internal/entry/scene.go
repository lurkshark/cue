package entry

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// Optional fields may be omitted. Any supplied field must have content.
type phrase string

func (s *phrase) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
		return errors.New("expected nonblank text")
	}
	*s = phrase(value)
	return nil
}

type scene struct {
	ID    phrase `json:"id"`
	Voice struct {
		ID        phrase `json:"id"`
		Name      phrase `json:"name"`
		Character phrase `json:"character,omitempty"`
	} `json:"voice"`
	Cues []line `json:"cues"`
}

type line struct {
	ID        phrase `json:"id"`
	Speaker   phrase `json:"speaker,omitempty"`
	Text      phrase `json:"text,omitempty"`
	Direction phrase `json:"direction,omitempty"`
	Sound     phrase `json:"sound,omitempty"`
}

func (s *scene) valid() bool {
	if s.ID == "" || s.Voice.ID == "" || s.Voice.Name == "" || len(s.Cues) == 0 {
		return false
	}
	seen := make(map[phrase]bool)
	for _, c := range s.Cues {
		if c.ID == "" || seen[c.ID] {
			return false
		}
		seen[c.ID] = true
		if c.Sound != "" {
			if c.Text != "" || c.Speaker != "" || c.Direction != "" {
				return false
			}
		} else if c.Speaker != s.Voice.ID || c.Text == "" {
			return false
		}
	}
	return true
}

// The standard decoder accepts case aliases and silently merges duplicate
// fields. Check the decoded keys in each object before committing the scene.
func unambiguous(d *json.Decoder) bool {
	token, err := d.Token()
	if err != nil {
		return false
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return true
	}
	seen := make(map[string]bool)
	for d.More() {
		if token == json.Delim('{') {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] || name != strings.ToLower(name) {
				return false
			}
			seen[name] = true
		}
		if !unambiguous(d) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func (p *project) addScene(raw string) (any, *diagnostic) {
	if !p.briefComplete() {
		return nil, &diagnostic{"BRIEF_REQUIRED", "Use cue next to finish the production brief."}
	}
	if p.Scene != nil {
		return nil, &diagnostic{"SCENE_EXISTS", "Inspect the saved script with cue show scene."}
	}
	var s scene
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !utf8.ValidString(raw) || !json.Valid([]byte(raw)) || d.Decode(&s) != nil || !s.valid() {
		return nil, &diagnostic{"INVALID_SCENE", "Follow the cue next example. Use unique cue IDs and either sound or speech by the named voice for each cue."}
	}
	if !unambiguous(json.NewDecoder(strings.NewReader(raw))) {
		return nil, &diagnostic{"INVALID_SCENE", "Use lowercase field names and include each field only once per object."}
	}
	updated := *p
	updated.Scene = &s
	updated.Revision = rand.Text()
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return map[string]any{"project": p.ID, "revision": updated.Revision, "scene_id": s.ID}, nil
}

func (p *project) showScene() (any, *diagnostic) {
	if p.Scene == nil {
		return nil, &diagnostic{"NO_SCENE", "Use cue next to prepare a scene."}
	}
	return map[string]any{"project": p.ID, "revision": p.Revision, "scene": p.Scene}, nil
}

func (p *project) sceneGuidance(result map[string]any) {
	if p.Scene == nil {
		result["stage"] = "scene"
		result["guidance"] = "Prepare a voice and script. Replace the example with your scene as one JSON argument. Check cue show brief and cue show source:story first."
		result["next_args"] = []string{"scene", `{"id":"01","voice":{"id":"n","name":"Narrator"},"cues":[{"id":"line","speaker":"n","text":"Your line.","direction":"Quiet"},{"id":"fx","sound":"A door closes"}]}`}
		return
	}
	ids := make([]phrase, len(p.Scene.Cues))
	for i, c := range p.Scene.Cues {
		ids[i] = c.ID
	}
	result["scene_id"], result["cue_ids"] = p.Scene.ID, ids
	if p.Take != nil {
		p.reviewGuidance(result)
		return
	}
	result["stage"] = "take"
	result["guidance"] = "Check cue show scene, then import an external mono or stereo 16-bit PCM WAV performance."
	result["next_args"] = []string{"import", "take", "PATH"}
}
