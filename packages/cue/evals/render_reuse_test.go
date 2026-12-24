package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_154_ColdWarmAndBypassProgramRendersAgree(t *testing.T) {
	f := newProgramFixture(t, "layered-scene@1")
	plan := sceneInput(t, map[string]int{"gap_ms": 37})
	bypassCheck := bypassRenderCache(t, f, "program", "--check", plan)
	want := readCachedProgramCheck(t, f, bypassCheck)
	pcm := assertProgramTimeline(t, want, f.current, f.scenes, []int{0, 37, 37})
	assertRenderCacheStats(t, bypassCheck, len(f.scenes), 0, false)

	args := []string{"render", "program", plan}
	cold, coldResult := renderThroughCache(t, f, args...)
	assertRenderCacheStats(t, coldResult, len(f.scenes), 0, false)
	warm, warmResult := renderThroughCache(t, f, args...)
	assertRenderCacheStats(t, warmResult, 0, len(f.scenes), true)
	bypassResult := bypassRenderCache(t, f, args...)
	assertRenderCacheStats(t, bypassResult, len(f.scenes), 0, false)
	bypass := readMasteredProgram(t, f, bypassResult)
	if !reflect.DeepEqual(cold.Manifest, warm.Manifest) || !reflect.DeepEqual(warm.Manifest, bypass.Manifest) ||
		!reflect.DeepEqual(warm.Manifest.programManifest, want) {
		t.Fatal("cold, warm, and bypass renders disagree on the program or chapter manifest")
	}
	assertListenStereo(t, f.exportArtifact(t, warm.programArtifact), pcm)
	for _, chapter := range want.Chapters {
		id := strings.TrimPrefix(chapter.Scene, "scene:")
		artifact := warm.ChapterArtifacts[id]
		if artifact.Digest != cold.ChapterArtifacts[id].Digest || artifact.Digest != bypass.ChapterArtifacts[id].Digest {
			t.Errorf("chapter %s has different WAV hashes across cold, warm, and bypass renders", id)
		}
		assertListenStereo(t, f.exportArtifact(t, artifact), pcm[2*chapter.StartFrame:2*chapter.EndFrame])
	}
}

func Test_CUE_154_OnlyChangedChapterDependenciesNeedDryWork(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	cold := checkThroughCache(t, f, len(f.scenes), 0)
	opening := f.scenes[0]
	format, data := pcm16Chunks(48000, 2, opening.mix)
	// The alternate decodes to the same PCM, with different original file bytes.
	path := filepath.Join(t.TempDir(), "reading.wav")
	requireOK(t, os.WriteFile(path, riffWAV(format, wavChunk{"JUNK", []byte("alternate provenance")}, data), 0o600))
	current, alternate := importRecording(t, f.current, path, opening.id, "performance", "alternate-opening", "--project", f.root)
	if alternate.Digest == opening.take.Digest {
		t.Fatal("the alternate must have a distinct original digest")
	}
	f.current = assertSceneWrite(t, current, f.call(t, selectionArgs(opening.id, alternate.Ref, current.Revision, "Use the second source file.")...))
	reselected := checkThroughCache(t, f, 1, len(f.scenes)-1)
	if reselected.Digest != cold.Digest || !reflect.DeepEqual(reselected.Chapters, cold.Chapters) {
		t.Fatal("changing the WAV container alone changed rendered audio")
	}

	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	host.commit(t, "trim-middle", fmt.Sprintf(`
scene = project.scene("z-middle")
raw = scene.take("performance").audio
scene.set_edit(raw.clip_frames(24, %d))
`, f.scenes[1].take.Frames))
	f.current = host.current
	trimmed := checkThroughCache(t, f, 1, len(f.scenes)-1)
	if trimmed.Digest == reselected.Digest || trimmed.Chapters[1].DryDigest == reselected.Chapters[1].DryDigest ||
		trimmed.Chapters[0] != reselected.Chapters[0] || trimmed.Chapters[2] != reselected.Chapters[2] {
		t.Fatalf("the new trim should change the middle chapter alone, got %+v", trimmed.Chapters)
	}

	host.commit(t, "quiet-coda", `project.scene("z-middle").placement("coda").set_gain(-6)`)
	f.current = host.current
	result := reopenRenderCache(t, f, "program", "--check")
	quiet := readCachedProgramCheck(t, f, result)
	stats := readRenderCacheStats(t, result)
	if *stats.DryHits < len(f.scenes)-1 || *stats.DryHits+*stats.DryMisses != len(f.scenes) {
		t.Errorf("a level adjustment must reuse both unrelated dry chapters: %s", result.body)
	}
	if quiet.Digest == trimmed.Digest || quiet.Chapters[1].RenderedDigest == trimmed.Chapters[1].RenderedDigest ||
		quiet.Chapters[1].DryDigest != trimmed.Chapters[1].DryDigest ||
		quiet.Chapters[0] != trimmed.Chapters[0] || quiet.Chapters[2] != trimmed.Chapters[2] {
		t.Fatalf("the level adjustment should change only the rendered middle chapter, got %+v", quiet.Chapters)
	}
	if bypass := readCachedProgramCheck(t, f, bypassRenderCache(t, f, "program", "--check")); !reflect.DeepEqual(bypass, quiet) {
		t.Fatal("the incremental check disagrees with the bypass after editing")
	}

	// Valid-sized but different source bytes must never be hidden by a cache hit.
	file := storedRecording(t, f.root, mustReadSavedFile(t, path))
	damageRenderCacheFile(t, file)
	assertProgramRejection(t, reopenRenderCache(t, f, "program", "--check"), "STALE_AUDIO_SOURCE", alternate.Ref)
}

