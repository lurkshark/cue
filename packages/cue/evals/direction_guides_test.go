package evals_test

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func Test_CUE_169_AdaptHelpWalksFromBriefToAudibleScenes(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	before := snapshotTree(t, root)
	guide := runStrategyCommand(t, "", "help", "adapt")
	if guide.status != 0 {
		t.Fatalf("cue help adapt must work before opening a project, got %s", guide.body)
	}
	assertGuideContent(t, guide.body, []guideCheck{
		{"the ongoing brief", `\b(brief|bible)\b`},
		{"fidelity and treatment", `\b(fidelity|faithful|verbatim)\b`},
		{"a faithful reading keeping the source words", `\b(verbatim|word.for.word|unchanged prose|original (?:words|wording|text|prose)|preserv\w* (?:\w+ ){0,3}(?:wording|words|text|prose))\b`},
		{"dramatization as a different treatment", `\b(dramati[sz]\w*|dramatized adaptation|radio play)\b`},
		{"a duration target", `\b(duration|run\s?time|length target|target length|minutes|word count)\b`},
		{"voice planning", `\b(voices?|casting|cast|narrat\w*)\b`},
		{"recurring motifs", `\b(motifs?|recurring (?:sounds?|signals?|themes?)|sound palette)\b`},
		{"pronunciation", `\b(pronunciation\w*|glossary|readings)\b`},
		{"the source excerpt for each scene", `\b(excerpts?|source passages?|cited (?:text|passages?)|quot\w* (?:from )?(?:the )?source)\b`},
		{"identified speakers", `\b(named speakers?|speaker (?:names?|IDs?|labels?)|(?:name|label|identify|assign) (?:each |the )?speakers?|voice (?:names?|IDs?)|(?:assign|attribute) (?:\w+ ){0,4}(?:to|with) (?:\w+ ){0,2}(?:speaker|voice))\b`},
		{"location and its sound", `\b(location|room|setting|acoustic)\w*\b`},
		{"continuity across locations or scenes", `\b(continuity|carry (?:\w+ ){0,4}forward|(?:same|consistent) (?:\w+ ){0,3}(?:location|room|ambience|acoustic)\w*|between scenes)\b`},
		{"a worked adaptation", `\b(example|e\.g|for instance|say the source|on the page|source (?:beat|action|line))\b`},
		{"a visual beat in that adaptation", `\b(visual|on the page|on screen|sees?|looks?|notices?|spots?|nods?|glances?|smiles?|points?|watches?|reads?)\b`},
		{"a concrete audible action or spoken response", `\b(rustl\w*|creak\w*|click\w*|slam\w*|clink\w*|clang\w*|rattl\w*|footsteps?|knock\w*|thud\w*|scrap\w*|hiss\w*|gasp\w*|ring\w*|whispers?|says|asks|breath\w*|read\w* aloud)\b`},
	})
	assertTree(t, root, before)
}

func Test_CUE_170_DirectHelpLeadsToSceneAndModelInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	guide := runStrategyCommand(t, "", "help", "direct")
	if guide.status != 0 {
		t.Fatalf("cue help direct must work before opening a project, got %s", guide.body)
	}
	assertGuideContent(t, guide.body, []guideCheck{
		{"the scene context command", `\bcue (?:\[--project [^\]]+\] )?context\s+\S+`},
		{"the prompt inspection command", `\bcue (?:\[--project [^\]]+\] )?prompts\s+\S+`},
	})
}

