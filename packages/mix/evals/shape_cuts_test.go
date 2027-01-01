package evals

import (
	"errors"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func Test_MIX_018_HardCutWarningsMeasureOnlyNearbyStereo(t *testing.T) {
	const segmentFrames = 12000
	const searchFrames = mix.WorkingRate / 100
	loud := mix.Frame{8000, -8000}
	a := slices.Repeat([]mix.Frame{loud}, segmentFrames)
	b := slices.Repeat([]mix.Frame{loud}, segmentFrames)
	c := slices.Repeat([]mix.Frame{loud}, segmentFrames)
	// A closer dip in one channel is still loud. A true quiet boundary
	// appears further left, inside the 10 ms search window.
	for i := segmentFrames - 55; i < segmentFrames-30; i++ {
		a[i][0] = 0
	}
	quietStart, quietEnd := segmentFrames-240, segmentFrames-200
	clear(a[quietStart:quietEnd])
	// Put a quiet boundary on both sides of the second join.
	clear(b[segmentFrames-40:])
	clear(c[:40])
	d := slices.Repeat([]mix.Frame{loud}, segmentFrames)
	e := slices.Repeat([]mix.Frame{loud}, segmentFrames)
	joined, err := mix.Concat([]mix.JoinPart{
		{Value: shapePCM(t, "first loud cut", a)},
		{Value: shapePCM(t, "quiet on exit", b)},
		{Value: shapePCM(t, "quiet on entry", c)},
		{Value: shapePCM(t, "no quieter place", d)},
		{Value: shapePCM(t, "crossfaded edit", e), Overlap: 200},
	})
	joined = shapeResult(t, joined, err)
	var decoded int64
	warnings, err := joined.CutWarnings(mix.ReadOptions{BeforeDecode: func(frames int64) error {
		decoded += frames
		if decoded > 3*(2*searchFrames+128) {
			return errors.New("cut analysis decoded away from the hard cuts")
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if decoded == 0 {
		t.Error("cut analysis spent no decode budget")
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %+v, want two loud hard cuts", warnings)
	}
	first, last := warnings[0], warnings[1]
	if first.Frame != segmentFrames || last.Frame != 3*segmentFrames {
		t.Errorf("warning frames = %d, %d, want %d, %d", first.Frame, last.Frame, segmentFrames, 3*segmentFrames)
	}
	if first.SuggestedFrame == nil {
		t.Error("loud cut did not suggest the nearby stereo quiet boundary")
	} else if *first.SuggestedFrame < int64(quietStart) || *first.SuggestedFrame >= int64(quietEnd) {
		t.Errorf("suggested boundary = %d, want stereo quiet [%d,%d) within 10 ms", *first.SuggestedFrame, quietStart, quietEnd)
	}
	if last.SuggestedFrame != nil {
		t.Errorf("suggested frame %d even though the boundary has no quieter alternative", *last.SuggestedFrame)
	}
	assertFrames(t, read(t, joined, segmentFrames-1, segmentFrames+1, mix.ReadOptions{}), []mix.Frame{loud, loud}, segmentFrames-1)
}
