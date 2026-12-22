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

const (
	reelRate        = 48000
	reelFramesPerMS = reelRate / 1000
	reelGapFrames   = 180 * reelFramesPerMS
	reelInlineLimit = 1 << 20
)

type batchIndexEntry struct {
	Label            string `json:"label"`
	SourceDigest     string `json:"source_digest"`
	SourceSampleRate int    `json:"source_sample_rate"`
	SourceStartFrame int    `json:"source_start_frame"`
	SourceEndFrame   int    `json:"source_end_frame"`
	ReelStartFrame   int    `json:"reel_start_frame"`
	ReelEndFrame     int    `json:"reel_end_frame"`
}

type batchReelView struct {
	Page           int               `json:"page"`
	SampleRate     int               `json:"sample_rate"`
	Channels       int               `json:"channels"`
	ReelStartFrame int               `json:"reel_start_frame"`
	ReelEndFrame   int               `json:"reel_end_frame"`
	Index          []batchIndexEntry `json:"index"`
	AudioURL       string            `json:"audio_url"`
	Path           string            `json:"path"`
	NextArgs       []string          `json:"next_args"`
}

func Test_CUE_038_BatchFileAndStdinBuildTheSameOrderedReel(t *testing.T) {
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	caller := t.TempDir()
	t.Chdir(caller)
	const file, planFile = "first reading.wav", "rehearsal plan.json"
	first := listenStereoSamples(20 * reelFramesPerMS)
	firstWAV := pcm16WAV(reelRate, 2, first)
	requireOK(t, os.WriteFile(file, firstWAV, 0o644))
	writeStory(t, filepath.Join(root, file), "Invalid competing project-relative source.")
	const secondRate, secondAmplitude = 16000, -7300
	second := slices.Repeat([]int16{secondAmplitude}, 26*16)
	secondWAV := pcm16WAV(secondRate, 1, second)
	secondPath := filepath.Join(caller, "temporary.wav")
	requireOK(t, os.WriteFile(secondPath, secondWAV, 0o644))
	scope := []string{"--project", root}
	current, take := importRecording(t, current, secondPath, "01", "performance", "chosen", scope...)
	requireOK(t, os.Remove(secondPath))

	const firstLabel, secondLabel, thirdLabel = "Z: l’entrée", "A: radio check", "M: quiet return"
	writeStory(t, planFile, fmt.Sprintf(`[
		{"label":%q,"file":%q,"start_ms":3,"end_ms":8},
		{"label":%q,"ref":%q,"start_ms":19,"end_ms":26},
		{"label":%q,"file":%q,"start_ms":10,"end_ms":12}
	]`, firstLabel, file, secondLabel, take.Ref, thirdLabel, file))
	stdin := fmt.Sprintf(`[
		{"end_ms":8,"start_ms":3,"file":%q,"label":%q},
		{"end_ms":26,"start_ms":19,"ref":%q,"label":%q},
		{"end_ms":12,"start_ms":10,"file":%q,"label":%q}
	]`, file, firstLabel, take.Ref, secondLabel, file, thirdLabel)
	writeStory(t, "-", "Invalid competing file with the stdin selector's name.")

	var pcm []int16
	var index []batchIndexEntry
	for _, excerpt := range []struct {
		label, digest string
		source        []int16
		start, end    int
	}{
		{firstLabel, voiceSampleDigest(firstWAV), first, 3, 8},
		{secondLabel, take.Digest, slices.Repeat([]int16{secondAmplitude}, 2*26*reelFramesPerMS), 19, 26},
		{thirdLabel, voiceSampleDigest(firstWAV), first, 10, 12},
	} {
		pcm, index = appendStereoReelClip(pcm, index, excerpt.label, excerpt.digest, excerpt.source,
			excerpt.start*reelFramesPerMS, excerpt.end*reelFramesPerMS)
	}
	index[1].SourceSampleRate = secondRate
	index[1].SourceStartFrame, index[1].SourceEndFrame = 19*16, 26*16
	beforeProject, beforeCaller := snapshotTree(t, root), snapshotTree(t, caller)
	fileResult := runReelCommand(t, "invalid competing stdin content", append(scope, "listen", "--batch", planFile, "--stereo")...)
	stdinResult := runReelCommand(t, stdin, append(scope, "listen", "--batch", "-", "--stereo")...)
	assertEquivalentWorkflowResults(t, fileResult, stdinResult)
	for _, result := range []commandResult{fileResult, stdinResult} {
		assertProjectResult(t, result, current)
		view := readBatchReel(t, result)
		assertStereoReelPage(t, view, 1, 0, len(pcm)/2, pcm, index)
		if len(view.NextArgs) != 0 {
			t.Errorf("a complete short reel returned next_args %q", view.NextArgs)
		}
	}
	assertTree(t, root, beforeProject)
	assertTree(t, caller, beforeCaller)
}

