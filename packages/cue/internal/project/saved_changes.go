package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const savedChangesSchema = `
CREATE TABLE IF NOT EXISTS saved_change_runs (
	project_id TEXT NOT NULL,
	id TEXT NOT NULL,
	reads BLOB NOT NULL,
	inputs BLOB NOT NULL,
	program BLOB NOT NULL,
	PRIMARY KEY (project_id, id)
) STRICT;
CREATE TABLE IF NOT EXISTS saved_changes (
	position INTEGER PRIMARY KEY,
	project_id TEXT NOT NULL,
	run_id TEXT NOT NULL,
	id TEXT NOT NULL UNIQUE,
	expires_at INTEGER NOT NULL,
	preview BLOB NOT NULL,
	edits BLOB NOT NULL,
	writes BLOB NOT NULL,
	retired INTEGER NOT NULL DEFAULT 0,
	receipt BLOB,
	FOREIGN KEY (project_id, run_id) REFERENCES saved_change_runs (project_id, id)
) STRICT;
CREATE INDEX IF NOT EXISTS saved_changes_project_run ON saved_changes (project_id, run_id, position);
CREATE INDEX IF NOT EXISTS saved_changes_project_position ON saved_changes (project_id, position);
`

var (
	ErrChangeNotFound = errors.New("saved change was not found")
	ErrChangeRetired  = errors.New("another change from this run was applied")
	ErrChangeExpired  = errors.New("the saved change has expired")
	ErrReasonRequired = errors.New("applying a change requires a nonblank reason")
	ErrMissingCatalog = errors.New("the project catalog is missing")
)

type StaleChange struct {
	Changed []string
}

func (e *StaleChange) Error() string { return "The project has changed since this run's preview." }

type ChangePreview struct {
	BaseRevision string            `json:"base_revision,omitempty"`
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Impact       ImpactSummary     `json:"impact"`
	Needs        []string          `json:"needs"`
	Previews     []string          `json:"previews"`
	ExpiresAt    int64             `json:"expires_at"`
	Decisions    []DecisionPreview `json:"decisions,omitempty"`
}

type ChangeSummary struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	State     string   `json:"state"`
	Needs     []string `json:"needs"`
	ExpiresAt int64    `json:"expires_at"`
}

type ChangeDetails struct {
	ChangePreview
	State        string         `json:"state"`
	Receipt      *ChangeReceipt `json:"receipt"`
	appliedAfter int64
}

func (c ChangeDetails) summary() ChangeSummary {
	return ChangeSummary{ID: c.ID, Label: c.Label, State: c.State, Needs: c.Needs, ExpiresAt: c.ExpiresAt}
}

type ProgramVersions struct {
	Recipe    string            `json:"recipe,omitempty"`
	Digest    string            `json:"digest,omitempty"`
	Libraries map[string]string `json:"libraries,omitempty"`
}

type SavedRunInputs struct {
	Files    map[string][]byte `json:"files,omitempty"`
	Versions ProgramVersions   `json:"versions"`
}

type ChangeReceipt struct {
	Program       *ProgramVersions `json:"program,omitempty"`
	Actor         string           `json:"actor"`
	Reason        string           `json:"reason"`
	PriorRevision string           `json:"prior_revision"`
	Revision      string           `json:"revision"`
}

type changeReceiptRecord struct {
	ChangeReceipt
	DecisionPosition int64 `json:"decision_position"`
}

