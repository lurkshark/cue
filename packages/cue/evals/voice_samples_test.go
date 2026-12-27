package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func Test_CUE_031_CompareRetainedListeningSamplesInAttachmentOrder(t *testing.T) {
	root, current, voice := voiceSampleProject(t)
	caller := t.TempDir()
	scope := []string{"--project", root}
	inputs := []struct {
		name string
		wav  []byte
	}{
		{"z first reading.wav", pcm16WAV(16000, 1, slices.Repeat([]int16{5200}, 1600))},
		{"a second reading.wav", pcm16WAV(48000, 2, slices.Repeat([]int16{-7400, -7400}, 4800))},
	}
	var digests []string
	for _, input := range inputs {
		writeStory(t, filepath.Join(root, input.name), "Invalid competing project-relative audio.")
		path := filepath.Join(caller, input.name)
		requireOK(t, os.WriteFile(path, input.wav, 0o644))
		t.Chdir(caller)
		result := runRecordingCommand(t, append(scope, voiceReferenceArgs(input.name, "listening")...)...)
		assertInterviewSuccess(t, result, current.Project)
		current = result.projectIdentity
		digests = append(digests, voiceSampleDigest(input.wav))
		requireOK(t, os.Remove(path))
	}

	before := snapshotTree(t, root)
	reopened := voiceSampleReopen(t, caller)
	shown := reopened(append(scope, "show", voice.Ref)...)
	state := readVoiceSampleState(t, current, shown)
	if state.voiceView != voice || state.GenerationReference != nil {
		t.Errorf("listening attachments changed the card or activated generation: %s", shown.body)
	}
	result := reopened(append(scope, "compare", "reader")...)
	comparison := readVoiceComparison(t, current, result, voice, digests...)
	for i, clip := range comparison.Clips {
		_, _, pcm := readListenWAV(t, listenAudioURL(t, clip.AudioURL))
		// The opposite polarities catch playable audio associated with the wrong digest.
		middle := pcm[len(pcm)/2]
		if (i == 0 && middle <= 0) || (i == 1 && middle >= 0) {
			t.Errorf("playback for %q has the wrong signal for source %s", clip.Label, clip.SourceDigest)
		}
	}
	assertTree(t, root, before)
}

func Test_CUE_031_ReferenceAndCompareHelpBypassBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	rootHelp := runRecordingCommand(t, "help")
	for _, tc := range []struct{ topic, shape string }{
		{"reference", `\breference\s+<?FILE>?\s+--voice\s+<?ID>?\s+--purpose\s+\[?\{?listening\|generation\b`},
		{"compare", `\bcompare\s+<?VOICE\b`},
	} {
		topic := runRecordingCommand(t, "help", tc.topic)
		assertEquivalentWorkflowResults(t, topic, runRecordingCommand(t, tc.topic, "--help"))
		assertWorkflowGuidance(t, rootHelp.body, tc.shape)
		assertWorkflowGuidance(t, topic.body, tc.shape)
	}
	referenceHelp := runRecordingCommand(t, "help", "reference")
	assertWorkflowGuidance(t, referenceHelp.body, `--permit-generation\b`)
	assertWorkflowGuidance(t, referenceHelp.body, `--withdraw-generation\s+--base\s+<?REV>?\s+--reason\s+<?TEXT\b`)
	assertTree(t, root, before)
}

