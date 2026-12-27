package evals_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/audio"
)

func Test_CUE_250_BudgetedPlaybackMatchesOnePage(t *testing.T) {
	cosine := make([]int16, 48000)
	for i := range cosine {
		phase := 2 * math.Pi * float64(i*10000%48000) / 48000
		cosine[i] = int16(math.Round(16000 * math.Cos(phase)))
	}
	for _, tc := range []struct {
		name, mode, mixMethod              string
		sourceRate, rate, channels, budget int
		startMS, endMS                     int
		pcm                                []int16
	}{
		{"compact", "--compact", "mono", 48000, 16000, 1, 9000, 0, 1000, cosine},
		{"stereo", "--stereo", "", 44100, 48000, 2, 16000, 137, 619, resamplingTones(44100, 44100, 6700, 10321)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newContinuousPlaybackFixture(t, tc.sourceRate, tc.channels, tc.pcm)
			args := []string{"listen", f.source, strconv.Itoa(tc.startMS), strconv.Itoa(tc.endMS), tc.mode}
			const largeBudget = 180000
			full := f.run(t, f.now, append(slices.Clone(args), "--max-bytes", strconv.Itoa(largeBudget))...)
			start := (tc.startMS*tc.sourceRate + 999) / 1000
			end := (tc.endMS*tc.sourceRate + 999) / 1000
			view := assertListenInterval(t, full, f.digest, tc.sourceRate, start, end)
			if full.stdoutBytes > largeBudget || len(view.NextArgs) != 0 {
				t.Fatalf("expected one full page within %d bytes, got %d bytes with continuation %q", largeBudget, full.stdoutBytes, view.NextArgs)
			}
			if tc.mixMethod != "" && view.MixMethod != tc.mixMethod {
				t.Fatalf("full interval mix method = %q, want %q", view.MixMethod, tc.mixMethod)
			}
			frames := continuousOutputFrames(end-start, tc.sourceRate, tc.rate)
			want := readResamplingPCM(t, listenAudioURL(t, view.AudioURL), tc.rate, tc.channels, frames)
			args = append(args, "--max-bytes", strconv.Itoa(tc.budget))
			assertContinuousListen(t, f, args, tc.budget, view, tc.rate, tc.channels, want)
		})
	}
}

func Test_CUE_250_CompactDurationSplitKeepsTheRequestedMix(t *testing.T) {
	const rate = 16000
	const frames = 21 * rate
	pcm := make([]int16, 2*frames)
	want := make([]int16, frames)
	for i := range frames {
		left := int16(12000 * math.Sin(2*math.Pi*float64(i%16)/16))
		right := -left
		// The first 20 seconds cancel in isolation. The full interval has an
		// active average, so every page must retain the average.
		if i >= 20*rate {
			right = left
		}
		pcm[2*i], pcm[2*i+1] = left, right
		want[i] = int16((int(left) + int(right)) / 2)
	}
	f := newContinuousPlaybackFixture(t, rate, 2, pcm)
	window := listenView{SourceSampleRate: rate, EndFrame: frames, MixMethod: "average"}
	assertContinuousListen(t, f, []string{"listen", f.source, "--compact"}, 0, window, rate, 1, want)
}

