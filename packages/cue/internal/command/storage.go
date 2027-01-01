package command

import (
	"errors"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const storageUsage = "cue [--project PATH] storage [--verify | --clear | --backup PATH]"
const initUsage = "cue init PATH [--from PROJECT]"

type storageFailureResult struct {
	Report any         `json:"report,omitempty"`
	Error  *diagnostic `json:"error"`
}

func storageCommand(root string, args []string, getenv func(string) string, now func() time.Time) (any, *diagnostic) {
	mode, target := "", ""
	switch {
	case len(args) == 0:
	case len(args) == 1 && (args[0] == "--verify" || args[0] == "--clear"):
		mode = args[0]
	case len(args) == 2 && args[0] == "--backup" && args[1] != "":
		mode, target = args[0], args[1]
	default:
		return nil, usage("Use " + storageUsage + ".")
	}
	p, issue := resolveProject(root)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	if mode == "--backup" {
		result, err := p.Duplicate(target, true)
		return duplicateResult(result, err)
	}
	report, err := p.Storage(mode == "--verify", mode == "--clear", project.NewPlaybackStore(getenv, now()))
	if err != nil {
		return nil, catalogDiagnostic(err)
	}
	if report.Originals != nil && len(report.Originals.Problems) != 0 {
		issue = storageDamageDiagnostic()
		return storageFailureResult{Report: report, Error: issue}, issue
	}
	return report, nil
}

func copyProject(path, source string) (any, *diagnostic) {
	p, issue := resolveProject(source)
	if issue != nil {
		return nil, issue
	}
	defer p.Close()
	result, err := p.Duplicate(path, false)
	return duplicateResult(result, err)
}

func duplicateResult(result project.DuplicateReport, err error) (any, *diagnostic) {
	var issue *diagnostic
	switch {
	case err == nil:
		return result, nil
	case errors.Is(err, project.ErrExists):
		return nil, problem("PROJECT_EXISTS", err.Error(), "Choose a destination path that does not exist.")
	case errors.Is(err, project.ErrStorageDamage):
		issue = storageDamageDiagnostic()
	case errors.Is(err, project.ErrFormat), project.IsCatalogBusy(err):
		return nil, catalogDiagnostic(err)
	default:
		return nil, problem("PROJECT_COPY_FAILED", err.Error(), "Check the destination path and permissions, then retry.")
	}
	return storageFailureResult{Report: result, Error: issue}, issue
}

func storageDamageDiagnostic() *diagnostic {
	return problem("STORAGE_DAMAGED", "Some retained files are missing or damaged.", "Restore the original bytes at each reported path from a backup.")
}
