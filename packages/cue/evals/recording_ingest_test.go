package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_028_ImportedOriginalSurvivesReopen(t *testing.T) {
	mp3, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	// Opposite stereo channels have zero downmixed peak but contain a signal.
	pcm := slices.Repeat([]int16{12000, -12000, -8000, 8000}, 601)
	format, data := pcm16Chunks(48000, 2, pcm)
	wav := riffWAV(wavChunk{"JUNK", []byte("odd")}, format, data)
	for _, tc := range []struct {
		name, file string
		input      []byte
		facts      probeFacts
		tolerance  float64
	}{
		{"wav", "harbor rehearsal.audio", wav, probeFacts{48000, 2, len(pcm) / 2, 26, 12000.0 / 32768, 0}, 1e-9},
		{"mp3", "relay rehearsal.wav", mp3, probeFacts{48000, 2, 127 * 1152, 3048, 0.407, 0.335}, 0.005},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, current, source := sceneBookProject(t, "integrated-scene@1")
			current = writeBookScene(t, current, "01", readyScene(source))
			writeStory(t, tc.file, "Invalid competing file in the project directory.")
			caller := t.TempDir()
			t.Chdir(caller)
			path, err := filepath.Abs(tc.file)
			requireOK(t, err)
			requireOK(t, os.WriteFile(path, tc.input, 0o644))
			original := runRecordingCommand(t, "listen", tc.file, "1", "13", "--stereo")
			digest := fmt.Sprintf("%x", sha256.Sum256(tc.input))
			want := assertListenInterval(t, original, digest, 48000, 48, 624)
			wantAudio := listenAudioURL(t, want.AudioURL)

			scope := []string{"--project", root}
			current, take := importRecording(t, current, tc.file, "01", "performance", "harbor-rehearsal", scope...)
			expectedPath, err := filepath.EvalSymlinks(path)
			requireOK(t, err)
			sourcePath, err := filepath.EvalSymlinks(take.SourcePath)
			if take.Origin != "imported" || !filepath.IsAbs(take.SourcePath) || err != nil || sourcePath != expectedPath ||
				take.Format != tc.name || take.Digest != digest {
				t.Errorf("import did not identify the original format, file, digest and local provenance: %+v", take)
			}
			facts := tc.facts
			if take.SampleRate != facts.sampleRate || take.Channels != facts.channels ||
				take.Frames != facts.frames || take.DurationMS != facts.durationMS ||
				take.Peak == nil || math.Abs(*take.Peak-facts.peak) > tc.tolerance ||
				take.DownmixedPeak == nil || math.Abs(*take.DownmixedPeak-facts.downmixedPeak) > tc.tolerance {
				t.Errorf("want original recording measurements %+v within %g, got %+v", facts, tc.tolerance, take)
			}
			requireOK(t, os.Remove(path))
			storedRecording(t, root, tc.input)
			assertExchangeFile(t, filepath.Join(root, tc.file), "Invalid competing file in the project directory.")

			// Reopen from a different process and caller directory with a same-named file.
			reopenedFrom := t.TempDir()
			writeStory(t, filepath.Join(reopenedFrom, tc.file), "Invalid competing file beside the reopening caller.")
			offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
			before := snapshotTree(t, root)
			show := offline.reopen(t, reopenedFrom, offline.now, append(scope, "show", take.Ref)...)
			assertProjectResult(t, show, current)
			assertShownRecording(t, show, take)
			listen := offline.reopen(t, reopenedFrom, offline.now,
				append(scope, "listen", take.Ref, "1", "13", "--stereo")...)
			got := assertListenInterval(t, listen, digest, 48000, 48, 624)
			_, _, expectedPCM := readListenWAV(t, wantAudio)
			assertListenStereo(t, listenAudioURL(t, got.AudioURL), expectedPCM)
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_028_RecordingHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	help := runRecordingCommand(t, "help")
	for _, tc := range []struct {
		topic []string
		shape string
	}{
		{[]string{"import", "take"}, `\bimport take\s+<?FILE>?\s+--scene\s+<?ID>?\s+--job\s+<?JOB>?\s+--id\s+<?TAKE\b`},
		{[]string{"check"}, `\bcheck\s+<?SCENE\b`},
		{[]string{"show"}, `\bshow\b[^\r\n]*\btake:`},
		{[]string{"listen"}, `\blisten\b[^\r\n]*\btake:`},
	} {
		topic := runRecordingCommand(t, append([]string{"help"}, tc.topic...)...)
		flag := runRecordingCommand(t, append(slices.Clone(tc.topic), "--help")...)
		assertEquivalentWorkflowResults(t, topic, flag)
		assertWorkflowGuidance(t, help.body, tc.shape)
		assertWorkflowGuidance(t, topic.body, tc.shape)
	}
	assertTree(t, root, before)
}

func Test_CUE_029_FirstTakeStaysSelectedForEachJob(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	mediaDir := t.TempDir()
	first := writeRecordingWAV(t, mediaDir, "first.wav", 3200)
	second := writeRecordingWAV(t, mediaDir, "second.wav", 6400)
	effect := writeRecordingWAV(t, mediaDir, "effect.wav", 9600)
	current, raw := importRecording(t, current, first, "01", "performance", "first")
	assertRecordingCheck(t, current, "01", currentRecording("performance", raw), missingRecording("chime"))
	current, alternate := importRecording(t, current, second, "01", "performance", "second")
	current, isolated := importRecording(t, current, effect, "01", "chime", "isolated")
	for _, path := range []string{first, second, effect} {
		requireOK(t, os.Remove(path))
	}
	before := snapshotTree(t, root)
	for _, take := range []recordingView{raw, alternate, isolated} {
		show := runRecordingCommand(t, "show", take.Ref)
		assertProjectResult(t, show, current)
		assertShownRecording(t, show, take)
	}
	assertRecordingCheck(t, current, "01", currentRecording("performance", raw), currentRecording("chime", isolated))
	assertTree(t, root, before)
}

func Test_CUE_029_RejectedTakesLeaveCatalogAndSelectionIntact(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	doc := readyScene(source)
	doc.Cues = append(doc.Cues, sceneCue{ID: "hold", Kind: "pause", Description: "Wait a beat", DurationMS: 100})
	current = writeBookScene(t, current, "01", doc)
	current = writeBookScene(t, current, "next-scene", doc)
	current = assertSceneWrite(t, current, runCommand(t, "add-scene", "waiting-draft", source))
	mediaDir := t.TempDir()
	original := writeRecordingWAV(t, mediaDir, "original.wav", 1200)
	valid := writeRecordingWAV(t, mediaDir, "unregistered.wav", 2400)
	silent := writeRecordingWAV(t, mediaDir, "silent.wav", 0)
	invalid := filepath.Join(mediaDir, "invalid.mp3")
	requireOK(t, os.WriteFile(invalid, silentMP3Frame(false)[:20], 0o644))
	truncated := filepath.Join(mediaDir, "truncated.wav")
	wav, err := os.ReadFile(valid)
	requireOK(t, err)
	requireOK(t, os.WriteFile(truncated, wav[:len(wav)-4], 0o644))

	current, raw := importRecording(t, current, original, "01", "performance", "occupied")
	before := snapshotTree(t, root)
	beforeInputs := snapshotTree(t, mediaDir)
	for _, tc := range []struct{ name, path, scene, job, id, code string }{
		{"ID reused with different audio", valid, "01", "performance", "occupied", ""},
		{"ID reused for another job", original, "01", "chime", "occupied", ""},
		{"ID reused in another scene", original, "next-scene", "performance", "occupied", ""},
		{"missing scene", valid, "absent-scene", "performance", "missing-scene", "SCENE_NOT_FOUND"},
		{"unknown job", valid, "01", "unknown-sound", "bad-job", ""},
		{"dialogue cue used as a job", valid, "01", "answer", "dialogue-id", ""},
		{"pause cue used as a job", valid, "01", "hold", "pause-id", ""},
		{"draft scene", valid, "waiting-draft", "performance", "draft-take", ""},
		{"digital silence", silent, "01", "chime", "silent-take", ""},
		{"undecodable MP3", invalid, "01", "chime", "bad-mp3", "AUDIO_DECODE_FAILED"},
		{"truncated WAV", truncated, "01", "chime", "cut-off", "TRUNCATED_PCM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runRecordingCommand(t, recordingImportArgs(tc.path, tc.scene, tc.job, tc.id)...)
			assertInterviewRejection(t, result)
			if result.Error.Code == "USAGE" || tc.code != "" && result.Error.Code != tc.code {
				t.Errorf("expected a recording diagnostic for %s (code %q if specified), got %s", tc.name, tc.code, result.body)
			}
			assertTree(t, root, before)
			assertTree(t, mediaDir, beforeInputs)
			if tc.id != "occupied" {
				assertInterviewRejection(t, runRecordingCommand(t, "show", "take:"+tc.id))
			}
			show := runRecordingCommand(t, "show", raw.Ref)
			assertProjectResult(t, show, current)
			assertShownRecording(t, show, raw)
			assertRecordingCheck(t, current, "01", currentRecording("performance", raw), missingRecording("chime"))
			assertRecordingCheck(t, current, "next-scene", missingRecording("performance"), missingRecording("chime"))
		})
	}
	current, recovered := importRecording(t, current, valid, "01", "chime", "bad-job")
	assertRecordingCheck(t, current, "01", currentRecording("performance", raw), currentRecording("chime", recovered))
}

