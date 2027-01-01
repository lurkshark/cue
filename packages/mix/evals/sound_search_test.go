package evals

import (
	"fmt"
	"math"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

const (
	searchSampleLength = 768
	ringingLag         = 240
)

func searchNoise(i int, seed uint32) int16 {
	word := uint32(i) + seed
	word ^= word << 13
	word ^= word >> 17
	word ^= word << 5
	return int16(word%8001) - 4000
}

func searchSamplePCM() []mix.Frame {
	pcm := make([]mix.Frame, searchSampleLength)
	for i := range pcm {
		// The stronger channel has two copies of one burst. Sliding it by
		// ringingLag creates a genuine lower-scoring peak from the same hit.
		pcm[i][0] = searchNoise(i, 9911) / 8
	}
	for i := range 110 {
		sample := searchNoise(i, 73468)
		pcm[105+i][1] = sample
		pcm[105+ringingLag+i][1] = sample
	}
	return pcm
}

func centeredScore(template, target []mix.Frame, channel int) float64 {
	var sourceSum, targetSum, sourcePower, targetPower, product float64
	for i, frame := range template {
		source, candidate := float64(frame[1]), float64(target[i][channel])
		sourceSum += source
		targetSum += candidate
		sourcePower += source * source
		targetPower += candidate * candidate
		product += source * candidate
	}
	n := float64(len(template))
	return math.Abs(product-sourceSum*targetSum/n) /
		math.Sqrt((sourcePower-sourceSum*sourceSum/n)*(targetPower-targetSum*targetSum/n))
}

func Test_MIX_035_SearchRanksScaledAndUncertainHits(t *testing.T) {
	sample := searchSamplePCM()
	selection := mix.FrameInterval{Start: 2903, End: 10501}
	target := make([]mix.Frame, selection.End+2*searchSampleLength)
	weakStart := selection.Start + 320
	firstStrong := selection.Start + 2401
	secondStrong := selection.End - searchSampleLength
	for i, sampleFrame := range sample {
		s := sampleFrame[1]
		target[1000+i][1] = s
		target[weakStart+int64(i)][1] = s + searchNoise(i, 43219)
		target[firstStrong+int64(i)][1] = -s / 4
		target[secondStrong+int64(i)][0] = s / 2
		target[selection.End+420+int64(i)][0] = s
	}
	weakScore := centeredScore(sample, target[weakStart:weakStart+searchSampleLength], 1)
	shadow := firstStrong + ringingLag
	shadowScore := centeredScore(sample, target[shadow:shadow+searchSampleLength], 1)
	if weakScore <= 0.35 || weakScore >= 0.80 || shadowScore <= 0.35 {
		t.Fatalf("search fixture needs an uncertain hit and a nearby above-threshold peak, got %.4f and %.4f", weakScore, shadowScore)
	}
	haystack := mixSource(t, "repeated strikes", target)
	needle := mixSource(t, "strike reference", sample)
	matches, err := mix.SearchSound(haystack, needle, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("SearchSound: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("matches = %+v, want two scaled copies and one weak hit, with nearby peaks grouped", matches)
	}
	seen := make(map[int64]bool)
	for i, match := range matches {
		channel := 1
		if match.Start == secondStrong {
			channel = 0
		}
		switch match.Start {
		case firstStrong, secondStrong, weakStart:
			if seen[match.Start] || match.End != match.Start+searchSampleLength {
				t.Errorf("duplicate or incorrect match range %+v", match.FrameInterval)
			}
			seen[match.Start] = true
			want := centeredScore(sample, target[match.Start:match.End], channel)
			if !finite(match.Score) || math.Abs(match.Score-want) > 0.005 {
				t.Errorf("match at %d score = %.6f, want %.6f", match.Start, match.Score, want)
			}
		default:
			t.Errorf("unexpected match %+v", match)
		}
		if i > 0 && match.Score > matches[i-1].Score {
			t.Errorf("matches are out of score order: %+v", matches)
		}
		if match.Uncertain != (match.Start == weakStart) {
			t.Errorf("match at %d uncertain = %t", match.Start, match.Uncertain)
		}
	}
	if matches[2].Start != weakStart {
		t.Errorf("weak hit starts at %d and should rank last, got %+v", weakStart, matches)
	}
}

func Test_MIX_035_SearchHandlesConstantAndSilentTemplates(t *testing.T) {
	template := make([]mix.Frame, 319)
	fillFrames(template, 0, int64(len(template)), mix.Frame{0, 3500})
	target := make([]mix.Frame, 2100)
	fillFrames(target, 1000, 1000+int64(len(template)), mix.Frame{-1750, 0})
	haystack := mixSource(t, "steady signal", target)
	constant := mixSource(t, "constant nonzero template", template)
	matches, err := mix.SearchSound(haystack, constant, nil, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("SearchSound constant: %v", err)
	}
	if len(matches) == 0 || !finite(matches[0].Score) || matches[0].Score < 0.80 {
		t.Errorf("constant template did not find the matching signal at high score: %+v", matches)
	}
	for _, match := range matches {
		if !match.Uncertain {
			t.Errorf("constant template match was confident: %+v", match)
		}
	}
	silent := mixSilence(t, 319)
	if _, err := mix.SearchSound(haystack, silent, nil, mix.ReadOptions{}); err == nil {
		t.Error("SearchSound accepted a silent template")
	}
}

func Test_MIX_037_LateAnalysisUsesOnlySelectedDecodeAndMargin(t *testing.T) {
	sample := searchSamplePCM()
	selection := mix.FrameInterval{Start: msFrames(5100) + 7, End: msFrames(5720) - 3}
	target := make([]mix.Frame, msFrames(7100))
	for i := selection.Start; i < selection.End; i++ {
		target[i] = mix.Frame{0, sineFrame(int(i), 731, 3000)}
	}
	hit := selection.Start + msFrames(100)
	for i, frame := range sample {
		target[hit+int64(i)] = frame
	}
	value := mixSource(t, "late signal", target)
	needle := mixSource(t, "late signal reference", sample)
	for _, operation := range []string{"analyze", "measure", "search"} {
		t.Run(operation, func(t *testing.T) {
			limit := selection.End - selection.Start + mix.WorkingRate
			if operation == "search" {
				limit += needle.Frames()
			}
			var used int64
			budget := mix.ReadOptions{BeforeDecode: func(frames int64) error {
				used += frames
				if used > limit {
					return fmt.Errorf("decode budget exceeded: %d > %d native frames", used, limit)
				}
				return nil
			}}
			switch operation {
			case "analyze":
				result, err := mix.Analyze(value, &selection, budget)
				if err != nil {
					t.Fatalf("Analyze late range: %v", err)
				}
				if result.FrameInterval != selection || !finite(result.RMS) || result.RMS <= 0 {
					t.Errorf("late range analysis gave %+v", result)
				}
			case "measure":
				got, err := mix.Measure(value, []mix.FrameInterval{selection}, mix.WorkOptions{ReadOptions: budget})
				if err != nil {
					t.Fatalf("Measure late range: %v", err)
				}
				if len(got) != 1 {
					t.Fatalf("Measure late range got %d reports, want one", len(got))
				}
				checkReport(t, got[0], target[selection.Start:selection.End], selection)
			case "search":
				got, err := mix.SearchSound(value, needle, &selection, budget)
				if err != nil {
					t.Fatalf("SearchSound late range: %v", err)
				}
				if len(got) == 0 || got[0].Start != hit || got[0].End != hit+needle.Frames() {
					t.Errorf("late range search gave %+v, want hit at %d", got, hit)
				}
			}
			if used < selection.End-selection.Start || used > limit {
				t.Errorf("%s decoded %d source frames, want %d through %d", operation, used, selection.End-selection.Start, limit)
			}
		})
	}
}

func Test_MIX_035_ShortSamplesJoinPeaksWithinOneMillisecond(t *testing.T) {
	const length, lag, hit = 48, 32, 500
	template := make([]mix.Frame, length)
	for i := range 9 {
		s := searchNoise(i, 73468)
		template[4+i][1] = s
		template[4+lag+i][1] = s
	}
	target := make([]mix.Frame, 1500)
	copy(target[hit:], template)
	if score := centeredScore(template, target[hit+lag:hit+lag+length], 1); score < 0.35 {
		t.Fatalf("fixture shoulder scores %g, need an above-threshold peak", score)
	}
	haystack := mixSource(t, "short ringing hit", target)
	needle := mixSource(t, "short ringing template", template)
	matches, err := mix.SearchSound(haystack, needle, nil, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("SearchSound short template: %v", err)
	}
	if len(matches) != 1 || matches[0].FrameInterval != (mix.FrameInterval{Start: hit, End: hit + length}) {
		t.Errorf("short search got %+v, want just the hit at frame %d", matches, hit)
	}
}
