package evals

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/mix"
)

const (
	minuteWorkingFrames = 60 * mix.WorkingRate
	hourWorkingFrames   = 60 * minuteWorkingFrames
)

func quietHour(t *testing.T) mix.Value {
	t.Helper()
	// Keep this fixture sparse and well below the peak ceiling after gain.
	// The late stereo signal ensures that stopping early cannot give a report.
	frames := make([]mix.Frame, msFrames(2000))
	for i := range frames {
		left := sineFrame(i, 1000, 600)
		frames[i] = mix.Frame{left, left / 2}
	}
	signal := mixSource(t, "quiet outro", frames)
	value, err := mix.Concat([]mix.JoinPart{
		{Value: mixSilence(t, hourWorkingFrames-signal.Frames())},
		{Value: signal},
	})
	if err != nil {
		t.Fatalf("Concat: %v", err)
	}
	return value
}

func Test_MIX_032_MeasureAndMasterStreamOneHour(t *testing.T) {
	for _, operation := range []string{"measure", "master"} {
		t.Run(operation, func(t *testing.T) {
			value := quietHour(t)
			var previous, furthest, longestGap int64
			var milestones int
			options := mix.WorkOptions{
				Progress: func(completed, total int64) {
					if completed < 0 || completed > total {
						t.Errorf("invalid progress %d/%d", completed, total)
					}
					if total != hourWorkingFrames {
						return
					}
					if completed < previous {
						previous = 0
					}
					longestGap = max(longestGap, completed-previous)
					if completed > furthest {
						milestones++
						furthest = completed
					}
					previous = completed
				},
			}
			stopMemory := sampleHeap()
			defer stopMemory()
			var report mix.Measurements
			switch operation {
			case "measure":
				reports, err := mix.Measure(value, nil, options)
				if err != nil {
					t.Fatalf("Measure one hour: %v", err)
				}
				if len(reports) != 1 {
					t.Fatalf("Measure one hour returned %d reports, want one", len(reports))
				}
				report = reports[0]
			case "master":
				result, measured, err := mix.Master(value, -30, -3, options)
				if err != nil {
					t.Fatalf("Master one hour: %v", err)
				}
				if result.Frames() != hourWorkingFrames {
					t.Fatalf("Master returned %d frames, want %d", result.Frames(), hourWorkingFrames)
				}
				left := read(t, result, hourWorkingFrames-msFrames(10), hourWorkingFrames, mix.ReadOptions{})
				if left[12][0] == 0 {
					t.Errorf("reading the mastered value missed the quiet signal at the end")
				}
				report = measured
				runtime.KeepAlive(result)
			}
			if report.IntegratedLUFS == nil || !finite(*report.IntegratedLUFS) || report.SamplePeak <= 0 {
				t.Errorf("%s returned an incomplete measurement of the quiet outro: %+v", operation, report)
			}
			longestGap = max(longestGap, hourWorkingFrames-furthest)
			if milestones < 60 || longestGap > minuteWorkingFrames {
				t.Errorf("%s reported %d advancing updates with a maximum gap of %.3f minutes, want at least one per minute", operation, milestones, float64(longestGap)/minuteWorkingFrames)
			}
			if peak := stopMemory(); peak >= 128<<20 {
				t.Errorf("%s used %.1f MiB of working Go heap, want less than 128 MiB", operation, float64(peak)/(1<<20))
			}
		})
	}
}

func sampleHeap() func() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	baseline := stats.HeapAlloc
	done, result := make(chan struct{}), make(chan uint64, 1)
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		var sample runtime.MemStats
		peak := baseline
		for {
			select {
			case <-ticker.C:
				runtime.ReadMemStats(&sample)
				peak = max(peak, sample.HeapAlloc)
			case <-done:
				runtime.ReadMemStats(&sample)
				result <- max(peak, sample.HeapAlloc) - baseline
				return
			}
		}
	}()
	var stopped bool
	var peak uint64
	return func() uint64 {
		if !stopped {
			close(done)
			peak = <-result
			stopped = true
		}
		return peak
	}
}

func Test_MIX_032_MeasureAndMasterCancelDuringWork(t *testing.T) {
	for _, operation := range []string{"measure", "master"} {
		t.Run(operation, func(t *testing.T) {
			value := quietHour(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var canceled time.Time
			options := mix.WorkOptions{
				Progress: func(completed, total int64) {
					if canceled.IsZero() && completed > 0 && completed < total {
						canceled = time.Now()
						cancel()
					}
				},
			}
			options.Context = ctx
			var err error
			switch operation {
			case "measure":
				_, err = mix.Measure(value, nil, options)
			case "master":
				_, _, err = mix.Master(value, -30, -3, options)
			}
			if canceled.IsZero() {
				t.Errorf("%s never reported in-flight progress, returned %v", operation, err)
			} else if elapsed := time.Since(canceled); elapsed > time.Second {
				t.Errorf("%s stopped %s after cancellation, want at most one second", operation, elapsed)
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s returned %v, want context.Canceled", operation, err)
			}
		})
	}
}
