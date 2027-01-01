package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type scriptIssueEvidence struct {
	Source  PlaybackSource
	Mix     *scriptMixRecord
	Program *ScriptProgram
	Window  ReviewSpan
}

type ScriptIssueReport struct {
	ID, Expected, Observed, Recommendation, Supersedes string
	StartMS, EndMS                                     int64
	Remedies                                           []IssueRemedy
	Significant                                        []string
}

var remedyTradeoffs = map[string]IssueTradeoff{
	"edit":       {"Targets the reported passage", "Preserves the surrounding reading", "Check joins and treatment", "Local editing"},
	"regenerate": {"Offers a new reading", "May differ from adjacent takes", "The new reading may lose the existing delivery", "Additional spending"},
	"accept":     {"Keeps the reported feature", "Preserves the existing sound", "The feature may still distract", "No additional spending"},
}

func (r *ChangeRun) FileScriptIssue(scene string, audio ScriptAudio, report ScriptIssueReport) (Issue, error) {
	target := IssuePrefix + report.ID
	source := audio.Playback
	if !catalogID.MatchString(report.ID) || !issueText(report.Expected, report.Observed) {
		return Issue{}, sceneProblem(ErrInvalidIssue, target, "supply an issue ID, expectation and observation")
	}
	if (source.Scene != ScenePrefix+scene || (source.Stage != RawReviewStage && source.Stage != EditReviewStage && audio.sceneMix == nil)) && (source.Stage != ProgramReviewStage || audio.scriptProgram == nil) {
		return Issue{}, sceneProblem(ErrInvalidIssue, target, "cite retained audio from "+ScenePrefix+scene)
	}
	from, to, ok := workingIssueRange(report.StartMS, report.EndMS, audio.Value.Frames())
	if !ok {
		return Issue{}, sceneProblem(ErrIssueRange, target, "choose a nonempty range inside the cited audio")
	}
	remedies := report.Remedies
	if remedies == nil {
		remedies = []IssueRemedy{{Action: "edit"}, {Action: "regenerate"}, {Action: "accept"}}
	}
	seen := make(map[string]bool)
	comparison := make(map[string]IssueTradeoff)
	for i, remedy := range remedies {
		tradeoff, allowed := remedyTradeoffs[remedy.Action]
		if seen[remedy.Action] || !allowed {
			return Issue{}, sceneProblem(ErrIssueRemedy, target, "offer each of edit, regenerate or accept at most once")
		}
		seen[remedy.Action] = true
		remedy.AdditionalSpend = remedy.Action == "regenerate"
		remedy.Significant = slices.Contains(report.Significant, remedy.Action)
		if remedy.Rationale == "" {
			remedy.Rationale = tradeoff.Quality
		}
		remedies[i], comparison[remedy.Action] = remedy, tradeoff
	}
	for _, name := range report.Significant {
		if !seen[name] {
			return Issue{}, sceneProblem(ErrIssueRemedy, target, "significant must name an offered remedy")
		}
	}
	if len(remedies) == 0 {
		return Issue{}, sceneProblem(ErrIssueRemedy, target, "offer at least one remedy")
	}
	if report.Recommendation == "" {
		report.Recommendation = remedies[0].Action
	}
	if !seen[report.Recommendation] {
		return Issue{}, sceneProblem(ErrIssueRemedy, target, "recommend an offered remedy")
	}
	if report.Supersedes != "" {
		if err := r.observe(IssuePrefix + report.Supersedes); err != nil {
			return Issue{}, err
		}
	}
	window := ReviewSpan{audio.PlaybackOffset + from, audio.PlaybackOffset + to}
	evidence := &scriptIssueEvidence{Source: source, Mix: audio.sceneMix, Window: window}
	if evidence.Mix != nil {
		source = evidence.Mix.source()
		source.Stage, source.Ref, source.Revision = MixReviewStage, "mix-evidence:"+source.Digest, ""
		source.Scene = ScenePrefix + scene
		evidence.Source = source
	}
	if audio.scriptProgram != nil && source.Stage == ProgramReviewStage {
		if _, err := audio.scriptProgram.Scene(scene); err != nil {
			return Issue{}, err
		}
		evidence.Program = audio.scriptProgram
		source.Scene = ScenePrefix + scene
		evidence.Source = source
	}
	input := issueInput{ID: report.ID, Ref: source.Ref, AudioSHA256: source.Digest, Stage: source.Stage,
		StartMS: report.StartMS, EndMS: report.EndMS, Expected: report.Expected, Observed: report.Observed,
		Evidence: report.Observed, Remedies: remedies, Recommendation: report.Recommendation, Tradeoffs: comparison,
		Supersedes: report.Supersedes, ScriptEvidence: evidence}
	if _, err := r.Scene(scene, false, true); err != nil {
		return Issue{}, err
	}
	if err := r.observe(target); err != nil {
		return Issue{}, err
	}
	return r.work.fileIssue(ScenePrefix+scene, input)
}