func Test_CUE_250_StereoDurationSplitAndHandleKeepTheOriginalConversion(t *testing.T) {
	const sourceRate, rate = 44100, 48000
	const sourceFrames = 4*sourceRate + 1
	const startMS = 137
	const start = (startMS*sourceRate + 999) / 1000
	pcm := resamplingTones(sourceRate, sourceFrames, 6700, 10321)
	f := newContinuousPlaybackFixture(t, sourceRate, 2, pcm)
	// The requested interval is longer than one stereo page. Convert it in
	// one pass through the supplying audio module's public interface.
	frames := continuousOutputFrames(sourceFrames-start, sourceRate, rate)
	want := make([]int16, 2*frames)
	for channel := range 2 {
		converted, err := audio.Resample(sourceRate, rate, sourceFrames-start, 0, int64(frames), func(offset int64, dst []float64) error {
			for i := range dst {
				dst[i] = float64(pcm[2*(start+int(offset)+i)+channel]) / 32768
			}
			return nil
		})
		requireOK(t, err)
		for i, sample := range converted {
			want[2*i+channel] = int16(min(32767, max(-32768, math.Round(sample*32768))))
		}
	}
	window := listenView{SourceSampleRate: sourceRate, StartFrame: start, EndFrame: sourceFrames}
	args := []string{"listen", f.source, strconv.Itoa(startMS), "4001", "--stereo"}
	var tail []string
	t.Run("pages", func(t *testing.T) {
		tail = assertContinuousListen(t, f, args, 0, window, rate, 2, want)
	})
	t.Run("handle export", func(t *testing.T) {
		if len(tail) == 0 {
			first := readListenResult(t, f.run(t, f.now, args...))
			tail = listenContinuation(t, first, sourceFrames)
		}
		for _, budget := range []int{512, 576, 640, 704, 768} {
			result := f.run(t, f.now, append(slices.Clone(tail), "--max-bytes", strconv.Itoa(budget))...)
			var handle playbackHandleView
			requireOK(t, json.Unmarshal(result.body, &handle))
			if handle.Handle == "" {
				continue
			}
			if result.stdoutBytes > budget {
				t.Errorf("handle receipt used %d bytes with a %d byte limit", result.stdoutBytes, budget)
			}
			const tailStart = start + 3500*sourceRate/1000
			assertListenInterval(t, result, f.digest, sourceRate, tailStart, sourceFrames)
			caller := t.TempDir()
			const output = "tail.wav"
			export := fillWorkflowArgs(t, handle.NextArgs, output)
			assertListenInterval(t, f.reopen(t, caller, f.now, export...), f.digest, sourceRate, tailStart, sourceFrames)
			tailFrame := continuousOutputFrames(tailStart-start, sourceRate, rate)
			assertListenStereo(t, readPlaybackWAV(t, caller, output), want[2*tailFrame:])
			return
		}
		t.Fatal("expected a playback handle for the budgeted stereo tail")
	})
}

func newContinuousPlaybackFixture(t *testing.T, rate, channels int, pcm []int16) playbackFixture {
	t.Helper()
	wav := pcm16WAV(uint32(rate), uint16(channels), pcm)
	path := filepath.Join(t.TempDir(), "rehearsal.wav")
	requireOK(t, os.WriteFile(path, wav, 0o644))
	return playbackFixture{source: path, digest: voiceSampleDigest(wav), cache: t.TempDir(), now: time.UnixMilli(1_900_000_000_000)}
}

func continuousOutputFrames(frames, sourceRate, rate int) int {
	return int((int64(frames)*int64(rate) + int64(sourceRate) - 1) / int64(sourceRate))
}

func assertContinuousListen(t *testing.T, f playbackFixture, args []string, budget int, window listenView, rate, channels int, want []int16) []string {
	t.Helper()
	var pcm []int16
	var firstContinuation []string
	start := window.StartFrame
	for page := 1; ; page++ {
		result := f.run(t, f.now, args...)
		view := readListenResult(t, result)
		if budget > 0 && result.stdoutBytes > budget {
			t.Errorf("page %d used %d bytes with a %d byte limit", page, result.stdoutBytes, budget)
		}
		if view.EndFrame <= start || view.EndFrame > window.EndFrame {
			t.Fatalf("page %d must advance from source frame %d through at most %d, got end %d", page, start, window.EndFrame, view.EndFrame)
		}
		assertListenInterval(t, result, f.digest, window.SourceSampleRate, start, view.EndFrame)
		if window.MixMethod != "" && view.MixMethod != window.MixMethod {
			t.Errorf("page %d mix method = %q, want %q for the requested interval", page, view.MixMethod, window.MixMethod)
		}
		pageRate, pageChannels, samples := readListenWAV(t, listenAudioURL(t, view.AudioURL))
		if pageRate != rate || pageChannels != channels {
			t.Fatalf("page %d WAV = %d Hz with %d channels, want %d Hz with %d channels", page, pageRate, pageChannels, rate, channels)
		}
		pcm = append(pcm, samples...)
		if view.EndFrame == window.EndFrame {
			if len(view.NextArgs) != 0 || page == 1 {
				t.Errorf("expected multiple pages and no continuation at the last frame, got %d pages and next_args %q", page, view.NextArgs)
			}
			break
		}
		args = listenContinuation(t, view, window.EndFrame)
		if page == 1 {
			firstContinuation = slices.Clone(args)
		}
		start = view.EndFrame
	}
	if len(pcm) != len(want) {
		t.Errorf("joined pages have %d frames, continuous conversion has %d", len(pcm)/channels, len(want)/channels)
	}
	for i := range min(len(pcm), len(want)) {
		if pcm[i] != want[i] {
			t.Errorf("joined PCM frame %d channel %d = %d, continuous conversion = %d", i/channels, i%channels, pcm[i], want[i])
			break
		}
	}
	return firstContinuation
}