func Test_CUE_032_GenerationReferenceRequiresPermissionAndRetainsTheWholeTake(t *testing.T) {
	relay, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	// Put the audible portion beyond the compact listening limit.
	longTake := append(bytes.Repeat(silentMP3Frame(false), 875), relay...)
	root, current, voice := voiceSampleProject(t)
	inputs := t.TempDir()
	path := filepath.Join(inputs, "long harbor reading.mp3")
	requireOK(t, os.WriteFile(path, longTake, 0o644))
	const tailStartMS = 22000
	const frames = (875 + 127) * 1152
	const durationMS = frames / 48
	sourceDigest := voiceSampleDigest(longTake)
	tail := assertListenInterval(t, runRecordingCommand(t, "listen", path, "22000", "24048", "--stereo"),
		sourceDigest, 48000, tailStartMS*48, frames)
	_, _, wantTail := readListenWAV(t, listenAudioURL(t, tail.AudioURL))
	if listenPeak(wantTail) == 0 {
		t.Fatal("the synthetic MP3 tail must contain an audible signal")
	}

	before := snapshotTree(t, root)
	assertReferenceRejection(t, "GENERATION_PERMISSION_REQUIRED", voiceReferenceArgs(path, "generation")...)
	assertTree(t, root, before)
	if state := readVoiceSampleState(t, current, runRecordingCommand(t, "show", voice.Ref)); state.GenerationReference != nil {
		t.Fatal("generation became eligible before permission was granted")
	}
	current = permitVoiceReference(t, current, path)
	requireOK(t, os.Remove(path))
	active := assertGenerationReference(t, current, runRecordingCommand(t, "show", voice.Ref), path, sourceDigest, durationMS)
	wav := retainedVoiceWAV(t, root, active.Digest)
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != 48000 || channels != 2 || len(pcm) != 2*frames {
		t.Fatalf("want the whole take at 48 kHz stereo with %d frames, got %d Hz, %d channels, %d samples", frames, rate, channels, len(pcm))
	}
	if !slices.Equal(pcm[tailStartMS*48*2:], wantTail) {
		t.Error("the retained generation WAV lost or changed the audible tail")
	}

	alternate := writeRecordingWAV(t, inputs, "alternate.wav", 4600)
	listening := runRecordingCommand(t, voiceReferenceArgs(alternate, "listening")...)
	assertInterviewSuccess(t, listening, current.Project)
	current = listening.projectIdentity
	if state := readVoiceSampleState(t, current, runRecordingCommand(t, "show", voice.Ref)); state.GenerationReference == nil || *state.GenerationReference != active {
		t.Fatalf("attaching a listening sample changed the active generation reference: %+v", state.GenerationReference)
	}
	silent := writeRecordingWAV(t, inputs, "silence.wav", 0)
	broken := filepath.Join(inputs, "broken.mp3")
	requireOK(t, os.WriteFile(broken, silentMP3Frame(false)[:20], 0o644))
	before = snapshotTree(t, root)
	for _, tc := range []struct {
		name, file, code string
		permit           bool
	}{
		{"missing permission", alternate, "GENERATION_PERMISSION_REQUIRED", false},
		{"silence with permission", silent, "SILENT_AUDIO", true},
		{"undecodable with permission", broken, "AUDIO_DECODE_FAILED", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := voiceReferenceArgs(tc.file, "generation")
			if tc.permit {
				args = append(args, "--permit-generation")
			}
			assertReferenceRejection(t, tc.code, args...)
			state := readVoiceSampleState(t, current, runRecordingCommand(t, "show", voice.Ref))
			if state.GenerationReference == nil || *state.GenerationReference != active {
				t.Errorf("rejected replacement changed the eligible reference: %+v", state.GenerationReference)
			}
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_033_WithdrawGenerationWithoutFallingBack(t *testing.T) {
	root, current, voice := voiceSampleProject(t)
	inputs := t.TempDir()
	shared := filepath.Join(inputs, "shared.wav")
	sharedBytes := pcm16WAV(48000, 1, slices.Repeat([]int16{8800}, 960))
	requireOK(t, os.WriteFile(shared, sharedBytes, 0o644))
	generationOnly := writeRecordingWAV(t, inputs, "generation only.wav", -15000)
	generationBytes, err := os.ReadFile(generationOnly)
	requireOK(t, err)
	sharedDigest, generationDigest := voiceSampleDigest(sharedBytes), voiceSampleDigest(generationBytes)
	listening := runRecordingCommand(t, voiceReferenceArgs(shared, "listening")...)
	assertInterviewSuccess(t, listening, current.Project)
	current = listening.projectIdentity
	if state := readVoiceSampleState(t, current, runRecordingCommand(t, "show", voice.Ref)); state.GenerationReference != nil {
		t.Fatal("permission to compare the shared bytes also permitted generation")
	}
	comparison := readVoiceComparison(t, current, runRecordingCommand(t, "compare", "reader"), voice, sharedDigest)
	_, _, sharedPCM := readListenWAV(t, listenAudioURL(t, comparison.Clips[0].AudioURL))
	if listenPeak(sharedPCM) == 0 {
		t.Fatal("comparison lost the signal in the shared reading")
	}
	current = permitVoiceReference(t, current, shared)
	earlier := assertGenerationReference(t, current, runRecordingCommand(t, "show", voice.Ref), shared, sharedDigest, 20)
	assertSameVoiceComparison(t, comparison, readVoiceComparison(t, current, runRecordingCommand(t, "compare", "reader"), voice, sharedDigest))

	current = permitVoiceReference(t, current, generationOnly)
	active := assertGenerationReference(t, current, runRecordingCommand(t, "show", voice.Ref), generationOnly, generationDigest, 20)
	if active.Digest == earlier.Digest {
		t.Fatal("the two different takes share a generation WAV digest")
	}
	assertSameVoiceComparison(t, comparison, readVoiceComparison(t, current, runRecordingCommand(t, "compare", "reader"), voice, sharedDigest))
	stale := current.Revision
	current, _ = answerInterview(t, current, "title", "Harbor signal")
	const reason = "The producer withdrew external use of the second reading."
	withdraw := []string{"reference", "--voice", "reader", "--withdraw-generation"}
	before := snapshotTree(t, root)
	assertReferenceRejection(t, "STALE_REFERENCE_BASE", append(slices.Clone(withdraw), "--base", stale, "--reason", reason)...)
	assertReferenceRejection(t, "", append(slices.Clone(withdraw), "--reason", reason)...)
	assertReferenceRejection(t, "", append(slices.Clone(withdraw), "--base", current.Revision, "--reason", " \t")...)
	assertTree(t, root, before)
	assertGenerationReference(t, current, runRecordingCommand(t, "show", voice.Ref), generationOnly, generationDigest, 20)
	priorWAV := retainedVoiceWAV(t, root, earlier.Digest)
	withdrawnWAV := retainedVoiceWAV(t, root, active.Digest)
	result := runRecordingCommand(t, append(slices.Clone(withdraw), "--base", current.Revision, "--reason", reason)...)
	assertInterviewSuccess(t, result, current.Project)
	if current.Revision == result.Revision {
		t.Fatal("withdrawal must record a new project revision")
	}
	current = result.projectIdentity
	requireOK(t, os.Remove(shared))
	requireOK(t, os.Remove(generationOnly))
	reopened := voiceSampleReopen(t, inputs)
	scope := []string{"--project", root}
	show := func() commandResult { return reopened(append(scope, "show", voice.Ref)...) }
	state := readVoiceSampleState(t, current, show())
	wantWithdrawal := voiceReferenceWithdrawal{Revision: current.Revision, Reason: reason, Reference: active}
	if state.GenerationReference != nil || state.voiceView != voice {
		t.Errorf("withdrawal must clear the active binding and preserve the card, got %+v", state)
	}
	if !slices.Contains(state.GenerationWithdrawals, wantWithdrawal) {
		t.Errorf("reopened voice lacks withdrawal with reason and prior provenance: %+v", state.GenerationWithdrawals)
	}
	assertSameVoiceComparison(t, comparison, readVoiceComparison(t, current, reopened(append(scope, "compare", "reader")...), voice, sharedDigest))
	if !bytes.Equal(retainedVoiceWAV(t, root, earlier.Digest), priorWAV) || !bytes.Equal(retainedVoiceWAV(t, root, active.Digest), withdrawnWAV) {
		t.Error("withdrawing permission changed previously stored generation WAVs")
	}

	requireOK(t, os.WriteFile(generationOnly, generationBytes, 0o644))
	before = snapshotTree(t, root)
	assertReferenceRejection(t, "GENERATION_PERMISSION_REQUIRED", voiceReferenceArgs(generationOnly, "generation")...)
	if state := readVoiceSampleState(t, current, show()); state.GenerationReference != nil {
		t.Fatal("reattaching the same bytes without fresh permission restored generation")
	}
	assertTree(t, root, before)
	current = permitVoiceReference(t, current, generationOnly)
	restored := assertGenerationReference(t, current, show(), generationOnly, generationDigest, 20)
	if restored.Digest != active.Digest {
		t.Errorf("reattaching the identical take changed its WAV digest from %s to %s", active.Digest, restored.Digest)
	}
	if state := readVoiceSampleState(t, current, show()); !slices.Contains(state.GenerationWithdrawals, wantWithdrawal) {
		t.Errorf("fresh permission erased the earlier withdrawal: %+v", state.GenerationWithdrawals)
	}
}

type generationVoiceReference struct {
	SourcePath   string `json:"source_path"`
	SourceDigest string `json:"source_digest"`
	Digest       string `json:"digest"`
	DurationMS   int    `json:"duration_ms"`
}

type voiceReferenceWithdrawal struct {
	Revision  string                   `json:"revision"`
	Reason    string                   `json:"reason"`
	Reference generationVoiceReference `json:"reference"`
}

type voiceSampleState struct {
	voiceView
	GenerationReference   *generationVoiceReference  `json:"generation_reference"`
	GenerationWithdrawals []voiceReferenceWithdrawal `json:"generation_withdrawals"`
}

type voiceComparison struct {
	Ref       string `json:"ref"`
	Character string `json:"character"`
	FishID    string `json:"fish_id"`
	Clips     []struct {
		Label        string `json:"label"`
		SourceDigest string `json:"source_digest"`
		AudioURL     string `json:"audio_url"`
	} `json:"clips"`
}

func voiceSampleProject(t *testing.T) (string, projectIdentity, voiceView) {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	id := initProject(t, ".")
	card := voiceCard{Name: "Harbor Reader", Direction: "Read in a low register.", Character: "Retired ferry pilot", FishID: "synthetic-harbor-reader"}
	path := filepath.Join(t.TempDir(), "reader.json")
	writeVoiceCard(t, path, card)
	current, voice := importVoice(t, id, path, "reader", card)
	return root, current, voice
}

func voiceReferenceArgs(path, purpose string) []string {
	return []string{"reference", path, "--voice", "reader", "--purpose", purpose}
}

func permitVoiceReference(t *testing.T, previous projectIdentity, path string) projectIdentity {
	t.Helper()
	result := runRecordingCommand(t, append(voiceReferenceArgs(path, "generation"), "--permit-generation")...)
	assertInterviewSuccess(t, result, previous.Project)
	if result.Revision == previous.Revision {
		t.Fatalf("a new generation grant must advance the project revision, got %s", result.body)
	}
	return result.projectIdentity
}

func assertReferenceRejection(t *testing.T, code string, args ...string) {
	t.Helper()
	result := runRecordingCommand(t, args...)
	assertInterviewRejection(t, result)
	if code != "" && result.Error.Code != code {
		t.Errorf("expected %s, got %s", code, result.body)
	}
	if code == "GENERATION_PERMISSION_REQUIRED" {
		assertWorkflowGuidance(t, result.body, `--permit-generation\b`)
	}
}

func readVoiceSampleState(t *testing.T, current projectIdentity, result commandResult) voiceSampleState {
	t.Helper()
	assertProjectResult(t, result, current)
	var state voiceSampleState
	requireOK(t, json.Unmarshal(result.body, &state))
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	if _, ok := fields["generation_reference"]; !ok {
		t.Errorf("show voice must explicitly report generation eligibility: %s", result.body)
	}
	if bytes.Contains(result.body, []byte("data:audio/")) {
		t.Error("show voice returned audio in its metadata")
	}
	return state
}

func assertGenerationReference(t *testing.T, current projectIdentity, result commandResult, path, sourceDigest string, durationMS int) generationVoiceReference {
	t.Helper()
	active := readVoiceSampleState(t, current, result).GenerationReference
	if active == nil || !filepath.IsAbs(active.SourcePath) || filepath.Base(active.SourcePath) != filepath.Base(path) ||
		active.SourceDigest != sourceDigest || active.DurationMS != durationMS || len(active.Digest) != 64 {
		t.Fatalf("expected eligible WAV metadata for source %s (%s, %d ms), got %+v", path, sourceDigest, durationMS, active)
	}
	// Match the provenance directory even after the original file is removed.
	wantDir, err := filepath.EvalSymlinks(filepath.Dir(path))
	requireOK(t, err)
	gotDir, err := filepath.EvalSymlinks(filepath.Dir(active.SourcePath))
	requireOK(t, err)
	if gotDir != wantDir {
		t.Errorf("generation reference provenance = %q, want source directory %q", active.SourcePath, wantDir)
	}
	return *active
}

func readVoiceComparison(t *testing.T, current projectIdentity, result commandResult, voice voiceView, wantDigests ...string) voiceComparison {
	t.Helper()
	assertInterviewSuccess(t, result, current.Project)
	assertProjectResult(t, result, current)
	var comparison voiceComparison
	requireOK(t, json.Unmarshal(result.body, &comparison))
	if comparison.Ref != voice.Ref || comparison.Character != voice.Character || comparison.FishID != voice.FishID {
		t.Errorf("comparison must retain the voice identity and card metadata, got %q, %q, %q", comparison.Ref, comparison.Character, comparison.FishID)
	}
	var digests []string
	for _, clip := range comparison.Clips {
		digests = append(digests, clip.SourceDigest)
		if strings.TrimSpace(clip.Label) == "" || strings.Contains(clip.Label, voice.FishID) || strings.Contains(clip.Label, voice.Character) {
			t.Errorf("comparison needs a sample label independent of provider ID and character notes, got %q", clip.Label)
		}
	}
	if !slices.Equal(digests, wantDigests) {
		t.Fatalf("comparison source digests in playback order = %q, want %q", digests, wantDigests)
	}
	if len(comparison.Clips) == 2 && comparison.Clips[0].Label == comparison.Clips[1].Label {
		t.Errorf("comparison labels must distinguish the two readings, both were %q", comparison.Clips[0].Label)
	}
	return comparison
}

func assertSameVoiceComparison(t *testing.T, want, got voiceComparison) {
	t.Helper()
	if len(got.Clips) != len(want.Clips) {
		t.Fatal("clip count changed")
	}
	got.Clips = slices.Clone(got.Clips)
	for i, clip := range got.Clips {
		if !bytes.Equal(listenAudioURL(t, clip.AudioURL), listenAudioURL(t, want.Clips[i].AudioURL)) {
			t.Errorf("clip %d audio changed", i)
		}
		got.Clips[i].AudioURL = want.Clips[i].AudioURL
	}
	if !reflect.DeepEqual(got, want) {
		t.Error("changing generation permission changed the local listening comparison")
	}
}

func voiceSampleDigest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

// Verify persisted bytes by digest without making the on-disk layout part of the contract.
func retainedVoiceWAV(t *testing.T, root, digest string) []byte {
	t.Helper()
	var wav []byte
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		body, err := os.ReadFile(path)
		if bytes.HasPrefix(body, []byte("RIFF")) && voiceSampleDigest(body) == digest {
			wav = body
			return fs.SkipAll
		}
		return err
	}))
	if wav == nil {
		t.Fatalf("project has no retained WAV with digest %s", digest)
	}
	return wav
}

func voiceSampleReopen(t *testing.T, cwd string) func(...string) commandResult {
	t.Helper()
	offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
	return func(args ...string) commandResult { return offline.reopen(t, cwd, offline.now, args...) }
}
