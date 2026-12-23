package evals_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func Test_CUE_159_ConnectedCopyReusesOnlyMatchingDryInputs(t *testing.T) {
	owner := newIncrementalProgram(t, "integrated-scene@1", 180, 220, 260).programFixture
	first := owner.scenes[0]
	ownerStatus := func(args ...string) commandResult { return reopenRenderCache(t, owner, args...) }
	approveTarget(t, owner.current, ownerStatus, "script:"+first.id)
	original := familyCacheOption(t, owner, first.id, "Softer opening")
	child := saveFamilyCacheCopy(t, owner, "connected")

	// Populate the cache after the save, so the child can only reuse it
	// through the family rather than from data copied at save time.
	cold := checkThroughCache(t, owner, len(owner.scenes), 0)
	if warm := checkThroughCache(t, owner, 0, len(owner.scenes)); !reflect.DeepEqual(warm, cold) {
		t.Fatal("warming the owner changed its program manifest")
	}
	assertFamilyCacheScope(t, owner, "local", owner.current.Project)
	assertFamilyCacheScope(t, child, "family", owner.current.Project)

	approval := readApproval(t, owner.current, ownerStatus("status", first.id), "script:"+first.id, "approved")
	assertLedgerSuccess(t, ownerStatus(decideArgs(approval, "revise", "producer", "Revisit the opening line.")...), owner.current)
	familyCacheOption(t, owner, owner.scenes[1].id, "Quieter second chapter")
	assertProposalCount(t, ownerStatus("proposals"), owner.current, 2)
	readApproval(t, child.current, reopenRenderCache(t, child, "status", first.id), "script:"+first.id, "approved")
	copied := assertProposalCount(t, reopenRenderCache(t, child, "proposals"), child.current, 1)[0]
	if copied.ID == original.ID || copied.PreviewDigest != original.PreviewDigest || copied.Applicability != "applicable" {
		t.Fatalf("child lost its independently applicable copy of the saved option: %+v", copied)
	}
	beforeOwner := familyCacheEditorialState(t, owner)
	beforeChild := familyCacheEditorialState(t, child)

	t.Run("first child render", func(t *testing.T) {
		got := checkThroughCache(t, child, 0, len(child.scenes))
		if !reflect.DeepEqual(got, cold) {
			t.Fatalf("child and owner have the same inputs but different manifests: %+v and %+v", got, cold)
		}
	})
	assertFamilyCacheEditorialState(t, owner, beforeOwner)
	assertFamilyCacheEditorialState(t, child, beforeChild)

	alternatePath := programWAV(t, incrementalSignal(180, 95))
	current, alternate := importRecording(t, child.current, alternatePath, first.id, "performance", "alternate", "--project", child.root)
	requireOK(t, os.Remove(alternatePath))
	child.current = assertSceneWrite(t, current, reopenRenderCache(t, child,
		selectionArgs(first.id, alternate.Ref, current.Revision, "Use the child's second reading.")...))
	beforeChild = familyCacheEditorialState(t, child)
	changed := checkThroughCache(t, child, 1, len(child.scenes)-1)
	if changed.Digest == cold.Digest || changed.Chapters[0].DryDigest != alternate.Digest ||
		!reflect.DeepEqual(changed.Chapters[1:], cold.Chapters[1:]) {
		t.Fatalf("changing one selection must change only its chapter audio: %+v", changed)
	}
	if warm := checkThroughCache(t, child, 0, len(child.scenes)); !reflect.DeepEqual(warm, changed) {
		t.Error("reopening changed the child's new render")
	}
	if warm := checkThroughCache(t, owner, 0, len(owner.scenes)); !reflect.DeepEqual(warm, cold) {
		t.Error("the child's new selection changed the owner's audio")
	}
	assertFamilyCacheEditorialState(t, owner, beforeOwner)
	assertFamilyCacheEditorialState(t, child, beforeChild)
}

