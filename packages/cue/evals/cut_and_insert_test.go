package evals_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func Test_CUE_084_JoinReordersRepeatsAndKeepsExplicitGap(t *testing.T) {
	source := listenStereoSamples(601)
	other := listenStereoSamples(337)
	root, current, story := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(story))
	current = writeBookScene(t, current, "02", readyScene(story))
	var takes []recordingView
	for i, samples := range [][]int16{source, other} {
		id := fmt.Sprintf("%02d", i+1)
		path := filepath.Join(t.TempDir(), "reading.wav")
		requireOK(t, os.WriteFile(path, pcm16WAV(48000, 2, samples), 0o644))
		var take recordingView
		current, take = importRecording(t, current, path, id, "performance", "reading-"+id)
		takes = append(takes, take)
	}
	f := immutableClipFixture{playbackFixture: newClipPlayback(t), root: root, current: current}
	result := f.run(t, f.now, `a = `+clipTakeAudio+`
early = a.clip(1, 3).clip_frames(13, 57)
tail = project.scene("02").take("performance").audio.clip_frames(281, 337)
parts = [tail, audio.silence(1), early, early]
joined = audio.join(parts)
report(joined)
listen(joined, label="reordered")
listen(audio.join_frames(parts, crossfade_frames=0), label="explicit zero overlap")
listen(a, label="original")
listen(early, label="trimmed input")
`)
	receipt := f.readRun(t, result, "reordered", "explicit zero overlap", "original", "trimmed input")
	want := slices.Concat(other[2*281:], make([]int16, 2*48), source[2*61:2*105], source[2*61:2*105])
	for i := range 2 {
		assertListenStereo(t, f.export(t, receipt.Audio[i].Handle), want)
	}
	assertListenStereo(t, f.export(t, receipt.Audio[2].Handle), source)
	assertListenStereo(t, f.export(t, receipt.Audio[3].Handle), source[2*61:2*105])
	assertEditTimeMap(t, readEditReport(t, receipt, 0), len(want)/2, []editMapSpan{
		{Kind: "source", SourceDigest: takes[1].Digest, SourceStart: 281, SourceEnd: 337, ResultStart: 0, ResultEnd: 56},
		{Kind: "gap", ResultStart: 56, ResultEnd: 104},
		{Kind: "source", SourceDigest: takes[0].Digest, SourceStart: 61, SourceEnd: 105, ResultStart: 104, ResultEnd: 148},
		{Kind: "source", SourceDigest: takes[0].Digest, SourceStart: 61, SourceEnd: 105, ResultStart: 148, ResultEnd: 192},
	})
}

func Test_CUE_084_JoinConsumesEachOverlapOnceAtEqualPower(t *testing.T) {
	const partFrames = 240
	starts := [3]int{17, 291, 590}
	source := make([]int16, 2*(starts[2]+partFrames))
	for frame := range partFrames {
		source[2*(starts[0]+frame)] = 9000
		source[2*(starts[1]+frame)+1] = -12000
		source[2*(starts[2]+frame)] = 6000
	}
	f := newImmutableClipFixture(t, 48000, 2, source)
	for _, tc := range []struct {
		name, expr string
		overlaps   []int
	}{
		{"milliseconds per join", `audio.join(parts, crossfade_ms=[1, 2])`, []int{48, 96}},
		{"frames per join", `audio.join_frames(parts, crossfade_frames=[51, 79])`, []int{51, 79}},
		{"scalar fade", `audio.join(parts, crossfade_ms=2)`, []int{96, 96}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.run(t, f.now, fmt.Sprintf(`a = %s
parts = [a.clip_frames(start, start + %d) for start in [%d, %d, %d]]
joined = %s
report(joined)
listen(joined, label="joined")
`, clipTakeAudio, partFrames, starts[0], starts[1], starts[2], tc.expr))
			receipt := f.readRun(t, result, "joined")
			spans := make([]editMapSpan, 0, len(tc.overlaps)+1)
			resultStart := 0
			for part := 0; part <= len(tc.overlaps); part++ {
				if part > 0 {
					resultStart += partFrames - tc.overlaps[part-1]
				}
				spans = append(spans, editMapSpan{Kind: "source", SourceDigest: f.take.Digest,
					SourceStart: starts[part], SourceEnd: starts[part] + partFrames,
					ResultStart: resultStart, ResultEnd: resultStart + partFrames})
			}
			frames := resultStart + partFrames
			assertEditTimeMap(t, readEditReport(t, receipt, 0), frames, spans)
			pcm := f.samples(t, receipt.Audio[0].Handle, frames)
			for i, span := range spans {
				left, right := 0, 0
				if i > 0 {
					left = tc.overlaps[i-1]
				}
				if i < len(tc.overlaps) {
					right = tc.overlaps[i]
				}
				assertEditPCM(t, pcm[2*(span.ResultStart+left):2*(span.ResultEnd-right)],
					source[2*(span.SourceStart+left):2*(span.SourceEnd-right)])
				if i > 0 {
					previous := spans[i-1]
					assertEditCrossfade(t, pcm[2*span.ResultStart:2*(span.ResultStart+left)],
						source[2*(previous.SourceEnd-left):2*previous.SourceEnd],
						source[2*span.SourceStart:2*(span.SourceStart+left)], (i-1)%2)
				}
			}
		})
	}
}

