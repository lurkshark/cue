package evals

import (
	"errors"
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/audio"
)

const limiterDelayFrames = 2 * loudnessRate

func Test_AUD_022_StreamMatchesCompleteProgram(t *testing.T) {
	const gainDB, gain, ceiling = 20, 10, -1
	const firstBoundary = 1001
	quiet := make([][2]float64, 4*loudnessRate+137)
	for i := range quiet {
		quiet[i] = [2]float64{float64(7+i%17) / 2000, -float64(4+i%29) / 2000}
	}
	between := slices.Clone(quiet)
	// Place a quarter-rate tone's intersample peak across the first block
	// boundary. A second burst puts a peak in the tail of the program.
	for _, boundary := range []int{firstBoundary, len(between) - 120} {
		for i := range 240 {
			sample := 0.075 * float64(min(i, 239-i, 24)) / 24
			if (i+1)%4 >= 2 {
				sample = -sample
			}
			between[boundary-120+i][1] = sample
		}
	}
	for i, frame := range between {
		for _, sample := range frame {
			if decibels(math.Abs(sample)*gain) >= ceiling {
				t.Fatalf("intersample fixture has a sample above the ceiling at frame %d", i)
			}
		}
	}
	var meter audio.LoudnessMeter
	gainedBurst := slices.Clone(between[firstBoundary-120 : firstBoundary+120])
	for i, frame := range gainedBurst {
		gainedBurst[i] = [2]float64{frame[0] * gain, frame[1] * gain}
	}
	meter.Add(gainedBurst)
	if peak := meter.Result().TruePeakDBTP; peak == nil || !(*peak > ceiling) {
		t.Fatal("intersample fixture must exceed the true peak ceiling after gain")
	}

	for _, tc := range []struct {
		name    string
		program [][2]float64
		limits  bool
	}{
		{"sample_peaks", stereoPeakProgram(), true},
		{"intersample_peaks", between, true},
		{"below_ceiling", quiet, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantReduction := limitProgram(t, tc.program, gainDB, ceiling, len(tc.program))
			if tc.limits {
				if !(wantReduction > 0) {
					t.Fatalf("batch limiter reported %g dB, want positive reduction", wantReduction)
				}
				assertPeakCeiling(t, want, ceiling)
			} else {
				if wantReduction != 0 {
					t.Fatalf("below-ceiling reduction = %g dB, want zero", wantReduction)
				}
				for i, input := range tc.program {
					if scaled := [2]float64{input[0] * gain, input[1] * gain}; want[i] != scaled {
						t.Fatalf("below-ceiling frame %d = %v, want scaled input %v", i, want[i], scaled)
					}
				}
			}
			for _, partition := range []struct {
				name  string
				sizes []int
			}{
				{"boundary_split", []int{firstBoundary, 0, 17, 4093, 227}},
				{"alternate_split", []int{13, 2048, 31, 1, 761}},
			} {
				t.Run(partition.name, func(t *testing.T) {
					assertLimiterStream(t, tc.program, want, gainDB, ceiling, wantReduction, partition.sizes)
				})
			}
		})
	}
}

func assertLimiterStream(t *testing.T, program, want [][2]float64, gainDB, ceiling, wantReduction float64, sizes []int) {
	t.Helper()
	var fed, emitted int
	stream, err := audio.NewTruePeakLimiter(gainDB, ceiling, func(block [][2]float64) error {
		if emitted+len(block) > fed {
			t.Fatalf("stream emitted %d frames after receiving %d", emitted+len(block), fed)
		}
		for _, frame := range block {
			if frame != want[emitted] {
				t.Fatalf("frame %d = %v, batch result %v", emitted, frame, want[emitted])
			}
			emitted++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	scratch := make([][2]float64, slices.Max(sizes))
	for i := 0; fed < len(program); i++ {
		count := min(sizes[i%len(sizes)], len(program)-fed)
		if fed <= limiterDelayFrames {
			count = min(count, limiterDelayFrames+1-fed)
		}
		block := scratch[:count:count]
		copy(block, program[fed:fed+count])
		fed += count
		if err := stream.Add(block); err != nil {
			t.Fatalf("after giving the stream %d frames: %v", fed, err)
		}
		for j := range block {
			block[j] = [2]float64{-0.017, 0.033}
		}
		if fed-emitted > limiterDelayFrames {
			t.Fatalf("the stream emitted %d of %d frames after Add, leaving %d frames pending", emitted, fed, fed-emitted)
		}
	}
	reduction, err := stream.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if emitted != len(want) {
		t.Errorf("after Finish the stream emitted %d frames, want %d", emitted, len(want))
	}
	if reduction != wantReduction {
		t.Errorf("stream reduction = %.17g dB, batch result %.17g dB", reduction, wantReduction)
	}
}

func Test_AUD_022_StreamRetainedStorageDoesNotGrowWithProgram(t *testing.T) {
	const warmupFrames = 4 * loudnessRate
	const additionalFrames = 24 * loudnessRate
	const allowance = 4 << 20
	var emitted int
	stream, err := audio.NewTruePeakLimiter(6, -1, func(block [][2]float64) error {
		emitted += len(block)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	block := make([][2]float64, 1000)
	for i := range block {
		block[i] = [2]float64{0.04, -0.02}
	}
	block[0][1] = 0.8
	feed := func(frames int) {
		for remaining := frames; remaining > 0; remaining -= len(block) {
			if err := stream.Add(block[:min(remaining, len(block))]); err != nil {
				t.Fatal(err)
			}
		}
	}
	feed(warmupFrames)
	// Measure live heap while the stream is open. The caller keeps one input
	// block and discards output. The extra audio alone is over 17 MiB.
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	feed(additionalFrames)
	runtime.GC()
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > before.HeapAlloc+allowance {
		t.Errorf("feeding %d more frames increased live heap by %.2f MiB (allowance %d MiB)", additionalFrames, float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), allowance>>20)
	}
	reduction, err := stream.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if emitted != warmupFrames+additionalFrames || !(reduction > 0) {
		t.Errorf("stream emitted %d of %d frames with %.6g dB reduction, want all frames and positive reduction", emitted, warmupFrames+additionalFrames, reduction)
	}
}

func Test_AUD_022_StreamStopsOnConsumerError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		blockSize int
		feedLimit int
	}{
		{"during_feed", 1000, limiterDelayFrames + 1},
		{"short_program", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := errors.New("output write failed")
			calls := 0
			stream, err := audio.NewTruePeakLimiter(6, -1, func([][2]float64) error {
				calls++
				return rejected
			})
			if err != nil {
				t.Fatal(err)
			}
			block := make([][2]float64, tc.blockSize)
			block[0] = [2]float64{0.8, -0.03}
			for fed := 0; fed < tc.feedLimit && calls == 0 && err == nil; fed += len(block) {
				err = stream.Add(block[:min(len(block), tc.feedLimit-fed)])
			}
			if err == nil && calls == 0 && tc.feedLimit < limiterDelayFrames {
				_, err = stream.Finish()
			}
			if !errors.Is(err, rejected) {
				t.Fatalf("consumer called %d times, stream returned %v, want consumer error %v", calls, err, rejected)
			}
			_ = stream.Add(block)
			_, _ = stream.Finish()
			if calls != 1 {
				t.Errorf("consumer called %d times, want no callbacks after the first failure", calls)
			}
		})
	}
}