func Test_CUE_030_NextOffersRunnableImportForEachMissingJob(t *testing.T) {
	for _, strategy := range []string{"integrated-scene@1", "layered-scene@1"} {
		t.Run(strategy, func(t *testing.T) {
			root, current, source := sceneBookProject(t, strategy)
			current = writeBookScene(t, current, "01", readyScene(source))
			if strategy == "integrated-scene@1" {
				current = writeBookScene(t, current, "closing", readyScene(source))
			}
			caller := t.TempDir()
			t.Chdir(caller)
			initProject(t, ".")
			writeStory(t, projectMarker, "{broken")
			scope := []string{"--project", root}
			input := filepath.Base(writeRecordingWAV(t, caller, "first track.wav", 2670))
			writeStory(t, filepath.Join(root, input), "Invalid competing file in the selected project.")
			before := snapshotTree(t, root)
			checkArgs := append(scope, "check", "01")
			want := []recordingCheckJob{missingRecording("performance")}
			if strategy == "layered-scene@1" {
				want = append(want, missingRecording("chime"))
			}
			assertRecordingReport(t, current, "01", runRecordingCommand(t, checkArgs...), want...)
			args := workflowNext(t, current, scope, `\b(audio|record\w*|take)\b`, `\b(director|agent|you)\b`)
			assertTree(t, root, before)
			current, performance := followRecordingNext(t, current, scope, args, input, "01", "performance", "field-read")
			want[0] = currentRecording("performance", performance)
			assertRecordingReport(t, current, "01", runRecordingCommand(t, checkArgs...), want...)
			input = filepath.Base(writeRecordingWAV(t, caller, "second track.wav", 5430))
			before = snapshotTree(t, root)
			args = workflowNext(t, current, scope, `\b(audio|record\w*|take)\b`, `\b(director|agent|you)\b`)
			assertTree(t, root, before)
			if strategy == "integrated-scene@1" {
				current, closing := followRecordingNext(t, current, scope, args, input, "closing", "performance", "closing-read")
				assertRecordingReport(t, current, "closing", runRecordingCommand(t, append(scope, "check", "closing")...),
					currentRecording("performance", closing))
				return
			}
			current, effect := followRecordingNext(t, current, scope, args, input, "01", "chime", "field-chime")
			want[1] = currentRecording("chime", effect)
			assertRecordingReport(t, current, "01", runRecordingCommand(t, checkArgs...), want...)
		})
	}
}