func Test_CUE_085_InteriorInsertionPreservesAudioOutsideBothJoins(t *testing.T) {
	const baseStart, baseEnd, fillStart, fillEnd = 37, 591, 677, 978
	source := make([]int16, 2*fillEnd)
	for frame := baseStart; frame < baseEnd; frame++ {
		source[2*frame] = int16(6000 + 9*frame)
	}
	for frame := fillStart; frame < fillEnd; frame++ {
		source[2*frame+1] = int16(-11500 + 5*frame)
	}
	f := newImmutableClipFixture(t, 48000, 2, source)
	result := f.run(t, f.now, fmt.Sprintf(`a = %s
base = a.clip_frames(%d, %d)
material = a.clip_frames(%d, %d)
listen(base.insert(3, material, crossfade_ms=1), label="millisecond insertion")
listen(base.insert_frames(179, material, crossfade_frames=57), label="frame insertion")
listen(base, label="unchanged base")
listen(material, label="unchanged material")
`, clipTakeAudio, baseStart, baseEnd, fillStart, fillEnd))
	receipt := f.readRun(t, result, "millisecond insertion", "frame insertion", "unchanged base", "unchanged material")
	base, fill := source[2*baseStart:2*baseEnd], source[2*fillStart:2*fillEnd]
	for i, tc := range []struct{ at, fade int }{{144, 48}, {179, 57}} {
		at, fade := tc.at, tc.fade
		fillFrames := len(fill) / 2
		resume := at + fillFrames - fade
		pcm := f.samples(t, receipt.Audio[i].Handle, len(base)/2+fillFrames-2*fade)
		assertEditPCM(t, pcm[:2*(at-fade)], base[:2*(at-fade)])
		assertEditPCM(t, pcm[2*at:2*(resume-fade)], fill[2*fade:2*(fillFrames-fade)])
		assertEditPCM(t, pcm[2*resume:], base[2*(at+fade):])
		assertEditCrossfade(t, pcm[2*(at-fade):2*at], base[2*(at-fade):2*at], fill[:2*fade], 0)
		assertEditCrossfade(t, pcm[2*(resume-fade):2*resume], fill[2*(fillFrames-fade):], base[2*at:2*(at+fade)], 1)
	}
	assertListenStereo(t, f.export(t, receipt.Audio[2].Handle), base)
	assertListenStereo(t, f.export(t, receipt.Audio[3].Handle), fill)
}

