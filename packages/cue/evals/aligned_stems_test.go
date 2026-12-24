package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"testing"
)

var alignedStemNames = []string{"dialogue", "effects", "ambience", "music", "unscored", "master"}

type stemArtifact struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
}

type stemManifest struct {
	layeredReport
	Peaks map[string]float64 `json:"peaks"`
}

type stemReceipt struct {
	stemArtifact
	Stems    map[string]stemArtifact `json:"stems"`
	Manifest stemManifest            `json:"manifest"`
}

type exportedStem struct {
	wav []byte
	pcm []int16
}

func Test_CUE_123_StemsKeepAnAlignedDialogueOnlySession(t *testing.T) {
	dialogue := append(layeredDialoguePCM(), 10, -11, 20, -21, 32767, -32768)
	f := newLayeredFixture(t, dialogue)
	draft := f.draft()
	draft.LeadInMS, draft.TailMS = 3, 4
	draft.Gaps = []layeredGap{{Name: "breath", AtMS: 50, DurationMS: 7}}
	m := layeredFrame
	frames := len(dialogue)/2 + m(14)
	exported, manifest := renderStems(t, f, draft, frames)
	want := make([]int16, 2*frames)
	copy(want[2*m(3):], dialogue[:2*m(50)])
	copy(want[2*m(60):], dialogue[2*m(50):])
	for _, name := range []string{"dialogue", "unscored", "master"} {
		assertEditPCM(t, exported[name].pcm, want)
	}
	for _, name := range []string{"effects", "ambience", "music"} {
		assertEditPCM(t, exported[name].pcm, make([]int16, 2*frames))
	}
	assertLayeredDialogueMap(t, manifest.layeredReport, f.dialogue.Digest,
		[4]int{0, m(50), m(3), m(53)}, [4]int{m(50), len(dialogue) / 2, m(60), frames - m(4)})
}

func Test_CUE_123_QuantizedStemsSumExactlyWithAllLayers(t *testing.T) {
	f := newStemScene(t)
	exported, manifest := renderStems(t, f.layeredFixture, f.edit, f.frames)
	want := make([]int16, 2*f.frames)
	copy(want[2*layeredFrame(3):], f.dialoguePCM)
	assertEditPCM(t, exported["dialogue"].pcm, want)

	for _, layer := range f.layers {
		settings := f.edit.Layers[layer.job]
		m := layeredFrame
		start := m(settings.TrimStartMS)
		end := len(layer.pcm)/2 - m(settings.TrimEndMS)
		at := m(settings.OffsetMS)
		assertLayeredLayer(t, manifest.layeredReport, layer.job, layer.take, start, end, at, at+end-start, at+end-start)
		gain := manifest.Layers[layer.job].GainDB
		if gain == nil || math.Abs(*gain-settings.GainDB) > 1e-9 {
			t.Errorf("layer %s gain = %v, want %g dB in its manifest", layer.job, gain, settings.GainDB)
		}
		// All three isolated sources use quarter gain. Their fractional
		// samples make rounding only the final mix disagree with the stems.
		clear(want)
		for i, sample := range layer.pcm[2*start : 2*end] {
			want[2*at+i] = int16(math.Round(float64(sample) / 4))
		}
		assertEditPCM(t, exported[layer.stem].pcm, want)
	}
}