func Test_CUE_154_RendererVersionChangeInvalidatesDryChapters(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	check := func(version string) commandResult {
		return runRenderCacheWithEnv(t, f, "CUE_RENDERER_VERSION", version, "program", "--check")
	}

	previous := check("renderer-v1")
	warmPrevious := check("renderer-v1")
	upgraded := check("renderer-v2")
	warmUpgraded := check("renderer-v2")

	want := readCachedProgramCheck(t, f, previous)
	assertProgramTimeline(t, want, f.current, f.scenes, []int{0, 0, 0})
	for _, result := range []commandResult{warmPrevious, upgraded, warmUpgraded} {
		if got := readCachedProgramCheck(t, f, result); !reflect.DeepEqual(got, want) {
			t.Fatalf("changing only the renderer version tag must preserve the program and chapter manifest, got %s", result.body)
		}
	}
	chapters := len(f.scenes)
	assertRenderCacheStats(t, previous, chapters, 0, false)
	assertRenderCacheStats(t, warmPrevious, 0, chapters, true)
	assertRenderCacheStats(t, upgraded, chapters, 0, false)
	assertRenderCacheStats(t, warmUpgraded, 0, chapters, true)
}

func Test_CUE_155_VerifyAndRecoverCorruptOrMissingCacheAudio(t *testing.T) {
	f := newProgramFixture(t, "layered-scene@1")
	want := f.check(t)
	verified := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
	if len(verified.Entries) == 0 || verified.VerifiedBytes <= 0 {
		t.Fatal("program check did not produce any verifiable cache bytes")
	}
	entry := verified.Entries[0]
	assertCacheEntryIntegrity(t, verified, entry.Path, "verified")
	file := storagePath(t, f.root, entry.Path)
	original := mustReadSavedFile(t, file)
	for _, integrity := range []string{"corrupt", "missing"} {
		t.Run(integrity, func(t *testing.T) {
			if integrity == "missing" {
				requireOK(t, os.Remove(file))
			} else {
				damageRenderCacheFile(t, file)
			}
			damaged := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
			assertCacheEntryIntegrity(t, damaged, entry.Path, integrity)
			if damaged.VerifiedBytes >= verified.VerifiedBytes {
				t.Error("verification counted damaged bytes as verified")
			}
			bypass := readCachedProgramCheck(t, f, bypassRenderCache(t, f, "program", "--check"))
			if !reflect.DeepEqual(bypass, want) {
				t.Error("bypass depended on damaged cache data")
			}
			stillDamaged := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
			assertCacheEntryIntegrity(t, stillDamaged, entry.Path, integrity)

			recovered := checkThroughCache(t, f, 1, len(f.scenes)-1)
			if !reflect.DeepEqual(recovered, want) || !bytes.Equal(mustReadSavedFile(t, file), original) {
				t.Fatal("a normal cache lookup failed to reconstruct the original artifact and program")
			}
			repaired := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
			assertCacheEntryIntegrity(t, repaired, entry.Path, "verified")
			checkThroughCache(t, f, 0, len(f.scenes))
		})
	}
}

