package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	namedScene = "01"
	keptName   = "first-light"
	keepReason = "Keep the quieter delivery.\r\nThe pause before « light » works."
)

type performanceName struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type listedPerformance struct {
	Ref           string            `json:"ref"`
	Take          string            `json:"take"`
	Digest        string            `json:"digest"`
	Origin        string            `json:"origin"`
	SourcePath    string            `json:"source_path"`
	Available     *bool             `json:"available"`
	SceneRevision string            `json:"scene_revision"`
	Names         []performanceName `json:"names"`
}

type performanceCatalog struct {
	Scene     string              `json:"scene"`
	Current   string              `json:"current"`
	Earlier   []listedPerformance `json:"earlier"`
	Matching  []listedPerformance `json:"matching"`
	Auditions []json.RawMessage   `json:"auditions"`
	Sound     []listedPerformance `json:"sound_jobs"`
}

func Test_CUE_066_KeepPinsTheRecordingAndItsHistoricalScript(t *testing.T) {
	f := newNamedPerformanceFixture(t, 1700)
	before := snapshotTree(t, f.root)
	initial := f.catalog(t)
	older := listedTake(t, initial.Earlier, f.first, true)
	newer := listedTake(t, initial.Matching, f.second, true)
	if len(initial.Earlier) != 1 || len(initial.Matching) != 1 || len(initial.Sound) != 1 {
		t.Fatalf("expected one earlier performance, one matching performance and one sound job, got %+v", initial)
	}
	if initial.Auditions == nil || len(initial.Auditions) != 0 {
		t.Errorf("a voice listening sample cannot populate the scene's audition inventory, got %s", initial.Auditions)
	}
	listedTake(t, initial.Sound, f.sound, true)
	if initial.Current != older.Ref || older.Ref == newer.Ref || older.SceneRevision != f.firstScript || newer.SceneRevision != f.secondScript {
		t.Fatalf("catalog must identify the selected raw take and distinct script versions, got %+v", initial)
	}
	assertTree(t, f.root, before)

	// The selected audio still belongs to the earlier script. Keeping it must
	// follow the recording's provenance even though the live script has changed.
	f.keep(t, keptName, "current", keepReason)
	f.keep(t, "brighter-read", newer.Ref, "Keep the new line for comparison.")
	afterKeep := snapshotTree(t, f.root)
	retried := f.call("takes", namedScene, "--keep", keptName, older.Ref, "--reason", keepReason)
	assertLedgerSuccess(t, retried, f.current)
	assertTree(t, f.root, afterKeep)

	for _, req := range [][]string{
		{"--keep", keptName, newer.Ref, "--reason", keepReason},
		{"--keep", "no-reason", newer.Ref, "--reason", " \t"},
		{"--keep", "isolated-effect", initial.Sound[0].Ref, "--reason", keepReason},
	} {
		assertInterviewRejection(t, f.call(append([]string{"takes", namedScene}, req...)...))
		assertTree(t, f.root, afterKeep)
	}

	catalog := f.catalog(t)
	saved := listedTake(t, catalog.Earlier, f.first, true)
	other := listedTake(t, catalog.Matching, f.second, true)
	if catalog.Current != older.Ref || saved.Ref != older.Ref || other.Ref != newer.Ref ||
		saved.SceneRevision != f.firstScript || other.SceneRevision != f.secondScript ||
		!slices.Equal(saved.Names, []performanceName{{keptName, keepReason}}) ||
		!slices.Equal(other.Names, []performanceName{{"brighter-read", "Keep the new line for comparison."}}) {
		t.Fatalf("reopen lost the original references, scripts or saved reasons: %+v", catalog)
	}
	historical := f.call("show", f.first.Scene, "--at", saved.SceneRevision)
	assertInterviewSuccess(t, historical, f.current.Project)
	var document sceneView
	requireOK(t, json.Unmarshal(historical.body, &document))
	if document.Ref != f.first.Scene || !reflect.DeepEqual(document.sceneDocument, f.originalScript) {
		t.Errorf("saved name must recover the original scene document, got %s", historical.body)
	}
	assertBookDocument(t, f.current, f.first.Scene, f.revisedScript, "--project", f.root)
	assertRecordingReport(t, f.current, namedScene, f.call("check", namedScene),
		currentRecording("performance", f.first), currentRecording("chime", f.sound))
	assertDecisions(t, f.current, f.call("history"))
	assertTree(t, f.root, afterKeep)
}