// savedEdits describes only the reproducible edits. Apply overlays them on the
// current inspection, preserving unrelated edits made since the preview.
type savedEdits struct {
	Publications      []publication               `json:"publications,omitempty"`
	ProgramPlan       *scriptProgramPlan          `json:"program_plan,omitempty"`
	SceneOrder        []string                    `json:"scene_order,omitempty"`
	ProgramOperations []scriptProgramOperation    `json:"program_operations,omitempty"`
	EditorialCaptured bool                        `json:"editorial_captured,omitempty"`
	Decisions         []DecisionPreview           `json:"decisions,omitempty"`
	DecisionPosition  int64                       `json:"decision_position,omitempty"`
	IssueChanges      []issueChange               `json:"issues,omitempty"`
	SoundChanges      []soundChange               `json:"sound_changes,omitempty"`
	SceneSound        map[string]sceneSoundChange `json:"scene_sound,omitempty"`
	RemedyPosition    int64                       `json:"remedy_position,omitempty"`

	Mixes            map[string]scriptMixRecord      `json:"scene_mixes,omitempty"`
	MixSettingsEdits []string                        `json:"mix_settings_edits,omitempty"`
	PerformanceEdits map[string]savedPerformanceEdit `json:"performance_edits,omitempty"`
	Takes            []Take                          `json:"takes,omitempty"`
	TakeScripts      map[string]*recordedScript      `json:"take_scripts,omitempty"`
	Sounds           []Sound                         `json:"sounds,omitempty"`
	TakeSelections   []takeSelection                 `json:"take_selections,omitempty"`
	AudioSources     []audioAsset                    `json:"audio_sources,omitempty"`
	Title            *string                         `json:"title,omitempty"`
	BriefAnswers     map[string]string               `json:"brief_answers,omitempty"`
	BriefText        *string                         `json:"brief_text,omitempty"`
	Strategy         string                          `json:"strategy,omitempty"`
	Strategies       []Strategy                      `json:"strategies,omitempty"`
	Sources          []stagedSource                  `json:"sources,omitempty"`
	SourceHistory    []stagedSource                  `json:"source_history,omitempty"`
	Scenes           map[string]InspectionScene      `json:"scenes,omitempty"`
	SceneCueNumbers  map[string]string               `json:"scene_cue_numbers,omitempty"`
	NewScenes        []string                        `json:"new_scenes,omitempty"`
	SceneAfter       map[string]string               `json:"scene_after,omitempty"`
	Membership       map[string]SceneEvent           `json:"membership,omitempty"`
	Voices           map[string]Voice                `json:"voices,omitempty"`
	NewVoices        []string                        `json:"new_voices,omitempty"`
	Readings         map[string]*string              `json:"readings,omitempty"`
	GlossaryNotes    []PronunciationNote             `json:"glossary_notes,omitempty"`
	Programs         map[string]scriptProgram        `json:"programs,omitempty"`

	ReusedRequests map[string]compiledRequestInputs `json:"reused_requests,omitempty"`

	VoiceSamples    []stagedVoiceSample             `json:"voice_samples,omitempty"`
	VoiceGeneration map[string]stagedGenerationEdit `json:"voice_generation,omitempty"`

	TakeMarks       []TakeMark         `json:"take_marks,omitempty"`
	TakeTranscripts []stagedTranscript `json:"take_transcripts,omitempty"`
}

func (w *WorkingCopy) savedEdits() savedEdits {
	var cueNumbers map[string]string
	for id := range w.edits.scenes {
		if number := w.edits.sceneCueNumbers[id]; number != "" {
			if cueNumbers == nil {
				cueNumbers = make(map[string]string)
			}
			cueNumbers[id] = number
		}
	}
	var marks []TakeMark
	for _, take := range slices.Sorted(maps.Keys(w.edits.takeMarks)) {
		for _, name := range slices.Sorted(maps.Keys(w.edits.takeMarks[take])) {
			marks = append(marks, w.edits.takeMarks[take][name])
		}
	}
	var takeScripts map[string]*recordedScript
	for _, take := range w.edits.scriptTakes {
		if take.recordedScript != nil {
			if takeScripts == nil {
				takeScripts = make(map[string]*recordedScript)
			}
			takeScripts[take.Ref] = take.recordedScript
		}
	}
	return savedEdits{
		ProgramPlan:      w.edits.scriptProgram,
		SceneOrder:       slices.Clone(w.edits.scriptSceneOrder),
		PerformanceEdits: w.savedPerformanceEdits(),
		TakeMarks:        marks, TakeTranscripts: slices.Clone(w.edits.takeTranscripts),
		Takes: slices.Clone(w.edits.scriptTakes), TakeScripts: takeScripts, ReusedRequests: maps.Clone(w.edits.reusedRequests),
		Sounds:         slices.Clone(w.edits.scriptSounds),
		TakeSelections: w.edits.orderedTakeSelections(),
		BriefAnswers:   maps.Clone(w.edits.briefAnswers), BriefText: w.edits.bible,
		Strategy: w.edits.strategy, Strategies: slices.Clone(w.edits.strategies),
		Scenes: maps.Clone(w.edits.scenes), NewScenes: slices.Clone(w.edits.newScenes),
		SceneCueNumbers: cueNumbers,
		SceneAfter:      maps.Clone(w.edits.sceneAfter), Membership: maps.Clone(w.edits.membership),
		Voices: maps.Clone(w.edits.voices), NewVoices: slices.Clone(w.edits.newVoices),
		Readings: maps.Clone(w.edits.readings), GlossaryNotes: slices.Clone(w.edits.glossaryNotes),
	}
}