func Test_CUE_030_CheckReportsAllLayeredJobsWithoutReplacingDamagedSelection(t *testing.T) {
	root, current, source := sceneBookProject(t, "layered-scene@1")
	doc := readyScene(source)
	doc.Cues = append(doc.Cues,
		sceneCue{ID: "wind", Kind: "ambience", Description: "Wind in the rigging", DurationMS: 150},
		sceneCue{ID: "motif", Kind: "music", Description: "One low chord", DurationMS: 200},
		sceneCue{ID: "hold", Kind: "pause", Description: "Wait", DurationMS: 100},
	)
	current = writeBookScene(t, current, "01", doc)
	inputs := t.TempDir()
	performance := writeRecordingWAV(t, inputs, "performance.wav", 1234)
	chime := writeRecordingWAV(t, inputs, "chime.wav", 2345)
	alternate := writeRecordingWAV(t, inputs, "alternate.wav", 3456)
	wind := writeRecordingWAV(t, inputs, "wind.wav", 4567)
	motif := writeRecordingWAV(t, inputs, "motif.wav", 5678)
	current, raw := importRecording(t, current, performance, "01", "performance", "read")
	current, first := importRecording(t, current, chime, "01", "chime", "chime-a")
	current, spare := importRecording(t, current, alternate, "01", "chime", "chime-b")
	current, ambience := importRecording(t, current, wind, "01", "wind", "wind-a")
	healthy := []recordingCheckJob{
		currentRecording("performance", raw), currentRecording("chime", first),
		currentRecording("wind", ambience), missingRecording("motif"),
	}
	before := snapshotTree(t, root)
	assertRecordingCheck(t, current, "01", healthy...)
	assertTree(t, root, before)
	current, music := importRecording(t, current, motif, "01", "motif", "motif-a")
	healthy[3] = currentRecording("motif", music)

	original, err := os.ReadFile(chime)
	requireOK(t, err)
	alternateBytes, err := os.ReadFile(alternate)
	requireOK(t, err)
	replacements := []struct {
		status string
		bytes  []byte
	}{
		{"failed_digest", alternateBytes},
		{"failed_decode", original[:len(original)-4]},
	}
	asset := storedRecording(t, root, original)
	initial := snapshotTree(t, root)
	writeDamagedAsset := func(t *testing.T, data []byte) {
		t.Helper()
		mode := initial[asset].mode.Perm()
		requireOK(t, os.Chmod(asset, mode|0o200))
		requireOK(t, os.WriteFile(asset, data, mode))
		requireOK(t, os.Chmod(asset, mode))
	}
	assertRecordingCheck(t, current, "01", healthy...)
	assertTree(t, root, initial)
	for _, tc := range replacements {
		t.Run(tc.status, func(t *testing.T) {
			writeDamagedAsset(t, tc.bytes)
			before := snapshotTree(t, root)
			beforeInputs := snapshotTree(t, inputs)
			want := slices.Clone(healthy)
			want[1].Status = tc.status
			assertRecordingCheck(t, current, "01", want...)
			assertTree(t, root, before)
			assertTree(t, inputs, beforeInputs)
			unselected := runRecordingCommand(t, "show", spare.Ref)
			assertProjectResult(t, unselected, current)
			assertShownRecording(t, unselected, spare)
		})
	}
	writeDamagedAsset(t, original)
	assertRecordingCheck(t, current, "01", healthy...)
	assertTree(t, root, initial)
}

