package evals_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

type storageUsage struct {
	ProjectBytes  *int64           `json:"project_bytes"`
	PlaybackBytes *int64           `json:"playback_bytes"`
	Usage         map[string]int64 `json:"usage"`
}

func storageAt(t *testing.T, root string, at time.Time, flags ...string) commandResult {
	t.Helper()
	return callScriptWithEnvironment(t, root, "", at, func(name string) string {
		switch name {
		case "XDG_CACHE_HOME", "TMPDIR":
			return os.Getenv(name)
		default:
			return ""
		}
	}, append([]string{"storage"}, flags...)...)
}

func readStorageUsage(t *testing.T, result commandResult) storageUsage {
	t.Helper()
	usage := successJSON[storageUsage](t, result)
	if usage.ProjectBytes == nil || usage.PlaybackBytes == nil || len(usage.Usage) == 0 {
		t.Fatalf("storage must report project bytes, parts and separate playback bytes: %s", result.body)
	}
	var sum int64
	for part, size := range usage.Usage {
		if size < 0 {
			t.Errorf("%s has a negative byte count: %d", part, size)
		}
		sum += size
	}
	if sum != *usage.ProjectBytes {
		t.Errorf("project bytes = %d, parts sum to %d: %+v", *usage.ProjectBytes, sum, usage.Usage)
	}
	return usage
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	requireOK(t, err)
	return info.Size()
}

func projectDataBytes(t *testing.T, root string) int64 {
	t.Helper()
	var files []fs.FileInfo
	var total int64
	requireOK(t, filepath.WalkDir(filepath.Join(root, ".cue"), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(files, func(seen fs.FileInfo) bool { return os.SameFile(seen, info) }) {
			files = append(files, info)
			total += info.Size()
		}
		return nil
	}))
	return total
}

func Test_CUE_654_StorageCountsHardLinksOnceAndPlaybackSeparately(t *testing.T) {
	root, loose := performanceEditProject(t)
	wantFirst := projectDataBytes(t, root)
	first := readStorageUsage(t, storageAt(t, root, previewTime))
	if *first.ProjectBytes != wantFirst {
		t.Errorf("initial project total is %d bytes, want %d bytes on disk", *first.ProjectBytes, wantFirst)
	}
	path := writeScriptInput(t, filepath.Join(root, ".cue"), "notes.extra", bytes.Repeat([]byte("unclassified"), 81))
	requireOK(t, os.Link(path, filepath.Join(root, ".cue", "notes.alias")))
	data, err := os.ReadFile(loose)
	requireOK(t, err)
	retained := findRetainedAudio(t, root, data)
	requireOK(t, os.Link(retained[0], filepath.Join(root, ".cue", "recording.alias")))
	page := listenAt(t, root, previewTime, "take:keeper", "--start", "15", "--end", "37")
	playback := playbackPath(t, page.Audio)
	writeScriptInput(t, filepath.Dir(playback), "notes.txt", []byte("caller-owned, never returned for playback"))
	wantNext := projectDataBytes(t, root)
	next := readStorageUsage(t, storageAt(t, root, previewTime))
	if *next.ProjectBytes != wantNext {
		t.Errorf("project total with aliases is %d bytes, want %d distinct bytes on disk", *next.ProjectBytes, wantNext)
	}
	if got := next.Usage["other"] - first.Usage["other"]; got != fileSize(t, path) {
		t.Errorf("one file with two names added %d other bytes, want %d", got, fileSize(t, path))
	}
	if next.Usage["recordings"] != first.Usage["recordings"] {
		t.Errorf("a second name changed the recording byte count from %d to %d", first.Usage["recordings"], next.Usage["recordings"])
	}
	if *next.PlaybackBytes != fileSize(t, playback) || *first.PlaybackBytes != 0 {
		t.Errorf("returned playback must be reported separately, want %d bytes after none, got %d after %d",
			fileSize(t, playback), *next.PlaybackBytes, *first.PlaybackBytes)
	}
}

