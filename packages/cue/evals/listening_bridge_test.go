package evals_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func Test_CUE_023_ListenWritesExactStereoWindowWithoutProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	const rate = 48000
	const frames = rate/10 + 1
	const source, output = "rehearsal master.wav", "excerpt.wav"
	samples := listenStereoSamples(frames)
	format, data := pcm16Chunks(rate, 2, samples)
	wav := riffWAV(wavChunk{"JUNK", []byte{1, 2, 3}}, format, data)
	requireOK(t, os.WriteFile(source, wav, 0o644))

	result := runCommand(t, "listen", source, "7", "19", "--stereo", "--out", output)
	digest := fmt.Sprintf("%x", sha256.Sum256(wav))
	assertListenInterval(t, result, digest, rate, 7*48, 19*48)
	assertWorkflowGuidance(t, result.body, `(?i)\b(choos\w*|decid\w*|select\w*|decision)\b[^.!?]*\bremed\w*\b`)
	assertWorkflowGuidance(t, result.body, `(?i)\b(editorial|applicable|current|governing)\s+policy\b`)
	assertWorkflowGuidance(t, result.body, `(?i)\b(defect|issue|problem)\b`)
	assertWorkflowGuidance(t, result.body, `(?i)\bbefore\b[^.!?]*\b(correct\w*|fix\w*|repair\w*|edit\w*)\b|\b(correct\w*|fix\w*|repair\w*)\b[^.!?]*\bonly after\b`)
	assertWorkflowGuidance(t, result.body, `(?i)\b(no approval|not (?:an? )?approval|approval (?:is|requires|must|remains) separate|approval requires a separate)\b`)
	clip, err := os.ReadFile(output)
	requireOK(t, err)
	assertListenStereo(t, clip, samples[2*7*48:2*19*48])

	// A millisecond endpoint rounded up from EOF still includes the final frame.
	last := runCommand(t, "listen", filepath.Join(root, source), "100", "101", "--stereo")
	view := assertListenInterval(t, last, digest, rate, frames-1, frames)
	assertListenStereo(t, listenAudioURL(t, view.AudioURL), samples[2*(frames-1):])

	before := snapshotTree(t, root)
	assertInterviewRejection(t, runCommand(t, "listen", source, "0", "4", "--stereo", "--out", output))
	assertTree(t, root, before)
	assertInterviewRejection(t, runCommand(t, "listen", source, "0", "4", "--out", source))
	assertTree(t, root, before)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"negative start", []string{"-1", "9"}},
		{"empty window", []string{"9", "9"}},
		{"reversed window", []string{"9", "7"}},
		{"missing end", []string{"9"}},
		{"fractional argument", []string{"2.5", "9"}},
		{"beyond EOF", []string{"90", "102"}},
		{"overflowing end", []string{"90", "9223372036854775807"}},
		{"conflicting modes", []string{"7", "9", "--compact", "--stereo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"listen", source}, tc.args...)
			assertInterviewRejection(t, runCommand(t, append(args, "--out", "fresh.wav")...))
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_023_ListenDecodesCallerMP3WithoutApproving(t *testing.T) {
	track, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	root := t.TempDir()
	t.Chdir(root)
	initial := initProject(t, ".")
	current, _ := answerInterview(t, initial, "editorial_policy", "consultative", "--reason", "The producer chooses the remedy.")
	const source = "rehearsal.mp3"
	writeStory(t, source, "Invalid MP3 at the competing project-relative path.")
	caller := filepath.Join(root, "recordings")
	requireOK(t, os.Mkdir(caller, 0o755))
	t.Chdir(caller)
	requireOK(t, os.WriteFile(source, track, 0o644))
	before := snapshotTree(t, root)
	result := runCommand(t, "listen", source, "0", "3000", "--compact")
	view := assertListenInterval(t, result, fmt.Sprintf("%x", sha256.Sum256(track)), 48000, 0, 144000)
	_, _, samples := readListenWAV(t, listenAudioURL(t, view.AudioURL))
	if listenPeak(samples) < 1000 {
		t.Error("the decoded rehearsal lost the audible MP3 signal")
	}
	assertProjectResult(t, runCommand(t, "next"), current)
	assertTree(t, root, before)
}

func Test_CUE_023_ListenHelpBypassesProjectDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	assertWorkflowGuidance(t, runCommand(t, "help").body, `\blisten\s+<?FILE\b`)
	topic := runCommand(t, "help", "listen")
	assertEquivalentWorkflowResults(t, topic, runCommand(t, "listen", "--help"))
	assertWorkflowGuidance(t, topic.body, `\blisten\s+<?FILE\b.*START_MS.*END_MS`)
	assertWorkflowGuidance(t, topic.body, `\blisten\s+[^\r\n<>]+\.(?:wav|mp3)\b`)
	assertTree(t, root, before)
}

func Test_CUE_024_CompactMixAndQuietEnding(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = "rehearsal.wav"
	const rate = 44100
	const frames = 2 * rate
	const toneHz = 250
	for _, tc := range []struct {
		name        string
		left, right int
		methods     []string
		wantPeak    int
	}{
		{"average", 12000, 4000, []string{"average"}, 8000},
		{"cancelled average", 12000, -12000, []string{"left", "right"}, 12000},
		{"stronger left channel", 12000, -11999, []string{"left"}, 12000},
		{"stronger right channel", 11999, -12000, []string{"right"}, 12000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			samples := make([]int16, 2*frames)
			for i := range frames {
				amplitude := math.Sin(2 * math.Pi * toneHz * float64(i) / rate)
				if i >= rate {
					amplitude /= 100
				}
				samples[2*i] = int16(float64(tc.left) * amplitude)
				samples[2*i+1] = int16(float64(tc.right) * amplitude)
			}
			wav := pcm16WAV(rate, 2, samples)
			requireOK(t, os.WriteFile(source, wav, 0o644))
			// Both endpoints fall between source frames at 44.1 kHz.
			result := runCommand(t, "listen", source, "1", "1999")
			view := assertListenInterval(t, result, fmt.Sprintf("%x", sha256.Sum256(wav)), rate, 45, 88156)
			if !slices.Contains(tc.methods, view.MixMethod) {
				t.Errorf("mix_method = %q, want one of %q", view.MixMethod, tc.methods)
			}
			outputRate, channels, mono := readListenWAV(t, listenAudioURL(t, view.AudioURL))
			if outputRate != 16000 || channels != 1 || len(mono) < 31967 || len(mono) > 31968 {
				t.Fatalf("compact playback must span 1998 ms at 16 kHz mono, got %d frames at %d Hz with %d channels", len(mono)/channels, outputRate, channels)
			}
			var correlation float64
			for i := 1600; i < 14400; i++ {
				seconds := float64(45)/rate + float64(i)/16000
				correlation += float64(mono[i]) * math.Sin(2*math.Pi*toneHz*seconds)
			}
			if (correlation < 0) != (view.MixMethod == "right") {
				t.Errorf("output polarity disagrees with mix_method %q", view.MixMethod)
			}
			// Use interior portions so filter transients at the boundaries do not set the peaks.
			for _, portion := range []struct {
				name     string
				pcm      []int16
				wantPeak int
			}{
				{"opening", mono[1600:14400], tc.wantPeak},
				{"quiet ending", mono[24000:31000], tc.wantPeak / 100},
			} {
				if got := listenPeak(portion.pcm); got < 9*portion.wantPeak/10 || got > 11*portion.wantPeak/10 {
					t.Errorf("%s peak = %d, want %d within 10%%", portion.name, got, portion.wantPeak)
				}
			}
		})
	}
}

