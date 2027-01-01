package project

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/lurkshark/cue/packages/mix"
)

var ErrTranscriptMissing = errors.New("take has no retained transcript")

type ExportResult struct {
	Identity
	Path   string `json:"path"`
	Format string `json:"format"`
	Digest string `json:"digest"`
}

func (p *Project) Export(ctx context.Context, ref, path, scene, stem string) (ExportResult, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ExportResult{}, exportDestinationError(path, err)
	}
	view, err := p.Inspect(ctx)
	if err != nil {
		return ExportResult{}, err
	}
	defer view.Close()

	result := ExportResult{Identity: view.Identity, Path: absolute}
	var body any
	switch kind, id, _ := strings.Cut(ref, ":"); {
	case kind == "request":
		return view.exportRequest(result, ref, id, path)
	case ref == briefRef:
		version, err := view.tx.briefVersion()
		if err != nil {
			return ExportResult{}, err
		}
		brief, err := view.BriefText()
		if err != nil {
			return ExportResult{}, err
		}
		return result.writeText(path, ref, "markdown", version, brief)
	case kind == "script":
		s, err := view.Scene(id)
		if err != nil {
			return ExportResult{}, err
		}
		return result.writeText(path, ref, "text", s.Revision, s.ScriptText())
	case kind == "voice":
		voice, err := view.tx.requireVoice(id)
		if err != nil {
			return ExportResult{}, err
		}
		body = voice
	case kind == "transcript":
		take, err := view.tx.requireTake(TakePrefix + id)
		if err != nil {
			return ExportResult{}, err
		}
		transcripts, err := programRun(view).TakeTranscripts(take, true)
		if err != nil {
			return ExportResult{}, err
		}
		if len(transcripts) == 0 {
			return ExportResult{}, sceneProblem(ErrTranscriptMissing, ref, "add a transcript to the take first")
		}
		body = transcripts[len(transcripts)-1]
	default:
		return p.exportAudio(view, result, ref, path, scene, stem)
	}

	return result.write(path, "json", ref, "", func(out io.Writer) error {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(body)
	})
}

func (p *Project) exportAudio(view *Inspection, result ExportResult, ref, path, scene, stem string) (ExportResult, error) {
	switch {
	case strings.HasPrefix(ref, ScenePrefix):
		id := strings.TrimPrefix(ref, ScenePrefix)
		audio, err := programRun(view).RenderSceneMix(id, true, mix.ReadOptions{})
		if err != nil {
			return ExportResult{}, err
		}
		return result.write(path, "wav", ref, "", func(out io.Writer) error {
			return mix.WriteWAV(out, audio.Value, mix.ReadOptions{})
		})
	case strings.HasPrefix(ref, TakePrefix):
		take, err := view.tx.requireTake(ref)
		if err != nil {
			return ExportResult{}, err
		}
		file, err := p.OpenTakeOriginal(take)
		return result.copy(path, take.Format, ref, take.Digest, file, err)
	case strings.HasPrefix(ref, SoundPrefix):
		sound, err := view.tx.scriptSound(ref)
		if err != nil {
			return ExportResult{}, err
		}
		file, err := p.openSoundWAV(sound)
		return result.copy(path, "wav", ref, sound.Digest, file, err)
	case strings.HasPrefix(ref, RenderPrefix):
		source, name, err := p.retainedRenderPlayback(view.tx, ref, scene, stem)
		if err != nil {
			return ExportResult{}, err
		}
		file, err := p.openStoredMedia(name)
		return result.copy(path, "wav", source.Ref, source.Digest, file, err)
	case strings.HasPrefix(ref, DeliveryPrefix):
		saved, err := view.tx.deliveryRender(ref)
		if err != nil {
			return ExportResult{}, err
		}
		file, err := p.openRenderWAV(saved.Ref, saved.Digest)
		return result.copy(path, "wav", ref, saved.Digest, file, err)
	default:
		return ExportResult{}, fmt.Errorf("%w %q", ErrDocumentRef, ref)
	}
}

func (r ExportResult) copy(path, format, ref, digest string, file io.ReadCloser, openErr error) (ExportResult, error) {
	if openErr != nil {
		return ExportResult{}, sceneProblem(ErrStaleAudio, ref, "restore the retained audio from an intact copy")
	}
	defer file.Close()
	return r.write(path, format, ref, digest, func(out io.Writer) error {
		_, err := io.Copy(out, exportSource{file, ref})
		return err
	})
}

type exportSource struct {
	io.Reader
	ref string
}

func (s exportSource) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	if err != nil && err != io.EOF {
		err = sceneProblem(ErrStaleAudio, s.ref, "the retained audio could not be read")
	}
	return n, err
}

func (r ExportResult) write(path, format, ref, digest string, write func(io.Writer) error) (ExportResult, error) {
	return r.writeMode(path, format, ref, digest, 0o644, write)
}

func (r ExportResult) writeMode(path, format, ref, digest string, mode fs.FileMode, write func(io.Writer) error) (ExportResult, error) {
	hash := sha256.New()
	r.Format = format
	err := writeStagedExport(path, mode, func(out io.Writer) error {
		if err := write(io.MultiWriter(out, hash)); err != nil {
			return err
		}
		r.Digest = fmt.Sprintf("%x", hash.Sum(nil))
		if digest != "" && r.Digest != digest {
			return sceneProblem(ErrStaleAudio, ref, "the retained audio differs from its digest")
		}
		return nil
	})
	switch {
	case errors.Is(err, ErrStaleAudio), errors.Is(err, mix.ErrMixOverload):
		return ExportResult{}, err
	case err != nil:
		return ExportResult{}, exportDestinationError(path, err)
	default:
		return r, nil
	}
}