func Test_CUE_066_MissingAndCorruptOriginalsStayUnavailable(t *testing.T) {
	f := newNamedPerformanceFixture(t, 1700)
	f.keep(t, keptName, "current", keepReason)
	initial := f.catalog(t)
	older := listedTake(t, initial.Earlier, f.first, true)
	newer := listedTake(t, initial.Matching, f.second, true)
	firstWAV := pcm16WAV(reelRate, 2, f.firstPCM)
	secondWAV := pcm16WAV(reelRate, 2, f.secondPCM)
	missing := storedRecording(t, f.root, firstWAV)
	corrupt := storedRecording(t, f.root, secondWAV)
	requireOK(t, os.Remove(missing))
	info, err := os.Stat(corrupt)
	requireOK(t, err)
	mode := info.Mode().Perm()
	requireOK(t, os.Chmod(corrupt, mode|0o200))
	secondWAV[len(secondWAV)-1] ^= 1 // Still decodable, with a different digest.
	requireOK(t, os.WriteFile(corrupt, secondWAV, mode))
	requireOK(t, os.Chmod(corrupt, mode))
	// An intact copy at the former incoming path is not the retained original.
	requireOK(t, os.WriteFile(f.first.SourcePath, firstWAV, 0o644))
	projectTree, callerTree := snapshotTree(t, f.root), snapshotTree(t, f.caller)

	listed := f.catalog(t)
	unavailable := listedTake(t, listed.Earlier, f.first, false)
	damaged := listedTake(t, listed.Matching, f.second, false)
	if listed.Current != older.Ref || unavailable.Ref != older.Ref || damaged.Ref != newer.Ref ||
		!slices.Equal(unavailable.Names, []performanceName{{keptName, keepReason}}) {
		t.Fatalf("loss of the original must preserve recording identity and its saved name, got %+v", listed)
	}
	listedTake(t, listed.Sound, f.sound, true)
	for _, selector := range []string{"current", keptName, newer.Ref} {
		result := f.call("takes", namedScene, "--compare", selector+":19:220", "--out", "unavailable.wav")
		assertPlaybackFailure(t, result, "STALE_AUDIO_SOURCE")
	}
	for _, ref := range []string{"current", newer.Ref} {
		assertPlaybackFailure(t, f.call("takes", namedScene, "--keep", "new-name", ref, "--reason", keepReason), "STALE_AUDIO_SOURCE")
	}
	assertTree(t, f.root, projectTree)
	assertTree(t, f.caller, callerTree)
}