func workingIssueRange(start, end, frameCount int64) (int64, int64, bool) {
	if start < 0 || end <= start || end > media.DurationMS(frameCount, mix.WorkingRate) {
		return 0, 0, false
	}
	from, to := start*mixFramesPerMS, min(end*mixFramesPerMS, frameCount)
	return from, to, from < to
}

func (r *ChangeRun) Issue(id string, base bool) (Issue, error) {
	if err := r.observe(IssuePrefix + id); err != nil {
		return Issue{}, err
	}
	return r.view(base).requireIssue(id)
}

func (r *ChangeRun) Issues(base bool) ([]Issue, error) {
	if err := r.observe("issues"); err != nil {
		return nil, err
	}
	issues, err := r.base.tx.issues("", false)
	if err != nil || base {
		return issues, err
	}
	return overlayIssues(issues, r.work.edits.issueChanges, r.work.edits.issues), nil
}

func overlayIssues(issues []Issue, staged []issueChange, current map[string]Issue) []Issue {
	for i, issue := range issues {
		if update, ok := current[issue.ID]; ok {
			issues[i] = update
		}
	}
	for _, event := range staged {
		if event.Report != nil {
			issues = append(issues, current[event.ID])
		}
	}
	return issues
}

func (r *ChangeRun) ChooseIssue(id, remedy, reason string) (Issue, error) {
	issue, err := r.Issue(id, false)
	if err != nil {
		return Issue{}, err
	}
	return r.work.ResolveIssue(id, issue.IssueVersion, remedy, reason)
}

func (r *ChangeRun) CheckIssue(id string, check IssueVerification) (Issue, error) {
	issue, err := r.Issue(id, false)
	if err != nil {
		return Issue{}, err
	}
	if staged, err := r.sceneAudioStaged(strings.TrimPrefix(issue.Scene, ScenePrefix)); err != nil {
		return Issue{}, err
	} else if staged && (issue.Resolution == nil || issue.Resolution.Action != "accept" || issue.Result != nil) {
		return Issue{}, sceneProblem(ErrVerificationResult, IssuePrefix+id, "apply the audio change before verifying its result")
	}
	return r.work.VerifyIssue(id, issue.IssueVersion, check)
}

func (r *ChangeRun) IssuePolicy() (string, error) {
	if err := r.observe(decisionReadPrefix + policyTarget); err != nil {
		return "", err
	}
	policy, err := r.base.EditorialPolicy()
	return policy.Policy, err
}

