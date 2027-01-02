package project

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/mix"
)

const (
	changeLifetime            = 7 * 24 * time.Hour
	sceneMembershipPrefix     = "scene-membership:"
	sceneWaitingChangesPrefix = "scene-waiting-changes:"
	sceneStatusIssuesPrefix   = "scene-status-issues:"
	sceneStatusRendersPrefix  = "scene-status-renders:"
	sceneStatusTakesPrefix    = "scene-status-takes:"
)

type changeDependency struct {
	Ref     string `json:"ref"`
	Version string `json:"version"`
}

// ChangeRun stages choices on one inspection. It owns the read set shared by
// the choices. Each choice has its own immutable edits and write set.
type ChangeRun struct {
	base            *Inspection
	work            *WorkingCopy
	startedAt       time.Time
	candidates      []savedCandidate
	decisions       []DecisionPreview
	publications    []publication
	reads           map[string]string
	sources         []stagedSource
	sourceHistory   map[string]stagedSource
	programs        map[string]scriptProgram
	storage         *Project
	audioReads      map[string]audioAsset
	audioStages     map[string]string
	audioRepairs    map[string]audioAsset
	voiceSamples    []stagedVoiceSample
	voiceGeneration map[string]stagedGenerationEdit
	soundChanges    []soundChange
	orders          []Order

	programOperations []scriptProgramOperation
}

func NewChangeRun(base *Inspection, storage *Project, now time.Time) *ChangeRun {
	return &ChangeRun{base: base, storage: storage, work: base.WorkingCopy(), startedAt: now, reads: make(map[string]string), programs: make(map[string]scriptProgram), sourceHistory: make(map[string]stagedSource)}
}

func (r *ChangeRun) Title(base bool) (string, error) {
	if err := r.observe("title"); err != nil {
		return "", err
	}
	if base {
		return r.base.Title, nil
	}
	return r.work.Title, nil
}

func (r *ChangeRun) view(base bool) *Inspection {
	if base {
		return r.base
	}
	return r.work.Inspection
}

func (r *ChangeRun) UpdateBrief(answers map[string]string) error {
	return r.work.UpdateBrief(answers)
}

func (r *ChangeRun) ReplaceBrief(text string) error {
	if strings.HasPrefix(text, textExportPrefix) {
		base, err := r.BriefText(true)
		if err != nil {
			return err
		}
		working, err := r.BriefText(false)
		if err != nil {
			return err
		}
		text, err = r.checkTextExport(text, briefRef, r.reads[briefRef], working != base)
		if err != nil {
			return err
		}
	}
	return r.work.ReplaceBrief(text)
}

func (r *ChangeRun) BriefText(base bool) (string, error) {
	if err := r.observe(briefRef); err != nil {
		return "", err
	}
	return r.view(base).BriefText()
}

func (r *ChangeRun) BriefMissing(base bool) ([]string, error) {
	if err := r.observe(briefRef); err != nil {
		return nil, err
	}
	return r.view(base).briefMissing(), nil
}

func (r *ChangeRun) BriefVersions(add func(BriefVersion) error) error {
	if err := r.observe(briefRef); err != nil {
		return err
	}
	return r.base.tx.visitBriefVersions(add)
}

func (r *ChangeRun) Strategy(base bool) (Strategy, error) {
	if err := r.observe("strategy"); err != nil {
		return Strategy{}, err
	}
	view := r.view(base)
	id, err := view.selectedStrategyID()
	if err != nil || id == "" {
		return Strategy{}, err
	}
	if err := r.observe(StrategyPrefix + id); err != nil {
		return Strategy{}, err
	}
	return view.strategy(id)
}