func Test_CUE_170_ContextTeachesTheSelectedLayoutBeforeRecording(t *testing.T) {
	for _, tc := range []struct {
		strategy string
		checks   []guideCheck
	}{
		{"integrated-scene@1", []guideCheck{
			{"the Seed scene adapter", `\bseed\b`},
			{"the cast section", `\b(cast|speaker roster)\b`},
			{"the ordered timeline", `\b(timeline|cue order|chronological)\b`},
			{"the scene notes", `\b(notes|recording constraints|scene direction)\b`},
			{"effect cues", `\b(?:effects?|sfx)\b`},
			{"ambience cues", `\b(?:ambience|room tone|background)\b`},
			{"pauses", `\bpaus\w*\b`},
			{"an authored or rendered time in the example", `(?:\b\d+(?:\.\d+)?\s*(?:ms|s|sec(?:onds?)?)\b|"(?:start_ms|duration_ms)"\s*:\s*\d+)`},
			{"a numbered reference slot in the example", `@Audio[1-9]\d*\b`},
			{"first-speaking order", `\b(first.speaking|first appearance|first (?:\w+ ){0,3}(?:speaks?|speech)|order (?:they|of first|speakers|voices))\b`},
			{"WAV references for generation", `\bWAVs?\b`},
			{"generation permission", `\b(?:permit\w*|permission|authoriz\w*|consent|explicitly (?:allowed|approved))\b`},
			{"listening samples stay local", `\b(?:listening.only|listening (?:clips?|samples?|references?))\b`},
		}},
		{"layered-scene@1", []guideCheck{
			{"the Drama adapter", `\bdrama(?:-3)?\b`},
			{"ordered voice and directed text pairs", `\b(?:ordered (?:\w+ ){0,3}(?:turns?|pairs?)|turn order|cue order|script order|voice.text pairs?)\b`},
			{"card direction and directed reading", `\b(?:voice direction|card direction|direction.*(?:reading|delivery)|reading.*direction)\b`},
			{"the required provider voice ID", `\b(?:fish_id|fish(?: audio)? voice IDs?)\b`},
			{"attachment rules for layered dialogue", `\b(?:no|without|omit\w*|never|do not|don.t)\b[^.!?\n]{0,90}\b(?:attachments?|samples?|reference (?:audio|WAVs?|clips?))\b`},
			{"isolated effects or ambience jobs", `\b(?:isolated|separate|individual|one (?:job|request) per)\b[^.!?\n]{0,85}\b(?:effects?|sfx|ambience|sounds?)\b`},
			{"sound duration in seconds", `\b(?:\d+(?:\.\d+)?\s*(?:s|seconds?)|decimal seconds|duration in seconds|seconds (?:and|with) (?:a )?description)\b`},
			{"pause timing for assembly", `\b(?:paus\w*|timing|gaps?)\b`},
			{"the separate assembly step", `\b(?:mix\w*|assembl\w*|post.production|edit\w*)\b`},
		}},
	} {
		t.Run(tc.strategy, func(t *testing.T) {
			_, current, _ := sceneBookProject(t, tc.strategy)
			result := runStrategyCommand(t, "", "context", "01")
			assertProjectResult(t, result, current)
			var view struct{ Strategy string }
			requireOK(t, json.Unmarshal(result.body, &view))
			if view.Strategy != tc.strategy {
				t.Fatalf("context strategy = %q, want %q", view.Strategy, tc.strategy)
			}

			// Brief and scene content cannot supply the adapter instructions.
			var context map[string]json.RawMessage
			requireOK(t, json.Unmarshal(result.body, &context))
			for _, field := range []string{"brief", "source_text", "voices", "cues", "turns", "pronunciations", "strategy"} {
				delete(context, field)
			}
			guidance, err := json.Marshal(context)
			requireOK(t, err)
			assertGuideContent(t, guidance, tc.checks)
			assertGuideContent(t, guidance, []guideCheck{
				{"delivery syntax and inline acting notes", `\b(inline|bracket\w*|square brackets)\b`},
				{"an example of dialogue with an acting note", `\[\p{L}[^\[\]\r\n]*\][ \t]+[“"]?\p{L}|[.!?][ \t]+\[\p{L}[^\[\]\r\n]*\]`},
				{"a markup mistake and its correction", `\b(?:bad|wrong|invalid|avoid|remove|move|fix\w*|correct\w*|instead|never|do not|don.t|must not|keep)\b.{0,100}\b(?:nest\w*|malformed|unbalanced|SSML|canonical|spoken|tags?|markup)\b|\b(?:nest\w*|malformed|unbalanced|SSML|canonical|spoken|tags?|markup)\b.{0,100}\b(?:instead|replace|move|fix\w*|correct\w*|rewrite|belong\w*|must stay|must match|unchanged|prohibited|not allowed)\b`},
			})
		})
	}
}

