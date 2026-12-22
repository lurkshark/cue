package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type soundAssetView struct {
	Ref              string `json:"ref"`
	SourceDigest     string `json:"source_digest"`
	SourceSampleRate int    `json:"source_sample_rate"`
	SourceStartFrame int    `json:"source_start_frame"`
	SourceEndFrame   int    `json:"source_end_frame"`
	SampleRate       int    `json:"sample_rate"`
	Channels         int    `json:"channels"`
	Frames           int    `json:"frames"`
	Digest           string `json:"digest"`
}

func Test_CUE_107_WholeSoundUsesCallerFileAndKeepsFractionalEOF(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	base := initProject(t, root)
	caller := t.TempDir()
	const name = "sword rehearsal.wav"
	writeStory(t, filepath.Join(root, name), "Invalid competing file in the project root.")
	// This signal cancels in mono. The stereo channels and the extra frame must survive.
	pcm := append(slices.Repeat([]int16{7200, -7200, -5300, 5300}, 2400), 9500, -9500)
	format, data := pcm16Chunks(reelRate, 2, pcm)
	original := riffWAV(format, wavChunk{"JUNK", []byte("odd")}, data)
	path := filepath.Join(caller, name)
	requireOK(t, os.WriteFile(path, original, 0o600))
	playback := newClipPlayback(t)
	result := playback.reopen(t, caller, playback.now, "--project", root, "sound", "blade", name)
	sound := readImportedSound(t, result, base.Project, "sound:blade", voiceSampleDigest(original), reelRate, 0, len(pcm)/2, len(pcm)/2)
	got, err := os.ReadFile(path)
	requireOK(t, err)
	if !bytes.Equal(got, original) {
		t.Fatal("sound import changed the original recording")
	}
	assertExchangeFile(t, filepath.Join(root, name), "Invalid competing file in the project root.")
	// A different recording at the original path must leave the saved sound intact.
	requireOK(t, os.WriteFile(path, pcm16WAV(reelRate, 2, listenStereoSamples(8000)), 0o600))
	output := filepath.Join(caller, "frozen blade.wav")
	exported := newClipPlayback(t).reopen(t, caller, playback.now, "--project", root, "export", sound.Ref, output)
	assertLedgerSuccess(t, exported, result.projectIdentity)
	assertSoundWAV(t, output, sound.Digest, pcm)
}

func Test_CUE_107_MonoExcerptReportsSourceAndWorkingFrameCounts(t *testing.T) {
	f := newStagePerformance(t)
	const sourceRate, start, end = 24000, 24, 97
	original := pcm16WAV(sourceRate, 1, slices.Repeat([]int16{6000}, end))
	path := filepath.Join(t.TempDir(), "mono.wav")
	requireOK(t, os.WriteFile(path, original, 0o600))
	result := f.call(t, "sound", "mono-blade", path, "1", "5")
	const frames = 2 * (end - start)
	sound := readImportedSound(t, result, f.current.Project, "sound:mono-blade", voiceSampleDigest(original), sourceRate, start, end, frames)
	f.current = result.projectIdentity
	requireOK(t, os.Remove(path))
	output := filepath.Join(t.TempDir(), "stereo.wav")
	assertLedgerSuccess(t, f.call(t, "export", sound.Ref, output), f.current)
	assertSoundWAV(t, output, sound.Digest, slices.Repeat([]int16{6000, 6000}, frames))
}

