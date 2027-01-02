package playback

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
)

type masterShape struct {
	dryShape
	gain  float64
	spool *masterSpool
}

func (s *masterShape) scan(session *readSession, selected frameRange) (int64, error) {
	memory := readerOverhead + 4*min(blockFrames, selected.length())
	if s.spool == nil {
		input, err := s.dryShape.scan(session, selected)
		return memory + input, err
	}
	// Materialized samples still depend on the original recipe's digests.
	// Verify those sources before reading, without reserving native decoding.
	wasVerifying := session.verifyOnly
	session.verifyOnly = true
	defer func() { session.verifyOnly = wasVerifying }()
	_, err := s.dryShape.scan(session, selected)
	return memory + readerOverhead + 4*min(blockFrames, selected.length()), err
}

func (s *masterShape) open(session *readSession, selected frameRange) sampleReader {
	var input frameReader
	if s.spool == nil {
		input = &gainFrames{s.input.openPreview(session, selected), s.gain}
	} else {
		input = &pcmReader{
			input:    io.NewSectionReader(s.spool.file, 4*selected.start, 4*selected.length()),
			channels: 2,
			options:  session.options,
		}
	}
	return &masterReader{input: input, remaining: selected.length(), spool: s.spool}
}

type gainFrames struct {
	input frameReader
	gain  float64
}

func (r *gainFrames) readFrames(dst []Frame) error {
	if err := r.input.readFrames(dst); err != nil {
		return err
	}
	for i, frame := range dst {
		dst[i] = Frame{quantizePCM16(float64(frame[0]) * r.gain), quantizePCM16(float64(frame[1]) * r.gain)}
	}
	return nil
}

type masterReader struct {
	input     frameReader
	remaining int64
	buffer    []Frame
	pending   []Frame
	spool     *masterSpool
}

func (r *masterReader) next() (stereoSample, error) {
	if len(r.pending) == 0 {
		if r.buffer == nil {
			r.buffer = make([]Frame, min(blockFrames, r.remaining))
		}
		r.pending = r.buffer[:min(int64(len(r.buffer)), r.remaining)]
		err := r.input.readFrames(r.pending)
		runtime.KeepAlive(r.spool)
		if err != nil {
			return stereoSample{}, err
		}
		r.remaining -= int64(len(r.pending))
	}
	frame := r.pending[0]
	r.pending = r.pending[1:]
	return stereoSample{float64(frame[0]), float64(frame[1])}, nil
}

// The limiter has state across frames. A private spool preserves its exact
// output for random reads while keeping memory independent of program length.
type masterSpool struct {
	file    *os.File
	linked  bool
	cleanup runtime.Cleanup
}

func (w *masterWork) rewindSpool() error {
	if w.spool != nil {
		_, err := w.spool.file.Seek(0, io.SeekStart)
		return err
	}
	if w.value.frames > math.MaxInt64/4 {
		return fmt.Errorf("%w: mastered PCM size exceeds %d bytes", ErrInvalidRange, int64(math.MaxInt64))
	}
	file, err := os.CreateTemp("", "cue-mix-master-*.pcm")
	if err != nil {
		return err
	}
	spool := &masterSpool{file: file}
	// Prefer an unnamed file whose storage is released even if the process
	// exits abruptly. A cleanup handles platforms that cannot unlink it yet.
	if err := os.Remove(file.Name()); err != nil {
		spool.linked = true
		spool.cleanup = runtime.AddCleanup(spool, closeMasterFile, file)
	}
	w.spool = spool
	return nil
}

func (w *masterWork) closeSpool() {
	if w.spool != nil {
		if w.spool.linked {
			w.spool.cleanup.Stop()
			closeMasterFile(w.spool.file)
		} else {
			w.spool.file.Close()
		}
	}
}

func closeMasterFile(file *os.File) {
	file.Close()
	os.Remove(file.Name())
}

func (s *masterSpool) write(frames []Frame, data []byte) error {
	for i, frame := range frames {
		binary.LittleEndian.PutUint16(data[4*i:], uint16(frame[0]))
		binary.LittleEndian.PutUint16(data[4*i+2:], uint16(frame[1]))
	}
	return writeBytes(s.file, data)
}