func (e savedEdits) installSceneRoster(work *WorkingCopy) {
	work.edits.scriptProgram, work.edits.scriptSceneOrder = e.ProgramPlan, e.SceneOrder
	work.edits.scenes, work.edits.newScenes = e.Scenes, e.NewScenes
	work.edits.sceneAfter, work.edits.membership = e.SceneAfter, e.Membership
}

func (e savedEdits) install(work *WorkingCopy) error {
	if e.Title != nil {
		// Older saved changes stored the working title on its own.
		if err := work.UpdateBrief(map[string]string{"title": *e.Title}); err != nil {
			return err
		}
	}
	if err := work.UpdateBrief(e.BriefAnswers); err != nil {
		return err
	}
	if e.BriefText != nil {
		work.edits.bible = e.BriefText
	}
	for _, definition := range e.Strategies {
		if err := work.stageStrategyDefinition(definition); err != nil {
			return err
		}
	}
	e.installSceneRoster(work)
	work.edits.sceneCueNumbers = e.SceneCueNumbers
	work.edits.voices, work.edits.newVoices = e.Voices, e.NewVoices
	work.edits.readings, work.edits.glossaryNotes = e.Readings, e.GlossaryNotes
	if e.Strategy != "" {
		if err := work.SetStrategy(e.Strategy); err != nil {
			return err
		}
	}
	for id, scene := range e.Scenes {
		if e.Membership[id].Action != "retire" {
			if err := work.validateSceneJobs(scene.Scene); err != nil {
				return err
			}
		}
	}
	for id, event := range e.Membership {
		if event.Action != "restore" {
			continue
		}
		scene, err := work.Scene(id)
		if err != nil {
			return err
		}
		if err := work.validateSceneJobs(scene.Scene); err != nil {
			return err
		}
	}
	return nil
}

type savedCandidate struct {
	preview        ChangePreview
	edits          savedEdits
	writes         []changeDependency
	sceneCandidate bool
}

func (c savedCandidate) details() ChangeDetails {
	return ChangeDetails{ChangePreview: c.preview, State: "pending"}
}

type changeLifecycle struct {
	retired bool
	applied bool
}

func (e changeLifecycle) state(expiresAt, now int64) string {
	switch {
	case e.applied:
		return "applied"
	case e.retired:
		return "retired"
	case now >= expiresAt:
		return "expired"
	default:
		return "pending"
	}
}