func Test_CUE_123_OverflowLeavesNoStemArtifacts(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		dialogue, hit, second, score int16
	}{
		{name: "effects overflow despite cancellation", dialogue: -10000, hit: 20000, second: 20000, score: 1000},
		{name: "unscored overflows despite music cancellation", dialogue: 20000, hit: 20000, second: 1000, score: -12000},
		{name: "master overflows with safe stems and unscored", dialogue: 12000, hit: 8000, second: 1000, score: 15000},
		{name: "positive full scale exceeds signed PCM16", dialogue: 16384, hit: 16382, second: 1, score: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pcm := func(level int16) []int16 { return slices.Repeat([]int16{level, -level}, layeredFrame(60)) }
			f := newLayeredFixture(t, pcm(tc.dialogue), layeredSoundCue("hit", "sfx"),
				layeredSoundCue("second", "sfx"), layeredSoundCue("score", "music"))
			draft := f.draft()
			for _, input := range []struct {
				job   string
				level int16
			}{{"hit", tc.hit}, {"second", tc.second}, {"score", tc.score}} {
				take := f.importTake(t, input.job, input.job+"-recording", pcm(input.level))
				draft.Layers[input.job] = layeredLayer{AudioSHA256: take.Digest, Anchor: "start"}
			}
			// Establish a playable preview before attempting the overflowing export.
			good := writeLayeredDraft(t, f.draft())
			control := f.call(t, "render", "01", good)
			assertLedgerSuccess(t, control, f.current)
			var prior stemArtifact
			requireOK(t, json.Unmarshal(control.body, &prior))
			bad := writeLayeredDraft(t, draft)
			before := snapshotTree(t, f.root)
			result := f.call(t, "render", "01", bad, "--stems")
			assertMixRejection(t, result, "MIX_OVERLOAD", "scene:01")
			var failure stemReceipt
			requireOK(t, json.Unmarshal(result.body, &failure))
			if failure.Ref != "" || len(failure.Stems) != 0 {
				t.Errorf("overflow exposed artifact references: %s", result.body)
			}
			assertTree(t, f.root, before)
			path := filepath.Join(t.TempDir(), "prior.wav")
			assertLedgerSuccess(t, f.call(t, "export", prior.Ref, path), f.current)
			wav := assertMixWAVDigest(t, mixArtifact{Digest: prior.Digest}, path)
			assertListenStereo(t, wav, pcm(tc.dialogue))
		})
	}
}