func Test_CUE_067_ComparePlaysIndependentNamedAndShortRefWindows(t *testing.T) {
	f := newNamedPerformanceFixture(t, 26200)
	// Exercise the comparison itself before setting up any saved names.
	selected := f.call("takes", namedScene, "--compare", "current:57:211")
	assertLedgerSuccess(t, selected, f.current)
	if view := readBatchReel(t, selected); len(view.Index) != 1 || view.Index[0].SourceDigest != f.first.Digest {
		t.Fatalf("current must play the selected raw performance, got %+v", view.Index)
	}
	f.keep(t, keptName, "current", keepReason)
	catalog := f.catalog(t)
	second := listedTake(t, catalog.Matching, f.second, true)
	request := []string{"takes", namedScene, "--compare", second.Ref + ":731:26191", keptName + ":57:211", "current:943:1291"}
	status, history := f.call("status", namedScene), f.call("history")
	projectTree, callerTree := snapshotTree(t, f.root), snapshotTree(t, f.caller)

	// Export first to capture the comparison labels for both playback paths.
	const output = "performance comparison.wav"
	exportResult := f.call(append(slices.Clone(request), "--out", output)...)
	assertLedgerSuccess(t, exportResult, f.current)
	export := readBatchReel(t, exportResult)
	if len(export.Index) != 3 || export.Path == "" || export.AudioURL != "" {
		t.Fatalf("expected a complete export with three indexed excerpts, got %+v", export.Index)
	}
	for i, token := range []string{second.Ref, keptName, "current"} {
		if label := export.Index[i].Label; !strings.Contains(label, token) {
			t.Errorf("excerpt %d label %q must identify %q", i+1, label, token)
		}
	}
	var pcm []int16
	var index []batchIndexEntry
	type planEntry struct {
		Label string `json:"label"`
		Ref   string `json:"ref"`
		analysisSpan
	}
	var plan []planEntry
	for i, clip := range []struct {
		take recordingView
		pcm  []int16
		analysisSpan
	}{
		{f.second, f.secondPCM, analysisSpan{731, 26191}},
		{f.first, f.firstPCM, analysisSpan{57, 211}},
		{f.first, f.firstPCM, analysisSpan{943, 1291}},
	} {
		label := export.Index[i].Label
		plan = append(plan, planEntry{label, clip.take.Ref, clip.analysisSpan})
		pcm, index = appendStereoReelClip(pcm, index, label, clip.take.Digest, clip.pcm,
			clip.StartMS*reelFramesPerMS, clip.EndMS*reelFramesPerMS)
	}
	if export.SampleRate != reelRate || export.Channels != 2 || export.ReelStartFrame != 0 ||
		export.ReelEndFrame != len(pcm)/2 || !slices.Equal(export.Index, index) || len(export.NextArgs) != 0 {
		t.Errorf("stereo export must identify all three source clocks and reel offsets, got %+v", export)
	}
	assertListenStereo(t, readPlaybackWAV(t, f.caller, output), pcm)

	var pageCount int
	for start, args := 0, f.scoped(request...); start < len(pcm)/6; pageCount++ {
		result := f.reopen(args...)
		assertLedgerSuccess(t, result, f.current)
		page := readBatchReel(t, result)
		end := page.ReelEndFrame
		if page.Page != pageCount+1 || page.ReelStartFrame != start || end <= start || end > len(pcm)/6 || result.stdoutBytes > reelInlineLimit {
			t.Fatalf("invalid page %d covering [%d, %d) in a %d-byte response", page.Page, page.ReelStartFrame, end, result.stdoutBytes)
		}
		assertTermReelPage(t, termReelView{batchReelView: page}, pcm, index, start, end)
		for _, clip := range page.Index {
			if !slices.ContainsFunc(index, func(original batchIndexEntry) bool { return original.Label == clip.Label }) {
				t.Errorf("page changed the original excerpt label %q", clip.Label)
			}
		}
		if end < len(pcm)/6 && len(page.NextArgs) == 0 || end == len(pcm)/6 && len(page.NextArgs) != 0 {
			t.Fatalf("wrong continuation at frame %d: %q", end, page.NextArgs)
		}
		if page.Page > 1 {
			direct := f.call(append(slices.Clone(request), "--page", strconv.Itoa(page.Page))...)
			assertEquivalentWorkflowResults(t, result, direct)
		}
		start, args = end, page.NextArgs
	}
	if pageCount < 2 {
		t.Fatal("the comparison exceeded a compact page and needs a continuation")
	}

	// Rebuild the same reel using the ordinary listening bridge and full take refs.
	body, err := json.Marshal(plan)
	requireOK(t, err)
	bridgePath := filepath.Join(t.TempDir(), "bridge.wav")
	bridge := readBatchReel(t, runReelCommand(t, string(body), f.scoped("listen", "--batch", "-", "--out", bridgePath)...))
	if !slices.Equal(bridge.Index, export.Index) {
		t.Errorf("comparison index differs from the listening bridge: %+v and %+v", export.Index, bridge.Index)
	}
	assertListenStereo(t, readPlaybackWAV(t, filepath.Dir(bridgePath), filepath.Base(bridgePath)), pcm)

	afterExport := snapshotTree(t, f.caller)
	assertPlaybackFailure(t, f.call(append(slices.Clone(request), "--out", output)...), "AUDIO_OUTPUT_EXISTS")
	assertInterviewRejection(t, f.call(append(slices.Clone(request), "--out", "conflict.wav", "--page", "1")...))
	assertTree(t, f.caller, afterExport)
	delete(afterExport, filepath.Join(f.caller, output))
	if !reflect.DeepEqual(afterExport, callerTree) {
		t.Error("comparison changed caller files beyond the requested WAV export")
	}
	assertEquivalentWorkflowResults(t, status, f.call("status", namedScene))
	assertEquivalentWorkflowResults(t, history, f.call("history"))
	assertTree(t, f.root, projectTree)
}

