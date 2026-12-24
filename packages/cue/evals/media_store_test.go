package evals_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func Test_CUE_152_RelatedSavesShareObjectsAndVerifyEachWorkingFile(t *testing.T) {
	parent := newStagePerformance(t)
	original := pcm16WAV(reelRate, 2, parent.pcm)
	first := saveWorkingCopy(t, parent, "first", saveScript(t, saveNoChanges))
	other := changedStorageWAV(original, 1)
	incoming := filepath.Join(t.TempDir(), "alternate.wav")
	requireOK(t, os.WriteFile(incoming, other, 0o600))
	var alternate recordingView
	first.current, alternate = importRecording(t, first.current, incoming, "01", "performance", "alternate", "--project", first.root)
	requireOK(t, os.Remove(incoming))
	second := saveWorkingCopy(t, first, "second", saveScript(t, saveNoChanges))

	wantBytes := int64(3*len(original) + 2*len(other))
	listed := readStorageReport(t, parent, "storage")
	verified := readStorageReport(t, second, "storage", "--verify")
	for _, report := range []storageReport{listed, verified} {
		if report.LogicalBytes != wantBytes || report.DistinctObjects != 2 || len(report.Objects) != 2 || !*report.SharedRecoveryAvailable {
			t.Fatalf("related saves must report %d logical bytes, two distinct objects and available recovery: %+v", wantBytes, report)
		}
	}
	shared := storageObjectFor(t, verified, parent.take.Digest)
	unique := storageObjectFor(t, verified, alternate.Digest)
	for _, object := range []storageObject{shared, unique} {
		if otherView := storageObjectFor(t, listed, object.Digest); otherView.Path != object.Path {
			t.Errorf("related projects listed different recovery paths for the same digest: %q and %q", otherView.Path, object.Path)
		}
	}
	assertVerifiedStorageObject(t, parent.root, shared, original, parent, first, second)
	assertVerifiedStorageObject(t, parent.root, unique, other, first, second)

	working := storagePath(t, first.root, storageMemberFor(t, shared, first).Path)
	secondWorking := storagePath(t, second.root, storageMemberFor(t, shared, second).Path)
	parentWorking := storagePath(t, parent.root, storageMemberFor(t, shared, parent).Path)
	recovery := storagePath(t, parent.root, shared.Path)
	for _, tc := range []struct {
		integrity string
		body      []byte
	}{
		{integrity: "missing"},
		{integrity: "substituted", body: other},
		{integrity: "corrupt", body: changedStorageWAV(original, 2)},
	} {
		t.Run(tc.integrity, func(t *testing.T) {
			if tc.body == nil {
				requireOK(t, os.Remove(working))
			} else {
				// An in-place write also detects unsafe hard links to working media.
				writeStorageWAV(t, working, tc.body)
			}
			for _, path := range []string{parentWorking, secondWorking, recovery} {
				if !bytes.Equal(mustReadSavedFile(t, path), original) {
					t.Fatalf("changing %s also changed %s", working, path)
				}
			}
			result := second.call(t, "storage", "--verify")
			report := decodeStorageReport(t, result, second.current)
			if report.LogicalBytes != wantBytes || report.DistinctObjects != 2 || len(report.Objects) != 2 {
				t.Errorf("damage must preserve the expected inventory: %s", result.body)
			}
			object := storageObjectFor(t, report, shared.Digest)
			if member := storageMemberFor(t, object, first); member.Integrity != tc.integrity || filepath.Join(first.root, member.Path) != working {
				t.Errorf("expected the first copy's member to be %s at its recorded path, got %+v", tc.integrity, member)
			}
			if object.Path != shared.Path || object.Integrity != "verified" {
				t.Errorf("the recovery object should remain verified at its recorded path: %+v", object)
			}
			for _, copy := range []*stagePerformanceFixture{parent, second} {
				if member := storageMemberFor(t, object, copy); member.Integrity != "verified" {
					t.Errorf("unaffected member lost verification: %+v", member)
				}
			}

			out := filepath.Join(t.TempDir(), "recovered.wav")
			assertLedgerSuccess(t, first.call(t, "storage", "--export", object.Path, "--out", out), first.current)
			got := mustReadSavedFile(t, out)
			if !bytes.Equal(got, original) {
				t.Fatal("recovery returned bytes from the damaged working copy")
			}
			writeStorageWAV(t, working, got)
		})
	}
	assertSavedAudio(t, first, first.take.Ref, first.take.Digest, first.pcm)
	assertSavedAudio(t, second, second.take.Ref, second.take.Digest, second.pcm)
}

