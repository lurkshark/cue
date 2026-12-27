package entry

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const applyUsage = "cue [--project DIR] apply PROPOSAL --reason TEXT"

type proposalReceiptResult struct {
	projectResult
	Receipt *project.ProposalReceipt `json:"receipt"`
}

func applyProposal(p *project.Project, override, id, reason string, now func() time.Time) (any, *commandError) {
	identity, receipt, err := p.ApplyProposal(id, reason, now)
	if err != nil {
		return nil, proposalApplyError(id, err)
	}
	return proposalReceiptResult{projectResult{identity, scopedArgs(override, "next")}, receipt}, nil
}

func proposalHistory(p *project.Project, override, id string) (any, *commandError) {
	identity, receipt, err := p.ProposalHistory(id)
	if err != nil {
		return nil, proposalApplyError(id, err)
	}
	return proposalReceiptResult{projectResult{identity, scopedArgs(override, "show", id)}, receipt}, nil
}

func proposalApplyError(id string, err error) *commandError {
	diagnostic := projectError(err)
	diagnostic.Subject = id
	var problem *project.SceneProblem
	if errors.As(err, &problem) {
		diagnostic.Subject = problem.Subject
	}
	diagnostic.Hint = "Review the current source, issue decisions, and policy, then save a fresh preview with cue run --propose FILE."
	switch {
	case errors.Is(err, project.ErrUnresolvedPlacementAnchor):
		diagnostic.Hint = "Run cue impact and remap the affected placement before saving another option."
	case errors.Is(err, project.ErrProposalReason):
		diagnostic.Code = "PROPOSAL_REASON_REQUIRED"
		diagnostic.Hint = applyUsage
	case errors.Is(err, project.ErrProposalExpired):
		diagnostic.Code = "PROPOSAL_EXPIRED"
	case errors.Is(err, project.ErrProposalSibling):
		diagnostic.Code = "PROPOSAL_SIBLING_SELECTED"
	case errors.Is(err, project.ErrProposalPolicy):
		diagnostic.Code = "PROPOSAL_POLICY_CHANGED"
	case errors.Is(err, project.ErrProposalAltered):
		diagnostic.Code = "PROPOSAL_ALTERED"
	case errors.Is(err, project.ErrProposalDecision):
		diagnostic.Code = "PROPOSAL_DECISION_CHANGED"
	}
	return diagnostic
}

func saveProposals(ctx context.Context, p *project.Project, identity project.Identity, output hosted.RunOutput, source []byte, pages reportPages, limits hosted.Limits, deadline time.Time) (any, *commandError) {
	if len(output.Nominations) == 0 {
		return nil, &commandError{Code: "NO_NOMINATED_CANDIDATES", Message: "The script nominated no candidates.", Hint: "Audition each option with candidate.listen and nominate it with candidate.propose()."}
	}
	now := pages.now()
	digest := fmt.Sprintf("%x", sha256.Sum256(source))
	pending := make([]project.PendingProposal, 0, len(output.Nominations))
	summaries := make([]project.ProposalSummary, 0, len(output.Nominations))
	for _, nomination := range output.Nominations {
		option := nomination.Candidate.PrepareProposal(nomination.Windows, digest, now)
		pending = append(pending, option)
		summaries = append(summaries, option.Summary())
	}
	audio := auditionReceipts(output.Auditions, now)
	result, diagnostic := pages.receipt(p.RootPath(), identity, "propose", output.Reports, audio, nil, nil, summaries, limits, deadline, output.Program)
	if diagnostic != nil {
		return nil, diagnostic
	}
	cleanup, diagnostic := audioHandles(pages).saveAuditions(p, identity, audio, output.Auditions, deadline)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if err := p.SaveProposals(ctx, pending, output.Quotes); err != nil {
		cleanup()
		return nil, hostedRunError(err, deadline)
	}
	return result, nil
}

const proposalPartFrames = 3500 * media.StereoRate / 1000

func proposalPart(p project.Proposal, part int64) (project.ProposalWindow, int64, int64, bool) {
	for i, window := range p.Windows {
		count := (window.EndFrame - window.StartFrame + proposalPartFrames - 1) / proposalPartFrames
		if part > count {
			part -= count
			continue
		}
		start := window.StartFrame + (part-1)*proposalPartFrames
		end := min(start+proposalPartFrames, window.EndFrame)
		return window, start, end, part < count || i+1 < len(p.Windows)
	}
	return project.ProposalWindow{}, 0, 0, false
}

func listenProposal(req listenRequest, override string, handles audioHandles) (any, *commandError) {
	if req.endMS != 0 || req.compact || req.budget != 0 {
		return nil, &commandError{Code: "USAGE", Subject: req.file, Message: "Proposal playback uses the saved stereo windows.", Hint: "Use cue listen PROPOSAL [--part N] [--out NEW.wav]."}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	identity, proposal, err := p.ProposalPlayback(req.file)
	if err != nil {
		diagnostic := projectError(err)
		diagnostic.Subject = req.file
		return nil, diagnostic
	}
	evidence, start, end, more := proposalPart(proposal, req.part)
	if end == 0 {
		return nil, &commandError{Code: "INVALID_LISTEN_RANGE", Subject: req.file, Message: "The proposal has no such audio part.", Hint: "Start with cue listen PROPOSAL and follow next_args in the same project."}
	}
	file, err := p.OpenProposalAudio(proposal)
	if err != nil {
		return nil, staleProposalAudio(req.file)
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, req.file, func(int64) (int64, int64) { return start, end })
	if err != nil || window.Digest != evidence.Digest || window.SampleRate != media.StereoRate ||
		window.Channels != 2 || window.Frames != proposal.Renderer.Frames || end > window.Frames {
		return nil, staleProposalAudio(req.file)
	}
	result := listenResult{
		Identity: &identity, Digest: evidence.Digest, Stage: evidence.Stage, Label: evidence.Label, Clock: evidence.Clock,
		SourceSampleRate: media.StereoRate, SampleRate: media.StereoRate, Channels: 2,
		StartFrame: start, EndFrame: end, DurationMS: media.DurationMS(end-start, media.StereoRate),
		Guidance: listenGuidance,
	}
	if more {
		result.NextArgs = []string{"listen", req.file, "--part", strconv.FormatInt(req.part+1, 10)}
	}
	if req.output != "" {
		result.Path = req.output
		wav, err := window.WAV(end-start, media.StereoRate, 2, "")
		if err != nil {
			return nil, staleProposalAudio(req.file)
		}
		return writeListenWAV(result, wav)
	}
	return playListenPage(req, result, window, handles)
}

func staleProposalAudio(id string) *commandError {
	return &commandError{
		Code: "STALE_AUDIO_SOURCE", Subject: id, Message: "The frozen proposal audio is unavailable or damaged.",
		Hint: "Restore the retained proposal audio from a project backup or save a fresh comparison.",
	}
}
