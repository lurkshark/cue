package evals_test

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func playbackFile(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	requireOK(t, err)
	if !strings.HasPrefix(raw, "file://") || u.Host != "" || !filepath.IsAbs(u.Path) {
		t.Fatal("expected absolute playback file URL")
	}
	readListenWAV(t, listenAudioURL(t, raw))
	return u.Path
}

func Test_CUE_252_PlaybackFilesAndExplicitBudget(t *testing.T) {
	f := newPlaybackFixture(t, 48000)
	f.cache = filepath.Join(f.cache, "cache #1")
	for _, format := range []string{"--stereo", "--compact"} {
		args := []string{"listen", f.source, "13", "701", format}
		inline := readListenResult(t, f.run(t, f.now, append(args, "--max-bytes", "1000000")...))
		if !strings.HasPrefix(inline.AudioURL, "data:") {
			t.Fatal("budgeted playback must be inline")
		}
		saved := readListenResult(t, f.run(t, f.now, args...))
		playbackFile(t, saved.AudioURL)
		if !bytes.Equal(listenAudioURL(t, saved.AudioURL), listenAudioURL(t, inline.AudioURL)) {
			t.Error("saved playback differs from inline WAV")
		}
	}
	reel := f.run(t, f.now, "reel", f.source, "--at", "35", "--duration-ms", "42")
	playbackFile(t, editorialField[string](t, reel.body, "audio_url"))
	mix, _, draft := newIntegratedMix(t)
	audition := callMix(t, mix, "audition", "01", writeMixDraft(t, draft))
	playbackFile(t, editorialField[string](t, audition.body, "audio_url"))
}

func Test_CUE_252_EachComparisonClip(t *testing.T) {
	_, current, voice := voiceSampleProject(t)
	var digests []string
	for _, v := range []int16{1000, -1000} {
		path := filepath.Join(t.TempDir(), "voice.wav")
		wav := pcm16WAV(16000, 1, slices.Repeat([]int16{v}, 1600))
		requireOK(t, os.WriteFile(path, wav, 0600))
		current = runRecordingCommand(t, voiceReferenceArgs(path, "listening")...).projectIdentity
		digests = append(digests, voiceSampleDigest(wav))
	}
	comparison := readVoiceComparison(t, current, runRecordingCommand(t, "compare", "reader"), voice, digests...)
	for _, c := range comparison.Clips {
		playbackFile(t, c.AudioURL)
	}
}

func Test_CUE_253_PlayScriptHandleInParts(t *testing.T) {
	samples := listenStereoSamples(8*48000 + 1)
	f := newImmutableClipFixture(t, 48000, 2, samples)
	result := f.run(t, f.now, `listen(`+clipTakeAudio+`,label="whole")`)
	h := f.readRun(t, result, "whole").Audio[0].Handle
	args := []string{"listen", h}
	var joined []int16
	for i := 0; i < 10; i++ {
		view := readListenResult(t, f.reopen(t, f.root, f.now, args...))
		playbackFile(t, view.AudioURL)
		rate, channels, pcm := readListenWAV(t, listenAudioURL(t, view.AudioURL))
		if rate != 48000 || channels != 2 || len(pcm) > 3500*48*2 || len(pcm) == 0 {
			t.Fatal("invalid stereo page")
		}
		joined = append(joined, pcm...)
		args = view.NextArgs
		if len(args) == 0 {
			break
		}
	}
	if len(args) > 0 || !slices.Equal(joined, samples) {
		t.Fatal("incomplete stereo playback")
	}
	part := readListenResult(t, f.reopen(t, f.root, f.now, "listen", h, "222", "333"))
	assertListenStereo(t, listenAudioURL(t, part.AudioURL), samples[222*96:333*96])
	other := newImmutableClipFixture(t, 48000, 2, samples[:9600])
	assertPlaybackFailure(t, f.reopen(t, other.root, f.now, "listen", h), "INVALID_AUDIO_HANDLE")
}

func Test_CUE_253_CompactReviewAndInvalidHandles(t *testing.T) {
	f := newReviewFixture(t, 23*reviewRate+1)
	page := readReviewPage(t, f.current, f.take, f.run(t, "review", f.take.Ref))
	view := readListenResult(t, f.run(t, "listen", page.ListenArgs[1]))
	rate, channels, pcm := readListenWAV(t, listenAudioURL(t, view.AudioURL))
	if rate != 16000 || channels != 1 || len(pcm) > 20*rate || !slices.Equal(pcm, f.pcm[page.StartFrame:page.EndFrame]) {
		t.Fatal("wrong compact page")
	}
	source := newPlaybackFixture(t, 48000)
	handle := source.issue(t)
	assertPlaybackFailure(t, source.run(t, time.UnixMilli(handle.ExpiresAt), "listen", handle.Handle), "AUDIO_HANDLE_EXPIRED")
	requireOK(t, os.WriteFile(source.source, pcm16WAV(48000, 2, source.pcm[:9600]), 0600))
	assertPlaybackFailure(t, source.run(t, source.now, "listen", handle.Handle), "STALE_AUDIO_SOURCE")
}

func Test_CUE_254_PlaybackLeaseAndExports(t *testing.T) {
	f := newPlaybackFixture(t, 48000)
	play := func(minutes int, start string) string {
		return readListenResult(t, f.run(t, f.now.Add(time.Duration(minutes)*time.Minute), "listen", f.source, start, "950")).AudioURL
	}
	a := play(0, "0")
	path := playbackFile(t, a)
	exported := filepath.Join(filepath.Dir(path), "my-export.wav")
	readListenResult(t, f.run(t, f.now, "listen", f.source, "--out", exported))
	if play(50, "0") != a {
		t.Fatal("URL changed")
	}
	play(109, "10")
	playbackFile(t, a)
	play(111, "20")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired file retained")
	}
	if _, err := os.Stat(exported); err != nil {
		t.Fatal("user export deleted")
	}
}

func Test_CUE_255_PrivatePlaybackStore(t *testing.T) {
	f := newPlaybackFixture(t, 48000)
	temp := t.TempDir()
	blocked := filepath.Join(temp, "unavailable")
	requireOK(t, os.WriteFile(blocked, nil, 0600))
	play := func(cache, tmp string) commandResult {
		var out, stderr bytes.Buffer
		env := func(k string) string {
			switch k {
			case "TMPDIR":
				return tmp
			case "XDG_CACHE_HOME":
				return cache
			}
			return ""
		}
		status := cue.RunWith([]string{"listen", f.source}, strings.NewReader(""), &out, &stderr, env, func() time.Time { return f.now }, playbackOfflineTransport{})
		return decodePlaybackResult(t, status, out.Bytes(), stderr.Bytes())
	}
	for _, tc := range []struct{ cache, want string }{{f.cache, f.cache}, {blocked, temp}} {
		path := playbackFile(t, readListenResult(t, play(tc.cache, temp)).AudioURL)
		if !strings.HasPrefix(path, tc.want+string(os.PathSeparator)) {
			t.Fatalf("wrong store %q", path)
		}
		for _, name := range []string{path, filepath.Dir(path)} {
			info, err := os.Stat(name)
			requireOK(t, err)
			if info.Mode().Perm()&0077 != 0 {
				t.Errorf("nonprivate %s", name)
			}
		}
	}
	assertPlaybackFailure(t, play(blocked, blocked), "PLAYBACK_STORE_FAILED", "XDG_CACHE_HOME")
}