func (r *ChangeRun) Strategies(base, observe bool, add func(Strategy) error) error {
	if observe {
		if err := r.observe("strategies"); err != nil {
			return err
		}
	}
	if err := r.base.tx.visitStrategies(add); err != nil {
		return err
	}
	if !base {
		for _, strategy := range r.work.edits.strategies {
			if err := add(strategy); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) AddStrategy(id string, body []byte) (Strategy, error) {
	strategy, err := r.work.AddStrategy(id, body)
	if err != nil {
		return Strategy{}, err
	}
	return strategy, r.observe(strategy.Ref)
}

func (r *ChangeRun) SetStrategy(id string) error {
	current, err := r.work.selectedStrategyID()
	if err != nil {
		return err
	}
	if err := r.work.SetStrategy(id); err != nil {
		return err
	}
	if err := r.observe("strategy"); err != nil {
		return err
	}
	if err := r.observe(StrategyPrefix + id); err != nil {
		return err
	}
	if id == current {
		return nil
	}
	if err := r.observe("scenes"); err != nil {
		return err
	}
	scenes, err := r.base.tx.orderedScenes(true, false)
	if err != nil {
		return err
	}
	for _, scene := range scenes {
		if err := r.observe(scene.Ref); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChangeRun) Impact(base bool) (ImpactSummary, error) {
	if base {
		return r.base.WorkingCopy().Impact()
	}
	return r.authoringImpact(true)
}

func (r *ChangeRun) observe(ref string) error {
	if _, observed := r.reads[ref]; observed {
		return nil
	}
	version, err := r.base.tx.changeVersion(ref, "", r.startedAt.UnixMilli())
	if err != nil {
		return err
	}
	r.reads[ref] = version
	return nil
}

func (r *ChangeRun) Change(id string, base bool) (ChangeDetails, error) {
	if !base {
		for _, candidate := range r.candidates {
			if candidate.preview.ID == id {
				// Applying a sibling changes these only after the run publishes.
				return candidate.details(), nil
			}
		}
	}
	details, err := r.base.tx.changeDetails(id, r.startedAt.UnixMilli())
	if err == nil {
		r.reads[id] = details.State
	}
	return details, err
}

// ChangeIDs supplies nearby-ID candidates without observing collection state.
func (r *ChangeRun) ChangeIDs(base bool, add func(string) error) error {
	exists, err := r.base.tx.hasSavedChanges()
	if err != nil {
		return err
	}
	if exists {
		rows, err := r.base.tx.Query(`SELECT id FROM saved_changes WHERE project_id = ?`, r.base.tx.projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if err := add(id); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if !base {
		for _, candidate := range r.candidates {
			if err := add(candidate.preview.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) Changes(base bool, add func(ChangeSummary) error) error {
	position, err := r.base.tx.changeSummaries(r.startedAt.UnixMilli(), add)
	if err != nil {
		return err
	}
	r.reads["changes"] = strconv.FormatInt(position, 10)
	if !base {
		for _, candidate := range r.candidates {
			if err := add(candidate.details().summary()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ChangeRun) sceneWaitingChanges(scene string, base, consultative bool) ([]ChangeDetails, error) {
	changes, err := r.base.tx.pendingSceneChanges(scene, "", consultative, r.startedAt.UnixMilli())
	if err != nil {
		return nil, err
	}
	r.reads[sceneWaitingChangesPrefix+scene] = pendingSceneChangeVersion(changes)
	if !base {
		scope := workScope{kind: "scene", scenes: map[string]bool{scene: true}}
		for _, candidate := range r.candidates {
			change := candidate.details()
			if (consultative || len(change.Needs) != 0) && scope.change(change) {
				changes = append(changes, change)
			}
		}
	}
	return changes, nil
}

func (r *ChangeRun) Candidate(label string) (ChangeDetails, error) {
	edits, err := r.captureWithMixes()
	if err != nil {
		return ChangeDetails{}, err
	}
	candidate, err := r.capture(label, edits)
	if err != nil {
		return ChangeDetails{}, err
	}
	r.candidates = append(r.candidates, candidate)
	return candidate.details(), nil
}

func (r *ChangeRun) captureWithMixes() (savedEdits, error) {
	edits := r.captureEdits()
	edits.Decisions = slices.Clone(r.decisions)
	edits.Publications = slices.Clone(r.publications)
	edits.ProgramOperations = slices.Clone(r.programOperations)
	edits.EditorialCaptured = true
	var err error
	edits.Mixes, err = r.mixUpdates()
	if err == nil {
		r.captureMixInputs(edits.Mixes)
		for _, id := range slices.Sorted(maps.Keys(r.work.edits.scriptMixSettings)) {
			if _, saved := edits.Mixes[id]; saved {
				edits.MixSettingsEdits = append(edits.MixSettingsEdits, id)
			}
		}
	}
	if err == nil {
		err = r.captureSoundChanges(&edits)
	}
	return edits, err
}

func (r *ChangeRun) capture(label string, edits savedEdits) (savedCandidate, error) {
	if len(edits.Publications) > 0 && !edits.contentUnchanged() {
		return savedCandidate{}, sceneProblem(ErrPublicationBlocked, edits.Publications[0].Render, "apply content edits and render again before staging publication")
	}
	impact, err := r.authoringImpact(false)
	if err != nil {
		return savedCandidate{}, err
	}
	scope, err := r.base.project.editorialScope(r.base.tx, edits, impact.SpokenChanges)
	if err != nil {
		return savedCandidate{}, err
	}
	for _, decision := range edits.Decisions {
		if _, modified := scope.targets[decision.Target]; modified {
			return savedCandidate{}, sceneProblem(ErrDecisionEdits, decision.Target, "decide the target in a separate change")
		}
	}
	edits.DecisionPosition, err = r.base.tx.decisionPosition("", true)
	if err != nil {
		return savedCandidate{}, err
	}
	edits.RemedyPosition, err = r.base.tx.remedyPosition()
	if err != nil {
		return savedCandidate{}, err
	}
	policy, err := r.base.EditorialPolicy()
	if err != nil {
		return savedCandidate{}, err
	}
	if err := r.validateProgramIssues(edits); err != nil {
		return savedCandidate{}, err
	}
	plan, err := r.base.tx.checkSoundIssues(edits)
	if err != nil {
		return savedCandidate{}, err
	}
	scope.applyIssueCoverage(edits, plan.covered)
	id := "change_" + rand.Text()
	_, missing, err := r.base.tx.editorialChoices(scope, policy.Policy, id)
	if err != nil {
		return savedCandidate{}, err
	}
	needs := []string{}
	for _, voice := range edits.permissionVoices() {
		needs = append(needs, VoicePrefix+voice)
	}
	if len(missing) != 0 {
		needs = append(needs, choiceGuidance(id, r.base.Revision, missing))
		for _, scene := range missing {
			for _, span := range plan.uncovered[strings.TrimPrefix(scene, ScenePrefix)] {
				impact.UncoveredAudio = append(impact.UncoveredAudio, ImpactAudioRange{
					Scene: scene, PlaybackRange: playbackRange(span.StartFrame, span.EndFrame, mix.WorkingRate),
				})
			}
		}
	}
	return savedCandidate{
		edits: edits,
		preview: ChangePreview{
			ID: id, BaseRevision: r.base.Revision, Label: label, Impact: impact, Needs: needs, Previews: []string{},
			Decisions: edits.Decisions, ExpiresAt: r.startedAt.Add(changeLifetime).UnixMilli(),
		},
	}, nil
}

func (r *ChangeRun) Prepare() (PreparedChanges, error) {
	candidates := slices.Clone(r.candidates)
	final, err := r.captureWithMixes()
	if err != nil {
		return PreparedChanges{}, err
	}
	if !final.empty() && !slices.ContainsFunc(candidates, func(c savedCandidate) bool { return c.edits.equal(final) }) {
		candidate, err := r.capture("", final)
		if err != nil {
			return PreparedChanges{}, err
		}
		candidates = append(candidates, candidate)
	}
	if !slices.ContainsFunc(candidates, func(c savedCandidate) bool { return !c.edits.empty() }) {
		candidates = nil
	}

	var reads []changeDependency
	for _, ref := range slices.Sorted(maps.Keys(r.reads)) {
		reads = append(reads, changeDependency{Ref: ref, Version: r.reads[ref]})
	}
	for i := range candidates {
		for _, name := range slices.Sorted(maps.Keys(r.audioReads)) {
			candidates[i].edits.AudioSources = append(candidates[i].edits.AudioSources, r.audioReads[name])
		}
		for _, ref := range candidates[i].edits.refs() {
			if _, observed := r.reads[ref]; observed {
				continue
			}
			version, err := r.base.tx.changeVersion(ref, "", r.startedAt.UnixMilli())
			if err != nil {
				return PreparedChanges{}, err
			}
			candidates[i].writes = append(candidates[i].writes, changeDependency{Ref: ref, Version: version})
		}
	}
	return PreparedChanges{project: r.storage, candidates: candidates, reads: reads, audioStages: r.audioStages, audioRepairs: r.audioRepairs, orders: r.orders}, nil
}

// The catalog supplies independent versions for content objects and ordered
// collections. Project revision and observation ledgers are not dependencies.
func (c *catalogTx) changeVersion(ref, ownRun string, now int64) (string, error) {
	switch ref {
	case "issues":
		if c == nil || !c.hasIssues {
			return "", nil
		}
		rows, err := c.Query("SELECT id FROM review_issues ORDER BY position")
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return "", err
			}
			ids = append(ids, id)
		}
		return fingerprint(ids), rows.Err()
	case "takes", "sounds":
		return c.audioVersion(ref)
	case "title":
		return c.titleVersion()
	case briefRef:
		return c.briefVersion()
	case "strategy":
		return c.selectedStrategyVersion()
	case "strategies":
		return c.strategyCollectionVersion()
	case "voices":
		var count int64
		err := c.QueryRow(`SELECT count(DISTINCT id) FROM voices`).Scan(&count)
		return strconv.FormatInt(count, 10), err
	case programDependency:
		return c.scriptProgramVersion()
	case deliveryCollection:
		return c.deliveryVersion()
	case renderCollection:
		return c.renderVersion()
	case "scenes":
		if c == nil || !c.hasSceneBook {
			return "", nil
		}
		var version string
		err := c.QueryRow(`SELECT
			(SELECT coalesce(max(position), 0) FROM scene_book) || ':' ||
			(SELECT coalesce(max(position), 0) FROM scene_membership)`).Scan(&version)
		if err != nil {
			return "", err
		}
		if exists, err := c.hasScriptProgramHistory(); err != nil {
			return "", err
		} else if exists {
			var order string
			err := c.QueryRow("SELECT coalesce(max(position),0) FROM script_program_history WHERE order_changed").Scan(&order)
			if order != "0" {
				version += ":" + order
			}
			return version, err
		}
		return version, nil
	case "changes":
		position, err := c.changeCollectionVersion(ownRun)
		return strconv.FormatInt(position, 10), err
	case orderCollection:
		return c.orderCollectionVersion(ownRun)
	case orderSpendDependency:
		return c.orderSpendingVersion()
	case pronunciationReceipts:
		return c.receiptVersion("(t.job = 'performance' OR t.job LIKE 'job:%')")
	default:
		if scene, ok := strings.CutPrefix(ref, sceneCueNumberPrefix); ok {
			return c.sceneCueNumber(scene)
		}
		if scene, ok := strings.CutPrefix(ref, sceneStatusIssuesPrefix); ok {
			issues, err := c.issuesForScene("", scene, false)
			return sceneStatusIssueVersion(issues), err
		}
		if scene, ok := strings.CutPrefix(ref, sceneStatusRendersPrefix); ok {
			programs, renders, err := c.workRenderRefs(scene)
			if err != nil {
				return "", err
			}
			positions, err := c.outputPositions()
			return sceneStatusRenderVersion(programs, renders, positions), err
		}
		if scene, ok := strings.CutPrefix(ref, sceneStatusTakesPrefix); ok {
			if c == nil || !c.hasRecordings {
				return "0", nil
			}
			var position string
			err := c.QueryRow(`SELECT coalesce(max(rowid), 0) FROM recording_takes WHERE scene_id = ?`, scene).Scan(&position)
			return position, err
		}
		if scene, ok := strings.CutPrefix(ref, sceneWaitingChangesPrefix); ok {
			interview, err := c.interview()
			if err != nil {
				return "", err
			}
			changes, err := c.pendingSceneChanges(scene, ownRun, interview.Policy().Policy == "consultative", now)
			return pendingSceneChangeVersion(changes), err
		}
		if strings.HasPrefix(ref, orderPrefix) {
			return c.orderVersion(ref, now)
		}
		if digest, ok := strings.CutPrefix(ref, orderReuseDependency); ok {
			return c.orderReuseVersion(digest)
		}
		if subject, ok := strings.CutPrefix(ref, localReceiptPrefix); ok {
			return c.localReceiptVersion(subject)
		}
		if take, ok := strings.CutPrefix(ref, takeReceiptPrefix); ok {
			return c.receiptVersion("r.take_id = ?", take)
		}
		if voice, ok := strings.CutPrefix(ref, roleAuditionsPrefix); ok {
			return c.roleAuditionsVersion(voice, ownRun, now)
		}
		if strings.HasPrefix(ref, voiceSamplePrefix) || strings.HasPrefix(ref, voiceReferencePrefix) {
			return c.voiceMediaVersion(ref)
		}
		if id, ok := strings.CutPrefix(ref, IssuePrefix); ok {
			return c.issueVersion(id)
		}
		if target, ok := strings.CutPrefix(ref, decisionReadPrefix); ok {
			return c.decisionReadVersion(target)
		}
		if scene, ok := strings.CutPrefix(ref, scriptMixDependency); ok {
			record, err := c.scriptMixRecord("scene_id", scene)
			return record.Revision, err
		}
		if scene, ok := strings.CutPrefix(ref, EditPrefix); ok {
			return c.scriptEditVersion(scene)
		}
		if strings.HasPrefix(ref, marksPrefix) || strings.HasPrefix(ref, transcriptsPrefix) {
			return c.evidenceVersion(ref)
		}
		if strings.HasPrefix(ref, TakePrefix) || strings.HasPrefix(ref, SoundPrefix) || strings.HasPrefix(ref, takeSelectionPrefix) {
			return c.audioVersion(ref)
		}
		if ref == glossaryReadingsRef || strings.HasPrefix(ref, glossaryReadingPrefix) {
			return c.glossaryReadingVersion(ref)
		}
		if note, ok := strings.CutPrefix(ref, glossaryNotePrefix); ok {
			voice, term, _ := strings.Cut(note, ":")
			return c.currentGlossaryNote(term, voice)
		}
		if strings.HasPrefix(ref, StrategyPrefix) {
			return c.strategyDefinitionVersion(ref)
		}
		if strings.HasPrefix(ref, ScenePrefix) {
			scene, err := c.scene(strings.TrimPrefix(ref, ScenePrefix))
			if errors.Is(err, ErrSceneMissing) {
				return "", nil
			}
			if err != nil {
				return "", err
			}
			membership, err := c.sceneMembershipVersion(strings.TrimPrefix(ref, ScenePrefix))
			return scene.revision + ":" + membership, err
		}
		if strings.HasPrefix(ref, sceneMembershipPrefix) {
			return c.sceneMembershipVersion(strings.TrimPrefix(ref, sceneMembershipPrefix))
		}
		if strings.HasPrefix(ref, VoicePrefix) {
			voice, err := c.voice(strings.TrimPrefix(ref, VoicePrefix))
			if errors.Is(err, sql.ErrNoRows) {
				return "", nil
			}
			return voice.VoiceRevision, err
		}
		if strings.HasPrefix(ref, "change_") {
			details, err := c.changeDetails(ref, now)
			if errors.Is(err, ErrChangeNotFound) {
				return "", nil
			}
			return details.State, err
		}
		if ref == "sources" || ref == "recipes" || strings.HasPrefix(ref, sourcePrefix) || strings.HasPrefix(ref, RecipePrefix) {
			return c.scriptAssetVersion(ref)
		}
		return "", fmt.Errorf("unknown saved change dependency %q", ref)
	}
}

func (c *catalogTx) sceneMembershipVersion(id string) (string, error) {
	if c == nil || !c.hasSceneBook {
		return "", nil
	}
	var version string
	err := c.QueryRow(`SELECT COALESCE((SELECT revision FROM scene_membership
		WHERE scene_id = ? ORDER BY position DESC LIMIT 1), 'active')
		FROM scene_book WHERE id = ?`, id, id).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return version, err
}

func (c *catalogTx) titleVersion() (string, error) {
	if c == nil || !c.versioned {
		return "", nil
	}
	// Interview revisions can also record changes to unrelated answers.
	// Identify the last title transition, including a title changed back.
	var revision string
	err := c.QueryRow(`WITH titles AS (
		SELECT position, revision, coalesce(json_extract(interview, '$.answers.title'), '') AS title
		FROM content_revisions WHERE interview IS NOT NULL
	), transitions AS (
		SELECT position, revision, title, lag(title, 1, '') OVER (ORDER BY position) AS previous FROM titles
	)
	SELECT revision FROM transitions WHERE title != previous ORDER BY position DESC LIMIT 1`).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}
