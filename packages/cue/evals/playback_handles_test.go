package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const playbackOriginMS = 130

func Test_CUE_026_PlaybackHandleSurvivesReopenAndExportsExactRanges(t *testing.T) {
	for _, rate := range []int{48000, 44100} {
		t.Run(strconv.Itoa(rate), func(t *testing.T) {
			fixture := newPlaybackFixture(t, rate)
			handle := fixture.issue(t)
			caller := t.TempDir()
			// The later process has a different working directory and a conflicting file.
			writeStory(t, filepath.Join(caller, fixture.source), "Invalid competing WAV")
			lastValid := time.UnixMilli(handle.ExpiresAt - 1)
			show := fixture.reopen(t, caller, lastValid, "show", handle.Handle)
			shown := readPlaybackMetadata(t, show)
			wantDuration := 1001 - playbackOriginMS
			if shown.Digest != fixture.digest || shown.Stage != "source" ||
				shown.TimeOriginMS != playbackOriginMS || shown.DurationMS != wantDuration || shown.ExpiresAt != handle.ExpiresAt {
				t.Errorf("show must identify the same source window and expiration, got %s", show.body)
			}

			full := fixture.reopen(t, caller, lastValid, "listen", handle.Handle, "--out", "full.wav")
			assertListenInterval(t, full, fixture.digest, rate, playbackOriginMS*rate/1000, rate+1)
			fullWAV := readPlaybackWAV(t, caller, "full.wav")
			fullRate, channels, fullPCM := readListenWAV(t, fullWAV)
			wantFrames := (rate+1-playbackOriginMS*rate/1000)*48000 + rate - 1
			if fullRate != 48000 || channels != 2 || len(fullPCM) != 2*(wantFrames/rate) {
				t.Fatalf("full export must preserve the fractional tail at 48 kHz stereo, got %d Hz, %d channels and %d frames", fullRate, channels, len(fullPCM)/channels)
			}
			if rate == 48000 {
				assertListenStereo(t, fullWAV, fixture.pcm[2*playbackOriginMS*48:])
				recovery := fillWorkflowArgs(t, handle.NextArgs, "recovered.wav")
				if len(recovery) < 4 || recovery[0] != "listen" || recovery[1] != handle.Handle || !slices.Contains(recovery, "--out") {
					t.Fatalf("budget fallback must recover the window by handle, got %q", recovery)
				}
				result := fixture.reopen(t, caller, lastValid, recovery...)
				assertListenInterval(t, result, fixture.digest, rate, playbackOriginMS*rate/1000, rate+1)
				assertListenStereo(t, readPlaybackWAV(t, caller, "recovered.wav"), fullPCM)
			}
			for _, window := range []struct{ start, end int }{{17, 93}, {313, wantDuration}} {
				output := fmt.Sprintf("excerpt-%d.wav", window.start)
				result := fixture.reopen(t, caller, lastValid, "listen", handle.Handle,
					strconv.Itoa(window.start), strconv.Itoa(window.end), "--out", output)
				if view := readListenResult(t, result); view.Digest != fixture.digest {
					t.Errorf("range export identified a different source: %s", result.body)
				}
				start, end := 2*48*window.start, min(2*48*window.end, len(fullPCM))
				assertListenStereo(t, readPlaybackWAV(t, caller, output), fullPCM[start:end])
			}
		})
	}
}

func Test_CUE_027_ExpiredPlaybackHandleRequiresFreshHandle(t *testing.T) {
	fixture := newPlaybackFixture(t, 48000)
	handle := fixture.issue(t)
	result := fixture.run(t, time.UnixMilli(handle.ExpiresAt), "listen", handle.Handle, "--out", "expired.wav")
	assertPlaybackFailure(t, result, "AUDIO_HANDLE_EXPIRED", `(?i)\blisten\b`, `(?i)\b(new|fresh)\s+(?:audio\s+)?handle\b`)
	assertPlaybackFileAbsent(t, "expired.wav")
}

func Test_CUE_027_ReplacingPlaybackSourceRequiresRecovery(t *testing.T) {
	fixture := newPlaybackFixture(t, 48000)
	handle := fixture.issue(t)
	info, err := os.Stat(fixture.source)
	requireOK(t, err)
	// Keep the same path, file size, and modification time while changing the PCM.
	fixture.pcm[2*playbackOriginMS*48]++
	requireOK(t, os.WriteFile(fixture.source, pcm16WAV(48000, 2, fixture.pcm), 0o644))
	requireOK(t, os.Chtimes(fixture.source, info.ModTime(), info.ModTime()))
	result := fixture.run(t, time.UnixMilli(handle.ExpiresAt-1), "listen", handle.Handle, "0", "40", "--out", "stale.wav")
	assertPlaybackFailure(t, result, "STALE_AUDIO_SOURCE", `(?i)\b(restore|recover|find)\b.*\boriginal\b|\blisten\b`)
	assertPlaybackFileAbsent(t, "stale.wav")
}