func Test_CUE_124_CommittedLayersDriveMasterAndAssemblyAcrossProcesses(t *testing.T) {
	f := newStemScene(t)
	host := f.host(t)
	call := func(args ...string) commandResult { return host.call(t, args...) }

	targets := []string{"script:01", "voice:dispatcher", f.dialogue.Ref}
	jobs := []recordingCheckJob{currentRecording("performance", f.dialogue)}
	takes := []recordingView{f.dialogue}
	for _, layer := range f.layers {
		takes = append(takes, layer.take)
		targets = append(targets, layer.take.Ref)
		jobs = append(jobs, currentRecording(layer.job, layer.take))
	}
	assertRecordingReport(t, host.current, "01", call("check", "01"), jobs...)
	originals := make(map[string][]byte)
	for _, take := range takes {
		originals[take.Ref] = replayStemInput(t, host, take)
	}
	host.commit(t, "initial-layered-mix", setLayeredMix(t, f.edit))
	initialMix := readPlacementMixReview(t, host, "01")
	for _, target := range append(slices.Clone(targets), "scene:01") {
		approveTarget(t, host.current, call, target)
	}
	status := call("status", "01")
	approvals := make(map[string]approvalStatus)
	for _, target := range targets {
		approvals[target] = readApproval(t, host.current, status, target, "approved")
	}
	assertLedgerSuccess(t, call(heardReviewArgs(initialMix.Ref, initialMix.Digest, "Heard the original latch.", 16, 20)...), host.current)

	f.current = host.current
	before, _ := renderStems(t, f.layeredFixture, f.edit, f.frames)
	// Independent explicit-draft preview and active master must agree.
	_, initialPCM := exportMix(t, host.immutableClipFixture, host.master(t))
	assertEditPCM(t, initialPCM, before["master"].pcm)

	updated := f.withEffectGain(0)
	after, _ := renderStems(t, f.layeredFixture, updated, f.frames)
	work := setLayeredMix(t, updated) + `
listen(project.base.scene("01").mix.render(), label="Original mix")
listen(scene.mix.render(), label="Adjusted mix")
report(project.impact().summary())
`
	tree := snapshotTree(t, f.root)
	preview := host.run(t, host.now, work)
	auditions := host.readRun(t, preview, "Original mix", "Adjusted mix").Audio
	assertListenStereo(t, host.export(t, auditions[0].Handle), before["master"].pcm)
	assertListenStereo(t, host.export(t, auditions[1].Handle), after["master"].pcm)
	impact := readWorkingImpactReport(t, workingPreviewReports(t, preview, 1)[0])
	assertImpactSet(t, "changed layer settings", impact.ChangedFields, "layers")
	assertImpactSet(t, "affected scenes", impact.AffectedScenes, "scene:01")
	assertImpactSet(t, "stale decisions", impact.StaleDecisions, "scene:01")
	assertImpactSet(t, "retained approvals", impact.RetainedApprovals, targets...)
	if !slices.Contains(impact.Listening, impactJob{Scene: "scene:01"}) {
		t.Errorf("changed mix must request scene listening, got %+v", impact.Listening)
	}
	assertTree(t, f.root, tree)

	// The commit itself does not request rendering or carry a preview handle.
	host.commit(t, "raise-latch", setLayeredMix(t, updated))
	host.cache = t.TempDir()
	active := readPlacementMixReview(t, host, "01")
	if active.Ref == initialMix.Ref || active.Digest == initialMix.Digest ||
		active.Digest != voiceSampleDigest(after["master"].wav) || active.Status != "unknown" {
		t.Errorf("gain edit did not create a fresh review identity for the new mix: %+v (was %+v)", active, initialMix)
	}
	assertPlacementMixPlayback(t, host, initialMix.Ref, before["master"].pcm)
	assertPlacementMixPlayback(t, host, active.Ref, after["master"].pcm)
	status = call("status", "01")
	readApproval(t, host.current, status, "scene:01", "stale")
	for _, target := range targets {
		if got := readApproval(t, host.current, status, target, "approved"); got.Token != approvals[target].Token {
			t.Errorf("gain edit changed the unrelated approval for %s", target)
		}
	}
	assertRecordingReport(t, host.current, "01", call("check", "01"), jobs...)
	for _, take := range takes {
		if !bytes.Equal(replayStemInput(t, host, take), originals[take.Ref]) {
			t.Errorf("gain edit changed selected recording bytes for %s", take.Ref)
		}
	}

	master := host.master(t) // A new process and an empty audition cache.
	path, pcm := exportMix(t, host.immutableClipFixture, master)
	assertEditPCM(t, pcm, after["master"].pcm)
	if wav := assertMixWAVDigest(t, master, path); !bytes.Equal(wav, after["master"].wav) {
		t.Error("active master differs from the exact adjusted draft")
	}
	assembly := filepath.Join(t.TempDir(), "chapter.star")
	writeStory(t, assembly, stagedScene+`
mix = scene.mix.render()
listen(audio.join([audio.silence(1), mix]), label="Chapter assembly")
`)
	assembled := host.readRun(t, call("run", assembly), "Chapter assembly").Audio[0]
	assertListenStereo(t, host.export(t, assembled.Handle), append(make([]int16, 2*layeredFrame(1)), pcm...))

	for _, name := range alignedStemNames {
		changed := name == "effects" || name == "unscored" || name == "master"
		if equal := bytes.Equal(before[name].wav, after[name].wav); equal == changed {
			t.Errorf("%s WAV byte equality after the effect gain change = %t, want %t", name, equal, !changed)
		}
	}
}

