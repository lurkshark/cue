package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

const clipTakeAudio = `project.scene("01").take("performance").audio`

func Test_CUE_081_ClipsKeepExactFramesAndSourceTime(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		rate, channels, frames int
	}{
		{"native stereo", 48000, 2, 1537},
		{"resampled stereo", 32000, 2, 1011},
		{"resampled mono", 32000, 1, 1011},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := make([]int16, 0, tc.frames*tc.channels)
			for frame := range tc.frames {
				source = append(source, int16(5500+25*(frame%101)))
				if tc.channels == 2 {
					source = append(source, int16(-10500+28*(frame%113)))
				}
			}
			f := newImmutableClipFixture(t, tc.rate, tc.channels, source)
			frames := (tc.frames*48000 + tc.rate - 1) / tc.rate
			result := f.run(t, f.now, fmt.Sprintf(`
a = %s
ms = a.clip(3, 11)
nested = ms.clip_frames(17, 374)
direct = a.clip_frames(161, 518)
tail = a.clip_frames(%d, %d)
report(a)
report(nested)
listen(a, label="full")
listen(ms, label="milliseconds")
listen(nested, label="nested")
listen(direct, label="direct")
listen(tail, label="fractional tail")
`, clipTakeAudio, frames-19, frames))
			receipt := f.readRun(t, result, "full", "milliseconds", "nested", "direct", "fractional tail")
			if len(receipt.Reports) != 2 {
				t.Fatalf("want source and nested clip metadata, got %s", result.body)
			}
			assertClipMetadata(t, receipt.Reports[0], f.take, 0, frames)
			assertClipMetadata(t, receipt.Reports[1], f.take, 161, 518)

			fullWAV := f.export(t, receipt.Audio[0].Handle)
			rate, channels, full := readListenWAV(t, fullWAV)
			if rate != 48000 || channels != 2 || len(full) != 2*frames {
				t.Fatalf("full playback = %d Hz, %d channels, %d samples, want 48000 Hz, 2 channels, %d samples", rate, channels, len(full), 2*frames)
			}
			if tc.rate == 48000 {
				assertListenStereo(t, fullWAV, source)
			} else {
				for i := 0; i < frames; i++ {
					left, right := full[2*i], full[2*i+1]
					if tc.channels == 1 && left != right {
						t.Fatalf("mono frame %d was not duplicated: %d, %d", i, left, right)
					}
					if i >= 144 && i < 528 && (left <= 3000 || (tc.channels == 2 && right >= -5000)) {
						t.Fatalf("resampled frame %d lost its signal or channel order: %d, %d", i, left, right)
					}
				}
			}
			for i, span := range [][2]int{{144, 528}, {161, 518}, {161, 518}, {frames - 19, frames}} {
				assertListenStereo(t, f.export(t, receipt.Audio[i+1].Handle), full[2*span[0]:2*span[1]])
			}
		})
	}
}

func Test_CUE_081_ClipsRejectInvalidSpansAndUnits(t *testing.T) {
	f := newImmutableClipFixture(t, 48000, 2, listenStereoSamples(481))
	for _, tc := range []struct{ name, expr string }{
		{"mixed units", "a.clip(1, 5, start_frame=0, end_frame=2)"},
		{"fractional milliseconds", "a.clip(1.5, 5)"},
		{"negative milliseconds", "a.clip(-1, 5)"},
		{"empty milliseconds", "a.clip(4, 4)"},
		{"milliseconds past the end", "a.clip(8, 12)"},
		{"fractional frames", "a.clip_frames(1.5, 5)"},
		{"empty frame span", "a.clip_frames(2, 2)"},
		{"reversed frames", "a.clip_frames(6, 2)"},
		{"frame past the end", "a.clip_frames(479, 482)"},
		{"past parent clip", "a.clip_frames(120, 130).clip_frames(4, 11)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.rejectOperation(t, tc.expr)
		})
	}
}

func Test_CUE_082_SilenceIsExact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "production")
	f := immutableClipFixture{playbackFixture: newClipPlayback(t), root: root, current: initProject(t, root)}
	t.Run("value length", func(t *testing.T) {
		receipt := f.readRun(t, f.run(t, f.now, "report(audio.silence(13))"))
		if len(receipt.Reports) != 1 {
			t.Fatalf("want one silence report, got %d", len(receipt.Reports))
		}
		var value struct{ Frames int }
		requireOK(t, json.Unmarshal(receipt.Reports[0], &value))
		if value.Frames != 13*48 {
			t.Errorf("13 ms of silence = %d frames, want %d", value.Frames, 13*48)
		}
	})
	result := f.run(t, f.now, `
listen(audio.silence(1), label="one millisecond")
listen(audio.silence(13), label="thirteen milliseconds")
`)
	receipt := f.readRun(t, result, "one millisecond", "thirteen milliseconds")
	for i, ms := range []int{1, 13} {
		assertListenStereo(t, f.export(t, receipt.Audio[i].Handle), make([]int16, 2*48*ms))
	}
}

