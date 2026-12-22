package project

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	ErrImpactCue      = errors.New("impact requires a dialogue cue")
	ErrImpactText     = errors.New("invalid impact text")
	ErrImpactStrategy = errors.New("unknown production strategy")
)

type ImpactEdit struct {
	Field, Target, Cue, Value string
}

type ImpactSummary struct {
	ChangedFields     []string          `json:"changed_fields"`
	AffectedScenes    []string          `json:"affected_scenes"`
	Recordings        []ImpactRecording `json:"recordings"`
	StaleDecisions    []string          `json:"stale_decisions"`
	RetainedApprovals []string          `json:"retained_approvals"`
	Listening         []ImpactJob       `json:"listening"`
}

type ImpactJob struct {
	Scene string `json:"scene"`
	Job   string `json:"job,omitempty"`
}

type ImpactRecording struct {
	ImpactJob
	Take            string `json:"take,omitempty"`
	Dependency      string `json:"dependency"`
	RequestIdentity string `json:"request_identity,omitempty"`
}

func emptyImpact() ImpactSummary {
	return ImpactSummary{
		ChangedFields: []string{}, AffectedScenes: []string{}, Recordings: []ImpactRecording{},
		StaleDecisions: []string{}, RetainedApprovals: []string{}, Listening: []ImpactJob{},
	}
}

type impactProposal struct {
	field    string
	scene    *Scene
	voice    *Voice
	strategy string
	readings readingMatcher
}

func (p *Project) PreviewImpact(edit ImpactEdit) (Identity, ImpactSummary, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, ImpactSummary{}, err
	}
	proposal, err := tx.proposeImpact(edit)
	if err != nil {
		return identity, ImpactSummary{}, err
	}
	if proposal.field == "" {
		return identity, emptyImpact(), nil
	}
	ids, err := proposal.sceneIDs(tx)
	if err != nil {
		return identity, ImpactSummary{}, err
	}
	summary, err := p.compareImpact(tx, proposal, ids)
	return identity, summary, err
}

func (c *catalogTx) proposeImpact(edit ImpactEdit) (impactProposal, error) {
	proposal := impactProposal{field: edit.Field}
	switch edit.Field {
	case "text":
		id := strings.TrimPrefix(edit.Target, ScenePrefix)
		if !catalogID.MatchString(id) {
			return impactProposal{}, invalidSceneID(edit.Target)
		}
		stored, err := c.scene(id)
		if err != nil {
			return impactProposal{}, err
		}
		if stored.retired {
			return impactProposal{}, sceneProblem(ErrSceneRetired, stored.Ref, "restore the scene before editing it")
		}
		scene, err := stored.document()
		if err != nil {
			return impactProposal{}, err
		}
		i := slices.IndexFunc(scene.Cues, func(cue Cue) bool { return cue.ID == edit.Cue })
		if i < 0 || scene.Cues[i].Kind != "dialogue" {
			return impactProposal{}, sceneProblem(ErrImpactCue, edit.Cue, "choose a dialogue cue in "+scene.Ref)
		}
		if !utf8.ValidString(edit.Value) || !scene.Draft && strings.TrimSpace(edit.Value) == "" {
			return impactProposal{}, sceneProblem(ErrImpactText, edit.Cue, "supply UTF-8 dialogue with nonblank text for a ready scene")
		}
		if edit.Value == scene.Cues[i].Text {
			return impactProposal{}, nil
		}
		scene.Cues[i].Text = edit.Value
		proposal.scene = &scene
	case "direction":
		id := strings.TrimPrefix(edit.Target, VoicePrefix)
		voice, err := c.requireVoice(id)
		if err != nil {
			return impactProposal{}, sceneProblem(err, edit.Target, "choose an imported voice card")
		}
		if !utf8.ValidString(edit.Value) || strings.TrimSpace(edit.Value) == "" {
			return impactProposal{}, sceneProblem(ErrImpactText, voice.Ref, "supply nonblank UTF-8 direction")
		}
		if edit.Value == voice.Direction {
			return impactProposal{}, nil
		}
		voice.Direction = edit.Value
		proposal.voice = &voice
	case "bible":
		brief, err := c.brief("")
		if err != nil {
			return impactProposal{}, err
		}
		if !validBriefText(edit.Value) {
			return impactProposal{}, sceneProblem(ErrInvalidBrief, briefRef, "supply nonblank UTF-8 Markdown without NUL bytes")
		}
		if edit.Value == brief.Text {
			return impactProposal{}, nil
		}
	case "strategy":
		if !validStrategy(edit.Value) {
			return impactProposal{}, sceneProblem(ErrImpactStrategy, edit.Value, "choose integrated-scene@1 or layered-scene@1")
		}
		if c != nil {
			strategy, _, err := c.recordingState()
			if err != nil {
				return impactProposal{}, err
			}
			if strategy == "" {
				interview, err := c.interview()
				if err != nil {
					return impactProposal{}, err
				}
				strategy = interview.Answers["strategy"]
			}
			if edit.Value == strategy {
				return impactProposal{}, nil
			}
		}
		proposal.strategy = edit.Value
	}
	return proposal, nil
}

func (proposal impactProposal) sceneIDs(tx *catalogTx) ([]string, error) {
	if proposal.scene != nil {
		return []string{strings.TrimPrefix(proposal.scene.Ref, ScenePrefix)}, nil
	}
	if tx == nil {
		return nil, nil
	}
	scenes, err := tx.activeSceneDocuments(true)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, scene := range scenes {
		if proposal.voice != nil {
			voice := strings.TrimPrefix(proposal.voice.Ref, VoicePrefix)
			if !slices.ContainsFunc(scene.Cues, func(cue Cue) bool { return cue.Kind == "dialogue" && cue.Voice == voice }) {
				continue
			}
		}
		ids = append(ids, strings.TrimPrefix(scene.Ref, ScenePrefix))
	}
	return ids, nil
}

