package project

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	ErrImpactCue  = errors.New("impact requires a dialogue cue")
	ErrImpactText = errors.New("invalid impact text")
)

type ImpactEdit struct {
	Field, Target, Cue, Value string
}

type ImpactSummary struct {
	Deliveries                 []DeliveryImpact              `json:"deliveries,omitempty"`
	UnusedEdits                []UnusedEdit                  `json:"unused_edits,omitempty"`
	TakeSelections             []takeSelection               `json:"take_selections,omitempty"`
	UnresolvedProgramOverrides []unresolvedProgramOverride   `json:"unresolved_program_overrides,omitempty"`
	ChangedFields              []string                      `json:"changed_fields"`
	AffectedScenes             []string                      `json:"affected_scenes"`
	SpokenChanges              []GlossaryChange              `json:"spoken_changes,omitempty"`
	CaseVariants               map[string][]GlossarySpelling `json:"case_variants,omitempty"`
	AffectedVoices             []string                      `json:"affected_voices,omitempty"`
	AddedScenes                []string                      `json:"added_scenes,omitempty"`
	AddedVoices                []string                      `json:"added_voices,omitempty"`
	AddedSounds                []string                      `json:"added_sounds,omitempty"`
	ReusableRequests           []ImpactJob                   `json:"reusable_requests,omitempty"`
	Recordings                 []ImpactRecording             `json:"recordings,omitempty"`
	MissingBindings            []StrategyBinding             `json:"missing_bindings,omitempty"`
	StaleDecisions             []string                      `json:"stale_decisions,omitempty"`
	RetainedApprovals          []string                      `json:"retained_approvals,omitempty"`
	Listening                  []ImpactJob                   `json:"listening,omitempty"`
	MixWarnings                []UnresolvedPlacement         `json:"mix_warnings,omitempty"`
	UnresolvedPlacements       []UnresolvedPlacement         `json:"unresolved_placements,omitempty"`
	UnresolvedEnvelopes        []UnresolvedEnvelope          `json:"unresolved_envelopes,omitempty"`
	UnresolvedGaps             []UnresolvedGap               `json:"unresolved_gaps,omitempty"`
	UncoveredAudio             []ImpactAudioRange            `json:"uncovered_audio,omitempty"`
}

type ImpactAudioRange struct {
	Scene string `json:"scene"`
	PlaybackRange
}

type StrategyBinding struct {
	ImpactJob
	Voice string `json:"voice"`
	Field string `json:"field"`
}

type ImpactJob struct {
	Scene string `json:"scene"`
	Job   string `json:"job,omitempty"`
}

type ImpactRecording struct {
	ImpactJob
	Take                string `json:"take,omitempty"`
	Dependency          string `json:"dependency"`
	RequestIdentity     string `json:"request_identity,omitempty"`
	BeforeRequestDigest string `json:"before_request_digest,omitempty"`
	AfterRequestDigest  string `json:"after_request_digest,omitempty"`
}

func EmptyImpact() ImpactSummary {
	return ImpactSummary{
		ChangedFields: []string{}, AffectedScenes: []string{}, Recordings: []ImpactRecording{},
		StaleDecisions: []string{}, RetainedApprovals: []string{}, Listening: []ImpactJob{}, MissingBindings: []StrategyBinding{},
	}
}

type impactProposal struct {
	performance map[string]stagedPerformance
	placements  map[string]stagedPlacements
	fields      []string
	scenes      map[string]InspectionScene
	voices      map[string]Voice
	strategy    string
	definition  *Strategy
	readings    readingMatcher
	generation  *generationChange
	compile     CompileOptions
	newScenes   []string
	newVoices   []string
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
	summary := EmptyImpact()
	if len(proposal.fields) != 0 {
		ids, err := proposal.sceneIDs(tx)
		if err != nil {
			return identity, ImpactSummary{}, err
		}
		summary, err = p.compareImpact(tx, proposal, ids)
		if err != nil {
			return identity, ImpactSummary{}, err
		}
	}
	view := Inspection{Identity: identity, tx: tx, project: p}
	if len(proposal.scenes) != 0 || proposal.strategy != "" {
		view.edits = &workingEdits{scenes: proposal.scenes, strategy: proposal.strategy}
	}
	summary.UnresolvedPlacements, err = view.UnresolvedPlacements()
	return identity, summary, err
}

