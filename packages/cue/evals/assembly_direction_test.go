package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
)

const assemblyDraft = `
p = project.program
edit = p.edit()
`

type assemblyTransitionSpan struct {
	From       string `json:"from"`
	To         string `json:"to"`
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
}

type assemblyManifest struct {
	programManifest
	Transitions []assemblyTransitionSpan `json:"transitions"`
	Placements  []placementView          `json:"placements"`
}

type orphanedAssemblyOverride struct {
	Scene     string `json:"scene"`
	Placement string `json:"placement"`
	From      string `json:"from"`
	To        string `json:"to"`
	Reason    string `json:"reason"`
}

func Test_CUE_130_IndependentProgramEditRendersStereoJoinsAndPlacementTails(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	first, middle, last := f.scenes[0], f.scenes[1], f.scenes[2]
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	const ms = programFramesPerMS
	sound := []int16{1600, 800}
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "motif", programWAV(t, slices.Repeat(sound, 2*ms))))
	host.current = f.current
	baseline := f.check(t)

	lastStart := 7 * ms
	lastEnd := lastStart + len(last.mix)/2
	firstStart := lastEnd - 11*ms
	firstEnd := firstStart + len(first.mix)/2
	middleStart := firstEnd + 23*ms
	middleEnd := middleStart + len(middle.mix)/2
	motifStart := middleStart + 1310*ms
	directEnd := motifStart + 2*ms
	tailEnd := directEnd + 13*ms
	work := assemblyDraft + fmt.Sprintf(`
untouched = p.edit()
original = p.render()
edit["order"] = ["a-last", "01", "z-middle"]
edit["gap_ms"] = 19
edit["gap_before_ms"] = {"a-last": 7, "z-middle": 23}
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "a-last", "to": "01", "overlap_ms": 11}]
edit["placements"] = [
    {"id": "opening", "sound_id": "motif", "at_ms": 2},
    {"id": "coda", "sound_id": "motif", "chapter": "z-middle", "offset_ms": 1310,
     "acoustics": {"reflections": [{"delay_ms": 13, "gain_db": %v, "pan": 0}]}},
]
p.set_edit(edit)
edit["order"][0] = "z-middle"
edit["placements"][1]["offset_ms"] = 0
report(untouched["order"])
report(original)
assembled = p.render()
report(assembled)
listen(assembled.clip_frames(%d, %d), label="Stereo transition")
listen(assembled.clip_frames(%d, %d), label="Chapter effect and program decay")
`, assemblyPins(t, f.scenes...), halfPlacementGainDB, firstStart-1, lastEnd+1, middleEnd-1, tailEnd)

	preview := f.run(t, f.now, work)
	audition := f.readRun(t, preview, "Stereo transition", "Chapter effect and program decay")
	heardTransition := f.export(t, audition.Audio[0].Handle)
	heardDecay := f.export(t, audition.Audio[1].Handle)
	reports := workingPreviewReports(t, preview, 3)
	var originalOrder []string
	var original, audio struct {
		Digest string `json:"digest"`
		Frames int    `json:"frames"`
	}
	requireOK(t, json.Unmarshal(reports[0], &originalOrder))
	requireOK(t, json.Unmarshal(reports[1], &original))
	requireOK(t, json.Unmarshal(reports[2], &audio))
	if !slices.Equal(originalOrder, []string{first.id, middle.id, last.id}) || original.Digest != baseline.Digest {
		t.Fatalf("editing a copy changed an independent edit or render: order %v, digest %s", originalOrder, original.Digest)
	}
	if got := f.check(t); !reflect.DeepEqual(got, baseline) {
		t.Fatalf("preview changed the active program: %+v", got)
	}

	host.commit(t, "assemble-motif", work)
	f.current = host.current
	manifest := checkAssembly(t, f)
	rendered := f.call(t, "render", "program")
	assertLedgerSuccess(t, rendered, f.current)
	var render struct {
		programArtifact
		Manifest         assemblyManifest           `json:"manifest"`
		ChapterArtifacts map[string]programArtifact `json:"chapter_artifacts"`
	}
	requireOK(t, json.Unmarshal(rendered.body, &render))
	if !reflect.DeepEqual(render.Manifest, manifest) || manifest.Digest != audio.Digest || render.Digest != audio.Digest ||
		manifest.Frames != tailEnd || audio.Frames != tailEnd {
		t.Fatalf("preview, check and committed render disagree: audio %+v, check %+v, render %+v", audio, manifest, render)
	}
	wantChapters := []struct {
		scene      programScene
		start, end int
	}{{last, lastStart, lastEnd}, {first, firstStart, firstEnd}, {middle, middleStart, middleEnd}}
	if len(manifest.Chapters) != len(wantChapters) {
		t.Fatalf("want three chapters, got %+v", manifest.Chapters)
	}
	priorChapters := map[string]programChapter{}
	for _, chapter := range baseline.Chapters {
		priorChapters[chapter.Scene] = chapter
	}
	for i, want := range wantChapters {
		got := manifest.Chapters[i]
		prior := priorChapters[want.scene.take.Scene]
		if got.Scene != want.scene.take.Scene || got.StartFrame != want.start || got.EndFrame != want.end ||
			got.DryDigest != prior.DryDigest || got.RenderedDigest != prior.RenderedDigest {
			t.Errorf("chapter %d = %+v, want %s in [%d,%d) with unchanged digests", i, got, want.scene.take.Scene, want.start, want.end)
		}
	}
	if want := (assemblyTransitionSpan{last.take.Scene, first.take.Scene, firstStart, lastEnd}); !slices.Equal(manifest.Transitions, []assemblyTransitionSpan{want}) {
		t.Errorf("transition spans = %+v, want %+v", manifest.Transitions, want)
	}
	assertAssemblyPlacement(t, manifest, "opening", 2*ms, 4*ms, 4*ms)
	assertAssemblyPlacement(t, manifest, "coda", motifStart, directEnd, tailEnd)

	rate, channels, pcm := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	if rate != 48000 || channels != 2 || len(pcm) != 2*tailEnd {
		t.Fatalf("want %d stereo frames at 48 kHz, got %d samples at %d Hz with %d channels", tailEnd, len(pcm), rate, channels)
	}
	for _, chapter := range wantChapters {
		assertListenStereo(t, f.exportArtifact(t, render.ChapterArtifacts[chapter.scene.id]), pcm[2*chapter.start:2*chapter.end])
	}
	want := make([]int16, 2*tailEnd)
	copy(want[2*lastStart:], last.mix)
	copy(want[2*firstStart:], first.mix)
	copy(want[2*middleStart:], middle.mix)
	for frame := 2 * ms; frame < 4*ms; frame++ {
		copy(want[2*frame:], sound)
	}
	for frame := motifStart; frame < directEnd; frame++ {
		for ch, sample := range sound {
			want[2*frame+ch] += sample
		}
	}
	for frame := motifStart + 13*ms; frame < tailEnd; frame++ {
		want[2*frame], want[2*frame+1] = 600, 600
	}
	if !slices.Equal(pcm[:2*firstStart], want[:2*firstStart]) || !slices.Equal(pcm[2*lastEnd:], want[2*lastEnd:]) {
		t.Error("outside the overlap, PCM must preserve exact chapter, gap, placement and decay samples")
	}
	overlap := lastEnd - firstStart
	for i := 0; i < overlap; i++ {
		in, out := math.Sincos(float64(i) / float64(overlap-1) * math.Pi / 2)
		for ch := range 2 {
			expected := out*float64(last.mix[2*(len(last.mix)/2-overlap+i)+ch]) + in*float64(first.mix[2*i+ch])
			if got := pcm[2*(firstStart+i)+ch]; math.Abs(float64(got)-expected) > 1 {
				t.Fatalf("overlap frame %d channel %d = %d, want %.3f within one PCM16 sample", i, ch, got, expected)
			}
		}
	}
	assertListenStereo(t, heardTransition, pcm[2*(firstStart-1):2*(lastEnd+1)])
	assertListenStereo(t, heardDecay, pcm[2*(middleEnd-1):])

	defaultGap := f.run(t, f.now, assemblyDraft+`
edit["gap_before_ms"].pop("z-middle")
p.set_edit(edit)
report(p.render())
`)
	assertLedgerSuccess(t, defaultGap, f.current)
	var fallback struct{ Frames int }
	requireOK(t, json.Unmarshal(workingPreviewReports(t, defaultGap, 1)[0], &fallback))
	if fallback.Frames != tailEnd-(23-19)*ms {
		t.Errorf("removing a per-chapter override should fall back from 23 ms to 19 ms, got %s", defaultGap.body)
	}

	conflict := assemblyDraft + `
edit["gap_before_ms"]["01"] = 1
p.set_edit(edit)
report(p.render())
`
	rejectPlacementApply(t, &host, "gap-and-overlap", conflict, "INVALID_PROGRAM_PLAN", "01")
}

