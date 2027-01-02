package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

var ErrStatusRef = errors.New("expected a scene, issue, voice, order or change reference")

type WorkStatus struct {
	Unfinished      []UnfinishedSceneWork `json:"unfinished,omitempty"`
	Production      WorkProduction        `json:"production"`
	Listening       WorkListening         `json:"listening"`
	Editorial       WorkEditorial         `json:"editorial"`
	Approvals       WorkApprovals         `json:"approvals"`
	Policy          EditorialPolicy       `json:"-"`
	question        Question
	source, voice   string
	strategy        Strategy
	scenes          []workScene
	scope           workScope
	issueDetails    []Issue
	changes         []ChangeDetails
	readyChange     bool
	verdicts        []ApprovalStatus
	playable        *WorkDelivery
	currentRender   string
	program         *ScriptProgram
	overloads       map[string]deliveryPartLevels
	currentDelivery string
}

type WorkProduction struct {
	Missing   []WorkItem    `json:"missing_recordings"`
	Unsettled []WorkItem    `json:"unsettled"`
	Delivery  *WorkDelivery `json:"delivery,omitempty"`
	Intake    *Question     `json:"intake,omitempty"`
	Order     *WorkItem     `json:"order,omitempty"`
}

type WorkListening struct {
	Heard     []WorkRange         `json:"heard"`
	Remaining []WorkRange         `json:"remaining"`
	Coverage  []ListeningCoverage `json:"coverage,omitempty"`
}

type WorkRange struct {
	Ref   string `json:"ref"`
	Scene string `json:"scene,omitempty"`
	Stage string `json:"stage,omitempty"`
	PlaybackRange
}

type WorkItem struct {
	Kind   string     `json:"kind"`
	Ref    string     `json:"ref"`
	Scene  string     `json:"scene,omitempty"`
	ID     string     `json:"id,omitempty"`
	State  string     `json:"state,omitempty"`
	Job    string     `json:"job,omitempty"`
	Take   string     `json:"take,omitempty"`
	Needs  []string   `json:"needs,omitempty"`
	Issues []string   `json:"issues,omitempty"`
	Range  *WorkRange `json:"range,omitempty"`
}

type WorkEditorial struct {
	Items []WorkItem `json:"items"`
}

type WorkApprovals struct {
	Pending  int      `json:"pending"`
	Blocking []string `json:"blocking"`
}

type workScene struct {
	InspectionScene
	documentStaged bool
	blockers       []string
	jobs           []string
	missing        []WorkItem
	selected       []Take
	mix            scriptMixRecord
	hasMix         bool
	unfinished     []UnfinishedSceneWork
	flags          []WorkItem
	recovering     bool
}

type workScope struct {
	kind, ref string
	lookup    string
	scenes    map[string]bool
}

func (s workScope) scene(ref string) bool {
	return s.kind == "" || s.scenes[ScenePrefix+programSceneID(ref)]
}

func (s workScope) issue(issue Issue) bool {
	switch s.kind {
	case "order", "change":
		return false
	case "issue":
		return s.ref == IssuePrefix+issue.ID
	default:
		return s.scene(issue.Scene)
	}
}

func (s workScope) change(change ChangeDetails) bool {
	switch s.kind {
	case "":
		return true
	case "order", "issue":
		return false
	case "change":
		return s.ref == change.ID
	case "voice":
		if slices.Contains(change.Needs, s.ref) || slices.Contains(change.Impact.AffectedVoices, s.ref) {
			return true
		}
	}
	return slices.ContainsFunc(change.Impact.AffectedScenes, s.scene) ||
		slices.ContainsFunc(change.Impact.AddedScenes, s.scene)
}

