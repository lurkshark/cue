package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const pronunciationReceipts = "pronunciation-recordings"

type PronunciationCheck struct {
	Term            string                  `json:"term"`
	Evidence        []PronunciationEvidence `json:"evidence"`
	UncoveredVoices []string                `json:"uncovered_voices"`
	SuggestedTests  []PronunciationTest     `json:"suggested_tests"`
}

type PronunciationEvidence struct {
	Voice       string   `json:"voice"`
	Take        string   `json:"take"`
	Kind        string   `json:"kind"`
	CompareArgs []string `json:"compare_args"`
}

type PronunciationTest struct {
	Voice    string   `json:"voice"`
	TestArgs []string `json:"test_args"`
}

type recurringTerm struct {
	term   string
	uses   []GlossaryMatch
	voices []string
}

func (v *Inspection) PronunciationChecks(sceneRef string) ([]PronunciationCheck, error) {
	checks := []PronunciationCheck{}
	scenes, err := v.tx.activeSceneDocuments(true)
	if err != nil {
		return nil, err
	}
	target := slices.IndexFunc(scenes, func(scene Scene) bool { return scene.Ref == sceneRef })
	if target < 0 {
		return checks, nil
	}
	entries, err := v.tx.pronunciations()
	if err != nil {
		return nil, err
	}
	candidates, err := v.tx.pronunciationNoteTerms()
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		candidates = append(candidates, entry.Term)
	}

	evidence := pronunciationEvidenceSearch{
		view: v, integrity: make(map[string]string), matched: make(map[string]string),
		compile: CompileOptions{references: make(map[string]bool)},
	}
	samples, err := evidence.auditions()
	if err != nil {
		return nil, err
	}
	for _, sample := range samples {
		if sample.term != "" && len(findSceneTerm(scenes[target], sample.term)) > 0 &&
			v.project.originalIntegrity(sample.take, evidence.integrity) == RecordingUsable {
			candidates = append(candidates, sample.term)
		}
	}
	terms := recurringPronunciations(scenes[target], scenes, candidates)
	if len(terms) == 0 {
		return checks, nil
	}
	selections, err := v.tx.rawSelections()
	if err != nil {
		return nil, err
	}
	readings := compileReadings(entries)
	for _, term := range terms {
		check := PronunciationCheck{Term: term.term, Evidence: []PronunciationEvidence{},
			UncoveredVoices: []string{}, SuggestedTests: []PronunciationTest{}}
		for _, voice := range term.voices {
			found := false
			for _, kind := range []string{"audition", "test"} {
				i := slices.IndexFunc(samples, func(s pronunciationSample) bool {
					return s.kind == kind && s.voice == voice && hasPronunciationTerm(s.canonical, term.term) &&
						v.project.originalIntegrity(s.take, evidence.integrity) == RecordingUsable
				})
				if i >= 0 {
					take := samples[i].take.Ref
					check.Evidence = append(check.Evidence, PronunciationEvidence{voice, take, kind,
						v.pronunciationArgs("listen", take, "--compact")})
					found = true
				}
			}
			matched, err := evidence.performance(term, voice, selections)
			if err != nil {
				return nil, err
			}
			if matched.Take != "" {
				check.Evidence = append(check.Evidence, matched)
				found = true
			}
			if found {
				continue
			}
			check.UncoveredVoices = append(check.UncoveredVoices, voice)
			i := slices.IndexFunc(term.uses, func(use GlossaryMatch) bool {
				if use.Voice != voice {
					return false
				}
				_, err := lineTestText(Cue{ID: use.Cue, Text: use.Text}, term.term, readings)
				return err == nil
			})
			if i < 0 {
				continue
			}
			if _, err := v.compileReference(voice, seedSlot(1), evidence.compile); err != nil {
				if isCompileBlocker(err) {
					continue
				}
				return nil, err
			}
			use := term.uses[i]
			check.SuggestedTests = append(check.SuggestedTests, PronunciationTest{
				voice, v.pronunciationArgs("test-line", use.Scene, use.Cue, "--term", term.term),
			})
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func recurringPronunciations(target Scene, scenes []Scene, candidates []string) []recurringTerm {
	for _, cue := range target.dialogueCues() {
		candidates = append(candidates, suggestTerms(projectSpeech(cue.Text).text)...)
	}
	seen := make(map[string]bool)
	var terms []recurringTerm
	for _, term := range candidates {
		if seen[term] {
			continue
		}
		seen[term] = true
		if len(findSceneTerm(target, term)) == 0 {
			continue
		}
		group := recurringTerm{term: term}
		for _, scene := range scenes {
			for _, use := range findSceneTerm(scene, term) {
				if use.Voice == "" {
					continue
				}
				group.uses = append(group.uses, use)
				if !slices.Contains(group.voices, use.Voice) {
					group.voices = append(group.voices, use.Voice)
				}
			}
		}
		if len(group.voices) >= 2 {
			terms = append(terms, group)
		}
	}
	return terms
}

type pronunciationSample struct {
	voice, canonical, term, kind string
	take                         Take
}

type pronunciationEvidenceSearch struct {
	view      *Inspection
	integrity map[string]string
	matched   map[string]string
	compile   CompileOptions
}

func (s pronunciationEvidenceSearch) auditions() ([]pronunciationSample, error) {
	tx := s.view.tx
	if !tx.hasRecordingReceipts {
		return nil, nil
	}
	rows, err := tx.Query(`SELECT t.id FROM recording_takes t JOIN content_revisions v ON v.revision = t.revision
		WHERE t.job LIKE 'job:%' ORDER BY v.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []pronunciationSample
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		take, err := tx.take(id)
		if err != nil {
			return nil, err
		}
		inputs, err := tx.auditionReceiptInputs(take)
		if errors.Is(err, ErrAuditionJob) {
			continue
		}
		if err != nil {
			return nil, err
		}
		canonical, voices, err := s.view.auditionSpeech(take, inputs)
		if err != nil {
			return nil, err
		}
		kind := "audition"
		if inputs.Route.Adapter == seedLineTest {
			kind = "test"
		}
		for _, voice := range voices {
			samples = append(samples, pronunciationSample{voice, canonical, inputs.Audition.Term, kind, take})
		}
	}
	return samples, rows.Err()
}

func (s pronunciationEvidenceSearch) performance(term recurringTerm, voice string, selections map[string]map[string]string) (PronunciationEvidence, error) {
	var fallback PronunciationEvidence
	seen := make(map[string]bool)
	for _, use := range term.uses {
		if use.Voice != voice || seen[use.Scene] {
			continue
		}
		seen[use.Scene] = true
		take, err := s.matchedPerformance(strings.TrimPrefix(use.Scene, ScenePrefix), selections)
		if err != nil {
			return fallback, err
		}
		if take == "" {
			continue
		}
		matches, err := s.view.tx.rawTermMatches(term.term, take, nil)
		if err != nil {
			return fallback, err
		}
		if slices.ContainsFunc(matches, func(m TermMatch) bool { return m.Voice == voice && m.TranscriptRange != nil }) {
			return PronunciationEvidence{voice, take, "matched_take", s.view.pronunciationArgs("compare", "--term", term.term, "--take", take)}, nil
		}
		if fallback.Take == "" {
			fallback = PronunciationEvidence{voice, take, "matched_take", s.view.pronunciationArgs("listen", take, "--compact")}
		}
	}
	return fallback, nil
}

func (s pronunciationEvidenceSearch) matchedPerformance(scene string, selections map[string]map[string]string) (string, error) {
	if take, ok := s.matched[scene]; ok {
		return take, nil
	}
	s.matched[scene] = ""
	if !s.view.tx.hasRecordingReceipts {
		return "", nil
	}
	options := s.compile
	options.matchExisting = true
	requests, err := s.view.CompileScene(scene, options)
	if isCompileBlocker(err) || errors.Is(err, ErrSceneDraft) || errors.Is(err, ErrBriefMissing) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, request := range requests {
		if request.Job == performanceJob {
			reuse, err := s.view.inspectRequestReuse(scene, selections[scene][performanceJob], request, s.integrity, true, s.compile)
			s.matched[scene] = reuse.RequestTake
			return reuse.RequestTake, err
		}
	}
	return "", nil
}

func (v *Inspection) pronunciationArgs(args ...string) []string {
	return append([]string{"--project", v.project.RootPath()}, args...)
}

func (r *ChangeRun) productionPronunciationChecks(program ScriptProgram, inputs productionInputs, base bool) ([]PronunciationCheck, error) {
	if len(program.Scenes) == 0 {
		return nil, nil
	}
	scenes, err := r.glossaryDialogue(base)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, readings := range inputs.readings {
		for _, entry := range readings {
			candidates = append(candidates, entry.Term)
		}
	}
	slices.Sort(candidates)
	var terms []recurringTerm
	seen := make(map[string]bool)
	for _, scene := range scenes {
		if !slices.ContainsFunc(program.Scenes, func(chapter ScriptProgramScene) bool {
			return scene.Ref == ScenePrefix+chapter.ID
		}) {
			continue
		}
		for _, term := range recurringPronunciations(scene, scenes, candidates) {
			if !seen[term.term] {
				terms = append(terms, term)
				seen[term.term] = true
			}
		}
	}
	if len(terms) == 0 {
		return nil, nil
	}
	if err := r.observe(pronunciationReceipts); err != nil {
		return nil, err
	}
	search := pronunciationEvidenceSearch{view: inputs.inspect, integrity: inputs.integrity, compile: inputs.options}
	samples, err := search.auditions()
	if err != nil {
		return nil, err
	}
	performances, err := search.retainedPerformances()
	if err != nil {
		return nil, err
	}
	checks := make([]PronunciationCheck, 0, len(terms))
	for _, term := range terms {
		check := PronunciationCheck{Term: term.term, Evidence: []PronunciationEvidence{},
			UncoveredVoices: []string{}, SuggestedTests: []PronunciationTest{}}
		for _, voice := range term.voices {
			found, err := search.addProductionEvidence(&check, voice, samples, performances)
			if err != nil {
				return nil, err
			}
			if found {
				continue
			}
			check.UncoveredVoices = append(check.UncoveredVoices, voice)
			if err := r.observe(voiceReferencePrefix + voice); err != nil {
				return nil, err
			}
			if _, staged := inputs.generationEdits[voice]; staged {
				continue
			}
			if _, err := inputs.inspect.compileReference(voice, seedSlot(1), inputs.options); err != nil {
				if isCompileBlocker(err) {
					continue
				}
				return nil, err
			}
			for _, use := range term.uses {
				if use.Voice != voice {
					continue
				}
				if _, err := lineTestText(Cue{ID: use.Cue, Text: use.Text}, term.term, inputs.readings); err != nil {
					continue
				}
				expr := fmt.Sprintf("production.test_line(project.voice(%q), project.scene(%q).line(%q), term=%q).summary()",
					voice, strings.TrimPrefix(use.Scene, ScenePrefix), use.Cue, term.term)
				check.SuggestedTests = append(check.SuggestedTests, PronunciationTest{voice, inputs.inspect.pronunciationArgs("eval", expr)})
				break
			}
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s pronunciationEvidenceSearch) retainedPerformances() ([]Take, error) {
	tx := s.view.tx
	if !tx.hasRecordingReceipts {
		return nil, nil
	}
	rows, err := tx.Query(`SELECT DISTINCT t.id FROM recording_receipts r JOIN recording_takes t ON r.take_id = t.id
		WHERE t.job = ? ORDER BY r.position`, performanceJob)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var takes []Take
	for rows.Next() {
		if s.compile.Check != nil {
			if err := s.compile.Check(); err != nil {
				return nil, err
			}
		}
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		take, err := tx.take(id)
		if err != nil {
			return nil, err
		}
		request, err := s.view.takeRecordedRequest(take)
		if errors.Is(err, ErrRecordingReceipt) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if request != nil {
			takes = append(takes, take)
		}
	}
	return takes, rows.Err()
}

func (s pronunciationEvidenceSearch) addProductionEvidence(check *PronunciationCheck, voice string, samples []pronunciationSample, performances []Take) (bool, error) {
	start := len(check.Evidence)
	add := func(take Take, kind string) error {
		status, err := s.view.project.inspectOriginalOnce(take, s.integrity, s.compile)
		if err == nil && status == RecordingUsable {
			check.Evidence = append(check.Evidence, PronunciationEvidence{voice, take.Ref, kind,
				s.view.pronunciationArgs("listen", take.Ref, "--compact")})
		}
		return err
	}
	for _, sample := range samples {
		if sample.voice == voice && hasPronunciationTerm(sample.canonical, check.Term) {
			if err := add(sample.take, sample.kind); err != nil {
				return false, err
			}
		}
	}
	for _, take := range performances {
		scene, err := s.view.tx.pronunciationTakeScene(take)
		if errors.Is(err, ErrSceneRevision) {
			continue
		}
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(findSceneTerm(scene.Scene, check.Term), func(m GlossaryMatch) bool { return m.Voice == voice }) {
			if err := add(take, "matched_take"); err != nil {
				return false, err
			}
		}
	}
	return len(check.Evidence) > start, nil
}