func Test_CUE_085_ReplaceAndRemoveCloseOnlyTheSelectedRange(t *testing.T) {
	source := listenStereoSamples(811)
	f := newImmutableClipFixture(t, 48000, 2, source)
	result := f.run(t, f.now, `a = `+clipTakeAudio+`
base = a.clip_frames(21, 551)
material = a.clip_frames(579, 742)
listen(base.replace(2, 6, material), label="millisecond replacement")
listen(base.replace_frames(417, 530, material), label="replace through last frame")
listen(base.remove(8, 12), label="remove fractional tail")
listen(base.remove_frames(73, 159), label="interior frame removal")
listen(base, label="original selection")
`)
	receipt := f.readRun(t, result, "millisecond replacement", "replace through last frame", "remove fractional tail", "interior frame removal", "original selection")
	base, material := source[2*21:2*551], source[2*579:2*742]
	for i, want := range [][]int16{
		slices.Concat(base[:2*96], material, base[2*288:]),
		slices.Concat(base[:2*417], material),
		base[:2*384],
		slices.Concat(base[:2*73], base[2*159:]),
		base,
	} {
		assertListenStereo(t, f.export(t, receipt.Audio[i].Handle), want)
	}
}

func Test_CUE_085_RejectsInvalidSplices(t *testing.T) {
	f := newImmutableClipFixture(t, 48000, 2, listenStereoSamples(601))
	for _, tc := range []struct{ name, expr string }{
		{"negative join overlap", `audio.join([a, a], crossfade_ms=-1)`},
		{"join overlap longer than short clip", `audio.join([a, a.clip_frames(10, 30)], crossfade_ms=1)`},
		{"two overlaps exceed middle clip", `audio.join_frames([a, a.clip_frames(10, 50), a], crossfade_frames=[23, 21])`},
		{"negative insertion overlap", `a.insert(4, a, crossfade_ms=-1)`},
		{"two insertion overlaps exceed material", `a.insert(4, a.clip(0, 3), crossfade_ms=2)`},
		{"overlap exceeds left side", `a.insert_frames(19, a, crossfade_frames=20)`},
		{"overlap exceeds right side", `a.insert_frames(582, a, crossfade_frames=20)`},
		{"insertion outside immediate source", `a.clip_frames(20, 70).insert_frames(51, a, crossfade_frames=0)`},
		{"reversed replacement range", `a.replace(8, 3, a)`},
		{"negative replacement start", `a.replace_frames(-1, 30, a)`},
		{"removal exceeds actual frame count", `a.remove_frames(599, 602)`},
	} {
		t.Run(tc.name, func(t *testing.T) { f.rejectOperation(t, tc.expr) })
	}
}

func Test_CUE_085_AbruptCutsSuggestQuieterBoundaries(t *testing.T) {
	const origin, frames = 73, 1201
	source := make([]int16, 2*(origin+frames))
	base := source[2*origin:]
	for i := range frames {
		switch {
		case 352 <= i && i < 416, 808 <= i && i < 872:
		case i < 600:
			base[2*i], base[2*i+1] = 14000, -10000
		default:
			base[2*i], base[2*i+1] = -13000, 11000
		}
	}
	f := newImmutableClipFixture(t, 48000, 2, source)
	result := f.run(t, f.now, fmt.Sprintf(`a = %s.clip_frames(%d, %d)
loud = a.remove(10, 15)
report(loud)
report(a.remove_frames(384, 840))
listen(loud, label="requested cut")
`, clipTakeAudio, origin, origin+frames))
	receipt := f.readRun(t, result, "requested cut")
	assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), slices.Concat(base[:2*480], base[2*720:]))
	warnings := readEditReport(t, receipt, 0).Warnings
	for _, cut := range []struct{ requested, quietStart, quietEnd int }{{480, 352, 416}, {720, 808, 872}} {
		if !slices.ContainsFunc(warnings, func(w editCutWarning) bool {
			return w.CutFrame == cut.requested && cut.quietStart < w.SuggestedFrame && w.SuggestedFrame < cut.quietEnd
		}) {
			t.Errorf("nonquiet cut at frame %d should suggest a quieter boundary inside [%d,%d), got %+v",
				cut.requested, cut.quietStart, cut.quietEnd, warnings)
		}
	}
	if quiet := readEditReport(t, receipt, 1).Warnings; len(quiet) != 0 {
		t.Errorf("cuts wholly inside quiet spans should not warn, got %+v", quiet)
	}
}

