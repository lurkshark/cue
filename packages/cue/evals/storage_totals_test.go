package evals_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var storageUsageParts = [...]string{
	"recordings", "voice_samples", "sounds", "edits_and_renders", "playback",
	"render_cache", "recovery", "catalog", "other",
}

func Test_CUE_360_ProjectTotalsCountDiskFilesAndHardLinks(t *testing.T) {
	root := filepath.Join(t.TempDir(), "selected")
	id := initProject(t, root)
	metadata := filepath.Join(root, ".cue")
	catalogBytes := regularStorageBytes(t, metadata)
	if catalogBytes <= 0 {
		t.Fatal("init did not produce any project metadata")
	}
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" after init", func(t *testing.T) {
			result := runRecordingCommand(t, append([]string{"--project", root}, args...)...)
			assertStorageUsage(t, result, id, map[string]int64{"catalog": catalogBytes})
		})
	}

	// Two names share one file. A third name has identical bytes on a separate inode.
	contents := strings.Repeat("a director's private annotation", 13)
	folder := filepath.Join(metadata, "custom", "notes")
	requireOK(t, os.MkdirAll(folder, 0o700))
	original := filepath.Join(metadata, "private-notes.txt")
	writeStory(t, original, contents)
	requireOK(t, os.Link(original, filepath.Join(folder, "same-inode.txt")))
	writeStory(t, filepath.Join(folder, "same-contents.txt"), contents)
	writeStory(t, filepath.Join(root, "production-export.wav"), strings.Repeat("outside .cue", 41))
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" with aliases", func(t *testing.T) {
			result := runRecordingCommand(t, append([]string{"--project", root}, args...)...)
			assertStorageUsage(t, result, id, map[string]int64{
				"catalog": catalogBytes, "other": int64(2 * len(contents)),
			})
		})
	}
}

func Test_CUE_360_ProjectTotalsTolerateDisappearingFiles(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	metadata := filepath.Join(root, ".cue")
	catalogBytes := regularStorageBytes(t, metadata)
	staging := filepath.Join(metadata, "temporary")
	requireOK(t, os.Mkdir(staging, 0o700))
	const count, size = 400, 17
	contents := []byte(strings.Repeat("a", size))
	paths := make([]string, count)
	for i := range paths {
		paths[i] = filepath.Join(staging, fmt.Sprintf("note-%04d", i))
		requireOK(t, os.WriteFile(paths[i], contents, 0o600))
	}
	started := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		for {
			for _, path := range paths {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				if err := os.Remove(path); err != nil {
					done <- err
					return
				}
				if err := os.WriteFile(path, contents, 0o600); err != nil {
					done <- err
					return
				}
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		requireOK(t, <-done)
	})
	<-started
	for i := range 8 {
		args := storageTotalsArgs()[i%2]
		result := runRecordingCommand(t, append([]string{"--project", root}, args...)...)
		report := readProjectStorage(t, result, id)
		other := report.part(t, "other")
		if other < 0 || other > count*size {
			t.Errorf("usage.other = %d while up to %d bytes were present", other, count*size)
		}
		assertStorageUsage(t, result, id, map[string]int64{"catalog": catalogBytes, "other": other})
	}
}

