package project

import (
	"cmp"
	"maps"
	"slices"
)

const outputOrderSchema = `CREATE TABLE IF NOT EXISTS output_order (
	position INTEGER PRIMARY KEY,
	ref TEXT NOT NULL UNIQUE
) STRICT`

func (tx *catalogTx) recordOutput(ref string) error {
	if _, err := tx.Exec(outputOrderSchema); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM output_order WHERE ref = ?", ref); err != nil {
		return err
	}
	_, err := tx.Exec("INSERT INTO output_order (ref) VALUES (?)", ref)
	return err
}

func (tx *catalogTx) outputPositions() (map[string]int64, error) {
	order := make(map[string]int64)
	if exists, err := tx.hasDeliveryTable("output_order"); err != nil || !exists {
		return order, err
	}
	rows, err := tx.Query("SELECT ref, position FROM output_order")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		var position int64
		if err := rows.Scan(&ref, &position); err != nil {
			return nil, err
		}
		order[ref] = position
	}
	return order, rows.Err()
}

type WorkDelivery struct {
	Ref           string   `json:"ref,omitempty"`
	Current       bool     `json:"current"`
	ChangedScenes []string `json:"changed_scenes,omitempty"`
	Damaged       bool     `json:"damaged,omitempty"`
	Note          string   `json:"note,omitempty"`
	PlayArgs      []string `json:"play_args,omitempty"`
}

type workOutput struct {
	ref, digest, scene, revision string
	manifest                     []ProgramChapter
	arrangement                  *ScriptProgram
	program                      *savedProgramRender
	published                    bool
}

func (tx *catalogTx) workRenderRefs(scene string) (programs, renders []string, err error) {
	programs, err = tx.programRenderRefs(scene)
	if err != nil {
		return nil, nil, err
	}
	renders, err = tx.sceneRenderRefs(scene)
	return programs, renders, err
}

func sceneStatusRenderVersion(programs, renders []string, positions map[string]int64) string {
	order := make([]int64, 0, len(programs)+len(renders))
	for _, refs := range [][]string{programs, renders} {
		for _, ref := range refs {
			order = append(order, positions[ref])
		}
	}
	return fingerprint(programs, renders, order)
}

