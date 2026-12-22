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
	Ref              string          `json:"ref"`
	AudioSHA256      string          `json:"audio_sha256"`
	StartMS          int64           `json:"start_ms"`
	EndMS            int64           `json:"end_ms"`
	Resolution       IssueResolution `json:"resolution"`
	ResultWindow     ReviewSpan      `json:"result_window"`
	RequiresProducer bool            `json:"requires_producer"`
}

type proposalRenderer struct {
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Encoding   string `json:"encoding"`
	Frames     int64  `json:"frames"`
}

type Proposal struct {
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
	KnownIssues []string `json:"known_issues"`
}

type PendingProposal struct {
	candidate *Candidate
	record    proposalRecord
}

func (c *Candidate) PrepareProposal(windows []ReviewSpan, recipeDigest string, now time.Time) PendingProposal {
	meta := c.Audio().Metadata()
	summary := ProposalSummary{
		ID: ProposalPrefix + rand.Text(), Label: c.label, Base: c.work.Revision, PreviewDigest: meta.Digest,
		Previews: make([]string, 0, len(windows)), ExpiresAt: now.Add(ProposalLifetime).UnixMilli(), Applicability: "applicable",
	}
	evidence := make([]ProposalWindow, 0, len(windows))
	for _, window := range windows {
		id := "preview:" + rand.Text()
		summary.Previews = append(summary.Previews, id)
		evidence = append(evidence, ProposalWindow{
			ID: id, Label: c.label, Digest: meta.Digest, Stage: meta.Stage, ExpiresAt: summary.ExpiresAt,
			DurationMS: media.DurationMS(window.EndFrame-window.StartFrame, media.StereoRate), ReviewSpan: window,
		})
	}
	return PendingProposal{candidate: c, record: proposalRecord{Proposal: Proposal{
		ProposalSummary: summary, Source: c.preview.take,
		Renderer:   proposalRenderer{meta.SampleRate, meta.Channels, "pcm16", meta.Frames},
		Operations: c.operations, Impact: c.impact, Windows: evidence, Dependencies: c.performanceInputs(),
		RecipeDigest: recipeDigest,
	}}}
}

func (p PendingProposal) Summary() ProposalSummary { return p.record.ProposalSummary }

// SaveProposals publishes a complete comparison against the live catalog.
// Audio is synced before the transaction makes its references visible.
func (p *Project) SaveProposals(ctx context.Context, pending []PendingProposal) error {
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
		if live != candidate.work.Identity {
			return fmt.Errorf("%w: current revision is %s", ErrStaleRunBase, live.Revision)
		}
		repairs, err := candidate.work.validateRunAuthority(tx, policy.Policy)
		if err != nil {
			return err
		}
		if _, changed := candidate.work.edits.performance[candidate.sceneID]; !changed {
			if err := p.verifyPerformanceInputs(candidate.preview.take, candidate.preview.previous); err != nil {
				return err
			}
		}
		record.EditorialPolicy = policy
		record.Siblings = make([]string, 0, len(pending)-1)
		for j, sibling := range pending {
			if i != j {
				record.Siblings = append(record.Siblings, sibling.Summary().ID)
			}
		}
		record.Repairs = []proposalRepair{}
		for _, scene := range slices.Sorted(maps.Keys(repairs)) {
			for _, repair := range repairs[scene] {
				issue := repair.issue
				record.Repairs = append(record.Repairs, proposalRepair{
					ID: issue.ID, IssueVersion: issue.IssueVersion, Ref: issue.Ref, AudioSHA256: issue.AudioSHA256,
					StartMS: issue.StartMS, EndMS: issue.EndMS, Resolution: *issue.Resolution, ResultWindow: repair.window,
					RequiresProducer: repair.requiresProducer,
				})
			}
		}
		for _, issue := range issues {
			if record.dependsOn(issue) {
				record.KnownIssues = append(record.KnownIssues, issue.ID)
			}
		}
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
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

func proposalWAVName(id, scene string) string {
	return "proposal-" + strings.TrimPrefix(id, ProposalPrefix) + "-" + scene + ".wav"
}

func (p *Project) storeProposalAudio(name string, audio media.Audio) error {
	stage := "proposal-stage-" + rand.Text()
	if err := p.stageMedia(stage, func(file *os.File) error { return audio.WriteWAV(file) }); err != nil {
		return err
	}
	defer p.metadata.Remove(stage)
	return p.publishMedia(stage, name, audio.Metadata().Digest)
}

func (p *Project) OpenProposalAudio(proposal Proposal) (*os.File, error) {
	id, idOK := strings.CutPrefix(proposal.ID, ProposalPrefix)
	scene, sceneOK := strings.CutPrefix(proposal.Source.Scene, ScenePrefix)
	if !idOK || !sceneOK || !catalogID.MatchString(id) || !catalogID.MatchString(scene) {
		return nil, ErrProposalMissing
	}
	return p.openStoredMedia(proposalWAVName(proposal.ID, scene))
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
		return identity, Proposal{}, sceneProblem(ErrProposalMissing, id, "choose an ID from cue proposals")
	}
	return identity, records[0].Proposal, nil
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
	records, err := tx.proposalRecords(id)
	if err != nil || len(records) == 0 {
		return identity, nil, err
	}
	issues, err := tx.issues("", false)
	if err != nil {
		return identity, nil, err
	}
	issuesByID := make(map[string]Issue, len(issues))
	for _, issue := range issues {
		issuesByID[issue.ID] = issue
	}
	verified := make(map[string]bool)
	for i := range records {
		r := &records[i]
		switch {
		case now.UnixMilli() >= r.ExpiresAt:
			r.Applicability = "expired"
		case r.Base != identity.Revision || r.editorialInputsChanged(issues, issuesByID) || !p.proposalInputsAvailable(r.Dependencies, verified):
			r.Applicability = "stale"
		}
	}
	return identity, records, nil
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
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (r proposalRecord) dependsOn(issue Issue) bool {
	for _, input := range r.Dependencies {
		if issue.Scene == input.Source.Scene &&
			(issue.Ref == input.Source.Ref || input.PriorRef != "" && strings.HasPrefix(issue.Ref, EditPrefix)) {
			return true
		}
	}
	return false
}

func (r proposalRecord) editorialInputsChanged(issues []Issue, byID map[string]Issue) bool {
	for _, repair := range r.Repairs {
		if byID[repair.ID].IssueVersion != repair.IssueVersion {
			return true
		}
	}
	for _, issue := range issues {
		if issue.Verification == nil && issue.SupersededBy == "" && r.dependsOn(issue) && !slices.Contains(r.KnownIssues, issue.ID) {
			return true
		}
	}
	return false
}