func Test_CUE_124_LayerGainCommitRequiresCurrentRepairChoiceForTheChangedMix(t *testing.T) {
	f := newStemScene(t)
	host := f.host(t)
	host.commit(t, "initial-layered-mix", setLayeredMix(t, f.edit))
	host.changePolicy(t, "consultative")
	original := readPlacementMixReview(t, host, "01")
	file := func(id string, start, end int) editorialIssue {
		t.Helper()
		input := bellIssue(f.dialogue)
		input.ID, input.Ref, input.AudioSHA256, input.Stage = id, original.Ref, original.Digest, original.Stage
		input.StartMS, input.EndMS = start, end
		path := filepath.Join(t.TempDir(), "mix issue.json")
		writeIssueInput(t, path, input)
		return readEditorialIssue(t, host.current, host.call(t, "issue", "01", path))
	}
	affected := file("latch-level", 18, 20)
	adjacent := file("after-latch", 29, 31) // The trimmed latch ends at 29 ms.
	work := setLayeredMix(t, f.withEffectGain(-18))
	const key = "soften-latch"
	subject := "issue:" + affected.ID
	// The draft changes only an isolated effect. Private auditions are still available.
	preview := host.run(t, host.now, work+`listen(scene.mix.render(), label="Softer latch")`)
	host.readRun(t, preview, "Softer latch")
	rejectPlacementApply(t, host, key, work, "INVALID_REPAIR_LINK", subject)
	rejectPlacementApply(t, host, key, repairLink(affected)+work, "REPAIR_DECISION_REQUIRED", subject)
	denied := host.call(t, issueDecisionArgs(affected, "edit", "agent", stagedReason)...)
	assertPlaybackFailure(t, denied, "ISSUE_PRODUCER_REQUIRED")
	assertSceneErrorSubject(t, denied, subject)
	chosen := host.choose(t, affected, "edit", "producer", "consultative")
	rejectPlacementApply(t, host, key, repairLink(affected)+work, "STALE_ISSUE_VERSION", subject)
	host.commit(t, key, repairLink(chosen)+work)
	if changed := readPlacementMixReview(t, host, "01"); changed.Ref == original.Ref || changed.Digest == original.Digest {
		t.Errorf("authorized layer repair did not replace the active mix: %+v", changed)
	}
	if issue := host.issue(t, adjacent.ID); issue.IssueVersion != adjacent.IssueVersion || issue.Resolution != nil {
		t.Errorf("a disjoint issue was changed by the repair: %+v", issue)
	}
}

type stemLayerInput struct {
	job, stem string
	take      recordingView
	pcm       []int16
}

type stemScene struct {
	layeredFixture
	edit        layeredDraft
	dialoguePCM []int16
	frames      int
	layers      []stemLayerInput
}

func newStemScene(t *testing.T) stemScene {
	t.Helper()
	m := layeredFrame
	dialogue := append(layeredDialoguePCM(), 33, -35)
	f := newLayeredFixture(t, dialogue, layeredSoundCue("latch", "sfx"),
		layeredSoundCue("room", "ambience"), layeredSoundCue("score", "music"))
	draft := f.draft()
	draft.LeadInMS, draft.TailMS = 3, 3
	latch := slices.Repeat([]int16{3001, -1801}, m(18))
	latch[0], latch[len(latch)-1] = 28000, -29000
	layers := []stemLayerInput{
		{job: "latch", stem: "effects", pcm: latch},
		{job: "room", stem: "ambience", pcm: slices.Repeat([]int16{2001, -1401}, m(70))},
		{job: "score", stem: "music", pcm: slices.Repeat([]int16{1001, -1001}, m(120)+7)},
	}
	for i := range layers {
		layer := &layers[i]
		layer.take = f.importTake(t, layer.job, layer.job+"-recording", layer.pcm)
		draft.Layers[layer.job] = layeredLayer{AudioSHA256: layer.take.Digest, Anchor: "start", GainDB: 20 * math.Log10(0.25)}
	}
	effect := draft.Layers["latch"]
	effect.OffsetMS, effect.TrimStartMS, effect.TrimEndMS = 16, 2, 3
	draft.Layers["latch"] = effect
	score := draft.Layers["score"]
	score.OffsetMS = 5
	draft.Layers["score"] = score
	return stemScene{f, draft, dialogue, m(128) + 7, layers}
}

