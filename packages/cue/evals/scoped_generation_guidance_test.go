package evals_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func scopedGenerationChange(t *testing.T, voices ...string) (string, savedChange, map[string]string) {
	t.Helper()
	root := authoringProject(t)
	commitIntake(t, root, authoringSetup+`project.add_voice("caller", name="Caller", direction="Brisk")`,
		"Write a scene with Keeper and leave Caller unused")
	dir := t.TempDir()
	digests := make(map[string]string)
	var code strings.Builder
	var files []string
	for i, voice := range voices {
		path, original := recordingWAV(t, dir, voice+".wav", 2, 48*2000, 2200+1000*i)
		fmt.Fprintf(&code, "project.voice(%q).set_reference(files[%q].audio)\n", voice, voice)
		files = append(files, voice+"="+path)
		digests[voice] = bytesDigest(original)
	}
	return root, saveRecordingScript(t, root, "", code.String(), files...), digests
}

func waitingGenerationNeeds(t *testing.T, editorial json.RawMessage, changeID string) []string {
	t.Helper()
	var work struct {
		Items []struct {
			Kind, Ref string
			Needs     []string
		}
	}
	requireOK(t, json.Unmarshal(editorial, &work))
	for _, item := range work.Items {
		if item.Kind == "waiting_change" && item.Ref == changeID {
			slices.Sort(item.Needs)
			return item.Needs
		}
	}
	t.Errorf("editorial does not list waiting change %s: %s", changeID, editorial)
	return nil
}

func generationNextArgs(next nextGuidance) []string {
	args := next.NextArgs
	if len(args) >= 2 && args[0] == "--project" {
		return args[2:]
	}
	return args
}

func followGenerationNext(t *testing.T, root string, next nextGuidance) commandResult {
	t.Helper()
	args := slices.Clone(next.NextArgs)
	if i := slices.Index(args, "--reason"); i >= 0 && i+1 < len(args) {
		args[i+1] = "Permit the synthetic recordings named in the reviewed change"
	}
	if len(args) >= 2 && args[0] == "--project" {
		root = ""
	}
	return callInNewProcess(t, root, previewTime, args...)
}

func applyGenerationNext(t *testing.T, root, changeID string, next nextGuidance, digests map[string]string) {
	t.Helper()
	args := generationNextArgs(next)
	if len(args) < 2 || args[0] != "apply" || args[1] != changeID {
		t.Fatalf("guidance for reviewed change %s does not suggest applying it: %q", changeID, next.NextArgs)
	}
	var permits []string
	for i, arg := range args {
		if arg == "--permit-generation" {
			if i+1 == len(args) {
				t.Fatalf("generation permission must name a voice: %q", args)
			}
			permits = append(permits, args[i+1])
		}
	}
	slices.Sort(permits)
	var voices []string
	for voice := range digests {
		voices = append(voices, voice)
	}
	slices.Sort(voices)
	if !slices.Equal(permits, voices) {
		t.Fatalf("suggested permissions = %q, want %q", permits, voices)
	}
	applied := followGenerationNext(t, root, next)
	receiptOf(t, applied)
	for _, voice := range voices {
		ref := fmt.Sprintf("project.voice(%q).generation_ref.source_digest", voice)
		value := callInNewProcess(t, root, previewTime, "eval", ref)
		if digest := evalValue[string](t, value); digest != digests[voice] || value.Revision != applied.Revision {
			t.Errorf("voice %q has source %q at revision %q, want %q at applied revision %q",
				voice, digest, value.Revision, digests[voice], applied.Revision)
		}
	}
}

func Test_CUE_638_ScopedGenerationGuidanceOpensWholeChangeBeforeApplying(t *testing.T) {
	for _, scope := range []string{"voice:keeper", "voice:caller", "scene:07"} {
		t.Run(scope, func(t *testing.T) {
			root, change, digests := scopedGenerationChange(t, "keeper", "caller")
			before, scoped := readNext(t, root, scope)
			args := generationNextArgs(scoped)
			redirect := slices.Equal(args, []string{"next", change.ID})
			if !redirect {
				t.Errorf("following guidance for %s should open the whole change %s, got %q", scope, change.ID, scoped.NextArgs)
			}

			review := followGenerationNext(t, root, scoped)
			const refs = `[project.voice("keeper").generation_ref, project.voice("caller").generation_ref]`
			after := callInNewProcess(t, root, previewTime, "eval", refs)
			active := evalValue[[]*voiceReferenceFact](t, after)
			if len(active) != 2 || active[0] != nil || active[1] != nil || after.Revision != before.Revision {
				t.Errorf("following guidance for %s before reviewing the whole change altered the project: %s", scope, after.body)
			}
			if !redirect {
				return
			}
			full := successJSON[nextGuidance](t, review)
			want := []string{"voice:caller", "voice:keeper"}
			if needs := waitingGenerationNeeds(t, full.Editorial, change.ID); !slices.Equal(needs, want) {
				t.Errorf("whole-change needs = %q, want %q", needs, want)
			}
			applyGenerationNext(t, root, change.ID, full, digests)
		})
	}
}

func Test_CUE_638_SingleVoiceGenerationGuidanceCanApplyInScope(t *testing.T) {
	root, change, digests := scopedGenerationChange(t, "keeper")
	_, next := readNext(t, root, "voice:keeper")
	if needs := waitingGenerationNeeds(t, next.Editorial, change.ID); !slices.Equal(needs, []string{"voice:keeper"}) {
		t.Errorf("single-voice needs = %q, want voice:keeper", needs)
	}
	applyGenerationNext(t, root, change.ID, next, digests)
	if other := evalValue[*voiceReferenceFact](t, callInNewProcess(t, root, previewTime, "eval", `project.voice("caller").generation_ref`)); other != nil {
		t.Errorf("applying Keeper's permission also activated Caller's reference: %+v", other)
	}
}

func Test_CUE_640_StatusAndNextShareScopedGenerationNeeds(t *testing.T) {
	root, change, _ := scopedGenerationChange(t, "keeper", "caller")
	for _, scope := range []string{"voice:keeper", "voice:caller", "scene:07", change.ID} {
		t.Run(scope, func(t *testing.T) {
			_, next := readNext(t, root, scope)
			status := decodeNextStatus(t, evalAt[json.RawMessage](t, root, previewTime, fmt.Sprintf("project.status(ref=%q)", scope)))
			nextNeeds := waitingGenerationNeeds(t, next.Editorial, change.ID)
			statusNeeds := waitingGenerationNeeds(t, status.Editorial, change.ID)
			if !slices.Equal(nextNeeds, statusNeeds) {
				t.Errorf("%s needs differ: next %q, status %q", scope, nextNeeds, statusNeeds)
			}
			switch scope {
			case "voice:keeper", "voice:caller":
				if !slices.Equal(statusNeeds, []string{scope}) {
					t.Errorf("%s needs = %q, want only the scoped voice", scope, statusNeeds)
				}
			case "scene:07":
				if len(statusNeeds) != 0 && !slices.Equal(statusNeeds, []string{"voice:keeper"}) {
					t.Errorf("%s needs include a voice outside the scene: %q", scope, statusNeeds)
				}
			default:
				if want := []string{"voice:caller", "voice:keeper"}; !slices.Equal(statusNeeds, want) {
					t.Errorf("whole-change needs = %q, want %q", statusNeeds, want)
				}
			}
		})
	}
}