func (r *ChangeRun) statusScope(ref string, base bool, scenes []InspectionScene, issues []Issue) (workScope, error) {
	scope := workScope{ref: ref, scenes: make(map[string]bool)}
	if ref == "" {
		return scope, nil
	}
	switch {
	case strings.HasPrefix(ref, ScenePrefix):
		scope.kind = "scene"
		if index := slices.IndexFunc(scenes, func(scene InspectionScene) bool { return scene.Ref == ref }); index >= 0 {
			scope.lookup = fmt.Sprintf("project.scenes[%d].id", index)
		}
		_, err := r.Scene(programSceneID(ref), base, true)
		scope.scenes[ref] = true
		return scope, err
	case strings.HasPrefix(ref, VoicePrefix):
		scope.kind = "voice"
		id := strings.TrimPrefix(ref, VoicePrefix)
		if _, err := r.Voice(id, base, true); err != nil {
			return scope, err
		}
		if len(ref) > 300 {
			voices, err := r.Voices(base, true)
			if err != nil {
				return scope, err
			}
			if index := slices.Index(voices, id); index >= 0 {
				scope.lookup = fmt.Sprintf("\"voice:\" + project.voices[%d].id", index)
			}
		}
		for _, scene := range scenes {
			if sceneHasVoice(scene, id) {
				scope.scenes[scene.Ref] = true
			}
		}
	case strings.HasPrefix(ref, IssuePrefix):
		scope.kind = "issue"
		for index, issue := range issues {
			if IssuePrefix+issue.ID == ref {
				scope.lookup = fmt.Sprintf("\"issue:\" + project.issues[%d].id", index)
				scope.scenes[ScenePrefix+programSceneID(issue.Scene)] = true
				return scope, nil
			}
		}
		return scope, sceneProblem(ErrIssueMissing, ref, "choose an issue ID from this project")
	case strings.HasPrefix(ref, orderPrefix):
		scope.kind = "order"
		_, err := r.Order(ref, base)
		return scope, err
	case strings.HasPrefix(ref, "change_"):
		scope.kind = "change"
		change, err := r.Change(ref, base)
		for _, scene := range append(slices.Clone(change.Impact.AffectedScenes), change.Impact.AddedScenes...) {
			scope.scenes[ScenePrefix+programSceneID(scene)] = true
		}
		return scope, err
	default:
		// Only a scene can be referred to by an unqualified ID.
		if catalogID.MatchString(ref) {
			return r.statusScope(ScenePrefix+ref, base, scenes, issues)
		}
		return scope, fmt.Errorf("%w: %q", ErrStatusRef, ref)
	}
	return scope, nil
}

func (s WorkStatus) ScopeExpression() string {
	if s.scope.ref == "" {
		return "project.status()"
	}
	ref := scriptQuote(s.scope.ref)
	if len(ref) > 300 && s.scope.lookup != "" {
		ref = s.scope.lookup
	}
	return "project.status(ref=" + ref + ")"
}

func sceneHasVoice(scene InspectionScene, id string) bool {
	return slices.ContainsFunc(scene.Cues, func(c Cue) bool { return c.Kind == "dialogue" && c.Voice == id })
}

func (r *ChangeRun) WorkStatus(ref string, base bool, options mix.ReadOptions) (WorkStatus, error) {
	out := WorkStatus{
		Production: WorkProduction{Missing: []WorkItem{}, Unsettled: []WorkItem{}},
		Listening:  WorkListening{Heard: []WorkRange{}, Remaining: []WorkRange{}},
		Editorial:  WorkEditorial{Items: []WorkItem{}},
		Approvals:  WorkApprovals{Blocking: []string{}},
	}
	sceneScoped := strings.HasPrefix(ref, ScenePrefix) || catalogID.MatchString(ref)
	scenes, err := r.Scenes(base, !sceneScoped)
	if err != nil {
		return out, err
	}
	var issues []Issue
	if sceneScoped {
		issues, err = r.workSceneIssues(programSceneID(ref), base)
	} else {
		issues, err = r.Issues(base)
	}
	if err != nil {
		return out, err
	}
	out.scope, err = r.statusScope(ref, base, scenes, issues)
	if err != nil {
		return out, err
	}
	out.Policy, err = r.base.EditorialPolicy()
	if err != nil {
		return out, err
	}
	if err := r.observe(decisionReadPrefix + policyTarget); err != nil {
		return out, err
	}
	out.strategy, err = r.Strategy(base)
	if err != nil {
		return out, err
	}
	if err = r.readWorkIntake(&out, base); err != nil {
		return out, err
	}
	if out.question.Field != "" {
		out.Production.Intake = &out.question
	}

	active := make(map[string]bool, len(scenes))
	for _, scene := range scenes {
		active[scene.Ref] = true
	}
	if out.scope.kind != "order" {
		view, err := r.decisionView(base)
		if err != nil {
			return out, err
		}
		for _, scene := range scenes {
			if !out.scope.scene(scene.Ref) {
				continue
			}
			item, err := r.describeWorkScene(scene, out.strategy, base, view)
			if err != nil {
				return out, err
			}
			switch {
			case len(item.blockers) != 0:
				out.Production.Missing = append(out.Production.Missing, WorkItem{Kind: "draft", Ref: scene.Ref, State: "draft"})
			case len(item.jobs) == 0:
				out.Production.Missing = append(out.Production.Missing, WorkItem{Kind: "missing_recording", Ref: scene.Ref, State: "missing_recording"})
			default:
				out.Production.Missing = append(out.Production.Missing, item.missing...)
			}
			out.Unfinished = append(out.Unfinished, item.unfinished...)
			out.scenes = append(out.scenes, item)
		}
	}
	for _, issue := range issues {
		if (active[ScenePrefix+programSceneID(issue.Scene)] || issue.programRecheck()) && openDeliveryIssue(issue) && out.scope.issue(issue) {
			out.issueDetails = append(out.issueDetails, issue)
		}
	}
	if err := r.readWorkOrders(&out, base); err != nil {
		return out, err
	}
	if err := r.readWorkListening(&out, base, options); err != nil {
		return out, err
	}
	if err := r.readWorkDelivery(&out, base); err != nil {
		return out, err
	}
	if err := r.readWorkApprovals(&out, base); err != nil {
		return out, err
	}
	if err := r.readWorkEditorial(&out, base, options); err != nil {
		return out, err
	}
	if err := r.readWorkOverloads(&out, base, options); err != nil {
		return out, err
	}
	out.compactFinishedWork()
	return out, nil
}

