package evals_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func Test_CUE_342_FinishUsesTheExactChapterEndAndCanExtendTheMaster(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	const ms = programFramesPerMS
	sound := slices.Repeat([]int16{1200, -1400}, 2*ms+3)
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "signal", programWAV(t, sound)))
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, "arrange-chapters", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["gap_before_ms"] = {"01": 5, "z-middle": 29}
edit["transitions"] = [{"from": "z-middle", "to": "a-last", "overlap_ms": 11}]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...)))
	f.current = host.current
	base := f.render(t, "render", "program")
	middle, last := base.Manifest.Chapters[1], base.Manifest.Chapters[2]
	if middle.Scene != "scene:z-middle" || last.Scene != "scene:a-last" ||
		middle.EndFrame-last.StartFrame != 11*ms || base.Manifest.Frames != last.EndFrame ||
		middle.EndFrame%ms == 0 || last.EndFrame%ms == 0 {
		t.Fatalf("fixture needs an outgoing overlap and fractional chapter finishes, got %+v", base.Manifest)
	}

	fixedMS := base.Manifest.DurationMS + 100
	host.commit(t, "add-finish-sounds", assemblyDraft+fmt.Sprintf(`
edit["placements"] = [
    {"id": "fixed", "sound_id": "signal", "at_ms": %d},
    {"id": "approach", "sound_id": "signal", "chapter": "z-middle", "anchor": "finish", "offset_ms": -3},
    {"id": "release", "sound_id": "signal", "chapter": "z-middle", "anchor": "finish", "offset_ms": 13},
    {"id": "coda", "sound_id": "signal", "chapter": "a-last", "anchor": "finish", "offset_ms": 950},
]
p.set_edit(edit)
`, fixedMS))
	f.current = host.current
	manifest := checkAssembly(t, f)
	render := f.render(t, "render", "program")
	mastered := f.render(t, "render", "program", "--gain-db", "-6")
	if render.Digest != manifest.Digest || mastered.Digest == render.Digest {
		t.Fatalf("the check must match the ordinary render and gain must change the media digest")
	}
	starts := map[string]int{
		"fixed":    fixedMS * ms,
		"approach": middle.EndFrame - 3*ms,
		"release":  middle.EndFrame + 13*ms,
		"coda":     last.EndFrame + 950*ms,
	}
	wantEnd := starts["coda"] + len(sound)/2
	for _, check := range []struct {
		args   []string
		digest string
	}{
		{[]string{"program", "--check"}, render.Digest},
		{[]string{"check", "program", "--gain-db", "-6"}, mastered.Digest},
	} {
		result := f.call(t, check.args...)
		assertLedgerSuccess(t, result, f.current)
		var got assemblyManifest
		requireOK(t, json.Unmarshal(result.body, &got))
		if got.Digest != check.digest || got.Frames != wantEnd || got.DurationMS != (wantEnd+ms-1)/ms ||
			!reflect.DeepEqual(got.Chapters, base.Manifest.Chapters) {
			t.Fatalf("expected unchanged chapter clocks, frame count %d and render digest %s, got %+v", wantEnd, check.digest, got)
		}
		for id, start := range starts {
			assertAssemblyPlacement(t, got, id, start, start+len(sound)/2, start+len(sound)/2)
		}
	}
	_, _, priorPCM := readListenWAV(t, f.exportArtifact(t, base.programArtifact))
	_, _, mixedPCM := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	if len(mixedPCM) != 2*wantEnd {
		t.Fatalf("exported audio has %d frames, want %d", len(mixedPCM)/2, wantEnd)
	}
	for id, start := range starts {
		if id == "approach" {
			// This sound mixes over the outgoing chapter's overlap. The
			// crossfade and overlay may share one PCM quantization step.
			for i, sample := range sound {
				got := int(mixedPCM[2*start+i])
				want := int(priorPCM[2*start+i]) + int(sample)
				if got < want-1 || got > want+1 {
					t.Fatalf("overlapping sound at frame %d has sample %d, want %d within one PCM16 step", start+i/2, got, want)
				}
			}
			continue
		}
		want := slices.Clone(sound)
		if start < base.Manifest.Frames {
			for i := range want {
				want[i] += priorPCM[2*start+i]
			}
		}
		if !slices.Equal(mixedPCM[2*start:2*start+len(want)], want) {
			t.Errorf("exported stereo samples for %s do not match its placement at frame %d", id, start)
		}
	}
	for frame := starts["fixed"] + len(sound)/2; frame < starts["coda"]; frame++ {
		if mixedPCM[2*frame] != 0 || mixedPCM[2*frame+1] != 0 {
			t.Fatalf("expected silence between the fixed sound and coda, got audio at frame %d", frame)
		}
	}

	edits := programAnchorPlacements(t, f, `
p = project.program
id = p.history()[-1]["id"]
report(p.edit()["placements"])
report(p.at(id)["placements"])
report(p.at(id, "a-last")["placements"])
`, 3)
	if len(edits[0]) != 4 || !reflect.DeepEqual(edits[0], edits[1]) || len(edits[2]) != 1 {
		t.Fatalf("current, saved and chapter-specific edit placements disagree: %+v", edits)
	}
	var closings []map[string]any
	for _, item := range edits[0] {
		switch item["id"] {
		case "fixed":
			if _, exists := item["anchor"]; exists {
				t.Errorf("an absolute placement should have no anchor field, got %+v", item)
			}
		case "approach", "release", "coda":
			if item["anchor"] != "finish" {
				t.Errorf("finish placement lost its anchor on readback: %+v", item)
			}
			if item["id"] == "coda" {
				closings = append(closings, item)
			}
		}
	}
	if !reflect.DeepEqual(edits[2], closings) {
		t.Errorf("chapter-specific history should retain just the coda with its finish anchor, got %+v", edits[2])
	}
}

