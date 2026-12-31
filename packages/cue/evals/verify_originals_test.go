package evals_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type originalProblem struct {
	Refs      []string `json:"refs"`
	Path      string   `json:"path"`
	Digest    string   `json:"digest"`
	Integrity string   `json:"integrity"`
}

type originalVerification struct {
	Checked  int               `json:"checked"`
	Problems []originalProblem `json:"problems"`
	Guidance *string           `json:"guidance"`
}

func Test_CUE_369_VerifyOriginalsIncludesEveryRetainedKindAfterMoving(t *testing.T) {
	f := newPlacementScene(t)
	// Give the retired scene its own original, distinct from the active takes.
	doc := showBookScene(t, f.current, f.take.Scene, "--project", f.root).sceneDocument
	doc.Title = "An earlier ending"
	f.current = assertSceneWrite(t, f.current, f.call(t, "import", "scene", sceneInput(t, doc), "--id", "02"))
	retired := originalTake(t, f, "02", "earlier-ending", changedStorageWAV(pcm16WAV(reelRate, 2, f.pcm), 1))
	f.current = assertSceneWrite(t, f.current, f.call(t, "retire", "scene:02", "--base", f.current.Revision,
		"--reason", "The closing exchange belongs in a later episode."))
	assertSceneOrder(t, f.current, []string{"scene:01"}, []string{"scene:02"}, "--project", f.root)

	alternate := originalTake(t, f, "01", "alternate-opening", changedStorageWAV(pcm16WAV(reelRate, 2, f.pcm), 2))
	assertRecordingReport(t, f.current, "01", f.call(t, "check", "01"), currentRecording("performance", f.take))

	f.commit(t, "first-committed-edit", stagedScene+`scene.set_edit(scene.take("performance").audio.clip(5, 950))`)
	earlierEdit := f.currentEdit(t)
	f.commit(t, "second-committed-edit", stagedScene+`scene.set_edit(scene.take("performance").audio.clip(9, 920))`)
	currentEdit := f.currentEdit(t)

	bell := importPlacementSound(t, f, "bell", slices.Repeat([]int16{3200, 4600}, 1920))
	f.commit(t, "place-bell", stagedScene+placementSound+`scene.place(bell, id="gate", at_ms=40, anchor="timeline")`)
	earlierMix := readPlacementMixReview(t, f, "01")
	f.commit(t, "quieter-bell", stagedScene+`scene.placement("gate").adjust_gain(-6)`)
	currentMix := readPlacementMixReview(t, f, "01")

	var voiceMedia []originalProblem
	for i, frames := range []int{4801, 6301} {
		const voice = "dispatcher"
		const ref = "voice:" + voice
		// A mono source and its derived stereo generation WAV occupy distinct paths.
		sample := filepath.Join(t.TempDir(), "reference.wav")
		wav := pcm16WAV(16000, 1, slices.Repeat([]int16{700, -700, 2400}, frames))
		requireOK(t, os.WriteFile(sample, wav, 0o600))
		digest := voiceSampleDigest(wav)
		f.current = assertSceneWrite(t, f.current, f.call(t, "reference", sample, "--voice", voice, "--purpose", "listening"))
		f.current = assertSceneWrite(t, f.current, f.call(t, "reference", sample, "--voice", voice, "--purpose", "generation", "--permit-generation"))
		shown := readVoiceSampleState(t, f.current, f.call(t, "show", ref))
		if shown.GenerationReference == nil || shown.GenerationReference.SourceDigest != digest || shown.GenerationReference.Digest == "" {
			t.Fatalf("generation reference did not reopen with its original digest: %+v", shown)
		}
		requireOK(t, os.Remove(sample))
		voiceMedia = append(voiceMedia, expectedOriginal(ref, digest), expectedOriginal(ref, shown.GenerationReference.Digest))
		if i == 0 {
			f.current = assertSceneWrite(t, f.current, f.call(t, "reference", "--voice", voice, "--withdraw-generation",
				"--base", f.current.Revision, "--reason", "The speaker withdrew permission for the first reference."))
		}
	}

	want := append([]originalProblem{
		expectedOriginal(f.take.Ref, f.take.Digest), expectedOriginal(alternate.Ref, alternate.Digest),
		expectedOriginal(retired.Ref, retired.Digest), expectedOriginal(bell.Ref, bell.Digest),
		expectedOriginal(earlierEdit.Ref, earlierEdit.Digest), expectedOriginal(currentEdit.Ref, currentEdit.Digest),
		expectedOriginal(earlierMix.Ref, earlierMix.Digest), expectedOriginal(currentMix.Ref, currentMix.Digest),
	}, voiceMedia...)

	moved := filepath.Join(t.TempDir(), "moved production")
	requireOK(t, os.Rename(f.root, moved))
	f.root, f.cache = moved, t.TempDir()
	// Discover the moved project from a descendant without an override.
	caller := filepath.Join(f.root, "work")
	requireOK(t, os.Mkdir(caller, 0o700))
	healthy := f.reopen(t, caller, f.now, "storage", "--verify")
	if report := decodeStorageReport(t, healthy, f.current); report.DistinctObjects != 0 || len(report.Objects) != 0 {
		t.Fatalf("fixture unexpectedly has saved-copy recovery inventory: %+v", report)
	}

	for i := range want {
		want[i].Path = originalPathForDigest(t, f.root, want[i].Digest)
	}
	for i := range want {
		path := storagePath(t, f.root, want[i].Path)
		if i%2 == 0 {
			writeStorageWAV(t, path, changedStorageWAV(mustReadSavedFile(t, path), 1))
			want[i].Integrity = "corrupt"
		} else {
			requireOK(t, os.Remove(path))
		}
	}
	damaged := f.reopen(t, caller, f.now, "storage", "--verify")

	assertOriginalVerification(t, healthy, f.current, len(want))
	assertOriginalVerification(t, damaged, f.current, len(want), want...)
}

