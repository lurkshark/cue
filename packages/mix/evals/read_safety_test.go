package evals

import (
	"context"
	"errors"
	"io"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/mix"
)

// Resolve new option fields at runtime so the evals also build on the baseline.
func withAudioReadOption[T any](t *testing.T, options T, name string, value any) T {
	t.Helper()
	field := reflect.ValueOf(&options).Elem().FieldByName(name)
	option := reflect.ValueOf(value)
	if !field.CanSet() || !option.Type().AssignableTo(field.Type()) {
		t.Errorf("%T must expose a settable %s field accepting %T", options, name, value)
		return options
	}
	field.Set(option)
	return options
}

func Test_MIX_038_CanceledContextReachesEachAudioRead(t *testing.T) {
	audio := byteSource("take", wave(mix.WorkingRate, 2, waveform(mix.WorkingRate)))
	_, value := open(t, audio, mix.OpenOptions{})
	sample := mixSource(t, "sample", waveform(32))
	joined, err := mix.Concat([]mix.JoinPart{{Value: value}, {Value: sample}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	options := withAudioReadOption(t, mix.ReadOptions{}, "Context", ctx)
	work := mix.WorkOptions{ReadOptions: options}
	dst := make([]mix.Frame, 16)

	for _, operation := range []struct {
		name string
		run  func(*testing.T) error
	}{
		{"OpenWithPeaks", func(t *testing.T) error {
			openOptions := withAudioReadOption(t, mix.OpenOptions{Peaks: true}, "Context", ctx)
			_, _, err := mix.Open(audio, openOptions)
			return err
		}},
		{"Check", func(*testing.T) error {
			_, err := mix.Check(audio, options)
			return err
		}},
		{"Read", func(*testing.T) error {
			return value.Read(0, dst, options)
		}},
		{"ReadWithClipping", func(*testing.T) error {
			return value.ReadWithClipping(0, dst, options, func(mix.ClippedSample) {})
		}},
		{"ReadMix", func(*testing.T) error {
			_, err := mix.ReadMix(value, 0, dst, options, nil)
			return err
		}},
		{"CutWarnings", func(*testing.T) error {
			_, err := joined.CutWarnings(options)
			return err
		}},
		{"Stems", func(t *testing.T) error {
			stemOptions := withAudioReadOption(t, mix.StemOptions{BaseGroup: "dialogue"}, "ReadOptions", options)
			_, err := mix.Stems(value, []mix.StemGroup{{Name: "dialogue"}}, stemOptions)
			return err
		}},
		{"WriteWAV", func(*testing.T) error {
			return mix.WriteWAV(io.Discard, value, options)
		}},
		{"WriteListeningWAV", func(*testing.T) error {
			_, err := mix.WriteListeningWAV(io.Discard, value, options)
			return err
		}},
		{"Analyze", func(*testing.T) error {
			_, err := mix.Analyze(value, nil, options)
			return err
		}},
		{"SearchSound", func(*testing.T) error {
			_, err := mix.SearchSound(value, sample, nil, options)
			return err
		}},
		{"SpeechIntervals", func(*testing.T) error {
			_, err := mix.SpeechIntervals(value, options)
			return err
		}},
		{"Measure", func(*testing.T) error {
			_, err := mix.Measure(value, nil, work)
			return err
		}},
		{"Master", func(*testing.T) error {
			_, _, err := mix.Master(value, -25, -3, work)
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			start := time.Now()
			err := operation.run(t)
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("returned after %s with an already canceled context", elapsed)
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("returned %v, want context.Canceled", err)
			}
		})
	}
}

type audioWriteFunc func([]byte) (int, error)

func (f audioWriteFunc) Write(data []byte) (int, error) { return f(data) }

func Test_MIX_038_CancelWhileWritingGeneratedSilence(t *testing.T) {
	value := mixSilence(t, 10*mix.WorkingRate)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var canceled time.Time
	writer := audioWriteFunc(func(data []byte) (int, error) {
		if canceled.IsZero() {
			canceled = time.Now()
			cancel()
		}
		return len(data), nil
	})
	options := withAudioReadOption(t, mix.ReadOptions{}, "Context", ctx)
	err := mix.WriteWAV(writer, value, options)
	assertAudioCanceled(t, canceled, err)
}

func Test_MIX_038_CancelWhileReadingRepeatedMaterial(t *testing.T) {
	source := mixSource(t, "effect", slices.Repeat([]mix.Frame{{25000, -23000}}, 1024))
	value := combine(t, source, mix.PlacedSound{Value: source})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var canceled time.Time
	options := withAudioReadOption(t, mix.ReadOptions{}, "Context", ctx)
	_, err := mix.ReadMix(value, 0, make([]mix.Frame, value.Frames()), options, func(mix.ClippedSample) {
		if canceled.IsZero() {
			canceled = time.Now()
			cancel()
		}
	})
	assertAudioCanceled(t, canceled, err)
}

type observingAudioReader struct {
	mix.SourceReader
	afterRead func(int64)
}

func (r observingAudioReader) ReadAt(data []byte, offset int64) (int, error) {
	n, err := r.SourceReader.ReadAt(data, offset)
	if n > 0 {
		r.afterRead(offset)
	}
	return n, err
}

func observingAudioSource(source mix.Source, afterRead func(int64)) mix.Source {
	open := source.Open
	source.Open = func() (mix.SourceReader, int64, error) {
		reader, size, err := open()
		if err != nil {
			return nil, 0, err
		}
		return observingAudioReader{reader, afterRead}, size, nil
	}
	return source
}

func Test_MIX_038_CancelAnalysisAndSearchDuringDecode(t *testing.T) {
	for _, operation := range []string{"Analyze", "SearchSound"} {
		t.Run(operation, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var canceled time.Time
			var decoding bool
			source := byteSource("target", wave(mix.WorkingRate, 2, waveform(4096)))
			_, target := open(t, observingAudioSource(source, func(offset int64) {
				const pcmStart = 44 // Byte offset of the data written by wave.
				if decoding && offset >= pcmStart && canceled.IsZero() {
					canceled = time.Now()
					cancel()
				}
			}), mix.OpenOptions{})
			options := withAudioReadOption(t, mix.ReadOptions{
				BeforeDecode: func(int64) error {
					decoding = true
					return nil
				},
			}, "Context", ctx)
			var err error
			switch operation {
			case "Analyze":
				_, err = mix.Analyze(target, nil, options)
			case "SearchSound":
				sample := mixSource(t, "sample", waveform(256))
				_, err = mix.SearchSound(target, sample, nil, options)
			}
			assertAudioCanceled(t, canceled, err)
		})
	}
}