func (c *catalogTx) proposeImpact(edit ImpactEdit) (impactProposal, error) {
	proposal := impactProposal{fields: []string{edit.Field}}
	switch edit.Field {
	case "":
		return impactProposal{}, nil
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
		scene, err := stored.inspectionScene()
		if err != nil {
			return impactProposal{}, err
		}
		i, err := dialogueIndex(scene.Scene, edit.Cue)
		if err != nil {
			return impactProposal{}, err
		}
		if err := validateDialogueText(scene.Scene, edit.Cue, edit.Value); err != nil {
			return impactProposal{}, err
		}
		if edit.Value == scene.Cues[i].Text {
			return impactProposal{}, nil
		}
		scene.Cues[i].Text = edit.Value
		proposal.scenes = map[string]InspectionScene{id: scene}
	case "direction":
		id := strings.TrimPrefix(edit.Target, VoicePrefix)
		voice, err := c.requireVoice(id)
		if err != nil {
			return impactProposal{}, sceneProblem(err, edit.Target, "choose an imported voice card")
		}
		if err := validateDirection(voice, edit.Value); err != nil {
			return impactProposal{}, err
		}
		if edit.Value == voice.Direction {
			return impactProposal{}, nil
		}
		voice.Direction = edit.Value
		proposal.voices = map[string]Voice{id: voice}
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
		strategy, err := c.strategy(edit.Value)
		if err != nil {
			return impactProposal{}, err
		}
		current, err := c.authoringStrategy()
		if err != nil {
			return impactProposal{}, err
		}
		if edit.Value == current {
			return impactProposal{}, nil
		}
		scenes, err := c.activeSceneDocuments(true)
		if err != nil {
			return impactProposal{}, err
		}
		for _, scene := range scenes {
			if err := validateSceneStrategy(scene, strategy); err != nil {
				return impactProposal{}, err
			}
		}
		proposal.strategy = edit.Value
	}
	return proposal, nil
}

func dialogueIndex(scene Scene, id string) (int, error) {
	i := slices.IndexFunc(scene.Cues, func(cue Cue) bool { return cue.ID == id && cue.Kind == "dialogue" })
	if i < 0 {
		return -1, sceneProblem(ErrImpactCue, id, "choose a dialogue cue in "+scene.Ref)
	}
	return i, nil
}

func validateDialogueText(scene Scene, cue, text string) error {
	if !utf8.ValidString(text) || !scene.Draft && strings.TrimSpace(text) == "" {
		return sceneProblem(ErrImpactText, cue, "supply UTF-8 dialogue with nonblank text for a ready scene")
	}
	return nil
}

func validateDirection(voice Voice, direction string) error {
	if !utf8.ValidString(direction) || strings.TrimSpace(direction) == "" {
		return sceneProblem(ErrImpactText, voice.Ref, "supply nonblank UTF-8 direction")
	}
	return nil
}

func (proposal impactProposal) changesVoice(scene Scene) bool {
	return slices.ContainsFunc(scene.Cues, func(cue Cue) bool {
		_, changed := proposal.voices[cue.Voice]
		return cue.Kind == "dialogue" && changed
	})
}

func (proposal impactProposal) affectsVoice(scene Scene) bool {
	return proposal.changesVoice(scene) || proposal.generation != nil && slices.ContainsFunc(scene.Cues, func(cue Cue) bool {
		return cue.Kind == "dialogue" && cue.Voice == proposal.generation.voice
	})
}

