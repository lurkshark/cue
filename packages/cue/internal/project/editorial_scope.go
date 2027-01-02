package project

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
)

type editorialScope struct {
	targets map[string]struct{}
	choices map[string][]string
}

// Follow the committed cast and selected jobs. Restoration itself is exempt,
// and other edits to a restored scene follow the rules for active scenes.
func (p *Project) editorialScope(tx *catalogTx, edits savedEdits, spoken []GlossaryChange) (editorialScope, error) {
	scope := editorialScope{targets: make(map[string]struct{}), choices: make(map[string][]string)}
	add := func(target string) { scope.targets[target] = struct{}{} }
	for _, take := range edits.Takes {
		add(take.Ref)
	}
	changedVoiceMedia := make(map[string]bool)
	for voice, edit := range edits.VoiceGeneration {
		if edit.Renewal {
			continue
		}
		add(VoicePrefix + voice)
		changedVoiceMedia[voice] = edit.Grant.Digest != ""
	}
	for _, sample := range edits.VoiceSamples {
		add(VoicePrefix + sample.Voice)
		if !sample.Withdrawn {
			changedVoiceMedia[sample.Voice] = true
		}
	}
	for id := range edits.Voices {
		add(VoicePrefix + id)
	}
	for _, mark := range edits.TakeMarks {
		add(mark.Take)
	}
	for _, transcript := range edits.TakeTranscripts {
		add(transcript.Take)
	}
	for id := range edits.Scenes {
		add(ScenePrefix + id)
		add(scriptPrefix + id)
	}
	for id := range edits.Membership {
		add(ScenePrefix + id)
		add(scriptPrefix + id)
	}
	if len(edits.Scenes)+len(edits.Membership)+len(edits.Voices)+len(changedVoiceMedia)+len(edits.Mixes)+len(edits.PerformanceEdits)+len(edits.TakeSelections)+len(spoken) == 0 && edits.Strategy == "" {
		return scope, nil
	}
	view, err := p.approvalView(tx)
	if err != nil {
		return scope, err
	}
	needs := func(id, target string) {
		scene := ScenePrefix + id
		add(scene)
		if !slices.Contains(scope.choices[scene], target) {
			scope.choices[scene] = append(scope.choices[scene], target)
		}
	}
	for id, record := range edits.Mixes {
		add(ScenePrefix + id)
		if len(view.selections[id]) == 0 {
			continue
		}
		explicit := slices.Contains(edits.MixSettingsEdits, id)
		if !explicit && !edits.EditorialCaptured {
			// Earlier previews did not separate setting changes from updates
			// produced by an edit or by a new selection.
			previous, err := tx.scriptMixRecord("scene_id", id)
			if err != nil {
				return scope, err
			}
			explicit = !record.Settings.equal(previous.Settings)
		}
		if explicit {
			needs(id, ScenePrefix+id)
		}
	}
	for key := range edits.PerformanceEdits {
		id, _ := splitScriptEditKey(key)
		add(ScenePrefix + id)
		if len(view.selections[id]) != 0 {
			needs(id, ScenePrefix+id)
		}
	}
	for _, selection := range edits.TakeSelections {
		add(selection.Scene)
		id := strings.TrimPrefix(selection.Scene, ScenePrefix)
		if view.selections[id][selection.Job] != "" {
			needs(id, selection.Scene)
		}
	}
	readingScenes := make(map[string]bool)
	for _, change := range spoken {
		readingScenes[strings.TrimPrefix(change.Scene, ScenePrefix)] = true
	}
	scenes, err := tx.orderedScenes(true, true)
	if err != nil {
		return scope, err
	}
	for _, scene := range scenes {
		id := strings.TrimPrefix(scene.Ref, ScenePrefix)
		before, err := view.scene(id)
		if err != nil {
			return scope, err
		}
		membership := edits.Membership[id].Action
		recordedAndActive := len(view.selections[id]) != 0 && (!before.Retired || membership == "restore")
		_, scriptEdit := edits.Scenes[id]
		readingEdit := readingScenes[id]
		strategyEdit := edits.Strategy != ""
		if scriptEdit || strategyEdit || readingEdit {
			add(scene.Ref)
		}
		if readingEdit {
			add(scriptPrefix + id)
		}
		for _, voice := range before.voices {
			_, cardChanged := edits.Voices[voice]
			mediaNeedsChoice, mediaChanged := changedVoiceMedia[voice]
			if cardChanged || mediaChanged {
				add(scene.Ref)
				if (cardChanged || mediaNeedsChoice) && recordedAndActive {
					needs(id, VoicePrefix+voice)
				}
			}
		}
		if scriptEdit || readingEdit || strategyEdit || membership != "" {
			if err := view.visitSceneTakes(id, func(take, job string) {
				// A layered take follows its own sound cue.
				if strategyEdit || membership != "" || readingEdit && job == performanceJob ||
					scriptEdit && !sameJobScript(view, before, edits.Scenes[id], job) {
					add(TakePrefix + take)
				}
			}); err != nil {
				return scope, err
			}
		}

		if !recordedAndActive {
			continue
		}
		switch {
		case strategyEdit || membership == "retire":
			needs(id, scene.Ref)
		case scriptEdit || readingEdit:
			needs(id, scriptPrefix+id)
		}
	}
	return scope, nil
}