func Test_CUE_159_ChildVerifiesOwnerArtifactsBeforeReuse(t *testing.T) {
	owner := newIncrementalProgram(t, "integrated-scene@1", 180).programFixture
	child := saveFamilyCacheCopy(t, owner, "verify-first")
	want := checkThroughCache(t, owner, 1, 0)
	verified := readRenderCacheInventory(t, owner, reopenRenderCache(t, owner, "cache", "--verify"))
	if len(verified.Entries) == 0 || verified.VerifiedBytes <= 0 {
		t.Fatal("expected a verified cache from the owner's cold render")
	}
	// Keep the sizes and modification times intact so the child has to
	// verify the shared bytes to tell that they are no longer usable.
	for _, entry := range verified.Entries {
		damageRenderCacheFile(t, storagePath(t, owner.root, entry.Path))
	}
	damaged := readRenderCacheInventory(t, owner, reopenRenderCache(t, owner, "cache", "--verify"))
	if damaged.VerifiedBytes != 0 {
		t.Fatalf("owner verification accepted changed cache bytes: %+v", damaged)
	}
	if got := checkThroughCache(t, child, 1, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("damaged owner artifacts changed the child's render: %+v", got)
	}
	if got := checkThroughCache(t, child, 0, 1); !reflect.DeepEqual(got, want) {
		t.Error("warm child render disagrees with the original program after recovery")
	}
}

func Test_CUE_159_ConcurrentCachePublishersExposeCompleteEntries(t *testing.T) {
	owner := newIncrementalProgram(t, "integrated-scene@1", 4000, 8000, 12000).programFixture
	child := saveFamilyCacheCopy(t, owner, "concurrent")
	reader := saveFamilyCacheCopy(t, owner, "reader")
	want := readCachedProgramCheck(t, owner, bypassRenderCache(t, owner, "program", "--check"))
	cold := readRenderCacheInventory(t, owner, reopenRenderCache(t, owner, "cache", "--verify"))
	if len(cold.Entries) != 0 {
		t.Fatal("the bypass control must leave a cold cache for the concurrent publishers")
	}

	publishers := []programFixture{owner, child, owner, child}
	results := make([]commandResult, len(publishers))
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(len(publishers))
	for i, publisher := range publishers {
		dir := t.TempDir()
		done.Go(func() {
			ready.Done()
			<-start
			results[i] = publisher.reopen(t, dir, publisher.now, "--project", publisher.root, "program", "--check")
		})
	}
	ready.Wait()
	close(start)
	defer done.Wait()
	finished := make(chan struct{})
	go func() {
		done.Wait()
		close(finished)
	}()
	for {
		verifyFamilyCachePublication(t, owner)
		verifyFamilyCachePublication(t, child)
		select {
		case <-finished:
			for i, publisher := range publishers {
				got := readCachedProgramCheck(t, publisher, results[i])
				if !reflect.DeepEqual(got, want) {
					t.Errorf("concurrent publisher %d produced a different program from the bypass", i+1)
				}
			}
			verified := verifyFamilyCachePublication(t, owner)
			if verified.VerifiedBytes <= 0 || len(verified.Entries) == 0 {
				t.Fatalf("publishers left no verified artifacts: %+v", verified)
			}
			if got := checkThroughCache(t, reader, 0, len(reader.scenes)); !reflect.DeepEqual(got, want) {
				t.Error("a fresh sibling did not reproduce the bypass using the published cache")
			}
			return
		default:
		}
	}
}

