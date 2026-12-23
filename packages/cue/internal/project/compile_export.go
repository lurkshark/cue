package project

import (
	"encoding/json"
	"io"
)

func (v *Inspection) ExportCompiledScene(id, path string) ([]RequestSummary, error) {
	requests, err := v.CompileScene(id, CompileOptions{IncludeAudio: true})
	if err != nil {
		return nil, err
	}
	err = writeStagedExport(path, 0o600, func(out io.Writer) error {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			Identity
			Jobs []CompiledRequest `json:"jobs"`
		}{v.Identity, requests})
	})
	if err != nil {
		return nil, exportDestinationError(path, err)
	}
	return RequestSummaries(requests), nil
}
