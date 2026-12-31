package project

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

var ErrWireQuoteType = errors.New("wire quote export requires a casting audition or pronunciation test")

func (v *Inspection) ExportCompiledScene(id, path string) ([]RequestSummary, error) {
	requests, err := v.CompileScene(id, CompileOptions{IncludeAudio: true})
	if err != nil {
		return nil, err
	}
	return RequestSummaries(requests), writeCompileExport(v.Identity, path, requests)
}

func (v *Inspection) ExportWire(selector, path string) ([]RequestSummary, error) {
	options := CompileOptions{IncludeAudio: true}
	var requests []CompiledRequest
	if strings.HasPrefix(selector, RecordingQuotePrefix) {
		request, err := v.compileWireQuote(selector, options)
		if err != nil {
			return nil, err
		}
		requests = []CompiledRequest{request}
	} else {
		var err error
		requests, err = v.CompileScene(strings.TrimPrefix(selector, ScenePrefix), options)
		if err != nil {
			return nil, err
		}
	}
	jobs := make([]wireJob, 0, len(requests))
	for _, request := range requests {
		job, err := encodeWireJob(request)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return RequestSummaries(requests), writeCompileExport(v.Identity, path, jobs)
}

func (v *Inspection) compileWireQuote(id string, options CompileOptions) (CompiledRequest, error) {
	quote, err := v.tx.recordingQuote(id, v.Project)
	if err != nil {
		return CompiledRequest{}, err
	}
	frozen := quote.AuditionRequest()
	if frozen == nil {
		return CompiledRequest{}, sceneProblem(ErrWireQuoteType, id, "ordinary recording quotes use the scene wire export")
	}
	request := *frozen
	request.References = slices.Clone(frozen.References)
	for i, pinned := range frozen.References {
		// Keep the frozen prompt and digest, while requiring permission for the
		// exact WAV that would enter this new provider envelope.
		ref, err := v.compileReference(pinned.Voice, pinned.Slot, options)
		if err != nil {
			return CompiledRequest{}, err
		}
		if ref.Digest != pinned.Digest {
			return CompiledRequest{}, sceneProblem(ErrInvalidGenerationReference, pinned.Voice, "the generation reference has changed since the quote. Prepare a new pronunciation test quote.")
		}
		request.References[i] = ref
	}
	return request, nil
}

func writeCompileExport[Job any](identity Identity, path string, jobs []Job) error {
	err := writeStagedExport(path, 0o600, func(out io.Writer) error {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			Identity
			Jobs []Job `json:"jobs"`
		}{identity, jobs})
	})
	if err != nil {
		return exportDestinationError(path, err)
	}
	return nil
}