func Test_CUE_038_InvalidPlansLeaveNoPartialReel(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	input := pcm16WAV(reelRate, 2, listenStereoSamples(10*reelFramesPerMS))
	requireOK(t, os.WriteFile("available.wav", input, 0o644))
	const valid = `{"label":"First","file":"available.wav","start_ms":0,"end_ms":5}`
	plans := []struct {
		name, plan, code string
	}{
		{"empty", `[]`, ""},
		{"missing file after a valid clip", `[` + valid + `,{"label":"Second","file":"missing.wav","start_ms":1,"end_ms":4}]`, "MEDIA_FILE_NOT_FOUND"},
		{"no selector", `[` + valid + `,{"label":"Second","start_ms":1,"end_ms":4}]`, ""},
		{"file and ref", `[` + valid + `,{"label":"Second","file":"available.wav","ref":"take:another","start_ms":1,"end_ms":4}]`, ""},
		{"repeated source key", `[` + valid + `,{"label":"Second","file":"available.wav","file":"available.wav","start_ms":1,"end_ms":4}]`, ""},
		{"repeated source window", `[` + valid + `,{"label":"Different label","file":"available.wav","start_ms":0,"end_ms":5}]`, ""},
	}
	for _, window := range []struct {
		name       string
		start, end int
	}{
		{"negative start", -1, 5},
		{"empty window", 6, 6},
		{"reversed window", 7, 6},
		{"past EOF", 9, 11},
	} {
		plan := fmt.Sprintf(`[%s,{"label":"Second","file":"available.wav","start_ms":%d,"end_ms":%d}]`, valid, window.start, window.end)
		plans = append(plans, struct{ name, plan, code string }{window.name, plan, ""})
	}
	for _, tc := range plans {
		t.Run(tc.name, func(t *testing.T) {
			const planFile = "bad plan.json"
			writeStory(t, planFile, tc.plan)
			before := snapshotTree(t, root)
			for _, args := range [][]string{
				{"listen", "--batch", planFile, "--out", "partial.wav"},
				{"listen", "--batch", "-"},
			} {
				result := runReelCommand(t, tc.plan, args...)
				assertInterviewRejection(t, result)
				if tc.code != "" && result.Error.Code != tc.code {
					t.Errorf("want diagnostic %s, got %s", tc.code, result.body)
				}
				var view batchReelView
				requireOK(t, json.Unmarshal(result.body, &view))
				if len(view.Index) != 0 || view.AudioURL != "" || view.Path != "" {
					t.Error("failed batch reported a partial reel")
				}
				assertTree(t, root, before)
			}
		})
	}
}