func Test_CUE_107_ExtractsExactWindowFromSupersededRecording(t *testing.T) {
	f := newStagePerformance(t)
	path := filepath.Join(t.TempDir(), "replacement.wav")
	replacement := pcm16WAV(reelRate, 2, slices.Repeat([]int16{2000, 4000}, stagedSourceFrames))
	requireOK(t, os.WriteFile(path, replacement, 0o600))
	var alternate recordingView
	f.current, alternate = importRecording(t, f.current, path, "01", "performance", "garden-retake", "--project", f.root)
	f.current = assertSceneWrite(t, f.current, f.call(t, selectionArgs("01", alternate.Ref, f.current.Revision, "Use the clearer garden reading.")...))
	assertRecordingReport(t, f.current, "01", f.call(t, "check", "01"), currentRecording("performance", alternate))

	// Rounded-up EOF includes the fractional final millisecond in the source clock.
	const start = 901 * reelFramesPerMS
	result := f.call(t, "sound", "garden-rattle", f.take.Ref, "901", "1001")
	sound := readImportedSound(t, result, f.current.Project, "sound:garden-rattle", f.take.Digest, reelRate, start, stagedSourceFrames, stagedSourceFrames-start)
	f.current = result.projectIdentity
	output := filepath.Join(t.TempDir(), "rattle.wav")
	assertLedgerSuccess(t, f.call(t, "export", sound.Ref, output), f.current)
	assertSoundWAV(t, output, sound.Digest, f.pcm[2*start:])
	f.assertOriginal(t)
	assertRecordingReport(t, f.current, "01", f.call(t, "check", "01"), currentRecording("performance", alternate))
}

func Test_CUE_107_RejectsSilentSelectionAndEmptyRecording(t *testing.T) {
	f := newStagePerformance(t)
	pcm := append(listenStereoSamples(48), make([]int16, 96)...)
	for _, tc := range []struct {
		name   string
		pcm    []int16
		bounds []string
		code   string
	}{
		{"silent-selection", pcm, []string{"1", "2"}, "SILENT_AUDIO"},
		{"empty-recording", nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name+".wav")
			original := pcm16WAV(reelRate, 2, tc.pcm)
			requireOK(t, os.WriteFile(path, original, 0o600))
			before := snapshotTree(t, f.root)
			result := f.call(t, append([]string{"sound", tc.name, path}, tc.bounds...)...)
			assertSoundRejection(t, result, tc.code)
			assertLedgerSuccess(t, f.call(t, "status"), f.current)
			assertTree(t, f.root, before)
			got, err := os.ReadFile(path)
			requireOK(t, err)
			if !bytes.Equal(got, original) {
				t.Fatal("rejected sound import changed its source")
			}
		})
	}
}

