package project

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const ProposalPrefix = "proposal:"
const ProposalLifetime = time.Hour

var ErrProposalMissing = errors.New("proposal is not in the catalog")

const proposalSchema = `
CREATE TABLE IF NOT EXISTS proposals (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	body BLOB NOT NULL
) STRICT;`

type ProposalSummary struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	Base          string   `json:"base"`
	PreviewDigest string   `json:"preview_digest"`
	Previews      []string `json:"previews"`
	ExpiresAt     int64    `json:"expires_at"`
	Applicability string   `json:"applicability"`
}

type ProposalWindow struct {
	Clock      string `json:"clock,omitempty"`
	ID         string `json:"id"`
	Label      string `json:"label"`
	Digest     string `json:"digest"`
	Stage      string `json:"stage"`
	DurationMS int64  `json:"duration_ms"`
	ExpiresAt  int64  `json:"expires_at"`
	ReviewSpan
}

type proposalRepair struct {
	ID               string          `json:"id"`
	IssueVersion     string          `json:"issue_version"`
	EvidenceDigest   string          `json:"evidence_digest"`
	Ref              string          `json:"ref"`
	AudioSHA256      string          `json:"audio_sha256"`
	StartMS          int64           `json:"start_ms"`
	EndMS            int64           `json:"end_ms"`
	Resolution       IssueResolution `json:"resolution"`
	ResultWindow     ReviewSpan      `json:"result_window"`
	Clock            string          `json:"clock,omitempty"`
	RequiresProducer bool            `json:"requires_producer"`
}

type proposalRenderer struct {
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Encoding   string `json:"encoding"`
	Frames     int64  `json:"frames"`
}

type proposalProgram struct {
	Pins             map[string]string `json:"input_pins"`
	ClockFingerprint string            `json:"clock_fingerprint"`
	PlanChanged      bool              `json:"plan_changed"`
}

type Proposal struct {
	Program *proposalProgram `json:"program,omitempty"`
	ProposalSummary
	EditorialPolicy
	Source       Take               `json:"source"`
	Renderer     proposalRenderer   `json:"renderer"`
	Siblings     []string           `json:"siblings"`
	Windows      []ProposalWindow   `json:"windows"`
	Operations   json.RawMessage    `json:"operations"`
	Impact       ImpactSummary      `json:"impact"`
	Repairs      []proposalRepair   `json:"repairs"`
	Dependencies []performanceInput `json:"dependencies"`
	RecipeDigest string             `json:"recipe_digest"`
}

type proposalRecord struct {
	Proposal
	ProjectID    string   `json:"project_id"`
	ComparisonID string   `json:"comparison_id"`
	Checksum     string   `json:"checksum,omitempty"`
	KnownIssues  []string `json:"known_issues"`
}

func (r proposalRecord) hasActiveScenes(scenes []SceneStatus) bool {
	for _, dependency := range r.Dependencies {
		if !slices.ContainsFunc(scenes, func(scene SceneStatus) bool { return scene.Ref == dependency.Source.Scene }) {
			return false
		}
	}
	return r.Source.Scene == "" || slices.ContainsFunc(scenes, func(scene SceneStatus) bool { return scene.Ref == r.Source.Scene })
}

func (r proposalRecord) checksum() string {
	r.Checksum = ""
	return fingerprint(r)
}

type PendingProposal struct {
	candidate *Candidate
	record    proposalRecord
}

func (c *Candidate) PrepareProposal(windows []ReviewSpan, recipeDigest string, now time.Time) PendingProposal {
	meta := c.preview.audio.Metadata()
	if c.program != nil {
		preview := c.program.preview
		meta = media.AudioMetadata{Digest: preview.digest, Stage: "preview", Frames: preview.frames, SampleRate: media.StereoRate, Channels: 2}
	}
	summary := ProposalSummary{
		ID: ProposalPrefix + rand.Text(), Label: c.label, Base: c.work.Revision, PreviewDigest: meta.Digest,
		Previews: make([]string, 0, len(windows)), ExpiresAt: now.Add(ProposalLifetime).UnixMilli(), Applicability: "applicable",
	}
	evidence := make([]ProposalWindow, 0, len(windows))
	var program *proposalProgram
	var clock string
	if c.program != nil {
		program = &proposalProgram{c.program.pins, c.program.clock, c.program.planChanged}
		clock = ProgramReviewStage
	}
	for _, window := range windows {
		id := "preview:" + rand.Text()
		summary.Previews = append(summary.Previews, id)
		evidence = append(evidence, ProposalWindow{
			Clock: clock, ID: id, Label: c.label, Digest: meta.Digest, Stage: meta.Stage, ExpiresAt: summary.ExpiresAt,
			DurationMS: media.DurationMS(window.EndFrame-window.StartFrame, media.StereoRate), ReviewSpan: window,
		})
	}
	return PendingProposal{candidate: c, record: proposalRecord{Proposal: Proposal{
		Program: program, ProposalSummary: summary, Source: c.preview.take,
		Renderer:   proposalRenderer{meta.SampleRate, meta.Channels, "pcm16", meta.Frames},
		Operations: c.operations, Impact: c.impact, Windows: evidence, Dependencies: c.performanceInputs(),
		RecipeDigest: recipeDigest,
	}}}
}

