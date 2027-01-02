package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	unplacedSound     = "unplaced_sound"
	outdatedRecording = "outdated_recording"
)

type UnfinishedSceneWork struct {
	Kind   string   `json:"kind"`
	Scene  string   `json:"scene"`
	Job    string   `json:"job"`
	Take   string   `json:"take"`
	Reason string   `json:"reason"`
	Cues   []string `json:"cues,omitempty"`

	placement string
}

// Keep script inputs independent of the active provider and its references.
// The full performance script lets the current layout select which cues count.
type recordedScript struct {
	Source string
	Script SceneScript
	Spoken []string
}

const takeScriptSnapshotSchema = `CREATE TABLE IF NOT EXISTS take_script_snapshots (
	take_id TEXT PRIMARY KEY REFERENCES recording_takes(id),
	body BLOB NOT NULL
) STRICT;`

const takeScriptAcceptanceSchema = `CREATE TABLE IF NOT EXISTS take_script_acceptances (
	decision INTEGER PRIMARY KEY REFERENCES review_decisions(position),
	body BLOB NOT NULL
) STRICT;`

func (c *catalogTx) saveTakeScript(take Take, script *recordedScript) error {
	if script == nil {
		return nil
	}
	if _, err := c.Exec(takeScriptSnapshotSchema); err != nil {
		return err
	}
	body, err := json.Marshal(script)
	if err != nil {
		return err
	}
	_, err = c.Exec(`INSERT INTO take_script_snapshots (take_id, body) VALUES (?, ?)`, strings.TrimPrefix(take.Ref, TakePrefix), body)
	return err
}

func (c *catalogTx) takeScript(take Take) (*recordedScript, error) {
	exists, err := c.hasTable("take_script_snapshots")
	if err != nil || !exists {
		return nil, err
	}
	var body []byte
	err = c.QueryRow(`SELECT body FROM take_script_snapshots WHERE take_id = ?`, strings.TrimPrefix(take.Ref, TakePrefix)).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var script recordedScript
	err = json.Unmarshal(body, &script)
	return &script, err
}

func (c *catalogTx) saveTakeScriptAcceptance(position int64, script *recordedScript) error {
	if _, err := c.Exec(takeScriptAcceptanceSchema); err != nil {
		return err
	}
	body, err := json.Marshal(script)
	if err != nil {
		return err
	}
	_, err = c.Exec(`INSERT INTO take_script_acceptances (decision, body) VALUES (?, ?)`, position, body)
	return err
}

func (v *approvalView) acceptsRecordingScript(take Take, current recordedScript, approval ApprovalStatus) (bool, error) {
	if approval.State == ApprovalApproved || approval.State == ApprovalRevisionRequested {
		return approval.State == ApprovalApproved, nil
	}
	exists, err := v.tx.hasTable("take_script_acceptances")
	if err != nil || !exists {
		return false, err
	}
	var body []byte
	err = v.tx.QueryRow(`SELECT a.body FROM review_decisions AS d
		LEFT JOIN take_script_acceptances AS a ON a.decision = d.position
		WHERE d.target = ? AND d.action IN ('approve', 'revise')
		AND (? = 0 OR d.action <> 'approve' OR d.actor = 'producer')
		ORDER BY d.position DESC LIMIT 1`, take.Ref, v.policy == "consultative").Scan(&body)
	if errors.Is(err, sql.ErrNoRows) || err == nil && len(body) == 0 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var approved recordedScript
	if err := json.Unmarshal(body, &approved); err != nil {
		return false, err
	}
	before, oldSpoken := approved.jobInputs(take.Job, v.strategy)
	after, newSpoken := current.jobInputs(take.Job, v.strategy)
	return approved.Source == current.Source && fingerprint(before, oldSpoken) == fingerprint(after, newSpoken), nil
}

func (scene approvalScene) scriptSnapshot(job string) recordedScript {
	script, spoken := scene.recordingScript(job, Strategy{})
	return recordedScript{scene.Source, script, spoken}
}

func spokenScript(scene Scene, readings readingMatcher) []string {
	var spoken []string
	for _, cue := range scene.Cues {
		if cue.Kind == "dialogue" {
			line, _ := readings.render(cue.Text, projectSpeech(cue.Text))
			spoken = append(spoken, line)
		}
	}
	return spoken
}

func (r *ChangeRun) captureTakeScript(scene Scene, job string) (*recordedScript, error) {
	if job == performanceJob {
		if err := r.observe(glossaryReadingsRef); err != nil {
			return nil, err
		}
	}
	return r.view(false).captureTakeScript(scene, job)
}

func (v *Inspection) captureTakeScript(scene Scene, job string) (*recordedScript, error) {
	inputs := approvalScene{Scene: scene}
	if job == performanceJob {
		readings, err := v.pronunciations()
		if err != nil {
			return nil, err
		}
		inputs.spoken = spokenScript(scene, compileReadings(readings))
	}
	script := inputs.scriptSnapshot(job)
	return &script, nil
}

