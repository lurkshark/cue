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
	// The transaction is already open on the private catalog. On platforms
	// that can unlink it, the snapshot is also cleaned up on abrupt exit.
	if os.RemoveAll(dir) == nil {
		dir = ""
	}
	return &programInspection{Inspection: view, dir: dir}, nil
}

// DeliverySnapshot holds one catalog revision for every requested target.
type DeliverySnapshot struct {
	*programInspection
}

func (p *Project) BeginDelivery(ctx context.Context) (*DeliverySnapshot, error) {
	view, err := p.inspectProgram(ctx)
	if err != nil {
		return nil, err
	}
	return &DeliverySnapshot{view}, nil
}

// FinishRenders marks earlier entries in a multi-target render if the live
// project changed after they were saved but before the invocation finished.
func (v *DeliverySnapshot) FinishRenders(ctx context.Context, scenes, programs []string) (bool, error) {
	p := v.project
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return false, err
	}
	defer tx.close()
	current, err := tx.identity(p.initial)
	if err != nil || current.Revision == v.Revision {
		return false, err
	}
	for _, ref := range scenes {
		if _, err := tx.Exec(`UPDATE scene_renders SET receipt = json_set(receipt, '$.stale', json('true'))
			WHERE ref = ? AND json_extract(receipt, '$.revision') = ?`, ref, v.Revision); err != nil {
			return false, err
		}
	}
	for _, ref := range programs {
		if _, err := tx.Exec(`UPDATE program_renders SET receipt = json_set(receipt, '$.stale', json('true')) WHERE ref = ?`, ref); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`UPDATE latest_program_render SET receipt = json_set(receipt, '$.stale', json('true'))
			WHERE json_extract(receipt, '$.ref') = ?`, ref); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