type recordingView struct {
	Ref           string   `json:"ref"`
	Scene         string   `json:"scene"`
	Job           string   `json:"job"`
	Origin        string   `json:"origin"`
	SourcePath    string   `json:"source_path"`
	Format        string   `json:"format"`
	Digest        string   `json:"digest"`
	SampleRate    int      `json:"sample_rate"`
	Channels      int      `json:"channels"`
	Frames        int      `json:"frames"`
	DurationMS    int      `json:"duration_ms"`
	Peak          *float64 `json:"peak"`
	DownmixedPeak *float64 `json:"downmixed_peak"`
}

func importRecording(t *testing.T, previous projectIdentity, path, scene, job, id string, scope ...string) (projectIdentity, recordingView) {
	t.Helper()
	result := runRecordingCommand(t, append(scope, recordingImportArgs(path, scene, job, id)...)...)
	return readRecordingImport(t, result, previous, scene, job, id)
}

func recordingImportArgs(path, scene, job, id string) []string {
	return []string{"import", "take", path, "--scene", scene, "--job", job, "--id", id}
}

func readRecordingImport(t *testing.T, result commandResult, previous projectIdentity, scene, job, id string) (projectIdentity, recordingView) {
	t.Helper()
	assertInterviewSuccess(t, result, previous.Project)
	take := readRecording(t, result)
	if take.Ref != "take:"+id || take.Scene != "scene:"+scene || take.Job != job {
		t.Fatalf("import must identify take %s, scene %s and job %s, got %s", id, scene, job, result.body)
	}
	return result.projectIdentity, take
}