func Test_CUE_361_ProjectUsageMatchesDurableMediaPlaybackAndCleanup(t *testing.T) {
	f := newStagePerformance(t)
	metadata := filepath.Join(f.root, ".cue")
	want := map[string]int64{"recordings": int64(len(pcm16WAV(48000, 2, f.pcm)))}
	catalogBytes := func() int64 {
		marker, err := os.Stat(filepath.Join(metadata, "project.json"))
		requireOK(t, err)
		catalog, err := os.Stat(catalogVersionPath(f.root))
		requireOK(t, err)
		return marker.Size() + catalog.Size()
	}
	payloadBytes := func() int64 { return regularStorageBytes(t, metadata) - catalogBytes() }
	measure := func(part string, action func()) {
		t.Helper()
		before := payloadBytes()
		action()
		added := payloadBytes() - before
		if added <= 0 {
			t.Fatalf("fixture operation for %s added %d payload bytes, want positive", part, added)
		}
		want[part] += added
	}
	if got := payloadBytes(); got != want["recordings"] {
		t.Fatalf("fixture started with %d media bytes, want %d recorded bytes", got, want["recordings"])
	}

	sample := programWAV(t, listenStereoSamples(4801))
	measure("voice_samples", func() {
		f.current = assertSceneWrite(t, f.current, f.call(t, "reference", sample, "--voice", "dispatcher", "--purpose", "listening"))
	})
	measure("voice_samples", func() {
		f.current = assertSceneWrite(t, f.current, f.call(t, "reference", sample, "--voice", "dispatcher", "--purpose", "generation", "--permit-generation"))
	})
	measure("sounds", func() {
		f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "chime", sample))
	})
	measure("edits_and_renders", func() {
		f.commit(t, "trim-opening", stagedScene+`scene.set_edit(scene.take("performance").audio.clip(5, 95))`)
	})
	measure("playback", func() {
		result := f.apply(t, "keep-audition", stagedScene+`listen(scene.edit.audio.clip(7, 37), label="Kept audition")`)
		assertLedgerSuccess(t, result, f.current)
		f.readRun(t, result, "Kept audition")
	})
	measure("playback", func() {
		readReviewPage(t, f.current, f.take, f.call(t, "review", f.take.Ref))
	})
	var child *stagePerformanceFixture
	measure("recovery", func() {
		child = saveWorkingCopy(t, f, "storage-copy", saveScript(t, saveNoChanges))
	})
	measure("edits_and_renders", func() {
		assertLedgerSuccess(t, f.call(t, "render", "program"), f.current)
	})
	result := f.call(t, "cache")
	assertLedgerSuccess(t, result, f.current)
	var cache struct{ Entries []struct{ Path string } }
	requireOK(t, json.Unmarshal(result.body, &cache))
	if len(cache.Entries) == 0 {
		t.Fatal("render did not produce any cache entries")
	}
	cacheDir := filepath.Dir(storagePath(t, f.root, cache.Entries[0].Path))
	want["render_cache"] = regularStorageBytes(t, cacheDir)
	want["edits_and_renders"] -= want["render_cache"]
	if want["edits_and_renders"] <= 0 || want["render_cache"] <= 0 {
		t.Fatal("fixture requires both kept renders and cache artifacts")
	}

	unknown := filepath.Join(metadata, "director-annotations.txt")
	measure("other", func() { writeStory(t, unknown, "Keep the alternate ending annotations.") })
	want["catalog"] = catalogBytes()
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" before clearing", func(t *testing.T) {
			result := f.call(t, args...)
			assertStorageUsage(t, result, f.current, want)
			var report projectStorageView
			requireOK(t, json.Unmarshal(result.body, &report))
			assertStorageGuidanceProtectsUnknown(t, report.Guidance)
			legacy := decodeStorageReport(t, result, f.current)
			if legacy.LogicalBytes <= 0 || legacy.DistinctObjects <= 0 || !*legacy.SharedRecoveryAvailable {
				t.Errorf("saved copy recovery inventory is missing: %s", result.body)
			}
			if len(args) == 2 {
				for _, object := range legacy.Objects {
					if object.Integrity != "verified" {
						t.Errorf("storage --verify lost recovery verification: %+v", object)
					}
				}
			}
		})
		t.Run(strings.Join(args, " ")+" from connected saved copy", func(t *testing.T) {
			result := child.call(t, args...)
			measured := readProjectStorage(t, result, child.current)
			if got := measured.part(t, "render_cache"); got != 0 {
				t.Errorf("saved copy counted the parent cache: %d bytes", got)
			}
			if got := measured.part(t, "recovery"); got != 0 {
				t.Errorf("saved copy counted the parent recovery objects: %d bytes", got)
			}
			if got, bytes := *measured.ProjectBytes, regularStorageBytes(t, filepath.Join(child.root, ".cue")); got != bytes {
				t.Errorf("saved copy project_bytes = %d, want %d selected bytes", got, bytes)
			}
		})
	}

	assertLedgerSuccess(t, f.call(t, "cache", "--clear"), f.current)
	want["render_cache"] = 0
	t.Run("after clearing", func(t *testing.T) {
		assertStorageUsage(t, f.call(t, "storage", "--verify"), f.current, want)
	})
	// The cache command guards unexpected occupants even within its own directory.
	requireOK(t, os.MkdirAll(cacheDir, 0o700))
	measure("other", func() { writeStory(t, filepath.Join(cacheDir, "director-note.txt"), "Keep this note too.") })
	t.Run("unrecognized file within cache directory", func(t *testing.T) {
		assertStorageUsage(t, f.call(t, "storage"), f.current, want)
	})
}