func Test_CUE_131_RejectsInvalidRosterPinsAndTransitionsAtomically(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	baseline := f.check(t)
	prior := f.render(t, "program")
	pins := assemblyPins(t, f.scenes...)
	for _, tc := range []struct{ name, edit, subject string }{
		{"duplicate", `edit["order"] = ["01", "z-middle", "a-last", "01"]`, "01"},
		{"omitted", `edit["order"] = ["01", "a-last"]`, "z-middle"},
		{"missing pin", `edit["dry_pins"] = {}; edit["gap_before_ms"] = {"z-middle": 17}`, "z-middle"},
		{"missing outgoing transition pin", `edit["dry_pins"].pop("01"); edit["transitions"] = [{"from": "01", "to": "z-middle", "overlap_ms": 17}]`, "01"},
		{"missing placement anchor pin", `edit["dry_pins"] = {}; edit["placements"] = [{"id": "bridge", "sound_id": "coda", "chapter": "z-middle", "offset_ms": 17}]`, "z-middle"},
		{"raw digest cannot pin edited dry audio", fmt.Sprintf(`edit["dry_pins"]["z-middle"] = %q; edit["gap_before_ms"] = {"z-middle": 17}`, f.scenes[1].take.Digest), "z-middle"},
		{"overlap exceeds chapter", `edit["transitions"] = [{"from": "01", "to": "z-middle", "overlap_ms": 2000}]`, "z-middle"},
		{"nonadjacent chapters", `edit["transitions"] = [{"from": "01", "to": "a-last", "overlap_ms": 10}]`, "a-last"},
		{"overlaps reuse middle frames", `edit["transitions"] = [{"from": "01", "to": "z-middle", "overlap_ms": 800}, {"from": "z-middle", "to": "a-last", "overlap_ms": 800}]`, "a-last"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := assemblyDraft + "edit[\"dry_pins\"] = " + pins + "\n" + tc.edit + "\np.set_edit(edit)\nreport(p.render())"
			rejectPlacementApply(t, &host, "invalid-edit", work, "INVALID_PROGRAM_PLAN", tc.subject)
		})
	}
	t.Run("dry edit after setting a valid pin", func(t *testing.T) {
		work := assemblyDraft + fmt.Sprintf(`
edit["dry_pins"] = %s
edit["gap_before_ms"] = {"z-middle": 17}
p.set_edit(edit)
middle = project.scene("z-middle")
middle.set_edit(middle.take("performance").audio.clip_frames(12, %d))
report(p.render())
`, pins, f.scenes[1].take.Frames)
		rejectPlacementApply(t, &host, "stale-staged-pin", work, "INVALID_PROGRAM_PLAN", "z-middle")
	})
	if got := f.check(t); !reflect.DeepEqual(got, baseline) {
		t.Errorf("rejected edits changed the active manifest: %+v", got)
	}
	if got := f.render(t, "show", "program"); !reflect.DeepEqual(got, prior) {
		t.Errorf("rejected edits disturbed the saved render: %+v", got)
	}
}