func (v *approvalView) recordedTakeScript(take Take) (script *recordedScript, screenplayOnly bool, err error) {
	if take.recordedScript != nil {
		return take.recordedScript, false, nil
	}
	script, err = v.tx.takeScript(take)
	if err != nil || script != nil {
		return script, false, err
	}
	// Earlier catalogs have the original scene revision or the screenplay
	// saved at import, including takes staged alongside a new scene document.
	historical := InspectionScene{}
	if take.revision != "" {
		historical, err = v.tx.pronunciationTakeScene(take)
		if err != nil {
			return nil, false, err
		}
	}
	if historical.Ref != "" && (take.Script == "" || take.Script == historical.ScriptText()) {
		snapshot := v.describeScene(historical.Scene, historical.Revision).scriptSnapshot(take.Job)
		return &snapshot, false, nil
	}
	if take.Script == "" {
		return nil, false, nil
	}
	doc, err := screenplaySnapshot(take.Script)
	if err != nil {
		return nil, false, err
	}
	snapshot := (approvalScene{Scene: doc, spoken: spokenScript(doc, v.readings)}).scriptSnapshot(take.Job)
	return &snapshot, true, nil
}

func screenplaySnapshot(text string) (Scene, error) {
	parts, problems, err := parseScreenplay(text, false, func() error { return nil })
	if err != nil {
		return Scene{}, err
	}
	if err := problems.err(); err != nil {
		return Scene{}, err
	}
	var scene Scene
	for _, cue := range parts[0].cues {
		scene.Cues = append(scene.Cues, cue.Cue)
		if cue.direction != "" {
			scene.Turns = append(scene.Turns, Turn{cue.ID, cue.direction})
		}
	}
	return scene, nil
}

func (snapshot recordedScript) jobInputs(job string, strategy Strategy) (SceneScript, []string) {
	scene := approvalScene{Scene: Scene{SceneScript: snapshot.Script}, spoken: snapshot.Spoken}
	return scene.recordingScript(job, strategy)
}

// Compare each cue together with the direction and rendered words used by
// take approval. Compare order among shared cues so adding a line does not
// mark all subsequent lines as changed.
func differingRecordingCues(before SceneScript, oldSpoken []string, after SceneScript, newSpoken []string) []string {
	type cueInputs struct {
		Cue
		Direction, Spoken string
	}
	inputs := func(script SceneScript, spoken []string) map[string]cueInputs {
		result := make(map[string]cueInputs, len(script.Cues))
		delivery := script.deliveries()
		for _, cue := range script.Cues {
			line := ""
			if cue.Kind == "dialogue" && len(spoken) != 0 {
				line, spoken = spoken[0], spoken[1:]
			}
			result[cue.ID] = cueInputs{cue, delivery[cue.ID], line}
		}
		return result
	}
	old, current := inputs(before, oldSpoken), inputs(after, newSpoken)
	sharedOrder := func(cues []Cue, other map[string]cueInputs) []string {
		var order []string
		for _, cue := range cues {
			if _, found := other[cue.ID]; found {
				order = append(order, cue.ID)
			}
		}
		return order
	}
	moved := make(map[string]bool)
	oldOrder, newOrder := sharedOrder(before.Cues, current), sharedOrder(after.Cues, old)
	for i, cue := range newOrder {
		moved[cue] = cue != oldOrder[i]
	}
	changed := []string{}
	for _, cue := range after.Cues {
		if moved[cue.ID] || fingerprint(old[cue.ID]) != fingerprint(current[cue.ID]) {
			changed = append(changed, cue.ID)
		}
	}
	for _, cue := range before.Cues {
		if _, found := current[cue.ID]; !found {
			changed = append(changed, cue.ID)
		}
	}
	return changed
}

func (v *approvalView) recipeUsesTake(recipe savedRecipe, take Take, sounds map[audioAsset]Sound) (bool, error) {
	for _, node := range recipe {
		if node.Asset == nil {
			continue
		}
		asset := *node.Asset
		if asset.Ref == take.Ref && asset.Digest == take.Digest {
			return true, nil
		}
		if !strings.HasPrefix(asset.Ref, SoundPrefix) {
			continue
		}
		sound, found := sounds[asset]
		if !found {
			var err error
			if v.voiceAssets != nil {
				sound, err = v.voiceAssets.Sound(asset.Ref, false)
			} else {
				sound, err = v.tx.scriptSound(asset.Ref)
			}
			if err != nil && !errors.Is(err, ErrSoundMissing) {
				return false, err
			}
			sounds[asset] = sound
		}
		if sound.Digest == asset.Digest && sound.Origin.Take == take.Ref {
			return true, nil
		}
	}
	return false, nil
}