func Test_CUE_024_CompactPlaybackCapsDurationAndOffersTail(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = "long mono.wav"
	const rate = 16000
	const frames = 21*rate + 1
	samples := make([]int16, frames)
	for i := 20 * rate; i < frames; i++ {
		samples[i] = int16(85 * math.Sin(2*math.Pi*1000*float64(i)/rate))
	}
	wav := pcm16WAV(rate, 1, samples)
	requireOK(t, os.WriteFile(source, wav, 0o644))
	digest := fmt.Sprintf("%x", sha256.Sum256(wav))
	args := []string{"listen", source}
	for start := 0; start < frames; {
		result := runCommand(t, args...)
		view := readListenResult(t, result)
		if view.EndFrame <= start || view.EndFrame > frames || view.EndFrame-start > 20*rate {
			t.Fatalf("compact playback must advance from frame %d by at most 20 seconds through frame %d, got end %d", start, frames, view.EndFrame)
		}
		assertListenInterval(t, result, digest, rate, start, view.EndFrame)
		outputRate, channels, pcm := readListenWAV(t, listenAudioURL(t, view.AudioURL))
		if channels != 1 || outputRate != rate || view.MixMethod != "mono" || len(pcm) != view.EndFrame-start {
			t.Fatalf("compact mono playback must span [%d, %d) at 16 kHz mono, got %d frames at %d Hz with %d channels and method %q",
				start, view.EndFrame, len(pcm)/channels, outputRate, channels, view.MixMethod)
		}
		if view.EndFrame == frames && len(pcm) >= 16 {
			if peak := listenPeak(pcm[len(pcm)-16:]); peak < 76 || peak > 93 {
				t.Errorf("quiet final cycle peak = %d, want 85 within 10%%", peak)
			}
		}
		start = view.EndFrame
		args = listenContinuation(t, view, frames)
	}
}

