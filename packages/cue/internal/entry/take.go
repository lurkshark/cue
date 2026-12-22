package entry

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

const takeRef = "take:performance"

func (p *project) mediaPath(digest string) string {
	return filepath.Join(filepath.Dir(p.marker), digest+".wav")
}

func (p *project) importTake(path string) (any, *diagnostic) {
	if p.Scene == nil {
		return nil, &diagnostic{"NO_SCENE", "Use cue next to save a scene before importing a take."}
	}
	if p.Take != nil {
		return nil, &diagnostic{"TAKE_EXISTS", "Use cue next to review the saved performance."}
	}
	input, problem := openAudio(path)
	if problem != nil {
		return nil, problem
	}
	defer input.Close()
	failed := &diagnostic{"SAVE_FAILED", "Check available space and production permissions."}
	staged, err := os.CreateTemp(filepath.Dir(p.marker), ".take-*")
	if err != nil {
		return nil, failed
	}
	defer os.Remove(staged.Name())
	info, problem := inspect(io.TeeReader(input, staged))
	if staged.Close() != nil {
		return nil, failed
	}
	if problem != nil {
		return nil, problem
	}
	if info.Frames == 0 {
		return nil, &diagnostic{"INVALID_AUDIO", "Choose a recording with at least one frame."}
	}
	// Publish complete bytes before referencing them in the committed revision.
	dest := p.mediaPath(info.Digest)
	if err := os.Link(staged.Name(), dest); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return nil, failed
		}
		existing, problem := probe(dest)
		if problem != nil || existing.Digest != info.Digest {
			return nil, failed
		}
	}
	updated := *p
	updated.Take = info
	updated.Revision = rand.Text()
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return struct {
		*waveInfo
		Project  string `json:"project"`
		Revision string `json:"revision"`
		Ref      string `json:"ref"`
		Origin   string `json:"origin"`
	}{info, p.ID, updated.Revision, takeRef, "external"}, nil
}

func (w *waveInfo) page(start, limit int64) []string {
	return []string{"review", takeRef, strconv.FormatInt(start, 10), strconv.FormatInt(min(start+10*w.Rate, limit), 10), "--out", "PATH"}
}

func (p *project) reviewGuidance(result map[string]any) {
	result["ref"], result["sha256"] = takeRef, p.Take.Digest
	result["stage"], result["coverage"] = "review", "unknown"
	result["sample_rate_hz"], result["frames"] = p.Take.Rate, p.Take.Frames
	result["guidance"] = "Replace PATH with a new WAV filename. Listen to the raw take and compare with cue show scene. Ranges use source frames, end exclusive. Retrieval gives no listening credit."
	result["next_args"] = p.Take.page(0, p.Take.Frames)
	p.resume(result)
}

func (p *project) review(first, last, path string) (any, *diagnostic) {
	w := p.Take
	if w == nil {
		return nil, &diagnostic{"NO_TAKE", "Use cue next to import the recording."}
	}
	start, e1 := strconv.ParseInt(first, 10, 64)
	end, e2 := strconv.ParseInt(last, 10, 64)
	if e1 != nil || e2 != nil || start < 0 || start >= end || end > w.Frames || end-start > 10*w.Rate {
		return nil, &diagnostic{"INVALID_RANGE", "Use a nonempty range of source frames within the recording, end exclusive, up to ten seconds."}
	}
	corrupt := &diagnostic{"DAMAGED_TAKE", "Restore the original WAV under .cue using its SHA-256 filename."}
	if _, err := hex.DecodeString(w.Digest); err != nil || len(w.Digest) != 64 {
		return nil, corrupt
	}
	f, err := os.Open(p.mediaPath(w.Digest))
	if err != nil {
		return nil, corrupt
	}
	defer f.Close()
	actual, problem := inspect(f)
	if problem != nil || actual.Digest != w.Digest || actual.Frames != w.Frames || actual.Rate != w.Rate || actual.Channels != w.Channels {
		return nil, corrupt
	}
	if problem := actual.writeExcerpt(f, path, start, end); problem != nil {
		return nil, problem
	}
	result := map[string]any{"project": p.ID, "revision": p.Revision, "stage": "raw", "ref": takeRef, "sha256": w.Digest,
		"label": fmt.Sprintf("%s • raw performance [%d, %d)", p.Scene.ID, start, end), "start_frame": start, "end_frame": end, "sample_rate_hz": w.Rate, "path": path}
	result["note_args"] = []string{"review", takeRef, "--heard", first, last, "--note", "NOTE", "--revision", p.Revision}
	result["guidance"] = "Listen to the WAV first. Only then replace NOTE with what you heard over those frames. Use cue next to find uncovered audio."
	if end < w.Frames {
		result["next_args"] = w.page(end, w.Frames)
	}
	return result, nil
}

func (w *waveInfo) writeExcerpt(input io.ReaderAt, path string, start, end int64) *diagnostic {
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return &diagnostic{"OUTPUT_EXISTS", "Choose an unused WAV filename."}
	}
	failed := &diagnostic{"EXPORT_FAILED", "Check destination permissions and available space."}
	if err != nil {
		return failed
	}
	width := w.Channels * 2
	size := (end - start) * width
	header := []byte("RIFF....WAVEfmt ....................data....")
	le := binary.LittleEndian
	le.PutUint32(header[4:], uint32(36+size))
	le.PutUint32(header[16:], 16)
	le.PutUint16(header[20:], 1)
	le.PutUint16(header[22:], uint16(w.Channels))
	le.PutUint32(header[24:], uint32(w.Rate))
	le.PutUint32(header[28:], uint32(w.Rate*width))
	le.PutUint16(header[32:], uint16(width))
	le.PutUint16(header[34:], 16)
	le.PutUint32(header[40:], uint32(size))
	if _, err = output.Write(header); err == nil {
		_, err = io.CopyN(output, io.NewSectionReader(input, w.offset+start*width, size), size)
	}
	if output.Close() != nil || err != nil {
		os.Remove(path)
		return failed
	}
	return nil
}
