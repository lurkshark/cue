package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type programInspection struct {
	*Inspection
	dir string
}

func (v *programInspection) Close() {
	v.Inspection.Close()
	if v.dir != "" {
		os.RemoveAll(v.dir)
	}
}

// Capture one committed catalog before reading any audio. The snapshot holds
// the revision and all its records, while media still comes from the project.
func (p *Project) inspectProgram(ctx context.Context) (_ *programInspection, err error) {
	db, err := p.openCatalog(ctx, catalogRead)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return &programInspection{Inspection: &Inspection{Identity: p.initial, project: p}}, nil
	}
	defer db.Close()

	dir, err := os.MkdirTemp("", "cue-program-catalog-")
	if err != nil {
		return nil, fmt.Errorf("create program snapshot: %w", err)
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	if _, err := db.ExecContext(ctx, `VACUUM main INTO ?`, filepath.Join(dir, catalogName)); err != nil {
		return nil, fmt.Errorf("copy program catalog: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	snapshot := Project{initial: p.initial, metadata: root}
	view, err := snapshot.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	view.project = p
	return &programInspection{Inspection: view, dir: dir}, nil
}
