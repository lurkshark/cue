package command

import (
	"errors"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const syncUsage = "cue sync"

type syncCommandResult struct {
	project.Identity
	Parts []syncPartResult `json:"parts"`
	Error *diagnostic      `json:"error,omitempty"`
}

type syncPartResult struct {
	ID      string      `json:"id"`
	Attempt string      `json:"attempt"`
	Take    string      `json:"take,omitempty"`
	Error   *diagnostic `json:"error,omitempty"`
}

func syncCommand(root string, args []string) (any, *diagnostic) {
	if len(args) != 0 {
		return nil, usage("Use " + syncUsage + ".")
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	recoveries, err := p.RecoverOrderRecordings()
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	result := syncCommandResult{Parts: make([]syncPartResult, 0, len(recoveries))}
	for _, recovery := range recoveries {
		part := syncPartResult{ID: recovery.Part, Attempt: recovery.Attempt, Take: recovery.Take}
		if recovery.Err != nil {
			part.Error = recoveryDiagnostic(recovery.Err)
			if issue == nil {
				issue = part.Error
			}
		}
		result.Parts = append(result.Parts, part)
	}
	result.Identity, err = p.ReadIdentity()
	if err != nil {
		issue = catalogDiagnostic(err)
	}
	return result, issue
}

func recoveryDiagnostic(err error) *diagnostic {
	if errors.Is(err, project.ErrSubmissionRecovery) {
		return problem("RECORDING_RECOVERY_REQUIRED", err.Error(), "Restore the retained recording and retry cue sync.")
	}
	return catalogDiagnostic(err)
}