func Test_CUE_131_RetirementRequiresExplicitRemappingAndPreservesComponentReviews(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	unrelated, destination := f.scenes[0], f.scenes[2]
	call := func(args ...string) commandResult { return f.call(t, args...) }
	for _, target := range []string{"script:" + unrelated.id, "voice:dispatcher", unrelated.take.Ref, unrelated.take.Scene} {
		approveTarget(t, f.current, call, target)
	}
	assertLedgerSuccess(t, call(heardReviewArgs(unrelated.take.Ref, unrelated.take.Digest, "Checked the opening words.", 0, 50)...), f.current)
	status := call("status", unrelated.id)
	approval := readApproval(t, f.current, status, unrelated.take.Scene, "approved")
	const opening = `
edit["transitions"] = [{"from": "z-middle", "to": "a-last", "overlap_ms": 15}]
edit["placements"] = [{"id": "bridge", "sound_id": "coda", "chapter": "z-middle", "offset_ms": 105}]
`
	host.commit(t, "bridge-chapters", assemblyDraft+fmt.Sprintf("edit[\"dry_pins\"] = %s\n", assemblyPins(t, f.scenes...))+opening+"p.set_edit(edit)")
	f.current = host.current
	prior := f.render(t, "program")
	assertAssemblyStale(t, f, prior, false)
	host.commit(t, "title-only", `project.brief.update(title="A new working title")`)
	f.current = host.current
	assertAssemblyStale(t, f, prior, false)

	f.membership(t, "retire", "z-middle")
	host.current = f.current
	blocked := f.run(t, f.now, `report(project.program.render())`)
	assertPlaybackFailure(t, blocked, "UNRESOLVED_PROGRAM_OVERRIDE", "(?i)remap|remove")
	assertNoHostedReports(t, blocked)
	assertPlaybackFailure(t, call("program", "--check"), "UNRESOLVED_PROGRAM_OVERRIDE", "(?i)remap|remove")
	assertAssemblyStale(t, f, prior, true)
	impact := f.run(t, f.now, `report(project.impact().summary())`)
	assertLedgerSuccess(t, impact, f.current)
	var orphans struct {
		Overrides []orphanedAssemblyOverride `json:"unresolved_program_overrides"`
	}
	requireOK(t, json.Unmarshal(workingPreviewReports(t, impact, 1)[0], &orphans))
	if !slices.ContainsFunc(orphans.Overrides, func(o orphanedAssemblyOverride) bool {
		return o.Scene == "scene:z-middle" && o.Placement == "bridge" && o.Reason != ""
	}) {
		t.Errorf("impact should identify the orphaned placement: %s", impact.body)
	}
	if !slices.ContainsFunc(orphans.Overrides, func(o orphanedAssemblyOverride) bool {
		return o.Scene == "scene:z-middle" && o.From == "scene:z-middle" && o.To == "scene:a-last" && o.Reason != ""
	}) {
		t.Errorf("impact should identify the orphaned transition: %s", impact.body)
	}

	rejectPlacementApply(t, &host, "include-retired", assemblyDraft+`
edit["order"] = ["01", "z-middle", "a-last"]
edit["transitions"] = []
edit["placements"] = []
edit["dry_pins"].pop("z-middle")
p.set_edit(edit)
report(p.render())
`, "INVALID_PROGRAM_PLAN", "z-middle")
	const shorter = `edit["order"] = ["01", "a-last"]
edit["dry_pins"].pop("z-middle")
`
	rejectPlacementApply(t, &host, "repair-anchor", assemblyDraft+shorter+`edit["transitions"] = []
p.set_edit(edit)
report(p.render())
`, "UNRESOLVED_PROGRAM_OVERRIDE", "bridge")
	const remap = `
edit["transitions"] = []
edit["placements"][0]["chapter"] = "a-last"
p.set_edit(edit)
`
	host.commit(t, "repair-anchor", assemblyDraft+shorter+remap)
	f.current = host.current
	short := checkAssembly(t, f)
	if len(short.Chapters) != 2 || len(short.Transitions) != 0 || short.Chapters[1].Scene != destination.take.Scene {
		t.Fatalf("explicit remap did not assemble the two active chapters: %+v", short)
	}
	start := short.Chapters[1].StartFrame + 105*programFramesPerMS
	assertAssemblyPlacement(t, short, "bridge", start, start+len(f.effect)/2, start+len(f.effect)/2)

	f.membership(t, "restore", "z-middle")
	host.current = f.current
	const restore = `
edit["order"] = ["01", "z-middle", "a-last"]
p.set_edit(edit)
`
	host.commit(t, "restore-chapter", assemblyDraft+restore)
	f.current = host.current
	beforeGap := f.render(t, "program")
	host.commit(t, "space-the-ending", assemblyDraft+`
edit["gap_before_ms"] = {"a-last": 41}
p.set_edit(edit)
`)
	f.current = host.current
	assertAssemblyStale(t, f, beforeGap, true)
	restored := checkAssembly(t, f)
	if len(restored.Chapters) != 3 || restored.Chapters[1].Scene != "scene:z-middle" ||
		restored.Chapters[2].StartFrame-restored.Chapters[1].EndFrame != 41*programFramesPerMS {
		t.Fatalf("restoring the middle chapter did not restore the expected roster and gap: %+v", restored)
	}
	start = beforeGap.Manifest.Chapters[2].StartFrame + (105+41)*programFramesPerMS
	assertAssemblyPlacement(t, restored, "bridge", start, start+len(f.effect)/2, start+len(f.effect)/2)
	status = call("status", unrelated.id)
	if got := readApproval(t, f.current, status, unrelated.take.Scene, "approved"); !reflect.DeepEqual(got, approval) {
		t.Errorf("assembly edit disturbed the unrelated scene approval: %+v, want %+v", got, approval)
	}
	assertReviewCoverageFields(t, status.body, unrelated.take, "partial", 50*programFramesPerMS)
	assertRecordingReport(t, f.current, unrelated.id, call("check", unrelated.id), currentRecording("performance", unrelated.take))
	assertShownRecording(t, call("show", unrelated.take.Ref), unrelated.take)
	if restored.Chapters[0].DryDigest != prior.Manifest.Chapters[0].DryDigest ||
		restored.Chapters[0].RenderedDigest != prior.Manifest.Chapters[0].RenderedDigest {
		t.Error("restoring the roster changed the unrelated chapter's dry or scene mix digest")
	}
	f.exportArtifact(t, prior.programArtifact)
}