func Test_CUE_067_ReplayOneNameAndRejectAmbiguousOrUnknownSelectors(t *testing.T) {
	f := newNamedPerformanceFixture(t, 1700)
	f.keep(t, keptName, "current", keepReason)
	catalog := f.catalog(t)
	first := listedTake(t, catalog.Earlier, f.first, true)
	second := listedTake(t, catalog.Matching, f.second, true)

	// A fresh process and empty cache, after a listening handle would expire.
	later := playbackFixture{cache: t.TempDir(), now: f.offline.now.Add(2 * time.Hour)}
	result := later.reopen(t, f.caller, later.now, f.scoped("takes", f.first.Scene, "--compare", keptName)...)
	assertLedgerSuccess(t, result, f.current)
	replay := readBatchReel(t, result)
	if replay.Page != 1 || replay.ReelStartFrame != 0 || replay.ReelEndFrame != f.first.DurationMS*16 ||
		len(replay.Index) != 1 || !strings.Contains(replay.Index[0].Label, keptName) || len(replay.NextArgs) != 0 {
		t.Fatalf("replaying a name must identify its whole retained performance, got %+v", replay.Index)
	}
	var pcm []int16
	var index []batchIndexEntry
	pcm, index = appendStereoReelClip(pcm, index, replay.Index[0].Label, f.first.Digest, f.firstPCM, 0, len(f.firstPCM)/2)
	assertTermReelPage(t, termReelView{batchReelView: replay}, pcm, index, 0, len(pcm)/6)

	// Give the current performance a name equal to another take's short ref.
	// Resolution must reject the collision instead of preferring either take.
	f.keep(t, second.Ref, first.Ref, "Use a conflicting label to exercise lookup.")
	projectTree, callerTree := snapshotTree(t, f.root), snapshotTree(t, f.caller)
	for _, tc := range []struct{ selector, code, subject string }{
		{"absent-name:1:30", "PERFORMANCE_NOT_FOUND", "absent-name"},
		{second.Ref + ":1:30", "AMBIGUOUS_PERFORMANCE_REF", second.Ref},
		{first.Ref + ":1:2000", "INVALID_LISTEN_RANGE", first.Ref},
	} {
		failed := f.call("takes", namedScene, "--compare", keptName+":1:30", tc.selector, "--out", "partial.wav")
		assertPlaybackFailure(t, failed, tc.code)
		assertSceneErrorSubject(t, failed, tc.subject)
		var view batchReelView
		requireOK(t, json.Unmarshal(failed.body, &view))
		if view.Path != "" || view.AudioURL != "" || len(view.Index) != 0 {
			t.Errorf("rejected comparison reported partial playback for %q", tc.selector)
		}
	}
	assertTree(t, f.root, projectTree)
	assertTree(t, f.caller, callerTree)
	assertDecisions(t, f.current, f.call("history"))
}

func Test_CUE_067_TakesHelpBypassesBrokenProject(t *testing.T) {
	t.Chdir(t.TempDir())
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	help := runRecordingCommand(t, "help", "takes")
	if help.status != 0 {
		t.Fatalf("expected takes help inside a broken project, got %s", help.body)
	}
	assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "takes", "--help"))
	for _, result := range []commandResult{help, runRecordingCommand(t, "help")} {
		assertWorkflowGuidance(t, result.body, `\btakes\s+<?SCENE\b.*--keep\s+<?NAME>?\s+<?REF\b.*--reason\s+<?TEXT\b`)
		assertWorkflowGuidance(t, result.body, `\btakes\s+<?SCENE\b.*--compare\s+<?REF:START_MS:END_MS\b.*--page\b.*--out\b`)
	}
}

func listedTake(t *testing.T, group []listedPerformance, take recordingView, available bool) listedPerformance {
	t.Helper()
	for _, row := range group {
		if row.Take != take.Ref {
			continue
		}
		if row.Ref == "" || len(row.Ref) >= len(take.Ref) || strings.ContainsAny(row.Ref, "/\\:\t\n ") ||
			row.Digest != take.Digest || row.Origin != take.Origin || row.SourcePath != take.SourcePath ||
			row.Available == nil || *row.Available != available {
			t.Fatalf("catalog must report a short ref and the exact provenance and availability for %s, got %+v", take.Ref, row)
		}
		return row
	}
	t.Fatalf("catalog group lacks %s: %+v", take.Ref, group)
	return listedPerformance{}
}