func (p PendingProposal) Summary() ProposalSummary { return p.record.ProposalSummary }

// SaveProposals publishes a complete comparison against the live catalog.
// Audio is synced before the transaction makes its references visible.
func (p *Project) SaveProposals(ctx context.Context, pending []PendingProposal, quotes []RecordingQuote) error {
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return ErrStaleRunBase
	}
	defer tx.close()
	live, err := tx.identity(p.initial)
	if err != nil {
		return err
	}
	interview, err := tx.interview()
	if err != nil {
		return err
	}
	policy := interview.Policy()
	issues, err := tx.issues("", false)
	if err != nil {
		return err
	}
	for i, option := range pending {
		candidate, record := option.candidate, &pending[i].record
		if candidate.program == nil {
			if candidate.work.HasProgramChanges() {
				return InvalidProgramPlan("program", "use project.candidate to capture staged program edits")
			}
			if candidate.work.HasMixSettingsChanges() {
				return ErrProposalPlacements
			}
		}
		if live != candidate.work.Identity {
			return fmt.Errorf("%w: current revision is %s", ErrStaleRunBase, live.Revision)
		}
		work := candidate.work.snapshot()
		work.tx = tx
		if candidate.program == nil {
			if err := work.stageAnchoredProposalMixes(false); err != nil {
				return err
			}
		}
		repairs, err := work.validateRunAuthority(tx, policy.Policy, nil)
		if err != nil {
			return err
		}
		if _, changed := candidate.work.edits.performance[candidate.sceneID]; candidate.program == nil && !changed {
			if err := p.verifyPerformanceInputs(candidate.preview.take, candidate.preview.previous); err != nil {
				return err
			}
		}
		record.EditorialPolicy = policy
		record.ProjectID = live.Project
		record.ComparisonID = pending[0].Summary().ID
		record.Siblings = make([]string, 0, len(pending)-1)
		for j, sibling := range pending {
			if i != j {
				record.Siblings = append(record.Siblings, sibling.Summary().ID)
			}
		}
		record.Repairs = captureProposalRepairs(repairs)
		if err := record.checkProgramWindows(); err != nil {
			return err
		}
		for _, issue := range issues {
			if record.dependsOn(issue) {
				record.KnownIssues = append(record.KnownIssues, issue.ID)
			}
		}
		record.Checksum = record.checksum()
	}
	if !tx.hasProposals {
		if _, err := tx.ExecContext(ctx, proposalSchema); err != nil {
			return err
		}
	}
	var published []string
	committed := false
	defer func() {
		if !committed {
			for _, name := range published {
				p.metadata.Remove(name)
			}
		}
	}()
	for _, option := range pending {
		body, err := json.Marshal(option.record)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO proposals (id, body) VALUES (?, ?)`, option.Summary().ID, body); err != nil {
			return err
		}
		if option.candidate.program != nil {
			name := proposalProgramWAVName(option.Summary().ID)
			preview := option.candidate.program.preview
			if err := p.storeProposalMedia(name, preview.digest, func(f *os.File) error {
				return preview.writeWAV(f, ctx.Err)
			}); err != nil {
				return err
			}
			published = append(published, name)
		}
		for scene, edit := range option.candidate.performanceAssets() {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := proposalWAVName(option.Summary().ID, scene)
			if err := p.storeProposalAudio(name, edit.audio); err != nil {
				return err
			}
			published = append(published, name)
		}
	}
	if err := tx.writeRecordingQuotes(quotes); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

func captureProposalRepairs(repairs map[string][]repairRange) []proposalRepair {
	captured := []proposalRepair{}
	for _, scene := range slices.Sorted(maps.Keys(repairs)) {
		for _, repair := range repairs[scene] {
			issue := repair.issue
			window, clock := repair.window, ""
			if repair.programWindow.EndFrame != 0 {
				window, clock = repair.programWindow, ProgramReviewStage
			}
			captured = append(captured, proposalRepair{
				ID: issue.ID, IssueVersion: issue.IssueVersion, EvidenceDigest: fingerprint(issue.issueInput),
				Ref: issue.Ref, AudioSHA256: issue.AudioSHA256, StartMS: issue.StartMS, EndMS: issue.EndMS,
				Resolution: *issue.Resolution, ResultWindow: window, Clock: clock, RequiresProducer: repair.requiresProducer,
			})
		}
	}
	return captured
}

func (r proposalRecord) checkProgramWindows() error {
	if r.Program == nil {
		return nil
	}
	for _, window := range r.Windows {
		if window.Clock != ProgramReviewStage || window.Digest != r.PreviewDigest ||
			window.StartFrame < 0 || window.StartFrame >= window.EndFrame || window.EndFrame > r.Renderer.Frames {
			return fmt.Errorf("%w: audition the candidate on the frozen program clock", ErrProposalAltered)
		}
	}
	for _, repair := range r.Repairs {
		if !slices.ContainsFunc(r.Windows, func(window ProposalWindow) bool {
			return window.StartFrame <= repair.ResultWindow.StartFrame && window.EndFrame >= repair.ResultWindow.EndFrame
		}) {
			return sceneProblem(ErrRepairLink, IssuePrefix+repair.ID, "use candidate.listen to cover this repair's result window on the frozen program clock")
		}
	}
	return nil
}

func proposalProgramWAVName(id string) string {
	return "proposal-program-" + strings.TrimPrefix(id, ProposalPrefix) + ".wav"
}

func proposalWAVName(id, scene string) string {
	return "proposal-" + strings.TrimPrefix(id, ProposalPrefix) + "-" + scene + ".wav"
}

func (p *Project) storeProposalAudio(name string, audio media.Audio) error {
	return p.storeProposalMedia(name, audio.Metadata().Digest, func(file *os.File) error { return audio.WriteWAV(file) })
}

func (p *Project) storeProposalMedia(name, digest string, write func(*os.File) error) error {
	stage := "proposal-stage-" + rand.Text()
	if err := p.stageMedia(stage, write); err != nil {
		return err
	}
	defer p.metadata.Remove(stage)
	return p.publishMedia(stage, name, digest)
}

func (p *Project) OpenProposalAudio(proposal Proposal) (*os.File, error) {
	id, idOK := strings.CutPrefix(proposal.ID, ProposalPrefix)
	if !idOK || !catalogID.MatchString(id) {
		return nil, ErrProposalMissing
	}
	if proposal.Program != nil {
		return p.openStoredMedia(proposalProgramWAVName(proposal.ID))
	}
	scene, sceneOK := strings.CutPrefix(proposal.Source.Scene, ScenePrefix)
	if !sceneOK || !catalogID.MatchString(scene) {
		return nil, ErrProposalMissing
	}
	return p.openStoredMedia(proposalWAVName(proposal.ID, scene))
}

func (v *Inspection) savedProposalPerformance(scene, id string) (SavedPerformance, error) {
	record, err := v.tx.requireProposal(id)
	if err != nil {
		return SavedPerformance{}, err
	}
	if record.Source.Scene != ScenePrefix+scene || record.ProjectID != "" && record.ProjectID != v.Project {
		return SavedPerformance{}, sceneProblem(ErrProposalMissing, id, "choose a proposal for this scene in the originating project")
	}
	take := record.Source
	edit := PerformanceEdit{
		Ref: id, Scene: take.Scene, TakeRef: take.Ref, Digest: record.PreviewDigest, Frames: record.Renderer.Frames,
	}
	if record.Checksum != "" && record.Checksum != record.checksum() ||
		record.Renderer != (proposalRenderer{media.StereoRate, 2, "pcm16", edit.Frames}) {
		return SavedPerformance{}, sceneProblem(ErrProposalAltered, id, "the saved operations or renderer differ from the capture")
	}
	var ops proposalOperations
	if err := json.Unmarshal(record.Operations, &ops); err != nil {
		return SavedPerformance{}, sceneProblem(ErrProposalAltered, id, "the saved operations cannot be read")
	}
	if op, changed := ops.Performance[scene]; changed {
		if op.Digest != edit.Digest || op.Frames != edit.Frames {
			return SavedPerformance{}, sceneProblem(ErrProposalAltered, id, "the saved edit differs from the captured preview")
		}
		edit.EditTiming = op.EditTiming
	} else {
		// A candidate can audition the prior edit or raw performance without
		// recording a change to it in the captured operations.
		for _, input := range record.Dependencies {
			if input.Source.Scene != edit.Scene || input.PriorRef == "" {
				continue
			}
			prior, _, err := v.tx.requirePerformanceEdit(input.PriorRef)
			if err != nil {
				return SavedPerformance{}, err
			}
			if prior.TakeRef != take.Ref || prior.Digest != input.PriorSHA || prior.Frames != edit.Frames {
				return SavedPerformance{}, sceneProblem(ErrProposalAltered, id, "the prior edit differs from the capture")
			}
			edit.EditTiming = prior.EditTiming
			break
		}
		if edit.Spans == nil {
			frames := media.StereoFrames(take.Frames, take.SampleRate)
			if edit.Frames != frames {
				return SavedPerformance{}, sceneProblem(ErrProposalAltered, id, "the frozen raw audition has a different frame count")
			}
			edit.Spans = []media.AudioSpan{{SourceDigest: take.Digest, SourceEnd: frames, ResultEnd: frames}}
		}
	}
	for i := range edit.Spans {
		if edit.Spans[i].SourceDigest != "" {
			edit.Spans[i].SourceRef = take.Ref
		}
	}
	if err := edit.validateSource(take); err != nil {
		return SavedPerformance{}, err
	}
	return SavedPerformance{edit, take}, nil
}

func (p *Project) Proposals(now time.Time) (Identity, []ProposalSummary, error) {
	identity, records, err := p.readProposals("", now)
	summaries := make([]ProposalSummary, 0, len(records))
	for _, record := range records {
		summaries = append(summaries, record.ProposalSummary)
	}
	return identity, summaries, err
}

func (p *Project) ShowProposal(id string, now time.Time) (Identity, Proposal, error) {
	identity, records, err := p.readProposals(id, now)
	if err != nil {
		return identity, Proposal{}, err
	}
	if len(records) == 0 {
		return identity, Proposal{}, sceneProblem(ErrProposalMissing, id, "choose a proposal ID from this project")
	}
	return identity, records[0].Proposal, nil
}

// ProposalPlayback reads only the frozen comparison metadata. Applicability
// checks may consult live media and are independent of playing stored evidence.
func (p *Project) ProposalPlayback(id string) (Identity, Proposal, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Proposal{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Proposal{}, err
	}
	record, err := tx.requireProposal(id)
	if err != nil {
		return Identity{}, Proposal{}, err
	}
	if record.ProjectID != "" && record.ProjectID != identity.Project {
		return Identity{}, Proposal{}, ErrProposalMissing
	}
	if record.Program != nil {
		if record.Checksum == "" || record.Checksum != record.checksum() {
			return Identity{}, Proposal{}, ErrProposalAltered
		}
		if err := record.checkProgramWindows(); err != nil {
			return Identity{}, Proposal{}, err
		}
	}
	return identity, record.Proposal, nil
}

func (p *Project) readProposals(id string, now time.Time) (Identity, []proposalRecord, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil || tx == nil || !tx.hasProposals {
		return identity, nil, err
	}
	records, err := p.proposalsAt(tx, identity, id, now)
	return identity, records, err
}

func (p *Project) proposalsAt(tx *catalogTx, identity Identity, id string, now time.Time) ([]proposalRecord, error) {
	view := Inspection{Identity: identity, tx: tx, project: p}
	return view.proposalsAt(id, now)
}

func (v *Inspection) proposalsAt(id string, now time.Time) ([]proposalRecord, error) {
	p, tx, identity := v.project, v.tx, v.Identity
	if tx == nil || !tx.hasProposals {
		return nil, nil
	}
	records, err := tx.proposalRecords(id)
	if err != nil || len(records) == 0 {
		return nil, err
	}
	interview, err := tx.interview()
	if err != nil {
		return nil, err
	}
	issues, err := v.Issues("", "")
	if err != nil {
		return nil, err
	}
	policy, issuesByID := interview.Policy(), indexIssues(issues)
	stagedContent := v.edits != nil && (v.Title != interview.Answers["title"] || v.edits.documentsChanged() || len(v.edits.performance) != 0)
	verified := make(map[string]bool)
	for i := range records {
		r := &records[i]
		switch {
		case now.UnixMilli() >= r.ExpiresAt:
			r.Applicability = "expired"
		case stagedContent || r.checkContext(tx, identity, policy, now) != nil || r.checkIssueChoices(issuesByID) != nil ||
			!p.proposalInputsAvailable(r.Dependencies, verified) || !p.proposalAssetsAvailable(*r) ||
			!p.programProposalInputsAvailable(tx, r.Program):
			r.Applicability = "stale"
		case r.hasNewIssue(issues):
			if _, _, err := p.validateProposal(tx, identity, interview, *r, issues, false); err != nil {
				r.Applicability = "stale"
			}
		}
	}
	return records, nil
}

func (p *Project) proposalAssetsAvailable(r proposalRecord) bool {
	if r.Program != nil && p.verifyMedia(proposalProgramWAVName(r.ID), r.PreviewDigest) != nil {
		return false
	}
	var ops proposalOperations
	if err := json.Unmarshal(r.Operations, &ops); err != nil {
		return false
	}
	for _, input := range r.Dependencies {
		scene, ok := strings.CutPrefix(input.Source.Scene, ScenePrefix)
		if !ok || !catalogID.MatchString(scene) {
			return false
		}
		digest := ops.Performance[scene].Digest
		if input.Source.Scene == r.Source.Scene {
			digest = r.PreviewDigest
		}
		if p.verifyMedia(proposalWAVName(r.ID, scene), digest) != nil {
			return false
		}
	}
	return true
}

func (p *Project) programProposalInputsAvailable(tx *catalogTx, program *proposalProgram) bool {
	if program == nil {
		return true
	}
	for ref, digest := range program.Pins {
		var file string
		switch {
		case strings.HasPrefix(ref, TakePrefix):
			take, err := tx.requireTake(ref)
			if err != nil || take.Digest != digest {
				return false
			}
			file = take.originalName()
		case strings.HasPrefix(ref, EditPrefix):
			file = editWAVName(ref)
		case strings.HasPrefix(ref, SoundPrefix):
			file = (Sound{Digest: digest}).wavName()
		case strings.HasPrefix(ref, PlacementMixPrefix):
			file = placementMixWAV(digest)
		default:
			// Scene settings are pinned by the content base.
			continue
		}
		if p.verifyMedia(file, digest) != nil {
			return false
		}
	}
	return true
}

func (p *Project) proposalInputsAvailable(inputs []performanceInput, verified map[string]bool) bool {
	for _, input := range inputs {
		name := input.Source.originalName()
		if _, known := verified[name]; !known {
			verified[name] = p.verifyOriginal(input.Source) == nil
		}
		if !verified[name] {
			return false
		}
		if input.PriorRef != "" {
			id, ok := strings.CutPrefix(input.PriorRef, EditPrefix)
			if !ok || !catalogID.MatchString(id) {
				return false
			}
			name := editWAVName(input.PriorRef)
			key := name + ":" + input.PriorSHA
			if _, known := verified[key]; !known {
				verified[key] = p.verifyMedia(name, input.PriorSHA) == nil
			}
			if !verified[key] {
				return false
			}
		}
	}
	return true
}

func (tx *catalogTx) proposalRecords(id string) ([]proposalRecord, error) {
	query := `SELECT body FROM proposals ORDER BY position`
	var args []any
	if id != "" {
		query = `SELECT body FROM proposals WHERE id = ?`
		args = append(args, id)
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []proposalRecord
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var record proposalRecord
		if err := json.Unmarshal(body, &record); err != nil {
			return nil, fmt.Errorf("%w: cannot read the saved record: %v", ErrProposalAltered, err)
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (r proposalRecord) dependsOn(issue Issue) bool {
	if r.Program != nil {
		return true
	}
	for _, input := range r.Dependencies {
		if issue.Scene == input.Source.Scene &&
			(issue.Ref == input.Source.Ref || input.PriorRef != "" && strings.HasPrefix(issue.Ref, EditPrefix)) {
			return true
		}
	}
	return false
}

func (r proposalRecord) hasNewIssue(issues []Issue) bool {
	for _, issue := range issues {
		if issue.Verification == nil && issue.SupersededBy == "" && r.dependsOn(issue) && !slices.Contains(r.KnownIssues, issue.ID) {
			return true
		}
	}
	return false
}