func (v *approvalView) unplacedSound(take Take, record scriptMixRecord, sounds map[audioAsset]Sound) (UnfinishedSceneWork, error) {
	if playing, err := v.recipeUsesTake(record.Dry, take, sounds); err != nil || playing {
		return UnfinishedSceneWork{}, err
	}
	var placement string
	for _, p := range record.Settings.Placements {
		usesTake := p.Layer.Track == take.Job
		if !usesTake {
			var err error
			usesTake, err = v.recipeUsesTake(p.Layer.Input, take, sounds)
			if err != nil {
				return UnfinishedSceneWork{}, err
			}
		}
		if !usesTake {
			continue
		}
		if p.HasTiming && p.UnresolvedReason == "" {
			return UnfinishedSceneWork{}, nil
		}
		if placement == "" {
			placement = p.ID
		}
	}
	return UnfinishedSceneWork{Kind: unplacedSound, Scene: take.Scene, Job: take.Job, Take: take.Ref, placement: placement,
		Reason: fmt.Sprintf("Sound cue %s has no playable placement in the scene.", take.Job)}, nil
}

func (v *approvalView) unfinishedScene(scene approvalScene, takes []Take, record scriptMixRecord, observeDecision func(string) error) ([]UnfinishedSceneWork, error) {
	var findings []UnfinishedSceneWork
	if scene.Retired {
		return findings, nil
	}
	sounds := make(map[audioAsset]Sound)
	for _, take := range takes {
		if v.strategy.Layout == layeredLayout && take.Job != performanceJob {
			item, err := v.unplacedSound(take, record, sounds)
			if err != nil {
				return nil, err
			}
			if item.Kind != "" {
				findings = append(findings, item)
			}
		}
		original, screenplayOnly, err := v.recordedTakeScript(take)
		if err != nil {
			return nil, err
		}
		if original == nil {
			continue
		}
		current := scene.scriptSnapshot(take.Job)
		accepted := current
		if screenplayOnly {
			doc, err := screenplaySnapshot(scene.ScriptText())
			if err != nil {
				return nil, err
			}
			current = (approvalScene{Scene: doc, spoken: scene.spoken}).scriptSnapshot(take.Job)
		}
		before, oldSpoken := original.jobInputs(take.Job, v.strategy)
		after, newSpoken := current.jobInputs(take.Job, v.strategy)
		if original.Source == current.Source && fingerprint(before, oldSpoken) == fingerprint(after, newSpoken) {
			continue
		}
		if observeDecision != nil {
			if err := observeDecision(take.Ref); err != nil {
				return nil, err
			}
		}
		approval, err := v.status(take.Ref)
		if err != nil {
			return nil, err
		}
		settled, err := v.acceptsRecordingScript(take, accepted, approval)
		if err != nil {
			return nil, err
		}
		if settled {
			continue
		}
		findings = append(findings, UnfinishedSceneWork{Kind: outdatedRecording, Scene: scene.Ref, Job: take.Job, Take: take.Ref,
			Reason: "The current script differs from the script for this recording.", Cues: differingRecordingCues(before, oldSpoken, after, newSpoken)})
	}
	return findings, nil
}

func (v *approvalView) unfinishedSceneAt(id string, record scriptMixRecord) ([]UnfinishedSceneWork, error) {
	scene, err := v.scene(id)
	if err != nil {
		return nil, err
	}
	var takes []Take
	for _, job := range scene.jobs {
		if selected := v.selections[id][job]; selected != "" {
			take, err := v.approvalTake(TakePrefix + selected)
			if err != nil {
				return nil, err
			}
			takes = append(takes, take)
		}
	}
	return v.unfinishedScene(scene, takes, record, nil)
}

func (r *ChangeRun) sceneUnfinished(view *approvalView, id string, record scriptMixRecord, base bool) ([]UnfinishedSceneWork, error) {
	scene, err := view.scene(id)
	if err != nil || scene.Retired {
		return nil, err
	}
	var takes []Take
	for _, job := range scene.jobs {
		ref, err := r.takeSelection(id, job, base)
		if err != nil {
			return nil, err
		}
		if ref == "" {
			continue
		}
		if job == performanceJob {
			if err := r.observe(glossaryReadingsRef); err != nil {
				return nil, err
			}
		}
		take, err := r.Take(ref, base)
		if err != nil {
			return nil, err
		}
		takes = append(takes, take)
	}
	return view.unfinishedScene(scene, takes, record, r.observeDecisionTarget)
}

func (r *ChangeRun) SceneUnfinished(id string, base bool) ([]UnfinishedSceneWork, error) {
	view, err := r.decisionView(base)
	if err != nil {
		return nil, err
	}
	record, err := r.soundRecord(id, base)
	if err != nil {
		return nil, err
	}
	return r.sceneUnfinished(view, id, record, base)
}

func (v *DeliverySnapshot) Unfinished(ref string) ([]UnfinishedSceneWork, error) {
	run := programRun(v.Inspection)
	if ref != "program" {
		return run.SceneUnfinished(programSceneID(ref), true)
	}
	scenes, err := run.Scenes(true, false)
	if err != nil {
		return nil, err
	}
	view, err := run.decisionView(true)
	if err != nil {
		return nil, err
	}
	var findings []UnfinishedSceneWork
	for _, scene := range scenes {
		id := programSceneID(scene.Ref)
		record, err := run.soundRecord(id, true)
		if err != nil {
			return nil, err
		}
		items, err := run.sceneUnfinished(view, id, record, true)
		if err != nil {
			return nil, err
		}
		findings = append(findings, items...)
	}
	return findings, nil
}