func Test_CUE_153_ExportsOnlyTheExactListedVerifiedObject(t *testing.T) {
	parent := newStagePerformance(t)
	child := saveWorkingCopy(t, parent, "export", saveScript(t, saveNoChanges))
	report := readStorageReport(t, child, "storage")
	object := storageObjectFor(t, report, child.take.Digest)
	recovery := storagePath(t, parent.root, object.Path)
	original := pcm16WAV(reelRate, 2, parent.pcm)
	destination := t.TempDir()
	const name = "export.wav"
	out := filepath.Join(destination, name)
	assertLedgerSuccess(t, child.reopen(t, destination, child.now, "--project", child.root, "storage", "--export", object.Path, "--out", name), child.current)
	if !bytes.Equal(mustReadSavedFile(t, out), original) {
		t.Fatal("export changed the original WAV bytes")
	}
	occupied := changedStorageWAV(original, 3)
	requireOK(t, os.WriteFile(out, occupied, 0o600))
	assertStorageRejection(t, child.call(t, "storage", "--export", object.Path, "--out", out))
	if !bytes.Equal(mustReadSavedFile(t, out), occupied) {
		t.Fatal("export overwrote the occupied destination")
	}
	if !bytes.Equal(mustReadSavedFile(t, recovery), original) {
		t.Fatal("editing the exported file changed the recovery object")
	}

	storeDir := filepath.Dir(object.Path)
	unlisted := filepath.Join(storeDir, "unlisted.wav")
	requireOK(t, os.WriteFile(filepath.Join(parent.root, unlisted), original, 0o600))
	for _, selector := range []string{
		unlisted,
		"../" + object.Path,
		".cue/../" + object.Path,
	} {
		t.Run(selector, func(t *testing.T) {
			fresh := filepath.Join(t.TempDir(), "rejected.wav")
			assertStorageRejection(t, child.call(t, "storage", "--export", selector, "--out", fresh))
			assertStorageAbsent(t, fresh)
		})
	}

	t.Run("linked destination directory and file", func(t *testing.T) {
		realDir := t.TempDir()
		linkDir := filepath.Join(destination, "linked-dir")
		requireOK(t, os.Symlink(realDir, linkDir))
		assertStorageRejection(t, child.call(t, "storage", "--export", object.Path, "--out", filepath.Join(linkDir, name)))
		assertStorageAbsent(t, filepath.Join(realDir, name))

		link := filepath.Join(destination, "linked.wav")
		missingTarget := filepath.Join(realDir, "linked-target.wav")
		requireOK(t, os.Symlink(missingTarget, link))
		assertStorageRejection(t, child.call(t, "storage", "--export", object.Path, "--out", link))
		assertStorageAbsent(t, missingTarget)
		gotTarget, err := os.Readlink(link)
		requireOK(t, err)
		if gotTarget != missingTarget {
			t.Fatalf("export replaced the destination link with %q", gotTarget)
		}
	})
	t.Run("linked recorded object", func(t *testing.T) {
		held := filepath.Join(t.TempDir(), "genuine.wav")
		requireOK(t, os.Rename(recovery, held))
		requireOK(t, os.Symlink(held, recovery))
		t.Cleanup(func() {
			requireOK(t, os.Remove(recovery))
			requireOK(t, os.Rename(held, recovery))
		})
		fresh := filepath.Join(t.TempDir(), "linked-source.wav")
		assertStorageRejection(t, child.call(t, "storage", "--export", object.Path, "--out", fresh))
		assertStorageAbsent(t, fresh)
	})
	t.Run("corrupt recorded object with intact working files", func(t *testing.T) {
		writeStorageWAV(t, recovery, changedStorageWAV(original, 4))
		t.Cleanup(func() { writeStorageWAV(t, recovery, original) })
		fresh := filepath.Join(t.TempDir(), "corrupt-source.wav")
		assertStorageRejection(t, child.call(t, "storage", "--export", object.Path, "--out", fresh))
		assertStorageAbsent(t, fresh)
		result := child.call(t, "storage", "--verify")
		verified := storageObjectFor(t, decodeStorageReport(t, result, child.current), object.Digest)
		if verified.Integrity != "corrupt" || storageMemberFor(t, verified, child).Integrity != "verified" {
			t.Errorf("verification must identify a corrupt recovery object and intact working media: %+v", verified)
		}
		assertSavedAudio(t, child, child.take.Ref, child.take.Digest, child.pcm)
	})
}