// Compare the same snapshot with and without the proposal. Staged content lives
// in the proposed view, and both views use the committed selections and ledger.
func (p *Project) compareImpact(tx *catalogTx, proposal impactProposal, ids []string) (ImpactSummary, error) {
	summary := emptyImpact()
	summary.ChangedFields = append(summary.ChangedFields, proposal.field)
	before, err := p.approvalView(tx)
	if err != nil {
		return summary, err
	}
	after := *before
	after.scenes = make(map[string]approvalScene)
	after.statuses = make(map[string]ApprovalStatus)
	if proposal.readings != nil {
		after.readings = proposal.readings
	}
	if proposal.strategy != "" {
		after.strategy = proposal.strategy
	}
	var targets []string
	if proposal.voice != nil {
		after.voiceEdits = map[string]Voice{strings.TrimPrefix(proposal.voice.Ref, VoicePrefix): *proposal.voice}
		targets = append(targets, proposal.voice.Ref)
	}
	for _, id := range ids {
		original, err := before.scene(id)
		if err != nil {
			return summary, err
		}
		doc := original.Scene
		if proposal.scene != nil && proposal.scene.Ref == doc.Ref {
			doc = *proposal.scene
		}
		proposed := after.describeScene(doc, original.revision)
		after.scenes[id] = proposed
		summary.AffectedScenes = append(summary.AffectedScenes, doc.Ref)
		if err := summary.compareRecordings(before, &after, id, original, proposed, proposal); err != nil {
			return summary, err
		}
	}
	err = summary.compareDecisions(before, &after, ids, targets)
	return summary, err
}

func (s *ImpactSummary) compareRecordings(before, after *approvalView, id string, original, proposed approvalScene, edit impactProposal) error {
	if edit.field == "bible" {
		s.Listening = append(s.Listening, ImpactJob{Scene: original.Ref})
	}
	jobs := slices.Clone(original.jobs)
	for _, job := range proposed.jobs {
		if !slices.Contains(jobs, job) {
			jobs = append(jobs, job)
		}
	}
	for _, job := range jobs {
		selected := before.selections[id][job]
		if original.Draft && selected == "" {
			continue
		}
		entry := ImpactRecording{ImpactJob: ImpactJob{Scene: original.Ref, Job: job}, Dependency: "unchanged"}
		stillNeeded := slices.Contains(proposed.jobs, job)
		switch {
		case !slices.Contains(original.jobs, job):
			entry.Dependency = "added"
		case !stillNeeded || before.strategy != after.strategy || job == performanceJob && edit.voice != nil:
			entry.Dependency = "changed"
		default:
			oldScript, oldSpeech := original.recordingScript(job, before.strategy)
			newScript, newSpeech := proposed.recordingScript(job, after.strategy)
			if fingerprint(oldScript, oldSpeech) != fingerprint(newScript, newSpeech) {
				entry.Dependency = "changed"
			}
		}
		needsListening := entry.Dependency != "unchanged"
		if selected != "" {
			take, err := before.tx.take(selected)
			if err != nil {
				return err
			}
			entry.Take = take.Ref
			if take.Origin == "imported" {
				entry.RequestIdentity = "unassessed"
			}
			if !needsListening && edit.field != "bible" {
				coverage, err := before.tx.takeCoverage(take)
				if err != nil {
					return err
				}
				needsListening = coverage.Uncovered != nil
			}
		}
		s.Recordings = append(s.Recordings, entry)
		if stillNeeded && needsListening {
			s.Listening = append(s.Listening, entry.ImpactJob)
		}
	}
	return nil
}

func (s *ImpactSummary) compareDecisions(before, after *approvalView, ids, targets []string) error {
	tx := before.tx
	if tx == nil || !tx.hasDecisions {
		return nil
	}
	retainedScope := make(map[string]bool)
	for _, id := range ids {
		scoped, err := before.sceneTargets(id)
		if err != nil {
			return err
		}
		for _, target := range scoped {
			retainedScope[target] = true
		}
		targets = append(targets, scoped...)
		// Alternate take verdicts can also lose coverage when their job changes.
		targets, err = tx.appendTakeDecisionTargets(id, targets)
		if err != nil {
			return err
		}
	}
	statuses, err := before.statusesFor(targets)
	if err != nil {
		return err
	}
	for _, current := range statuses {
		if current.State != ApprovalApproved && current.State != ApprovalRevisionRequested {
			continue
		}
		proposed, err := after.status(current.Target)
		if err != nil {
			return err
		}
		switch {
		case proposed.State == ApprovalStale:
			s.StaleDecisions = append(s.StaleDecisions, current.Target)
		case proposed.State == ApprovalApproved && retainedScope[current.Target]:
			s.RetainedApprovals = append(s.RetainedApprovals, current.Target)
		}
	}
	return nil
}

func (c *catalogTx) appendTakeDecisionTargets(scene string, targets []string) ([]string, error) {
	if !c.hasRecordings {
		return targets, nil
	}
	rows, err := c.Query(`SELECT t.id FROM recording_takes AS t WHERE t.scene_id = ? AND EXISTS (
		SELECT 1 FROM review_decisions WHERE target = 'take:' || t.id AND action <> 'note'
	) ORDER BY t.rowid`, scene)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		targets = append(targets, TakePrefix+id)
	}
	return targets, rows.Err()
}
