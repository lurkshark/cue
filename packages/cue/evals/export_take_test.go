package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func Test_CUE_297_RetiredAndAlternateOriginals(t *testing.T) {
	mp3 := openRouterRelay(t)
	root, current, source := sceneBookProject(t, "integrated-scene@2")
	current = writeBookScene(t, current, "01", readyScene(source))
	wavTake, wav := importReuseTake(t, &current, "01", "performance", "first", 2600)
	path := filepath.Join(t.TempDir(), "alternate.wav")
	requireOK(t, os.WriteFile(path, mp3, 0600))
	current, mp3Take := importRecording(t, current, path, "01", "performance", "second")
	requireOK(t, os.Remove(path))
	h := newQuoteHost(t, root)
	current = assertSceneWrite(t, current, h.call(t, "", "retire", "scene:01", "--base", current.Revision, "--reason", "Keep the readings for later."))
	for _, tc := range []struct {
		take     recordingView
		original []byte
		format   string
	}{{wavTake, wav, "wav"}, {mp3Take, mp3, "mp3"}} {
		shown := readRecording(t, h.call(t, "", "show", tc.take.Ref))
		out := filepath.Join(t.TempDir(), "unchanged.audio")
		result := h.call(t, "", "export", tc.take.Ref, out)
		assertLedgerSuccess(t, result, current)
		var got struct{ Ref, Path, Format, Digest string }
		requireOK(t, json.Unmarshal(result.body, &got))
		if got.Ref != tc.take.Ref || got.Path != out || got.Format != tc.format || got.Digest != shown.Digest {
			t.Errorf("unexpected receipt %s", result.body)
		}
		data, err := os.ReadFile(out)
		requireOK(t, err)
		if !bytes.Equal(data, tc.original) {
			t.Error("recording was converted")
		}
	}
}

func Test_CUE_298_OfflineAfterMove(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@2")
	current = writeBookScene(t, current, "01", readyScene(source))
	take, original := importReuseTake(t, &current, "01", "performance", "local", 1800)
	t.Chdir(t.TempDir())
	moved := filepath.Join(t.TempDir(), "moved")
	requireOK(t, os.Rename(root, moved))
	before := snapshotTree(t, moved)
	result := newQuoteHost(t, moved).call(t, "", "export", take.Ref, "copy.wav")
	assertLedgerSuccess(t, result, current)
	actual, err := os.ReadFile("copy.wav")
	requireOK(t, err)
	if !bytes.Equal(actual, original) {
		t.Error("different original")
	}
	assertTree(t, moved, before)
}

func Test_CUE_299_RejectMissingDamagedAndExisting(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@2")
	current = writeBookScene(t, current, "01", readyScene(source))
	take, original := importReuseTake(t, &current, "01", "performance", "keep", 1900)
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	h := newQuoteHost(t, root)
	reject := func(ref, code string) {
		before := snapshotTree(t, dir)
		result := h.call(t, "", "export", ref, path)
		assertPlaybackFailure(t, result, code)
		if code == "STALE_AUDIO_SOURCE" {
			assertSceneErrorSubject(t, result, ref)
		}
		assertTree(t, dir, before)
	}
	reject("take:unknown", "TAKE_NOT_FOUND")
	writeStory(t, path, "existing")
	reject(take.Ref, "EXPORT_EXISTS")
	assertExchangeFile(t, path, "existing")
	requireOK(t, os.Remove(path))
	retained := storedRecording(t, root, original)
	original[len(original)-1] ^= 1
	requireOK(t, os.Chmod(retained, 0600))
	requireOK(t, os.WriteFile(retained, original, 0600))
	reject(take.Ref, "STALE_AUDIO_SOURCE")
	requireOK(t, os.Remove(retained))
	reject(take.Ref, "STALE_AUDIO_SOURCE")
}