func Test_CUE_025_StereoPartsCoverWindowInOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = "long stereo.wav"
	const rate = 48000
	const frames = 8*rate + 7
	const first = 267 * 48
	samples := listenStereoSamples(frames)
	wav := pcm16WAV(rate, 2, samples)
	requireOK(t, os.WriteFile(source, wav, 0o644))
	digest := fmt.Sprintf("%x", sha256.Sum256(wav))
	request := []string{"listen", source, "267", "8001", "--stereo"}
	args := request
	for part, start := 1, first; start < frames; part++ {
		end := min(start+3500*48, frames)
		result := runCommand(t, args...)
		view := assertListenInterval(t, result, digest, rate, start, end)
		assertListenStereo(t, listenAudioURL(t, view.AudioURL), samples[2*start:2*end])
		numbered := runCommand(t, append(slices.Clone(request), "--part", strconv.Itoa(part))...)
		numberedView := assertListenInterval(t, numbered, digest, rate, start, end)
		assertListenStereo(t, listenAudioURL(t, numberedView.AudioURL), samples[2*start:2*end])
		args, start = listenContinuation(t, view, frames), end
	}
	for _, invalid := range []string{"0", "4"} {
		assertInterviewRejection(t, runCommand(t, append(slices.Clone(request), "--part", invalid)...))
	}
}

func Test_CUE_025_BudgetIncludesJSONMetadataAndCompleteAudio(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = `master "<répétition>".wav`
	const rate = 48000
	const first, end = 37 * 48, 357 * 48
	samples := listenStereoSamples(rate)
	wav := pcm16WAV(rate, 2, samples)
	requireOK(t, os.WriteFile(source, wav, 0o644))
	digest := fmt.Sprintf("%x", sha256.Sum256(wav))
	request := []string{"listen", source, "37", "357", "--stereo"}
	unbounded := runCommand(t, append(slices.Clone(request), "--max-bytes", "1000000")...)
	assertListenInterval(t, unbounded, digest, rate, first, end)
	for _, budget := range []int{unbounded.stdoutBytes - 1, 20000} {
		t.Run(strconv.Itoa(budget), func(t *testing.T) {
			args := append(slices.Clone(request), "--max-bytes", strconv.Itoa(budget))
			for start := first; start < end; {
				result := runCommand(t, args...)
				view := readListenResult(t, result)
				if result.stdoutBytes > budget {
					t.Errorf("encoded stdout used %d bytes with a %d byte limit", result.stdoutBytes, budget)
				}
				if view.EndFrame <= start || view.EndFrame > end {
					t.Fatalf("budgeted stereo playback must advance from frame %d through at most %d, got end %d", start, end, view.EndFrame)
				}
				assertListenInterval(t, result, digest, rate, start, view.EndFrame)
				pcm := samples[2*start : 2*view.EndFrame]
				if view.AudioURL != "" {
					assertListenStereo(t, listenAudioURL(t, view.AudioURL), pcm)
				} else {
					view = recoverListenWindow(t, view, digest, pcm)
				}
				start = view.EndFrame
				args = listenContinuation(t, view, end)
				if start < end && !slices.Contains(args, "--max-bytes") {
					args = append(args, "--max-bytes", strconv.Itoa(budget))
				}
			}
		})
	}
	result := assertFailure(t, "AUDIO_RESPONSE_TOO_LARGE", append(slices.Clone(request), "--max-bytes", "8")...)
	assertInterviewRejection(t, result)
	var view listenView
	requireOK(t, json.Unmarshal(result.body, &view))
	if view.AudioURL != "" {
		t.Error("size error carried audio")
	}
}