func Test_CUE_343_FinishFollowsGapOverlapOrderAndRepinnedDryLength(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	middle, last := f.scenes[1], f.scenes[2]
	const offsetMS = 37
	host.commit(t, "anchor-last", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["placements"] = [{"id": "ending", "sound_id": "coda", "chapter": "a-last", "anchor": "finish", "offset_ms": %d}]
p.set_edit(edit)
`, assemblyPins(t, last), offsetMS))
	check := func(wantStart, wantLength int, wantPin string) {
		t.Helper()
		f.current = host.current
		manifest := checkAssembly(t, f)
		i := slices.IndexFunc(manifest.Chapters, func(c programChapter) bool { return c.Scene == last.take.Scene })
		if i < 0 {
			t.Fatalf("missing chapter %s: %+v", last.take.Scene, manifest)
		}
		chapter := manifest.Chapters[i]
		if chapter.StartFrame != wantStart || chapter.EndFrame != wantStart+wantLength || chapter.DryDigest != wantPin {
			t.Fatalf("chapter %+v should cover [%d,%d) with dry digest %s", chapter, wantStart, wantStart+wantLength, wantPin)
		}
		start := chapter.EndFrame + offsetMS*programFramesPerMS
		end := start + len(f.effect)/2
		assertAssemblyPlacement(t, manifest, "ending", start, end, end)
	}

	start := (len(f.scenes[0].mix) + len(middle.mix)) / 2
	length := len(last.mix) / 2
	check(start, length, last.dryDigest)
	host.commit(t, "add-gap", assemblyDraft+`
edit["gap_before_ms"] = {"a-last": 65}
p.set_edit(edit)
`)
	check(start+65*programFramesPerMS, length, last.dryDigest)
	host.commit(t, "replace-gap-with-overlap", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["gap_before_ms"] = {}
edit["transitions"] = [{"from": "z-middle", "to": "a-last", "overlap_ms": 19}]
p.set_edit(edit)
`, assemblyPins(t, middle, last)))
	check(start-19*programFramesPerMS, length, last.dryDigest)
	host.commit(t, "reorder-chapters", assemblyDraft+fmt.Sprintf(`
edit["order"] = ["a-last", "01", "z-middle"]
edit["dry_pins"] = %s
edit["transitions"] = []
p.set_edit(edit)
`, assemblyPins(t, last)))
	check(0, length, last.dryDigest)

	newLength := length - 17*programFramesPerMS - 2
	cut := fmt.Sprintf(`
scene = project.scene("a-last")
scene.set_edit(scene.take("performance").audio.clip_frames(0, %d))
`, newLength)
	rejectPlacementApply(t, &host, "missing-dry-pin", assemblyDraft+`
edit["dry_pins"] = {}
p.set_edit(edit)
`, "INVALID_PROGRAM_PLAN", last.id)
	rejectPlacementApply(t, &host, "stale-dry-pin", cut+"report(project.program.render())", "INVALID_PROGRAM_PLAN", last.id)
	check(0, length, last.dryDigest)

	newPin := voiceSampleDigest(pcm16WAV(48000, 2, last.mix[:2*newLength]))
	if newPin == last.dryDigest {
		t.Fatal("fixture cut must change the chapter's dry digest")
	}
	host.commit(t, "shorten-and-repin", cut+assemblyDraft+fmt.Sprintf(`
edit["dry_pins"]["a-last"] = %q
p.set_edit(edit)
`, newPin))
	check(0, newLength, newPin)
}