func Test_CUE_108_HostedPreviewAndApplyFreezeExactEditedAudio(t *testing.T) {
	f := newStagePerformance(t)
	const script = stagedScene + `
edit = scene.edit.audio
project.add_sound("blade", edit.clip_frames(9001, 11003))
project.add_sound("hilt", edit.clip(421, 479))
report(project.sound("blade").audio)
report(project.sound("hilt").audio)
`
	f.commit(t, "shorten-before-extraction", stagedScene+stagedRepair)
	pcm := f.repairedPCM()
	before := snapshotTree(t, f.root)
	preview := f.run(t, f.now, script)
	assertLedgerSuccess(t, preview, f.current)
	for i, report := range workingPreviewReports(t, preview, 2) {
		var audio struct{ Frames int }
		requireOK(t, json.Unmarshal(report, &audio))
		if want := []int{2002, (479 - 421) * reelFramesPerMS}[i]; audio.Frames != want {
			t.Errorf("staged lookup returned %d frames, want %d", audio.Frames, want)
		}
	}
	assertSoundCatalog(t, f)
	assertTree(t, f.root, before)

	failed := f.apply(t, "extract-sounds", script+"fail(\"Discard the complete batch\")\n")
	assertPlaybackFailure(t, failed, "SCRIPT_FAILED")
	assertWorkingErrorLine(t, failed, 8)
	assertSoundCatalog(t, f)
	assertTree(t, f.root, before)
	f.commit(t, "extract-sounds", script)
	assertSoundCatalog(t, f, "sound:blade", "sound:hilt")
	first := f.call(t, "show", "sound:blade")
	assertLedgerSuccess(t, first, f.current)
	var frozen soundAssetView
	requireOK(t, json.Unmarshal(first.body, &frozen))
	prior := f.currentEdit(t)
	f.commit(t, "cut-through-extracted-passage", stagedScene+"scene.set_edit(scene.edit.audio.remove(175, 230))\n")
	if f.currentEdit(t).Digest == prior.Digest {
		t.Fatal("fixture did not change the source edit")
	}
	f.playbackFixture = newClipPlayback(t)
	assertSoundCatalog(t, f, "sound:blade", "sound:hilt")
	recipe := filepath.Join(t.TempDir(), "reuse-sound.star")
	requireOK(t, os.WriteFile(recipe, []byte(`listen(project.sound("blade").audio, label="Saved blade")`), 0o600))
	reopened := f.readRun(t, f.call(t, "run", recipe), "Saved blade")
	assertListenStereo(t, f.export(t, reopened.Audio[0].Handle), pcm[2*9001:2*11003])
	for _, tc := range []struct {
		id         string
		start, end int
	}{
		{"blade", 9001, 11003},
		{"hilt", 421 * reelFramesPerMS, 479 * reelFramesPerMS},
	} {
		t.Run(tc.id, func(t *testing.T) {
			ref := "sound:" + tc.id
			shown := f.call(t, "show", ref)
			assertLedgerSuccess(t, shown, f.current)
			var sound soundAssetView
			requireOK(t, json.Unmarshal(shown.body, &sound))
			if sound.Ref != ref || sound.Frames != tc.end-tc.start || (tc.id == "blade" && sound != frozen) {
				t.Fatalf("expected stable extraction %s with %d frames, got %s", ref, tc.end-tc.start, shown.body)
			}
			want := pcm[2*tc.start : 2*tc.end]
			output := filepath.Join(t.TempDir(), tc.id+".wav")
			assertLedgerSuccess(t, f.call(t, "export", ref, output), f.current)
			assertSoundWAV(t, output, sound.Digest, want)
			listen := f.call(t, "listen", ref, "--stereo")
			assertLedgerSuccess(t, listen, f.current)
			view := assertListenInterval(t, listen, sound.Digest, reelRate, 0, len(want)/2)
			assertListenStereo(t, listenAudioURL(t, view.AudioURL), want)
		})
	}
}

func Test_CUE_108_RejectsCollisionsInvalidRangesAndDamagedMedia(t *testing.T) {
	f := newStagePerformance(t)
	const id, ref = "blade", "sound:blade"
	result := f.call(t, "sound", id, f.take.Ref, "100", "125")
	sound := readImportedSound(t, result, f.current.Project, ref, f.take.Digest, reelRate, 100*reelFramesPerMS, 125*reelFramesPerMS, 25*reelFramesPerMS)
	f.current = result.projectIdentity
	before := snapshotTree(t, f.root)
	assertSoundRejection(t, f.call(t, "sound", id, f.take.Ref, "300", "350"), "")
	assertSoundRejection(t, f.call(t, "sound", "past-eof", f.take.Ref, "990", "1002"), "")
	assertSoundRejection(t, f.apply(t, "colliding-sounds", stagedScene+`
project.add_sound("uncommitted", scene.edit.audio.clip(250, 300))
project.add_sound("blade", scene.edit.audio.clip(300, 350))
`), "")
	assertSoundCatalog(t, f, ref)
	assertTree(t, f.root, before)

	output := filepath.Join(t.TempDir(), "intact.wav")
	assertLedgerSuccess(t, f.call(t, "export", ref, output), f.current)
	wav := assertSoundWAV(t, output, sound.Digest, f.pcm[2*sound.SourceStartFrame:2*sound.SourceEndFrame])
	t.Run("damaged retained asset", func(t *testing.T) {
		restore := damageRetainedRecording(t, f.root, wav)
		t.Cleanup(restore)
		before := snapshotTree(t, f.root)
		output := filepath.Join(t.TempDir(), "damaged.wav")
		for _, args := range [][]string{{"export", ref, output}, {"listen", ref, "--stereo", "--out", output}} {
			result := f.call(t, args...)
			assertSoundRejection(t, result, "STALE_AUDIO_SOURCE")
			assertSceneErrorSubject(t, result, ref)
			assertPlaybackFileAbsent(t, output)
		}
		assertTree(t, f.root, before)
	})
	t.Run("damaged retained source", func(t *testing.T) {
		restore := damageRetainedRecording(t, f.root, pcm16WAV(reelRate, 2, f.pcm))
		t.Cleanup(restore)
		before := snapshotTree(t, f.root)
		result := f.call(t, "sound", "damaged", f.take.Ref)
		assertSoundRejection(t, result, "STALE_AUDIO_SOURCE")
		assertSceneErrorSubject(t, result, f.take.Ref)
		assertSoundCatalog(t, f, ref)
		assertTree(t, f.root, before)
	})
}