type listenView struct {
	Digest           string   `json:"digest"`
	SourceSampleRate int      `json:"source_sample_rate"`
	StartFrame       int      `json:"start_frame"`
	EndFrame         int      `json:"end_frame"`
	DurationMS       int      `json:"duration_ms"`
	Label            string   `json:"label"`
	MixMethod        string   `json:"mix_method"`
	AudioURL         string   `json:"audio_url"`
	NextArgs         []string `json:"next_args"`
}

func readListenResult(t *testing.T, result commandResult) listenView {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("listen must succeed, got status %d and %s", result.status, result.body)
	}
	view := listenView{StartFrame: -1}
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertListenInterval(t *testing.T, result commandResult, digest string, rate, start, end int) listenView {
	t.Helper()
	got := readListenResult(t, result)
	duration := ((end-start)*1000 + rate - 1) / rate
	if got.Digest != digest || got.SourceSampleRate != rate || got.StartFrame != start || got.EndFrame != end || got.DurationMS != duration || strings.TrimSpace(got.Label) == "" {
		t.Errorf("listen returned digest %q, %d Hz, [%d, %d), %d ms and label %q, want %q, %d Hz, [%d, %d), %d ms and a nonempty label",
			got.Digest, got.SourceSampleRate, got.StartFrame, got.EndFrame, got.DurationMS, got.Label, digest, rate, start, end, duration)
	}
	return got
}

func listenContinuation(t *testing.T, view listenView, end int) []string {
	t.Helper()
	if view.EndFrame < end && (len(view.NextArgs) == 0 || view.NextArgs[0] != "listen") {
		t.Fatalf("missing runnable continuation for source frames [%d, %d), got %q", view.EndFrame, end, view.NextArgs)
	}
	return view.NextArgs
}

func recoverListenWindow(t *testing.T, view listenView, digest string, pcm []int16) listenView {
	t.Helper()
	args := slices.Clone(view.NextArgs)
	if len(args) == 0 || args[0] != "listen" {
		t.Fatalf("audio handle needs a runnable recovery command, got %q", args)
	}
	output := filepath.Join(t.TempDir(), "recovered.wav")
	for i, arg := range args {
		if arg == "<path>" {
			args[i] = output
		}
	}
	result := runCommand(t, args...)
	recovered := assertListenInterval(t, result, digest, 48000, view.StartFrame, view.EndFrame)
	if i := slices.Index(args, "--out"); i >= 0 && i+1 < len(args) {
		wav, err := os.ReadFile(args[i+1])
		requireOK(t, err)
		assertListenStereo(t, wav, pcm)
	} else {
		assertListenStereo(t, listenAudioURL(t, recovered.AudioURL), pcm)
	}
	return recovered
}

func listenStereoSamples(frames int) []int16 {
	samples := make([]int16, 2*frames)
	for i := range frames {
		samples[2*i] = int16(i*257 + 113)
		samples[2*i+1] = int16(i*43 - 20001)
	}
	return samples
}