func Test_CUE_344_ExplicitStartKeepsTheSavedEditRenderReviewAndApproval(t *testing.T) {
	f := newApprovedDeliveryFixture(t)
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	last := f.scenes[2]
	const offsetMS = 1380
	host.commit(t, "save-legacy-placement", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["placements"] = [{"id": "closing", "sound_id": "coda", "chapter": "a-last", "offset_ms": %d}]
p.set_edit(edit)
`, assemblyPins(t, last), offsetMS))
	f.current = host.current
	legacy := checkAssembly(t, f)
	chapter := legacy.Chapters[2]
	start := chapter.StartFrame + offsetMS*programFramesPerMS
	end := start + len(f.effect)/2
	assertAssemblyPlacement(t, legacy, "closing", start, end, end)

	render := f.render(t, "render", "program")
	delivery := publishDelivery(t, f, render.Ref)
	call := func(args ...string) commandResult { return f.call(t, args...) }
	assertLedgerSuccess(t, call(heardReviewArgs(delivery.Ref, delivery.Digest, "Heard this exact master.", 0, 100)...), f.current)
	approveTarget(t, f.current, call, delivery.Ref)
	status := call("status")
	approved := readApproval(t, f.current, status, delivery.Ref, "approved")
	history := call("history", "program")
	prior := call("history", delivery.Ref)

	result := host.apply(t, "make-start-explicit", assemblyDraft+`
edit["placements"][0]["anchor"] = "start"
p.set_edit(edit)
`)
	readWorkingCommitAt(t, result, f.current, stagedReason, false, f.now.UnixMilli())
	if got := checkAssembly(t, f); !reflect.DeepEqual(got, legacy) {
		t.Errorf("the explicit start changed a legacy manifest, got %+v, want %+v", got, legacy)
	}
	assertAssemblyStale(t, f, render, false)
	if got := f.render(t, "render", "program"); !reflect.DeepEqual(got, render) {
		t.Errorf("the explicit start changed the saved render identity, got %+v, want %+v", got, render)
	}
	assertEquivalentWorkflowResults(t, history, call("history", "program"))
	assertEquivalentWorkflowResults(t, prior, call("history", delivery.Ref))
	if got := readApproval(t, f.current, call("status"), delivery.Ref, "approved"); !reflect.DeepEqual(got, approved) {
		t.Errorf("the explicit start changed the producer's approval, got %+v, want %+v", got, approved)
	}
	assertDeliveryCoverage(t, f, delivery, render.Manifest.Frames, "partial", 100*programFramesPerMS)

	edits := programAnchorPlacements(t, f, `
p = project.program
id = p.history()[-1]["id"]
report(p.edit()["placements"])
report(p.at(id)["placements"])
report(p.at(id, "a-last")["placements"])
`, 3)
	for _, placements := range edits {
		if len(placements) != 1 || placements[0]["id"] != "closing" || placements[0]["chapter"] != last.id ||
			placements[0]["offset_ms"] != float64(offsetMS) {
			t.Fatalf("expected the preserved chapter placement, got %+v", placements)
		}
		if _, exists := placements[0]["anchor"]; exists {
			t.Errorf("a readback of a start placement should omit the anchor, got %+v", placements[0])
		}
	}
}

func Test_CUE_345_BadAnchorsAndNegativeProgramStartsLeaveTheSavedEditIntact(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	first := f.scenes[0]
	host.commit(t, "save-placement", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["placements"] = [{"id": "keep", "sound_id": "coda", "chapter": "01", "offset_ms": 25}]
p.set_edit(edit)
`, assemblyPins(t, first)))
	f.current = host.current
	before := checkAssembly(t, f)
	render := f.render(t, "render", "program")
	history := f.call(t, "history", "program")
	beforePlacements := programAnchorPlacements(t, f, `report(project.program.edit()["placements"])`, 1)
	tooEarly := -before.Chapters[0].EndFrame/programFramesPerMS - 1

	for _, test := range []struct{ name, timing string }{
		{"unknown string", `"chapter": "01", "anchor": "end", "offset_ms": 8`},
		{"empty string", `"chapter": "01", "anchor": "", "offset_ms": 8`},
		{"none", `"chapter": "01", "anchor": None, "offset_ms": 8`},
		{"non-string", `"chapter": "01", "anchor": True, "offset_ms": 8`},
		{"absolute finish", `"at_ms": 10, "anchor": "finish"`},
		{"absolute start", `"at_ms": 10, "anchor": "start"`},
		{"finish before zero", fmt.Sprintf(`"chapter": "01", "anchor": "finish", "offset_ms": %d`, tooEarly)},
		{"start before zero", `"chapter": "01", "anchor": "start", "offset_ms": -1`},
	} {
		t.Run(test.name, func(t *testing.T) {
			work := assemblyDraft + fmt.Sprintf(`
edit["placements"][0]["offset_ms"] = 35
edit["placements"].append({"id": "bad", "sound_id": "coda", %s})
p.set_edit(edit)
`, test.timing)
			rejectPlacementApply(t, &host, "reject-bad-placement", work, "INVALID_PLACEMENT", "bad")
			after := programAnchorPlacements(t, f, `report(project.program.edit()["placements"])`, 1)
			if !reflect.DeepEqual(after, beforePlacements) {
				t.Errorf("rejected placement changed the saved edit, got %+v, want %+v", after, beforePlacements)
			}
			assertEquivalentWorkflowResults(t, history, f.call(t, "history", "program"))
		})
	}
	if got := checkAssembly(t, f); !reflect.DeepEqual(got, before) {
		t.Errorf("rejected edits changed the renderable program, got %+v, want %+v", got, before)
	}
	assertAssemblyStale(t, f, render, false)

	// The first chapter ends one frame past a millisecond boundary. A
	// slightly less negative offset must remain valid at that first frame.
	start := before.Chapters[0].EndFrame % programFramesPerMS
	if start != 1 {
		t.Fatalf("fixture needs a chapter ending one frame after a whole millisecond, got remainder %d", start)
	}
	host.commit(t, "allow-first-frame", assemblyDraft+fmt.Sprintf(`
edit["placements"][0] = {"id": "edge", "sound_id": "coda", "chapter": "01", "anchor": "finish", "offset_ms": %d}
p.set_edit(edit)
`, tooEarly+1))
	f.current = host.current
	end := start + len(f.effect)/2
	assertAssemblyPlacement(t, checkAssembly(t, f), "edge", start, end, end)
}