func (proposal impactProposal) sceneIDs(tx *catalogTx) ([]string, error) {
	allScenes := slices.Contains(proposal.fields, "bible") || proposal.strategy != ""
	voiceChanged := len(proposal.voices) != 0 || proposal.generation != nil
	if tx == nil || !allScenes && len(proposal.scenes) == 0 && !voiceChanged && len(proposal.performance) == 0 && len(proposal.placements) == 0 {
		return nil, nil
	}
	scenes, err := tx.orderedScenes(true, len(proposal.scenes) != 0)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, stored := range scenes {
		id := strings.TrimPrefix(stored.Ref, ScenePrefix)
		_, audioEdited := proposal.performance[id]
		_, placementsEdited := proposal.placements[id]
		if _, edited := proposal.scenes[id]; edited || audioEdited || placementsEdited || !stored.retired && allScenes {
			ids = append(ids, id)
		} else if !stored.retired && voiceChanged {
			scene, err := stored.document()
			if err != nil {
				return nil, err
			}
			if proposal.affectsVoice(scene) {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// Compare the same snapshot with and without the proposal. Staged content lives
// in the proposed view, and both views use the committed selections and ledger.
func (p *Project) compareImpact(tx *catalogTx, proposal impactProposal, ids []string) (ImpactSummary, error) {
	summary := EmptyImpact()
	summary.ChangedFields = append(summary.ChangedFields, proposal.fields...)
	before, err := p.approvalView(tx)
	if err != nil {
		return summary, err
	}
	after := before.withEdits(proposal.scenes, proposal.voices)
	after.performanceEdits = proposal.performance
	after.placementEdits = proposal.placements
	after.generation = proposal.generation
	if proposal.readings != nil {
		after.readings = proposal.readings
	}
	if proposal.strategy != "" {
		if proposal.definition != nil {
			after.strategy = *proposal.definition
		} else {
			after.strategy, err = tx.strategy(proposal.strategy)
			if err != nil {
				return summary, err
			}
		}
	}
	var targets []string
	if proposal.generation != nil {
		ref := VoicePrefix + proposal.generation.voice
		summary.AffectedVoices = append(summary.AffectedVoices, ref)
		targets = append(targets, ref)
	}
	for _, id := range slices.Sorted(maps.Keys(proposal.voices)) {
		if !slices.Contains(proposal.newVoices, id) {
			targets = append(targets, proposal.voices[id].Ref)
		}
	}
	for _, id := range proposal.newVoices {
		summary.AddedVoices = append(summary.AddedVoices, VoicePrefix+id)
	}
	reviewBible := slices.Contains(proposal.fields, "bible")
	compile := proposal.compile
	compile.references = make(map[string]bool)
	for _, id := range ids {
		original, err := before.scene(id)
		if err != nil {
			return summary, err
		}
		proposed, err := after.scene(id)
		if err != nil {
			return summary, err
		}
		summary.AffectedScenes = append(summary.AffectedScenes, proposed.Ref)
		if proposal.strategy != "" && !proposed.Retired {
			if err := summary.recordMissingBindings(after, proposed); err != nil {
				return summary, err
			}
		}
		if err := summary.compareRecordings(before, after, id, original, proposed, reviewBible, proposal.changesVoice(proposed.Scene), compile); err != nil {
			return summary, err
		}
		if _, edited := proposal.performance[id]; edited {
			job := ImpactJob{Scene: proposed.Ref, Job: performanceJob}
			if !slices.Contains(summary.Listening, job) {
				summary.Listening = append(summary.Listening, job)
			}
		}
		if _, edited := proposal.placements[id]; edited {
			job := ImpactJob{Scene: proposed.Ref}
			if !slices.Contains(summary.Listening, job) {
				summary.Listening = append(summary.Listening, job)
			}
		}
	}
	for _, id := range proposal.newScenes {
		ref := ScenePrefix + id
		summary.AddedScenes = append(summary.AddedScenes, ref)
		summary.AffectedScenes = append(summary.AffectedScenes, ref)
		if proposal.strategy != "" {
			scene, err := after.scene(id)
			if err != nil {
				return summary, err
			}
			if !scene.Retired {
				if err := summary.recordMissingBindings(after, scene); err != nil {
					return summary, err
				}
			}
		}
		if _, placed := proposal.placements[id]; placed {
			summary.Listening = append(summary.Listening, ImpactJob{Scene: ref})
		}
	}
	err = summary.compareDecisions(before, after, ids, targets)
	return summary, err
}

func (s *ImpactSummary) compareRecordings(before, after *approvalView, id string, original, proposed approvalScene, reviewBible, voiceChanged bool, compile CompileOptions) error {
	if reviewBible {
		s.Listening = append(s.Listening, ImpactJob{Scene: original.Ref})
	}
	jobs := slices.Clone(original.jobs)
	for _, job := range proposed.jobs {
		if !slices.Contains(jobs, job) {
			jobs = append(jobs, job)
		}
	}
	if after.generation != nil && after.strategy.Performance.Adapter != seedScene {
		return nil
	}
	generationChanged := after.generation != nil && after.generation.requestChanged
	oldRequests, err := before.impactRequestDigests(original, compile)
	if err != nil {
		return err
	}
	newRequests, err := after.impactRequestDigests(proposed, compile)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if after.generation != nil && job != performanceJob {
			continue
		}
		selected := before.selections[id][job]
		if original.Draft && selected == "" {
			continue
		}
		entry := ImpactRecording{
			ImpactJob: ImpactJob{Scene: original.Ref, Job: job}, Dependency: "unchanged",
			BeforeRequestDigest: oldRequests[job], AfterRequestDigest: newRequests[job],
		}
		stillNeeded := slices.Contains(proposed.jobs, job)
		switch {
		case !slices.Contains(original.jobs, job):
			entry.Dependency = "added"
		case !stillNeeded || job == performanceJob && (voiceChanged || generationChanged):
			entry.Dependency = "changed"
		default:
			oldScript, oldSpeech := original.recordingScript(job, before.strategy)
			newScript, newSpeech := proposed.recordingScript(job, after.strategy)
			oldDependency := before.strategy.recordingDependency(original.Cues, job)
			newDependency := after.strategy.recordingDependency(proposed.Cues, job)
			if fingerprint(oldDependency, oldScript, oldSpeech) != fingerprint(newDependency, newScript, newSpeech) {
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
			entry.RequestIdentity, err = before.selectedRequestIdentity(take, entry.AfterRequestDigest, compile)
			if err != nil {
				return err
			}
			if !needsListening && !reviewBible {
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

func (v *approvalView) impactRequestDigests(scene approvalScene, options CompileOptions) (map[string]string, error) {
	if scene.Draft || scene.Retired || v.strategy.Layout == "" {
		return nil, nil
	}
	view := Inspection{project: v.project, tx: v.tx, generation: v.generation, edits: &workingEdits{voices: v.voiceEdits}}
	requests, err := view.compileRequests(scene.Scene, v.strategy, v.readings, options)
	if err != nil && !isCompileBlocker(err) {
		return nil, err
	}
	digests := make(map[string]string, len(requests))
	for _, request := range requests {
		digests[request.Job] = request.RequestDigest
	}
	return digests, nil
}

func (v *approvalView) selectedRequestIdentity(take Take, digest string, options CompileOptions) (string, error) {
	receipts, err := v.tx.recordingReceiptHistory(strings.TrimPrefix(take.Ref, TakePrefix))
	if err != nil {
		return "", err
	}
	if len(receipts) == 0 {
		return requestUnassessed, nil
	}
	if digest == "" {
		return "", nil
	}
	status, err := v.project.inspectOriginal(take, options)
	if err != nil {
		return "", err
	}
	if status != RecordingUsable {
		return requestInvalid, nil
	}
	if slices.ContainsFunc(receipts, func(receipt RecordingReceipt) bool {
		return receipt.RequestDigest == digest && receipt.AudioSHA256 == take.Digest
	}) {
		return requestMatched, nil
	}
	return requestStale, nil
}

func (s *ImpactSummary) recordMissingBindings(view *approvalView, scene approvalScene) error {
	bindings, err := view.tx.missingStrategyBindings(view.strategy, scene.Ref, scene.voices, view.voiceEdits)
	s.MissingBindings = append(s.MissingBindings, bindings...)
	return err
}

func (c *catalogTx) missingStrategyBindings(strategy Strategy, scene string, voices []string, voiceEdits map[string]Voice) ([]StrategyBinding, error) {
	var bindings []StrategyBinding
	for _, id := range voices {
		var field string
		switch strategy.Performance.Adapter {
		case drama:
			voice, edited := voiceEdits[id]
			if !edited {
				var err error
				voice, err = c.voice(id)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
			}
			if strings.TrimSpace(voice.FishID) == "" {
				field = "fish_id"
			}
		case seedScene:
			if c == nil {
				field = "generation_reference"
				break
			}
			ref, err := c.activeGenerationReference(id)
			if err != nil {
				return nil, err
			}
			if ref == nil {
				field = "generation_reference"
			}
		}
		if field != "" {
			bindings = append(bindings, StrategyBinding{
				ImpactJob: ImpactJob{Scene: scene, Job: performanceJob},
				Voice:     VoicePrefix + id, Field: field,
			})
		}
	}
	return bindings, nil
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