func (c *catalogTx) hasSavedChanges() (bool, error) {
	if c == nil {
		return false, nil
	}
	var exists bool
	err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema
		WHERE type = 'table' AND name = 'saved_changes')`).Scan(&exists)
	return exists, err
}

func (c *catalogTx) changeDetails(id string, now int64) (ChangeDetails, error) {
	exists, err := c.hasSavedChanges()
	if err != nil {
		return ChangeDetails{}, err
	}
	if !exists {
		return ChangeDetails{}, changeNotFound(id)
	}
	var preview, receipt []byte
	var lifecycle changeLifecycle
	err = c.QueryRow(`SELECT preview, retired, receipt FROM saved_changes WHERE project_id = ? AND id = ?`,
		c.projectID, id).Scan(&preview, &lifecycle.retired, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return ChangeDetails{}, changeNotFound(id)
	}
	if err != nil {
		return ChangeDetails{}, err
	}
	var details ChangeDetails
	if err := json.Unmarshal(preview, &details.ChangePreview); err != nil {
		return ChangeDetails{}, err
	}
	lifecycle.applied = receipt != nil
	details.State = lifecycle.state(details.ExpiresAt, now)
	if lifecycle.applied {
		var record changeReceiptRecord
		err = json.Unmarshal(receipt, &record)
		details.Receipt, details.appliedAfter = &record.ChangeReceipt, record.DecisionPosition
	}
	return details, err
}

// Collection membership is append-only. Its last position describes the
// members and their order without reading or storing all of the IDs.
func (c *catalogTx) changeCollectionVersion(excludeRun string) (int64, error) {
	exists, err := c.hasSavedChanges()
	if err != nil || !exists {
		return 0, err
	}
	var position int64
	err = c.QueryRow(`SELECT coalesce(max(position), 0) FROM saved_changes WHERE project_id = ? AND run_id != ?`,
		c.projectID, excludeRun).Scan(&position)
	return position, err
}

func (c *catalogTx) changeSummaries(now int64, add func(ChangeSummary) error) (int64, error) {
	exists, err := c.hasSavedChanges()
	if err != nil || !exists {
		return 0, err
	}
	rows, err := c.Query(`SELECT position, id, json_extract(CAST(preview AS TEXT), '$.label'), json_extract(CAST(preview AS TEXT), '$.needs'),
		expires_at, retired, receipt IS NOT NULL
		FROM saved_changes WHERE project_id = ? ORDER BY position`, c.projectID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var position int64
	for rows.Next() {
		var summary ChangeSummary
		var needs []byte
		var lifecycle changeLifecycle
		if err := rows.Scan(&position, &summary.ID, &summary.Label, &needs, &summary.ExpiresAt, &lifecycle.retired, &lifecycle.applied); err != nil {
			return 0, err
		}
		summary.State = lifecycle.state(summary.ExpiresAt, now)
		if err := json.Unmarshal(needs, &summary.Needs); err != nil {
			return 0, err
		}
		if err := add(summary); err != nil {
			return 0, err
		}
	}
	return position, rows.Err()
}

// A scene's waiting work can change when a preview is saved, applied, retired,
// or expires. Pending previews are immutable, so their ordered IDs suffice.
func (c *catalogTx) pendingSceneChanges(scene, excludeRun string, consultative bool, now int64) ([]ChangeDetails, error) {
	exists, err := c.hasSavedChanges()
	if err != nil || !exists {
		return nil, err
	}
	bareID := programSceneID(scene)
	rows, err := c.Query(`SELECT preview FROM saved_changes
		WHERE project_id = ? AND run_id != ? AND NOT retired AND receipt IS NULL AND expires_at > ?
		AND (? OR json_array_length(CAST(preview AS TEXT), '$.needs') > 0)
		AND (EXISTS (SELECT 1 FROM json_each(CAST(preview AS TEXT), '$.impact.affected_scenes') WHERE value IN (?, ?))
			OR EXISTS (SELECT 1 FROM json_each(CAST(preview AS TEXT), '$.impact.added_scenes') WHERE value IN (?, ?)))
		ORDER BY position`, c.projectID, excludeRun, now, consultative, scene, bareID, scene, bareID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []ChangeDetails
	for rows.Next() {
		var preview []byte
		if err := rows.Scan(&preview); err != nil {
			return nil, err
		}
		change := ChangeDetails{State: "pending"}
		if err := json.Unmarshal(preview, &change.ChangePreview); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func pendingSceneChangeVersion(changes []ChangeDetails) string {
	ids := make([]string, 0, len(changes))
	for _, change := range changes {
		ids = append(ids, change.ID)
	}
	return fingerprint(ids)
}

func changeNotFound(id string) error { return fmt.Errorf("%w: %q", ErrChangeNotFound, id) }

type PreparedChanges struct {
	project      *Project
	candidates   []savedCandidate
	reads        []changeDependency
	audioStages  map[string]string
	audioRepairs map[string]audioAsset
	Restored     []string
	playback     []PreparedPlayback
	orders       []Order
}

func (p PreparedChanges) RestorationPaths() []string {
	var paths []string
	for _, name := range slices.Sorted(maps.Keys(p.audioRepairs)) {
		paths = append(paths, restoredMediaPath(name))
	}
	return paths
}

func (p *PreparedChanges) AddPlayback(playback []PreparedPlayback) {
	p.playback = playback
	for i := range p.candidates {
		for _, audio := range playback {
			if audio.candidate == p.candidates[i].preview.ID || audio.candidate == "" && !p.candidates[i].sceneCandidate {
				p.candidates[i].preview.Previews = append(p.candidates[i].preview.Previews, audio.handle.ID)
			}
		}
	}
}

func (p PreparedChanges) Previews() []ChangePreview {
	out := make([]ChangePreview, 0, len(p.candidates))
	for _, candidate := range p.candidates {
		out = append(out, candidate.preview)
	}
	return out
}

// Save publishes the complete set only after the run and result checks pass.
func (p *PreparedChanges) Save(ctx context.Context, pages ResultPages, inputs SavedRunInputs, playback PlaybackStore) error {
	if p.project == nil {
		for _, audio := range p.playback {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := playback.saveLoose(audio.handle, audio.snapshot); err != nil {
				return err
			}
		}
		return nil
	}
	if len(p.candidates) == 0 && len(pages.Pages) == 0 && len(p.playback) == 0 && len(p.orders) == 0 && len(p.audioRepairs) == 0 {
		return nil
	}
	tx, err := p.project.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return ErrMissingCatalog
	}
	defer tx.close()
	var published []string
	defer func() {
		for _, name := range published {
			p.project.metadata.Remove(name)
		}
	}()
	verified := make(map[string]bool)
	for _, name := range slices.Sorted(maps.Keys(p.audioRepairs)) {
		asset := p.audioRepairs[name]
		repaired, err := p.project.restoreMedia(p.audioStages[name], name, asset.Digest, ctx.Err)
		if err != nil {
			return sceneProblem(ErrStaleAudio, restoredMediaPath(name), err.Error())
		}
		if repaired {
			p.Restored = append(p.Restored, restoredMediaPath(name))
		}
		verified[name] = true
	}
	for _, candidate := range p.candidates {
		if err := verifyAudioAssets(ctx, p.project, candidate.edits.AudioSources, verified); err != nil {
			return err
		}
	}
	for _, candidate := range p.candidates {
		for _, asset := range candidate.edits.newAudioAssets() {
			name := asset.name()
			if !verified[name] {
				created, err := p.project.linkMedia(p.audioStages[name], name, asset.Digest)
				if err != nil {
					return sceneProblem(ErrStaleAudio, asset.Ref, err.Error())
				}
				if created {
					published = append(published, name)
				}
				if err := verifyAudioAssets(ctx, p.project, []audioAsset{asset}, verified); err != nil {
					return err
				}
			}
		}
	}
	if len(p.playback) != 0 {
		if _, err := tx.Exec(playbackSchema); err != nil {
			return err
		}
		for _, audio := range p.playback {
			if err := p.project.savePlaybackSnapshot(audio); err != nil {
				return err
			}
			if err := tx.savePlayback(audio); err != nil {
				return err
			}
			if audio.issue != "" {
				var exists bool
				if tx.hasIssues {
					if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM review_issues WHERE id = ?)", audio.issue).Scan(&exists); err != nil {
						return err
					}
				}
				if exists {
					if _, err := tx.Exec("INSERT INTO listening_audio_keeps VALUES (?, 'issue', ?)", audio.handle.ID, audio.issue); err != nil {
						return err
					}
				}
			}
			for _, candidate := range p.candidates {
				if !slices.Contains(candidate.preview.Previews, audio.handle.ID) {
					continue
				}
				if _, err := tx.Exec("INSERT INTO listening_audio_keeps VALUES (?, 'change', ?)", audio.handle.ID, candidate.preview.ID); err != nil {
					return err
				}
			}
		}
	}
	if err := tx.saveResultPages(ctx, pages); err != nil {
		return err
	}
	run := "run_" + rand.Text()
	if err := tx.writeOrders(p.orders, run); err != nil {
		return err
	}
	if len(p.candidates) == 0 {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, savedChangesSchema); err != nil {
		return err
	}
	reads, err := json.Marshal(p.reads)
	if err != nil {
		return err
	}
	inputData, err := json.Marshal(inputs.Files)
	if err != nil {
		return err
	}
	program, err := json.Marshal(inputs.Versions)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO saved_change_runs (project_id, id, reads, inputs, program) VALUES (?, ?, ?, ?, ?)`,
		tx.projectID, run, reads, inputData, program); err != nil {
		return err
	}
	for _, candidate := range p.candidates {
		if err := tx.saveCandidate(ctx, run, candidate); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	published = nil
	return nil
}

