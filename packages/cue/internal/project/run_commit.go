package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
)

var (
	ErrStaleRunBase   = errors.New("run base does not match the current project revision")
	ErrRunAuthority   = errors.New("current editorial policy requires the producer to choose the edit")
	ErrRunKeyConflict = errors.New("run key is already bound to different inputs")
)

const runReceiptsSchema = `
CREATE TABLE IF NOT EXISTS run_receipts (
	project_id TEXT NOT NULL,
	key TEXT NOT NULL,
	inputs TEXT NOT NULL,
	id TEXT NOT NULL UNIQUE,
	actor TEXT NOT NULL,
	reason TEXT NOT NULL,
	prior_revision TEXT NOT NULL,
	revision TEXT NOT NULL,
	recorded_at INTEGER NOT NULL,
	result BLOB NOT NULL,
	PRIMARY KEY (project_id, key)
) STRICT;`

// RunInputs identifies one request independently of its base revision.
type RunInputs struct {
	Key, Actor, Reason, ScriptDigest string
	Imports                          map[string]string
	Arguments                        map[string]any
	CapabilityRestrictions           []string          `json:",omitempty"`
	GenerationPermissions            map[string]string `json:",omitempty"`
}

type RunReceipt struct {
	ID            string `json:"id"`
	Actor         string `json:"actor"`
	Reason        string `json:"reason"`
	PriorRevision string `json:"prior_revision"`
	Revision      string `json:"revision"`
	RecordedAt    int64  `json:"recorded_at"`
	*RunScriptReceipt
}

type RunScriptReceipt struct {
	ScriptDigest string            `json:"script_digest"`
	Arguments    map[string]any    `json:"arguments"`
	Dependencies map[string]string `json:"dependencies"`
}

func (v *Inspection) RunRetry(inputs RunInputs) ([]byte, error) {
	return v.tx.runRetry(v.Project, inputs)
}

