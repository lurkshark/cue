package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type masterSettings struct {
	GainDB      *float64 `json:"gain_db"`
	PeakLimitDB *float64 `json:"peak_limit_dbfs"`
}

type masterManifest struct {
	assemblyManifest
	masterSettings
	Format   string   `json:"format"`
	PrePeak  *float64 `json:"pre_peak"`
	PostPeak *float64 `json:"post_peak"`
}

type masteredProgram struct {
	programArtifact
	Manifest         masterManifest             `json:"manifest"`
	ChapterArtifacts map[string]programArtifact `json:"chapter_artifacts"`
}

func Test_CUE_139_MasterGainProcessesTheCompleteStereoProgram(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, "stage-master-timeline", assemblyDraft+fmt.Sprintf(`
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "01", "to": "z-middle", "overlap_ms": 10}]
edit["gap_before_ms"] = {"a-last": 5}
edit["placements"] = [{"id": "closing", "sound_id": "coda", "at_ms": 3950}]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...)))
	f.current = host.current

	check := f.check(t)
	plain := readMasteredProgram(t, f, f.call(t, "render", "program"))
	sourceWAV := f.exportArtifact(t, plain.programArtifact)
	_, _, source := readListenWAV(t, sourceWAV)
	if plain.Digest != check.Digest || plain.Manifest.InputRevision != f.current.Revision {
		t.Fatalf("default render changed the assembled WAV digest or lost its input revision: %+v", plain.Manifest)
	}
	assertMasterMeasurements(t, plain.Manifest, 0, 0, source, source)
	lastChapter := plain.Manifest.Chapters[len(plain.Manifest.Chapters)-1]
	if len(plain.Manifest.Transitions) != 1 || lastChapter.EndFrame >= check.Frames ||
		!slices.Equal(source[len(source)-len(f.effect):], f.effect) {
		t.Fatal("fixture needs a stereo transition and a nonempty program-only tail")
	}

	gain := fmt.Sprint(halfPlacementGainDB)
	result := f.call(t, "render", "program", "--gain-db", gain, "--peak-limit", "-9")
	mastered := readMasteredProgram(t, f, result)
	wav := f.exportArtifact(t, mastered.programArtifact)
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != 48000 || channels != 2 || len(pcm) != len(source) || mastered.Digest == plain.Digest {
		t.Fatalf("expected a new WAV with the original %d stereo frames at 48 kHz", len(source)/2)
	}
	assertMasterMeasurements(t, mastered.Manifest, halfPlacementGainDB, -9, source, pcm)
	assertScaledProgram(t, source, pcm, 0.5)
	if !reflect.DeepEqual(mastered.Manifest.Chapters, plain.Manifest.Chapters) ||
		!reflect.DeepEqual(mastered.Manifest.Transitions, plain.Manifest.Transitions) ||
		!reflect.DeepEqual(mastered.Manifest.Placements, plain.Manifest.Placements) {
		t.Errorf("mastering changed the assembly map or its input provenance: %s", result.body)
	}
	for _, chapter := range mastered.Manifest.Chapters {
		id := strings.TrimPrefix(chapter.Scene, "scene:")
		assertListenStereo(t, f.exportArtifact(t, mastered.ChapterArtifacts[id]), pcm[2*chapter.StartFrame:2*chapter.EndFrame])
	}
	if !bytes.Equal(f.exportArtifact(t, plain.programArtifact), sourceWAV) {
		t.Error("mastering replaced the saved unadjusted audio")
	}

	// A compliant ceiling alone must preserve the WAV byte for byte.
	limitOnly := readMasteredProgram(t, f, f.call(t, "render", "program", "--peak-limit", "-3"))
	if limitOnly.Digest != plain.Digest || !bytes.Equal(f.exportArtifact(t, limitOnly.programArtifact), sourceWAV) {
		t.Error("a compliant peak ceiling changed the level")
	}
}

func Test_CUE_139_HostedMasterMatchesTheCLIAndAuditionsTheSameFrames(t *testing.T) {
	f := newProgramFixture(t, "layered-scene@1")
	prior := f.render(t, "program")
	end := prior.Manifest.Frames
	start := end - 51
	history := f.call(t, "history")
	shown := f.call(t, "show", "program")
	preview := f.run(t, f.now, fmt.Sprintf(`
master = project.program.master({"gain_db": 1.5, "peak_limit_dbfs": -1})
report(master)
listen(master.clip_frames(%d, %d), label="Master ending")
`, start, end))
	receipt := f.readRun(t, preview, "Master ending")
	reports := workingPreviewReports(t, preview, 1)
	var hosted programManifest
	requireOK(t, json.Unmarshal(reports[0], &hosted))

	assertEquivalentWorkflowResults(t, shown, f.call(t, "show", "program"))
	assertEquivalentWorkflowResults(t, history, f.call(t, "history"))
	result := f.call(t, "render", "program", "--gain-db", "1.5", "--peak-limit", "-1")
	mastered := readMasteredProgram(t, f, result)
	_, _, source := readListenWAV(t, f.exportArtifact(t, prior.programArtifact))
	_, _, pcm := readListenWAV(t, f.exportArtifact(t, mastered.programArtifact))
	assertMasterMeasurements(t, mastered.Manifest, 1.5, -1, source, pcm)
	assertScaledProgram(t, source, pcm, math.Pow(10, 1.5/20))
	if hosted.Digest != mastered.Digest || hosted.Frames != end || hosted.SampleRate != 48000 || hosted.Channels != 2 {
		t.Errorf("hosted master disagrees with the CLI master: %s", reports[0])
	}
	assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), pcm[2*start:])
}

func Test_CUE_139_InvalidAndUnsafeMasterSettingsLeaveTheLastRenderIntact(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	prior := f.render(t, "program")
	saved := f.call(t, "show", "program")
	before := snapshotTree(t, f.root)
	for _, tc := range []struct {
		name     string
		options  []string
		code     string
		gainHint bool
	}{
		{"overload", []string{"--gain-db", "8"}, "MIX_OVERLOAD", true},
		{"ceiling", []string{"--gain-db", "-2", "--peak-limit", "-8"}, "MASTER_PEAK_LIMIT", true},
		{"nonfinite gain", []string{"--gain-db", "NaN"}, "INVALID_MASTER_PROFILE", true},
		{"gain multiplier overflow", []string{"--gain-db", "1e308"}, "INVALID_MASTER_PROFILE", true},
		{"nonfinite ceiling", []string{"--peak-limit", "+Inf"}, "INVALID_MASTER_PROFILE", false},
		{"above full-scale ceiling", []string{"--peak-limit", "1"}, "INVALID_MASTER_PROFILE", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := f.call(t, append([]string{"render", "program"}, tc.options...)...)
			assertProgramRejection(t, rejected, tc.code, "program")
			if tc.gainHint {
				assertMasterGainRecovery(t, rejected)
			}
			assertEquivalentWorkflowResults(t, saved, f.call(t, "show", "program"))
			assertTree(t, f.root, before)
		})
	}
	for _, tc := range []struct{ name, profile, code string }{
		{"hosted ceiling", `{"peak_limit_dbfs": -8, "gain_db": -2}`, "MASTER_PEAK_LIMIT"},
		{"hosted nonfinite gain", `{"gain_db": float("+inf")}`, "INVALID_MASTER_PROFILE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := `report(project.program.master(` + tc.profile + `))`
			rejected := f.run(t, f.now, script)
			assertProgramRejection(t, rejected, tc.code, "program")
			assertMasterGainRecovery(t, rejected)
			assertNoHostedReports(t, rejected)
			assertTree(t, f.root, before)
		})
	}

	safe := readMasteredProgram(t, f, f.call(t, "render", "program", "--gain-db", "-6", "--peak-limit", "-8"))
	_, _, source := readListenWAV(t, f.exportArtifact(t, prior.programArtifact))
	_, _, pcm := readListenWAV(t, f.exportArtifact(t, safe.programArtifact))
	assertMasterMeasurements(t, safe.Manifest, -6, -8, source, pcm)
	assertScaledProgram(t, source, pcm, math.Pow(10, -6.0/20))
}

var masterGainRecovery = regexp.MustCompile(`\b(lower|reduce|decrease|smaller|attenuate|default|unity|finite)\b|` +
	`(?:--gain-db|gain_db)\s*[:=]?\s*[+-]?[0-9]`)

func assertMasterGainRecovery(t *testing.T, result commandResult) {
	t.Helper()
	var diagnostic struct{ Error struct{ Hint string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	hint := strings.ReplaceAll(strings.ToLower(diagnostic.Error.Hint), "non-finite", "nonfinite")
	if !strings.Contains(hint, "gain") || !masterGainRecovery.MatchString(hint) {
		t.Errorf("expected guidance to lower gain or choose a usable gain value, got %s", result.body)
	}
}

func Test_CUE_140_ExportAndPublicationRecordDifferentEffects(t *testing.T) {
	f := newApprovedDeliveryFixture(t)
	rendered := f.render(t, "render", "program")
	before := f.call(t, "history")
	path := filepath.Join(t.TempDir(), "share.wav")
	assertLedgerSuccess(t, f.call(t, "export", rendered.Ref, path), f.current)
	wav := assertMixWAVDigest(t, mixArtifact{Digest: rendered.Digest}, path)
	assertSceneRejection(t, f.call(t, "export", rendered.Ref, path), "EXPORT_EXISTS")
	got, err := os.ReadFile(path)
	requireOK(t, err)
	if !bytes.Equal(got, wav) {
		t.Error("rejected export overwrote the first copy")
	}
	assertEquivalentWorkflowResults(t, before, f.call(t, "history"))
	assertDeliveryHistory(t, f)
	decisions := readDecisions(t, f.current, before)

	first := publishDelivery(t, f, rendered.Ref)
	assertDeliveryMatchesRender(t, f, first, 0, 0)
	assertDeliveryHistory(t, f, first.Ref)
	shown := readDelivery(t, f, f.call(t, "show", first.Ref))
	if !reflect.DeepEqual(shown, first) {
		t.Errorf("show did not recover the published fact: %+v versus %+v", shown, first)
	}

	// The explicit defaults describe the same settings as the initial invocation.
	equivalent := f.render(t, "render", "program", "--peak-limit", "0", "--gain-db", "0.0")
	if retry := publishDelivery(t, f, equivalent.Ref); !reflect.DeepEqual(retry, first) {
		t.Errorf("equivalent settings created a different delivery fact: %+v versus %+v", retry, first)
	}
	assertDeliveryHistory(t, f, first.Ref)

	// Both renders have identical media bytes. Their ceiling settings still differ.
	otherRender := f.render(t, "render", "program", "--peak-limit", "-1")
	if otherRender.Digest != rendered.Digest {
		t.Fatal("compliant ceiling must preserve the WAV for this duplicate-key check")
	}
	second := publishDelivery(t, f, otherRender.Ref)
	assertDeliveryMatchesRender(t, f, second, 0, -1)
	assertDeliveryHistory(t, f, first.Ref, second.Ref)
	if second.Ref == first.Ref {
		t.Error("different mastering settings reused the original delivery identity")
	}
	if shown := readDelivery(t, f, f.call(t, "show", first.Ref)); !reflect.DeepEqual(shown, first) {
		t.Errorf("the later delivery replaced the first fact: %+v", shown)
	}
	assertDecisions(t, f.current, f.call(t, "history"), decisions...)
}

func Test_CUE_140_PublicationRefusesTemporaryStaleAndDamagedAudio(t *testing.T) {
	f := newApprovedDeliveryFixture(t)
	original := f.render(t, "render", "program")
	first := f.scenes[0]
	draft := writeMixDraft(t, mixDraft{AudioSHA256: first.take.Digest, TailMS: 40,
		Cuts: []mixCut{{Name: "private", GainDB: -3}}})
	preview := readMixArtifact(t, f.immutableClipFixture, f.call(t, "render", first.id, draft), "preview")
	exportMix(t, f.immutableClipFixture, preview)
	assertDeliveryRejection(t, f.call(t, "publish", preview.Ref), "RENDER_NOT_PUBLISHABLE", preview.Ref)
	assertDeliveryHistory(t, f)

	f.membership(t, "retire", f.scenes[1].id)
	assertAssemblyStale(t, f, original, true)
	f.exportArtifact(t, original.programArtifact)
	assertDeliveryRejection(t, f.call(t, "publish", original.Ref), "STALE_PROGRAM_RENDER", original.Ref)
	assertDeliveryHistory(t, f)

	current := f.render(t, "render", "program")
	wav := f.exportArtifact(t, current.programArtifact)
	restore := damageRetainedRecording(t, f.root, wav)
	path := filepath.Join(t.TempDir(), "damaged.wav")
	assertDeliveryRejection(t, f.call(t, "export", current.Ref, path), "RENDER_STORE_FAILED", current.Ref)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("failed verified export left a destination, stat error %v", err)
	}
	assertDeliveryRejection(t, f.call(t, "publish", current.Ref), "RENDER_STORE_FAILED", current.Ref)
	assertDeliveryHistory(t, f)

	restore()
	published := publishDelivery(t, f, current.Ref)
	assertDeliveryMatchesRender(t, f, published, 0, 0)
	assertDeliveryHistory(t, f, published.Ref)
}

func readMasteredProgram(t *testing.T, f programFixture, result commandResult) masteredProgram {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var render masteredProgram
	requireOK(t, json.Unmarshal(result.body, &render))
	if render.Ref == "" || !programWAVDigest(render.Digest) || render.Digest != render.Manifest.Digest {
		t.Fatalf("render must identify a WAV and its manifest, got %s", result.body)
	}
	return render
}

func assertMasterMeasurements(t *testing.T, manifest masterManifest, gain, ceiling float64, before, after []int16) {
	t.Helper()
	assertMasterSettings(t, manifest.masterSettings, gain, ceiling)
	pre, post := programPeak(before), programPeak(after)
	if manifest.PrePeak == nil || manifest.PostPeak == nil ||
		math.Abs(*manifest.PrePeak-pre) > 1.0/32768 || math.Abs(*manifest.PostPeak-post) > 1.0/32768 {
		t.Errorf("expected pre/post peaks %.8f and %.8f, got %+v", pre, post, manifest)
	}
	if manifest.Format != "wav" || manifest.SampleRate != 48000 || manifest.Channels != 2 || manifest.Frames != len(after)/2 {
		t.Errorf("master manifest must report the stereo WAV format and extent, got %+v", manifest)
	}
	if post > math.Pow(10, ceiling/20)+0.5/32768 {
		t.Errorf("exported peak %.8f exceeds the %.2f dBFS ceiling", post, ceiling)
	}
}

func assertMasterSettings(t *testing.T, settings masterSettings, gain, ceiling float64) {
	t.Helper()
	if settings.GainDB == nil || settings.PeakLimitDB == nil ||
		*settings.GainDB != gain || *settings.PeakLimitDB != ceiling {
		t.Errorf("expected recorded gain %.6f dB and ceiling %.6f dBFS, got %+v", gain, ceiling, settings)
	}
}

func assertScaledProgram(t *testing.T, input, output []int16, scale float64) {
	t.Helper()
	if len(input) != len(output) {
		t.Fatalf("sample count changed from %d to %d", len(input), len(output))
	}
	for i, sample := range input {
		want := float64(sample) * scale
		if math.Abs(float64(output[i])-want) > 0.5000001 {
			t.Fatalf("frame %d channel %d = %d, want %.6f within half a PCM16 step", i/2, i%2+1, output[i], want)
		}
	}
}

type publishedDelivery struct {
	programArtifact
	Settings masterSettings `json:"settings"`
	Manifest map[string]any `json:"manifest"`
}

func newApprovedDeliveryFixture(t *testing.T) programFixture {
	t.Helper()
	f := newProgramFixture(t, "integrated-scene@1")
	call := func(args ...string) commandResult { return f.call(t, args...) }
	approveTarget(t, f.current, call, "voice:dispatcher")
	for _, scene := range f.scenes {
		for _, target := range []string{"script:" + scene.id, scene.take.Ref, scene.take.Scene} {
			approveTarget(t, f.current, call, target)
		}
	}
	return f
}

func publishDelivery(t *testing.T, f programFixture, ref string) publishedDelivery {
	t.Helper()
	return readDelivery(t, f, f.call(t, "publish", ref))
}

func readDelivery(t *testing.T, f programFixture, result commandResult) publishedDelivery {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var delivery publishedDelivery
	requireOK(t, json.Unmarshal(result.body, &delivery))
	if id, ok := strings.CutPrefix(delivery.Ref, "delivery:"); !ok || id == "" || !programWAVDigest(delivery.Digest) {
		t.Fatalf("expected a delivery reference and media digest, got %s", result.body)
	}
	return delivery
}

func assertDeliveryMatchesRender(t *testing.T, f programFixture, delivery publishedDelivery, gain, ceiling float64) {
	t.Helper()
	assertMasterSettings(t, delivery.Settings, gain, ceiling)
	shown := f.call(t, "show", "program")
	assertLedgerSuccess(t, shown, f.current)
	var saved struct {
		Digest   string         `json:"digest"`
		Manifest map[string]any `json:"manifest"`
	}
	requireOK(t, json.Unmarshal(shown.body, &saved))
	if delivery.Digest != saved.Digest || len(delivery.Manifest) == 0 || !reflect.DeepEqual(delivery.Manifest, saved.Manifest) {
		t.Errorf("delivery does not preserve the rendered digest and manifest, got %+v, want %s", delivery, shown.body)
	}
}

func assertDeliveryHistory(t *testing.T, f programFixture, refs ...string) {
	t.Helper()
	result := f.call(t, "history")
	assertLedgerSuccess(t, result, f.current)
	var history struct {
		Deliveries []struct{ Ref string } `json:"deliveries"`
	}
	requireOK(t, json.Unmarshal(result.body, &history))
	got := make([]string, 0, len(history.Deliveries))
	for _, entry := range history.Deliveries {
		got = append(got, entry.Ref)
	}
	if !slices.Equal(got, refs) {
		t.Errorf("delivery history = %v, want %v", got, refs)
	}
}

func assertDeliveryRejection(t *testing.T, result commandResult, code, subject string) {
	t.Helper()
	assertSceneRejection(t, result, code)
	assertSceneErrorSubject(t, result, subject)
	var rejected publishedDelivery
	requireOK(t, json.Unmarshal(result.body, &rejected))
	if strings.HasPrefix(rejected.Ref, "delivery:") || len(rejected.Manifest) != 0 {
		t.Errorf("rejected action exposed a delivery fact: %s", result.body)
	}
}