func Test_CUE_039_BatchPagesMatchTheCompleteStereoExport(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	const planFile, output = "large reel.json", "complete stereo.wav"
	const longStartMS, longEndMS = 59, 8151
	const longFrames = (longEndMS-1)*reelFramesPerMS + 7
	longPCM := listenStereoSamples(longFrames)
	// A quiet, fractional tail makes any clipping, repetition, or omission detectable.
	copy(longPCM[len(longPCM)-4:], []int16{13, -21, 31, -37})
	longWAV := pcm16WAV(reelRate, 2, longPCM)
	shortPCM := listenStereoSamples(113 * reelFramesPerMS)
	shortWAV := pcm16WAV(reelRate, 2, shortPCM)
	requireOK(t, os.WriteFile("long.wav", longWAV, 0o644))
	requireOK(t, os.WriteFile("short.wav", shortWAV, 0o644))
	plan := fmt.Sprintf(`[
		{"label":"Long read","file":"long.wav","start_ms":%d,"end_ms":%d},
		{"label":"Short read","file":"short.wav","start_ms":2,"end_ms":103}
	]`, longStartMS, longEndMS)
	writeStory(t, planFile, plan)
	pcm, index := appendStereoReelClip(nil, nil, "Long read", voiceSampleDigest(longWAV), longPCM, longStartMS*reelFramesPerMS, longFrames)
	pcm, index = appendStereoReelClip(pcm, index, "Short read", voiceSampleDigest(shortWAV), shortPCM, 2*reelFramesPerMS, 103*reelFramesPerMS)
	total := len(pcm) / 2
	before := snapshotTree(t, root)

	for _, input := range []struct{ name, selector, stdin string }{
		{"file", planFile, ""},
		{"stdin", "-", plan},
	} {
		t.Run(input.name, func(t *testing.T) {
			request := []string{"listen", "--batch", input.selector, "--stereo"}
			args := request
			pageNumber := 1
			for start := 0; start < total; pageNumber++ {
				result := runReelCommand(t, input.stdin, args...)
				page := readBatchReel(t, result)
				if result.stdoutBytes > reelInlineLimit {
					t.Errorf("page %d stdout used %d bytes, above the %d-byte transport limit", pageNumber, result.stdoutBytes, reelInlineLimit)
				}
				end := page.ReelEndFrame
				if end <= start || end > total {
					t.Fatalf("page %d ended at frame %d, want an advance from %d through at most %d", pageNumber, end, start, total)
				}
				assertStereoReelPage(t, page, pageNumber, start, end, pcm, index)
				if pageNumber > 1 {
					directArgs := append(slices.Clone(request), "--page", strconv.Itoa(pageNumber))
					direct := readBatchReel(t, runReelCommand(t, input.stdin, directArgs...))
					assertStereoReelPage(t, direct, pageNumber, start, end, pcm, index)
				}
				if end < total {
					if len(page.NextArgs) == 0 {
						t.Fatalf("page %d needs runnable next_args through frame %d", pageNumber, total)
					}
				} else if len(page.NextArgs) != 0 {
					t.Errorf("last page returned next_args %q", page.NextArgs)
				}
				args, start = page.NextArgs, end
			}
			if pageNumber <= 2 {
				t.Error("the long reel must be split across pages")
			}
			for _, unavailable := range []string{"0", strconv.Itoa(pageNumber)} {
				assertInterviewRejection(t, runReelCommand(t, input.stdin, append(slices.Clone(request), "--page", unavailable)...))
			}
		})
	}
	assertTree(t, root, before)

	assertInterviewRejection(t, runReelCommand(t, "", "listen", "--batch", planFile, "--page", "1", "--out", "conflict.wav"))
	assertTree(t, root, before)

	// The default complete export is stereo without the inline format flag.
	export := runReelCommand(t, "", "listen", "--batch", planFile, "--out", output)
	view := readBatchReel(t, export)
	if view.Path == "" {
		t.Fatal("complete export did not report its path")
	}
	gotPath, err := filepath.Abs(view.Path)
	requireOK(t, err)
	wantPath, err := filepath.Abs(output)
	requireOK(t, err)
	if gotPath != wantPath || view.SampleRate != reelRate || view.Channels != 2 ||
		view.ReelStartFrame != 0 || view.ReelEndFrame != total || !slices.Equal(view.Index, index) ||
		len(view.NextArgs) != 0 {
		t.Errorf("complete stereo export did not describe the full reel: %+v", view)
	}
	wav, err := os.ReadFile(output)
	requireOK(t, err)
	assertListenStereo(t, wav, pcm)
	withExport := snapshotTree(t, root)
	assertInterviewRejection(t, runReelCommand(t, "", "listen", "--batch", planFile, "--out", output))
	assertTree(t, root, withExport)
}

