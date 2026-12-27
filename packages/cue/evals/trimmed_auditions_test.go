package evals_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_245_HostedListeningReferencePreservesTrimmedAudition(t *testing.T) {
	const file, rate = "mp3-trim-xing-24k.mp3", 24000
	original, err := os.ReadFile(filepath.Join("testdata", file))
	requireOK(t, err)
	f := newCastingProject(t, castingLine)
	voice := f.addVoice(t)
	take := importTrimmedAudition(t, f, original, rate, 1, rate, mp3Trim{1681, 239})
	baseline := f.call(t, "", "listen", take.SourcePath)
	preview := assertListenInterval(t, baseline, take.Digest, rate, 0, rate)
	wantRate, wantChannels, wantPCM := readListenWAV(t, listenAudioURL(t, preview.AudioURL))
	requireOK(t, os.Remove(take.SourcePath))

	const reason = "Keep this reading for local listening."
	apply := f.call(t, trimmedReferenceScript(take, "listening"), workingApplyArgs("trimmed-listening", reason, "-")...)
	readWorkingCommitAt(t, apply, f.current, reason, true, f.at.UnixMilli())
	f.current = apply.projectIdentity
	f.assertReference(t, nil)
	comparison := readVoiceComparison(t, f.current, f.call(t, "", "compare", "reader"), voice, take.Digest)
	gotRate, gotChannels, gotPCM := readListenWAV(t, listenAudioURL(t, comparison.Clips[0].AudioURL))
	if gotRate != wantRate || gotChannels != wantChannels || !slices.Equal(gotPCM, wantPCM) {
		t.Error("the committed listening sample must play the same trimmed PCM as the original MP3")
	}
	storedRecording(t, f.root, original)
}

func Test_CUE_245_HostedGenerationReferencePreservesWholeTrimmedAudition(t *testing.T) {
	original, frames, trim := extendedTrimmedAudition(t)
	f := newCastingProject(t, castingLine)
	f.addVoice(t)
	take := importTrimmedAudition(t, f, original, reelRate, 2, frames, trim)

	// Decode the same stream without its Info marker, then remove both trims
	// explicitly to establish the expected whole stereo WAV.
	unmarked := bytes.Clone(original)
	clear(unmarked[36:40])
	unmarkedPath := filepath.Join(t.TempDir(), "unmarked.mp3")
	requireOK(t, os.WriteFile(unmarkedPath, unmarked, 0o644))
	pcm := mp3ListenPCM(t, unmarkedPath, voiceSampleDigest(unmarked), reelRate, frames+trim.start+trim.end)
	wantPCM := pcm[2*trim.start : 2*(trim.start+frames)]
	requireOK(t, os.Remove(take.SourcePath))

	const reason = "Use the producer's permitted reading for generation."
	apply := f.call(t, trimmedReferenceScript(take, "generation"),
		"run", "--apply", "--key", "trimmed-generation", "--reason", reason,
		"--permit-generation", "reader="+take.Ref, "-")
	readWorkingCommitAt(t, apply, f.current, reason, true, f.at.UnixMilli())
	f.current = apply.projectIdentity
	f.assertWholeReference(t, take, auditionInput{path: take.SourcePath, pcm: wantPCM})
	storedRecording(t, f.root, original)
}