func Test_CUE_153_DetachedCopyRetainsCitedEvidenceAndFrozenPlayback(t *testing.T) {
	parent := newStagePerformance(t)
	edit, audition, history := prepareSaveEvidence(t, parent)
	proposeSavedOptions(t, parent)
	child := saveWorkingCopy(t, parent, "detached", saveScript(t, saveNoChanges))
	choice := assertProposalCount(t, child.call(t, "proposals"), child.current, 3)[2]
	detail := readFrozenChoice(t, child.call(t, "show", choice.ID), child.current)
	windows := []analysisSpan{pauseWindow(2), {600, 710}}
	assertSavedWindows(t, detail, windows...)
	issue := child.issue(t, "opening-defect")
	wantCited := playStorageCitation(t, child, issue)
	wantEdit := playStorageStereo(t, child, edit.Ref, edit.Digest, edit.TotalFrames)
	wantAudition := exportSavedAudition(t, child, audition.Handle)
	_, _, editedPCM := readListenWAV(t, wantEdit)
	preview := pausePCM(editedPCM, 140)

	newRoot := filepath.Join(t.TempDir(), "local-production")
	requireOK(t, os.Rename(child.root, newRoot))
	withholdSavedEvidence(t, parent.root)
	withholdSavedEvidence(t, parent.cache)
	withholdSavedEvidence(t, child.cache)
	child.root, child.cache = newRoot, t.TempDir()
	assertLedgerSuccess(t, child.reopen(t, child.root, child.now, "status"), child.current)

	assertSavedIssueHistory(t, child, issue.ID, history)
	if got := playStorageCitation(t, child, child.issue(t, issue.ID)); !bytes.Equal(got, wantCited) {
		t.Error("detaching changed playback of the cited original")
	}
	if got := playStorageStereo(t, child, edit.Ref, edit.Digest, edit.TotalFrames); !bytes.Equal(got, wantEdit) {
		t.Error("detaching changed playback of the verified repair")
	}
	if got := exportSavedAudition(t, child, audition.Handle); !bytes.Equal(got, wantAudition) {
		t.Error("detaching changed the retained audition")
	}
	assertFrozenPlayback(t, child, detail, preview, windows)
	proposalExpiry := time.UnixMilli(choice.ExpiresAt)
	lastValid := child.reopen(t, child.root, proposalExpiry.Add(-time.Millisecond), "show", choice.ID)
	if got := readFrozenChoice(t, lastValid, child.current); got.Applicability != "applicable" || got.ExpiresAt != choice.ExpiresAt {
		t.Errorf("detaching made the proposal inapplicable before its original deadline: %+v", got.frozenSummary)
	}

	auditionExpiry := time.UnixMilli(audition.ExpiresAt)
	expiredAudition := child.reopen(t, child.root, auditionExpiry, "listen", audition.Handle)
	assertPlaybackFailure(t, expiredAudition, "AUDIO_HANDLE_EXPIRED")
	assertSceneErrorSubject(t, expiredAudition, audition.Handle)
	child.now = proposalExpiry
	expired := readFrozenChoice(t, child.call(t, "show", choice.ID), child.current)
	if expired.Applicability != "expired" || expired.ExpiresAt != choice.ExpiresAt {
		t.Errorf("detaching changed the proposal's original deadline: %+v", expired.frozenSummary)
	}
	assertFrozenApplyRejection(t, child.call(t, frozenApplyArgs(choice.ID)...), "(?i)expired|expir")
	assertFrozenPlayback(t, child, expired, preview, windows)

	report := readStorageReport(t, child, "storage", "--verify")
	if *report.SharedRecoveryAvailable {
		t.Fatalf("detached verification must report shared recovery unavailable: %+v", report)
	}
	raw := storageObjectFor(t, report, child.take.Digest)
	if member := storageMemberFor(t, raw, child); member.Integrity != "verified" {
		t.Errorf("detached copy should still verify its original recording: %+v", member)
	}

	// Parsing the WAV still succeeds after a one-byte edit. Playback must check its digest.
	for _, evidence := range []struct {
		ref, digest string
		args        []string
	}{
		{child.take.Ref, child.take.Digest, issue.ListenArgs},
		{choice.ID, choice.PreviewDigest, []string{"listen", choice.ID}},
	} {
		t.Run(evidence.ref, func(t *testing.T) {
			object := storageObjectFor(t, report, evidence.digest)
			path := storagePath(t, child.root, storageMemberFor(t, object, child).Path)
			original := mustReadSavedFile(t, path)
			writeStorageWAV(t, path, changedStorageWAV(original, 1))
			t.Cleanup(func() { writeStorageWAV(t, path, original) })
			result := child.call(t, evidence.args...)
			assertPlaybackFailure(t, result, "STALE_AUDIO_SOURCE")
			assertSceneErrorSubject(t, result, evidence.ref)
		})
	}
}

