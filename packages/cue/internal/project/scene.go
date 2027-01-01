package project

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const ScenePrefix = "scene:"

var (
	ErrSceneID       = errors.New("invalid scene ID")
	ErrSceneMissing  = errors.New("scene is not in the catalog")
	ErrSceneConflict = errors.New("scene ID is already in use")
	ErrSceneFile     = errors.New("cannot read scene file")
	ErrInvalidScene  = errors.New("invalid scene document")
	ErrSceneBase     = errors.New("scene change requires --base")
	ErrStaleScene    = errors.New("scene base does not match the current project revision")
	ErrSceneRetired  = errors.New("scene is retired")
	ErrSceneActive   = errors.New("scene is already active")
	ErrSceneReason   = errors.New("scene membership change requires a reason")
	ErrSceneRevision = errors.New("scene document revision was not found")
)

type SceneProblem struct {
	Subject string
	err     error
	detail  string
}

func (e *SceneProblem) Error() string {
	return fmt.Sprintf("%s for %q: %s", e.err, e.Subject, e.detail)
}

func (e *SceneProblem) Unwrap() error { return e.err }

func sceneProblem(err error, subject, detail string) error {
	return &SceneProblem{Subject: subject, err: err, detail: detail}
}

type SceneSummary struct {
	Ref    string `json:"ref"`
	Source string `json:"source"`
	Draft  bool   `json:"draft"`
}

type SceneScript struct {
	SourceRevision string `json:"source_revision,omitempty"`
	Title          string `json:"title"`
	Beat           string `json:"beat"`
	Notes          string `json:"notes"`
	Location       string `json:"location"`
	Exterior       *bool  `json:"exterior,omitempty"`
	Cues           []Cue  `json:"cues,omitempty"`
	Turns          []Turn `json:"turns,omitempty"`
}

type Cue struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Voice       string `json:"voice,omitempty"`
	Text        string `json:"text,omitempty"`
	Description string `json:"description,omitempty"`
	Sound       string `json:"sound,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
	StartMS     *int64 `json:"start_ms,omitempty"`
}

type Turn struct {
	Cue      string `json:"cue"`
	Delivery string `json:"delivery"`
}

func (s SceneScript) deliveries() map[string]string {
	deliveries := make(map[string]string, len(s.Turns))
	for _, turn := range s.Turns {
		deliveries[turn.Cue] = turn.Delivery
	}
	return deliveries
}

type SceneEvent struct {
	Action   string `json:"action"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

type Scene struct {
	SceneSummary
	SceneScript
	Retired    bool            `json:"retired"`
	History    []SceneEvent    `json:"history"`
	Placements []PlacementInfo `json:"-"`
}

func (p *Project) AddScene(id, source string) (Identity, SceneSummary, error) {
	doc := sceneInput{Source: source, Draft: true}
	return p.writeScene(id, "", doc, false)
}

func (p *Project) ImportScene(path, id, base string) (Identity, SceneSummary, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, SceneSummary{}, invalidSceneID(id)
	}
	body, err := readRegularFile(path)
	if err != nil {
		return Identity{}, SceneSummary{}, sceneProblem(ErrSceneFile, path, err.Error())
	}
	doc, err := decodeSceneInput(body, path)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	return p.writeScene(id, base, doc, true)
}

func (p *Project) writeScene(id, base string, doc sceneInput, imported bool) (Identity, SceneSummary, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, SceneSummary{}, invalidSceneID(id)
	}
	summary := SceneSummary{Ref: ScenePrefix + id, Source: doc.Source, Draft: doc.Draft}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	if tx == nil {
		// Check a project with no catalog before creating its database.
		if err := checkSceneBase(summary.Ref, base, p.initial.Revision, false); err != nil {
			return Identity{}, SceneSummary{}, err
		}
		if err := doc.validate(nil, summary.Ref, imported); err != nil {
			return Identity{}, SceneSummary{}, err
		}
		tx, err = p.beginCatalog(catalogCreate)
		if err != nil {
			return Identity{}, SceneSummary{}, err
		}
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	stored, err := tx.scene(id)
	exists := err == nil
	if err != nil && !errors.Is(err, ErrSceneMissing) {
		return Identity{}, SceneSummary{}, err
	}
	if err := checkSceneBase(summary.Ref, base, identity.Revision, imported && stored.script.Valid); err != nil {
		return Identity{}, SceneSummary{}, err
	}
	if stored.retired {
		return Identity{}, SceneSummary{}, sceneProblem(ErrSceneRetired, summary.Ref, "restore the scene before editing it")
	}
	if exists && !imported {
		return Identity{}, SceneSummary{}, sceneProblem(ErrSceneConflict, summary.Ref, "choose an unused scene ID")
	}
	work := p.commandWork(tx, identity)
	scene := InspectionScene{Revision: identity.Revision, placeholder: !imported}
	if err := work.stageDocument(id, scene, doc); err != nil {
		return Identity{}, SceneSummary{}, err
	}
	if !exists {
		work.edits.newScenes = append(work.edits.newScenes, id)
	}
	identity, err = work.saveCommand()
	return identity, summary, err
}