func Test_CUE_131_GapChangeChecksIssuesInEachAffectedChapter(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	const establish = `
edit["placements"] = [{"id": "fixed-hit", "sound_id": "coda", "at_ms": 1500}]
p.set_edit(edit)
`
	host.commit(t, "fixed-hit", assemblyDraft+establish)
	f.current = host.current
	before := checkAssembly(t, f)
	const ms = programFramesPerMS
	if len(before.Chapters) != 3 || before.Chapters[1].StartFrame >= 1500*ms || before.Chapters[1].EndFrame <= 1509*ms {
		t.Fatal("fixture must place the fixed sound inside the middle chapter")
	}
	// Leading silence puts the same absolute sound inside chapter 01. The
	// final scene's disputed interval also moves, beyond the sound's extent.
	first := host.fileIssue(t, f.scenes[0].take, "new-overlaid-line", 1099, 1112)
	first = host.choose(t, first, "edit", "agent", "delegated")
	last := host.fileIssue(t, f.scenes[2].take, "shifted-last-line", 75, 90)
	const key = "move-chapters"
	work := assemblyDraft + fmt.Sprintf(`
edit["gap_before_ms"] = {"01": 400}
edit["dry_pins"] = %s
p.set_edit(edit)
`, assemblyPins(t, f.scenes[0]))
	rejectPlacementApply(t, &host, key, work+repairLink(first), "INVALID_REPAIR_LINK", "issue:"+last.ID)
	rejectPlacementApply(t, &host, key, work+repairLink(first)+repairLink(last), "REPAIR_DECISION_REQUIRED", "issue:"+last.ID)
	chosen := host.choose(t, last, "edit", "agent", "delegated")
	rejectPlacementApply(t, &host, key, work+repairLink(first)+repairLink(last), "STALE_ISSUE_VERSION", "issue:"+last.ID)
	rejectPlacementApply(t, &host, key, work+repairLink(chosen), "INVALID_REPAIR_LINK", "issue:"+first.ID)
	if got := checkAssembly(t, f); !reflect.DeepEqual(got, before) {
		t.Fatalf("rejected repairs changed the assembly: %+v", got)
	}
	host.commit(t, key, work+repairLink(first)+repairLink(chosen))
	f.current = host.current
	after := checkAssembly(t, f)
	if len(after.Chapters) != len(before.Chapters) {
		t.Fatalf("a gap edit changed the chapter roster: %+v", after.Chapters)
	}
	for i, chapter := range after.Chapters {
		if chapter.StartFrame-before.Chapters[i].StartFrame != 400*ms || chapter.DryDigest != before.Chapters[i].DryDigest {
			t.Errorf("chapter %s did not move by exactly 400 ms with its dry audio intact: %+v", chapter.Scene, chapter)
		}
	}
	assertAssemblyPlacement(t, after, "fixed-hit", 1500*ms, 1500*ms+len(f.effect)/2, 1500*ms+len(f.effect)/2)
	if after.Chapters[0].EndFrame <= 1509*ms || after.Chapters[1].StartFrame <= 1509*ms {
		t.Errorf("the fixed sound should now be inside chapter 01: %+v", after.Chapters)
	}
}