func (c *catalogTx) saveCandidate(ctx context.Context, run string, candidate savedCandidate) error {
	preview, err := json.Marshal(candidate.preview)
	if err != nil {
		return err
	}
	edits, err := json.Marshal(candidate.edits)
	if err != nil {
		return err
	}
	writes, err := json.Marshal(candidate.writes)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `INSERT INTO saved_changes
		(project_id, run_id, id, expires_at, preview, edits, writes) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.projectID, run, candidate.preview.ID, candidate.preview.ExpiresAt, preview, edits, writes)
	return err
}

type ApplyResult struct {
	Identity
	Receipt   ChangeReceipt `json:"receipt"`
	AudioWork *AudioWork    `json:"audio_work,omitempty"`
}

func (p *Project) ApplySavedChange(ctx context.Context, id, reason string, permissions map[string]bool, now func() time.Time) (ApplyResult, error) {
	if strings.TrimSpace(reason) == "" {
		return ApplyResult{}, ErrReasonRequired
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return ApplyResult{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	exists, err := tx.hasSavedChanges()
	if err != nil {
		return ApplyResult{}, err
	}
	if !exists {
		return ApplyResult{}, changeNotFound(id)
	}

	var run string
	var expiresAt int64
	var lifecycle changeLifecycle
	var receipt, data, reads, writes, versions, preview []byte
	err = tx.QueryRow(`SELECT c.run_id, c.expires_at, c.retired, c.receipt, c.edits, r.reads, c.writes, r.program, c.preview
		FROM saved_changes c JOIN saved_change_runs r ON r.project_id = c.project_id AND r.id = c.run_id
		WHERE c.project_id = ? AND c.id = ?`, tx.projectID, id).
		Scan(&run, &expiresAt, &lifecycle.retired, &receipt, &data, &reads, &writes, &versions, &preview)
	if errors.Is(err, sql.ErrNoRows) {
		return ApplyResult{}, changeNotFound(id)
	}
	if err != nil {
		return ApplyResult{}, err
	}

	instant := now().UnixMilli()
	lifecycle.applied = receipt != nil
	switch lifecycle.state(expiresAt, instant) {
	case "applied":
		var result ApplyResult
		result.Identity, err = tx.identity(p.initial)
		if err == nil {
			err = json.Unmarshal(receipt, &result.Receipt)
		}
		return result, err
	case "retired":
		return ApplyResult{}, ErrChangeRetired
	case "expired":
		return ApplyResult{}, ErrChangeExpired
	}

	var edits savedEdits
	if err := json.Unmarshal(data, &edits); err != nil {
		return ApplyResult{}, err
	}
	if err := tx.compareSavedChangeDependencies(reads, writes, run, instant); err != nil {
		return ApplyResult{}, p.savedProgramJoinConflict(tx, edits, err)
	}
	if err := edits.checkGenerationPermissions(permissions); err != nil {
		return ApplyResult{}, err
	}
	verified := make(map[string]bool)
	if err := verifyAudioAssets(ctx, p, edits.AudioSources, verified); err != nil {
		return ApplyResult{}, err
	}
	if err := verifyAudioAssets(ctx, p, edits.newAudioAssets(), verified); err != nil {
		return ApplyResult{}, err
	}
	view, err := p.inspectCatalog(tx)
	if err != nil {
		return ApplyResult{}, err
	}
	work := view.WorkingCopy()
	if err := edits.install(work); err != nil {
		return ApplyResult{}, err
	}
	if edits.maySplitProgramJoins() {
		if err := work.validateRosterJoins(""); err != nil {
			return ApplyResult{}, err
		}
	}
	if err := edits.checkReusedRequests(work, ctx); err != nil {
		return ApplyResult{}, err
	}
	var saved ChangePreview
	if err := json.Unmarshal(preview, &saved); err != nil {
		return ApplyResult{}, err
	}
	if len(edits.Readings) > 0 {
		if err := work.checkSavedGlossaryImpact(saved.Impact); err != nil {
			return ApplyResult{}, err
		}
	}
	scope, err := p.editorialScope(tx, edits, saved.Impact.SpokenChanges)
	if err != nil {
		return ApplyResult{}, err
	}
	interview, err := tx.interview()
	if err != nil {
		return ApplyResult{}, err
	}
	plan, err := tx.checkSoundIssues(edits)
	if err != nil {
		return ApplyResult{}, err
	}
	scope.applyIssueCoverage(edits, plan.covered)
	used, missing, err := tx.editorialChoices(scope, interview.Policy().Policy, id)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := tx.checkLaterDecisions(scope, edits, used); err != nil {
		return ApplyResult{}, err
	}
	if len(missing) != 0 {
		return ApplyResult{}, sceneProblem(ErrRunAuthority, missing[0], choiceGuidance(id, view.Revision, missing))
	}
	prior := view.Revision
	result := ApplyResult{Identity: view.Identity}
	if !edits.contentUnchanged() {
		var previousProgram ScriptProgram
		if edits.mayChangeProgram() {
			previousProgram, err = programRun(view).Program(true)
			if err != nil {
				return ApplyResult{}, err
			}
		}
		result.Revision = newContentRevision()
		if err := edits.writeAssets(tx, result.Revision); err != nil {
			return ApplyResult{}, err
		}
		takeRevisions, err := edits.writeRecordingRevisions(tx)
		if err != nil {
			return ApplyResult{}, err
		}
		if err := work.writeEdits(tx, interview, result.Revision); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeAudio(tx, takeRevisions); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writePerformanceRecipes(tx, result.Revision, reason); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeScriptMixes(tx, result.Revision); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeVoiceAudio(tx, result.Revision, reason); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeTimingEvidence(tx); err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeScriptProgram(p, tx, previousProgram, result.Revision, reason); err != nil {
			return ApplyResult{}, err
		}
		if err := tx.recordEditorialEdits(scope, result.Revision); err != nil {
			return ApplyResult{}, err
		}
	}
	if err := plan.write(tx, result.Revision, edits.Mixes); err != nil {
		return ApplyResult{}, err
	}
	if len(edits.IssueChanges) > 0 {
		work.edits.issueChanges = edits.IssueChanges
		if err := work.writeIssueChanges(tx, interview.Policy().Policy); err != nil {
			return ApplyResult{}, err
		}
		for _, change := range edits.IssueChanges {
			if change.Resolution != nil || change.Check != nil || change.PredecessorVersion != "" {
				target := change.ID
				if change.PredecessorVersion != "" {
					target = change.Report.Supersedes
				}
				if err := tx.recordIssueDecisionRevision(IssuePrefix+target, result.Revision); err != nil {
					return ApplyResult{}, err
				}
			}
		}
	}
	if err := tx.commitAgentDecisions(p, result.Identity, edits.Decisions, time.UnixMilli(instant)); err != nil {
		return ApplyResult{}, err
	}
	if len(edits.Publications) > 0 {
		publicationView, err := p.inspectCatalog(tx)
		if err != nil {
			return ApplyResult{}, err
		}
		if err := edits.writeDeliveries(publicationView); err != nil {
			return ApplyResult{}, err
		}
	}
	if err := tx.consumeRevisionRequests(scope); err != nil {
		return ApplyResult{}, err
	}
	result.Receipt = ChangeReceipt{Actor: "agent", Reason: reason, PriorRevision: prior, Revision: result.Revision}
	var program ProgramVersions
	if err := json.Unmarshal(versions, &program); err != nil {
		return ApplyResult{}, err
	}
	if program.Digest != "" || len(program.Libraries) != 0 {
		result.Receipt.Program = &program
	}
	if err := tx.publishAppliedChange(ctx, run, id, result.Receipt, prior != result.Revision); err != nil {
		return ApplyResult{}, err
	}
	return result, tx.Commit()
}

func (p *Project) savedProgramJoinConflict(tx *catalogTx, edits savedEdits, dependencyErr error) error {
	var stale *StaleChange
	if edits.ProgramPlan != nil || !edits.maySplitProgramJoins() || !errors.As(dependencyErr, &stale) ||
		!slices.Equal(stale.Changed, []string{programDependency}) {
		return dependencyErr
	}
	// An order edit observes the program. If a newly applied overlap would
	// be split, give the author the same correction as at preview time.
	view, err := p.inspectCatalog(tx)
	if err != nil {
		return dependencyErr
	}
	work := view.WorkingCopy()
	edits.installSceneRoster(work)
	if err := work.validateRosterJoins(""); errors.Is(err, ErrInvalidProgramPlan) {
		return err
	}
	return dependencyErr
}

func (c *catalogTx) publishAppliedChange(ctx context.Context, run, id string, receipt ChangeReceipt, contentChanged bool) error {
	position, err := c.decisionPosition("", true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(changeReceiptRecord{receipt, position})
	if err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, `UPDATE saved_changes SET receipt = ? WHERE project_id = ? AND id = ?`,
		data, c.projectID, id); err != nil {
		return err
	}
	if contentChanged {
		if _, err := c.ExecContext(ctx, `INSERT INTO editorial_content_changes (target, revision)
			SELECT id, ? FROM saved_changes WHERE project_id = ? AND run_id = ?`, receipt.Revision, c.projectID, run); err != nil {
			return err
		}
	}
	_, err = c.ExecContext(ctx, `UPDATE saved_changes SET retired = 1 WHERE project_id = ? AND run_id = ? AND id != ?`,
		c.projectID, run, id)
	return err
}

func (c *catalogTx) compareSavedChangeDependencies(reads, writes []byte, run string, now int64) error {
	var observed, modified []changeDependency
	if err := json.Unmarshal(reads, &observed); err != nil {
		return err
	}
	if err := json.Unmarshal(writes, &modified); err != nil {
		return err
	}
	return c.compareChangeDependencies(append(observed, modified...), run, now)
}

func (c *catalogTx) compareChangeDependencies(dependencies []changeDependency, run string, now int64) error {
	var changed []string
	for _, expected := range dependencies {
		current, err := c.changeVersion(expected.Ref, run, now)
		if err != nil {
			return err
		}
		if current != expected.Version {
			ref := expected.Ref
			if id, ok := strings.CutPrefix(ref, sceneMembershipPrefix); ok {
				ref = ScenePrefix + id
			} else if id, ok := strings.CutPrefix(ref, sceneCueNumberPrefix); ok {
				ref = ScenePrefix + id
			} else if id, ok := strings.CutPrefix(ref, voiceSamplePrefix); ok {
				ref = VoicePrefix + id
			} else if id, ok := strings.CutPrefix(ref, voiceReferencePrefix); ok {
				ref = VoicePrefix + id
			} else if strings.HasPrefix(ref, sceneWaitingChangesPrefix) {
				ref = "changes"
			} else if strings.HasPrefix(ref, sceneStatusIssuesPrefix) {
				ref = "issues"
			} else if strings.HasPrefix(ref, sceneStatusRendersPrefix) {
				ref = renderCollection
			} else if strings.HasPrefix(ref, sceneStatusTakesPrefix) {
				ref = "takes"
			}
			ref = strings.TrimPrefix(ref, decisionReadPrefix)
			if ref == "" {
				ref = "decisions"
			}
			changed = append(changed, ref)
		}
	}
	if len(changed) != 0 {
		slices.Sort(changed)
		return &StaleChange{Changed: slices.Compact(changed)}
	}
	return nil
}