func (w *WorkingCopy) SetSceneDocument(id string, body []byte) error {
	scene, err := w.editableScene(id)
	if err != nil {
		return err
	}
	doc, err := decodeSceneInput(body, scene.Ref)
	if err != nil {
		return err
	}
	return w.stageDocument(id, scene, doc)
}

func (w *WorkingCopy) stageDocument(id string, scene InspectionScene, doc sceneInput) error {
	scene.SceneSummary = SceneSummary{Ref: ScenePrefix + id, Source: doc.Source, Draft: doc.Draft}
	if err := doc.validateWithVoices(w.tx, scene.Ref, !scene.placeholder, w.edits.voices); err != nil {
		return err
	}
	scene.SceneScript = doc.SceneScript
	return w.stageScene(id, scene)
}

func (p *Project) ShowScene(ref, at string) (Identity, Scene, error) {
	id, err := sceneID(ref)
	if err != nil {
		return Identity{}, Scene{}, err
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Scene{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	stored, err := tx.sceneAt(id, at)
	if err != nil {
		return Identity{}, Scene{}, err
	}
	scene, err := stored.document()
	if err != nil {
		return Identity{}, Scene{}, err
	}
	if scene.History, err = tx.sceneHistory(id); err != nil {
		return Identity{}, Scene{}, err
	}
	view := Inspection{tx: tx, project: p}
	if scene.Placements, err = view.ScenePlacementInfo(id, at); err != nil {
		return Identity{}, Scene{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, scene, err
}

func (p *Project) SetSceneRetired(ref, base, reason string, retire bool) (Identity, SceneSummary, error) {
	id, err := sceneID(ref)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	if err := validateSceneReason(ref, reason); err != nil {
		return Identity{}, SceneSummary{}, err
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	identity := p.initial
	if tx != nil {
		defer tx.close()
		identity, err = tx.identity(identity)
		if err != nil {
			return Identity{}, SceneSummary{}, err
		}
	}
	if err := checkSceneBase(ref, base, identity.Revision, true); err != nil {
		return Identity{}, SceneSummary{}, err
	}
	scene, err := tx.scene(id)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	action, err := sceneMembershipAction(ref, scene.retired, retire)
	if err != nil {
		return Identity{}, SceneSummary{}, err
	}
	work := p.commandWork(tx, identity)
	work.stageMembership(id, action, reason)
	identity, err = work.saveCommand()
	return identity, scene.SceneSummary, err
}

func validateSceneReason(ref, reason string) error {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return sceneProblem(ErrSceneReason, ref, "supply a nonblank UTF-8 reason")
	}
	return nil
}

func sceneMembershipAction(ref string, retired, retire bool) (string, error) {
	switch {
	case retire && retired:
		return "", sceneProblem(ErrSceneRetired, ref, "the scene is already retired")
	case retire:
		return "retire", nil
	case !retired:
		return "", sceneProblem(ErrSceneActive, ref, "only retired scenes can be restored")
	default:
		return "restore", nil
	}
}

func invalidSceneID(subject string) error {
	return sceneProblem(ErrSceneID, subject, "use an ID starting with an ASCII letter or digit")
}

func sceneID(ref string) (string, error) {
	id, ok := strings.CutPrefix(ref, ScenePrefix)
	if !ok || !catalogID.MatchString(id) {
		return "", invalidSceneID(ref)
	}
	return id, nil
}

func checkSceneBase(ref, base, current string, required bool) error {
	if base == "" && required {
		return sceneProblem(ErrSceneBase, ref, "supply the current project revision")
	}
	if base != "" && base != current {
		return sceneProblem(ErrStaleScene, ref, "current revision is "+current)
	}
	return nil
}

func (c *catalogTx) sceneVoice(id string) (Voice, error) {
	if c == nil || !catalogID.MatchString(id) {
		return Voice{}, sceneProblem(ErrVoiceMissing, id, "use the ID of an imported voice card")
	}
	voice, err := c.voice(id)
	if errors.Is(err, sql.ErrNoRows) {
		return Voice{}, sceneProblem(ErrVoiceMissing, id, "use the ID of an imported voice card")
	}
	return voice, err
}
