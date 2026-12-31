package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const proposalReceiptsSchema = `
CREATE TABLE IF NOT EXISTS proposal_receipts (
	project_id TEXT NOT NULL,
	comparison_id TEXT NOT NULL REFERENCES proposals(id),
	proposal_id TEXT NOT NULL REFERENCES proposals(id),
	body BLOB NOT NULL,
	PRIMARY KEY (project_id, proposal_id),
	UNIQUE (project_id, comparison_id)
) STRICT;`

var (
	ErrProposalExpired  = errors.New("the saved proposal has expired")
	ErrProposalSibling  = errors.New("a sibling has already been selected")
	ErrProposalPolicy   = errors.New("editorial policy changed after the preview")
	ErrProposalAltered  = errors.New("the frozen proposal is altered or unavailable")
	ErrProposalDecision = errors.New("a captured issue decision or its evidence changed")
	ErrProposalReason   = errors.New("applying a proposal requires a nonblank UTF-8 reason")
)

type ProposalReceipt struct {
	RunReceipt
	Proposal string `json:"proposal"`
}

func (tx *catalogTx) proposalReceipt(projectID, proposalID string) (*ProposalReceipt, error) {
	if tx == nil || !tx.hasProposalReceipts {
		return nil, nil
	}
	var body []byte
	err := tx.QueryRow(`SELECT body FROM proposal_receipts WHERE project_id = ? AND proposal_id = ?`,
		projectID, proposalID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt ProposalReceipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return nil, err
	}
	return &receipt, nil
}