func Test_CUE_654_StorageToleratesFilesDisappearingDuringMeasurement(t *testing.T) {
	root := t.TempDir()
	initProject(t, root)
	dir := filepath.Join(root, ".cue")
	listeningCache(t)
	const fileCount = 100
	paths := make([]string, fileCount)
	for i := range paths {
		paths[i] = writeScriptInput(t, dir, fmt.Sprintf("transient-%03d", i), []byte("temporary"))
	}
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		for {
			for _, path := range paths {
				if err := os.Remove(path); err != nil {
					done <- err
					return
				}
				if err := os.WriteFile(path, []byte("temporary"), 0o600); err != nil {
					done <- err
					return
				}
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
			}
		}
	}()
	defer func() {
		close(stop)
		requireOK(t, <-done)
	}()
	for range 6 {
		readStorageUsage(t, storageAt(t, root, previewTime))
	}
}

func Test_CUE_655_StorageReportsDistinctPartsAndLeavesUnknownFiles(t *testing.T) {
	root := recordedProgram(t, 1)
	layeredSound(t, root, "bell", 40, layeredStereo(3100, -1300))
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(10, 250))`, "Keep a separate edit")
	renderProgram(t, root)
	initial := readStorageUsage(t, storageAt(t, root, previewTime))
	for _, part := range []string{"recordings", "sounds", "edits", "renders", "finished_parts", "catalog"} {
		size, exists := initial.Usage[part]
		if !exists || size == 0 && part != "edits" {
			t.Errorf("report must give %s its own part and count the retained bytes: %+v", part, initial.Usage)
		}
	}
	sentinel := []byte("An unknown file resembling a disposable part")
	unknown := writeScriptInput(t, filepath.Join(root, ".cue"), "finished-parts-notes.bin", sentinel)
	result := storageAt(t, root, previewTime)
	usage := readStorageUsage(t, result)
	if got := usage.Usage["other"] - initial.Usage["other"]; got != int64(len(sentinel)) {
		t.Errorf("unknown bytes must count as other, got %d more other bytes", got)
	}
	if containsDeliveryRecord(result.body, func(entry map[string]any) bool {
		return (entry["safe_to_delete"] == true || entry["recomputable"] == true) &&
			(containsValue(entry, "other") || containsValue(entry, filepath.Base(unknown)))
	}) {
		t.Errorf("storage described an unknown file as safe to delete: %s", result.body)
	}
	successJSON[json.RawMessage](t, storageAt(t, root, previewTime, "--clear"))
	got, err := os.ReadFile(unknown)
	requireOK(t, err)
	if !bytes.Equal(got, sentinel) {
		t.Errorf("clear changed the unknown file to %q", got)
	}
}

func Test_CUE_656_StorageAndVerificationAreReadOnlyAndDoNotFollowLinks(t *testing.T) {
	root, input := performanceEditProject(t)
	data, err := os.ReadFile(input)
	requireOK(t, err)
	outside := t.TempDir()
	external := writeScriptInput(t, outside, "external.wav", data)
	initial := readStorageUsage(t, storageAt(t, root, previewTime))
	unrelated := writeScriptInput(t, root, "caller-files", bytes.Repeat([]byte{0x41}, 12345))
	requireOK(t, os.Symlink(outside, filepath.Join(root, ".cue", "external-directory")))
	requireOK(t, os.Symlink(unrelated, filepath.Join(root, ".cue", "external-file")))

	// The linked target contains the original bytes, so verification can report
	// damage here only if the link never counts as a verified recording.
	paths := findRetainedAudio(t, root, data)
	for _, path := range paths {
		requireOK(t, os.Remove(path))
		requireOK(t, os.Symlink(external, path))
	}
	cacheParent := t.TempDir()
	cache := filepath.Join(cacheParent, "absent-cache")
	t.Setenv("XDG_CACHE_HOME", cache)
	baseline := snapshotTree(t, root)
	modified := make(map[string]time.Time, len(baseline))
	for path := range baseline {
		info, err := os.Lstat(path)
		requireOK(t, err)
		modified[path] = info.ModTime()
	}
	externalBaseline := snapshotTree(t, outside)
	cacheBaseline := snapshotTree(t, cacheParent)
	assertOutsideUnread := watchOutsideStorageAccess(t, outside, external, unrelated)
	usage := readStorageUsage(t, storageAt(t, root, previewTime))
	assertOutsideUnread()
	if *usage.ProjectBytes > *initial.ProjectBytes || usage.Usage["other"] != initial.Usage["other"] {
		t.Errorf("storage counted bytes by following links: before %+v, after %+v", initial.Usage, usage.Usage)
	}
	result := storageAt(t, root, previewTime, "--verify")
	assertOutsideUnread()
	for _, path := range paths {
		assertStorageProblem(t, result, root, path, "damaged", "take:keeper")
	}
	assertTree(t, root, baseline)
	assertTree(t, outside, externalBaseline)
	assertTree(t, cacheParent, cacheBaseline)
	for path, timeBefore := range modified {
		info, err := os.Lstat(path)
		requireOK(t, err)
		if !info.ModTime().Equal(timeBefore) {
			t.Errorf("read-only storage changed the modification time of %q", path)
		}
	}

	// A symlink at Cue's playback directory may never cause a scan outside it.
	playbackRoot := listeningCache(t)
	cached := playbackPath(t, listenAt(t, root, previewTime, input, "--start", "5", "--end", "15").Audio)
	playbackDir := filepath.Dir(cached)
	if !strings.HasPrefix(playbackDir, playbackRoot+string(filepath.Separator)) {
		t.Fatalf("playback must have a dedicated directory under the cache root, got %q", playbackDir)
	}
	externalPlayback := filepath.Join(outside, "relocated-playback")
	requireOK(t, os.Rename(playbackDir, externalPlayback))
	requireOK(t, os.Symlink(externalPlayback, playbackDir))
	before := snapshotTree(t, playbackRoot)
	externalBaseline = snapshotTree(t, outside)
	assertPlaybackUnread := watchOutsideStorageAccess(t, externalPlayback, filepath.Join(externalPlayback, filepath.Base(cached)))
	report := readStorageUsage(t, storageAt(t, root, previewTime))
	assertPlaybackUnread()
	if *report.PlaybackBytes != 0 {
		t.Errorf("storage followed a linked playback directory and counted %d bytes", *report.PlaybackBytes)
	}
	verification := storageAt(t, root, previewTime, "--verify")
	assertPlaybackUnread()
	for _, path := range paths {
		assertStorageProblem(t, verification, root, path, "damaged", "take:keeper")
	}
	assertTree(t, playbackRoot, before)
	assertTree(t, outside, externalBaseline)
}

type storageOriginal struct {
	paths  []string
	status string
	uses   []string
}

func fileWithNewWAV(t *testing.T, root string, before map[string]bool) []string {
	t.Helper()
	var paths []string
	for file := range deliveryProjectFiles(t, root) {
		if !before[file] && filepath.Ext(file) == ".wav" {
			paths = append(paths, file)
		}
	}
	if len(paths) != 1 {
		t.Fatalf("expected one newly retained WAV, got %q", paths)
	}
	return paths
}

func verificationFixture(t *testing.T) (string, []storageOriginal) {
	t.Helper()
	root := recordedProgram(t, 1)
	alternate := takeForDelivery(t, root, "07", "unselected", 400, 5900)
	commitIntake(t, root, addProgramScene("08", ""), "Add a chapter to retire")
	retired := takeForDelivery(t, root, "08", "retired-reading", 400, 5200)
	commitIntake(t, root, `project.scene("08").retire("Save for a later cut")`, "Retire the chapter without removing its audio")

	soundWAV, sound := recordingWAV(t, t.TempDir(), "bell.wav", 2, 48*40, 1777)
	soundChange := saveRecordingScript(t, root, "", `project.add_sound("bell", files["clip"].audio)