func sameJobScript(view *approvalView, before approvalScene, next InspectionScene, job string) bool {
	old, oldSpoken := before.recordingScript(job, view.strategy)
	after := view.describeScene(next.Scene, next.Revision)
	newScript, newSpoken := after.recordingScript(job, view.strategy)
	return before.Source == next.Source && fingerprint(old, oldSpoken) == fingerprint(newScript, newSpoken)
}

func (c *catalogTx) producerRevisePosition(target string) (int64, error) {
	var position int64
	if !c.hasDecisions {
		return position, nil
	}
	err := c.QueryRow(`SELECT d.position FROM review_decisions d
		LEFT JOIN consumed_revision_requests u ON u.position = d.position
		WHERE d.position = (SELECT max(position) FROM review_decisions
			WHERE target = ? AND actor = 'producer' AND action IN ('approve', 'revise'))
		AND d.action = 'revise' AND u.position IS NULL`, target).Scan(&position)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return position, err
}

func (v *approvalView) visitSceneTakes(id string, visit func(take, job string)) error {
	if !v.tx.hasRecordings {
		return nil
	}
	rows, err := v.tx.Query(`SELECT id, job FROM recording_takes WHERE scene_id = ? ORDER BY rowid`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var take, job string
		if err := rows.Scan(&take, &job); err != nil {
			return err
		}
		visit(take, job)
	}
	return rows.Err()
}