func (r *ChangeRun) readWorkDelivery(out *WorkStatus, base bool) error {
	if r.base.tx == nil || out.scope.kind == "order" || out.scope.kind != "" && out.scope.kind != "scene" && len(out.scenes) == 0 {
		return nil
	}
	tx := r.base.tx
	pos, err := tx.outputPositions()
	if err != nil {
		return err
	}
	var scene string
	var deliveries []Delivery
	if out.scope.kind == "scene" {
		scene = out.scope.ref
	} else {
		if err := r.observe(renderCollection); err != nil {
			return err
		}
		deliveries, err = r.Deliveries(base)
		if err != nil {
			return err
		}
	}
	programs, sceneRenders, err := tx.workRenderRefs(scene)
	if err != nil {
		return err
	}
	if scene != "" {
		r.reads[sceneStatusRendersPrefix+scene] = sceneStatusRenderVersion(programs, sceneRenders, pos)
	}
	var outputs []workOutput
	programRecords := make(map[string]savedProgramRender, len(programs))
	for _, ref := range programs {
		saved, err := tx.programRender(ref)
		if err != nil {
			return err
		}
		programRecords[ref] = saved
		outputs = append(outputs, workOutput{ref: ref, digest: saved.Digest, revision: saved.Manifest.InputRevision,
			manifest: saved.Manifest.Chapters, arrangement: saved.Arrangement, program: &saved})
	}
	for _, ref := range sceneRenders {
		saved, err := tx.sceneRender(ref)
		if err != nil {
			return err
		}
		outputs = append(outputs, workOutput{ref: ref, digest: saved.Digest, scene: ScenePrefix + saved.Scene,
			revision: saved.Revision, manifest: []ProgramChapter{saved.Chapter},
			arrangement: &ScriptProgram{Scenes: []ScriptProgramScene{{ID: saved.Scene, Mix: saved.Mix, EndFrame: saved.Frames}}}})
	}
	for _, delivery := range slices.Backward(deliveries) {
		saved, ok := programRecords[delivery.Render]
		if !ok {
			continue
		}
		outputs = append(outputs, workOutput{ref: delivery.Ref, digest: delivery.Digest, revision: delivery.Manifest.InputRevision,
			manifest: delivery.Manifest.Chapters, arrangement: saved.Arrangement, program: &saved, published: true})
		if !base && slices.ContainsFunc(r.publications, func(p publication) bool { return p.Delivery == delivery.Ref }) {
			pos[delivery.Ref] = int64(^uint64(0) >> 1)
		}
	}
	latest, err := tx.latestProgramRender()
	if err != nil {
		return err
	}
	// Older catalogs have collection order and content revisions. Preserve
	// that ordering for outputs which predate the shared sequence.
	revisions := make(map[string]int64)
	for _, item := range outputs {
		if _, known := revisions[item.revision]; known || item.revision == "" {
			continue
		}
		var position int64
		if err := tx.QueryRow("SELECT coalesce(max(position), 0) FROM content_revisions WHERE revision = ?", item.revision).Scan(&position); err != nil {
			return err
		}
		revisions[item.revision] = position
	}
	slices.SortStableFunc(outputs, func(a, b workOutput) int {
		if order := cmp.Compare(pos[b.ref], pos[a.ref]); order != 0 {
			return order
		}
		if order := cmp.Compare(revisions[b.revision], revisions[a.revision]); order != 0 {
			return order
		}
		if a.published != b.published {
			if a.published {
				return -1
			}
			return 1
		}
		if a.ref == latest.Ref && b.ref != latest.Ref {
			return -1
		}
		if b.ref == latest.Ref && a.ref != latest.Ref {
			return 1
		}
		return 0
	})
	var damaged bool
	for _, item := range outputs {
		scene := item.scene
		if out.scope.kind != "" {
			if scene != "" && !out.scope.scene(scene) || scene == "" && (item.published || len(out.scenes) != 1) {
				continue
			}
			if scene == "" {
				scene = out.scenes[0].Ref
				if !slices.ContainsFunc(item.manifest, func(c ProgramChapter) bool { return c.Scene == scene }) {
					continue
				}
			}
		}
		actual := item.ref
		if item.published {
			actual = item.program.Ref
		}
		needsScopedChapter := scene != "" && item.program != nil
		play := []string{"listen", item.ref}
		if needsScopedChapter {
			play = append(play, "--scene", scene)
		}
		needsCurrentRender := out.currentRender == "" && !item.published &&
			(out.scope.kind == "" && item.scene == "" || out.scope.kind != "" && item.scene != "")
		needsCurrentDelivery := out.currentDelivery == "" && out.scope.kind == "" && item.published
		if out.playable != nil && !needsCurrentRender && !needsCurrentDelivery {
			continue
		}
		valid := r.storage.verifyMasterWAV(actual, item.digest) == nil
		if valid && needsScopedChapter {
			chapter := item.program.ChapterArtifacts[programSceneID(scene)]
			valid = chapter.Ref != "" && r.storage.verifyMasterWAV(chapter.Ref, chapter.Digest) == nil
		}
		if !valid {
			if out.playable == nil {
				damaged = true
			}
			continue
		}
		changed, current := out.outputChanges(item, scene, r.base.Revision)
		if item.program != nil && item.arrangement != nil && out.scope.kind == "" && out.program != nil {
			current = current && out.program.deliveryFingerprint() == item.program.Inputs
			for _, ref := range programChangedScenes(*item.arrangement, *out.program) {
				if !slices.Contains(changed, ref) {
					changed = append(changed, ref)
				}
			}
		}
		if out.playable == nil {
			out.playable = &WorkDelivery{Ref: item.ref, Current: current, ChangedScenes: changed, Damaged: damaged, PlayArgs: play}
			if damaged {
				out.playable.Note = "A newer output is damaged. This earlier output is playable."
			}
		}
		if current && needsCurrentRender {
			out.currentRender = item.ref
		}
		if current && needsCurrentDelivery {
			out.currentDelivery = item.ref
		}
		if out.currentRender != "" && (out.scope.kind != "" || out.currentDelivery != "") {
			break
		}
	}
	out.Production.Delivery = out.playable
	if out.playable == nil && damaged {
		out.Production.Delivery = &WorkDelivery{Damaged: true, Note: "The retained output is damaged. Render the current production again."}
	}
	return nil
}

func (s WorkStatus) outputChanges(item workOutput, scopeScene, revision string) ([]string, bool) {
	byID := make(map[string]ScriptProgramScene)
	for _, chapter := range item.manifest {
		byID[chapter.Scene] = ScriptProgramScene{ID: programSceneID(chapter.Scene), Revision: chapter.SceneRevision, StartFrame: chapter.StartFrame, EndFrame: chapter.EndFrame}
	}
	if item.arrangement != nil {
		for _, old := range item.arrangement.Scenes {
			if fallback := byID[ScenePrefix+old.ID]; old.Revision == "" {
				old.Revision = fallback.Revision
			}
			byID[ScenePrefix+old.ID] = old
		}
	}
	var changed []string
	for _, scene := range s.scenes {
		if scopeScene != "" && scene.Ref != scopeScene {
			continue
		}
		old, found := byID[scene.Ref]
		delete(byID, scene.Ref)
		if !found || old.Revision != "" && old.Revision != scene.Revision || item.scene != "" && scene.documentStaged ||
			len(old.Mix.Dry) != 0 && !old.Mix.sameSettings(scene.mix) {
			changed = append(changed, scene.Ref)
		}
	}
	if scopeScene == "" || item.scene != "" {
		changed = append(changed, slices.Sorted(maps.Keys(byID))...)
	}
	current := len(changed) == 0 && (item.program == nil || scopeScene != "" || item.revision == revision)
	return changed, current
}