func (r *ChangeRun) workSceneIssues(scene string, base bool) ([]Issue, error) {
	issues, err := r.base.tx.issuesForScene("", scene, false)
	if err != nil {
		return nil, err
	}
	r.reads[sceneStatusIssuesPrefix+scene] = sceneStatusIssueVersion(issues)
	if !base {
		issues = overlayIssues(issues, r.work.edits.issueChanges, r.work.edits.issues)
	}
	return issues, nil
}

func sceneStatusIssueVersion(issues []Issue) string {
	versions := make([]string, 0, len(issues))
	for _, issue := range issues {
		if openDeliveryIssue(issue) {
			versions = append(versions, issue.IssueVersion)
		}
	}
	return fingerprint(versions)
}

func (r *ChangeRun) readWorkIntake(out *WorkStatus, base bool) error {
	if out.scope.kind != "" {
		return nil
	}
	if err := r.SourceRefs(base, true, func(ref string) error {
		if out.source == "" {
			out.source = ref
		}
		return nil
	}); err != nil {
		return err
	}
	voices, err := r.Voices(base, true)
	if err != nil {
		return err
	}
	if len(voices) > 0 {
		out.voice = voices[0]
	}
	switch {
	case out.source == "":
		out.question = Question{Field: "story", Question: "This project needs a story."}
	default:
		if err := r.observe(briefRef); err != nil {
			return err
		}
		for _, field := range briefFields {
			if r.view(base).briefAnswer(field.key) == "" {
				out.question = field.prompt(out.source)
				return nil
			}
		}
		if out.strategy.Layout == "" {
			out.question = interviewFields[len(briefFields)].prompt("")
		}
	}
	return nil
}

func (r *ChangeRun) describeWorkScene(scene InspectionScene, strategy Strategy, base bool, view *approvalView) (workScene, error) {
	id := programSceneID(scene.Ref)
	_, staged := r.work.edits.scenes[id]
	item := workScene{InspectionScene: scene, documentStaged: !base && staged}
	var err error
	item.blockers, err = r.SceneBlockers(scene.Scene, base)
	if err != nil {
		return item, err
	}
	if len(item.blockers) == 0 {
		item.jobs, err = recordingJobs(scene.Scene, strategy)
		if err != nil && strategy.Layout != "" {
			return item, err
		}
		for _, job := range item.jobs {
			ref, err := r.takeSelection(id, job, base)
			if err != nil {
				return item, err
			}
			if ref == "" {
				item.missing = append(item.missing, WorkItem{Kind: "missing_recording", Ref: scene.Ref, State: "missing_recording", Job: job})
				continue
			}
			take, err := r.Take(ref, base)
			if err != nil {
				return item, err
			}
			if (base || !r.isStagedWorkTake(take.Ref)) && r.storage.verifyOriginal(take) != nil {
				item.missing = append(item.missing, WorkItem{Kind: "unavailable_selected_take", Ref: scene.Ref, State: "unavailable_selected_take", Job: job, Take: take.Ref})
				continue
			}
			item.selected = append(item.selected, take)
		}
	}
	item.mix, err = r.currentMixRecord(id, base)
	if err != nil {
		return item, err
	}
	item.hasMix = item.mix.Ref != "" || !item.mix.Settings.empty()
	item.mix.Ref, item.mix.Revision = "", ""
	item.unfinished, err = r.sceneUnfinished(view, id, item.mix, base)
	if err != nil {
		return item, err
	}
	for _, p := range item.mix.Settings.Placements {
		if p.UnresolvedReason != "" {
			item.flags = append(item.flags, WorkItem{Kind: "placement", Ref: scene.Ref, Scene: scene.Ref, ID: p.ID, State: "unresolved"})
		}
	}
	for _, e := range item.mix.Settings.Envelopes {
		if e.UnresolvedReason != "" {
			item.flags = append(item.flags, WorkItem{Kind: "envelope", Ref: scene.Ref, Scene: scene.Ref, ID: e.ID, State: "unresolved"})
		}
	}
	for _, g := range item.mix.Settings.Gaps {
		if g.UnresolvedReason != "" {
			item.flags = append(item.flags, WorkItem{Kind: "gap", Ref: scene.Ref, Scene: scene.Ref, ID: g.ID, State: "unresolved"})
		}
	}
	return item, nil
}