func Test_CUE_369_VerifyOriginalsIncludesPaidAudioBeforeTakeInstallation(t *testing.T) {
	f := stopOrderBeforeReady(t, openRouterRelay(t), reservationGeneration)
	if !f.checkDurableDelivery(t) || f.job.Take != "" {
		t.Fatalf("fixture must have a durable paid recording without a take, got %+v", f.job)
	}
	healthy := f.reopen(t, "storage", "--verify")
	digest := voiceSampleDigest(f.relay)
	path := originalPathForDigest(t, f.host.root, digest)
	requireOK(t, os.Remove(storagePath(t, f.host.root, path)))
	damaged := f.reopen(t, "storage", "--verify")

	// The fixture has a generation reference for each of the two speakers,
	// in addition to the single paid recording.
	assertOriginalVerification(t, healthy, f.current, 3)
	assertOriginalVerification(t, damaged, f.current, 3, originalProblem{
		Refs: []string{f.job.Ref}, Path: path, Digest: digest, Integrity: "missing",
	})
	shown := readSubmitJob(t, f.reopen(t, "show", f.job.Ref), f.current)
	if shown.Take != "" || shown.Status != f.job.Status {
		t.Errorf("verification changed the job or installed a take: %+v", shown)
	}
	requireOK(t, os.WriteFile(storagePath(t, f.host.root, path), f.relay, 0o600))
	recovered := f.reopen(t, "recover", f.job.Ref)
	assertInterviewSuccess(t, recovered, f.current.Project)
	ready := readSubmitJob(t, recovered, recovered.projectIdentity)
	take := assertOpenRouterTake(t, f.host, recovered.projectIdentity, ready, "01", f.relay)
	requireOK(t, os.Remove(storagePath(t, f.host.root, path)))
	assertOriginalVerification(t, f.reopen(t, "storage", "--verify"), recovered.projectIdentity, 3, originalProblem{
		Refs: []string{f.job.Ref, take.Ref}, Path: path, Digest: digest, Integrity: "missing",
	})
}

func Test_CUE_370_VerifyOriginalsReportsSharedFileOnceWithEveryReference(t *testing.T) {
	f := newStagePerformance(t)
	original := pcm16WAV(reelRate, 2, f.pcm)
	alternate := originalTake(t, f, "01", "identical-performance", original)
	secondScene := f.addOtherScene(t)
	path := originalPathForDigest(t, f.root, f.take.Digest)
	// A sample with identical bytes is still a separate file. Its voice
	// reference should stay healthy after the shared take file is removed.
	sample := programWAV(t, f.pcm)
	f.current = assertSceneWrite(t, f.current, f.call(t, "reference", sample, "--voice", "dispatcher", "--purpose", "listening"))
	requireOK(t, os.Remove(sample))

	plain := f.call(t, "storage")
	healthy := f.call(t, "storage", "--verify")
	requireOK(t, os.Remove(storagePath(t, f.root, path)))
	damaged := f.call(t, "storage", "--verify")
	assertLedgerSuccess(t, plain, f.current)
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(plain.body, &fields))
	if _, present := fields["originals"]; present {
		t.Errorf("storage without --verify returned originals: %s", plain.body)
	}
	assertOriginalVerification(t, healthy, f.current, 2)
	assertOriginalVerification(t, damaged, f.current, 2, originalProblem{
		Refs: []string{f.take.Ref, alternate.Ref, secondScene.Ref}, Path: path, Digest: f.take.Digest, Integrity: "missing",
	})
}