func Test_CUE_155_ClearIsScopedAndProtectsDurableProduction(t *testing.T) {
	other := newProgramFixture(t, "integrated-scene@1")
	otherManifest := other.check(t)
	f := newApprovedDeliveryFixture(t)
	rendered := f.render(t, "render", "program")
	delivery := publishDelivery(t, f, rendered.Ref)
	master := f.exportArtifact(t, rendered.programArtifact)
	beforeDelivery := f.call(t, "show", delivery.Ref)
	const proposal = `
scene = project.scene("01")
edit = scene.edit.audio.gain(-2)
option = scene.candidate(label="Softer opening", edit=edit)
option.listen(40, 140)
option.propose()
`
	host := &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	options := readFrozenRun(t, frozenRun(t, host, proposal, "--propose", "-"), f.current, f.now, 1)
	preview := func() []byte {
		out := filepath.Join(t.TempDir(), "option.wav")
		assertLedgerSuccess(t, reopenRenderCache(t, f, "listen", options[0].ID, "--out", out), f.current)
		return mustReadSavedFile(t, out)
	}
	beforePreview := preview()
	beforeHistory := f.call(t, "history")
	beforeTake := f.call(t, "check", f.scenes[0].id)
	cache := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache"))
	if len(cache.Entries) == 0 {
		t.Fatal("render must leave a replaceable cache to clear")
	}
	file := storagePath(t, f.root, cache.Entries[0].Path)
	const clear = "--clear"
	assertInterviewRejection(t, reopenRenderCache(t, f, "cache", clear, "../"))

	// Substitute a link to another project's marker for a recorded cache file.
	saved := filepath.Join(t.TempDir(), "cache-entry")
	requireOK(t, os.Rename(file, saved))
	marker := filepath.Join(other.root, ".cue", "project.json")
	markerBytes := mustReadSavedFile(t, marker)
	requireOK(t, os.Symlink(marker, file))
	assertInterviewRejection(t, reopenRenderCache(t, f, "cache", clear))
	link, err := os.Readlink(file)
	requireOK(t, err)
	if link != marker || !bytes.Equal(mustReadSavedFile(t, marker), markerBytes) {
		t.Fatal("rejected clear changed the link or its target")
	}
	requireOK(t, os.Remove(file))
	requireOK(t, os.Rename(saved, file))

	// The explicit scope names the project to clear even from inside another one.
	result := f.reopen(t, other.root, f.now, "--project", f.root, "cache", clear)
	assertLedgerSuccess(t, result, f.current)
	for _, entry := range cache.Entries {
		assertPlaybackFileAbsent(t, storagePath(t, f.root, entry.Path))
	}
	empty := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
	if len(empty.Entries) != 0 || empty.VerifiedBytes != 0 {
		t.Fatalf("clear left verifiable cache entries: %+v", empty)
	}
	assertEquivalentWorkflowResults(t, beforeHistory, f.call(t, "history"))
	assertEquivalentWorkflowResults(t, beforeTake, f.call(t, "check", f.scenes[0].id))
	assertEquivalentWorkflowResults(t, beforeDelivery, reopenRenderCache(t, f, "show", delivery.Ref))
	if !bytes.Equal(master, f.exportArtifact(t, rendered.programArtifact)) ||
		!bytes.Equal(beforePreview, preview()) {
		t.Error("clear changed published or saved proposal audio")
	}
	if got := checkThroughCache(t, other, 0, len(other.scenes)); !reflect.DeepEqual(got, otherManifest) {
		t.Error("clearing the selected project changed the other project's render")
	}
	checkThroughCache(t, f, len(f.scenes), 0)
}

