package entry

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

const takeRef = "take:performance"

func (p *project) mediaPath(digest string) string {
	return filepath.Join(filepath.Dir(p.marker), digest+".wav")
}

// Caller-supplied paths may be links. Stored media must be a regular file
// at the digest path, including when reusing an interrupted import.
func openStored(path string) (*os.File, error) {
	entry, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(entry, opened) {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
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
		conflict := &diagnostic{"MEDIA_CONFLICT", "Check the existing .cue/" + info.Digest + ".wav and move the conflicting entry aside before retrying."}
		stored, err := openStored(dest)
		if err != nil {
			return nil, conflict
		}
		defer stored.Close()
		source, err := input.Stat()
		if err != nil {
			return nil, failed
		}
		target, err := stored.Stat()
		if err != nil || os.SameFile(source, target) {
			return nil, conflict
		}
		existing, problem := inspect(stored)
		if problem != nil || existing.Digest != info.Digest {
			return nil, conflict
		}
	}
	updated := *p
	updated.Take = info
	updated.Revision = rand.Text()
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return struct {
		*wave.Info
		Project  string `json:"project"`
		Revision string `json:"revision"`
		Ref      string `json:"ref"`
		Origin   string `json:"origin"`
	}{info, p.ID, updated.Revision, takeRef, "external"}, nil
}

func (p *project) page(start, limit int64) []string {
	w := p.Take
	return []string{"review", takeRef, strconv.FormatInt(start, 10), strconv.FormatInt(min(start+10*w.Rate, limit), 10), "--out", "PATH"}
}

func (p *project) reviewGuidance(result map[string]any) {
	result["ref"], result["sha256"] = takeRef, p.Take.Digest
	result["stage"], result["coverage"] = "review", "unknown"
	result["sample_rate_hz"], result["frames"] = p.Take.Rate, p.Take.Frames
	result["guidance"] = "Replace PATH with a new WAV filename. Listen to the raw take and compare with cue show scene. Ranges use source frames, end exclusive. Retrieval gives no listening credit."
	result["next_args"] = p.page(0, p.Take.Frames)
	p.resume(result)
	if p.Issue != nil {
		result["issue_id"] = p.Issue.ID
		var ids []string
		for _, o := range p.currentOptions() {
			ids = append(ids, o.ID)
		}
		if len(ids) > 0 {
			result["proposal_ids"] = ids
			result["guidance"] = proposeHelp + " Choose with cue apply ID --reason TEXT under the current policy. See cue repair --help."
		}
		result["issue_args"] = "cue show issue"
	} else if result["coverage"] == "complete" {
		result["guidance"] = result["guidance"].(string) + " " + issueHelp
	}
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
	corrupt := &diagnostic{"DAMAGED_TAKE", "Restore the original WAV as a regular file at .cue/" + w.Digest + ".wav."}
	f, err := openStored(p.mediaPath(w.Digest))
	if err != nil {
		return nil, corrupt
	}
	defer f.Close()
	actual, problem := inspect(f)
	if problem != nil || actual.Digest != w.Digest || actual.Frames != w.Frames || actual.Rate != w.Rate || actual.Channels != w.Channels {
		return nil, corrupt
	}
	if problem := writeExcerpt(actual, f, path, start, end); problem != nil {
		return nil, problem
	}
	result := map[string]any{"project": p.ID, "revision": p.Revision, "stage": "raw", "ref": takeRef, "sha256": w.Digest,
		"label": fmt.Sprintf("%s • raw performance [%d, %d)", p.Scene.ID, start, end), "start_frame": start, "end_frame": end, "sample_rate_hz": w.Rate, "path": path}
	result["note_args"] = []string{"review", takeRef, "--heard", first, last, "--note", "NOTE", "--revision", p.Revision}
	result["guidance"] = "Listen to the WAV first. Only then replace NOTE with what you heard over those frames. Use cue next to find uncovered audio."
	if end < w.Frames {
		result["next_args"] = p.page(end, w.Frames)
	}
	return result, nil
}

func writeExcerpt(w *wave.Info, input io.ReaderAt, path string, start, end int64) *diagnostic {
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return &diagnostic{"OUTPUT_EXISTS", "Choose an unused WAV filename."}
	}
	failed := &diagnostic{"EXPORT_FAILED", "Check destination permissions and available space."}
	if err != nil {
		return failed
	}
	err = w.WriteExcerpt(input, output, start, end)
	if output.Close() != nil || err != nil {
		os.Remove(path)
		return failed
	}
	return nil
}