type storageReport struct {
	LogicalBytes            int64           `json:"logical_bytes"`
	DistinctObjects         int             `json:"distinct_objects"`
	SharedRecoveryAvailable *bool           `json:"shared_recovery_available"`
	Objects                 []storageObject `json:"objects"`
}

type storageObject struct {
	Path      string          `json:"path"`
	Digest    string          `json:"digest"`
	Bytes     int64           `json:"bytes"`
	Integrity string          `json:"integrity"`
	Members   []storageMember `json:"members"`
}

type storageMember struct {
	Project   string `json:"project"`
	Path      string `json:"path"`
	Integrity string `json:"integrity"`
}

func readStorageReport(t *testing.T, f *stagePerformanceFixture, args ...string) storageReport {
	t.Helper()
	result := f.call(t, args...)
	assertLedgerSuccess(t, result, f.current)
	return decodeStorageReport(t, result, f.current)
}

func decodeStorageReport(t *testing.T, result commandResult, current projectIdentity) storageReport {
	t.Helper()
	var report storageReport
	requireOK(t, json.Unmarshal(result.body, &report))
	if result.projectIdentity != current || report.SharedRecoveryAvailable == nil || report.Objects == nil {
		t.Fatalf("expected the project identity, recovery availability and object inventory, got %s", result.body)
	}
	return report
}

func storageObjectFor(t *testing.T, report storageReport, digest string) storageObject {
	t.Helper()
	var matches []storageObject
	for _, object := range report.Objects {
		if object.Digest == digest {
			matches = append(matches, object)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected one object for digest %s, got %+v", digest, matches)
	}
	return matches[0]
}

func storageMemberFor(t *testing.T, object storageObject, f *stagePerformanceFixture) storageMember {
	t.Helper()
	var matches []storageMember
	for _, member := range object.Members {
		if member.Project == f.current.Project {
			matches = append(matches, member)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected one retained path in project %s for digest %s, got %+v", f.current.Project, object.Digest, matches)
	}
	return matches[0]
}

func assertVerifiedStorageObject(t *testing.T, root string, object storageObject, body []byte, projects ...*stagePerformanceFixture) {
	t.Helper()
	if object.Bytes != int64(len(body)) || object.Integrity != "verified" || len(object.Members) != len(projects) {
		t.Fatalf("expected a verified %d-byte object with %d members, got %+v", len(body), len(projects), object)
	}
	if !bytes.Equal(mustReadSavedFile(t, storagePath(t, root, object.Path)), body) {
		t.Errorf("recovery object %q does not contain the recorded bytes", object.Path)
	}
	for _, copy := range projects {
		member := storageMemberFor(t, object, copy)
		if member.Integrity != "verified" || !bytes.Equal(mustReadSavedFile(t, storagePath(t, copy.root, member.Path)), body) {
			t.Errorf("member %+v does not verify against the expected bytes", member)
		}
	}
}

func storagePath(t *testing.T, root, path string) string {
	t.Helper()
	if !filepath.IsLocal(path) || path == "." || path != filepath.Clean(path) {
		t.Fatalf("expected a recorded relative file path, got %q", path)
	}
	return filepath.Join(root, path)
}

func changedStorageWAV(original []byte, mask byte) []byte {
	body := slices.Clone(original)
	body[len(body)-1] ^= mask
	return body
}

func writeStorageWAV(t *testing.T, path string, body []byte) {
	t.Helper()
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
		requireOK(t, os.Chmod(path, mode|0o200))
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	requireOK(t, os.WriteFile(path, body, mode))
	requireOK(t, os.Chmod(path, mode))
}

func assertStorageRejection(t *testing.T, result commandResult) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("valid flag shape should reach storage validation, got %s", result.body)
	}
}

func assertStorageAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("rejected export left a file at %q: %v", path, err)
	}
}

func playStorageCitation(t *testing.T, f *stagePerformanceFixture, issue editorialIssue) []byte {
	t.Helper()
	result := f.call(t, issue.ListenArgs...)
	assertLedgerSuccess(t, result, f.current)
	view := assertListenInterval(t, result, issue.AudioSHA256, reelRate, issue.StartMS*mixFramesPerMS, issue.EndMS*mixFramesPerMS)
	return listenAudioURL(t, view.AudioURL)
}

func playStorageStereo(t *testing.T, f *stagePerformanceFixture, ref, digest string, frames int) []byte {
	t.Helper()
	result := f.call(t, "listen", ref, "--stereo")
	assertLedgerSuccess(t, result, f.current)
	view := assertListenInterval(t, result, digest, reelRate, 0, frames)
	return listenAudioURL(t, view.AudioURL)
}