type namedPerformanceFixture struct {
	root, caller                  string
	current                       projectIdentity
	first, second, sound          recordingView
	firstPCM, secondPCM           []int16
	firstScript, secondScript     string
	originalScript, revisedScript sceneDocument
	offline                       playbackFixture
	reopen                        func(...string) commandResult
}

func newNamedPerformanceFixture(t *testing.T, secondMS int) namedPerformanceFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "layered-scene@1")
	f := namedPerformanceFixture{root: root, current: current, caller: t.TempDir()}
	f.originalScript = readyScene(source)
	f.current = writeBookScene(t, f.current, namedScene, f.originalScript)
	f.firstScript = f.current.Revision
	f.first, f.firstPCM = f.importTake(t, "performance", "dockside-session:first-full-reading", 1400, 4800)
	f.sound, _ = f.importTake(t, "chime", "dockside-session:isolated-chime", 70, 11700)

	voicePath := writeRecordingWAV(t, t.TempDir(), "voice audition.wav", 7330)
	attachment := runRecordingCommand(t, "reference", voicePath, "--voice", "dispatcher", "--purpose", "listening")
	assertInterviewSuccess(t, attachment, f.current.Project)
	f.current = attachment.projectIdentity
	requireOK(t, os.Remove(voicePath))

	f.revisedScript = readyScene(source)
	f.revisedScript.Cues[1].Text = "Can you see both lights past the breakwater?"
	f.revisedScript.Turns[0].Delivery = "Louder, with urgency"
	f.current = writeBookScene(t, f.current, namedScene, f.revisedScript, "--base", f.current.Revision)
	f.secondScript = f.current.Revision
	f.second, f.secondPCM = f.importTake(t, "performance", "dockside-session:second-full-reading", secondMS, -8200)

	requireOK(t, os.Mkdir(filepath.Join(f.caller, ".cue"), 0o755))
	writeStory(t, filepath.Join(f.caller, projectMarker), "{broken")
	f.offline = playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
	f.reopen = func(args ...string) commandResult { return f.offline.reopen(t, f.caller, f.offline.now, args...) }
	return f
}

func (f *namedPerformanceFixture) importTake(t *testing.T, job, id string, durationMS int, amplitude int16) (recordingView, []int16) {
	t.Helper()
	pcm := make([]int16, 2*durationMS*reelFramesPerMS)
	for frame := range len(pcm) / 2 {
		step := frame / 3 % 674
		value := amplitude + int16(min(step, 674-step))
		pcm[2*frame], pcm[2*frame+1] = value-200, value+200
	}
	path := filepath.Join(t.TempDir(), fmt.Sprintf("%s-%d.wav", job, durationMS))
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, pcm), 0o644))
	var take recordingView
	f.current, take = importRecording(t, f.current, path, namedScene, job, id)
	requireOK(t, os.Remove(path))
	return take, pcm
}

func (f namedPerformanceFixture) scoped(args ...string) []string {
	return append([]string{"--project", f.root}, args...)
}

func (f namedPerformanceFixture) call(args ...string) commandResult {
	return f.reopen(f.scoped(args...)...)
}

func (f namedPerformanceFixture) catalog(t *testing.T) performanceCatalog {
	t.Helper()
	result := f.call("takes", namedScene)
	assertLedgerSuccess(t, result, f.current)
	var catalog performanceCatalog
	requireOK(t, json.Unmarshal(result.body, &catalog))
	if catalog.Scene != f.first.Scene {
		t.Fatalf("take catalog must identify %s, got %s", f.first.Scene, result.body)
	}
	return catalog
}

func (f *namedPerformanceFixture) keep(t *testing.T, name, ref, reason string) {
	t.Helper()
	result := f.call("takes", namedScene, "--keep", name, ref, "--reason", reason)
	assertInterviewSuccess(t, result, f.current.Project)
	f.current = result.projectIdentity
}
