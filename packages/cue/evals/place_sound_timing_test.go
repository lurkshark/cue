package evals_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func mixTimingReasons(t *testing.T, raw json.RawMessage, id string) []string {
	t.Helper()
	var value any
	requireOK(t, json.Unmarshal(raw, &value))
	var find func(any)
	var reasons []string
	find = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				find(child)
			}
		case map[string]any:
			for _, field := range []string{"id", "placement", "envelope", "subject"} {
				if found, _ := node[field].(string); found != id {
					continue
				}
				for _, key := range []string{"reason", "message", "hint", "unresolved_reason"} {
					if reason, _ := node[key].(string); strings.TrimSpace(reason) != "" {
						reasons = append(reasons, reason)
					}
				}
			}
			for _, child := range node {
				find(child)
			}
		}
	}
	find(value)
	return reasons
}

func assertTimingImpact(t *testing.T, impact json.RawMessage, id string, flagged bool) {
	t.Helper()
	if reasons := mixTimingReasons(t, impact, id); (len(reasons) > 0) != flagged {
		t.Errorf("impact timing problem for %q must be present=%v, got %s", id, flagged, impact)
	}
}

func assertBlockedMixTiming(t *testing.T, root, id string, reasonWords ...string) {
	t.Helper()
	for _, cmd := range [][]string{{"check"}, {"render", placementScene}} {
		result := callScript(t, root, "", previewTime, "", cmd...)
		failure := scriptFailure(t, result, "")
		reasons := mixTimingReasons(t, result.body, id)
		if strings.Contains(failure.Message, id) || strings.Contains(failure.Hint, id) {
			reasons = append(reasons, failure.Message, failure.Hint)
		}
		detail := strings.ToLower(strings.Join(reasons, " "))
		if detail == "" || len(reasonWords) > 0 && !containsAnyTimingWord(detail, reasonWords) {
			t.Errorf("%v must fail with %q and its timing reason, got %s", cmd, id, result.body)
		}
	}
}

func containsAnyTimingWord(detail string, words []string) bool {
	for _, word := range words {
		if strings.Contains(detail, word) {
			return true
		}
	}
	return false
}

func Test_CUE_493_AnchorsMapFrozenSourceRangesBeforeApplyingOffsets(t *testing.T) {
	root := placementFixture(t, "integrated-scene@2", 4000, 2000)
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=100, end_ms=140)
take.set_mark("knock", start_ms=230)`, "Confirm a line range and an event point on the source take")
	commitIntake(t, root, editScene+`bell = project.sound("bell").audio
scene.place(bell, id="after-line", after=scene.line("opening"), offset_ms=45)
scene.place(bell, id="before-line", before=scene.line("opening"), offset_ms=-25)
scene.place(bell, id="at-marker", at=scene.take("performance").marker("knock"), offset_ms=30)
scene.place(bell, id="fixed", at_ms=200)`, "Place the same sound at each kind of anchor")
	assertPositions := func(wants ...int) {
		t.Helper()
		for i, id := range []string{"after-line", "before-line", "at-marker", "fixed"} {
			if got := placementStart(t, root, id); got != wants[i] {
				t.Errorf("%s starts at %d ms, want %d", id, got, wants[i])
			}
		}
	}
	assertPositions(185, 75, 260, 200)
	replacePerformance(t, root, `audio.concat([
		audio.silence(15),
		scene.take("performance").audio.clip(90,155),
		scene.take("performance").audio.clip(220,250),
		scene.take("performance").audio.clip(300,400)
	])`, "Move the full marks while cutting the source frames that would result from applying offsets before mapping")
	assertPositions(110, 0, 120, 200)
	commitIntake(t, root, editScene+`take = scene.take("performance")
take.set_mark("opening", start_ms=110, end_ms=130)
take.set_mark("knock", start_ms=240)`, "Confirm different positions on the same take without reanchoring placements")
	assertPositions(110, 0, 120, 200)

	other, _ := recordingWAV(t, t.TempDir(), "other.wav", 2, 400*48, 4100)
	commitRecording(t, root, "07", "performance", "other", other)
	commitIntake(t, root, `take = project.take("other")
take.set_mark("opening", start_ms=100, end_ms=140)
take.set_mark("knock", start_ms=230)`, "Give the new take the same marks")
	changed := saveRecordingScript(t, root, "", editScene+`scene.select_take("performance", project.take("other"))`)
	for _, id := range []string{"after-line", "before-line", "at-marker"} {
		assertTimingImpact(t, changed.Impact, id, true)
	}
	receiptOf(t, applyAt(t, root, previewTime, changed.ID, "Select an equally marked take with different audio"))
	commitIntake(t, root, editScene+`scene.placement("after-line").set_position(after=scene.line("opening"), offset_ms=45)