type editMapSpan struct {
	Kind         string `json:"kind"`
	SourceDigest string `json:"source_digest"`
	SourceStart  int    `json:"source_start_frame"`
	SourceEnd    int    `json:"source_end_frame"`
	ResultStart  int    `json:"result_start_frame"`
	ResultEnd    int    `json:"result_end_frame"`
}

type editCutWarning struct {
	CutFrame       int `json:"cut_frame"`
	SuggestedFrame int `json:"suggested_frame"`
}

type editAudioReport struct {
	Frames  int `json:"frames"`
	TimeMap struct {
		Spans []editMapSpan `json:"spans"`
	} `json:"time_map"`
	Warnings []editCutWarning `json:"warnings"`
}

func readEditReport(t *testing.T, receipt auditionRun, index int) editAudioReport {
	t.Helper()
	if index >= len(receipt.Reports) {
		t.Fatalf("missing edit report %d in %s", index, receipt.Reports)
	}
	var report editAudioReport
	requireOK(t, json.Unmarshal(receipt.Reports[index], &report))
	return report
}

// Compare contributors per result frame so partitioning adjacent spans or
// changing the order of contributors within an overlap is immaterial.
func assertEditTimeMap(t *testing.T, report editAudioReport, frames int, want []editMapSpan) {
	t.Helper()
	if report.Frames != frames {
		t.Fatalf("reported length = %d frames, want %d", report.Frames, frames)
	}
	type contribution struct {
		kind, digest   string
		source, result int
	}
	count := func(spans []editMapSpan) map[contribution]int {
		out := make(map[contribution]int)
		for _, span := range spans {
			length := span.ResultEnd - span.ResultStart
			if span.ResultStart < 0 || length <= 0 || span.ResultEnd > frames {
				t.Fatalf("invalid result coordinates in %+v for %d frames", span, frames)
			}
			if span.Kind == "source" && (span.SourceStart < 0 || span.SourceEnd-span.SourceStart != length) {
				t.Fatalf("invalid source coordinates in %+v", span)
			}
			for i := range length {
				key := contribution{kind: span.Kind, result: span.ResultStart + i}
				if span.Kind == "source" {
					key.digest, key.source = span.SourceDigest, span.SourceStart+i
				}
				out[key]++
			}
		}
		return out
	}
	if !maps.Equal(count(report.TimeMap.Spans), count(want)) {
		t.Errorf("map contributors = %+v, want equivalent to %+v", report.TimeMap.Spans, want)
	}
}

func assertEditPCM(t *testing.T, got, want []int16) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("PCM length = %d samples, want %d", len(got), len(want))
	}
	for i, sample := range got {
		if sample != want[i] {
			t.Fatalf("frame %d channel %d = %d, want %d", i/2, i%2, sample, want[i])
		}
	}
}

// The outgoing and incoming fixtures occupy different channels, revealing
// each gain directly without constraining the curve's endpoint indexing.
func assertEditCrossfade(t *testing.T, actual, outgoing, incoming []int16, outChannel int) {
	t.Helper()
	inChannel := 1 - outChannel
	previousOut, previousIn := 1.001, -0.001
	frames := len(actual) / 2
	for i := range frames {
		outGain := float64(actual[2*i+outChannel]) / float64(outgoing[2*i+outChannel])
		inGain := float64(actual[2*i+inChannel]) / float64(incoming[2*i+inChannel])
		if outGain < -0.001 || inGain < -0.001 || math.Abs(outGain*outGain+inGain*inGain-1) > 0.001 ||
			outGain > previousOut+0.001 || inGain < previousIn-0.001 {
			t.Fatalf("overlap frame %d has gains %.4f and %.4f, want complementary equal-power gains", i, outGain, inGain)
		}
		if (i == 0 && inGain > 0.04) || (i == frames-1 && outGain > 0.04) ||
			(i == frames/2 && math.Abs(outGain-inGain) > 0.06) {
			t.Fatalf("unexpected crossfade position at frame %d of %d: gains %.4f and %.4f", i, frames, outGain, inGain)
		}
		previousOut, previousIn = outGain, inGain
	}
}