func (r *ChangeRun) isStagedWorkTake(ref string) bool {
	return slices.ContainsFunc(r.work.edits.scriptTakes, func(t Take) bool { return t.Ref == ref })
}

func (r *ChangeRun) readWorkOrders(out *WorkStatus, base bool) error {
	// A scene lists only submitted parts here. Their unsettled state comes
	// from the spending ledger, which does not invalidate a preview.
	return r.visitOrders(base, out.scope.kind != "scene", func(order Order) error {
		if out.scope.kind == "order" && order.ID != out.scope.ref || out.scope.kind == "issue" || out.scope.kind == "change" {
			return nil
		}
		if out.scope.kind == "order" {
			out.Production.Order = &WorkItem{Kind: "order", Ref: order.ID, State: order.State}
		}
		for _, part := range order.Parts {
			if out.scope.kind != "order" && !out.scope.scene(part.Scene) {
				continue
			}
			switch part.State {
			case "uncertain", "recovery", "recoverable", "pending", "recorded", "in_use":
				if !part.HasSubmission() || part.State == "recorded" && part.ChargeMicros != nil {
					continue
				}
			default:
				if !part.HasSubmission() || part.ChargeMicros != nil || part.HoldMicros == nil || *part.HoldMicros == 0 {
					continue
				}
			}
			out.Production.Unsettled = append(out.Production.Unsettled, WorkItem{Kind: "order_part", Ref: order.ID, ID: part.ID, Scene: part.Scene, Job: part.Job, State: part.State})
			for i := range out.scenes {
				if out.scenes[i].Ref == part.Scene && slices.ContainsFunc(out.scenes[i].missing, func(item WorkItem) bool { return item.Job == part.Job }) {
					out.scenes[i].recovering = true
				}
			}
		}
		return nil
	})
}

func (r *ChangeRun) readWorkApprovals(out *WorkStatus, base bool) error {
	view, err := r.decisionView(base)
	if err != nil {
		return err
	}
	var targets []string
	for _, scene := range out.scenes {
		if out.scope.kind == "issue" || out.scope.kind == "change" {
			continue
		}
		related, err := view.sceneTargets(programSceneID(scene.Ref))
		if err != nil {
			return err
		}
		if out.scope.kind == "voice" {
			related = []string{out.scope.ref}
		}
		targets = append(targets, related...)
	}
	if out.scope.kind == "" {
		voices, err := r.Voices(base, true)
		if err != nil {
			return err
		}
		for _, voice := range voices {
			targets = append(targets, VoicePrefix+voice)
		}
	}
	if out.scope.kind == "voice" {
		targets = append(targets, out.scope.ref)
	}
	for _, target := range targets {
		if err := r.observeDecisionTarget(target); err != nil {
			return err
		}
	}
	out.verdicts, err = view.statusesFor(targets)
	if err != nil {
		return err
	}
	for _, verdict := range out.verdicts {
		if verdict.State == ApprovalApproved || verdict.retired {
			continue
		}
		if strings.HasPrefix(verdict.Target, ScenePrefix) || out.scope.kind == "voice" {
			out.Approvals.Blocking = append(out.Approvals.Blocking, verdict.Target)
		}
	}
	if out.scope.kind == "" && out.currentDelivery != "" {
		delivery, err := r.base.tx.publishedDelivery(out.currentDelivery)
		if err != nil {
			return err
		}
		if delivery.Ref != "" {
			if err := r.observe(decisionReadPrefix + delivery.Ref); err != nil {
				return err
			}
			verdict, err := r.base.tx.deliveryApproval(delivery, nil)
			if err != nil {
				return err
			}
			if verdict.State != ApprovalApproved {
				out.Approvals.Blocking = append(out.Approvals.Blocking, delivery.Ref)
				out.verdicts = append(out.verdicts, verdict)
			}
		}
	}
	out.Approvals.Pending = len(out.Approvals.Blocking)
	return nil
}