scene.placement("before-line").set_position(before=scene.line("opening"), offset_ms=-25)
scene.placement("at-marker").set_position(at=scene.take("performance").marker("knock"), offset_ms=30)`,
		"Explicitly reanchor to the new take")
	assertPositions(185, 75, 260, 200)
}

func Test_CUE_493_EstimatedCutAndRepeatedAnchorsAreUnresolved(t *testing.T) {
	for _, test := range []struct {
		name, setup, position, edit string
	}{
		{"unconfirmed-line", `project.take("keeper").set_transcript({"segments": [
			{"start_ms":100, "end_ms":140, "text":"The lantern is moving."}
		]})`, `after=scene.line("opening")`, ""},
		{"cut-line", `project.take("keeper").set_mark("opening", start_ms=100, end_ms=140)`, `before=scene.line("opening")`,
			`scene.take("performance").audio.clip(110,300)`},
		{"repeated-line", `project.take("keeper").set_mark("opening", start_ms=100, end_ms=140)`, `after=scene.line("opening")`,
			`audio.concat([scene.take("performance").audio.clip(0,200), scene.take("performance").audio.clip(80,160)])`},
		{"cut-marker", `project.take("keeper").set_mark("knock", start_ms=230)`, `at=scene.take("performance").marker("knock")`,
			`scene.take("performance").audio.clip(0,210)`},
		{"repeated-marker", `project.take("keeper").set_mark("knock", start_ms=230)`, `at=scene.take("performance").marker("knock")`,
			`audio.concat([scene.take("performance").audio.clip(0,250), scene.take("performance").audio.clip(220,250)])`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := placementFixture(t, "integrated-scene@2", 4000, 2000)
			commitIntake(t, root, test.setup, "Prepare source timing")
			change := saveRecordingScript(t, root, "", editScene+fmt.Sprintf(
				`scene.place(project.sound("bell").audio, id=%q, %s)`, test.name, test.position))
			if test.edit != "" {
				assertTimingImpact(t, change.Impact, test.name, false)
				receiptOf(t, applyAt(t, root, previewTime, change.ID, "Place on the confirmed source timing"))
				change = saveRecordingScript(t, root, "", editScene+"scene.set_edit("+test.edit+")")
			}
			assertTimingImpact(t, change.Impact, test.name, true)
			receiptOf(t, applyAt(t, root, previewTime, change.ID, "Save work with an unresolved placement"))
			assertBlockedMixTiming(t, root, test.name, "confirm", "anchor", "cut", "overlap", "repeat", "source", "removed", "duplicat")
		})
	}
}

func Test_CUE_495_FixedTimingFlagsTrackTheDryPerformanceAndExplicitRepairs(t *testing.T) {
	for _, strategy := range []string{"integrated-scene@2", "layered-scene@2"} {
		t.Run(strategy, func(t *testing.T) {
			root := placementFixture(t, strategy, 4000, 2000)
			timed := saveRecordingScript(t, root, "", editScene+`scene.place(project.sound("bell").audio, id="fixed-placement", at_ms=40)
scene.add_envelope(id="fixed-envelope", start_ms=90, end_ms=130, gain_db=-6)`)
			receiptOf(t, applyAt(t, root, previewTime, timed.ID, "Add the two dry-performance timing commitments"))
			others := saveRecordingScript(t, root, "", editScene+`scene.place(project.sound("tap").audio, id="new-sound", at_ms=200)
scene.add_envelope(id="new-envelope", start_ms=250, end_ms=300, gain_db=-3)`)
			for _, id := range []string{"fixed-placement", "fixed-envelope"} {
				assertTimingImpact(t, others.Impact, id, false)
			}
			receiptOf(t, applyAt(t, root, previewTime, others.ID, "Add a second placement and envelope without changing the dry performance"))
			// Remove the newly added objects so the repair assertions isolate the original pair.
			commitIntake(t, root, editScene+`scene.placement("new-sound").remove()