func Test_CUE_082_GainAndFadesLeaveAlternativesIndependent(t *testing.T) {
	source := make([]int16, 2*1501)
	for i := 0; i < len(source); i += 2 {
		source[i], source[i+1] = 12000, -8000
	}
	f := newImmutableClipFixture(t, 48000, 2, source)
	result := f.run(t, f.now, `a = `+clipTakeAudio+`.clip(5, 25)
quiet = a.gain(-6.020599913279624)
soft = a.fade(5, 7)
listen(soft, label="fade")
listen(a.gain(0), label="zero adjustment")
listen(quiet, label="half level")
listen(a, label="input")
`)
	receipt := f.readRun(t, result, "fade", "zero adjustment", "half level", "input")
	base := source[2*5*48 : 2*25*48]
	assertListenStereo(t, f.export(t, receipt.Audio[1].Handle), base)
	assertListenStereo(t, f.export(t, receipt.Audio[3].Handle), base)

	quiet := f.samples(t, receipt.Audio[2].Handle, 20*48)
	assertHalfLevel(t, quiet, base)
	faded := f.samples(t, receipt.Audio[0].Handle, 20*48)
	for _, frame := range []int{5 * 48, 10 * 48, 12 * 48} {
		if !slices.Equal(faded[2*frame:2*frame+2], base[2*frame:2*frame+2]) {
			t.Errorf("fade affected the unattenuated interior at frame %d", frame)
		}
	}
	// Check both channels without fixing the fade curve or its endpoint convention.
	for channel := range 2 {
		level := func(frame int) int {
			return listenPeak(faded[2*frame+channel : 2*frame+channel+1])
		}
		unity := listenPeak([]int16{base[channel]})
		for _, pair := range [][2]int{{0, 2 * 48}, {20*48 - 1, 17 * 48}} {
			edge, ramp := level(pair[0]), level(pair[1])
			if edge >= unity/4 || ramp <= edge || ramp >= unity {
				t.Errorf("channel %d fade levels at frames %d and %d = %d and %d, want attenuation rising from the edge toward %d",
					channel, pair[0], pair[1], edge, ramp, unity)
			}
		}
	}
	original := filepath.Join(t.TempDir(), "original.wav")
	replay := f.playbackFixture.run(t, f.now, "--project", f.root, "listen", f.take.Ref, "--stereo", "--out", original)
	assertLedgerSuccess(t, replay, f.current)
	wav, err := os.ReadFile(original)
	requireOK(t, err)
	assertListenStereo(t, wav, source)
}

func Test_CUE_082_RejectsNonfiniteProcessingAndOverlappingFades(t *testing.T) {
	f := newImmutableClipFixture(t, 48000, 2, listenStereoSamples(481))
	for _, tc := range []struct{ name, expr string }{
		{"NaN gain", `a.gain(float("nan"))`},
		{"infinite gain", `a.gain(float("+inf"))`},
		{"nonfinite fade in", `a.fade(float("nan"), 0)`},
		{"nonfinite fade out", `a.fade(0, float("-inf"))`},
		{"nonfinite silence", `audio.silence(float("+inf"))`},
		{"negative fade", "a.fade(-1, 0)"},
		{"overlapping fades", "a.fade(6, 5)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.rejectOperation(t, tc.expr)
		})
	}
}