func Test_CUE_362_GuidanceExplainsEnrollmentScopeAndCache(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	f.check(t)
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			result := f.call(t, args...)
			legacy := decodeStorageReport(t, result, f.current)
			if legacy.LogicalBytes != 0 || legacy.DistinctObjects != 0 {
				t.Fatalf("fixture did not reproduce zero recovery enrollment: %s", result.body)
			}
			var report projectStorageView
			requireOK(t, json.Unmarshal(result.body, &report))
			assertStorageGuidance(t, report.Guidance)
		})
	}
	t.Run("help", func(t *testing.T) {
		t.Chdir(t.TempDir())
		help := runRecordingCommand(t, "help", "storage")
		assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, "storage", "--help"))
		assertStorageGuidance(t, help.body)
	})
}

func Test_CUE_363_StorageLeavesSelectedAndCompetingProjectsUntouched(t *testing.T) {
	f := newStagePerformance(t)
	outside := t.TempDir()
	initProject(t, outside)
	outsideMetadata := filepath.Join(outside, ".cue")
	outsideMedia := filepath.Join(outsideMetadata, "outside-only.wav")
	writeStory(t, outsideMedia, strings.Repeat("competing source", 301))
	metadata := filepath.Join(f.root, ".cue")
	insideMedia := storedRecording(t, f.root, pcm16WAV(48000, 2, f.pcm))
	requireOK(t, os.Symlink(outsideMetadata, filepath.Join(metadata, "linked-dir")))
	requireOK(t, os.Symlink(outsideMedia, filepath.Join(metadata, "linked-external.wav")))
	requireOK(t, os.Symlink(filepath.Base(insideMedia), filepath.Join(metadata, "linked-internal.wav")))
	requireOK(t, os.Symlink("nonexistent", filepath.Join(metadata, "broken-link")))
	check := func(t *testing.T, args []string) {
		t.Helper()
		before := snapshotTree(t, f.root)
		beforeOutside := snapshotTree(t, outside)
		result := f.reopen(t, outside, f.now, append([]string{"--project", f.root}, args...)...)
		assertTree(t, f.root, before)
		assertTree(t, outside, beforeOutside)
		measured := readProjectStorage(t, result, f.current)
		if got, want := *measured.ProjectBytes, regularStorageBytes(t, metadata); got != want {
			t.Errorf("selected project_bytes = %d, want %d with all symbolic links skipped", got, want)
		}
		if got := measured.part(t, "other"); got != 0 {
			t.Errorf("symbolic links contributed %d bytes to usage.other", got)
		}
	}
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" with current catalog", func(t *testing.T) { check(t, args) })
	}
	currentVersion := readCatalogVersion(t, f.root)
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" with older catalog", func(t *testing.T) {
			makeUnversionedCatalog(t, f.root, "review_observations")
			check(t, args)
			if got := readCatalogVersion(t, f.root); got != 0 {
				t.Errorf("storage advanced the live catalog version to %d", got)
			}
		})
	}
	setCatalogVersion(t, f.root, currentVersion+1)
	for _, args := range storageTotalsArgs() {
		t.Run(strings.Join(args, " ")+" with newer catalog", func(t *testing.T) {
			before := snapshotTree(t, f.root)
			result := f.call(t, args...)
			assertNewerCatalogFailure(t, result, currentVersion, currentVersion+1)
			assertTree(t, f.root, before)
		})
	}
}