func readRecording(t *testing.T, result commandResult) recordingView {
	t.Helper()
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	for _, field := range []string{"provider", "provider_receipt", "request", "request_id", "cost"} {
		if value, exists := fields[field]; exists && string(value) != "null" {
			t.Errorf("an imported take has no %s, got %s", field, result.body)
		}
	}
	return take
}

func assertShownRecording(t *testing.T, result commandResult, want recordingView) {
	t.Helper()
	got := readRecording(t, result)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("show %s must preserve import metadata, got %s", want.Ref, result.body)
	}
}

type recordingCheckJob struct {
	Job    string `json:"job"`
	Status string `json:"status"`
	Take   string `json:"take"`
}

func currentRecording(job string, take recordingView) recordingCheckJob {
	return recordingCheckJob{Job: job, Status: "usable", Take: take.Ref}
}

func missingRecording(job string) recordingCheckJob {
	return recordingCheckJob{Job: job, Status: "missing_selection"}
}

func assertRecordingCheck(t *testing.T, current projectIdentity, scene string, want ...recordingCheckJob) {
	t.Helper()
	assertRecordingReport(t, current, scene, runRecordingCommand(t, "check", scene), want...)
}

func assertRecordingReport(t *testing.T, current projectIdentity, scene string, result commandResult, want ...recordingCheckJob) {
	t.Helper()
	var report struct {
		Scene string              `json:"scene"`
		Jobs  []recordingCheckJob `json:"jobs"`
	}
	requireOK(t, json.Unmarshal(result.body, &report))
	if slices.ContainsFunc(want, func(job recordingCheckJob) bool { return job.Status != "usable" }) {
		assertInterviewRejection(t, result)
		if result.Error.Code == "USAGE" {
			t.Errorf("check must diagnose scene input failures, got %s", result.body)
		}
	} else {
		assertProjectResult(t, result, current)
		if result.Error.Code != "" {
			t.Errorf("check must report success when all jobs are usable, got %s", result.body)
		}
	}
	if result.projectIdentity != current || report.Scene != "scene:"+scene || len(report.Jobs) != len(want) {
		t.Fatalf("check must report the selected scene and all %d required jobs at %+v, got %s", len(want), current, result.body)
	}
	for _, job := range want {
		if !slices.Contains(report.Jobs, job) {
			t.Errorf("check must report %+v, got %s", job, result.body)
		}
	}
}

func followRecordingNext(t *testing.T, current projectIdentity, scope, template []string, path, scene, job, id string) (projectIdentity, recordingView) {
	t.Helper()
	args := fillWorkflowArgs(t, template, path, id)
	if !slices.Equal(args, append(scope, recordingImportArgs(path, scene, job, id)...)) {
		t.Fatalf("next must target the missing %s job in scene %s, got %q", job, scene, args)
	}
	return readRecordingImport(t, runRecordingCommand(t, args...), current, scene, job, id)
}

func writeRecordingWAV(t *testing.T, dir, name string, amplitude int16) string {
	t.Helper()
	path := filepath.Join(dir, name)
	pcm := slices.Repeat([]int16{amplitude, 0, -amplitude, 0}, 240)
	requireOK(t, os.WriteFile(path, pcm16WAV(48000, 1, pcm), 0o644))
	return path
}

// Inspect the backing file only to verify exact bytes and inject damage. Locate
// it by its original contents so the eval does not depend on the storage layout.
func storedRecording(t *testing.T, root string, original []byte) string {
	t.Helper()
	var path string
	requireOK(t, filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(name)
		if bytes.Equal(data, original) {
			path = name
			return fs.SkipAll
		}
		return err
	}))
	if path == "" {
		t.Fatal("project did not preserve the exact original media bytes")
	}
	return path
}

func runRecordingCommand(t *testing.T, args ...string) commandResult {
	t.Helper()
	var out, errOut bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(""), &out, &errOut, func(string) string { return "" },
		func() time.Time { return time.UnixMilli(1900000000000) }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
}

type recordingOfflineTransport struct{ t *testing.T }

func (r recordingOfflineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Error("recording ingest attempted an HTTP request")
	return nil, fmt.Errorf("offline recording test rejected %s", req.Method)
}