func Test_CUE_160_UnavailableShareFallsBackToLocalCache(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		name := "missing owner marker"
		if invalid {
			name = "wrong owner identity"
		}
		t.Run(name, func(t *testing.T) {
			owner := newIncrementalProgram(t, "integrated-scene@1", 180, 220).programFixture
			child := saveFamilyCacheCopy(t, owner, "fallback")
			want := checkThroughCache(t, owner, len(owner.scenes), 0)
			before := readRenderCacheInventory(t, owner, reopenRenderCache(t, owner, "cache", "--verify"))
			marker := filepath.Join(owner.root, ".cue", "project.json")
			original := mustReadSavedFile(t, marker)
			if invalid {
				unrelated := filepath.Join(t.TempDir(), "unrelated")
				initProject(t, unrelated)
				replacement := mustReadSavedFile(t, filepath.Join(unrelated, ".cue", "project.json"))
				requireOK(t, os.WriteFile(marker, replacement, 0o600))
			} else {
				requireOK(t, os.Remove(marker))
			}

			assertFamilyCacheScope(t, child, "local", child.current.Project)
			if cold := checkThroughCache(t, child, len(child.scenes), 0); !reflect.DeepEqual(cold, want) {
				t.Error("falling back to local sources changed the assembled program")
			}
			if warm := checkThroughCache(t, child, 0, len(child.scenes)); !reflect.DeepEqual(warm, want) {
				t.Error("reusing the local fallback changed the assembled program")
			}

			requireOK(t, os.WriteFile(marker, original, 0o600))
			assertFamilyCacheScope(t, child, "family", owner.current.Project)
			cleared := reopenRenderCache(t, child, "cache", "--clear")
			assertLedgerSuccess(t, cleared, child.current)
			assertFamilyCacheReportScope(t, cleared, "local", child.current.Project)
			after := readRenderCacheInventory(t, owner, reopenRenderCache(t, owner, "cache", "--verify"))
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("clearing a connected child changed the owner's verified inventory: %+v to %+v", before, after)
			}
			checkThroughCache(t, owner, 0, len(owner.scenes))

			// Hide the share again so it cannot mask an uncleared local entry.
			requireOK(t, os.Remove(marker))
			local := readRenderCacheInventory(t, child, reopenRenderCache(t, child, "cache", "--verify"))
			if len(local.Entries) != 0 || local.VerifiedBytes != 0 {
				t.Fatalf("child clear left local cache entries: %+v", local)
			}
		})
	}
}

func Test_CUE_160_DetachedRendersMatchFullBypassAndKeepLocalInputs(t *testing.T) {
	owner := newProgramFixture(t, "integrated-scene@1")
	for _, scene := range owner.scenes {
		requireOK(t, os.Remove(scene.take.SourcePath))
	}
	child := saveFamilyCacheCopy(t, owner, "detachable")
	checkThroughCache(t, owner, len(owner.scenes), 0)
	plan := sceneInput(t, map[string]int{"gap_ms": 19})
	args := []string{"render", "program", plan}
	connected, result := renderThroughCache(t, child, args...)
	t.Run("connected control uses the owner", func(t *testing.T) {
		assertRenderCacheStats(t, result, 0, len(child.scenes), true)
	})
	want := familyCacheRenderBytes(t, child, connected)
	pcm := assertProgramTimeline(t, connected.Manifest.programManifest, child.current, child.scenes, []int{0, 19, 19})
	assertListenStereo(t, want[0], pcm)

	assertLedgerSuccess(t, reopenRenderCache(t, child, "cache", "--clear"), child.current)
	newRoot := filepath.Join(t.TempDir(), "detached-production")
	requireOK(t, os.Rename(child.root, newRoot))
	withholdSavedEvidence(t, owner.root)
	child.root = newRoot
	assertFamilyCacheScope(t, child, "local", child.current.Project)
	raw := &stagePerformanceFixture{immutableClipFixture: child.immutableClipFixture}
	for _, scene := range child.scenes {
		wav := playStorageStereo(t, raw, scene.take.Ref, scene.take.Digest, scene.take.Frames)
		if digest := voiceSampleDigest(wav); digest != scene.take.Digest {
			t.Errorf("detached playback of %s changed its retained WAV digest to %s", scene.take.Ref, digest)
		}
	}

	bypass := bypassRenderCache(t, child, args...)
	assertRenderCacheStats(t, bypass, len(child.scenes), 0, false)
	full := readMasteredProgram(t, child, bypass)
	cold, coldResult := renderThroughCache(t, child, args...)
	warm, warmResult := renderThroughCache(t, child, args...)
	assertRenderCacheStats(t, coldResult, len(child.scenes), 0, false)
	assertRenderCacheStats(t, warmResult, 0, len(child.scenes), true)
	for _, got := range []masteredProgram{full, cold, warm} {
		if !reflect.DeepEqual(got.Manifest, connected.Manifest) ||
			!reflect.DeepEqual(familyCacheRenderBytes(t, child, got), want) {
			t.Fatal("detached render differs from the connected program or chapter WAVs")
		}
	}
}

