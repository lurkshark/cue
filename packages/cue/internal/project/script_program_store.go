package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
)

const scriptProgramSchema = `
CREATE TABLE IF NOT EXISTS script_program_history (
	position INTEGER PRIMARY KEY,
	revision TEXT NOT NULL UNIQUE REFERENCES content_revisions(revision),
	reason TEXT NOT NULL,
	scenes BLOB NOT NULL,
	body BLOB NOT NULL,
	order_changed INTEGER NOT NULL
) STRICT;`

type ScriptProgramVersion struct {
	Revision      string   `json:"revision"`
	Reason        string   `json:"reason"`
	ChangedScenes []string `json:"changed_scenes"`
}

func (c *catalogTx) hasScriptProgramHistory() (bool, error) {
	if c == nil {
		return false, nil
	}
	var exists bool
	err := c.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'script_program_history')").Scan(&exists)
	return exists, err
}

func (c *catalogTx) currentScriptProgramPlan() (scriptProgramPlan, error) {
	var plan scriptProgramPlan
	exists, err := c.hasScriptProgramHistory()
	if err != nil || !exists {
		return plan, err
	}
	var body []byte
	err = c.QueryRow("SELECT json_extract(body, '$.Plan') FROM script_program_history ORDER BY position DESC LIMIT 1").Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return plan, nil
	}
	if err != nil {
		return plan, err
	}
	return plan, json.Unmarshal(body, &plan)
}

func (c *catalogTx) scriptProgramVersion() (string, error) {
	exists, err := c.hasScriptProgramHistory()
	if err != nil || !exists {
		return "", err
	}
	var revision string
	err = c.QueryRow("SELECT revision FROM script_program_history ORDER BY position DESC LIMIT 1").Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}