type projectStorageView struct {
	ProjectBytes *int64            `json:"project_bytes"`
	Usage        map[string]*int64 `json:"usage"`
	Guidance     json.RawMessage   `json:"guidance"`
}

func storageTotalsArgs() [][]string { return [][]string{{"storage"}, {"storage", "--verify"}} }

func readProjectStorage(t *testing.T, result commandResult, id projectIdentity) projectStorageView {
	t.Helper()
	assertLedgerSuccess(t, result, id)
	var report projectStorageView
	requireOK(t, json.Unmarshal(result.body, &report))
	if report.ProjectBytes == nil || len(report.Usage) != len(storageUsageParts) {
		t.Fatalf("expected project_bytes and all %d usage parts, got %s", len(storageUsageParts), result.body)
	}
	return report
}

func (r projectStorageView) part(t *testing.T, key string) int64 {
	t.Helper()
	value := r.Usage[key]
	if value == nil || *value < 0 {
		t.Fatalf("usage.%s must be a nonnegative byte count, got %+v", key, r.Usage)
	}
	return *value
}

func assertStorageUsage(t *testing.T, result commandResult, id projectIdentity, want map[string]int64) {
	t.Helper()
	report := readProjectStorage(t, result, id)
	var usageBytes, wantBytes int64
	for _, key := range storageUsageParts {
		got := report.part(t, key)
		if got != want[key] {
			t.Errorf("usage.%s = %d, want %d", key, got, want[key])
		}
		usageBytes += got
		wantBytes += want[key]
	}
	if got := *report.ProjectBytes; got != wantBytes || got != usageBytes {
		t.Errorf("project_bytes = %d, want %d filesystem bytes and agreement with the usage sum %d", got, wantBytes, usageBytes)
	}
}

func regularStorageBytes(t *testing.T, root string) int64 {
	t.Helper()
	var total int64
	requireOK(t, filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	}))
	return total
}

func assertStorageGuidance(t *testing.T, guidance json.RawMessage) {
	t.Helper()
	if len(guidance) == 0 || string(guidance) == "null" {
		t.Fatal("storage guidance is absent")
	}
	for _, pattern := range []string{
		`(?i)\blogical[ _-]bytes\b`, `(?i)\bdistinct[ _-](objects|digests)\b`,
		`(?i)\bproject[ _-]bytes\b|\bproject total\b`,
		`(?i)\b(audio|recordings?)\b.{0,100}\b(saves?|saved cop(y|ies))\b|\b(saves?|saved cop(y|ies))\b.{0,100}\b(audio|recordings?)\b`,
		`(?i)\b(zero|0)\b.{0,100}\b(not|never|still|doesn['’]t)\b.{0,60}\b(empty|files?|data|audio|space|bytes?)\b|\b(empty|files?|data|audio|space|bytes?)\b.{0,100}\b(even|still|although|despite|with)\b.{0,100}\b(zero|0)\b`,
		`(?i)\.cue\b|\b(the )?selected project\b`,
		`(?i)\bsaved cop(y|ies)\b`, `(?i)\bexport(s|ed)?\b`,
		`(?i)\b(exclud\w*|outside|only|omit\w*|not (counted|included|part of))\b`,
		`(?i)\bcache\s+--clear\b`, `(?i)\b(clear|free|reclaim|remov\w*)\b`,
	} {
		assertWorkflowGuidance(t, guidance, pattern)
	}
	assertStorageGuidanceProtectsUnknown(t, guidance)
}

func assertStorageGuidanceProtectsUnknown(t *testing.T, guidance json.RawMessage) {
	t.Helper()
	const unknown = "(?:other|unknown|unrecognized)(?: files?)?"
	const removal = "(?:delete|remove|clear)"
	if hasGuidance(guidance, regexp.MustCompile(`(?i)\b`+unknown+`\b\s+(?:is|are)\s+(?:always\s+)?safe to `+removal+`|\bsafely `+removal+`\s+(?:the\s+)?`+unknown+`\b`)) {
		t.Errorf("guidance suggests deleting unrecognized files: %s", guidance)
	}
}