project.add_sound("chime", files["clip"].audio)`, "clip="+soundWAV)
	receiptOf(t, applyAt(t, root, previewTime, soundChange.ID, "Keep the same bytes under two separate sound identities"))
	refWAV, reference := recordingWAV(t, t.TempDir(), "voice.wav", 2, 48*2500, 3333)
	ref := stageKeeperReference(t, root, refWAV)
	receiptOf(t, applyGenerationPermissions(t, root, ref.ID, "Keep the permitted voice reference", "keeper"))

	commitIntake(t, root, editScene+`scene.set_edit(audio.concat([scene.edit.audio.clip(5, 210), project.sound("bell").audio]))`, "Keep a distinct composite edit")
	fileIssue(t, root, "stored-evidence", editExpression+".audio", 9, 31, "")
	beforeIssue := deliveryProjectFiles(t, root)
	issueAudio := oneListeningEntry(t, root, `listen(project.issue("stored-evidence").audio)`)
	_, heard := attestHeard(t, root, previewTime, issueAudio.ID, "The frozen evidence shows the abrupt entrance")
	evidence := fileWithNewWAV(t, root, beforeIssue)
	readDeliverySummary(t, checkProgram(t, root))
	beforeRender := deliveryProjectFiles(t, root)
	render := programRenderRef(t, renderProgram(t, root))
	renderFiles := fileWithNewWAV(t, root, beforeRender)
	return root, []storageOriginal{
		{paths: alternate, status: "damaged", uses: []string{"take:unselected"}},
		{paths: retired, status: "missing", uses: []string{"take:retired-reading"}},
		{paths: findRetainedAudio(t, root, sound), status: "damaged", uses: []string{"sound:bell", "sound:chime"}},
		{paths: findRetainedAudio(t, root, reference), status: "missing", uses: []string{"voice:keeper"}},
		{paths: evidence, status: "damaged", uses: []string{heard.ID}},
		{paths: renderFiles, status: "missing", uses: []string{render}},
	}
}

func storageProblemPath(candidate any, root, want string) bool {
	path, ok := candidate.(string)
	if !ok || path == "" {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return filepath.Clean(path) == want
}

func assertStorageProblem(t *testing.T, result commandResult, root, want, status string, uses ...string) {
	t.Helper()
	if !containsDeliveryRecord(result.body, func(row map[string]any) bool {
		if !storageProblemPath(row["path"], root, want) || !containsValue(row, status) {
			return false
		}
		for _, ref := range uses {
			if !hasGuidance(marshalCopyEval(t, row), regexp.MustCompile(regexp.QuoteMeta(ref))) {
				return false
			}
		}
		return true
	}) {
		t.Errorf("expected %s problem for %s naming %v in one diagnostic: %s", status, want, uses, result.body)
	}
}

func moveVerificationFixture(t *testing.T, root string, originals []storageOriginal) string {
	t.Helper()
	moved := filepath.Join(t.TempDir(), "moved production")
	requireOK(t, os.Rename(root, moved))
	for _, original := range originals {
		for i, path := range original.paths {
			rel, err := filepath.Rel(root, path)
			requireOK(t, err)
			original.paths[i] = filepath.Join(moved, rel)
		}
	}
	return moved
}

func Test_CUE_657_VerificationChecksEveryStoredOriginalInMovedProduction(t *testing.T) {
	root, originals := verificationFixture(t)
	root = moveVerificationFixture(t, root, originals)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "unused-cache"))
	healthy := storageAt(t, root, previewTime, "--verify")
	successJSON[json.RawMessage](t, healthy)
	if containsDeliveryRecord(healthy.body, func(row map[string]any) bool {
		return row["path"] != nil && (containsValue(row, "missing") || containsValue(row, "damaged"))
	}) {
		t.Errorf("verification reported damage in a healthy moved project: %s", healthy.body)
	}

	for _, original := range originals {
		damageDeliveryOriginals(t, original.paths, false)
	}
	damaged := storageAt(t, root, previewTime, "--verify")
	for _, original := range originals {
		for _, path := range original.paths {
			assertStorageProblem(t, damaged, root, path, "damaged", original.uses[0])
		}
		if original.status == "missing" {
			damageDeliveryOriginals(t, original.paths, true)
		}
	}
	result := storageAt(t, root, previewTime, "--verify")
	for _, original := range originals {
		for _, path := range original.paths {
			assertStorageProblem(t, result, root, path, original.status, original.uses[0])
		}
	}
}

func Test_CUE_658_VerificationReportsEveryUserAndHowToRestoreOriginalBytes(t *testing.T) {
	root, originals := verificationFixture(t)
	for _, original := range originals {
		damageDeliveryOriginals(t, original.paths, original.status == "missing")
	}
	result := storageAt(t, root, previewTime, "--verify")
	for _, original := range originals {
		for _, path := range original.paths {
			assertStorageProblem(t, result, root, path, original.status, original.uses...)
		}
	}
	restore := regexp.MustCompile(`(?i)\b(?:restore|put|replace)\b[^.]*\boriginal bytes\b[^.]*\bpath\b`)
	if !hasGuidance(result.body, restore) {
		t.Errorf("verification must explain restoring original bytes at the reported path: %s", result.body)
	}
}

func Test_CUE_659_ClearRemovesOnlyFinishedPartsAndExpiredPlayback(t *testing.T) {
	root := recordedProgram(t, 1)
	commitIntake(t, root, editScene+`scene.set_edit(scene.edit.audio.clip(30, 220).gain(-2))`, "Keep the edited range")
	fileIssue(t, root, "keep-evidence", editExpression+".audio", 9, 31, "")
	issueStart := deliveryProjectFiles(t, root)
	issueAudio := oneListeningEntry(t, root, `listen(project.issue("keep-evidence").audio)`)
	attestHeard(t, root, previewTime, issueAudio.ID, "Keep the exact sound of the edited range")
	evidence := fileWithNewWAV(t, root, issueStart)
	_, staged := preview(t, root, previewTime, `project.brief.update(title="Keep this unapplied change")`)
	pending := onlyChange(t, staged)
	_, wav := recordingWAV(t, t.TempDir(), "not-needed.wav", 2, 48*8, 4777)
	unknown := writeScriptInput(t, filepath.Join(root, ".cue"), "caller-owned.wav", wav)

	beforeParts := deliveryProjectFiles(t, root)
	check := readDeliverySummary(t, checkProgram(t, root))
	finished := newDeliveryCacheFiles(t, root, beforeParts)
	render := programRenderRef(t, renderProgram(t, root))
	assertDeliveryReuse(t, checkProgram(t, root))
	listeningCache(t)
	at := previewTime
	stale := listenAt(t, root, at, "take:chapter-07", "--start", "2", "--end", "10")
	younger := listenAt(t, root, at.Add(2*time.Millisecond), "take:chapter-07", "--start", "23", "--end", "39")
	fresh := listenAt(t, root, at.Add(40*time.Minute), "take:chapter-07", "--start", "2", "--end", "10")
	old := listenAt(t, root, at, "take:chapter-07", "--start", "11", "--end", "22")
	if stale.Audio.playbackURL() != fresh.Audio.playbackURL() {
		t.Fatal("refetch must renew the same playback file")
	}
	oldPath := playbackPath(t, old.Audio)
	youngerPath := playbackPath(t, younger.Audio)
	freshPath := playbackPath(t, fresh.Audio)
	clearAt := at.Add(time.Hour + time.Millisecond)
	unrelated := writeScriptInput(t, filepath.Dir(freshPath), "caller.wav", wav)
	requireOK(t, os.Chtimes(unrelated, at.Add(-time.Hour), at.Add(-time.Hour)))

	usageBefore := readStorageUsage(t, storageAt(t, root, clearAt))
	before := snapshotTree(t, root)
	playbackBefore := snapshotTree(t, filepath.Dir(freshPath))
	cleared := storageAt(t, root, clearAt, "--clear")
	freed := successJSON[struct {
		FreedBytes *int64 `json:"freed_bytes"`
	}](t, cleared).FreedBytes
	usageAfter := readStorageUsage(t, storageAt(t, root, clearAt))
	if freed == nil || *freed <= 0 || *freed != *usageBefore.ProjectBytes+*usageBefore.PlaybackBytes-*usageAfter.ProjectBytes-*usageAfter.PlaybackBytes {
		t.Errorf("clear must report the storage bytes actually freed: %s", cleared.body)
	}

	if _, err := os.Lstat(oldPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("clear must remove playback an hour and one millisecond old, got %v", err)
	}
	if _, err := os.Lstat(youngerPath); err != nil {
		t.Errorf("clear removed playback one millisecond short of an hour old: %v", err)
	}
	delete(playbackBefore, oldPath)
	assertTree(t, filepath.Dir(freshPath), playbackBefore)
	if _, err := os.Lstat(unknown); err != nil {
		t.Errorf("clear removed unknown file: %v", err)
	}
	for _, path := range evidence {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("clear removed issue evidence %q: %v", path, err)
		}
	}
	for _, path := range finished {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("clear did not remove recomputable finished part %q: %v", path, err)
		}
		delete(before, path)
	}
	for path, state := range before {
		if state.mode.IsRegular() {
			got, err := os.ReadFile(path)
			if err != nil || filepath.Ext(path) == ".wav" && string(got) != state.data {
				t.Errorf("clear removed a retained file or changed retained audio %q: %v", path, err)
			}
		}
	}
	receiptOf(t, applyAt(t, root, clearAt, pending.ID, "Apply preview saved before clearing"))
	pcm := playbackWAV(t, listenAt(t, root, clearAt, render, "--stereo").Audio)
	if len(pcm.PCM) == 0 {
		t.Error("the saved render must still play after clearing")
	}
	recomputed := readDeliverySummary(t, checkProgram(t, root))
	if recomputed.Digest != check.Digest {
		t.Errorf("recomputing cleared parts changed the render digest: %s and %s", recomputed.Digest, check.Digest)
	}
}