func (f stemScene) host(t *testing.T) *stagePerformanceFixture {
	t.Helper()
	return &stagePerformanceFixture{immutableClipFixture{newClipPlayback(t), f.root, f.current, f.dialogue}, f.dialoguePCM}
}

func (f stemScene) withEffectGain(gainDB float64) layeredDraft {
	draft := f.edit
	draft.Layers = maps.Clone(draft.Layers)
	effect := draft.Layers["latch"]
	effect.GainDB = gainDB
	draft.Layers["latch"] = effect
	return draft
}

func setLayeredMix(t *testing.T, draft layeredDraft) string {
	t.Helper()
	// These draft fields are JSON numbers, strings, lists, and dictionaries,
	// which also form a Starlark literal.
	body, err := json.Marshal(draft)
	requireOK(t, err)
	return stagedScene + fmt.Sprintf("scene.mix.set_layers(%s)\n", body)
}

func renderStems(t *testing.T, f layeredFixture, draft layeredDraft, frames int) (map[string]exportedStem, stemManifest) {
	t.Helper()
	result := f.call(t, "render", "01", writeLayeredDraft(t, draft), "--stems")
	assertLedgerSuccess(t, result, f.current)
	var receipt stemReceipt
	requireOK(t, json.Unmarshal(result.body, &receipt))
	manifest := receipt.Manifest
	assertMixSource(t, manifest.mixReport, f.dialogue)
	if manifest.Clock != "chapter" || manifest.SampleRate != 48000 || manifest.Channels != 2 || manifest.Frames != frames {
		t.Errorf("manifest clock = %q at %d Hz, %d channels, %d frames, want chapter at 48000 Hz stereo with %d frames",
			manifest.Clock, manifest.SampleRate, manifest.Channels, manifest.Frames, frames)
	}
	if receipt.Ref == "" || receipt.stemArtifact != receipt.Stems["master"] {
		t.Errorf("the render artifact must identify the same master as stems.master, got %s", result.body)
	}
	exported := make(map[string]exportedStem)
	for _, name := range alignedStemNames {
		artifact := receipt.Stems[name]
		if artifact.Ref == "" || artifact.Digest == "" {
			t.Fatalf("missing exportable %s artifact: %s", name, result.body)
		}
		path := filepath.Join(t.TempDir(), name+".wav")
		assertLedgerSuccess(t, f.call(t, "export", artifact.Ref, path), f.current)
		wav := assertMixWAVDigest(t, mixArtifact{Digest: artifact.Digest}, path)
		pcm := treatmentPCM(t, wav, frames)
		exported[name] = exportedStem{wav, pcm}
		peak := 0
		for _, sample := range pcm {
			peak = max(peak, int(sample), -int(sample))
		}
		if got, ok := manifest.Peaks[name]; !ok || math.Abs(got-float64(peak)/32768) > 1e-9 {
			t.Errorf("%s peak = %g (present: %t), want %g", name, got, ok, float64(peak)/32768)
		}
	}
	for i, dialogue := range exported["dialogue"].pcm {
		unscored := int(dialogue) + int(exported["effects"].pcm[i]) + int(exported["ambience"].pcm[i])
		master := unscored + int(exported["music"].pcm[i])
		if int(exported["unscored"].pcm[i]) != unscored || int(exported["master"].pcm[i]) != master {
			t.Fatalf("frame %d channel %d has unscored/master %d/%d, want exact stem sums %d/%d",
				i/2, i%2, exported["unscored"].pcm[i], exported["master"].pcm[i], unscored, master)
		}
	}
	return exported, manifest
}

func replayStemInput(t *testing.T, host *stagePerformanceFixture, take recordingView) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selected.wav")
	assertLedgerSuccess(t, host.call(t, "listen", take.Ref, "--stereo", "--out", path), host.current)
	return assertMixWAVDigest(t, mixArtifact{Digest: take.Digest}, path)
}
