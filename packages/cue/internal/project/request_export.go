package project

import (
	"errors"
	"io"
)

const RequestPrefix = "request:"

var ErrRequestMissing = errors.New("the recording request is not in the current project")

func (v *Inspection) exportRequest(result ExportResult, ref, digest, path string) (ExportResult, error) {
	missing := func() error {
		return sceneProblem(ErrRequestMissing, ref, "use production.compile on a committed scene to read its current digest")
	}
	if !validMediaDigest(digest) {
		return ExportResult{}, missing()
	}
	strategy, err := v.compileStrategy()
	if errors.Is(err, ErrBriefMissing) {
		return ExportResult{}, missing()
	}
	if err != nil {
		return ExportResult{}, err
	}
	entries, err := v.pronunciations()
	if err != nil {
		return ExportResult{}, err
	}
	readings := compileReadings(entries)
	scenes, err := v.Scenes()
	if err != nil {
		return ExportResult{}, err
	}
	options := CompileOptions{references: make(map[string]bool)}
	for _, scene := range scenes {
		if scene.Draft {
			continue
		}
		compiled, err := v.sceneRequests(scene.Scene, strategy, readings, options, nil)
		if err != nil {
			return ExportResult{}, err
		}
		for _, request := range compiled {
			if request.RequestDigest != digest {
				continue
			}
			if len(request.blockers) != 0 {
				return ExportResult{}, request.blockers[0].err
			}
			for i, pinned := range request.References {
				reference, err := v.compileReference(pinned.Voice, pinned.Slot, CompileOptions{IncludeAudio: true})
				if err != nil {
					return ExportResult{}, err
				}
				if reference.Digest != pinned.Digest {
					return ExportResult{}, missing()
				}
				request.References[i] = reference
			}
			wire, err := encodeWireJob(request)
			if err != nil {
				return ExportResult{}, err
			}
			return result.writeMode(path, "json", ref, "", 0o600, func(out io.Writer) error {
				_, err := out.Write(wire.Body)
				return err
			})
		}
	}
	return ExportResult{}, missing()
}
