package playback

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
)

const (
	speechWindow = 20 * (workingRate / 1000)
	speechBreak  = 500 * (workingRate / 1000)
	duckAttack   = 120 * (workingRate / 1000)
	duckRelease  = 400 * (workingRate / 1000)
)

func checkInterval(name string, span FrameInterval) error {
	if err := checkInteger(name+" start", span.Start, 0, math.MaxInt64-1); err != nil {
		return err
	}
	return checkInteger(name+" end", span.End, span.Start+1, math.MaxInt64)
}

func appendInterval(spans []FrameInterval, interval FrameInterval, gap int64) []FrameInterval {
	if n := len(spans); n != 0 && interval.Start-spans[n-1].End <= gap {
		spans[n-1].End = max(spans[n-1].End, interval.End)
		return spans
	}
	return append(spans, interval)
}

// mergeIntervals takes ownership of intervals.
func mergeIntervals(intervals []FrameInterval, gap int64) []FrameInterval {
	slices.SortFunc(intervals, func(a, b FrameInterval) int { return cmp.Compare(a.Start, b.Start) })
	merged := intervals[:0]
	for _, interval := range intervals {
		merged = appendInterval(merged, interval, gap)
	}
	return merged
}

func SpeechIntervals(dialogue Value, options ReadOptions) ([]FrameInterval, error) {
	if !dialogue.valid() {
		return nil, invalidValue("dialogue")
	}
	selected := frameRange{0, dialogue.frames}
	session, err := dialogue.prepareRead(selected, options, 1)
	if err != nil {
		return nil, err
	}
	defer session.close()
	reader := dialogue.openSamples(session, selected)

	threshold := 32768 * math.Pow(10, -50.0/20)
	var spans []FrameInterval
	for start := int64(0); start < dialogue.frames; {
		if err := options.check(); err != nil {
			return nil, err
		}
		end := start + min(speechWindow, dialogue.frames-start)
		var energy stereoSample
		for range end - start {
			frame, err := reader.next()
			if err != nil {
				return nil, err
			}
			for ch, sample := range frame {
				energy[ch] += sample * sample
			}
		}
		if max(energy[0], energy[1]) >= threshold*threshold*float64(end-start) {
			spans = appendInterval(spans, FrameInterval{start, end}, speechBreak-1)
			session.extra = 32 * int64(cap(spans))
			if err := session.checkMemory(0); err != nil {
				return nil, err
			}
		}
		start = end
	}
	return spans, options.check()
}

func (v Value) duck(start int64, duck Ducking) (Value, error) {
	if err := checkNumber("ducking gain", duck.GainDB, -math.MaxFloat64, 0); err != nil {
		return Value{}, err
	}
	for i, interval := range duck.Speech {
		if err := checkInterval("speech", interval); err != nil {
			return Value{}, fmt.Errorf("speech interval %d: %w", i+1, err)
		}
	}
	if duck.GainDB == 0 || len(duck.Speech) == 0 {
		return v, nil
	}
	ranges := mergeIntervals(slices.Clone(duck.Speech), speechBreak-1)
	target := newDecibelGain(duck.GainDB).multiplier
	recipe := recipeFor("duck")
	recipe.input(v)
	recipe.integer(start)
	recipe.number(duck.GainDB)
	for _, span := range ranges {
		recipe.integer(span.Start)
		recipe.integer(span.End)
	}
	return recipe.value(pointShape{dryShape{v}, func(at int64, sample stereoSample) stereoSample {
		return scaleStereo(sample, duckLevel(start+at, ranges, target))
	}}, v.frames), nil
}

func duckLevel(at int64, spans []FrameInterval, target float64) float64 {
	index := sort.Search(len(spans), func(i int) bool { return spans[i].End > at })
	var amount float64
	if index != 0 {
		elapsed := at - spans[index-1].End
		if elapsed < duckRelease {
			amount = 1 - float64(elapsed)/duckRelease
		}
	}
	if index < len(spans) {
		onset := spans[index].Start
		if at >= onset {
			return target
		}
		if first := max(0, onset-duckAttack); at > first {
			amount = max(amount, float64(at-first)/float64(onset-first))
		}
	}
	return 1 - amount + target*amount
}