func Test_CUE_371_VerifyOriginalsContinuesAfterDamageWithoutWrites(t *testing.T) {
	f := newStagePerformance(t)
	original := pcm16WAV(reelRate, 2, f.pcm)
	corrupt := originalTake(t, f, "01", "corrupt-alternate", changedStorageWAV(original, 1))
	unreadable := originalTake(t, f, "01", "unreadable-alternate", changedStorageWAV(original, 2))
	intact := originalTake(t, f, "01", "intact-alternate", changedStorageWAV(original, 4))
	// Substitute a different, still decodable retained file. Verification must
	// measure bytes, even when the substitute is itself an exact original.
	corruptPath := originalPathForDigest(t, f.root, corrupt.Digest)
	intactPath := originalPathForDigest(t, f.root, intact.Digest)
	writeStorageWAV(t, storagePath(t, f.root, corruptPath), mustReadSavedFile(t, storagePath(t, f.root, intactPath)))
	unreadablePath := originalPathForDigest(t, f.root, unreadable.Digest)
	unreadableFile := storagePath(t, f.root, unreadablePath)
	requireOK(t, os.Remove(unreadableFile))
	// A directory at the original path cannot be read as audio, even as root.
	requireOK(t, os.Mkdir(unreadableFile, 0o700))
	missingPath := originalPathForDigest(t, f.root, f.take.Digest)
	requireOK(t, os.Remove(storagePath(t, f.root, missingPath)))

	caller := t.TempDir()
	before, cacheBefore, callerBefore := snapshotTree(t, f.root), snapshotTree(t, f.cache), snapshotTree(t, caller)
	result := f.reopen(t, caller, f.now, "--project", f.root, "storage", "--verify")
	assertTree(t, f.root, before)
	assertTree(t, f.cache, cacheBefore)
	assertTree(t, caller, callerBefore)
	assertOriginalVerification(t, result, f.current, 4,
		originalProblem{Refs: []string{f.take.Ref}, Path: missingPath, Digest: f.take.Digest, Integrity: "missing"},
		originalProblem{Refs: []string{corrupt.Ref}, Path: corruptPath, Digest: corrupt.Digest, Integrity: "corrupt"},
		originalProblem{Refs: []string{unreadable.Ref}, Path: unreadablePath, Digest: unreadable.Digest, Integrity: "corrupt"},
	)
}

func Test_CUE_372_VerifyOriginalsGuidesExportAndClearsAfterExactRestoration(t *testing.T) {
	parent := newStagePerformance(t)
	child := saveWorkingCopy(t, parent, "recovery-copy", saveScript(t, saveNoChanges))
	listed := readStorageReport(t, child, "storage", "--verify")
	object := storageObjectFor(t, listed, child.take.Digest)
	recoveryPath := storagePath(t, parent.root, object.Path)
	childPath := storageMemberFor(t, object, child).Path
	memberPath := storagePath(t, child.root, childPath)
	original := mustReadSavedFile(t, memberPath)
	if object.Integrity != "verified" || voiceSampleDigest(original) != child.take.Digest {
		t.Fatalf("expected a verified recovery object and a matching retained take: %+v", object)
	}
	requireOK(t, os.Remove(memberPath))

	damaged := child.call(t, "storage", "--verify")
	retained := storageObjectFor(t, decodeStorageReport(t, damaged, child.current), child.take.Digest)
	if retained.Integrity != "verified" || retained.Path != object.Path || storageMemberFor(t, retained, child).Integrity != "missing" {
		t.Errorf("the existing recovery inventory must still describe the verified object and missing member: %+v", retained)
	}
	// A damaged family member is outside the selected parent's originals.
	parentCheck := parent.call(t, "storage", "--verify")

	out := filepath.Join(t.TempDir(), "recovered.wav")
	assertLedgerSuccess(t, child.call(t, "storage", "--export", object.Path, "--out", out), child.current)
	exported := mustReadSavedFile(t, out)
	if !slices.Equal(exported, original) || !slices.Equal(mustReadSavedFile(t, recoveryPath), original) {
		t.Fatal("recovery export did not preserve the exact original bytes")
	}
	assertPlaybackFileAbsent(t, memberPath)
	requireOK(t, os.WriteFile(memberPath, exported, 0o600))
	restored := child.call(t, "storage", "--verify")

	report, present := readOriginalVerification(t, damaged, child.current)
	if present {
		if report.Checked != 1 {
			t.Errorf("checked = %d, want one original in the selected copy", report.Checked)
		}
		assertOriginalProblems(t, report, originalProblem{
			Refs: []string{child.take.Ref}, Path: childPath, Digest: child.take.Digest, Integrity: "missing",
		})
		assertOriginalGuidance(t, report.Guidance)
		if report.Guidance != nil {
			assertOriginalText(t, *report.Guidance, `storage\s+--export\b`)
		}
	}
	assertOriginalVerification(t, parentCheck, parent.current, 1)
	assertOriginalVerification(t, restored, child.current, 1)
}