func (r *ChangeRun) readWorkEditorial(out *WorkStatus, base bool, options mix.ReadOptions) error {
	if err := r.readWorkChecks(out, base, options); err != nil {
		return err
	}
	if err := r.readWorkChanges(out, base); err != nil {
		return err
	}
	for _, state := range []string{"verify", "open", "chosen"} {
		for _, issue := range out.issueDetails {
			guidance := r.issueGuidance(issue, out.Policy.Policy)
			if guidance.State != state {
				continue
			}
			item := issueWorkItem(guidance)
			if issue.programRecheck() && slices.ContainsFunc(out.Editorial.Items, func(other WorkItem) bool {
				return other.Kind == item.Kind && other.Ref == item.Ref
			}) {
				continue
			}
			out.Editorial.Items = append(out.Editorial.Items, item)
		}
	}
	for _, verdict := range out.verdicts {
		if verdict.State == ApprovalRevisionRequested && verdict.verdictActor == "producer" {
			out.Editorial.Items = append(out.Editorial.Items, WorkItem{Kind: "revise", Ref: verdict.Target})
		}
	}
	if out.scope.kind == "" && out.program != nil {
		for _, placement := range out.program.Placements {
			if placement.UnresolvedReason != "" {
				out.Editorial.Items = append(out.Editorial.Items, WorkItem{
					Kind: "program_placement", Ref: programDependency, ID: placement.ID, State: "unresolved",
				})
			}
		}
	}
	if out.scope.kind == "" || out.scope.kind == "scene" || out.scope.kind == "voice" {
		for _, scene := range out.scenes {
			out.Editorial.Items = append(out.Editorial.Items, scene.editorialEdits()...)
		}
	}
	for _, verdict := range out.verdicts {
		if verdict.State == ApprovalRevisionRequested && verdict.verdictActor == "agent" && !verdict.retired {
			out.Editorial.Items = append(out.Editorial.Items, WorkItem{Kind: "agent_revise", Ref: verdict.Target})
		}
	}
	return nil
}

func (scene workScene) editorialEdits() []WorkItem {
	if !slices.ContainsFunc(scene.selected, func(take Take) bool { return take.Job == performanceJob }) {
		return scene.flags
	}
	var work []WorkItem
	for _, item := range scene.unfinished {
		if item.Kind != unplacedSound {
			continue
		}
		work = append(work, WorkItem{Kind: item.Kind, Ref: item.Scene, Scene: item.Scene, Job: item.Job, Take: item.Take})
		if !scene.hasMix {
			break // One first mix can place all of this scene's sounds.
		}
	}
	for _, flag := range scene.flags {
		if flag.Kind == "placement" && slices.ContainsFunc(scene.unfinished, func(item UnfinishedSceneWork) bool {
			return item.placement == flag.ID
		}) {
			continue // Placement guidance includes this unresolved edit.
		}
		work = append(work, flag)
	}
	return work
}

func issueWorkItem(guidance IssueGuidance) WorkItem {
	item := WorkItem{Kind: "issue", Ref: IssuePrefix + guidance.ID, Scene: guidance.Scene, State: guidance.State}
	if guidance.CheckRange != nil {
		item.Range = &WorkRange{Ref: item.Ref, Scene: item.Scene, PlaybackRange: *guidance.CheckRange}
		if guidance.Result != nil {
			item.Range.Stage = MixReviewStage
			if guidance.Result.Program != nil {
				item.Range.Stage = ProgramReviewStage
			}
		}
	}
	return item
}