scene.envelope("new-envelope").remove()`, "Isolate the original timing commitments")
			if strategy == "layered-scene@2" {
				first, _ := recordingWAV(t, t.TempDir(), "effect-one.wav", 2, 400*48, 500)
				second, _ := recordingWAV(t, t.TempDir(), "effect-two.wav", 2, 400*48, 700)
				commitRecording(t, root, "07", "knock", "effect-one", first)
				commitRecording(t, root, "07", "knock", "effect-two", second)
				effect := saveRecordingScript(t, root, "", editScene+`scene.select_take("knock", project.take("effect-two"))`)
				for _, id := range []string{"fixed-placement", "fixed-envelope"} {
					assertTimingImpact(t, effect.Impact, id, false)
				}
				receiptOf(t, applyAt(t, root, previewTime, effect.ID, "Change the effect take while preserving the dialogue"))
			}
			var performance string
			if strategy == "integrated-scene@2" {
				performance = `scene.set_edit(scene.edit.audio.gain(-2))`
			} else {
				other, _ := recordingWAV(t, t.TempDir(), "dialogue-two.wav", 2, 400*48, 4300)
				commitRecording(t, root, "07", "performance", "dialogue-two", other)
				performance = `scene.select_take("performance", project.take("dialogue-two"))`
			}
			changed := saveRecordingScript(t, root, "", editScene+performance)
			for _, id := range []string{"fixed-placement", "fixed-envelope"} {
				assertTimingImpact(t, changed.Impact, id, true)
			}
			dryDigest := evalAt[string](t, root, previewTime, selectedPerformance+".digest")
			if dryDigest == "" || strings.Contains(string(changed.Impact), dryDigest) {
				t.Errorf("impact should communicate the timing problem without revealing an input digest to copy, got %s", changed.Impact)
			}
			receiptOf(t, applyAt(t, root, previewTime, changed.ID, "Save the changed performance before reviewing the timing"))
			confirm := saveRecordingScript(t, root, "", editScene+`scene.placement("fixed-placement").confirm_timing()`)
			assertTimingImpact(t, confirm.Impact, "fixed-placement", false)
			assertTimingImpact(t, confirm.Impact, "fixed-envelope", true)
			receiptOf(t, applyAt(t, root, previewTime, confirm.ID, "Confirm the same fixed placement timing"))
			if got := placementStart(t, root, "fixed-placement"); got != 40 {
				t.Errorf("confirming the original position moved the placement to %d ms", got)
			}
			move := saveRecordingScript(t, root, "", editScene+`scene.envelope("fixed-envelope").set(start_ms=95,end_ms=135,gain_db=-6)`)
			assertTimingImpact(t, move.Impact, "fixed-envelope", false)
			receiptOf(t, applyAt(t, root, previewTime, move.ID, "Move the envelope to confirm its timing"))
			if strategy == "layered-scene@2" {
				commitIntake(t, root, editScene+`scene.place(scene.track("knock"), id="knock-position", at_ms=310)`, "Place the selected knock after reviewing timing")
			}
			successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "check"))
		})
	}
}

func Test_CUE_496_UnresolvedAndFlaggedMixesRemainPlayableAndEditable(t *testing.T) {
	t.Run("unresolved anchor preserves last position", func(t *testing.T) {
		root := placementFixture(t, "integrated-scene@2", 4000, 2000)
		commitIntake(t, root, `project.take("keeper").set_mark("opening", start_ms=40, end_ms=80)`, "Mark a line to be cut later")
		commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="anchored", after=scene.line("opening"), offset_ms=10)`, "Place a bell at ninety milliseconds")
		replacePerformance(t, root, `scene.take("performance").audio.clip(90,400)`, "Save an edit that removed the anchored line")
		assertBlockedMixTiming(t, root, "anchored", "cut", "source", "anchor", "removed")
		wav := playbackWAV(t, listenAt(t, root, previewTime, placementScene, "--stereo").Audio)
		assertMixFrame(t, wav, 89, 4000, 4000)
		assertMixFrame(t, wav, 90, 6000, 6000)
		assertMixFrame(t, wav, 150, 4000, 4000)
		commitIntake(t, root, editScene+`scene.placement("anchored").set_position(at_ms=100)`, "Move the placement to a verified absolute position")
		successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))
	})
	t.Run("fixed placement and envelope need separate repair", func(t *testing.T) {
		root := placementFixture(t, "integrated-scene@2", 4000, 2000)
		commitIntake(t, root, editScene+`scene.place(project.sound("bell").audio, id="placed", at_ms=50)
scene.add_envelope(id="duck", start_ms=80, end_ms=120, gain_db=-6)`, "Keep fixed placement and envelope timing")
		replacePerformance(t, root, `scene.edit.audio.gain(-6)`, "Save a changed performance beneath the placement and envelope")
		wav := playbackWAV(t, listenAt(t, root, previewTime, placementScene, "--stereo").Audio)
		assertMixFrame(t, wav, 20, 2004.75, 2004.75)
		assertMixFrame(t, wav, 60, 4004.75, 4004.75)
		assertMixFrame(t, wav, 90, 3004.75, 3004.75)
		assertMixFrame(t, wav, 115, 1004.75, 1004.75)

		// Leave each problem on its own once so an aggregate error or a first
		// failure both have to identify the affected object.
		commitIntake(t, root, editScene+`scene.envelope("duck").confirm_timing()`, "Keep the timed envelope where it is")
		assertBlockedMixTiming(t, root, "placed", "confirm", "timing", "performance")
		commitIntake(t, root, editScene+`scene.placement("placed").set_position(at_ms=60)`, "Move and confirm the placement")
		successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))
		replacePerformance(t, root, `scene.edit.audio.gain(-2)`, "Change the performance again under the two fixed edits")
		commitIntake(t, root, editScene+`scene.placement("placed").confirm_timing()`, "Confirm only the placement again")
		assertBlockedMixTiming(t, root, "duck", "confirm", "timing", "performance")
		commitIntake(t, root, editScene+`scene.envelope("duck").confirm_timing()`, "Explicitly confirm the still-current envelope position")
		successJSON[retainedSceneRender](t, callScript(t, root, "", previewTime, "", "render", placementScene))
	})
}