func saveFamilyCacheCopy(t *testing.T, owner programFixture, name string) programFixture {
	t.Helper()
	host := &stagePerformanceFixture{immutableClipFixture: owner.immutableClipFixture}
	child := saveWorkingCopy(t, host, name, saveScript(t, saveNoChanges))
	owner.immutableClipFixture = child.immutableClipFixture
	return owner
}

func familyCacheOption(t *testing.T, f programFixture, scene, label string) frozenSummary {
	t.Helper()
	script := saveScript(t, fmt.Sprintf(`
scene = project.scene(%q)
option = scene.candidate(label=%q, edit=scene.edit.audio.gain(-2))
option.listen(40, 140)
option.propose()
`, scene, label))
	result := reopenRenderCache(t, f, "run", "--propose", script)
	return readFrozenRun(t, result, f.current, f.now, 1)[0]
}

func assertFamilyCacheScope(t *testing.T, f programFixture, scope, owner string) {
	t.Helper()
	for _, args := range [][]string{{"cache"}, {"cache", "--verify"}} {
		result := reopenRenderCache(t, f, args...)
		readRenderCacheInventory(t, f, result)
		assertFamilyCacheReportScope(t, result, scope, owner)
	}
}

func verifyFamilyCachePublication(t *testing.T, f programFixture) renderCacheInventory {
	t.Helper()
	report := readRenderCacheInventory(t, f, reopenRenderCache(t, f, "cache", "--verify"))
	for _, entry := range report.Entries {
		if entry.Integrity != "verified" {
			t.Errorf("cache verification exposed an incomplete artifact: %+v", entry)
		}
	}
	return report
}

func assertFamilyCacheReportScope(t *testing.T, result commandResult, scope, owner string) {
	t.Helper()
	var report struct {
		Scope string `json:"scope"`
		Owner string `json:"owner_project"`
	}
	requireOK(t, json.Unmarshal(result.body, &report))
	if report.Scope != scope || report.Owner != owner {
		t.Errorf("expected cache scope %q with owner %q, got %s", scope, owner, result.body)
	}
}

func familyCacheEditorialState(t *testing.T, f programFixture) []commandResult {
	t.Helper()
	var state []commandResult
	for _, args := range [][]string{{"status", f.scenes[0].id}, {"takes", f.scenes[0].id}, {"history"}, {"proposals"}} {
		result := reopenRenderCache(t, f, args...)
		assertLedgerSuccess(t, result, f.current)
		state = append(state, result)
	}
	return state
}

func assertFamilyCacheEditorialState(t *testing.T, f programFixture, before []commandResult) {
	t.Helper()
	for i, result := range familyCacheEditorialState(t, f) {
		assertEquivalentWorkflowResults(t, before[i], result)
	}
}

func familyCacheRenderBytes(t *testing.T, f programFixture, render masteredProgram) [][]byte {
	t.Helper()
	wavs := [][]byte{f.exportArtifact(t, render.programArtifact)}
	for _, scene := range f.scenes {
		wavs = append(wavs, f.exportArtifact(t, render.ChapterArtifacts[scene.id]))
	}
	return wavs
}