func Test_CUE_038_BatchHelpBypassesProjectDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	for _, tc := range []struct{ command, pattern string }{
		{"listen", `\blisten\s+--batch\s+<?FILE>?\s*\|\s*-`},
		{"compare", `\bcompare\s+<?VOICE>?\s+\[SCENE:CUE`},
	} {
		help := runReelCommand(t, "", "help", tc.command)
		assertEquivalentWorkflowResults(t, help, runReelCommand(t, "", tc.command, "--help"))
		assertWorkflowGuidance(t, help.body, tc.pattern)
		assertWorkflowGuidance(t, runReelCommand(t, "", "help").body, tc.pattern)
	}
	assertWorkflowGuidance(t, runReelCommand(t, "", "help", "compare").body, `--level-match\b`)
	assertTree(t, root, before)
}

func appendStereoReelClip(pcm []int16, index []batchIndexEntry, label, digest string, source []int16, start, end int) ([]int16, []batchIndexEntry) {
	if len(index) != 0 {
		pcm = append(pcm, make([]int16, 2*reelGapFrames)...)
	}
	offset := len(pcm) / 2
	index = append(index, batchIndexEntry{
		Label: label, SourceDigest: digest, SourceSampleRate: reelRate,
		SourceStartFrame: start, SourceEndFrame: end,
		ReelStartFrame: offset, ReelEndFrame: offset + end - start,
	})
	return append(pcm, source[2*start:2*end]...), index
}

func assertStereoReelPage(t *testing.T, view batchReelView, page, start, end int, pcm []int16, index []batchIndexEntry) {
	t.Helper()
	if view.Page != page || view.SampleRate != reelRate || view.Channels != 2 ||
		view.ReelStartFrame != start || view.ReelEndFrame != end {
		t.Errorf("want page %d at %d Hz stereo covering reel frames [%d, %d), got page %d at %d Hz with %d channels covering [%d, %d)",
			page, reelRate, start, end, view.Page, view.SampleRate, view.Channels, view.ReelStartFrame, view.ReelEndFrame)
	}
	var want []batchIndexEntry
	for _, entry := range index {
		first, last := max(start, entry.ReelStartFrame), min(end, entry.ReelEndFrame)
		if first >= last {
			continue
		}
		// Keep the original excerpt's exact endpoints, including fractional EOF.
		// Only page cuts need conversion from the reel to the source clock.
		sourceFrame := func(frame int) int {
			if frame == entry.ReelEndFrame {
				return entry.SourceEndFrame
			}
			offset := int64(frame-entry.ReelStartFrame) * int64(entry.SourceSampleRate)
			return entry.SourceStartFrame + int((offset+reelRate-1)/reelRate)
		}
		entry.SourceStartFrame, entry.SourceEndFrame = sourceFrame(first), sourceFrame(last)
		entry.ReelStartFrame, entry.ReelEndFrame = first, last
		want = append(want, entry)
	}
	if !slices.Equal(view.Index, want) {
		t.Errorf("page %d index = %+v, want %+v", page, view.Index, want)
	}
	assertListenStereo(t, listenAudioURL(t, view.AudioURL), pcm[2*start:2*end])
}

func readBatchReel(t *testing.T, result commandResult) batchReelView {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("batch reel failed with status %d and %s", result.status, result.body)
	}
	view := batchReelView{ReelStartFrame: -1}
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func runReelCommand(t *testing.T, stdin string, args ...string) commandResult {
	t.Helper()
	var out, errOut bytes.Buffer
	status := cue.RunWith(args, strings.NewReader(stdin), &out, &errOut,
		func(string) string { return "" }, func() time.Time { return time.UnixMilli(1900000000000) }, recordingOfflineTransport{t})
	return decodePlaybackResult(t, status, out.Bytes(), errOut.Bytes())
}