func listenPeak(samples []int16) int {
	var peak int
	for _, sample := range samples {
		value := int(sample)
		peak = max(peak, value, -value)
	}
	return peak
}

func listenAudioURL(t *testing.T, raw string) []byte {
	t.Helper()
	if strings.HasPrefix(raw, "file://") {
		u, err := url.Parse(raw)
		requireOK(t, err)
		if u.Host != "" || !filepath.IsAbs(u.Path) {
			t.Fatalf("expected a local absolute playback URL, got %q", raw)
		}
		wav, err := os.ReadFile(u.Path)
		requireOK(t, err)
		return wav
	}
	header, payload, ok := strings.Cut(raw, ",")
	if !ok || !slices.Contains([]string{"data:audio/wav;base64", "data:audio/x-wav;base64", "data:audio/wave;base64", "data:audio/vnd.wave;base64"}, header) {
		t.Fatal("listen must return a base64 WAV audio_url")
	}
	wav, err := base64.StdEncoding.Strict().DecodeString(payload)
	requireOK(t, err)
	return wav
}

func assertListenStereo(t *testing.T, wav []byte, want []int16) {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != 48000 || channels != 2 || len(pcm) != len(want) {
		t.Fatalf("want %d frames at 48 kHz stereo, got %d frames at %d Hz with %d channels", len(want)/2, len(pcm)/channels, rate, channels)
	}
	for i := range pcm {
		if pcm[i] != want[i] {
			t.Fatalf("PCM frame %d channel %d = %d, want %d", i/2, i%2, pcm[i], want[i])
		}
	}
}

func readListenWAV(t *testing.T, wav []byte) (rate, channels int, pcm []int16) {
	t.Helper()
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || int(binary.LittleEndian.Uint32(wav[4:8])) != len(wav)-8 {
		t.Fatal("listen returned an incomplete or invalid RIFF WAV")
	}
	for chunks := wav[12:]; len(chunks) != 0; {
		if len(chunks) < 8 {
			t.Fatal("incomplete WAV chunk header")
		}
		declaredSize := uint64(binary.LittleEndian.Uint32(chunks[4:8]))
		paddedSize := declaredSize + declaredSize%2
		if paddedSize > uint64(len(chunks)-8) {
			t.Fatal("incomplete WAV chunk data")
		}
		size := int(declaredSize)
		body := chunks[8 : 8+size]
		switch string(chunks[:4]) {
		case "fmt ":
			if len(body) < 16 || binary.LittleEndian.Uint16(body[14:16]) != 16 {
				t.Fatal("listen must return PCM16 WAV audio")
			}
			const pcmSubtype = "\x01\x00\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
			encoding := binary.LittleEndian.Uint16(body[:2])
			pcmExtension := encoding == 0xfffe && len(body) >= 40 && binary.LittleEndian.Uint16(body[18:20]) == 16 && string(body[24:40]) == pcmSubtype
			if encoding != 1 && !pcmExtension {
				t.Fatal("listen must return PCM16 WAV audio")
			}
			channels = int(binary.LittleEndian.Uint16(body[2:4]))
			rate = int(binary.LittleEndian.Uint32(body[4:8]))
			if channels == 0 || rate == 0 || int(binary.LittleEndian.Uint16(body[12:14])) != 2*channels || int(binary.LittleEndian.Uint32(body[8:12])) != 2*channels*rate {
				t.Fatal("listen returned an invalid WAV frame format")
			}
		case "data":
			if channels == 0 || size%(2*channels) != 0 {
				t.Fatal("listen returned incomplete PCM frames")
			}
			pcm = make([]int16, size/2)
			for i := range pcm {
				pcm[i] = int16(binary.LittleEndian.Uint16(body[2*i:]))
			}
		}
		chunks = chunks[8+int(paddedSize):]
	}
	if len(pcm) == 0 {
		t.Fatal("listen returned no playable frames")
	}
	return rate, channels, pcm
}