type renderCacheStats struct {
	DryHits                *int   `json:"dry_hits"`
	DryMisses              *int   `json:"dry_misses"`
	VerifiedBytes          *int64 `json:"verified_bytes"`
	DrySourceDecodedFrames *int64 `json:"dry_source_decoded_frames"`
}

type renderCacheInventory struct {
	VerifiedBytes int64 `json:"verified_bytes"`
	Entries       []struct {
		Path      string `json:"path"`
		Integrity string `json:"integrity"`
	} `json:"entries"`
}

func reopenRenderCache(t *testing.T, f programFixture, args ...string) commandResult {
	t.Helper()
	return f.reopen(t, t.TempDir(), f.now, append([]string{"--project", f.root}, args...)...)
}

func bypassRenderCache(t *testing.T, f programFixture, args ...string) commandResult {
	t.Helper()
	return runRenderCacheWithEnv(t, f, "CUE_NO_CACHE", "1", args...)
}

func runRenderCacheWithEnv(t *testing.T, f programFixture, name, value string, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(append([]string{"--project", f.root}, args...), strings.NewReader(""), &stdout, &stderr, func(key string) string {
		if key == name {
			return value
		}
		return playbackEnv(f.cache)(key)
	}, func() time.Time { return f.now }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func renderThroughCache(t *testing.T, f programFixture, args ...string) (masteredProgram, commandResult) {
	t.Helper()
	result := reopenRenderCache(t, f, args...)
	return readMasteredProgram(t, f, result), result
}

func checkThroughCache(t *testing.T, f programFixture, misses, hits int) programManifest {
	t.Helper()
	result := reopenRenderCache(t, f, "program", "--check")
	manifest := readCachedProgramCheck(t, f, result)
	assertRenderCacheStats(t, result, misses, hits, misses == 0)
	return manifest
}

func readCachedProgramCheck(t *testing.T, f programFixture, result commandResult) programManifest {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var manifest programManifest
	requireOK(t, json.Unmarshal(result.body, &manifest))
	return manifest
}

func readRenderCacheStats(t *testing.T, result commandResult) renderCacheStats {
	t.Helper()
	var receipt struct{ Cache renderCacheStats }
	requireOK(t, json.Unmarshal(result.body, &receipt))
	s := receipt.Cache
	if s.DryHits == nil || s.DryMisses == nil || s.VerifiedBytes == nil || s.DrySourceDecodedFrames == nil {
		t.Fatalf("expected dry render cache metrics in command output, got %s", result.body)
	}
	return s
}

func assertRenderCacheStats(t *testing.T, result commandResult, misses, hits int, noSourceDecode bool) {
	t.Helper()
	s := readRenderCacheStats(t, result)
	if *s.DryMisses != misses || *s.DryHits != hits || (hits > 0 && *s.VerifiedBytes <= 0) ||
		(hits == 0 && *s.VerifiedBytes != 0) || (*s.DrySourceDecodedFrames == 0) != noSourceDecode || *s.DrySourceDecodedFrames < 0 {
		t.Fatalf("expected %d misses, %d hits, and no source decode = %t, got %s", misses, hits, noSourceDecode, result.body)
	}
}

func readRenderCacheInventory(t *testing.T, f programFixture, result commandResult) renderCacheInventory {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var report renderCacheInventory
	requireOK(t, json.Unmarshal(result.body, &report))
	if report.Entries == nil {
		t.Fatalf("expected a cache inventory, got %s", result.body)
	}
	return report
}

func assertCacheEntryIntegrity(t *testing.T, report renderCacheInventory, path, integrity string) {
	t.Helper()
	for _, entry := range report.Entries {
		if entry.Path == path && entry.Integrity == integrity {
			return
		}
	}
	t.Fatalf("expected %s to be reported as %s, got %+v", path, integrity, report.Entries)
}

func damageRenderCacheFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	requireOK(t, err)
	body := mustReadSavedFile(t, path)
	if len(body) == 0 {
		t.Fatalf("expected nonempty audio at %s", path)
	}
	writeStorageWAV(t, path, changedStorageWAV(body, 1))
	requireOK(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
}