func Test_CUE_373_VerifyOriginalsHelpExplainsCoverage(t *testing.T) {
	for _, tc := range []struct {
		topic    string
		patterns []string
	}{
		{"storage", []string{
			`(?i)\boriginals\b`, `(?i)\btakes?\b`, `(?i)\bsounds?\b`, `(?i)listening samples?`, `(?i)generation references?`,
			`(?i)\b(?:scene|performance)\b[^.]*\bedits?\b`, `(?i)\bscene\b[^.]*\bmix(?:es)?\b`, `(?i)paid (?:orders?|recordings?|deliveries?)`,
			excludedOriginalsHelp(`program renders?`), excludedOriginalsHelp(`private auditions?`),
			`(?i)\bsource_path\b`, `(?i)\bimport\w*\b`,
			`(?i)(?:not (?:needed|required)|no longer (?:needed|required)|does not need|need not|can (?:remove|delete)|may (?:remove|delete)|provenance only|only provenance)`,
		}},
		{"check", []string{
			`--audit\b`, `(?i)(?:only[^.]*\b(?:saved )?program\b[^.]*\b(?:uses?|inputs?|depends on)\b|\b(?:saved )?program\b[^.]*\b(?:uses?|inputs?|depends on)\b[^.]*\bonly\b)`,
			`storage\s+--verify\b`,
		}},
	} {
		t.Run(tc.topic, func(t *testing.T) {
			result := runRecordingCommand(t, "help", tc.topic)
			if result.status != 0 {
				t.Fatalf("cue help %s failed: %s", tc.topic, result.body)
			}
			assertEquivalentWorkflowResults(t, result, runRecordingCommand(t, tc.topic, "--help"))
			assertOriginalText(t, editorialField[string](t, result.body, "description"), tc.patterns...)
		})
	}
}

func excludedOriginalsHelp(subject string) string {
	return `(?i)(?:exclud\w*|omit\w*|leave\w* out|skip\w*|except|not)[^.]*\b` + subject +
		`\b|\b` + subject + `\b[^.]*(?:excluded|omitted|skipped|not (?:checked|covered|included)|outside)`
}

func Test_CUE_373_VerifyOriginalsExcludesRendersAndPrivateAuditions(t *testing.T) {
	f := newStagePerformance(t)
	alternate := originalTake(t, f, "01", "unused-performance", changedStorageWAV(pcm16WAV(reelRate, 2, f.pcm), 1))
	render := readMasteredProgram(t, programFixture{immutableClipFixture: f.immutableClipFixture},
		f.call(t, "render", "program", "--gain-db", "-6"))
	assertLedgerSuccess(t, f.call(t, "cache", "--clear"), f.current)
	renderPath := originalPathForDigest(t, f.root, render.Digest)

	preview := f.apply(t, "retained-private-audition", `listen(audio.silence(133), label="Private scratch")`)
	audition := f.readRun(t, preview, "Private scratch").Audio[0]
	auditionPath := originalPathForDigest(t, f.root, voiceSampleDigest(f.export(t, audition.Handle)))
	before := f.call(t, "check", "program", "--audit", "--cold")
	audit := readDeliveryAudit(t, f.current, before)
	if before.status != 0 || len(audit.Findings) != 0 || audit.Cold == nil || audit.Cold.Digest != render.Digest {
		t.Fatalf("expected a saved program that audits and reproduces cleanly: %s", before.body)
	}

	alternatePath := originalPathForDigest(t, f.root, alternate.Digest)
	requireOK(t, os.Remove(storagePath(t, f.root, alternatePath)))
	assertEquivalentWorkflowResults(t, before, f.call(t, "check", "program", "--audit", "--cold"))

	requireOK(t, os.Remove(storagePath(t, f.root, renderPath)))
	requireOK(t, os.Remove(storagePath(t, f.root, auditionPath)))
	assertOriginalVerification(t, f.call(t, "storage", "--verify"), f.current, 2, originalProblem{
		Refs: []string{alternate.Ref}, Path: alternatePath, Digest: alternate.Digest, Integrity: "missing",
	})
}