func Test_CUE_027_PlaybackHandleRejectsExistingOutput(t *testing.T) {
	fixture := newPlaybackFixture(t, 48000)
	handle := fixture.issue(t)
	const output, original = "occupied.wav", "Keep these existing bytes.\n"
	writeStory(t, output, original)
	result := fixture.run(t, time.UnixMilli(handle.ExpiresAt-1), "listen", handle.Handle, "5", "31", "--out", output)
	assertPlaybackFailure(t, result, "AUDIO_OUTPUT_EXISTS", `(?i)\b(fresh|new|different|unused)\b.*\b(path|file|name)\b`)
	assertExchangeFile(t, output, original)
}

func Test_CUE_027_PlaybackHandleRejectsPathAsReference(t *testing.T) {
	fixture := newPlaybackFixture(t, 48000)
	path, err := filepath.Abs(fixture.source)
	requireOK(t, err)
	assertInterviewRejection(t, fixture.run(t, fixture.now, "show", path))
	forged := "audio:" + path
	for _, args := range [][]string{{"show", forged}, {"listen", forged, "--out", "forged.wav"}} {
		result := fixture.run(t, fixture.now, args...)
		assertPlaybackFailure(t, result, "INVALID_AUDIO_HANDLE", `(?i)\bhandle\b`)
		assertPlaybackFileAbsent(t, "forged.wav")
	}
}

type playbackFixture struct {
	source, digest, cache string
	now                   time.Time
	pcm                   []int16
}

func newPlaybackFixture(t *testing.T, rate int) playbackFixture {
	t.Helper()
	t.Chdir(t.TempDir())
	pcm := listenStereoSamples(rate + 1)
	wav := pcm16WAV(uint32(rate), 2, pcm)
	const source = "relay room.wav"
	requireOK(t, os.WriteFile(source, wav, 0o644))
	return playbackFixture{
		source: source,
		digest: fmt.Sprintf("%x", sha256.Sum256(wav)),
		cache:  t.TempDir(),
		now:    time.UnixMilli(1_900_000_000_000),
		pcm:    pcm,
	}
}

type playbackHandleView struct {
	Handle       string   `json:"handle"`
	Digest       string   `json:"digest"`
	Stage        string   `json:"stage"`
	TimeOriginMS int      `json:"time_origin_ms"`
	DurationMS   int      `json:"duration_ms"`
	ExpiresAt    int64    `json:"expires_at"`
	NextArgs     []string `json:"next_args"`
}

func (f playbackFixture) issue(t *testing.T) playbackHandleView {
	t.Helper()
	args := []string{"listen", f.source, strconv.Itoa(playbackOriginMS), "1001", "--stereo"}
	var attempts []string
	// Allow room for receipt metadata to vary while keeping inline audio expensive.
	for _, budget := range []int{512, 576, 640, 704, 768} {
		result := f.run(t, f.now, append(slices.Clone(args), "--max-bytes", strconv.Itoa(budget))...)
		var handle playbackHandleView
		requireOK(t, json.Unmarshal(result.body, &handle))
		if strings.TrimSpace(handle.Handle) != "" {
			handle = readPlaybackMetadata(t, result)
			if result.stdoutBytes > budget || handle.ExpiresAt <= f.now.UnixMilli() {
				t.Fatalf("handle response must fit %d bytes and expire in the future, got %d bytes and %s", budget, result.stdoutBytes, result.body)
			}
			return handle
		}
		if result.status == 0 {
			attempts = append(attempts, fmt.Sprintf("%d bytes: %d-byte result with next_args %q", budget, result.stdoutBytes, handle.NextArgs))
		} else {
			attempts = append(attempts, fmt.Sprintf("%d bytes: %s", budget, result.Error.Code))
		}
	}
	t.Fatalf("expected a retrievable handle for the oversized stereo window, got %s", strings.Join(attempts, "\n"))
	return playbackHandleView{}
}