func (r *ChangeRun) ProgramHistory() ([]ScriptProgramVersion, error) {
	out := []ScriptProgramVersion{}
	if err := r.observe(programDependency); err != nil {
		return nil, err
	}
	exists, err := r.base.tx.hasScriptProgramHistory()
	if err != nil || !exists {
		return out, err
	}
	rows, err := r.base.tx.Query("SELECT revision, reason, scenes FROM script_program_history ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row ScriptProgramVersion
		var body []byte
		if err := rows.Scan(&row.Revision, &row.Reason, &body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(body, &row.ChangedScenes); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (c *catalogTx) scriptProgramAt(revision string) (ScriptProgram, error) {
	p := ScriptProgram{Revision: revision, committed: true}
	exists, err := c.hasScriptProgramHistory()
	if err != nil {
		return p, err
	}
	var body []byte
	if !exists {
		err = sql.ErrNoRows
	} else {
		err = c.QueryRow("SELECT body FROM script_program_history WHERE revision = ?", revision).Scan(&body)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return p, sceneProblem(ErrProgramEditMissing, revision, "choose a committed revision from program.history()")
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return p, err
	}
	for i := range p.Scenes {
		p.Scenes[i].Mix.Scene = p.Scenes[i].ID
	}
	return p, nil
}

func (r *ChangeRun) ProgramAt(revision string) (ScriptProgram, error) {
	return r.base.tx.scriptProgramAt(revision)
}

func (r *ChangeRun) RestoreProgramScene(id, revision, issue string) error {
	id = programSceneID(id)
	old, err := r.ProgramAt(revision)
	if err != nil {
		return err
	}
	if _, err := old.Scene(id); err != nil {
		return err
	}
	return r.changeProgram(issue, func(current ScriptProgram, plan *scriptProgramPlan) error {
		if _, err := current.Scene(id); err != nil {
			return err
		}
		delete(plan.Gaps, id)
		if gap, ok := old.Plan.Gaps[id]; ok {
			plan.Gaps[id] = gap
		}
		hasScene := func(key string) bool { a, b, _ := strings.Cut(key, ":"); return a == id || b == id }
		for key := range plan.Joins {
			if hasScene(key) {
				delete(plan.Joins, key)
			}
		}
		for key, ms := range old.Plan.Joins {
			if hasScene(key) {
				plan.Joins[key] = ms
			}
		}
		plan.Placements = slices.DeleteFunc(plan.Placements, func(p ScriptProgramPlacement) bool { return p.Position.Scene == id })
		for _, p := range old.Plan.Placements {
			if p.Position.Scene != id {
				continue
			}
			if slices.ContainsFunc(plan.Placements, func(item ScriptProgramPlacement) bool { return item.ID == p.ID }) {
				return InvalidPlacement(p.ID, "rename the existing placement before restoring this scene")
			}
			plan.Placements = append(plan.Placements, p)
		}
		return nil
	})
}

func (v *Inspection) programSceneRoster() ([]InspectionScene, error) {
	stored, err := v.tx.orderedScenes(true, true)
	if err != nil {
		return nil, err
	}
	scenes := make([]InspectionScene, 0, len(stored))
	for _, record := range stored {
		scene, err := v.inspectionScene(record)
		if err != nil {
			return nil, err
		}
		scenes = append(scenes, scene)
	}
	if v.edits == nil {
		return scenes, nil
	}
	for _, id := range v.edits.newScenes {
		scene := v.withMembership(id, v.edits.scenes[id])
		i := len(scenes)
		if after := v.edits.sceneAfter[id]; after != "" {
			i = slices.IndexFunc(scenes, func(s InspectionScene) bool { return s.Ref == ScenePrefix+after }) + 1
		}
		scenes = slices.Insert(scenes, i, scene)
	}
	if v.edits.scriptSceneOrder != nil {
		byID := make(map[string]InspectionScene, len(scenes))
		for _, s := range scenes {
			byID[programSceneID(s.Ref)] = s
		}
		ordered := make([]InspectionScene, 0, len(scenes))
		for _, id := range v.edits.scriptSceneOrder {
			if s, ok := byID[id]; ok {
				ordered = append(ordered, s)
				delete(byID, id)
			}
		}
		for _, s := range scenes {
			id := programSceneID(s.Ref)
			if _, ok := byID[id]; !ok {
				continue
			}
			i := len(ordered)
			if after := v.edits.sceneAfter[id]; after != "" {
				i = slices.IndexFunc(ordered, func(s InspectionScene) bool { return s.Ref == ScenePrefix+after }) + 1
			}
			ordered = slices.Insert(ordered, i, s)
		}
		scenes = ordered
	}
	return scenes, nil
}

func (v *Inspection) checkInsertionAgainstOverlaps(after string) error {
	plan, err := v.scriptProgramPlan()
	if err != nil || len(plan.Joins) == 0 {
		return err
	}
	scenes, err := v.Scenes()
	if err != nil {
		return err
	}
	for i := 1; i < len(scenes); i++ {
		if scenes[i-1].Ref == ScenePrefix+after {
			next := programSceneID(scenes[i].Ref)
			if _, ok := plan.Joins[joinKey(after, next)]; ok {
				return splitProgramOverlap(after, next)
			}
			break
		}
	}
	return nil
}

func (v *Inspection) validateRosterJoins(restoring string) error {
	plan, err := v.scriptProgramPlan()
	if err != nil || len(plan.Joins) == 0 {
		return err
	}
	scenes, err := v.programSceneRoster()
	if err != nil {
		return err
	}
	order := make([]string, 0, len(scenes))
	for _, scene := range scenes {
		id := programSceneID(scene.Ref)
		if !scene.Retired || id == restoring {
			order = append(order, id)
		}
	}
	return validateProgramJoins(plan, order)
}

func (c *catalogTx) writeScriptSceneOrder(ids []string) error {
	if ids == nil || len(ids) == 0 {
		return nil
	}
	if _, err := c.Exec("UPDATE scene_book SET position = -position"); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := c.Exec("UPDATE scene_book SET position = ? WHERE id = ?", i+1, id); err != nil {
			return err
		}
	}
	return nil
}

func (e savedEdits) mayChangeProgram() bool {
	return e.ProgramPlan != nil || e.SceneOrder != nil || len(e.NewScenes)+len(e.Membership)+len(e.SceneSound)+len(e.Mixes)+len(e.TakeSelections)+len(e.PerformanceEdits) != 0 || e.Strategy != ""
}

func (e savedEdits) maySplitProgramJoins() bool {
	if len(e.SceneAfter) != 0 || e.SceneOrder != nil {
		return true
	}
	for _, event := range e.Membership {
		if event.Action == "restore" {
			return true
		}
	}
	return false
}

func programIDs(p ScriptProgram) []string {
	out := make([]string, len(p.Scenes))
	for i, s := range p.Scenes {
		out[i] = s.ID
	}
	return out
}

func programChangedScenes(before, after ScriptProgram) []string {
	changed := []string{}
	mark := func(id string) {
		ref := ScenePrefix + id
		if !slices.Contains(changed, ref) {
			changed = append(changed, ref)
		}
	}
	ids := programIDs(before)
	for i, s := range after.Scenes {
		j := slices.Index(ids, s.ID)
		if j < 0 {
			mark(s.ID)
			continue
		}
		old := before.Scenes[j]
		a, aOK := before.Plan.Gaps[s.ID]
		b, bOK := after.Plan.Gaps[s.ID]
		if i != j || a != b || aOK != bOK || old.timingPin() != s.timingPin() ||
			before.Plan.DefaultGap != after.Plan.DefaultGap && i > 0 && !bOK ||
			before.overlap(j) != after.overlap(i) || before.overlap(j+1) != after.overlap(i+1) {
			mark(s.ID)
		}
	}
	for _, s := range before.Scenes {
		if _, err := after.Scene(s.ID); err != nil {
			mark(s.ID)
		}
	}
	for _, item := range after.Placements {
		old, err := before.Placement(item.ID)
		if err != nil || !reflect.DeepEqual(item.ScriptProgramPlacement, old.ScriptProgramPlacement) {
			if id := item.Position.Scene; id != "" {
				mark(id)
			} else if id := after.sceneAt(item.StartFrame).ID; id != "" {
				mark(id)
			}
		}
	}
	for _, item := range before.Placements {
		if _, err := after.Placement(item.ID); err != nil {
			if id := item.Position.Scene; id != "" {
				mark(id)
			} else if id := before.sceneAt(item.StartFrame).ID; id != "" {
				mark(id)
			}
		}
	}
	return changed
}

func programRun(view *Inspection) *ChangeRun {
	return NewChangeRun(view, view.project, time.Time{})
}

func (e savedEdits) writeScriptProgram(p *Project, tx *catalogTx, before ScriptProgram, rev, reason string) error {
	if !e.mayChangeProgram() {
		return nil
	}
	view, err := p.inspectCatalog(tx)
	if err != nil {
		return err
	}
	run := programRun(view)
	run.work.edits.scriptProgram = e.ProgramPlan
	after, err := run.Program(false)
	if err != nil {
		return err
	}
	if err := run.checkProgramIssues(e, before, after, rev); err != nil {
		return err
	}
	changed := programChangedScenes(before, after)
	if len(changed) == 0 && equalProgramPlans(before.Plan, after.Plan) {
		return nil
	}
	body, err := json.Marshal(after)
	if err != nil {
		return err
	}
	scenes, err := json.Marshal(changed)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(scriptProgramSchema); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO script_program_history(revision,reason,scenes,body,order_changed) VALUES (?,?,?,?,?)",
		rev, reason, scenes, body, e.SceneOrder != nil)
	return err
}

type scriptProgramOperation struct {
	Issue string
	Spans []ReviewSpan
}

func (r *ChangeRun) noteProgramOperation(before, after ScriptProgram, issue string) {
	if issue != "" {
		r.programOperations = append(r.programOperations, scriptProgramOperation{strings.TrimPrefix(issue, IssuePrefix), programChangeSpans(before, after)})
	}
}

func (r *ChangeRun) validateProgramIssues(edits savedEdits) error {
	if !edits.mayChangeProgram() {
		return nil
	}
	quiet := *r
	quiet.reads = make(map[string]string)
	before, err := quiet.Program(true)
	if err != nil {
		return err
	}
	after, err := quiet.Program(false)
	if err != nil {
		return err
	}
	return quiet.checkProgramIssues(edits, before, after, "")
}

func (issue Issue) programRecheck() bool {
	return issue.Result != nil && issue.Result.Program != nil && issue.Result.Recheck
}

func (issue Issue) programCheckWindow(frames int64) ReviewSpan {
	if issue.Verification != nil && !issue.programCheckMoved {
		window := ReviewSpan{issue.Verification.StartMS * mixFramesPerMS, issue.Verification.EndMS * mixFramesPerMS}
		if issue.Result == nil {
			offset := issue.ScriptEvidence.Window.StartFrame - issue.StartMS*mixFramesPerMS
			window.StartFrame += offset
			window.EndFrame += offset
		}
		window.EndFrame = min(window.EndFrame, frames)
		return window
	}
	if issue.Result != nil && issue.Result.Program != nil {
		return issue.Result.Window
	}
	return issue.ScriptEvidence.Window
}

func (r *ChangeRun) checkProgramIssues(edits savedEdits, before, after ScriptProgram, revision string) error {
	c := r.base.tx
	items, err := c.issues("", false)
	if err != nil {
		return err
	}
	for _, event := range edits.IssueChanges {
		if event.Report != nil {
			items = append(items, *event.Report)
		}
	}
	var spans []ReviewSpan
	var comparison *programIssueComparison
	for _, item := range items {
		if item.Stage != ProgramReviewStage || item.SupersededBy != "" || item.ScriptEvidence == nil {
			continue
		}
		if item.retired && item.Verification == nil && !item.programRecheck() {
			continue
		}
		window := item.programCheckWindow(before.Frames)
		dest := window
		changed := false
		tracked := item.Verification != nil || item.programRecheck()
		if tracked {
			if revision == "" && item.Verification != nil {
				continue
			}
			if comparison == nil {
				pair := r.programIssueComparison(before, after)
				comparison = &pair
			}
			dest, changed, err = comparison.locate(window, item.Scene)
			if err != nil {
				return err
			}
		} else {
			if spans == nil {
				spans = programChangeSpans(before, after)
			}
			changed = overlapsProgramIssue(spans, window)
			dest.StartFrame = min(window.StartFrame, max(0, after.Frames-1))
			dest.EndFrame = min(window.EndFrame, after.Frames)
		}
		if !changed && dest == window {
			continue
		}
		if item.Verification == nil {
			allowed := item.Resolution != nil && item.Resolution.Action == "edit" && slices.ContainsFunc(edits.ProgramOperations, func(op scriptProgramOperation) bool {
				return op.Issue == item.ID && (overlapsProgramIssue(op.Spans, window) || overlapsProgramIssue(op.Spans, dest))
			})
			if !allowed {
				return sceneProblem(ErrIssueOverlap, IssuePrefix+item.ID, "name the affected issue and follow its chosen remedy")
			}
			if slices.ContainsFunc(edits.IssueChanges, func(change issueChange) bool { return change.ID == item.ID && change.Check != nil }) {
				return sceneProblem(ErrVerificationResult, IssuePrefix+item.ID, "apply the audio change before checking its result")
			}
		}
		if revision == "" || !tracked && dest.EndFrame <= dest.StartFrame {
			continue
		}
		result := scriptIssueResult{Program: &after, Window: dest, Ref: programDependency, Recheck: tracked, Moved: !changed && item.Verification != nil, Revision: revision}
		if err := c.saveScriptIssueResult(item, result); err != nil {
			return err
		}
		if err := c.recordIssueDecisionRevision(IssuePrefix+item.ID, revision); err != nil {
			return err
		}
	}
	return nil
}

func overlapsProgramIssue(spans []ReviewSpan, window ReviewSpan) bool {
	return slices.ContainsFunc(spans, func(span ReviewSpan) bool {
		return span.StartFrame < window.EndFrame && window.StartFrame < span.EndFrame
	})
}

func (p ScriptProgram) CandidateAudio(ctx context.Context, r *ChangeRun, start, end int64) (ScriptAudio, error) {
	from, to, ok := workingIssueRange(start, end, p.Frames)
	if !ok {
		return ScriptAudio{}, fmt.Errorf("%w: choose a range within the candidate's program", ErrPlaybackRange)
	}
	p.committed = false
	audio, err := r.RenderProgram(ctx, p, false)
	if err != nil {
		return ScriptAudio{}, err
	}
	value, err := audio.Value.Clip(from, to)
	if err != nil {
		return ScriptAudio{}, err
	}
	return audio.ClipForPlayback(value, from, to), nil
}