func (r *ChangeRun) readWorkChanges(out *WorkStatus, base bool) error {
	scope := out.scope
	if scope.kind == "order" || scope.kind == "issue" {
		return nil
	}
	consultative := out.Policy.Policy == "consultative"
	ownScope := scope.kind == "change"
	var candidates []ChangeDetails
	if scope.kind == "scene" {
		var err error
		candidates, err = r.sceneWaitingChanges(scope.ref, base, consultative)
		if err != nil {
			return err
		}
	} else {
		var ids []string
		if err := r.Changes(base, func(change ChangeSummary) error {
			if change.State == "pending" && (!ownScope || scope.ref == change.ID) && (ownScope || consultative || len(change.Needs) != 0) {
				ids = append(ids, change.ID)
			}
			return nil
		}); err != nil {
			return err
		}
		for _, id := range ids {
			change, err := r.Change(id, base)
			if err != nil {
				return err
			}
			if scope.change(change) {
				candidates = append(candidates, change)
			}
		}
	}
	for _, change := range candidates {
		needs, ready, err := r.workChangeNeeds(change, out.Policy.Policy, base, ownScope)
		if err != nil {
			return err
		}
		if len(needs) == 0 {
			out.readyChange = ready
			continue
		}
		change.Needs = needs
		out.changes = append(out.changes, change)
		if scope.kind != "" && !ownScope {
			needs = nil
			for _, need := range change.Needs {
				if strings.HasPrefix(need, "Producer choice") {
					needs = append(needs, "producer choice")
				} else if scope.kind == "voice" && scope.ref == need {
					needs = append(needs, need)
				}
			}
		}
		out.Editorial.Items = append(out.Editorial.Items, WorkItem{Kind: "waiting_change", Ref: change.ID, Needs: needs})
	}
	return nil
}

func (r *ChangeRun) workChangeNeeds(change ChangeDetails, policy string, base, ownScope bool) ([]string, bool, error) {
	var needs []string
	for _, need := range change.Needs {
		if !strings.HasPrefix(need, "Producer choice") {
			needs = append(needs, need)
		}
	}
	checkReady := ownScope && len(needs) == 0
	if policy != "consultative" && !checkReady {
		return needs, false, nil
	}
	edits, staged, err := r.workChangeEdits(change.ID, base)
	if err != nil {
		return nil, false, err
	}
	tx := r.base.tx
	scope, err := r.base.project.editorialScope(tx, edits, change.Impact.SpokenChanges)
	if err != nil {
		return nil, false, err
	}
	if policy == "consultative" && len(scope.choices) != 0 || checkReady {
		plan, err := tx.checkSoundIssues(edits)
		if errors.Is(err, ErrIssueOverlap) || errors.Is(err, ErrVerificationResult) {
			checkReady = false
		} else if err != nil {
			return nil, false, err
		}
		scope.applyIssueCoverage(edits, plan.covered)
	}
	if policy == "consultative" && len(scope.choices) != 0 {
		if err := r.observe(decisionReadPrefix + change.ID); err != nil {
			return nil, false, err
		}
		for scene, targets := range scope.choices {
			if err := r.observe(decisionReadPrefix + scene); err != nil {
				return nil, false, err
			}
			for _, target := range targets {
				if err := r.observe(decisionReadPrefix + target); err != nil {
					return nil, false, err
				}
			}
		}
	}
	used, missing, err := tx.editorialChoices(scope, policy, change.ID)
	if err != nil {
		return nil, false, err
	}
	if len(missing) != 0 {
		return append(needs, choiceGuidance(change.ID, change.BaseRevision, missing)), false, nil
	}
	if !checkReady || staged {
		return needs, false, nil
	}
	var run string
	var reads, writes []byte
	if err := tx.QueryRow(`SELECT c.run_id, r.reads, c.writes
		FROM saved_changes c JOIN saved_change_runs r ON r.project_id = c.project_id AND r.id = c.run_id
		WHERE c.project_id = ? AND c.id = ?`, tx.projectID, change.ID).Scan(&run, &reads, &writes); err != nil {
		return nil, false, err
	}
	err = tx.compareSavedChangeDependencies(reads, writes, run, r.startedAt.UnixMilli())
	if err == nil {
		err = tx.checkLaterDecisions(scope, edits, used)
	}
	var stale *StaleChange
	if errors.As(err, &stale) {
		return needs, false, nil
	}
	return needs, err == nil, err
}

func (r *ChangeRun) workChangeEdits(id string, base bool) (savedEdits, bool, error) {
	if !base {
		for _, candidate := range r.candidates {
			if candidate.preview.ID == id {
				return candidate.edits, true, nil
			}
		}
	}
	var data []byte
	tx := r.base.tx
	if err := tx.QueryRow(`SELECT edits FROM saved_changes WHERE project_id = ? AND id = ?`, tx.projectID, id).Scan(&data); err != nil {
		return savedEdits{}, false, err
	}
	var edits savedEdits
	err := json.Unmarshal(data, &edits)
	return edits, false, err
}