func (r *ChangeRun) IssueAudio(issue Issue, base bool, options mix.ReadOptions) (ScriptAudio, error) {
	evidence := issue.ScriptEvidence
	if evidence == nil {
		return ScriptAudio{}, sceneProblem(ErrReviewSource, IssuePrefix+issue.ID, "file a report with retained script audio")
	}
	var audio ScriptAudio
	var err error
	switch issue.Stage {
	case ProgramReviewStage:
		if evidence.Program == nil {
			return ScriptAudio{}, ErrReviewSource
		}
		audio, err = r.RenderProgram(*evidence.Program, true)
	case RawReviewStage:
		var take Take
		take, err = r.Take(issue.Ref, base)
		if err == nil {
			audio, err = r.TakeAudio(take, base)
		}
	case EditReviewStage:
		audio, err = r.SceneEditAudio(strings.TrimPrefix(issue.Ref, EditPrefix), evidence.Source.Revision, base)
	case MixReviewStage:
		record := *evidence.Mix
		record.Scene = strings.TrimPrefix(issue.Scene, ScenePrefix)
		audio, err = record.openWithOptions(r.mixAudioOpener(base), options)
	}
	if err != nil {
		return ScriptAudio{}, err
	}
	from, to := evidence.Window.StartFrame, evidence.Window.EndFrame
	clip, err := audio.Value.Clip(from, to)
	if err != nil {
		return ScriptAudio{}, err
	}
	audio.Playback = evidence.Source
	result := audio.ClipForPlayback(clip, from, to)
	result.issueID = issue.ID
	return result, nil
}

func (p *Project) verifyScriptIssueEvidence(tx *catalogTx, scene string, input issueInput) error {
	evidence := input.ScriptEvidence
	if evidence.Source.Scene != scene {
		return sceneProblem(ErrReviewSource, IssuePrefix+input.ID, "restore the exact audio or file a new report")
	}
	switch input.Stage {
	case ProgramReviewStage:
		if evidence.Program == nil || evidence.Program.source().Digest != input.AudioSHA256 {
			return ErrReviewSource
		}
		return verifyIssueProgram(tx, p, *evidence.Program)
	case RawReviewStage:
		take, err := tx.requireTake(input.Ref)
		if err != nil {
			return err
		}
		asset := assetForTake(take)
		if asset.Digest != input.AudioSHA256 {
			return ErrReviewSource
		}
		return asset.verify(p)
	case EditReviewStage:
		record, err := tx.scriptEdit(strings.TrimPrefix(input.Ref, EditPrefix), evidence.Source.Revision)
		if err != nil {
			return err
		}
		if record.Digest != input.AudioSHA256 {
			return ErrReviewSource
		}
		return verifyIssueRecipe(tx, p, record.Recipe)
	case MixReviewStage:
		if evidence.Mix == nil {
			return ErrReviewSource
		}
		return verifyIssueMix(tx, p, *evidence.Mix)
	default:
		return ErrReviewSource
	}
}

func verifyIssueRecipe(tx *catalogTx, p *Project, recipe savedRecipe) error {
	var assets []audioAsset
	for _, node := range recipe {
		if node.Asset != nil {
			assets = append(assets, *node.Asset)
		}
	}
	return verifyAudioAssets(tx.ctx, p, assets, make(map[string]bool))
}

func verifyIssueMix(tx *catalogTx, p *Project, record scriptMixRecord) error {
	var assets []audioAsset
	record.visitAssets(func(asset audioAsset) { assets = append(assets, asset) })
	return verifyAudioAssets(tx.ctx, p, assets, make(map[string]bool))
}

type IssueGuidance struct {
	Issue
	Choices    []IssueChoiceGuidance `json:"choices"`
	History    []IssueEvent          `json:"history"`
	CheckRange *PlaybackRange        `json:"check_range,omitempty"`
	State      string                `json:"state"`
}

type IssueChoiceGuidance struct {
	Remedy string   `json:"remedy"`
	Actor  string   `json:"actor"`
	Script string   `json:"script,omitempty"`
	Args   []string `json:"args,omitempty"`
}

func (out IssueGuidance) MarshalJSON() ([]byte, error) {
	type summary IssueGuidance
	out.Issue.ScriptEvidence = nil
	return json.Marshal(summary(out))
}