func Test_CUE_346_ProgramAndAssemblyHelpExplainTheClosingSound(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"api", "Program"}, {"help", "assemble"}} {
		t.Run(args[0], func(t *testing.T) {
			result := runRecordingCommand(t, args...)
			if result.status != 0 {
				t.Fatalf("cue %v failed outside a project: %s", args, result.body)
			}
			for _, pattern := range []string{
				`(?i)\banchor\b["'\x60]?\s*(?:[:=]|\bto\b)\s*["'\x60]?finish\b`,
				`\bchapter\b`,
				`\boffset_ms\b`,
				`(?is)\b(?:after|past|following|positive)\b.{0,100}\b(?:last|final)\s+(?:scene|chapter)\b|\b(?:last|final)\s+(?:scene|chapter)\b.{0,100}\b(?:after|past|following|positive)\b`,
			} {
				assertWorkflowGuidance(t, result.body, pattern)
			}
		})
	}
}

func programAnchorPlacements(t *testing.T, f programFixture, script string, count int) [][]map[string]any {
	t.Helper()
	result := f.run(t, f.now, script)
	assertLedgerSuccess(t, result, f.current)
	placements := make([][]map[string]any, count)
	for i, report := range workingPreviewReports(t, result, count) {
		requireOK(t, json.Unmarshal(report, &placements[i]))
	}
	return placements
}