func Test_CUE_083_OnlyRequestedAuditionsReplayAcrossProcesses(t *testing.T) {
	source := listenStereoSamples(481)
	f := newImmutableClipFixture(t, 48000, 2, source)
	script := `a = ` + clipTakeAudio + `
unused = a.clip_frames(10, 30)
listen(a.clip_frames(211, 481), label="Tail — 末尾")
listen(a.clip_frames(3, 101).gain(-6.020599913279624), label="Opening at half level")
`
	result := f.run(t, f.now, script)
	receipt := f.readRun(t, result, "Tail — 末尾", "Opening at half level")
	if len(receipt.Reports) != 0 || receipt.Audio[0].Handle == receipt.Audio[1].Handle {
		t.Fatalf("want distinct handles and no implicit reports, got %s", result.body)
	}
	f.readRun(t, f.run(t, f.now, "a = "+clipTakeAudio))

	caller := t.TempDir()
	for i, span := range [][2]int{{211, 481}, {3, 101}} {
		handle := receipt.Audio[i]
		if handle.Digest != f.take.Digest || handle.Stage == "" ||
			handle.StartFrame != span[0] || handle.EndFrame != span[1] ||
			handle.DurationMS != (span[1]-span[0]+47)/48 {
			t.Errorf("audition did not identify the source range [%d,%d): %+v", span[0], span[1], handle)
		}
		lastValid := time.UnixMilli(handle.ExpiresAt - 1)
		output := fmt.Sprintf("audition-%d.wav", i)
		assertLedgerSuccess(t, f.reopen(t, caller, lastValid, "--project", f.root, "listen", handle.Handle, "--out", output), f.current)
		wav := readPlaybackWAV(t, caller, output)
		original := source[2*span[0] : 2*span[1]]
		if i == 0 {
			if handle.Stage != "raw" {
				t.Errorf("unprocessed take excerpt must retain its raw stage, got %q", handle.Stage)
			}
			assertListenStereo(t, wav, original)
		} else {
			preview := f.samples(t, handle.Handle, span[1]-span[0])
			assertHalfLevel(t, preview, original)
			assertListenStereo(t, wav, preview)
		}
	}

	handle := receipt.Audio[0]
	other := newImmutableClipFixture(t, 48000, 2, source)
	for _, scope := range [][]string{nil, {"--project", other.root}} {
		// Implicit discovery starts inside the other project. The explicit
		// override starts inside the owner and must still reject retrieval.
		from := other.root
		if len(scope) != 0 {
			from = f.root
		}
		output := filepath.Join(caller, "wrong-project.wav")
		wrong := f.reopen(t, from, f.now, append(scope, "listen", handle.Handle, "--out", output)...)
		assertPlaybackFailure(t, wrong, "INVALID_AUDIO_HANDLE", `(?i)(project|re[- ]?run|regenerate|cue run|run .*script)`)
		assertSceneErrorSubject(t, wrong, handle.Handle)
		assertPlaybackFileAbsent(t, output)
	}
	expiry := time.UnixMilli(handle.ExpiresAt)
	output := filepath.Join(caller, "expired.wav")
	expired := f.reopen(t, caller, expiry, "--project", f.root, "listen", handle.Handle, "--out", output)
	assertPlaybackFailure(t, expired, "AUDIO_HANDLE_EXPIRED", `(?i)(re[- ]?run|regenerate|cue run|run .*script)`)
	assertSceneErrorSubject(t, expired, handle.Handle)
	assertPlaybackFileAbsent(t, output)
	refreshed := f.readRun(t, f.run(t, expiry, script), "Tail — 末尾", "Opening at half level")
	if refreshed.Audio[0].ExpiresAt <= expiry.UnixMilli() {
		t.Errorf("rerun must issue a live audition, got %+v", refreshed.Audio[0])
	}
	replay := f.reopen(t, caller, expiry, "--project", f.root, "listen", refreshed.Audio[0].Handle, "--out", "refreshed.wav")
	assertLedgerSuccess(t, replay, f.current)
	assertListenStereo(t, readPlaybackWAV(t, caller, "refreshed.wav"), source[2*211:])
	assertDecisions(t, f.current, f.reopen(t, caller, expiry, "--project", f.root, "history"))
	status := f.reopen(t, caller, expiry, "--project", f.root, "status", "01")
	assertLedgerSuccess(t, status, f.current)
	assertReviewCoverageFields(t, status.body, f.take, "unknown", 0)
}

func assertHalfLevel(t *testing.T, quiet, original []int16) {
	t.Helper()
	for i, sample := range quiet {
		want := original[i] / 2
		if sample < want-1 || sample > want+1 {
			t.Fatalf("gain changed sample %d to %d, want %d within one PCM16 step", i, sample, want)
		}
	}
}

type clipTimeMap struct {
	StartFrame int `json:"start_frame"`
	EndFrame   int `json:"end_frame"`
}