func assertAudioCanceled(t *testing.T, canceled time.Time, err error) {
	t.Helper()
	if canceled.IsZero() {
		t.Fatalf("operation returned %v before the fixture could cancel it", err)
	}
	if elapsed := time.Since(canceled); elapsed > time.Second {
		t.Errorf("returned after %s, want at most one second after cancellation", elapsed)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("returned %v, want context.Canceled", err)
	}
}

const repeatedMixFrames = 3072

func repeatedMix(t *testing.T, value mix.Value) mix.Value {
	t.Helper()
	for range 12 {
		value = combine(t, value, mix.PlacedSound{Value: value})
	}
	return value
}

func Test_MIX_008_RepeatedSourceReadKeepsWorkingMemoryBounded(t *testing.T) {
	frames := slices.Repeat([]mix.Frame{{1, -1}}, repeatedMixFrames)
	source := byteSource("repeated effect", wave(mix.WorkingRate, 2, frames))
	var decoding bool
	var reads int
	var stats runtime.MemStats
	var peak uint64
	_, value := open(t, observingAudioSource(source, func(int64) {
		if !decoding {
			return
		}
		reads++
		if reads%64 == 0 {
			runtime.ReadMemStats(&stats)
			peak = max(peak, stats.HeapAlloc)
		}
	}), mix.OpenOptions{})
	value = repeatedMix(t, value)
	dst := make([]mix.Frame, value.Frames())
	runtime.GC()
	runtime.ReadMemStats(&stats)
	baseline := stats.HeapAlloc
	peak = baseline

	err := value.Read(0, dst, mix.ReadOptions{BeforeDecode: func(int64) error {
		decoding = true
		return nil
	}})
	if err != nil && !errors.Is(err, mix.ErrTooComplex) {
		t.Fatalf("Read = %v, want the rendered samples or mix.ErrTooComplex", err)
	}
	if memory := peak - baseline; memory >= 64<<20 {
		t.Errorf("reading held at least %.2f MiB of heap over baseline, want under 64 MiB", float64(memory)/(1<<20))
	}
	if err == nil {
		assertFrames(t, dst, slices.Repeat([]mix.Frame{{4096, -4096}}, len(dst)), 0)
	}
}

func Test_MIX_039_ComplexRangeRefusesBeforeReturningSamples(t *testing.T) {
	tail := mixSource(t, "repeated tail", slices.Repeat([]mix.Frame{{1, -1}}, repeatedMixFrames))
	tail = repeatedMix(t, tail)
	head := mixSource(t, "independent opening", []mix.Frame{{123, -321}})
	value := combine(t, head, mix.PlacedSound{Value: tail, Start: 1})
	got := read(t, value, 0, 1, mix.ReadOptions{})
	assertFrames(t, got, []mix.Frame{{123, -321}}, 0)

	want := slices.Repeat([]mix.Frame{{23, -47}}, repeatedMixFrames)
	dst := slices.Clone(want)
	start := time.Now()
	err := value.Read(1, dst, mix.ReadOptions{})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("complex read returned after %s, want at most one second", elapsed)
	}
	if !errors.Is(err, mix.ErrTooComplex) {
		t.Errorf("Read = %v, want mix.ErrTooComplex", err)
	}
	assertFrames(t, dst, want, 1)
}