func (issue Issue) Guidance(policy string) IssueGuidance {
	out := IssueGuidance{Issue: issue, History: issue.history, State: "open", Choices: []IssueChoiceGuidance{}}
	switch {
	case issue.SupersededBy != "":
		out.State = "superseded"
	case issue.Verification != nil:
		out.State = "closed"
	case issue.Resolution != nil:
		out.State = "chosen"
		if issue.Result != nil {
			out.State = "verify"
			window := playbackRange(issue.Result.Window.StartFrame, issue.Result.Window.EndFrame, mix.WorkingRate)
			out.CheckRange = &window
		} else if issue.Resolution.Action == "accept" {
			out.State = "verify"
			out.CheckRange = &PlaybackRange{StartMS: issue.StartMS, EndMS: issue.EndMS}
		}
	}
	if out.State == "open" {
		for _, remedy := range issue.Remedies {
			choice := IssueChoiceGuidance{Remedy: remedy.Action, Actor: "agent", Script: fmt.Sprintf("project.issue(%q).choose(%q, reason=\"TEXT\")", issue.ID, remedy.Action)}
			if remedy.RequiresProducer(policy) {
				choice.Actor, choice.Script = "producer", ""
				choice.Args = []string{"attest", "decision", IssuePrefix + issue.ID, remedy.Action, "--reason", "TEXT"}
			}
			out.Choices = append(out.Choices, choice)
		}
	}
	return out
}

func (v *Inspection) NextIssue() (IssueGuidance, bool, error) {
	items, err := v.tx.issues("", true)
	if err != nil {
		return IssueGuidance{}, false, err
	}
	var selected *Issue
	for i := range items {
		issue := &items[i]
		if issue.Verification != nil || issue.SupersededBy != "" {
			continue
		}
		if selected == nil {
			selected = issue
		}
		if issue.Resolution == nil {
			selected = issue
			break
		}
	}
	if selected == nil {
		return IssueGuidance{}, false, nil
	}
	policy, err := v.EditorialPolicy()
	if err != nil {
		return IssueGuidance{}, false, err
	}
	if err := v.project.verifyIssueEvidence(v.tx, selected.Scene, selected.issueInput); err != nil {
		selected.UnavailableEvidence = selected.Ref
	}
	return selected.Guidance(policy.Policy), true, nil
}

func (p *Project) attestScriptIssue(tx *catalogTx, identity Identity, target, action, reason, reviewed string, now time.Time) (DecisionEvent, error) {
	issue, err := tx.requireIssue(strings.TrimPrefix(target, IssuePrefix))
	if err != nil {
		return DecisionEvent{}, err
	}
	if reviewed != "" {
		if err := tx.checkReviewedDecision(p.initial.Revision, reviewed, target); err != nil {
			return DecisionEvent{}, err
		}
	}
	resolution, err := newIssueResolution(action, issue.IssueVersion, "producer", reason)
	if err != nil {
		return DecisionEvent{}, err
	}
	interview, err := tx.interview()
	if err != nil {
		return DecisionEvent{}, err
	}
	resolution, err = p.prepareIssueResolution(tx, issue, resolution, interview.Policy().Policy)
	if err != nil {
		return DecisionEvent{}, err
	}
	if err := p.saveIssueChoice(tx, &issue, newIssueVersion(), resolution); err != nil {
		return DecisionEvent{}, err
	}
	if err := tx.recordIssueDecisionRevision(target, identity.Revision); err != nil {
		return DecisionEvent{}, err
	}
	return DecisionEvent{Target: target, Action: action, Actor: "producer", AttributionSource: "agent_reported", Reason: reason, Revision: identity.Revision, RecordedAt: now.UnixMilli()}, nil
}

func (c *catalogTx) issueVersion(id string) (string, error) {
	issue, err := c.requireIssue(id)
	if errors.Is(err, ErrIssueMissing) {
		return "", nil
	}
	return issue.IssueVersion, err
}

func verifyIssueProgram(tx *catalogTx, p *Project, program ScriptProgram) error {
	var assets []audioAsset
	for _, scene := range program.Scenes {
		scene.Mix.visitAssets(func(asset audioAsset) { assets = append(assets, asset) })
	}
	for _, placement := range program.Placements {
		for _, node := range placement.Input {
			if node.Asset != nil {
				assets = append(assets, *node.Asset)
			}
		}
	}
	return verifyAudioAssets(tx.ctx, p, assets, make(map[string]bool))
}