func (c *catalogTx) editorialChoices(scope editorialScope, policy, change string) (map[int64]bool, []string, error) {
	used := make(map[int64]bool)
	missing := []string{}
	if policy != "consultative" || len(scope.choices) == 0 {
		return used, missing, nil
	}
	var chosen bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM review_decisions
		WHERE target = ? AND actor = 'producer' AND action = 'choose')`, change).Scan(&chosen); err != nil {
		return nil, nil, err
	}
	for _, scene := range slices.Sorted(maps.Keys(scope.choices)) {
		onScene, err := c.producerRevisePosition(scene)
		if err != nil {
			return nil, nil, err
		}
		if onScene != 0 {
			used[onScene] = true
		}
		uncovered := false
		for _, target := range scope.choices[scene] {
			position, err := c.producerRevisePosition(target)
			if err != nil {
				return nil, nil, err
			}
			if position == 0 {
				uncovered = true
			} else {
				used[position] = true
			}
		}
		if !chosen && onScene == 0 && uncovered {
			missing = append(missing, scene)
		}
	}
	return used, missing, nil
}

func (c *catalogTx) consumeRevisionRequests(scope editorialScope) error {
	for _, target := range slices.Sorted(maps.Keys(scope.targets)) {
		switch {
		case strings.HasPrefix(target, ScenePrefix), strings.HasPrefix(target, scriptPrefix), strings.HasPrefix(target, VoicePrefix):
		default:
			continue
		}
		position, err := c.producerRevisePosition(target)
		if err != nil {
			return err
		}
		if position != 0 {
			if _, err := c.Exec("INSERT INTO consumed_revision_requests (position) VALUES (?)", position); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *catalogTx) checkLaterDecisions(scope editorialScope, edits savedEdits, used map[int64]bool) error {
	if !c.hasDecisions || len(scope.targets)+len(edits.Decisions) == 0 {
		return nil
	}
	targets := maps.Clone(scope.targets)
	for _, decision := range edits.Decisions {
		targets[decision.Target] = struct{}{}
	}
	if err := c.checkLaterRemedies(targets, edits.RemedyPosition); err != nil {
		return err
	}
	rows, err := c.Query(`SELECT position, target FROM review_decisions
		WHERE position > ? AND action IN ('approve', 'revise') ORDER BY position`, edits.DecisionPosition)
	if err != nil {
		return err
	}
	defer rows.Close()
	var changed []string
	for rows.Next() {
		var target string
		var position int64
		if err := rows.Scan(&position, &target); err != nil {
			return err
		}
		if _, applies := targets[target]; applies && !used[position] {
			changed = append(changed, target)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(changed) != 0 {
		slices.Sort(changed)
		return &StaleChange{Changed: slices.Compact(changed)}
	}
	return nil
}

func (c *catalogTx) recordEditorialEdits(scope editorialScope, revision string) error {
	for _, target := range slices.Sorted(maps.Keys(scope.targets)) {
		if _, err := c.Exec("INSERT INTO editorial_content_changes (target, revision) VALUES (?, ?)", target, revision); err != nil {
			return err
		}
	}
	return nil
}

func (c *catalogTx) remedyPosition() (int64, error) {
	var position int64
	if c == nil || !c.hasIssueResolutions {
		return position, nil
	}
	err := c.QueryRow("SELECT COALESCE(max(position), 0) FROM issue_resolutions").Scan(&position)
	return position, err
}

func (c *catalogTx) checkLaterRemedies(targets map[string]struct{}, after int64) error {
	if !c.hasIssueResolutions {
		return nil
	}
	rows, err := c.Query(`SELECT i.id, i.scene_id, COALESCE(json_extract(i.body, '$.ref'), '')
		FROM issue_resolutions r JOIN review_issues i ON i.id = r.issue_id
		WHERE r.position > ? ORDER BY r.position`, after)
	if err != nil {
		return err
	}
	defer rows.Close()
	var changed []string
	for rows.Next() {
		var issue, scene, target string
		if err := rows.Scan(&issue, &scene, &target); err != nil {
			return err
		}
		_, sceneChanged := targets[ScenePrefix+scene]
		_, scriptChanged := targets[scriptPrefix+scene]
		_, targetChanged := targets[target]
		if sceneChanged || scriptChanged || targetChanged {
			changed = append(changed, IssuePrefix+issue)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(changed) != 0 {
		slices.Sort(changed)
		return &StaleChange{Changed: slices.Compact(changed)}
	}
	return nil
}

func (scope editorialScope) applyIssueCoverage(edits savedEdits, covered map[string]bool) {
	for scene, covered := range covered {
		if !covered || edits.Strategy != "" || edits.Membership[scene].Action != "" {
			continue
		}
		if _, changed := edits.Scenes[scene]; changed {
			continue
		}
		ref := ScenePrefix + scene
		scope.choices[ref] = slices.DeleteFunc(scope.choices[ref], func(choice string) bool { return choice == ref })
		if len(scope.choices[ref]) == 0 {
			delete(scope.choices, ref)
		}
	}
}