func assemblyPins(t *testing.T, scenes ...programScene) string {
	t.Helper()
	pins := make(map[string]string, len(scenes))
	for _, scene := range scenes {
		pins[scene.id] = scene.dryDigest
	}
	body, err := json.Marshal(pins)
	requireOK(t, err)
	return string(body)
}

func checkAssembly(t *testing.T, f programFixture) assemblyManifest {
	t.Helper()
	result := f.call(t, "program", "--check")
	assertLedgerSuccess(t, result, f.current)
	var manifest assemblyManifest
	requireOK(t, json.Unmarshal(result.body, &manifest))
	return manifest
}

func assertAssemblyPlacement(t *testing.T, manifest assemblyManifest, id string, start, directEnd, end int) {
	t.Helper()
	i := slices.IndexFunc(manifest.Placements, func(p placementView) bool { return p.ID == id })
	if i < 0 {
		t.Fatalf("placement %q missing from manifest: %+v", id, manifest.Placements)
	}
	got := manifest.Placements[i]
	if got.StartFrame != start || got.DirectEndFrame != directEnd || got.EndFrame != end {
		t.Errorf("placement %s spans = [%d,%d,%d), want start %d, direct end %d and tail end %d",
			id, got.StartFrame, got.DirectEndFrame, got.EndFrame, start, directEnd, end)
	}
}

func assertAssemblyStale(t *testing.T, f programFixture, prior programRender, want bool) {
	t.Helper()
	result := f.call(t, "show", "program")
	assertLedgerSuccess(t, result, f.current)
	var got struct {
		programArtifact
		Stale *bool `json:"stale"`
	}
	requireOK(t, json.Unmarshal(result.body, &got))
	if got.programArtifact != prior.programArtifact || got.Stale == nil || *got.Stale != want {
		t.Errorf("want saved artifact %s with stale=%t, got %s", prior.Ref, want, result.body)
	}
}
