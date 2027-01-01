package evals

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

type mixWAVProbe struct {
	offset int64
	data   []byte
}

// probedWAV checks the streamed header and selected frames without retaining
// the caller's WAV. It accepts probes split across multiple writes.
type probedWAV struct {
	bytesWritten int64
	probes       []mixWAVProbe
	nextMemory   int64
	observe      func()
}

func (w *probedWAV) Write(p []byte) (int, error) {
	end := w.bytesWritten + int64(len(p))
	for len(w.probes) > 0 && w.probes[0].offset < end {
		probe := &w.probes[0]
		start := probe.offset - w.bytesWritten
		n := min(int64(len(probe.data)), int64(len(p))-start)
		if !bytes.Equal(p[start:start+n], probe.data[:n]) {
			return 0, fmt.Errorf("WAV bytes at %d were %v, want %v", probe.offset, p[start:start+n], probe.data[:n])
		}
		probe.offset += n
		probe.data = probe.data[n:]
		if len(probe.data) == 0 {
			w.probes = w.probes[1:]
		}
	}
	w.bytesWritten = end
	if end >= w.nextMemory {
		w.observe()
		w.nextMemory = end + (8 << 20)
	}
	return len(p), nil
}

func Test_MIX_027_StreamsOneHourWithTwoHundredSparseSounds(t *testing.T) {
	const (
		hourFrames = 60 * 60 * mix.WorkingRate
		layerCount = 200
		layerSize  = 196609 // The distinct sources total over 128 MiB of PCM.
		memoryCap  = 128 << 20
		// Allow for variation in when the collector reclaims per-block buffers.
		growthAllowance = 16 << 20
		compactFrames   = layerCount*layerSize + (layerCount-1)*mix.WorkingRate
	)
	// All three layouts use the same sounds and have at most one placed sound
	// playing at a time. First extend the mix clock with trailing silence, then
	// move that silence between the sounds while keeping the clock fixed.
	var compact, longer, wider uint64
	compactOK := t.Run("compact", func(t *testing.T) {
		compact = streamSparseMix(t, compactFrames, compactFrames, layerCount, layerSize)
	})
	longerOK := t.Run("longer with same gaps", func(t *testing.T) {
		longer = streamSparseMix(t, hourFrames, compactFrames, layerCount, layerSize)
	})
	widerOK := t.Run("one hour with wider gaps", func(t *testing.T) {
		wider = streamSparseMix(t, hourFrames, hourFrames, layerCount, layerSize)
	})
	if longerOK && longer > memoryCap {
		t.Errorf("one-hour mix with trailing silence held %.2f MiB of Go heap above the sources, want at most 128 MiB", float64(longer)/(1<<20))
	}
	if widerOK && wider > memoryCap {
		t.Errorf("one-hour mix with wider gaps held %.2f MiB of Go heap above the sources, want at most 128 MiB", float64(wider)/(1<<20))
	}
	if compactOK && longerOK && longer > compact+growthAllowance {
		t.Errorf("extending the mix with the same gaps grew peak Go heap from %.2f to %.2f MiB, want at most 16 MiB growth", float64(compact)/(1<<20), float64(longer)/(1<<20))
	}
	if longerOK && widerOK && wider > longer+growthAllowance {
		t.Errorf("widening the gaps at the same mix length grew peak Go heap from %.2f to %.2f MiB, want at most 16 MiB growth", float64(longer)/(1<<20), float64(wider)/(1<<20))
	}
}

func streamSparseMix(t *testing.T, frames, placedEnd int64, layerCount int, layerSize int64) uint64 {
	t.Helper()
	dataBytes := frames * 4
	sounds := make([]mix.PlacedSound, layerCount)
	header := wave(mix.WorkingRate, 2, nil)
	little.PutUint32(header[4:], uint32(dataBytes+36))
	little.PutUint32(header[40:], uint32(dataBytes))
	probes := []mixWAVProbe{{0, header}}
	probeFrame := func(frame int64, sample mix.Frame) {
		data := wave(mix.WorkingRate, 2, []mix.Frame{sample})[44:]
		probes = append(probes, mixWAVProbe{44 + frame*4, data})
	}
	observeSource := func() {}
	for i := range sounds {
		start := int64(i) * (placedEnd - layerSize) / int64(layerCount-1)
		first, last := mix.Frame{int16(17 + i), -71}, mix.Frame{-129, int16(170 + i)}
		front := wave(mix.WorkingRate, 2, []mix.Frame{first})
		little.PutUint32(front[4:], uint32(4*layerSize+36))
		little.PutUint32(front[40:], uint32(4*layerSize))
		end := wave(mix.WorkingRate, 2, []mix.Frame{last})[44:]
		source := mix.Source{
			Name: fmt.Sprintf("sound-%d", i),
			Open: func() (mix.SourceReader, int64, error) {
				size := 44 + 4*layerSize
				return &virtualWAV{header: front, finalFrame: end, size: size, observe: observeSource}, size, nil
			},
		}
		_, value := open(t, source, mix.OpenOptions{})
		sounds[i] = mix.PlacedSound{Value: value, Start: start}
		if i > 0 {
			probeFrame(start-1, mix.Frame{})
		}
		probeFrame(start, first)
		probeFrame(start+1, mix.Frame{})
		probeFrame(start+layerSize-1, last)
	}
	if placedEnd < frames {
		probeFrame(placedEnd, mix.Frame{})
		probeFrame(frames-1, mix.Frame{})
	}

	runtime.GC()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	baseline, peak := memory.HeapAlloc, memory.HeapAlloc
	var lock sync.Mutex
	observe := func() {
		lock.Lock()
		runtime.ReadMemStats(&memory)
		peak = max(peak, memory.HeapAlloc)
		lock.Unlock()
	}
	observeSource = observe
	base := mixSilence(t, frames)
	observe()
	value := combine(t, base, sounds...)
	observe()
	if value.Frames() != frames {
		t.Fatalf("mix has %d frames, want %d", value.Frames(), frames)
	}
	// A late audition needs only the last sound, independent of the other 199.
	options := mix.ReadOptions{BeforeDecode: func(frames int64) error {
		if frames > mix.WorkingRate+1 {
			return fmt.Errorf("late one-frame read asked to decode %d source frames", frames)
		}
		return nil
	}}
	wantLast := mix.Frame{-129, int16(169 + layerCount)}
	assertFrames(t, read(t, value, placedEnd-1, placedEnd, options), []mix.Frame{wantLast}, placedEnd-1)
	observe()
	writer := &probedWAV{probes: probes, observe: observe}
	if err := mix.WriteWAV(writer, value, mix.ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	observe()
	if writer.bytesWritten != 44+dataBytes || len(writer.probes) != 0 {
		t.Errorf("wrote %d bytes and missed %d probes, want %d bytes and all probes", writer.bytesWritten, len(writer.probes), 44+dataBytes)
	}
	runtime.KeepAlive(value)
	return peak - baseline
}