func (tx *catalogTx) selectedProposal(projectID, comparisonID string) (string, error) {
	if !tx.hasProposalReceipts {
		return "", nil
	}
	var id string
	err := tx.QueryRow(`SELECT proposal_id FROM proposal_receipts WHERE project_id = ? AND comparison_id = ?`,
		projectID, comparisonID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, err
}

func (tx *catalogTx) requireProposal(id string) (proposalRecord, error) {
	key, ok := strings.CutPrefix(id, ProposalPrefix)
	if !ok || !catalogID.MatchString(key) || tx == nil || !tx.hasProposals {
		return proposalRecord{}, ErrProposalMissing
	}
	records, err := tx.proposalRecords(id)
	if err != nil {
		return proposalRecord{}, err
	}
	if len(records) == 0 {
		return proposalRecord{}, ErrProposalMissing
	}
	if records[0].ID != id {
		return proposalRecord{}, ErrProposalAltered
	}
	return records[0], nil
}

func (p *Project) ProposalHistory(id string) (Identity, *ProposalReceipt, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	live, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	view := Inspection{Identity: live, tx: tx, project: p}
	receipt, err := view.ProposalHistory(id)
	return live, receipt, err
}

func (v *Inspection) ProposalHistory(id string) (*ProposalReceipt, error) {
	receipt, err := v.tx.proposalReceipt(v.Project, id)
	if err != nil || receipt != nil {
		return receipt, err
	}
	_, err = v.tx.requireProposal(id)
	return nil, err
}

// ApplyProposal is a local CLI action attributed to the agent. The live repair
// checks establish any producer authority through the recorded issue choices.
func (p *Project) ApplyProposal(id, reason string, now func() time.Time) (Identity, *ProposalReceipt, error) {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) {
		return Identity{}, nil, ErrProposalReason
	}
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	live, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, nil, err
	}
	if receipt, err := tx.proposalReceipt(live.Project, id); err != nil || receipt != nil {
		return live, receipt, err
	}
	record, err := tx.requireProposal(id)
	if err != nil {
		return Identity{}, nil, err
	}
	interview, err := tx.interview()
	if err != nil {
		return Identity{}, nil, err
	}
	if err := record.checkContext(tx, live, interview.Policy(), now()); err != nil {
		return Identity{}, nil, err
	}
	issues, err := tx.issues("", false)
	if err != nil {
		return Identity{}, nil, err
	}
	if err := record.checkIssueChoices(indexIssues(issues)); err != nil {
		return Identity{}, nil, err
	}
	work, repairs, err := p.validateProposal(tx, live, interview, record, nil, true)
	if err != nil {
		return Identity{}, nil, err
	}
	recordedAt := now().UnixMilli()
	if recordedAt >= record.ExpiresAt {
		return Identity{}, nil, ErrProposalExpired
	}
	commit := work.PrepareCommit(RunInputs{Actor: "agent", Reason: reason}, recordedAt)
	receipt := &ProposalReceipt{RunReceipt: commit.Receipt(), Proposal: id}
	body, err := json.Marshal(receipt)
	if err != nil {
		return Identity{}, nil, err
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
	if err := commit.writeChanges(tx, interview, repairs, &published); err != nil {
		return Identity{}, nil, err
	}
	if record.Program != nil && len(record.Repairs) != 0 {
		if err := p.saveProgramRepairResult(tx, record, receipt.ID, &published); err != nil {
			return Identity{}, nil, err
		}
	}
	if !tx.hasProposalReceipts {
		if _, err := tx.Exec(proposalReceiptsSchema); err != nil {
			return Identity{}, nil, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO proposal_receipts (project_id, comparison_id, proposal_id, body)
		VALUES (?, ?, ?, ?)`, live.Project, record.ComparisonID, id, body); err != nil {
		return Identity{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, nil, err
	}
	committed = true
	return commit.ResultIdentity(), receipt, nil
}

func (r proposalRecord) checkContext(tx *catalogTx, live Identity, policy EditorialPolicy, now time.Time) error {
	if r.ProjectID != "" && r.ProjectID != live.Project {
		return fmt.Errorf("%w: this choice belongs to a different project", ErrProposalMissing)
	}
	if r.Checksum == "" || r.Checksum != r.checksum() {
		return fmt.Errorf("%w: saved inputs and operations do not match the capture", ErrProposalAltered)
	}
	winner, err := tx.selectedProposal(live.Project, r.ComparisonID)
	if err != nil {
		return err
	}
	if winner != "" {
		return fmt.Errorf("%w: %s", ErrProposalSibling, winner)
	}
	if now.UnixMilli() >= r.ExpiresAt {
		return ErrProposalExpired
	}
	if r.EditorialPolicy != policy {
		return ErrProposalPolicy
	}
	if r.Base != live.Revision {
		return fmt.Errorf("%w: saved revision %s, current revision %s", ErrStaleRunBase, r.Base, live.Revision)
	}
	return nil
}

func indexIssues(issues []Issue) map[string]Issue {
	byID := make(map[string]Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	return byID
}

func (r proposalRecord) checkIssueChoices(byID map[string]Issue) error {
	for _, repair := range r.Repairs {
		issue := byID[repair.ID]
		if issue.IssueVersion != repair.IssueVersion || issue.Resolution == nil ||
			*issue.Resolution != repair.Resolution || issue.Verification != nil || issue.SupersededBy != "" ||
			fingerprint(issue.issueInput) != repair.EvidenceDigest {
			return sceneProblem(ErrProposalDecision, IssuePrefix+repair.ID, "review the current evidence and remedy choice")
		}
	}
	return nil
}

func (p *Project) validateProposal(tx *catalogTx, live Identity, interview Interview, r proposalRecord, issues []Issue, renderMixes bool) (*WorkingCopy, map[string][]repairRange, error) {
	var ops proposalOperations
	if err := json.Unmarshal(r.Operations, &ops); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrProposalAltered, err)
	}
	base := Inspection{Identity: live, Title: interview.Answers["title"], project: p, tx: tx}
	work := base.WorkingCopy()
	if ops.Title != "" {
		work.Title = ops.Title
	}
	work.edits.scenes, work.edits.voices, work.edits.membership = ops.Scenes, ops.Voices, ops.Membership
	work.edits.newScenes, work.edits.newVoices = ops.NewScenes, ops.NewVoices
	work.edits.bible, work.edits.strategy = ops.Bible, ops.Strategy
	for _, repair := range r.Repairs {
		work.edits.repairLinks[repair.ID] = repair.IssueVersion
	}

	_, selections, err := tx.recordingState()
	if err != nil {
		return nil, nil, err
	}
	for _, input := range r.Dependencies {
		scene := strings.TrimPrefix(input.Source.Scene, ScenePrefix)
		take, err := tx.requireTake(TakePrefix + selections[scene][performanceJob])
		if err != nil {
			return nil, nil, sceneProblem(ErrReviewSource, input.Source.Ref, "the captured performance is no longer selected")
		}
		prior, err := tx.currentEdit(take)
		if err != nil {
			return nil, nil, sceneProblem(ErrReviewSource, input.Source.Ref, err.Error())
		}
		liveInput := (stagedPerformance{take: take, previous: prior}).input()
		if fingerprint(liveInput) != fingerprint(input) {
			return nil, nil, sceneProblem(ErrReviewSource, take.Ref, "the captured source or prior edit changed")
		}
		op, changed := ops.Performance[scene]
		digest, frames := op.Digest, op.Frames
		if r.Program == nil && input.Source.Scene == r.Source.Scene {
			if changed && (digest != r.PreviewDigest || frames != r.Renderer.Frames) ||
				r.Renderer != (proposalRenderer{media.StereoRate, 2, "pcm16", r.Renderer.Frames}) {
				return nil, nil, fmt.Errorf("%w: renderer settings differ from the saved audition", ErrProposalAltered)
			}
			digest, frames = r.PreviewDigest, r.Renderer.Frames
		}
		audio, err := p.readProposalAsset(r.ID, scene, digest, frames, tx.ctx.Err)
		if err != nil {
			return nil, nil, err
		}
		if !changed {
			if err := p.verifyPerformanceInputs(take, prior); err != nil {
				return nil, nil, err
			}
			continue
		}
		var before media.Audio
		if prior == nil {
			before, err = p.readTakeAudio(take, tx.ctx.Err)
		} else {
			before, err = p.readPerformanceEdit(*prior, tx.ctx.Err)
		}
		if err != nil {
			return nil, nil, sceneProblem(ErrReviewSource, take.Ref, err.Error())
		}
		for i := range op.Spans {
			if op.Spans[i].SourceDigest != "" {
				op.Spans[i].SourceRef = take.Ref
			}
		}
		audio = op.describeAudio(audio, "preview", digest)
		work.edits.performance[scene] = stagedPerformance{take, prior, before, audio, op.EditTiming}
	}
	if len(work.edits.performance) != len(ops.Performance) {
		return nil, nil, fmt.Errorf("%w: a saved edit is missing its audio inputs", ErrProposalAltered)
	}
	if (ops.Program != nil) != (r.Program != nil) {
		return nil, nil, ErrProposalAltered
	}
	if r.Program == nil {
		if err := work.stageAnchoredProposalMixes(renderMixes); err != nil {
			return nil, nil, err
		}
	} else {
		if r.Program.PlanChanged {
			work.edits.program = ops.Program
		}
		if !maps.Equal(work.edits.repairLinks, ops.RepairLinks) {
			return nil, nil, ErrProposalAltered
		}
		if err := p.validateProgramPreview(work, r, ops); err != nil {
			return nil, nil, err
		}
	}

	repairs, err := work.validateRunAuthority(tx, interview.Policy().Policy, issues)
	if err != nil {
		return nil, nil, err
	}
	if err := r.checkProgramWindows(); err != nil {
		return nil, nil, err
	}
	if !slices.Equal(r.Repairs, captureProposalRepairs(repairs)) {
		return nil, nil, fmt.Errorf("%w: the affected issues or verification ranges differ from the preview", ErrProposalDecision)
	}
	return work, repairs, nil
}

func (p *Project) validateProgramPreview(work *WorkingCopy, r proposalRecord, ops proposalOperations) error {
	check := work.tx.ctx.Err
	reserve := placementScratch(check)
	load := func(_ string, facts media.ProbeResult, read func() (media.Audio, error)) (media.Audio, error) {
		if err := reserve(media.StereoWAVSize(media.StereoFrames(facts.Frames, facts.SampleRate))); err != nil {
			return media.Audio{}, err
		}
		return read()
	}
	for _, id := range slices.Sorted(maps.Keys(ops.SceneMixes)) {
		settings := ops.SceneMixes[id]
		staged, err := work.editPlacementSettings(id)
		if err != nil {
			return err
		}
		if settings.Layered != nil {
			staged.current = placementSettings{}
			work.edits.placements[id] = staged
			if err := work.SetLayers(id, settings.Layered.Settings, load, reserve, check); err != nil {
				return err
			}
		} else {
			staged.current = settings
			work.keepPlacementSettings(id, staged)
		}
	}
	if err := work.stageProgramSceneMixes(load, reserve, check); err != nil {
		return err
	}
	livePlan, err := work.activeProgramPlan(nil)
	if err != nil {
		return err
	}
	if fingerprint(livePlan) != fingerprint(ops.Program) {
		return ErrProposalAltered
	}
	render, pins, clock, err := work.prepareProgramCandidate(*ops.Program, programAudioOptions{load: load, reserve: reserve, check: check}, nil)
	if err != nil {
		return err
	}
	defer render.close()
	if !maps.Equal(pins, r.Program.Pins) || clock != r.Program.ClockFingerprint {
		return fmt.Errorf("%w: the captured program inputs or chapter clocks changed", ErrProposalDecision)
	}
	if r.Renderer != (proposalRenderer{media.StereoRate, 2, "pcm16", render.frames}) ||
		render.digest != r.PreviewDigest {
		return fmt.Errorf("%w: the program renderer differs from the saved audition", ErrProposalAltered)
	}
	frozen, err := p.openStoredMedia(proposalProgramWAVName(r.ID))
	if err != nil {
		return fmt.Errorf("%w: cannot open the frozen program: %v", ErrProposalAltered, err)
	}
	defer frozen.Close()
	digest, err := media.DigestChecked(frozen, check)
	if err != nil {
		return fmt.Errorf("%w: cannot verify the frozen program: %w", ErrProposalAltered, err)
	}
	if digest != render.digest {
		return fmt.Errorf("%w: the frozen program differs from the final program", ErrProposalAltered)
	}
	for _, window := range r.Windows {
		if window.StartFrame < 0 || window.EndFrame <= window.StartFrame || window.EndFrame > render.frames {
			return fmt.Errorf("%w: a saved audition window is outside the final program", ErrProposalAltered)
		}
	}
	return nil
}

func (p *Project) readProposalAsset(id, scene, digest string, frames int64, check func() error) (media.Audio, error) {
	if !catalogID.MatchString(scene) || !validMediaDigest(digest) || frames <= 0 {
		return media.Audio{}, fmt.Errorf("%w: invalid frozen renderer or audio identity", ErrProposalAltered)
	}
	return p.readFrozenProposalWAV(proposalWAVName(id, scene), id, digest, frames, check)
}

func (p *Project) readFrozenProposalWAV(name, id, digest string, frames int64, check func() error) (media.Audio, error) {
	file, err := p.openStoredMedia(name)
	if err != nil {
		return media.Audio{}, fmt.Errorf("%w: cannot open the frozen WAV %s: %v", ErrProposalAltered, id, err)
	}
	defer file.Close()
	expected := (PerformanceEdit{Digest: digest, Frames: frames}).Probe()
	audio, err := media.ReadWorkingAudio(file, id, expected, check)
	if err != nil {
		return media.Audio{}, fmt.Errorf("%w: frozen WAV for %s differs in digest or renderer format: %v", ErrProposalAltered, id, err)
	}
	return audio, nil
}
