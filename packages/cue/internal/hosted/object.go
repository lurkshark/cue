package hosted

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

// Object identity is scoped by family and, for cues, the owning scene.
// A handle uses either the working view or the immutable starting view.
type object struct {
	host     *execution
	family   string
	id       string
	scope    string
	base     bool
	revision string
	data     any
}

func (o *object) String() string {
	if o.family == "project" && o.host.requireCapability(project.RecipeReadCapability) != nil {
		return o.family
	}
	return fmt.Sprintf("%s(%q)", o.family, o.id)
}
func (o *object) Type() string         { return o.family }
func (o *object) Truth() starlark.Bool { return starlark.True }
func (o *object) Freeze()              {}
func (o *object) Hash() (uint32, error) {
	if o.family == "Audio" {
		return 0, fmt.Errorf("unhashable type: Audio")
	}
	return starlark.String(o.family + ":" + o.scope + ":" + o.id).Hash()
}

func (o *object) CompareSameType(op syntax.Token, value starlark.Value, _ int) (bool, error) {
	other := value.(*object)
	equal := o.family == other.family && o.id == other.id && o.scope == other.scope
	if equal && o.family == "Audio" {
		equal = o == other || o.data.(media.Audio).SameSelection(other.data.(media.Audio))
	}
	switch op {
	case syntax.EQL:
		return equal, nil
	case syntax.NEQ:
		return !equal, nil
	default:
		return false, fmt.Errorf("%s does not support ordering", o.family)
	}
}

func (o *object) MarshalJSON() ([]byte, error) {
	if o.family == "project" {
		if err := o.host.requireCapability(project.RecipeReadCapability); err != nil {
			return nil, err
		}
	}
	if o.family == "Placement" {
		if err := o.host.checkTime(); err != nil {
			return nil, err
		}
		p, err := o.view().PlacementPosition(o.scope, o.id)
		if err != nil {
			return nil, err
		}
		return json.Marshal(p)
	}
	return json.Marshal(struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Revision string `json:"revision"`
		Scene    string `json:"scene,omitempty"`
	}{o.id, o.family, o.revision, o.scope})
}

func (o *object) members() []member {
	for _, f := range families {
		if f.name == o.family {
			return f.members
		}
	}
	return nil
}

func (o *object) Attr(name string) (starlark.Value, error) {
	for _, m := range o.members() {
		if m.Name == name && (!m.runOnly || o.host.working != nil) {
			if err := o.checkMemberCapability(m); err != nil {
				return nil, &Error{Operation: o.family + "." + name, Err: err}
			}
			value, err := m.get(o)
			if err != nil {
				return nil, &Error{Operation: o.family + "." + name, Err: err}
			}
			if method, ok := value.(*starlark.Builtin); ok {
				// A native Starlark function can call a previously bound method
				// directly, including as the key for sorted, min, or max.
				value = starlark.NewBuiltin(method.Name(), func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
					if err := o.host.checkTime(); err != nil {
						return nil, err
					}
					return method.CallInternal(thread, args, kwargs)
				})
			}
			return value, nil
		}
	}
	return nil, nil
}

func (o *object) checkMemberCapability(m member) error {
	switch {
	case o.family == "audio", o.family == "Audio", o.family == "review" && m.Name != "term_matches":
		return o.host.requireCapability(project.RecipeAudioCapability)
	}
	if err := o.host.requireCapability(project.RecipeReadCapability); err != nil {
		return err
	}
	if m.Returns == "Audio" || o.family == "Scene" && m.Name == "edit_at" ||
		o.family == "SceneEdit" && (m.Name == "duration_ms" || m.Name == "joins") {
		return o.host.requireCapability(project.RecipeAudioCapability)
	}
	return nil
}

func (o *object) AttrNames() []string {
	members := o.members()
	names := make([]string, 0, len(members))
	for _, m := range members {
		if !m.runOnly || o.host.working != nil {
			names = append(names, m.Name)
		}
	}
	return names
}

func (o *object) view() *project.Inspection {
	if o.base || o.host.working == nil {
		return o.host.view
	}
	return o.host.working.Inspection
}

func projectScenes(o *object) (starlark.Value, error) {
	scenes, err := o.view().Scenes()
	if err != nil {
		return nil, err
	}
	values := make([]starlark.Value, 0, len(scenes))
	for _, scene := range scenes {
		values = append(values, o.sceneObject(scene))
	}
	return frozenList(values), nil
}

func projectScene(o *object, id string) (starlark.Value, error) {
	scene, err := o.view().Scene(id)
	if err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	return o.sceneObject(scene), nil
}

func (o *object) sceneObject(scene project.InspectionScene) *object {
	id := strings.TrimPrefix(scene.Ref, project.ScenePrefix)
	return &object{host: o.host, base: o.base, family: "Scene", id: id, revision: scene.Revision}
}

func projectVoice(o *object, id string) (starlark.Value, error) {
	voice, err := o.view().Voice(id)
	if err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	return &object{host: o.host, base: o.base, family: "Voice", id: id, revision: voice.VoiceRevision}, nil
}

func sceneTitle(o *object) (starlark.Value, error) {
	scene, err := o.view().Scene(o.id)
	return starlark.String(scene.Title), err
}

func sceneLocation(o *object) (starlark.Value, error) {
	scene, err := o.view().Scene(o.id)
	return starlark.String(scene.Location), err
}

func sceneExterior(o *object) (starlark.Value, error) {
	scene, err := o.view().Scene(o.id)
	if scene.Exterior == nil {
		return starlark.None, err
	}
	return starlark.Bool(*scene.Exterior), err
}

func sceneCues(o *object) (starlark.Value, error) {
	scene, err := o.view().Scene(o.id)
	if err != nil {
		return nil, err
	}
	values := make([]starlark.Value, 0, len(scene.Cues))
	for _, cue := range scene.Cues {
		values = append(values, &object{host: o.host, base: o.base, family: "Cue", id: cue.ID, scope: o.id, revision: o.revision, data: cue})
	}
	return frozenList(values), nil
}

func sceneStale(o *object) (starlark.Value, error) {
	stale, err := o.view().SceneStale(project.ScenePrefix + o.id)
	return starlark.Bool(stale), err
}

func sceneTake(o *object, job string) (starlark.Value, error) {
	scene, err := o.view().Scene(o.id)
	if err != nil {
		return nil, err
	}
	take, err := o.view().SceneTake(scene, job)
	if err != nil {
		return nil, &Error{Subject: &job, Err: err}
	}
	if take == nil {
		return starlark.None, nil
	}
	return o.takeObject(*take), nil
}

func projectTake(o *object, id string) (starlark.Value, error) {
	take, err := o.view().Take(id)
	if err != nil {
		return nil, &Error{Subject: &id, Err: err}
	}
	return o.takeObject(take), nil
}

func (o *object) takeObject(take project.InspectionTake) *object {
	return &object{host: o.host, base: o.base, family: "Take", id: strings.TrimPrefix(take.Ref, project.TakePrefix), revision: take.Revision, data: take.Take}
}

func cueStart(o *object) (starlark.Value, error) {
	start := o.data.(project.Cue).StartMS
	if start == nil {
		return starlark.None, nil
	}
	return starlark.MakeInt64(*start), nil
}

func cueDuration(o *object) (starlark.Value, error) {
	duration := o.data.(project.Cue).DurationMS
	if duration == 0 {
		return starlark.None, nil
	}
	return starlark.MakeInt64(duration), nil
}

func frozenList(values []starlark.Value) *starlark.List {
	list := starlark.NewList(values)
	list.Freeze()
	return list
}