func Test_CUE_245_RefusedTrimmedAuditionLeavesPriorReferencesIntact(t *testing.T) {
	original, frames, trim := extendedTrimmedAudition(t)
	f := newCastingProject(t, castingLine)
	voice := f.addVoice(t)
	prior := f.auditionInput(t, 3*reelRate, 17)
	priorTake := f.importAudition(t, prior)
	f.update(t, f.call(t, "", "reference", priorTake.Ref, "--voice", "reader", "--purpose", "listening"))
	f.promote(t, priorTake)
	active := f.assertWholeReference(t, priorTake, prior)
	local := readVoiceComparison(t, f.current, f.call(t, "", "compare", "reader"), voice, priorTake.Digest)
	assertPriorReferences := func() {
		t.Helper()
		f.assertReference(t, &active)
		assertSameVoiceComparison(t, local, readVoiceComparison(t, f.current, f.call(t, "", "compare", "reader"), voice, priorTake.Digest))
		assertListenStereo(t, retainedVoiceWAV(t, f.root, active.Digest), prior.pcm)
	}

	take := importTrimmedAudition(t, f, original, reelRate, 2, frames, trim)
	script := trimmedReferenceScript(take, "generation")
	const reason = "Replace the current generation reference with this audition."
	denied := f.call(t, script, workingApplyArgs("trimmed-denied", reason, "-")...)
	assertPlaybackFailure(t, denied, "GENERATION_PERMISSION_REQUIRED", `--permit-generation`)
	assertSceneErrorSubject(t, denied, "reader")
	assertPriorReferences()

	retained := storedRecording(t, f.root, original)
	// An empty ID3v2 tag changes the original bytes and leaves the MP3 frames intact.
	changed := append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, 0}, original...)
	var out, errOut bytes.Buffer
	changedBeforeCommit := false
	status := cue.RunWith([]string{"--project", f.root, "run", "--apply", "--key", "trimmed-stale",
		"--reason", reason, "--permit-generation", "reader=" + take.Ref, "-"},
		strings.NewReader(script), &out, &errOut, playbackEnv(f.playback.cache), func() time.Time {
			// The hosted run samples the receipt clock after staging and before commit.
			if !changedBeforeCommit {
				requireOK(t, os.WriteFile(retained, changed, 0o644))
				changedBeforeCommit = true
			}
			return f.at
		}, recordingOfflineTransport{t})
	if !changedBeforeCommit {
		t.Fatal("the apply must reach the commit boundary with intact staged audio")
	}
	stale := decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
	assertPlaybackFailure(t, stale, "STALE_AUDIO_SOURCE")
	assertSceneErrorSubject(t, stale, take.Ref)
	assertPriorReferences()
}

func trimmedReferenceScript(take recordingView, purpose string) string {
	return fmt.Sprintf(`project.voice("reader").set_reference(project.take(%q), purpose=%q)`,
		strings.TrimPrefix(take.Ref, "take:"), purpose)
}

func importTrimmedAudition(t *testing.T, f *castingFixture, original []byte, rate, channels, frames int, trim mp3Trim) recordingView {
	t.Helper()
	quote := f.quote(t, castingCue, castingDirection)
	path := filepath.Join(t.TempDir(), "audition.mp3")
	requireOK(t, os.WriteFile(path, original, 0o644))
	digest := voiceSampleDigest(original)
	input := auditionInput{quote: quote.Quote, path: path, receipt: reuseReceipt{quote.Request, quote.Provider, digest}}
	result := f.call(t, "", input.importArgs(t, input.receipt)...)
	f.update(t, result)
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	if !strings.HasPrefix(take.Ref, "take:") || !strings.HasPrefix(take.Job, "job:") || take.Format != "mp3" {
		t.Fatalf("expected a verified MP3 audition, got %s", result.body)
	}
	assertTrimmedAudioFacts(t, result, rate, channels, frames, digest, &trim)
	shown := f.call(t, "", "show", take.Ref)
	assertLedgerSuccess(t, shown, f.current)
	assertTrimmedAudioFacts(t, shown, rate, channels, frames, digest, &trim)
	return take
}

func extendedTrimmedAudition(t *testing.T) ([]byte, int, mp3Trim) {
	t.Helper()
	input, err := os.ReadFile(filepath.Join("testdata", "mp3-trim-info-48k.mp3"))
	requireOK(t, err)
	// This 128 kbps fixture has one Info frame and 43 audio frames, each
	// 384 bytes and 1,152 samples long. Repeat only the complete audio frames.
	const frameBytes, audioFrames, samplesPerFrame = 384, 43, 1152
	if len(input) != (1+audioFrames)*frameBytes {
		t.Fatalf("unexpected length for the 48 kHz fixture: %d bytes", len(input))
	}
	original := append(input, input[frameBytes:]...)
	const infoFrames, infoBytes, lameTag = 44, 48, 156
	binary.BigEndian.PutUint32(original[infoFrames:], 2*audioFrames)
	binary.BigEndian.PutUint32(original[infoBytes:], uint32(len(original)))
	binary.BigEndian.PutUint32(original[lameTag+28:], uint32(len(original)))
	original = mp3WithLAMETrim(original, lameTag, 576, 960)
	trim := mp3Trim{2257, 431}
	return original, (1+2*audioFrames)*samplesPerFrame - trim.start - trim.end, trim
}