func readPlaybackMetadata(t *testing.T, result commandResult) playbackHandleView {
	t.Helper()
	var handle playbackHandleView
	requireOK(t, json.Unmarshal(result.body, &handle))
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("expected handle metadata, got status %d and %s", result.status, result.body)
	}
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	for _, field := range []string{"audio", "audio_url", "samples", "pcm"} {
		switch string(bytes.TrimSpace(fields[field])) {
		case "", "null", `""`, "[]":
		default:
			t.Errorf("handle metadata includes media field %q", field)
		}
	}
	return handle
}

func assertPlaybackFailure(t *testing.T, result commandResult, code string, recovery ...string) {
	t.Helper()
	assertInterviewRejection(t, result)
	var diagnostic struct{ Error struct{ Hint string } }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if result.Error.Code != code {
		t.Errorf("expected %s, got %s", code, result.body)
	}
	for _, pattern := range recovery {
		if !regexp.MustCompile(pattern).MatchString(diagnostic.Error.Hint) {
			t.Errorf("expected a corrective hint matching %q, got %s", pattern, result.body)
		}
	}
}

func assertPlaybackFileAbsent(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("failed retrieval must leave %q absent, stat returned %v", name, err)
	}
}

func readPlaybackWAV(t *testing.T, dir, name string) []byte {
	t.Helper()
	wav, err := os.ReadFile(filepath.Join(dir, name))
	requireOK(t, err)
	return wav
}

func (f playbackFixture) run(t *testing.T, at time.Time, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(""), &stdout, &stderr, playbackEnv(f.cache), func() time.Time { return at }, playbackOfflineTransport{})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func (f playbackFixture) reopen(t *testing.T, cwd string, at time.Time, args ...string) commandResult {
	t.Helper()
	return f.reopenProcess(t, cwd, at, "--cue-playback-process", args...)
}

const unexpectedProviderCallExit = 97

func (f playbackFixture) reopenProcess(t *testing.T, cwd string, at time.Time, mode string, args ...string) commandResult {
	t.Helper()
	binary, err := os.Executable()
	requireOK(t, err)
	argv := append([]string{mode, f.cache, strconv.FormatInt(at.UnixMilli(), 10)}, args...)
	cmd := exec.CommandContext(t.Context(), binary, argv...)
	cmd.Dir = cwd
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	var exit *exec.ExitError
	status := 0
	if errors.As(err, &exit) {
		status = exit.ExitCode()
		if status == unexpectedProviderCallExit {
			t.Fatalf("%v: %s", args, stderr.String())
		}
	} else {
		requireOK(t, err)
	}
	return decodePlaybackResult(t, status, stdout, stderr.Bytes())
}

// A child test binary can execute the public facade with the same inputs and a fresh process.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--cue-memory-process" {
		runScriptMemoryProcess(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--cue-interrupted-submit" {
		runInterruptedSubmitProcess(os.Args[2:])
		return
	}
	if len(os.Args) < 5 || (os.Args[1] != "--cue-playback-process" && os.Args[1] != "--cue-provider-guard-process") {
		m.Run()
		return
	}
	cache, millis, args := os.Args[2], os.Args[3], os.Args[4:]
	at, err := strconv.ParseInt(millis, 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	getenv := playbackEnv(cache)
	var transport http.RoundTripper = playbackOfflineTransport{}
	var guard saveSpendTransport
	if os.Args[1] == "--cue-provider-guard-process" {
		transport = &guard
		getenv = func(key string) string {
			if key == "OPENROUTER_API_KEY" {
				return quoteEvalOpenRouterKey
			}
			return playbackEnv(cache)(key)
		}
	}
	status := cue.RunWith(args, strings.NewReader(""), os.Stdout, os.Stderr, getenv,
		func() time.Time { return time.UnixMilli(at) }, transport)
	if calls := guard.calls.Load(); calls != 0 {
		fmt.Fprintf(os.Stderr, "expected zero provider calls, got %d\n", calls)
		os.Exit(unexpectedProviderCallExit)
	}
	os.Exit(status)
}

func playbackEnv(cache string) func(string) string {
	return func(key string) string {
		if key == "XDG_CACHE_HOME" {
			return cache
		}
		return ""
	}
}

type playbackOfflineTransport struct{}

func (playbackOfflineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("standalone playback must run offline")
}

func decodePlaybackResult(t *testing.T, status int, stdout, stderr []byte) commandResult {
	t.Helper()
	body := bytes.TrimSpace(stdout)
	var result commandResult
	if err := json.Unmarshal(body, &result); err != nil || !bytes.HasPrefix(body, []byte("{")) {
		t.Fatalf("playback must return one JSON object, got status %d, stdout %q, stderr %q (%v)", status, stdout, stderr, err)
	}
	result.status, result.body, result.stdoutBytes = status, body, len(stdout)
	return result
}