func (c *catalogTx) runRetry(projectID string, inputs RunInputs) ([]byte, error) {
	if c == nil || !c.hasRunReceipts {
		return nil, nil
	}
	var saved string
	var result []byte
	err := c.QueryRow(`SELECT inputs, result FROM run_receipts WHERE project_id = ? AND key = ?`,
		projectID, inputs.Key).Scan(&saved, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if saved != fingerprint(inputs) {
		return nil, fmt.Errorf("%w: %q", ErrRunKeyConflict, inputs.Key)
	}
	return result, nil
}

// RunCommit reserves receipt and revision identities so the host can size the
// complete result before the catalog transaction.
type RunCommit struct {
	work     *WorkingCopy
	inputs   RunInputs
	identity Identity
	receipt  RunReceipt
}

func (w *WorkingCopy) PrepareCommit(inputs RunInputs, recordedAt int64) RunCommit {
	next := w.Identity
	if w.changed() {
		next.Revision = newContentRevision()
	}
	receipt := RunReceipt{ID: "run_" + rand.Text(), Actor: inputs.Actor, Reason: inputs.Reason,
		PriorRevision: w.Revision, Revision: next.Revision, RecordedAt: recordedAt}
	if inputs.ScriptDigest != "" {
		receipt.RunScriptReceipt = &RunScriptReceipt{
			ScriptDigest: inputs.ScriptDigest,
			Arguments:    maps.Clone(inputs.Arguments),
			Dependencies: maps.Clone(inputs.Imports),
		}
		if receipt.Arguments == nil {
			receipt.Arguments = make(map[string]any)
		}
		if receipt.Dependencies == nil {
			receipt.Dependencies = make(map[string]string)
		}
	}
	return RunCommit{work: w, inputs: inputs, identity: next, receipt: receipt}
}

func (c RunCommit) ResultIdentity() Identity { return c.identity }
func (c RunCommit) Receipt() RunReceipt      { return c.receipt }

// Commit atomically publishes the working copy and its bounded result. The
// starting read transaction must be released before opening the write catalog.
func (c RunCommit) Commit(ctx context.Context, result []byte, auditions []RunAudition, quotes []RecordingQuote) ([]byte, error) {
	var published []string
	return c.commit(ctx, result, auditions, quotes, &published)
}

func (c RunCommit) commit(ctx context.Context, result []byte, auditions []RunAudition, quotes []RecordingQuote, published *[]string) ([]byte, error) {
	p := c.work.project
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return nil, err
	}
	if tx == nil {
		tx, err = p.beginCatalogContext(ctx, catalogCreate)
		if err != nil {
			return nil, err
		}
	}
	defer tx.close()

	// A concurrent identical request may have won while this script ran.
	if saved, err := tx.runRetry(c.identity.Project, c.inputs); err != nil || saved != nil {
		return saved, err
	}
	live, err := tx.identity(p.initial)
	if err != nil {
		return nil, err
	}
	if live != c.work.Identity {
		return nil, fmt.Errorf("%w: current revision is %s", ErrStaleRunBase, live.Revision)
	}
	for _, reference := range c.work.edits.references {
		if reference.purpose == GenerationPurpose && c.inputs.GenerationPermissions[reference.voice] != reference.take.Ref {
			return nil, generationPermissionRequired(reference.voice, reference.take.Ref)
		}
	}
	var committed bool
	defer func() {
		if !committed {
			for _, name := range *published {
				p.metadata.Remove(name)
			}
		}
	}()
	if c.work.changed() || c.work.HasIssueChanges() || len(c.work.edits.repairLinks) > 0 {
		interview, err := tx.interview()
		if err != nil {
			return nil, err
		}
		policy := interview.Policy().Policy
		if err := c.work.checkDocumentChoices(tx, policy); err != nil {
			return nil, err
		}
		if err := c.work.writeIssueChanges(tx, policy); err != nil {
			return nil, err
		}
		repairs, err := c.work.validateRepairAuthority(tx, policy, nil)
		if err != nil {
			return nil, err
		}
		if err := c.writeChanges(tx, interview, repairs, published); err != nil {
			return nil, err
		}
	}
	if err := c.writeReferences(tx, published); err != nil {
		return nil, err
	}
	if err := p.writeRunAuditions(tx, auditions, published); err != nil {
		return nil, err
	}
	if err := tx.writeRecordingQuotes(quotes); err != nil {
		return nil, err
	}
	if !tx.hasRunReceipts {
		if _, err := tx.Exec(runReceiptsSchema); err != nil {
			return nil, err
		}
	}
	r := c.receipt
	if _, err := tx.Exec(`INSERT INTO run_receipts
		(project_id, key, inputs, id, actor, reason, prior_revision, revision, recorded_at, result)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		live.Project, c.inputs.Key, fingerprint(c.inputs), r.ID, r.Actor, r.Reason, r.PriorRevision, r.Revision, r.RecordedAt, result); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	return result, nil
}

func (c RunCommit) writeChanges(tx *catalogTx, interview Interview, repairs map[string][]repairRange, published *[]string) error {
	if !c.work.changed() {
		return nil
	}
	if err := c.work.writeProgramEdit(tx, c.receipt); err != nil {
		return err
	}
	if err := c.work.writeEdits(tx, interview, c.identity.Revision); err != nil {
		return err
	}
	if err := c.writePerformanceEdits(tx, repairs, published); err != nil {
		return err
	}
	if err := c.work.writeSounds(tx, published); err != nil {
		return err
	}
	return c.writePlacementMixes(tx, repairs, published)
}

func (c RunCommit) writePerformanceEdits(tx *catalogTx, repairs map[string][]repairRange, published *[]string) error {
	if len(c.work.edits.performance) == 0 {
		return nil
	}
	if !tx.hasPerformanceEdits {
		if _, err := tx.Exec(editSchema); err != nil {
			return err
		}
	}
	p := c.work.project
	for _, id := range slices.Sorted(maps.Keys(c.work.edits.performance)) {
		edit := c.work.edits.performance[id]
		ref := EditPrefix + rand.Text()
		timing, err := json.Marshal(edit.timing)
		if err != nil {
			return err
		}
		digest := edit.audio.Metadata().Digest
		if _, err := tx.Exec(`INSERT INTO performance_edits (ref, scene_id, take_ref, revision, run_id, digest, frames, timing)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, ref, id, edit.take.Ref, c.identity.Revision, c.receipt.ID,
			digest, edit.audio.Frames(), string(timing)); err != nil {
			return err
		}
		if err := tx.linkRechecks(edit, ref); err != nil {
			return err
		}
		for _, repair := range repairs[id] {
			if repair.window.EndFrame == 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO performance_repair_links (edit_ref, issue_id, issue_version, start_frame, end_frame)
				VALUES (?, ?, ?, ?, ?)`, ref, repair.issue.ID, repair.issue.IssueVersion,
				repair.window.StartFrame, repair.window.EndFrame); err != nil {
				return err
			}
		}
		temp := "edit-stage-" + rand.Text()
		if err := p.stageMedia(temp, func(file *os.File) error { return edit.audio.WriteWAV(file) }); err != nil {
			return err
		}
		name := editWAVName(ref)
		err = p.publishMedia(temp, name, digest)
		p.metadata.Remove(temp)
		if err != nil {
			return err
		}
		*published = append(*published, name)
	}
	return nil
}

// Commands already hold the write transaction. They share the document
// writer with scripts without creating a script retry receipt.
func (p *Project) commandWork(tx *catalogTx, live Identity) *WorkingCopy {
	return (&Inspection{Identity: live, project: p, tx: tx}).WorkingCopy()
}

func (w *WorkingCopy) saveCommand() (Identity, error) {
	if !w.documentsChanged() {
		return w.Identity, nil
	}
	interview, err := w.tx.interview()
	if err != nil {
		return Identity{}, err
	}
	if err := w.checkDocumentChoices(w.tx, interview.Policy().Policy); err != nil {
		return Identity{}, err
	}
	next := w.Identity
	next.Revision = newContentRevision()
	if err := w.writeEdits(w.tx, interview, next.Revision); err != nil {
		return Identity{}, err
	}
	return next, w.tx.Commit()
}

func (w *WorkingCopy) writeEdits(tx *catalogTx, interview Interview, revision string) error {
	var order []string
	if w.edits.scriptSceneOrder != nil {
		scenes, err := w.programSceneRoster()
		if err != nil {
			return err
		}
		order = make([]string, 0, len(scenes))
		for _, scene := range scenes {
			order = append(order, programSceneID(scene.Ref))
		}
	}
	var interviewBody *string
	if w.Title != w.base.Title {
		interview.Answers["title"] = w.Title
	}
	maps.Copy(interview.Answers, w.edits.briefAnswers)
	if w.edits.strategy != "" {
		interview.Answers["strategy"] = w.edits.strategy
	}
	if w.Title != w.base.Title || len(w.edits.briefAnswers) != 0 || w.edits.strategy != "" {
		body, err := json.Marshal(interview)
		if err != nil {
			return err
		}
		interviewBody = new(string(body))
	}
	if err := tx.ensureSchema(); err != nil {
		return err
	}
	if err := tx.insertRevision(revision, interviewBody); err != nil {
		return err
	}
	if err := tx.writeStrategyDefinitions(w.edits.strategies); err != nil {
		return err
	}
	if w.edits.strategy != "" {
		if !tx.hasStrategyChanges {
			if _, err := tx.Exec(strategyChangesSchema); err != nil {
				return err
			}
			tx.hasStrategyChanges = true
		}
		if _, err := tx.Exec(`INSERT INTO strategy_changes (revision, strategy) VALUES (?, ?)`, revision, w.edits.strategy); err != nil {
			return err
		}
	}
	if w.edits.bible != nil {
		if err := tx.saveBriefReplacement(revision, *w.edits.bible); err != nil {
			return err
		}
	} else if len(w.edits.briefAnswers) != 0 || w.Title != w.base.Title {
		text, err := w.BriefText()
		if err != nil {
			return err
		}
		if err := tx.saveBriefAnswers(revision, text); err != nil {
			return err
		}
	}
	existingVoices := slices.Sorted(maps.Keys(w.edits.voices))
	existingVoices = slices.DeleteFunc(existingVoices, func(id string) bool { return slices.Contains(w.edits.newVoices, id) })
	for _, id := range append(existingVoices, w.edits.newVoices...) {
		voice := w.edits.voices[id]
		voice.VoiceRevision = revision
		if err := tx.saveVoice(id, voice); err != nil {
			return err
		}
	}
	if len(w.edits.scenes) != 0 || len(w.edits.membership) != 0 {
		if err := tx.ensureSceneBook(); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(w.edits.scenes)) {
		if slices.Contains(w.edits.newScenes, id) {
			continue
		}
		if err := saveStagedScene(tx, id, revision, w.edits.scenes[id], w.edits.sceneCueNumbers[id], false); err != nil {
			return err
		}
	}
	for _, id := range w.edits.newScenes {
		if err := saveStagedScene(tx, id, revision, w.edits.scenes[id], w.edits.sceneCueNumbers[id], true); err != nil {
			return err
		}
		if after := w.edits.sceneAfter[id]; after != "" {
			if err := tx.moveNewSceneAfter(id, after); err != nil {
				return err
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(w.edits.membership)) {
		event := w.edits.membership[id]
		if err := tx.saveSceneMembership(id, revision, event.Action, event.Reason); err != nil {
			return err
		}
	}
	if err := tx.writeScriptSceneOrder(order); err != nil {
		return err
	}
	return tx.writeGlossaryEdits(w.edits, revision)
}

func saveStagedScene(tx *catalogTx, id, revision string, scene InspectionScene, cueNumber string, added bool) error {
	if added && scene.placeholder {
		return tx.appendScene(id, revision, scene.Source, scene.Draft, nil)
	}
	if scene.Source != "" && scene.SourceRevision == "" {
		var err error
		scene.SourceRevision, err = tx.originalSourceRevision(scene.Source)
		if err != nil {
			return err
		}
	}
	doc := scene.Document()
	if err := doc.validate(tx, scene.Ref, true); err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		SceneScript
		CueIDWatermark string `json:"cue_id_watermark,omitempty"`
	}{scene.SceneScript, cueNumber})
	if err != nil {
		return err
	}
	script := new(string(body))
	if added {
		return tx.appendScene(id, revision, doc.Source, doc.Draft, script)
	}
	return tx.saveSceneDocument(id, revision, doc.Source, doc.Draft, script)
}