func Test_CUE_108_SoundHelpAndHostedSymbolsWorkWithoutAProject(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ command, shape string }{
		{"sound", `\bsound\s+<?ID>?\s+<?FILE(?:_OR_REF)?\b`},
		{"sounds", `\bsounds\b`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			help := runRecordingCommand(t, "help", tc.command)
			if help.status != 0 {
				t.Fatalf("help %s failed: %s", tc.command, help.body)
			}
			assertEquivalentWorkflowResults(t, help, runRecordingCommand(t, tc.command, "--help"))
			assertWorkflowGuidance(t, help.body, tc.shape)
			assertWorkflowGuidance(t, runRecordingCommand(t, "help").body, tc.shape)
		})
	}
	for _, name := range []string{"project.sound", "project.add_sound", "Sound.audio"} {
		t.Run(name, func(t *testing.T) {
			findHostedSymbol(t, readHostedAPI(t, runRecordingCommand(t, "api", name)), name)
		})
	}
}

func readImportedSound(t *testing.T, result commandResult, project, ref, sourceDigest string, rate, start, end, frames int) soundAssetView {
	t.Helper()
	assertInterviewSuccess(t, result, project)
	want := soundAssetView{Ref: ref, SourceDigest: sourceDigest, SourceSampleRate: rate,
		SourceStartFrame: start, SourceEndFrame: end, SampleRate: reelRate, Channels: 2, Frames: frames}
	var sound soundAssetView
	requireOK(t, json.Unmarshal(result.body, &sound))
	want.Digest = sound.Digest
	if sound != want || sound.Digest == "" {
		t.Fatalf("sound metadata = %+v, want %+v with an output digest", sound, want)
	}
	return sound
}

func assertSoundCatalog(t *testing.T, f *stagePerformanceFixture, refs ...string) {
	t.Helper()
	result := f.call(t, "sounds")
	assertLedgerSuccess(t, result, f.current)
	var catalog struct {
		Sounds []struct{ Ref string }
	}
	requireOK(t, json.Unmarshal(result.body, &catalog))
	var got []string
	for _, sound := range catalog.Sounds {
		got = append(got, sound.Ref)
	}
	if catalog.Sounds == nil || !slices.Equal(got, refs) {
		t.Fatalf("want ordered catalog %v, got %s", refs, result.body)
	}
}

func assertSoundWAV(t *testing.T, path, digest string, pcm []int16) []byte {
	t.Helper()
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	assertListenStereo(t, wav, pcm)
	if got := voiceSampleDigest(wav); got != digest {
		t.Errorf("export digest = %s, want %s", got, digest)
	}
	return wav
}

func assertSoundRejection(t *testing.T, result commandResult, code string) {
	t.Helper()
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" || code != "" && result.Error.Code != code {
		t.Errorf("expected a sound diagnostic (code %q if specified), got %s", code, result.body)
	}
}
