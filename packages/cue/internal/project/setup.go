package project

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const openingID = "01"

var (
	ErrSetupIncomplete = errors.New("production setup is incomplete")
	ErrBriefMissing    = errors.New("no frozen brief")
)

type Production struct {
	Identity
	Sources            []SourceSummary
	Scenes             []SceneStatus
	RetiredScenes      []SceneStatus
	Voices             []VoiceSummary
	Interview          Interview
	HasBrief           bool
	Approvals          []ApprovalStatus
	RevisionRequest    string
	OpenIssues         []Issue
	SelectedIssues     []Issue
	IssueOutcomes      []IssueOutcome
	PendingChoices     []ProposalSummary
	ObsoleteChoices    bool
	Delivery           *DeliveryHandoff
	DeliveryDiagnostic error
	DeliveryReview     []ReviewCoverage
	ReusableRecordings []Performance
	Strategies         []StrategySummary
	Budget             SpendBudget
	SpendAttempts      []SpendAttempt
}

func (p Production) FirstSource() string {
	if len(p.Sources) == 0 {
		return ""
	}
	return p.Sources[0].Ref
}

type Brief struct {
	BriefRevision string `json:"brief_revision"`
	Text          string `json:"text"`
}

type ProductionView int

const (
	ProductionPreview ProductionView = iota
	ProductionStatus
	ProductionResume
)

func (p *Project) Production(mode ProductionView) (Production, error) {
	return p.production(mode, time.Time{})
}

func (p *Project) Resume(now time.Time) (Production, error) {
	return p.production(ProductionResume, now)
}

func (p *Project) production(mode ProductionView, now time.Time) (Production, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Production{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	state, err := tx.production(p.initial)
	if err != nil || mode == ProductionPreview {
		return state, err
	}
	if tx == nil {
		if mode == ProductionStatus {
			state.Approvals = []ApprovalStatus{}
		}
		return state, nil
	}
	if mode == ProductionResume && !state.HasBrief && state.FirstSource() != "" {
		remaining := state.Interview.Remaining(state.FirstSource())
		if len(remaining) > 0 && remaining[0].Field == "strategy" {
			state.Strategies, err = tx.strategies()
			if err != nil {
				return state, err
			}
		}
	}
	if err := p.resumeIssues(tx, &state, mode, now); err != nil {
		return state, err
	}
	if mode == ProductionResume {
		proposals, err := p.proposalsAt(tx, state.Identity, "", now)
		if err != nil {
			return state, err
		}
		for _, proposal := range proposals {
			if !proposal.hasActiveScenes(state.Scenes) {
				continue
			}
			if proposal.Applicability == "applicable" {
				state.PendingChoices = append(state.PendingChoices, proposal.ProposalSummary)
			} else if !state.ObsoleteChoices {
				selected, err := tx.selectedProposal(state.Project, proposal.ComparisonID)
				if err != nil {
					return state, err
				}
				state.ObsoleteChoices = selected == ""
			}
		}
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return state, err
	}
	if state.Budget, err = tx.spendBudget(); err != nil {
		return state, err
	}
	if state.SpendAttempts, err = tx.spendAttempts(); err != nil {
		return state, err
	}
	if mode == ProductionResume {
		state.RevisionRequest, err = view.firstRevisionRequest()
		if err != nil {
			return state, err
		}
		if err := p.resumeRecordingRecovery(tx, &state); err != nil {
			return state, err
		}
		for i := range state.Scenes {
			if err := p.checkSceneReviewMedia(tx, &state.Scenes[i]); err != nil {
				return state, err
			}
		}
	}
	state.Approvals, err = view.projectStatuses(state)
	if err == nil {
		err = p.loadDeliveryHandoff(tx, &state)
	}
	return state, err
}

func (c *catalogTx) production(initial Identity) (Production, error) {
	if c == nil {
		return Production{
			Identity: initial, Sources: []SourceSummary{}, Voices: []VoiceSummary{},
			Scenes: []SceneStatus{}, RetiredScenes: []SceneStatus{},
		}, nil
	}
	var state Production
	var err error
	if state.Identity, err = c.identity(initial); err != nil {
		return Production{}, err
	}
	if state.Sources, err = c.sources(); err != nil {
		return Production{}, err
	}
	if state.Interview, err = c.interview(); err != nil {
		return Production{}, err
	}
	if state.Scenes, state.RetiredScenes, err = c.scenes(); err != nil {
		return Production{}, err
	}
	if c.versioned {
		if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM brief WHERE id = 1)`).Scan(&state.HasBrief); err != nil {
			return Production{}, err
		}
	}
	state.Voices, err = c.voices()
	return state, err
}

func (p Production) Bible() string {
	var text strings.Builder
	text.WriteString("# Production bible\n\n## Source\n\n")
	if source := p.FirstSource(); source != "" {
		fmt.Fprintf(&text, "`%s`\n", source)
	} else {
		text.WriteString("Awaiting a story import.\n")
	}
	for _, field := range interviewFields {
		value := p.Interview.Answers[field.key]
		if value == "" {
			value = "*Awaiting producer answer.*"
		}
		fmt.Fprintf(&text, "\n## %s\n\n%s\n", field.label, value)
	}
	return text.String()
}

func (p *Project) Setup() (Identity, error) {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, err
	}
	missingSource := fmt.Errorf("%w: import a story first", ErrSetupIncomplete)
	if tx == nil {
		return Identity{}, missingSource
	}
	defer tx.close()
	state, err := tx.production(p.initial)
	if err != nil {
		return Identity{}, err
	}
	if state.HasBrief {
		return state.Identity, nil
	}
	ref := state.FirstSource()
	if ref == "" {
		return Identity{}, missingSource
	}
	if remaining := state.Interview.Remaining(ref); len(remaining) > 0 {
		keys := make([]string, 0, len(remaining))
		for _, question := range remaining {
			keys = append(keys, question.Field)
		}
		return Identity{}, fmt.Errorf("%w: answer %s", ErrSetupIncomplete, strings.Join(keys, ", "))
	}
	if _, err := tx.strategy(state.Interview.Answers["strategy"]); err != nil {
		return Identity{}, err
	}
	if err := tx.recordRevision(&state.Identity, nil); err != nil {
		return Identity{}, err
	}
	if _, err := tx.Exec(`INSERT INTO brief (id, revision, body) VALUES (1, ?, ?)`,
		state.Revision, state.Bible()); err != nil {
		return Identity{}, err
	}
	if err := tx.ensureSceneBook(); err != nil {
		return Identity{}, err
	}
	if _, err := tx.scene(openingID); errors.Is(err, ErrSceneMissing) {
		if err := tx.appendScene(openingID, state.Revision, ref, true, nil); err != nil {
			return Identity{}, err
		}
	} else if err != nil {
		return Identity{}, err
	}
	return state.Identity, tx.Commit()
}