func assertClipMetadata(t *testing.T, raw json.RawMessage, take recordingView, start, end int) {
	t.Helper()
	var audio struct {
		Digest           string       `json:"digest"`
		Stage            string       `json:"stage"`
		SourceSampleRate int          `json:"source_sample_rate"`
		SourceChannels   int          `json:"source_channels"`
		SourceFrames     int          `json:"source_frames"`
		SampleRate       int          `json:"sample_rate"`
		Channels         int          `json:"channels"`
		Frames           int          `json:"frames"`
		TimeMap          *clipTimeMap `json:"time_map"`
	}
	requireOK(t, json.Unmarshal(raw, &audio))
	if audio.Digest != take.Digest || audio.Stage != "raw" ||
		audio.SourceSampleRate != take.SampleRate || audio.SourceChannels != take.Channels || audio.SourceFrames != take.Frames ||
		audio.SampleRate != 48000 || audio.Channels != 2 || audio.Frames != end-start ||
		audio.TimeMap == nil || *audio.TimeMap != (clipTimeMap{StartFrame: start, EndFrame: end}) {
		t.Errorf("audio metadata must map %d working frames to [%d,%d) of %s (%d Hz, %d channels, %d source frames), got %s",
			end-start, start, end, take.Digest, take.SampleRate, take.Channels, take.Frames, raw)
	}
}

type hostedAudition struct {
	Handle     string `json:"handle"`
	Label      string `json:"label"`
	Digest     string `json:"digest"`
	Stage      string `json:"stage"`
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
	DurationMS int    `json:"duration_ms"`
	ExpiresAt  int64  `json:"expires_at"`
}

type auditionRun struct {
	Audio   []hostedAudition  `json:"audio"`
	Reports []json.RawMessage `json:"reports"`
}

type immutableClipFixture struct {
	playbackFixture
	root    string
	current projectIdentity
	take    recordingView
}

func newClipPlayback(t *testing.T) playbackFixture {
	t.Helper()
	return playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1_900_000_000_000)}
}

func newImmutableClipFixture(t *testing.T, rate, channels int, samples []int16) immutableClipFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	path := filepath.Join(t.TempDir(), "incoming.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(uint32(rate), uint16(channels), samples), 0o644))
	current, take := importRecording(t, current, path, "01", "performance", "opening")
	requireOK(t, os.Remove(path))
	return immutableClipFixture{playbackFixture: newClipPlayback(t), root: root, current: current, take: take}
}

func (f immutableClipFixture) run(t *testing.T, at time.Time, script string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	status := cue.RunWith([]string{"--project", f.root, "run", "-"}, strings.NewReader(script), &stdout, &stderr,
		playbackEnv(f.cache), func() time.Time { return at }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func (f immutableClipFixture) readRun(t *testing.T, result commandResult, labels ...string) auditionRun {
	t.Helper()
	assertLedgerSuccess(t, result, f.current)
	var receipt auditionRun
	requireOK(t, json.Unmarshal(result.body, &receipt))
	if len(receipt.Audio) != len(labels) {
		t.Fatalf("want %d requested auditions, got %s", len(labels), result.body)
	}
	for i, handle := range receipt.Audio {
		if handle.Label != labels[i] || !strings.HasPrefix(handle.Handle, "audio:") ||
			len(handle.Handle) <= len("audio:") || handle.ExpiresAt <= f.now.UnixMilli() {
			t.Errorf("want live audio handle %q at position %d, got %+v", labels[i], i, handle)
		}
	}
	for _, media := range []string{`"audio_url"`, "data:audio/", `"samples"`} {
		if bytes.Contains(result.body, []byte(media)) {
			t.Errorf("hosted preview receipt included media: found %q", media)
		}
	}
	return receipt
}

func (f immutableClipFixture) export(t *testing.T, handle string) []byte {
	t.Helper()
	dir := t.TempDir()
	const file = "clip.wav"
	result := f.playbackFixture.run(t, f.now, "--project", f.root, "listen", handle, "--out", filepath.Join(dir, file))
	assertLedgerSuccess(t, result, f.current)
	return readPlaybackWAV(t, dir, file)
}

func (f immutableClipFixture) samples(t *testing.T, handle string, frames int) []int16 {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, f.export(t, handle))
	if rate != 48000 || channels != 2 || len(pcm) != 2*frames {
		t.Fatalf("audition = %d Hz, %d channels, %d samples, want 48000 Hz, 2 channels, %d samples", rate, channels, len(pcm), 2*frames)
	}
	return pcm
}

func (f immutableClipFixture) rejectOperation(t *testing.T, expr string) {
	t.Helper()
	script := "a = " + clipTakeAudio + "\nreport(" + strconv.Quote(discardedReport) + ")\n" + expr
	result := f.run(t, f.now, script)
	assertHostedRejection(t, result)
	var diagnostic struct {
		Error struct {
			Line      int
			Operation string
		}
	}
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if diagnostic.Error.Line != 3 || diagnostic.Error.Operation == "resolve" || diagnostic.Error.Operation == "parse" {
		t.Errorf("%s should fail during execution on line 3, got %s", expr, result.body)
	}
}