func originalTake(t *testing.T, f *stagePerformanceFixture, scene, id string, data []byte) recordingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), id+".wav")
	requireOK(t, os.WriteFile(path, data, 0o600))
	var take recordingView
	f.current, take = importRecording(t, f.current, path, scene, "performance", id, "--project", f.root)
	requireOK(t, os.Remove(path))
	return take
}

func originalPathForDigest(t *testing.T, root, digest string) string {
	t.Helper()
	var paths []string
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		body, err := os.ReadFile(path)
		if err == nil && voiceSampleDigest(body) == digest {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			paths = append(paths, relative)
		}
		return err
	}))
	if len(paths) != 1 {
		t.Fatalf("expected one retained file with digest %s, got %v", digest, paths)
	}
	return paths[0]
}

func expectedOriginal(ref, digest string) originalProblem {
	return originalProblem{Refs: []string{ref}, Digest: digest, Integrity: "missing"}
}

func readOriginalVerification(t *testing.T, result commandResult, current projectIdentity) (originalVerification, bool) {
	t.Helper()
	assertLedgerSuccess(t, result, current)
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	raw := fields["originals"]
	if len(raw) == 0 || string(raw) == "null" {
		t.Errorf("storage --verify omitted the originals report")
		return originalVerification{}, false
	}
	var report originalVerification
	requireOK(t, json.Unmarshal(raw, &report))
	var members map[string]json.RawMessage
	requireOK(t, json.Unmarshal(raw, &members))
	if _, present := members["checked"]; !present || string(members["checked"]) == "null" {
		t.Errorf("originals.checked must be a file count: %s", raw)
	}
	if report.Problems == nil {
		t.Errorf("originals.problems must be a list: %s", raw)
	}
	if _, present := members["guidance"]; present != (len(report.Problems) != 0) || (present && report.Guidance == nil) {
		t.Errorf("originals.guidance must appear only for problems: %s", raw)
	}
	return report, true
}

func assertOriginalVerification(t *testing.T, result commandResult, current projectIdentity, checked int, want ...originalProblem) {
	t.Helper()
	report, present := readOriginalVerification(t, result, current)
	if !present {
		return
	}
	if report.Checked != checked {
		t.Errorf("checked = %d, want %d", report.Checked, checked)
	}
	assertOriginalProblems(t, report, want...)
	if len(want) > 0 {
		assertOriginalGuidance(t, report.Guidance)
	}
}

func assertOriginalProblems(t *testing.T, report originalVerification, want ...originalProblem) {
	t.Helper()
	if len(report.Problems) != len(want) {
		t.Errorf("problems = %+v, want %+v", report.Problems, want)
	}
	expected := make(map[string]originalProblem, len(want))
	for _, problem := range want {
		expected[problem.Path] = problem
	}
	for _, problem := range report.Problems {
		want, exists := expected[problem.Path]
		if !exists || !filepath.IsLocal(problem.Path) || problem.Digest != want.Digest ||
			problem.Integrity != want.Integrity || !slices.Equal(sortedOriginalRefs(problem.Refs), sortedOriginalRefs(want.Refs)) {
			t.Errorf("unexpected original problem %+v, want %+v", problem, want)
		}
		delete(expected, problem.Path)
	}
	for _, missing := range expected {
		t.Errorf("missing original problem %+v", missing)
	}
}

func sortedOriginalRefs(refs []string) []string {
	sorted := slices.Clone(refs)
	slices.Sort(sorted)
	return sorted
}

func assertOriginalGuidance(t *testing.T, guidance *string) {
	t.Helper()
	if guidance == nil || strings.TrimSpace(*guidance) == "" {
		t.Error("originals.guidance omitted the restoration instructions")
		return
	}
	assertOriginalText(t, *guidance,
		`(?i)\b(?:restore|replace|copy|put|return)\w*\b`,
		`(?i)\b(?:exact|original|unchanged|byte-identical|identical)\b[^.]*\bbytes\b|\bbytes\b[^.]*\b(?:exact|original|unchanged|byte-identical|identical)\b|\bbyte.for.byte\b`,
		`(?i)\b(?:path|location)s?\b`,
		`(?i)\bbackups?\b`,
		`(?i)\b(?:another|other|different) (?:project )?cop(?:y|ies)\b`,
	)
}

func assertOriginalText(t *testing.T, description string, patterns ...string) {
	t.Helper()
	var missing []string
	for _, pattern := range patterns {
		if !regexp.MustCompile(pattern).MatchString(description) {
			missing = append(missing, pattern)
		}
	}
	if len(missing) > 0 {
		t.Errorf("missing guidance matching %q in %q", missing, description)
	}
}