func Test_CUE_170_GuidanceRevisionRefreshesContextAndPreservesRequestInputs(t *testing.T) {
	t.Run("integrated", func(t *testing.T) {
		f := newSeedScene(t)
		f.permit(t, "pilot")
		f.permit(t, "dispatcher")
		f.listening(t, "pilot")
		f.writeScene(t)
		assertGuidanceRevision(t, f.current, integratedStrategyFixture())
	})
	t.Run("layered", func(t *testing.T) {
		f := newDramaScene(t, "fixture-dispatcher")
		f.writeScene(t)
		assertGuidanceRevision(t, f.current, layeredStrategyFixture())
	})
}

func assertGuidanceRevision(t *testing.T, current projectIdentity, strategy strategyDefinition) {
	t.Helper()
	const original = "Compare the opening of every fourth scene against the location ledger."
	const revised = "Check the last cue of every third scene against the continuity ledger."
	strategy.Guidance = original
	current = importStrategy(t, current, "direction@1", strategy)
	current = applyStrategy(t, current, "direction@1")
	assertStrategyContext(t, current, "direction@1", original)
	firstPrompts, firstPlan := readDirectionJobs(t, current, original, revised)

	strategy.Guidance = revised
	current = importStrategy(t, current, "direction@2", strategy)
	current = applyStrategy(t, current, "direction@2")
	assertStrategyContext(t, current, "direction@2", revised)
	context := runStrategyCommand(t, "", "context", "01")
	assertProjectResult(t, context, current)
	if hasGuidance(context.body, regexp.MustCompile(regexp.QuoteMeta(original))) {
		t.Errorf("context still shows superseded direction %q", original)
	}
	secondPrompts, secondPlan := readDirectionJobs(t, current, original, revised)
	if !reflect.DeepEqual(firstPrompts, secondPrompts) {
		t.Errorf("guidance-only change altered model inputs from %v to %v", firstPrompts, secondPrompts)
	}
	if !reflect.DeepEqual(firstPlan, secondPlan) {
		t.Errorf("guidance-only change altered request digests from %+v to %+v", firstPlan, secondPlan)
	}
}

type directionJobIdentity struct {
	Job           string `json:"job"`
	RequestDigest string `json:"request_digest"`
}

func readDirectionJobs(t *testing.T, current projectIdentity, coaching ...string) ([]map[string]any, []directionJobIdentity) {
	t.Helper()
	prompts := runStrategyCommand(t, "", "prompts", "01")
	assertProjectResult(t, prompts, current)
	for _, guide := range coaching {
		if hasGuidance(prompts.body, regexp.MustCompile(regexp.QuoteMeta(guide))) {
			t.Errorf("cue prompts exposed agent coaching %q", guide)
		}
	}
	var inputs struct{ Jobs []map[string]any }
	requireOK(t, json.Unmarshal(prompts.body, &inputs))
	plan := runStrategyCommand(t, "", "plan", "01")
	assertProjectResult(t, plan, current)
	var summary struct{ Jobs []directionJobIdentity }
	requireOK(t, json.Unmarshal(plan.body, &summary))
	if len(inputs.Jobs) == 0 || len(inputs.Jobs) != len(summary.Jobs) {
		t.Fatalf("prompt and plan must contain the same nonempty roster, got %s and %s", prompts.body, plan.body)
	}
	for i, job := range summary.Jobs {
		if job.Job == "" || inputs.Jobs[i]["job"] != job.Job || strings.TrimSpace(job.RequestDigest) == "" {
			t.Errorf("expected a digest for prompt job %v, got %+v", inputs.Jobs[i]["job"], job)
		}
	}
	return inputs.Jobs, summary.Jobs
}

type guideCheck struct{ subject, pattern string }

func assertGuideContent(t *testing.T, body []byte, checks []guideCheck) {
	t.Helper()
	for _, check := range checks {
		if !hasGuidance(body, regexp.MustCompile("(?i)"+check.pattern)) {
			t.Errorf("guide should explain %s (looking for %q)", check.subject, check.pattern)
		}
	}
}
